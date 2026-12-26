package app

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// #1567: with 播完移出 on, a video played through from 稍后再看 leaves it, a
// video of parts only after its last. 连播 goes on as before, and with it off
// the player stays where it ended. Off, which it is at first, nothing leaves.
func TestBiliWatchLater1567DropsPlayed(t *testing.T) {
	t.Parallel()
	wl := makeBiliTestVideos("dp", 5)
	svc := newBiliPlaylistTestService(wl, nil, map[string][]bili.Page{
		wl[1].BVID: {
			{CID: wl[1].CID, Index: 1, Part: "第一P", Duration: time.Minute},
			{CID: wl[1].CID + 100, Index: 2, Part: "第二P", Duration: time.Minute},
		},
	})
	var mu sync.Mutex
	var removed []int64
	svc.remWatchLaterFn = func(_ context.Context, aid int64) error {
		mu.Lock()
		defer mu.Unlock()
		removed = append(removed, aid)
		return nil
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.Frame()
	waitUntil(t, a, tt, "auth checked", func() bool { return a.bili.authChecked && a.bili.signedIn })
	a.biliOpenMineTab(biliMineTabWatchLater)
	waitUntil(t, a, tt, "watch later loaded", func() bool { return a.bili.mine.watchLaterLoaded })
	tt.Frame()

	a.biliAutoNextOff = false
	playing := func(v bili.Video, part int) {
		t.Helper()
		waitUntil(t, a, tt, v.Title, func() bool {
			bp := a.bili.player
			return bp != nil && bp.detailLoaded && bp.video.BVID == v.BVID && bp.partIdx == part && bp.pl.vp != nil
		})
	}
	finish := func() { a.biliFinish(a.bili.player, time.Minute, time.Minute) }
	left := func(want ...bili.Video) {
		t.Helper()
		waitUntil(t, a, tt, "the removal answered", func() bool { return len(a.bili.watchLaterBusy) == 0 })
		same := func(got []bili.Video) bool {
			return slices.EqualFunc(got, want, func(x, y bili.Video) bool { return x.BVID == y.BVID })
		}
		if got := a.bili.mine.watchLater; !same(got) || !same(a.bili.player.playlist.items) {
			t.Fatalf("稍后再看 keeps %d videos, 播放列表 %d, want %d", len(got), len(a.bili.player.playlist.items), len(want))
		}
	}

	click(t, tt, wl[0].Title)
	playing(wl[0], 0)
	finish() // 播完移出 is off
	playing(wl[1], 0)
	left(wl...)

	a.biliPop()
	tt.Frame()
	click(t, tt, "播完移出")
	tt.Frame()
	shot(t, tt, "1567-watchlater.png")
	click(t, tt, wl[1].Title)
	playing(wl[1], 0)
	finish()
	playing(wl[1], 1)
	left(wl...) // its second part is still to come
	finish()
	playing(wl[2], 0)
	left(wl[0], wl[2], wl[3], wl[4])

	a.biliAutoNextOff = true
	finish()
	left(wl[0], wl[3], wl[4])
	tt.Frame()
	if bp := a.bili.player; bp.video.BVID != wl[2].BVID || !bp.finished {
		t.Fatalf("连播 off, the player went on to %s", bp.video.Title)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(removed, []int64{wl[1].AID, wl[2].AID}) {
		t.Fatalf("removed %v", removed)
	}

	flushTestSettings(t, a)
	again := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	again.loadSettings(a.settingsFile)
	if !again.settingsSave.biliWatchLaterDrop {
		t.Fatal("播完移出 is forgotten")
	}
}

// A window of its own plays through 稍后再看 the same way, and every other
// 播放列表 of it, the main window's among them, drops the video too.
func TestBiliWatchLater1567ChildWindow(t *testing.T) {
	t.Parallel()
	wl := makeBiliTestVideos("cw", 3)
	svc := newBiliPlaylistTestService(wl, nil, nil)
	svc.remWatchLaterFn = func(context.Context, int64) error { return nil }
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.Frame()
	waitUntil(t, a, tt, "auth checked", func() bool { return a.bili.authChecked && a.bili.signedIn })
	a.biliOpenMineTab(biliMineTabWatchLater)
	waitUntil(t, a, tt, "watch later loaded", func() bool { return a.bili.mine.watchLaterLoaded })
	a.settingsSave.biliWatchLaterDrop = true

	a.biliOpenWatchLaterPlaylist(wl, 1, biliPlayOrderSeq) // the main window's player
	mainBP := a.bili.player
	a.setBiliWindowMode(biliWindowModeMulti)
	a.biliOpenWatchLaterPlaylist(wl, 0, biliPlayOrderSeq)
	if len(a.bili.windows) != 1 {
		t.Fatalf("%d windows of their own, want 1", len(a.bili.windows))
	}
	w := a.bili.windows[0]
	wt := newBiliWinTester(w, 1180, 720)
	playing := func(v bili.Video) func() bool {
		return func() bool {
			bp := w.player
			return bp != nil && bp.detailLoaded && bp.video.BVID == v.BVID && bp.pl.vp != nil && len(a.bili.watchLaterBusy) == 0
		}
	}
	waitMultiWin(t, a, []*ui.Tester{tt, wt}, "video 1 in its window", playing(wl[0]))
	a.biliFinish(w.player, time.Minute, time.Minute)
	waitMultiWin(t, a, []*ui.Tester{tt, wt}, "video 2 in the window", playing(wl[1]))
	for what, got := range map[string][]bili.Video{"稍后再看": a.bili.mine.watchLater, "the window": w.player.playlist.items, "the main window": mainBP.playlist.items} {
		if len(got) != 2 || got[0].BVID != wl[1].BVID {
			t.Fatalf("%s keeps %d videos", what, len(got))
		}
	}
	if mainBP.playlist.pos != 0 || mainBP.video.BVID != wl[1].BVID {
		t.Fatalf("the main window is at %d, playing %s", mainBP.playlist.pos, mainBP.video.Title)
	}
}
