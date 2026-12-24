package sdk

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/opendy/internal/protocol/register"
	"douyin/internal/opendy/internal/protocol/sign"
	"douyin/internal/opendy/sdk/model"
)

const (
	maxResponseBytes = 16 << 20
	maxRetryWait     = 10 * time.Second
)

// Client executes signed Douyin App API requests with lazy anonymous device
// registration and optional authenticated sessions.
type Client struct {
	profileMu sync.Mutex
	sessionMu sync.RWMutex

	transport      Transport
	profileStore   ProfileStore
	session        model.Session
	device         model.Device
	retryAttempts  int
	logger         Logger
	now            func() time.Time
	apiOrigin      string
	registerOrigin string
}

// NewClient creates a Client. Transport and ProfileStore are required.
// No network requests are issued until the first API method is called.
func NewClient(opts Options) (*Client, error) {
	if opts.Transport == nil || opts.ProfileStore == nil {
		return nil, fmt.Errorf("%w: transport and profile store are required", ErrInvalidOptions)
	}
	if err := opts.Device.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	apiOrigin := strings.TrimRight(opts.APIOrigin, "/")
	if apiOrigin == "" {
		apiOrigin = DefaultAPIOrigin
	}
	registerOrigin := strings.TrimRight(opts.RegisterOrigin, "/")
	if registerOrigin == "" {
		registerOrigin = DefaultRegisterOrigin
	}
	attempts := opts.RetryAttempts
	if attempts <= 0 {
		attempts = 1
	}
	c := &Client{
		transport:      opts.Transport,
		profileStore:   opts.ProfileStore,
		device:         opts.Device.OrDefault(),
		retryAttempts:  attempts,
		logger:         opts.Logger,
		now:            nowFn,
		apiOrigin:      apiOrigin,
		registerOrigin: registerOrigin,
	}

	return c, nil
}

// Profile returns the active anonymous device profile, registering one lazily if needed.
func (c *Client) Profile(ctx context.Context) (*model.Profile, error) {
	p, err := c.ensureProfile(ctx)
	if err != nil {
		return nil, err
	}
	return p.Clone(), nil
}

// ResetDevice discards the stored device profile and registers a fresh anonymous device.
func (c *Client) ResetDevice(ctx context.Context) error {
	if err := c.profileStore.Reset(ctx); err != nil {
		return err
	}
	_, err := c.ensureProfile(ctx)
	return err
}

func (c *Client) ensureProfile(ctx context.Context) (*model.Profile, error) {
	c.profileMu.Lock()
	defer c.profileMu.Unlock()

	p, err := c.profileStore.Load(ctx)
	if err != nil && !errors.Is(err, ErrProfileNotFound) {
		return nil, err
	}
	if p != nil && p.Device == nil {
		d := c.device
		p.Device = &d
		if saveErr := c.profileStore.Save(ctx, p); saveErr != nil {
			return nil, saveErr
		}
	}
	if p.Registered() {
		return p, nil
	}

	now := c.now().UTC()
	if p == nil {
		if p, err = register.NewProfile(now); err != nil {
			return nil, err
		}
		d := c.device
		p.Device = &d
		if err := c.profileStore.Save(ctx, p); err != nil {
			return nil, err
		}
	}

	rawQuery, body, headers, err := register.BuildRequest(p, c.deviceOf(p), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	rawURL := c.registerOrigin + register.RegisterPath + "?" + rawQuery
	raw, cookies, err := c.doWithRetry(ctx, http.MethodPost, rawURL, register.RegisterPath, headers, body)
	if err != nil {
		return nil, err
	}
	regResp, err := register.ParseResponse(raw)
	if err != nil {
		return nil, err
	}
	p.DeviceID = regResp.DeviceID
	p.InstallID = regResp.InstallID
	p.DeviceToken = regResp.DeviceToken
	p.KlinkEGDI = regResp.KlinkEGDI
	applyGuestCookies(p, cookies)
	if err := c.profileStore.Save(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (c *Client) signedRequest(ctx context.Context, method, origin, path string, extraQuery [][2]string, contentType string, body []byte) ([]byte, error) {
	p, err := c.ensureProfile(ctx)
	if err != nil {
		return nil, err
	}
	now := c.now()
	pairs := c.commonQuery(p, now)
	pairs = append(pairs, extraQuery...)

	sess := c.Session()
	cookieHeader := buildCookieHeader(p, sess)
	signOpts := sign.Options{
		DeviceID:    p.DeviceID,
		InstallID:   p.InstallID,
		VersionName: register.VersionName,
		DeviceType:  c.deviceOf(p).Model,
		Cookie:      cookieHeader,
	}

	var sr sign.SignedRequest
	if method == http.MethodPost {
		sr = sign.SignPOST(pairs, now.UnixMilli(), signOpts, body)
	} else {
		sr = sign.SignGET(pairs, now.UnixMilli(), signOpts)
	}

	rawURL := origin + path + "?" + sr.Query
	headers := make(map[string]string, len(sr.Headers)+6)
	for k, v := range sr.Headers {
		headers[k] = v
	}
	headers["User-Agent"] = register.UserAgent(c.deviceOf(p))
	headers["Accept-Encoding"] = "gzip"
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	if cookieHeader != "" {
		headers["Cookie"] = cookieHeader
	}

	raw, cookies, err := c.doWithRetry(ctx, method, rawURL, path, headers, body)
	if err != nil {
		return nil, err
	}
	if len(cookies) > 0 {
		c.updateGuestCookies(ctx, cookies)
	}
	return raw, nil
}

func (c *Client) doWithRetry(ctx context.Context, method, rawURL, path string, headers map[string]string, body []byte) ([]byte, map[string]string, error) {
	for attempt := 0; ; attempt++ {
		raw, cookies, err := c.doOnce(ctx, method, rawURL, path, headers, body)
		if err == nil || !Retryable(err) || attempt+1 >= c.retryAttempts {
			return raw, cookies, err
		}
		wait := time.Duration(250*(1<<uint(attempt))) * time.Millisecond
		if wait > maxRetryWait {
			wait = maxRetryWait
		}
		if err := sleepContext(ctx, wait); err != nil {
			return nil, nil, err
		}
	}
}

func (c *Client) doOnce(ctx context.Context, method, rawURL, path string, headers map[string]string, body []byte) ([]byte, map[string]string, error) {
	resp, err := c.transport.Do(ctx, &Request{Method: method, URL: rawURL, Headers: maps.Clone(headers), Body: body})
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %s: %v", ErrTransport, redactURL(rawURL), err)
	}
	if resp == nil {
		return nil, nil, fmt.Errorf("%w: nil response", ErrTransport)
	}
	if c.logger != nil {
		c.logger.Printf("HTTP %s %s -> %d", method, redactURL(rawURL), resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, &APIError{HTTPStatus: resp.StatusCode, Path: path}
	}
	decoded, err := decodeResponseBody(resp)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: decode body: %v", ErrTransport, err)
	}
	if len(bytes.TrimSpace(decoded)) == 0 {
		return nil, nil, ErrEmptyResponse
	}
	return decoded, resp.Cookies, nil
}

func (c *Client) commonQuery(p *model.Profile, now time.Time) [][2]string {
	d := c.deviceOf(p)
	ts := strconv.FormatInt(now.Unix(), 10)
	rticket := strconv.FormatInt(now.UnixMilli(), 10)
	return [][2]string{
		{"aid", register.AppID},
		{"app_name", register.AppName},
		{"version_code", register.VersionCode},
		{"version_name", register.VersionName},
		{"manifest_version_code", register.ManifestVersionCode},
		{"update_version_code", register.UpdateVersionCode},
		{"device_platform", "android"},
		{"os", "android"},
		{"os_api", strconv.Itoa(d.OSAPI)},
		{"os_version", d.OSVersion},
		{"device_brand", d.Brand},
		{"device_type", d.Model},
		{"resolution", d.Resolution},
		{"dpi", strconv.Itoa(d.DPI)},
		{"channel", d.Channel},
		{"device_id", p.DeviceID},
		{"iid", p.InstallID},
		{"cdid", p.CDID},
		{"openudid", p.OpenUDID},
		{"ac", "wifi"},
		{"language", "zh"},
		{"region", "CN"},
		{"app_type", "normal"},
		{"ts", ts},
		{"_rticket", rticket},
	}
}

func (c *Client) deviceOf(p *model.Profile) model.Device {
	if p != nil && p.Device != nil {
		return p.Device.OrDefault()
	}
	return c.device
}

func (c *Client) updateGuestCookies(ctx context.Context, cookies map[string]string) {
	c.profileMu.Lock()
	defer c.profileMu.Unlock()
	p, err := c.profileStore.Load(ctx)
	if err != nil || p == nil {
		return
	}
	before := p.TTReq + "|" + p.StoreRegion + "|" + p.StoreRegionSrc
	applyGuestCookies(p, cookies)
	after := p.TTReq + "|" + p.StoreRegion + "|" + p.StoreRegionSrc
	if after != before {
		_ = c.profileStore.Save(ctx, p)
	}
}

func applyGuestCookies(p *model.Profile, cookies map[string]string) {
	if p == nil || len(cookies) == 0 {
		return
	}
	if v := cookies["ttreq"]; v != "" {
		p.TTReq = v
	}
	if v := cookies["store-region"]; v != "" {
		p.StoreRegion = v
	}
	if v := cookies["store-region-src"]; v != "" {
		p.StoreRegionSrc = v
	}
}

func buildCookieHeader(p *model.Profile, sess model.Session) string {
	merged := make(map[string]string)
	if p != nil {
		if p.InstallID != "" {
			merged["install_id"] = p.InstallID
		}
		if p.TTReq != "" {
			merged["ttreq"] = p.TTReq
		}
		if p.StoreRegion != "" {
			merged["store-region"] = p.StoreRegion
		}
		if p.StoreRegionSrc != "" {
			merged["store-region-src"] = p.StoreRegionSrc
		}
	}
	for k, v := range sess.Cookies {
		if k != "" {
			merged[k] = v
		}
	}
	if len(merged) == 0 {
		return ""
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+merged[k])
	}
	return strings.Join(parts, "; ")
}

func decodeResponseBody(resp *Response) ([]byte, error) {
	encoding := ""
	for k, v := range resp.Headers {
		if strings.EqualFold(k, "Content-Encoding") {
			encoding = strings.ToLower(strings.TrimSpace(v))
		}
	}
	var r io.Reader = bytes.NewReader(resp.Body)
	switch encoding {
	case "gzip":
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		r = zr
	case "", "identity":
	default:
		return nil, fmt.Errorf("unsupported content-encoding %q", encoding)
	}
	return io.ReadAll(io.LimitReader(r, maxResponseBytes))
}

func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid-url>"
	}
	q := u.Query()
	for _, sensitive := range []string{"device_id", "iid", "cdid", "openudid", "oaid", "clientudid"} {
		if q.Has(sensitive) {
			q.Set(sensitive, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
