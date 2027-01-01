package dy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/sign"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func setIsolatedConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
}

func blockDefaultNetwork(t *testing.T) *atomic.Int32 {
	t.Helper()
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	var calls atomic.Int32
	http.DefaultTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			calls.Add(1)
			return nil, errors.New("network disabled in test")
		},
	}
	return &calls
}

func makeResponse(status int, body string, cookies ...*http.Cookie) *http.Response {
	h := make(http.Header)
	for _, ck := range cookies {
		h.Add("Set-Cookie", ck.String())
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestNewOfflineNoNetwork(t *testing.T) {
	setIsolatedConfigDir(t)
	calls := blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatalf("New() offline returned error: %v", err)
	}
	if c == nil {
		t.Fatal("New() returned nil client")
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("New() performed %d network dials, want 0", got)
	}
}

func TestNewCorruptCookiesBackup(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "syntax_error", content: `{corrupt json`},
		{name: "type_error", content: `{"not":"an array"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setIsolatedConfigDir(t)
			calls := blockDefaultNetwork(t)

			p, err := (&Client{}).cookieFilePath()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}

			c, err := New()
			if err != nil {
				t.Fatalf("New() with corrupt cookies failed: %v", err)
			}
			if c == nil {
				t.Fatal("New() returned nil client")
			}
			if got := calls.Load(); got != 0 {
				t.Fatalf("New() performed %d network dials, want 0", got)
			}
			if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("corrupt cookies.json still exists: %v", statErr)
			}
			matches, err := filepath.Glob(p + ".*.bad")
			if err != nil {
				t.Fatal(err)
			}
			if len(matches) != 1 {
				t.Fatalf("expected 1 .bad backup, got %v", matches)
			}
			got, err := os.ReadFile(matches[0])
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.content {
				t.Fatalf("backup content = %q, want %q", got, tc.content)
			}
		})
	}
}

func TestNewReadErrorDoesNotDeleteOrRename(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)
	p, err := (&Client{}).cookieFilePath()
	if err != nil {
		t.Fatal(err)
	}
	// Make cookies.json a directory so os.ReadFile fails with a real OS read error.
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}

	_, err = New()
	if err == nil {
		t.Fatal("expected read error from New() when cookies.json is unreadable directory")
	}
	info, statErr := os.Stat(p)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("cookies.json directory was modified/deleted: statErr=%v", statErr)
	}
	matches, _ := filepath.Glob(p + "*.bad")
	if len(matches) != 0 {
		t.Fatalf("read error should not create .bad backup: %v", matches)
	}
}

func TestAnonymousLazyRegisterAndCooldownRetry(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	var regCalls atomic.Int32
	var regFail atomic.Bool
	regFail.Store(true)
	var lastCookie atomic.Value
	var lastRegTimeout atomic.Int64

	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "ttwid.bytedance.com" {
			regCalls.Add(1)
			if dl, ok := r.Context().Deadline(); ok {
				lastRegTimeout.Store(int64(time.Until(dl)))
			}
			if regFail.Load() {
				return nil, errors.New("temporary network failure")
			}
			return makeResponse(200, `{"status_code":0}`, &http.Cookie{Name: "ttwid", Value: "anon_ok"}), nil
		}
		lastCookie.Store(r.Header.Get("Cookie"))
		return makeResponse(200, `{"status_code":0}`), nil
	})
	var nowMu sync.Mutex
	cur := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	c.nowFunc = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return cur
	}

	// 1st API call: tries anonymous registration, fails -> sets cooldown.
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("1st Get: %v", err)
	}
	if got := regCalls.Load(); got != 1 {
		t.Fatalf("after 1st Get: regCalls=%d, want 1", got)
	}
	if dl := time.Duration(lastRegTimeout.Load()); dl <= 0 || dl > 10*time.Second+time.Second {
		t.Fatalf("anonymous registration deadline=%v, want (0, 10s]", dl)
	}

	// 2nd API call immediately: inside cooldown -> must not re-hit register endpoint.
	regFail.Store(false)
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("2nd Get: %v", err)
	}
	if got := regCalls.Load(); got != 1 {
		t.Fatalf("within cooldown: regCalls=%d, want 1", got)
	}

	// Advance clock past cooldown: 3rd API call retries and succeeds.
	nowMu.Lock()
	cur = cur.Add(time.Minute)
	nowMu.Unlock()
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("3rd Get: %v", err)
	}
	if got := regCalls.Load(); got != 2 {
		t.Fatalf("after cooldown retry: regCalls=%d, want 2", got)
	}
	if got, _ := lastCookie.Load().(string); got != "ttwid=anon_ok" {
		t.Fatalf("3rd Get Cookie=%q, want ttwid=anon_ok", got)
	}

	// 4th API call: already registered -> no more register requests.
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("4th Get: %v", err)
	}
	if got := regCalls.Load(); got != 2 {
		t.Fatalf("after registration: regCalls=%d, want 2", got)
	}
}

func TestAnonymousConcurrentSingleRegistration(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	var regCalls atomic.Int32
	regStarted := make(chan struct{})
	releaseReg := make(chan struct{})

	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "ttwid.bytedance.com" {
			if regCalls.Add(1) == 1 {
				close(regStarted)
				<-releaseReg
			}
			return makeResponse(200, `{"status_code":0}`, &http.Cookie{Name: "ttwid", Value: "shared_anon"}), nil
		}
		if got := r.Header.Get("Cookie"); got != "ttwid=shared_anon" {
			return nil, errors.New("unexpected cookie: " + got)
		}
		return makeResponse(200, `{"status_code":0}`), nil
	})

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Get("/aweme/v1/web/test/", "")
			errs <- err
		}()
	}

	select {
	case <-regStarted:
	case <-time.After(time.Second):
		close(releaseReg)
		t.Fatal("anonymous registration did not start")
	}
	time.Sleep(15 * time.Millisecond)
	close(releaseReg)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Get failed: %v", err)
		}
	}
	if got := regCalls.Load(); got != 1 {
		t.Fatalf("concurrent anonymous regCalls=%d, want 1", got)
	}
}

func TestAnonymousDoesNotOverwriteRealLogin(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	regStarted := make(chan struct{})
	releaseReg := make(chan struct{})

	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "ttwid.bytedance.com" {
			close(regStarted)
			<-releaseReg
			return makeResponse(200, `{"status_code":0}`, &http.Cookie{Name: "ttwid", Value: "stale_anon"}), nil
		}
		return makeResponse(200, `{"status_code":0}`), nil
	})

	done := make(chan error, 1)
	go func() {
		_, err := c.Get("/aweme/v1/web/test/", "")
		done <- err
	}()

	select {
	case <-regStarted:
	case <-time.After(time.Second):
		close(releaseReg)
		t.Fatal("anonymous registration did not start")
	}
	if err := c.SaveCookies([]Cookie{{Name: "sessionid", Value: "real_session"}}); err != nil {
		t.Fatalf("SaveCookies: %v", err)
	}
	close(releaseReg)
	if err := <-done; err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got := c.cookies().cookie; got != "sessionid=real_session" {
		t.Fatalf("real login overwritten by anonymous registration: got %q", got)
	}
}

func TestAnonymousLogoutOfflineAndReregister(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	var regCalls atomic.Int32
	var regOnline atomic.Bool
	var lastCookie atomic.Value

	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "ttwid.bytedance.com" {
			regCalls.Add(1)
			if !regOnline.Load() {
				return nil, errors.New("offline")
			}
			return makeResponse(200, `{"status_code":0}`, &http.Cookie{Name: "ttwid", Value: "post_logout"}), nil
		}
		lastCookie.Store(r.Header.Get("Cookie"))
		return makeResponse(200, `{"status_code":0}`), nil
	})
	if err := c.SaveCookies([]Cookie{{Name: "sessionid", Value: "s1"}}); err != nil {
		t.Fatalf("SaveCookies: %v", err)
	}

	// Logout must succeed offline without blocking on network.
	if err := c.Logout(); err != nil {
		t.Fatalf("Logout() offline failed: %v", err)
	}
	if got := regCalls.Load(); got != 0 {
		t.Fatalf("Logout() made %d network calls, want 0", got)
	}
	if got := c.cookies().cookie; got != "" {
		t.Fatalf("cookies after Logout = %q, want empty", got)
	}

	// Once online, next API request registers fresh anonymous ttwid.
	regOnline.Store(true)
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("Get after logout: %v", err)
	}
	if got := regCalls.Load(); got != 1 {
		t.Fatalf("regCalls after logout Get = %d, want 1", got)
	}
	if got, _ := lastCookie.Load().(string); got != "ttwid=post_logout" {
		t.Fatalf("Cookie after logout Get = %q, want ttwid=post_logout", got)
	}
}

func TestAnonymousBareClientDoesNotHitNetwork(t *testing.T) {
	var regCalls atomic.Int32
	c := &Client{
		signer: sign.New(ua),
		http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "ttwid.bytedance.com" {
				regCalls.Add(1)
			}
			return makeResponse(200, `{"status_code":0}`), nil
		})},
	}
	if _, err := c.Get("/aweme/v1/web/test/", ""); err != nil {
		t.Fatalf("bare Client Get: %v", err)
	}
	if got := regCalls.Load(); got != 0 {
		t.Fatalf("bare Client triggered %d anonymous registrations, want 0", got)
	}
}
