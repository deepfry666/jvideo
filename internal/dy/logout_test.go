package dy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type channelCookieWeb struct {
	cookies     []Cookie
	readStarted chan struct{}
	releaseRead chan struct{}
}

func (w *channelCookieWeb) Eval(context.Context, string) ([]byte, error) { return nil, nil }
func (w *channelCookieWeb) Load(context.Context, string, bool) error     { return nil }
func (w *channelCookieWeb) Cookies() ([]Cookie, error) {
	if w.readStarted != nil {
		close(w.readStarted)
	}
	if w.releaseRead != nil {
		<-w.releaseRead
	}
	return w.cookies, nil
}

func TestLogoutBlocksLateSyncCookies(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	oldCookies := []Cookie{{Name: "sessionid", Value: "old_session"}, {Name: "ttwid", Value: "old_ttwid"}}
	if err := c.SaveCookies(oldCookies); err != nil {
		t.Fatal(err)
	}

	w := &channelCookieWeb{
		cookies:     oldCookies,
		readStarted: make(chan struct{}),
		releaseRead: make(chan struct{}),
	}
	c.SetWeb(w)

	done := make(chan struct{})
	go func() {
		c.SyncCookies()
		close(done)
	}()

	select {
	case <-w.readStarted:
	case <-time.After(time.Second):
		t.Fatal("SyncCookies did not start reading cookies")
	}

	if err := c.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	close(w.releaseRead)

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SyncCookies did not finish")
	}

	if got := c.cookies().cookie; got != "" {
		t.Fatalf("late SyncCookies restored memory login: %q", got)
	}
	file, err := (&Client{}).cookieFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("late SyncCookies rewrote cookies.json: stat err=%v", err)
	}
}

func TestLogoutBlocksSubsequentSyncCookies(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	oldCookies := []Cookie{{Name: "sessionid", Value: "old_session"}}
	if err := c.SaveCookies(oldCookies); err != nil {
		t.Fatal(err)
	}
	c.SetWeb(&fakeWeb{cookies: oldCookies})

	if err := c.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	c.SyncCookies()

	if got := c.cookies().cookie; got != "" {
		t.Fatalf("SyncCookies after Logout restored memory login: %q", got)
	}
	file, err := (&Client{}).cookieFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SyncCookies after Logout rewrote cookies.json: stat err=%v", err)
	}
}

func TestLogoutRemoveErrorStillClearsMemory(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	oldCookies := []Cookie{{Name: "sessionid", Value: "keep_out"}}
	if err := c.SaveCookies(oldCookies); err != nil {
		t.Fatal(err)
	}
	file, err := (&Client{}).cookieFilePath()
	if err != nil {
		t.Fatal(err)
	}
	// Replace cookies.json with a non-empty directory so os.Remove fails reliably.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(file, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.SetWeb(&fakeWeb{cookies: oldCookies})

	if err := c.Logout(); err == nil {
		t.Fatal("expected Logout to return file removal error")
	}
	if got := c.cookies().cookie; got != "" {
		t.Fatalf("Logout remove error left memory login: %q", got)
	}
	c.SyncCookies()
	if got := c.cookies().cookie; got != "" {
		t.Fatalf("SyncCookies restored memory login after failed Logout remove: %q", got)
	}
}

func TestLogoutOfflineAndReloginAllowsSyncAgain(t *testing.T) {
	setIsolatedConfigDir(t)
	blockDefaultNetwork(t)

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]Cookie{{Name: "sessionid", Value: "first"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Logout(); err != nil {
		t.Fatalf("offline Logout: %v", err)
	}

	w := &fakeWeb{cookies: []Cookie{{Name: "sessionid", Value: "stale_from_page"}}}
	c.SetWeb(w)
	c.SyncCookies()
	if got := c.cookies().cookie; got != "" {
		t.Fatalf("SyncCookies before relogin restored cookies: %q", got)
	}

	// Explicit login via SaveCookies clears loggedOut state.
	if err := c.SaveCookies([]Cookie{{Name: "sessionid", Value: "second"}}); err != nil {
		t.Fatalf("relogin SaveCookies: %v", err)
	}
	if got := c.cookies().cookie; got != "sessionid=second" {
		t.Fatalf("after relogin cookies=%q, want sessionid=second", got)
	}

	// Subsequent SyncCookies works again.
	w.cookies = []Cookie{{Name: "sessionid", Value: "second_renewed"}}
	c.SyncCookies()
	if got := c.cookies().cookie; got != "sessionid=second_renewed" {
		t.Fatalf("SyncCookies after relogin=%q, want sessionid=second_renewed", got)
	}
}
