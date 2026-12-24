package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hg"

	"github.com/egoist/mygo/ui"
)

func middleClickAt(tt *ui.Tester, x, y float32) {
	tt.PressButton(2, x, y)
	tt.ReleaseButton(2, x, y)
}

// #963: the right button set to 切换网页全屏 and the middle button to
// 切换全屏 each do theirs on the picture, the bar's buttons keep their own
// clicks, and a button set to 无 is left alone.
func TestPictureRightTheaterMiddleFullScreen(t *testing.T) {
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID,
				Duration:  time.Minute,
				ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams:   []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}},
			}, nil
		},
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	eps := []hg.Episode{{ID: "ep-1", Index: 1, Duration: time.Minute}, {ID: "ep-2", Index: 2, Duration: time.Minute}}
	a.hgOpenPlayer(hg.Series{ID: "ser-963b", Title: "中键全屏剧", EpisodeCount: len(eps)}, eps, 0)
	waitUntil(t, a, tt, "ep-1 ready", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	tt.Move(400, 300)
	tt.Frame()
	full, ok := tt.Find("全屏")
	if !ok {
		t.Fatalf("no 全屏 button: %q", tt.Texts())
	}
	px, py := full.X-200, full.Y-150

	middleClickAt(tt, px, py)
	tt.Frame()
	if a.fullScreen() || a.theater {
		t.Fatalf("middle click at 无: fullScreen %v theater %v", a.fullScreen(), a.theater)
	}

	a.rightClick = pictureTheater
	a.middleClick = pictureFullScreen
	tt.RightClickAt(px, py)
	tt.Frame()
	if !a.theater || a.fullScreen() || len(tt.Menu()) != 0 {
		t.Fatalf("right click: theater %v fullScreen %v menu %q, want 网页全屏 alone", a.theater, a.fullScreen(), tt.Menu())
	}
	tt.RightClickAt(px, py)
	tt.Frame()
	if a.theater || a.fullScreen() {
		t.Fatalf("second right click: theater %v fullScreen %v, want both off", a.theater, a.fullScreen())
	}

	middleClickAt(tt, px, py)
	tt.Frame()
	if !a.fullScreen() || a.autoScroll.on() {
		t.Fatalf("middle click: fullScreen %v autoscroll %v", a.fullScreen(), a.autoScroll.on())
	}
	tt.Move(px, py)
	tt.Frame()
	next, ok := tt.Find("下一集")
	if !ok {
		t.Fatalf("no 下一集 button: %q", tt.Texts())
	}
	middleClickAt(tt, next.X+next.W/2, next.Y+next.H/2)
	tt.Frame()
	if !a.fullScreen() {
		t.Fatal("a middle click on the bar's 下一集 left full screen")
	}
	middleClickAt(tt, px, py)
	tt.Frame()
	if a.fullScreen() {
		t.Fatal("second middle click did not leave full screen")
	}
}

// #963: on 抖音 the playing picture takes the right button's 网页全屏, while
// a cover card's right click still opens its preview (#917).
// #963: with MyBili's own right-click action (#361) set, the right button is
// MyBili's; the middle button still does the global choice.
func TestPictureMiddleClickWithBiliRightAction(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1400, 860)
	tt.Frame()
	bp := a.bili.player
	full, ok := tt.Find("全屏")
	if !ok {
		t.Fatalf("no 全屏 button: %q", tt.Texts())
	}
	x, y := full.X-200, full.Y-150
	a.rightClick = pictureTheater
	a.middleClick = pictureFullScreen
	bp.drawerOpen = false
	a.biliRight = [2]biliRightAction{biliRightComments, biliRightNone}

	tt.RightClickAt(x, y)
	tt.Frame()
	if a.theater || !bp.drawerOpen {
		t.Fatalf("right click with B 站's action: theater %v comments %v", a.theater, bp.drawerOpen)
	}
	middleClickAt(tt, x, y)
	tt.Frame()
	if !a.fullScreen() {
		t.Fatal("middle click on the B 站 picture did not go full screen")
	}
}

// #963: on 聚合直播 the right button's 网页全屏 fills the window with the
// room and back.
// #963: a settings.json from before the choice, with rightClickFullScreen
// on, keeps the right button at 切换全屏, and a choice made since wins.
// #963: both choices made in 设置 → 播放与弹幕 survive a restart, and the
// file still tells an older build the right button goes full screen.
