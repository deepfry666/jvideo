package sdk

import "douyin/internal/opendy/sdk/model"

var authCookieNames = map[string]bool{
	"sessionid":                   true,
	"sessionid_ss":                true,
	"sid_tt":                      true,
	"sid_guard":                   true,
	"uid_tt":                      true,
	"uid_tt_ss":                   true,
	"passport_csrf_token":         true,
	"passport_csrf_token_default": true,
	"odin_tt":                     true,
	"ttwid":                       true,
	"passport_fe_beating_status":  true,
	"store-region":                true,
	"store-region-src":            true,
}

// SetSession has the requests that follow carry sess, or none if it is empty.
func (c *Client) SetSession(sess model.Session) {
	c.sessionMu.Lock()
	c.session = sess.Clone()
	c.sessionMu.Unlock()
}

// Session returns a copy of the currently active session.
func (c *Client) Session() model.Session {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.session.Clone()
}

// SessionFromCookies keeps the cookies that hold a Douyin login.
func SessionFromCookies(cookies map[string]string) model.Session {
	kept := make(map[string]string)
	for k, v := range cookies {
		if v != "" && authCookieNames[k] {
			kept[k] = v
		}
	}
	return model.Session{Cookies: kept}
}
