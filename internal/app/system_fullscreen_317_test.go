package app

import (
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"

	"github.com/egoist/mygo/ui"
)

// #317: in a window the user made full screen, the player's 全屏 has the
// video fill it, and leaving 全屏 by the button or Escape keeps the window
// full screen. A window the player made full screen goes back with it.
func TestSystemFullScreen317PlayerButton(t *testing.T) {
	t.Parallel()
	for _, system := range []bool{true, false} {
		for _, way := range []string{"button", "escape"} {
			t.Run(onOff(system, "system full screen/", "window/")+way, func(t *testing.T) {
				t.Parallel()
				a, tt := newBiliPlayingApp(t, &stubBiliService{})
				tt.SetSize(1400, 860)
				a.winFS = system
				press := func(name string) {
					t.Helper()
					tt.Move(500, 300)
					tt.Move(510, 300)
					tt.Frame()
					if err := tt.Click(name); err != nil {
						t.Fatalf("%s: %v in %q", name, err, tt.Texts())
					}
					tt.Frame()
				}
				press("全屏")
				if !a.theater || !a.fullScreen() {
					t.Fatalf("全屏: theater %v, full screen %v, want both", a.theater, a.fullScreen())
				}
				if way == "button" {
					press("退出全屏")
				} else {
					tt.Key(0, ui.KeyEscape)
					tt.Frame()
				}
				if a.theater || a.fullScreen() != system {
					t.Fatalf("after leaving: theater %v, full screen %v, want false, %v", a.theater, a.fullScreen(), system)
				}
			})
		}
	}
}

// #317: 网页全屏 in the user's full-screen window fills it and comes back
// without taking the window out, and is not what 全屏 later goes back to.
func TestSystemFullScreen317Theater(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, winFS: true, theaterPrev: true})
	a.toggleTheater()
	if !a.theater || !a.fullScreen() {
		t.Fatalf("网页全屏: theater %v, full screen %v", a.theater, a.fullScreen())
	}
	a.toggleFullScreen()
	if a.theater || !a.fullScreen() {
		t.Fatalf("退出全屏: theater %v, full screen %v", a.theater, a.fullScreen())
	}
}

// #317 with #281: in the user's full-screen window Escape closes the panel
// beside the video, then leaves 全屏, and never the window's full screen.
func TestSystemFullScreen317EscapeClosesPanelFirst(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 1)
	p.list[0].v = dy.Video{ID: "v0", Author: "作者", AuthorID: "sec-a", Comments: 1}
	a := withRoots(&app{pages: []*page{p}, winFS: true})
	tt := newTester(a)
	tt.SetSize(1280, 820)
	a.toggleFullScreen()
	tt.Frame()
	tt.Move(400, 300)
	tt.Move(410, 300)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	r := railButton(t, tt, "评论")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if a.sheet == nil {
		t.Fatalf("评论 did not open: %q", tt.Texts())
	}
	for i, want := range []struct{ sheet, theater bool }{{false, true}, {false, false}} {
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if (a.sheet != nil) != want.sheet || a.theater != want.theater || !a.fullScreen() {
			t.Fatalf("Escape %d: panel %v, theater %v, full screen %v", i+1, a.sheet != nil, a.theater, a.fullScreen())
		}
	}
}

// #317: going to another mode and back restores the video's 全屏 and leaves
// the user's full-screen window alone, playing or not. 网易云音乐 has no
// picture to fill the window with.
func TestSystemFullScreen317ModeSwitch(t *testing.T) {
	t.Parallel()
	for _, other := range []appMode{modeDouyin, modeNetease} {
		a, _ := edgeHGPlaying(t)
		a.winFS = true
		a.switchMode(other)
		checkModeView(t, a, other, true, false)
		a.switchMode(modeHongguo)
		checkModeView(t, a, modeHongguo, true, false)
		a.toggleFullScreen()
		a.switchMode(other)
		checkModeView(t, a, other, true, false)
		a.switchMode(modeHongguo)
		checkModeView(t, a, modeHongguo, true, true)
		a.hgStopPlayer()
		checkModeView(t, a, modeHongguo, true, false)

		// One the player took goes back with it.
		a.winFS = false
		a.setFullScreen(true)
		a.switchMode(other)
		checkModeView(t, a, other, false, false)
	}
}

// #317: 小窗 takes the video out of 全屏, not the window out of the user's.
func TestSystemFullScreen317Pip(t *testing.T) {
	t.Parallel()
	for _, system := range []bool{true, false} {
		a, _ := newBiliPlayingApp(t, &stubBiliService{})
		a.newPip = (&pipOpener{}).open
		a.winFS = system
		a.toggleFullScreen()
		a.biliSetPip(true)
		if !a.pipOn || a.theater || a.fullScreen() != system {
			t.Fatalf("system %v, 小窗: on %v, theater %v, full screen %v", system, a.pipOn, a.theater, a.fullScreen())
		}
	}
}

// #317: 分屏 opens and closes in the user's full-screen window, which stays.
func TestSystemFullScreen317Split(t *testing.T) {
	t.Parallel()
	a, tt := edgeHGPlaying(t)
	a.winFS = true
	a.splitOpen()
	tt.Frame()
	if !a.split.on || !a.fullScreen() {
		t.Fatalf("分屏: on %v, full screen %v", a.split.on, a.fullScreen())
	}
	a.toggleFullScreen()
	if !a.theater || !a.fullScreen() {
		t.Fatalf("全屏 in 分屏: theater %v, full screen %v", a.theater, a.fullScreen())
	}
	a.setFullScreen(false)
	a.splitClose()
	tt.Frame()
	if a.theater || !a.fullScreen() {
		t.Fatalf("after 分屏: theater %v, full screen %v", a.theater, a.fullScreen())
	}
}

// #317: 小竖屏 sizes the window, so it takes it out of any full screen, and
// comes back to a page the user had, or to the 网页全屏 the player had.
func TestSystemFullScreen317Portrait(t *testing.T) {
	t.Parallel()
	for _, system := range []bool{true, false} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, winFS: system})
		a.toggleTheater()
		if !system {
			a.toggleFullScreen()
		}
		a.enterPortrait()
		if !a.portrait || a.fullScreen() || a.tookScreen {
			t.Fatalf("system %v, 小竖屏: on %v, full screen %v, took it %v", system, a.portrait, a.fullScreen(), a.tookScreen)
		}
		a.exitPortrait()
		if a.theater == system {
			t.Fatalf("system %v, out of 小竖屏: theater %v", system, a.theater)
		}
	}

	// 全屏 leaves 小竖屏 for the whole screen, also where the user has just
	// made the 小竖屏 window full screen.
	for _, system := range []bool{true, false} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
		a.enterPortrait()
		a.winFS = system
		a.toggleFullScreen()
		if a.portrait || !a.theater || !a.fullScreen() {
			t.Fatalf("system %v, 全屏 from 小竖屏: portrait %v, theater %v, full screen %v", system, a.portrait, a.theater, a.fullScreen())
		}
		a.toggleFullScreen()
		if a.theater || a.fullScreen() != system {
			t.Fatalf("system %v, 退出全屏: theater %v, full screen %v", system, a.theater, a.fullScreen())
		}
	}
}

// #317: a B 站 window of its own does the same.
func TestSystemFullScreen317BiliWindow(t *testing.T) {
	t.Parallel()
	a, _, _ := newBiliTestApp(t, &stubBiliService{})
	a.switchMode(modeBili)
	a.setBiliWindowMode(biliWindowModeMulti)
	a.biliOpenVideo(bili.Video{AID: 1, BVID: "BV1fs0317001", Title: "独立窗口"})
	bw := a.bili.windows[0]
	for _, system := range []bool{true, false} {
		for _, leave := range []func(){bw.toggleFullScreen, func() { bw.setFullScreen(false) }} {
			bw.winFS = system
			bw.toggleFullScreen()
			if !bw.theater || !bw.fullScreen() {
				t.Fatalf("system %v, 全屏: theater %v, full screen %v", system, bw.theater, bw.fullScreen())
			}
			leave()
			if bw.theater || bw.fullScreen() != system {
				t.Fatalf("system %v, after leaving: theater %v, full screen %v", system, bw.theater, bw.fullScreen())
			}
		}
	}
}
