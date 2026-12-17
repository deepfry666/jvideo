package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/hub"
	"github.com/egoist/mygo/ui"
)

func checkModeView(t *testing.T, a *app, mode appMode, full, theater bool) {
	t.Helper()
	if a.mode != mode || a.fullScreen() != full || a.theater != theater {
		t.Fatalf("got %v fullscreen=%v theater=%v, want %v fullscreen=%v theater=%v", a.mode, a.fullScreen(), a.theater, mode, full, theater)
	}
}

func TestModeMemoryDouyinHongguo(t *testing.T) {
	a, tt := edgeHGPlaying(t)
	hp := a.hg.player
	hp.pl.vp.(*fakeHGVideoPlayer).setPos(37 * time.Second)
	a.hgTogglePlay()
	a.switchMode(modeDouyin)
	p := stub("视频", 2)
	p.idx = 1
	a.pages = append(a.pages, p)
	s := p.list[1]
	s.v.ID = "second"
	ready(t, s)
	s.dec = &paced{}
	s.dec.done.Store(int64(23 * time.Second))
	a.paused = true
	a.setFullScreen(true)
	a.switchMode(modeHongguo)
	checkModeView(t, a, modeHongguo, false, false)
	if s.vp != nil {
		t.Fatal("Douyin player still open")
	}
	waitUntil(t, a, tt, "Hongguo reopened", func() bool { return hp.pl.vp != nil })
	if !hp.paused || hp.pl.vp.Playing() || hp.currentPos() != 37*time.Second {
		t.Fatalf("Hongguo returned paused=%v at %v", hp.paused, hp.currentPos())
	}
	a.switchMode(modeDouyin)
	checkModeView(t, a, modeDouyin, true, true)
	if a.cur() != p || p.list[p.idx].v.ID != "second" || s.at() != 23*time.Second || !a.paused || hp.pl.vp != nil {
		t.Fatal("lost Douyin page, selection, position or pause, or Hongguo still open")
	}
	a.switchMode(modeHongguo)
	a.theaterPrev = true
	a.setFullScreen(true)
	a.switchMode(modeDouyin)
	checkModeView(t, a, modeDouyin, true, true)
	if a.theaterPrev {
		t.Fatal("inherited Hongguo's fullscreen toggle destination")
	}
	a.switchMode(modeHongguo)
	checkModeView(t, a, modeHongguo, true, true)
	if !a.theaterPrev {
		t.Fatal("lost Hongguo's theater before fullscreen")
	}
}

func TestModeMemoryEdgeAndShortcut(t *testing.T) {
	a, tt := edgeHGPlaying(t)
	a.setFullScreen(true)
	settleEdge(tt)
	edgeOut(tt)
	restOn(t, tt, "其他模式")
	if err := tt.Click("切换到 " + modeTitle(modeDouyin)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	checkModeView(t, a, modeDouyin, false, false)
	a.setFullScreen(true)
	tt.Key(0, ui.KeyM)
	tt.Frame()
	checkModeView(t, a, modeHongguo, true, true)
}

func TestModeMemoryTheaterFullscreenAndExplicitSearch(t *testing.T) {
	a, tt := edgeHGPlaying(t)
	a.setFullScreen(true)
	a.switchMode(modeDouyin)
	checkModeView(t, a, modeDouyin, false, false)
	a.bili = &biliApp{stack: []*biliPage{{kind: biliPagePlayer}}, player: &biliPlayer{}}
	a.switchMode(modeBili)
	a.theater = true
	a.switchMode(modeHongguo)
	checkModeView(t, a, modeHongguo, true, true)
	waitUntil(t, a, tt, "Hongguo reopened", func() bool { return a.hg.player.pl.vp != nil })
	a.switchMode(modeBili)
	checkModeView(t, a, modeBili, false, true)
	a.switchMode(modeDouyin)
	checkModeView(t, a, modeDouyin, false, false)
	a.bili.stack = nil
	a.switchMode(modeBili)
	checkModeView(t, a, modeBili, false, false)
	a.hubOpenNative(hub.Hongguo, "other dramas")
	checkModeView(t, a, modeHongguo, false, false)
	if a.hg.top() == nil || a.hg.top().kind != hgPageSearch {
		t.Fatal("search did not open")
	}
}

func TestModeMemoryBrowseAndSplit(t *testing.T) {
	a, _ := edgeHGPlaying(t)
	a.setFullScreen(true)
	a.switchMode(modeDouyin)
	a.split.on = true
	a.split.setSide(modeHongguo)
	a.splitSwap()
	checkModeView(t, a, modeHongguo, false, false)
	if a.split.side != modeNone || a.hg.player == nil {
		t.Fatal("split swap lost the player or pinned Douyin")
	}
	a.splitClose()
	a.switchMode(modeDouyin)
	a.setFullScreen(true)
	a.switchMode(modeHongguo)
	a.feed.grid = true
	a.switchMode(modeDouyin)
	checkModeView(t, a, modeDouyin, false, false)
}

func TestModeMemoryNonVideoModes(t *testing.T) {
	a, _ := edgeHGPlaying(t)
	a.setFullScreen(true)
	for _, m := range []appMode{modeNetease, modeFanqie} {
		a.switchMode(m)
		checkModeView(t, a, m, false, false)
		a.setFullScreen(true)
		a.switchMode(modeHongguo)
		checkModeView(t, a, modeHongguo, true, true)
		a.switchMode(m)
		checkModeView(t, a, m, false, false)
	}
}

func TestModeMemoryBiliLiveAndLocal(t *testing.T) {
	a, tt, _ := newBiliTestApp(t, &stubBiliService{})
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 123})
	lp := a.bili.live
	waitUntil(t, a, tt, "live playing", func() bool { return lp.pl.vp != nil })
	a.theater = true
	a.switchMode(modeDouyin)
	if lp.pl.vp != nil {
		t.Fatal("live stream still open")
	}
	a.switchMode(modeBili)
	checkModeView(t, a, modeBili, false, true)
	waitUntil(t, a, tt, "live reopened", func() bool { return lp.pl.vp != nil && lp.pl.vp.Playing() })
	path := filepath.Join(t.TempDir(), "offline.mp4")
	if err := os.WriteFile(path, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}
	a.biliPlayLocalFile(path, "offline", "", "local")
	bp := a.bili.player
	waitUntil(t, a, tt, "local playing", func() bool { return bp.pl.vp != nil })
	bp.pl.vp.(*fakeHGVideoPlayer).setPos(18 * time.Second)
	a.biliTogglePlay()
	a.setFullScreen(true)
	a.switchMode(modeDouyin)
	a.switchMode(modeBili)
	checkModeView(t, a, modeBili, true, true)
	waitUntil(t, a, tt, "local reopened", func() bool { return bp.pl.vp != nil })
	if bp.pl.vp.Playing() || bp.currentPos() != 18*time.Second {
		t.Fatalf("local returned playing=%v at %v", bp.pl.vp.Playing(), bp.currentPos())
	}
}
