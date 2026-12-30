package weread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	site      = "https://weread.qq.com"
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36"
	maxBody   = 16 << 20
)

// ErrSignedOut is a request only a signed-in reader may make, or one whose
// session expired and could not be renewed.
var ErrSignedOut = errors.New("请先登录微信读书")

// APIError is a failure WeRead itself reports.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return "微信读书：" + e.Message
	}
	return "微信读书返回错误 " + strconv.Itoa(e.Code)
}

// Config configures a Client.
type Config struct {
	SessionFile string       // where the sign-in is kept; "" keeps it in memory
	HTTPClient  *http.Client // nil for a default one
	BaseURL     string       // "" for weread.qq.com; tests point it elsewhere
}

// Client talks to weread.qq.com. It is safe for concurrent use.
type Client struct {
	base string
	http *http.Client
	file string
	now  func() time.Time
	wait func(context.Context, time.Duration) error // between tries of a chapter

	mu      sync.Mutex
	cookies map[string]string
	epoch   int // counts sign-ins and sign-outs: an older request's cookies are not kept
	token   string
	guestID string
	books   map[string]*bookState
	skew    time.Duration // the server's clock less this computer's

	renewMu sync.Mutex
}

// New makes a client and loads the sign-in saved in cfg.SessionFile.
func New(cfg Config) *Client {
	c := &Client{
		base: strings.TrimRight(firstNonEmpty(cfg.BaseURL, site), "/"), http: cfg.HTTPClient, file: cfg.SessionFile,
		now: time.Now, wait: sleep, cookies: map[string]string{}, books: map[string]*bookState{},
	}
	if c.http == nil {
		c.http = &http.Client{}
	}
	if c.file != "" {
		if data, err := os.ReadFile(c.file); err == nil {
			_ = json.Unmarshal(data, &c.cookies)
		}
		if c.cookies == nil {
			c.cookies = map[string]string{}
		}
	}
	return c
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// noteServerDate learns the server's clock from an answer's Date header. That
// is cut to the second and a trip old, so serverNow is only ever a little
// behind, which WeRead allows.
func (c *Client) noteServerDate(date string) {
	at, err := http.ParseTime(date)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.skew = at.Sub(c.now())
}

// serverNow is the time to sign requests with. WeRead answers every chapter
// empty, free ones too, when that is even 3 s ahead of its own clock
// (upstream #1051).
func (c *Client) serverNow() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Add(c.skew)
}

// SignedIn reports whether a sign-in is kept, which may have expired.
func (c *Client) SignedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.signedInLocked()
}

func (c *Client) signedInLocked() bool {
	return c.cookies["wr_vid"] != "" && (c.cookies["wr_skey"] != "" || c.cookies["wr_rt"] != "") // wr_rt renews wr_skey (upstream #1754)
}

// Account is the ID of the user signed in, "" for none.
func (c *Client) Account() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.signedInLocked() {
		return ""
	}
	return c.cookies["wr_vid"]
}

// SignOut forgets the sign-in.
func (c *Client) SignOut() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetLocked(nil)
	return c.saveLocked()
}

func (c *Client) signIn(vid, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetLocked(map[string]string{"wr_vid": vid, "wr_skey": key})
	return c.saveLocked()
}

// keepRefresh trades the refresh token of a QR sign-in for wr_rt, which renews
// wr_skey for a year; without it the sign-in ends with wr_skey, after 90
// minutes. Failing leaves the sign-in as it is (upstream #1754).
func (c *Client) keepRefresh(ctx context.Context, vid, key, refresh string) {
	if refresh == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, _ = c.do(ctx, http.MethodPost, "/web/login/session/init", map[string]any{"vid": vid, "skey": key, "rt": refresh, "pf": 2, "ql": 0}, "")
}

func (c *Client) resetLocked(cookies map[string]string) {
	if cookies == nil {
		cookies = map[string]string{}
	}
	c.cookies, c.token = cookies, ""
	c.books = map[string]*bookState{}
	c.epoch++
}

// saveLocked writes the sign-in where only its owner can read it.
func (c *Client) saveLocked() error {
	if c.file == "" {
		return nil
	}
	if len(c.cookies) == 0 {
		if err := os.Remove(c.file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(c.cookies)
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".weread-session-*") // made 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), c.file)
}

// cookieHeader is the session as a Cookie header, and the epoch it is from.
func (c *Client) cookieHeader() (string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	parts := make([]string, 0, len(c.cookies))
	for k, v := range c.cookies {
		parts = append(parts, k+"="+v)
	}
	slices.Sort(parts)
	return strings.Join(parts, "; "), c.epoch
}

func (c *Client) keepCookies(resp *http.Response, epoch int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	changed := false
	for _, ck := range resp.Cookies() {
		if !strings.HasPrefix(ck.Name, "wr_") {
			continue
		}
		old, had := c.cookies[ck.Name]
		if ck.Value == "" || ck.MaxAge < 0 || !ck.Expires.IsZero() && ck.Expires.Before(c.now()) {
			delete(c.cookies, ck.Name)
			changed = changed || had
		} else if old != ck.Value {
			c.cookies[ck.Name] = ck.Value
			changed = true
		}
	}
	if changed {
		_ = c.saveLocked() // kept in memory regardless
	}
}

func (c *Client) do(ctx context.Context, method, target string, body any, referer string) (string, error) {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+target, rd)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Origin", site)
	if body != nil {
		req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	}
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	cookie, epoch := c.cookieHeader()
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	c.noteServerDate(resp.Header.Get("Date"))
	c.keepCookies(resp, epoch)
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxBody {
		return "", errors.New("微信读书返回的内容过大")
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("微信读书返回 HTTP %d", resp.StatusCode)
	}
	return string(data), nil
}

// Signed out, or signed in with a session that ran out: WeRead answers either.
const (
	codeNoUser  = -2010
	codeExpired = -2012
	// codeNoPayment renews the session for reading, though not for buying.
	codeNoPayment = -12013
)

func expired(code int) bool { return code == codeNoUser || code == codeExpired }

type status struct {
	ErrCode int    `json:"errCode"`
	ErrMsg  string `json:"errMsg"`
}

// call makes one API request and decodes its answer into out, renewing an
// expired session once.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	for attempt := 0; ; attempt++ {
		key := c.sessionKey()
		text, err := c.do(ctx, method, target, body, "")
		if err != nil {
			return err
		}
		var st status
		if err := json.Unmarshal([]byte(text), &st); err != nil {
			return errors.New("微信读书返回了无法识别的内容")
		}
		if st.ErrCode == 0 {
			if out == nil {
				return nil
			}
			return json.Unmarshal([]byte(text), out)
		}
		if !expired(st.ErrCode) {
			return &APIError{st.ErrCode, st.ErrMsg}
		}
		if attempt > 0 {
			return ErrSignedOut
		}
		if err := c.renew(ctx, path, key); err != nil {
			return err
		}
	}
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.call(ctx, http.MethodGet, path, query, nil, out)
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	return c.call(ctx, http.MethodPost, path, nil, body, out)
}

func (c *Client) sessionKey() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookies["wr_skey"]
}

// renew replaces the session key stale, which lasts an hour and a half, as
// the web page does. Requests that expired together renew it once.
func (c *Client) renew(ctx context.Context, path, stale string) error {
	c.renewMu.Lock()
	defer c.renewMu.Unlock()
	c.mu.Lock()
	in, key, ql := c.signedInLocked(), c.cookies["wr_skey"], c.cookies["wr_ql"]
	c.mu.Unlock()
	if !in {
		return ErrSignedOut
	}
	if key != stale {
		return nil // another request renewed it meanwhile
	}
	text, err := c.do(ctx, http.MethodPost, "/web/login/renewal", map[string]any{"rq": escapeComponent(path), "ql": ql == "1"}, "")
	if err != nil {
		return err
	}
	var st status
	if json.Unmarshal([]byte(text), &st) != nil || st.ErrCode != 0 && st.ErrCode != codeNoPayment {
		return ErrSignedOut
	}
	return nil
}
