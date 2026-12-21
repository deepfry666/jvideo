package app

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
)

func TestAccountLoadAfterLogoutDoesNotRefillOrResumeWatched(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	settingsFile := filepath.Join(dir, "settings.json")
	selfStarted := make(chan struct{})
	releaseSelf := make(chan struct{})
	var startSelfOnce, releaseSelfOnce sync.Once
	releaseSelfFn := func() { releaseSelfOnce.Do(func() { close(releaseSelf) }) }
	cleared := make(chan struct{})

	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/user/profile/self/"):
			startSelfOnce.Do(func() { close(selfStarted) })
			select {
			case <-releaseSelf:
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`{"status_code":0,"user":{"sec_uid":"sec_A","uid":"100","nickname":"UserA"}}`))
		case strings.Contains(r.URL.Path, "/watchlater/list/"):
			_, _ = w.Write([]byte(`{"status_code":0,"aweme_list":[{"aweme_id":"w1","desc":"later"}]}`))
		case strings.Contains(r.URL.Path, "/notice/count/"):
			_, _ = w.Write([]byte(`{"status_code":0,"data":{"total_count":5}}`))
		case strings.Contains(r.URL.Path, "/user/following/list/"):
			_, _ = w.Write([]byte(`{"status_code":0,"followings":[{"sec_uid":"f1","nickname":"FollowA"}],"has_more":false}`))
		default:
			_, _ = w.Write([]byte(`{"status_code":0}`))
		}
	})
	t.Cleanup(releaseSelfFn)

	a := &app{
		c:            c,
		signedIn:     true,
		settingsFile: settingsFile,
		pages:        []*page{{title: "推荐"}},
		picks:        &page{title: "精选"},
		posted:       make(chan func(), 32),
		sendWatched:  func(id, uid string, _ int) error { return nil },
	}
	a.web.a = a
	a.web.clearCookiesFn = func() { close(cleared) }

	a.loadAccount()
	select {
	case <-selfStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("loadAccount did not call Self")
	}

	// Logout while loadAccount is in flight.
	a.logout()
	select {
	case <-cleared:
	case <-time.After(2 * time.Second):
		t.Fatal("logout did not finish")
	}

	// Place a watched.json file so we can verify stale loadAccount does NOT call resumeWatched.
	watchedPath := filepath.Join(dir, "watched.json")
	if err := os.WriteFile(watchedPath, []byte(`{"account":"sec_A","videos":[["v1","u1","0"]]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	releaseSelfFn()
	// Drain posted callbacks.
	deadline := time.After(150 * time.Millisecond)
	for {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			goto checked
		}
	}
checked:
	if a.me.ID != "" {
		t.Fatalf("stale loadAccount refilled me: %+v", a.me)
	}
	if a.mine != nil {
		t.Fatalf("stale loadAccount recreated mine: %+v", a.mine)
	}
	if len(a.follows) != 0 {
		t.Fatalf("stale loadAccount refilled follows: %+v", a.follows)
	}
	if len(a.later) != 0 {
		t.Fatalf("stale loadAccount refilled later: %+v", a.later)
	}
	if len(a.watched) != 0 {
		t.Fatalf("stale loadAccount resumed watched: %+v", a.watched)
	}
	if _, err := os.Stat(watchedPath); err != nil {
		t.Fatalf("stale loadAccount touched watched.json: %v", err)
	}
}

func TestAccountLoadSlowADoesNotOverwriteB(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	var selfCalls atomic.Int32
	aStarted := make(chan struct{})
	releaseA := make(chan struct{})
	var startAOnce, releaseAOnce sync.Once
	releaseAFn := func() { releaseAOnce.Do(func() { close(releaseA) }) }
	cleared := make(chan struct{})

	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/user/profile/self/"):
			n := selfCalls.Add(1)
			if n == 1 {
				startAOnce.Do(func() { close(aStarted) })
				select {
				case <-releaseA:
				case <-r.Context().Done():
					return
				}
				_, _ = w.Write([]byte(`{"status_code":0,"user":{"sec_uid":"sec_A","uid":"100","nickname":"UserA"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status_code":0,"user":{"sec_uid":"sec_B","uid":"200","nickname":"UserB"}}`))
		case strings.Contains(r.URL.Path, "/watchlater/list/"):
			_, _ = w.Write([]byte(`{"status_code":0,"aweme_list":[]}`))
		case strings.Contains(r.URL.Path, "/notice/count/"):
			_, _ = w.Write([]byte(`{"status_code":0,"data":{"total_count":0}}`))
		case strings.Contains(r.URL.Path, "/user/following/list/"):
			if strings.Contains(r.URL.RawQuery, "sec_A") {
				_, _ = w.Write([]byte(`{"status_code":0,"followings":[{"sec_uid":"fA","nickname":"FollowA"}],"has_more":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"status_code":0,"followings":[{"sec_uid":"fB","nickname":"FollowB"}],"has_more":false}`))
		default:
			_, _ = w.Write([]byte(`{"status_code":0}`))
		}
	})
	t.Cleanup(releaseAFn)

	a := &app{
		c:        c,
		signedIn: true,
		pages:    []*page{{title: "推荐"}},
		picks:    &page{title: "精选"},
		posted:   make(chan func(), 32),
	}
	a.web.a = a
	a.web.clearCookiesFn = func() { close(cleared) }

	// Start loadAccount for A, then logout and login as B.
	a.loadAccount()
	select {
	case <-aStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("loadAccount A did not start")
	}

	a.logout()
	<-cleared

	// Account B signs in and finishes loadAccount.
	a.signedIn = true
	a.loadAccount()
	waitPostedUntil(t, a, func() bool { return a.me.ID == "sec_B" })

	// Now release slow A; it must NOT overwrite B.
	releaseAFn()
	deadline := time.After(150 * time.Millisecond)
	for {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			goto checked
		}
	}
checked:
	if a.me.ID != "sec_B" || a.me.Name != "UserB" {
		t.Fatalf("slow A overwrote B's me: %+v", a.me)
	}
	if a.mine == nil || a.mine["作品"].authorID != "sec_B" {
		t.Fatalf("slow A overwrote B's mine: %+v", a.mine)
	}
	if len(a.follows) != 1 || a.follows[0].ID != "fB" {
		t.Fatalf("slow A overwrote B's follows: %+v", a.follows)
	}
	_ = dy.User{}
}

func TestSuggestSlowResponseDoesNotOverwriteNewQuery(t *testing.T) {
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	var startOldOnce, releaseOldOnce sync.Once
	releaseOldFn := func() { releaseOldOnce.Do(func() { close(releaseOld) }) }

	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("keyword") == "old" { // not RawQuery: its random msToken and a_bogus may hold "old" too
			startOldOnce.Do(func() { close(oldStarted) })
			select {
			case <-releaseOld:
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`{"status_code":0,"sug_list":[{"content":"old-sug"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status_code":0,"sug_list":[{"content":"new-sug"}]}`))
	})
	t.Cleanup(releaseOldFn)

	a := &app{
		c:      c,
		posted: make(chan func(), 32),
	}
	t.Cleanup(a.cancelSuggestions)

	a.query = "old"
	a.suggest()
	// Wait for debounce (300ms) to fire and launch the network request for "old".
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		case <-oldStarted:
			goto oldInFlight
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("old suggest network request did not start")

oldInFlight:
	// User types "new" while "old" request is still in flight.
	a.query = "new"
	a.suggest()
	waitPostedUntil(t, a, func() bool { return a.sugFor == "new" })
	if !slices.Equal(a.sugs, []string{"new-sug"}) {
		t.Fatalf("new sugs=%v, want [new-sug]", a.sugs)
	}

	// Now slow "old" response arrives; it must NOT overwrite "new".
	releaseOldFn()
	wait := time.After(150 * time.Millisecond)
	for {
		select {
		case fn := <-a.posted:
			fn()
		case <-wait:
			goto done
		}
	}
done:
	if a.sugFor != "new" || !slices.Equal(a.sugs, []string{"new-sug"}) {
		t.Fatalf("slow suggest overwrote new query: sugFor=%q sugs=%v", a.sugFor, a.sugs)
	}
}
