package app

import (
	"path/filepath"
	"testing"

	"douyin/internal/dy"
)

// A live stream keeps a volume of its own, videos theirs, and both are read
// back; a fixed volume is where every launch starts (#259).
func TestLiveVolume259(t *testing.T) {
	p := stub("推荐", 2)
	p.list[1].v.Live = &dy.Live{}
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	a.liveOwnVolume = true
	a.setVolume(0.8, false)
	show := func(i int, want float64) {
		t.Helper()
		p.idx = i
		a.syncLiveVolume()
		if a.volume != want || a.loudness() != want {
			t.Fatalf("at %d: volume %g, loudness %g, want %g", i, a.volume, a.loudness(), want)
		}
	}
	show(1, 0.8)
	a.setVolume(0.3, false)
	if s := a.current(); s.Volume != 0.8 || s.LiveVolume != 0.3 {
		t.Fatalf("saved over a live stream: videos %g, live %g", s.Volume, s.LiveVolume)
	}
	show(0, 0.8)
	show(1, 0.3)
	a.startupVolPct = 50
	a.saveSettings()
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	if next.volume != 0.5 || !next.liveOwnVolume {
		t.Fatalf("the next launch starts at %g, want 0.5", next.volume)
	}
	a.liveOwnVolume = false
	show(1, 0.8)
}

// 直播时不自动暂停 leaves a live stream on as the window is left, and pauses a video.
func TestBlurKeepsLive259(t *testing.T) {
	p := stub("推荐", 2)
	p.list[1].v.Live = &dy.Live{}
	a := withRoots(&app{pages: []*page{p}, blurAction: blurPause, blurKeepLive: true})
	p.idx = 1
	a.leaveAs(blurPause)
	if a.paused || a.pauseOnStreamOpen(true)() || !a.pauseOnOpen()() {
		t.Fatal("the live stream paused, or a video opening would not")
	}
	a.blurAutoPause, a.blurResume, p.idx = false, nil, 0
	a.paused = false
	a.leaveAs(blurPause)
	if !a.paused {
		t.Fatal("a video plays on")
	}
}

// 切换窗口时暂停 pauses the B 站 windows left, not the one in use (#260).
func TestBiliPauseOnSwitch260(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, bili: &biliApp{}})
	win := func(away bool) *biliWindow {
		bw := &biliWindow{app: a, awayOff: away, player: &biliPlayer{pl: players{vp: &fakeHGVideoPlayer{playing: true}}}}
		a.bili.windows = append(a.bili.windows, bw)
		return bw
	}
	left, used := win(true), win(false)
	a.pauseLeftBiliWindows()
	if !left.player.paused || used.player.paused {
		t.Fatalf("left paused %v, in use paused %v", left.player.paused, used.player.paused)
	}
}
