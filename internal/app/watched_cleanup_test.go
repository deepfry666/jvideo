package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
)

func waitPostedUntil(t *testing.T, a *app, want func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if want() {
			return
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !want() {
		t.Fatal("timed out waiting for posted callbacks")
	}
}

func TestWatchedTrayHibernateThenFlushRemovesFileNoReplay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	var sent []string
	a := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched: func(id, uid string, _ int) error {
			sent = append(sent, id)
			return nil
		},
	}

	// Watch v1, hibernate to tray (writes watched.json), then wake and flush.
	a.markWatched(dy.Video{ID: "v1", AuthorUID: "u1"})
	a.keepWatched()
	if _, err := os.Stat(a.watchedFile()); err != nil {
		t.Fatalf("expected watched.json after tray keepWatched: %v", err)
	}

	a.sendWatchedNow()
	waitPostedUntil(t, a, func() bool { return a.telling == nil })
	if len(sent) != 1 || sent[0] != "v1" {
		t.Fatalf("sent=%v, want [v1]", sent)
	}
	if _, err := os.Stat(a.watchedFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("watched.json still exists after successful flush: err=%v", err)
	}

	// Clean quit with empty queue + relaunch must not replay v1.
	a.keepWatched()
	b := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched:  func(id, uid string, _ int) error { return nil },
	}
	b.resumeWatched("acct1")
	if b.watchTimer != nil {
		b.watchTimer.Stop()
	}
	if len(b.watched) != 0 {
		t.Fatalf("relaunch replayed already-sent watched videos: %+v", b.watched)
	}
}

func TestWatchedFlushSuccessRewritesRemainingOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	started := make(chan struct{})
	release := make(chan struct{})
	a := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched: func(id, uid string, _ int) error {
			if id == "v1" {
				close(started)
				<-release
			}
			return nil
		},
	}

	a.markWatched(dy.Video{ID: "v1", AuthorUID: "u1"})
	a.keepWatched()
	a.sendWatchedNow()
	<-started
	// Queue v2 while v1 is in flight.
	a.markWatched(dy.Video{ID: "v2", AuthorUID: "u2"})
	close(release)
	waitPostedUntil(t, a, func() bool { return a.telling == nil })
	if a.watchTimer != nil {
		a.watchTimer.Stop()
	}

	// Restart without sending v2: watched.json should contain ONLY v2, not v1.
	b := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched:  func(id, uid string, _ int) error { return nil },
	}
	b.resumeWatched("acct1")
	if b.watchTimer != nil {
		b.watchTimer.Stop()
	}
	if len(b.watched) != 1 || b.watched[0].ID != "v2" {
		t.Fatalf("expected only remaining v2 in watched.json, got %+v", b.watched)
	}
}

func TestWatchedFlushFailurePreservesFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched: func(id, uid string, _ int) error {
			return errors.New("network down")
		},
	}

	a.markWatched(dy.Video{ID: "v1", AuthorUID: "u1"})
	a.keepWatched()
	a.sendWatchedNow()
	waitPostedUntil(t, a, func() bool { return a.telling == nil })

	// Failed batch must NOT delete watched.json.
	if _, err := os.Stat(a.watchedFile()); err != nil {
		t.Fatalf("failed batch removed watched.json: %v", err)
	}
}

func TestWatchedUnknownAccountKeepDoesNotDeleteFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		posted:       make(chan func(), 32),
		sendWatched:  func(id, uid string, _ int) error { return nil },
	}
	a.markWatched(dy.Video{ID: "v1", AuthorUID: "u1"})
	a.watchTimer.Stop()
	a.keepWatched()

	// Next launch before loadAccount populates me.ID quits early: must NOT delete watched.json.
	earlyQuit := &app{settingsFile: file}
	earlyQuit.keepWatched()
	if _, err := os.Stat(earlyQuit.watchedFile()); err != nil {
		t.Fatalf("keepWatched with empty me.ID deleted watched.json: %v", err)
	}

	// Known account with empty queue DOES delete stale watched.json.
	knownEmpty := &app{settingsFile: file, me: dy.User{ID: "acct1"}}
	knownEmpty.keepWatched()
	if _, err := os.Stat(knownEmpty.watchedFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("keepWatched with known account and empty queue did not delete watched.json: %v", err)
	}
}

func TestWatchedLogoutRemovesFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	file := filepath.Join(dir, "settings.json")
	cleared := make(chan struct{})
	a := &app{
		signedIn:     true,
		me:           dy.User{ID: "acct1"},
		settingsFile: file,
		pages:        []*page{{title: "推荐"}},
		picks:        &page{title: "精选"},
		posted:       make(chan func(), 16),
		sendWatched:  func(id, uid string, _ int) error { return nil },
	}
	a.web.a = a
	a.web.clearCookiesFn = func() { close(cleared) }

	a.markWatched(dy.Video{ID: "v1", AuthorUID: "u1"})
	a.keepWatched()
	if _, err := os.Stat(a.watchedFile()); err != nil {
		t.Fatalf("expected watched.json before logout: %v", err)
	}

	a.logout()
	select {
	case <-cleared:
	case <-time.After(time.Second):
		t.Fatal("logout goroutine did not finish")
	}
	if _, err := os.Stat(a.watchedFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("logout did not remove watched.json: %v", err)
	}
}
