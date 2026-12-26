package dy

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A search told "not signed in", by the page too, leaves cookies.json alone.
// The log says what each was told, and when a login went, without any
// cookie's or token's value (#320).
func TestRefusedSearchKeepsTheLogin1562(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	c, reqs := fakeDouyin(func(*http.Request) string { return `{"status_code":2483,"status_msg":"private-reply"}` })
	c.configDir = t.TempDir()
	var cs []Cookie
	for _, name := range []string{"sessionid", "sessionid_ss", "sid_tt", "sid_guard", "msToken", "ttwid", "passport_csrf_token", "UIFID", "s_v_web_id"} {
		cs = append(cs, Cookie{Name: name, Value: "private-" + name})
	}
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	guard := filepath.Join(c.configDir, "guard.json")
	if err := os.WriteFile(guard, []byte(`{"ticket":"private-ticket"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	search := func(web *fakeWeb, wantErr error, want string) {
		t.Helper()
		logs.Reset()
		c.SetWeb(web)
		if _, err := c.SearchGeneral("private-words", SearchFilter{})(); !errors.Is(err, wantErr) {
			t.Fatalf("search: %v, want %v", err, wantErr)
		}
		if want = generalSearchPath + ": signed in, but told status 2483; " + want; !strings.Contains(logs.String(), want) {
			t.Fatalf("log %q lacks %q", logs.String(), want)
		}
	}
	noSecrets := func() {
		t.Helper()
		if strings.Contains(logs.String(), "private-") {
			t.Fatalf("the log has a private value: %q", logs.String())
		}
	}
	search(&fakeWeb{replies: []string{reply(`{"status_code":8}`)}, cookies: cs}, ErrNeedLogin, "the page got status 8")
	noSecrets()
	held, _ := json.Marshal(map[string]any{"http": 200, "text": "", "verify": true})
	search(&fakeWeb{replies: []string{string(held)}, cookies: cs}, ErrVerify, "the page got no answer (verification true)")
	noSecrets()
	if len(*reqs) == 0 {
		t.Fatal("nothing was asked")
	}
	file := filepath.Join(c.configDir, "cookies.json")
	if _, err := os.Stat(file); err != nil || !c.SignedIn() {
		t.Fatalf("the search dropped the login: %v", err)
	}

	// 退出登录 clears the login at once and its files after: each is told once.
	logs.Reset()
	c.MarkLoggedOut()
	if err := c.Logout(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{file, guard} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: %v", f, err)
		}
	}
	for _, want := range []string{"dy: login removed", "dy: cookies.json removed", "dy: guard.json removed"} {
		if strings.Count(logs.String(), want) != 1 {
			t.Fatalf("log %q, want one %q", logs.String(), want)
		}
	}
	noSecrets()
	if strings.Contains(logs.String(), c.configDir) {
		t.Fatalf("the log names the user's folder: %q", logs.String())
	}

	// With no login there is none to remove.
	logs.Reset()
	if err := c.Logout(); err != nil || logs.Len() != 0 {
		t.Fatalf("a second logout: %v, log %q", err, logs.String())
	}
}
