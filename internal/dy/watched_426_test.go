package dy

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"douyin/internal/sign"
)

// What was watched is told without a page while the login's own ticket guard is
// at hand (#426). A login whose guard is not there, or another login's, tells
// it through the page, which then leaves its guard; refused, the page tells it,
// once, and goes on telling for a while.
func TestWatchedWithoutAPage426(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	testGuard(t)
	file, err := (&Client{}).guardFilePath()
	if err != nil {
		t.Fatal(err)
	}
	material, err := os.ReadFile(file) // without a session, as before this
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	var sent []string
	status := 200
	c := &Client{http: &http.Client{Transport: funcRT(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.URL.Host+r.URL.Path+"?"+string(body))
		if r.URL.Host == WriteDomain && (r.Header.Get("Bd-Ticket-Guard-Client-Data") == "" || !strings.Contains(r.Header.Get("Cookie"), "sessionid=s")) {
			t.Errorf("sent unbound: %v", r.Header)
		}
		return &http.Response{StatusCode: status, Status: "x", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"status_code":0}`))}, nil
	})}, signer: sign.New(ua), nowFunc: func() time.Time { return now }}
	c.login.Store(&login{cookie: "sessionid=s", signedIn: true})
	ok := reply(`{"status_code":0}`)
	w := &fakeWeb{replies: []string{ok, ok, string(material)}, cookies: []Cookie{{Name: "sessionid", Value: "s"}}}
	c.SetWeb(w)
	watch := func(what string, direct, page int) {
		t.Helper()
		sent, w.scripts = nil, nil
		if err := c.Watched("7", "42", 0); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if len(sent) != direct || len(w.scripts) != page {
			t.Fatalf("%s: the client sent %q, the page ran %d scripts", what, sent, len(w.scripts))
		}
	}
	watch("no guard of this login", 0, 3)
	var g guard
	if raw, _ := os.ReadFile(file); json.Unmarshal(raw, &g) != nil || g.Session == "" {
		t.Fatalf("the guard was not kept with its login: %+v", g.Session)
	}
	watch("with it", 2, 0)
	if want := "www-hj.douyin.com/aweme/v1/web/history/write/?author_id=42&aweme_id=7 www.douyin.com/aweme/v2/web/aweme/stats/?aweme_type=0&item_id=7&play_delta=1&source=0"; strings.Join(sent, " ") != want {
		t.Fatalf("sent %q", sent)
	}

	w.replies, status = []string{ok}, 403
	watch("refused", 1, 2) // the play counted once, by the page
	watch("right after", 0, 2)
	status, now = 200, now.Add(watchedPageFor)
	watch("later", 2, 0)

	c.login.Store(&login{cookie: "sessionid=other", signedIn: true})
	w.replies = []string{ok, ok, string(material)}
	watch("another login", 0, 3)
}
