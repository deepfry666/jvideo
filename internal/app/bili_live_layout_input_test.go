package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
)

func TestBiliLiveWideWindowProportionsAndDanmakuBand(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.livePlayURLFn = func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
		return bili.LivePlayback{
			RoomID:       roomID,
			LiveStatus:   1,
			Quality:      10000,
			QualityLabel: "原画",
			URLs:         []string{"https://live.example/a.flv"},
		}, nil
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 777, Title: "宽屏比例测试直播", UName: "主播甲", AreaName: "无畏契约"})
	waitUntil(t, a, tt, "live playing", func() bool {
		return a.bili.live != nil && a.bili.live.pl.vp != nil && !a.bili.live.loading
	})

	// 2560x1392 maximized desktop window should use the wide feed inset rather
	// than the legacy 1500px cap, keeping the live stage near 16:9 instead of
	// a narrow tall square with giant white side margins and black letterbox bars.
	tt.SetSize(2560, 1392)
	tt.Frame()
	tt.Frame()

	shareBtn, ok := tt.Access("复制直播间链接")
	if !ok {
		t.Fatalf("live header share button missing; texts=%q", tt.Texts())
	}
	headTitle, ok := tt.Access("主播甲")
	if !ok {
		t.Fatalf("live header anchor missing; texts=%q", tt.Texts())
	}
	// Left edge should be near contentLeft + biliFeedInset(2560) (~124px), not ~574px.
	if headTitle.Bounds.X > 220 {
		t.Fatalf("live room overly inset at 2560px: left X=%v (expected <= 220)", headTitle.Bounds.X)
	}
	// Right edge of main live column (where share/follow buttons live) should extend past 1900px.
	if shareBtn.Bounds.X < 1800 {
		t.Fatalf("live main column too narrow at 2560px: shareBtn.X=%v (expected >= 1800)", shareBtn.Bounds.X)
	}

	// 1920x1032 maximized window should also use the wide inset (~108px left, main column > 1300px).
	tt.SetSize(1920, 1032)
	tt.Frame()
	tt.Frame()
	shareBtn1080, ok := tt.Access("复制直播间链接")
	if !ok {
		t.Fatalf("live header share button missing at 1920px")
	}
	if shareBtn1080.Bounds.X < 1200 {
		t.Fatalf("live main column too narrow at 1920px: shareBtn.X=%v (expected >= 1200)", shareBtn1080.Bounds.X)
	}
}

func TestBiliLiveScreenClickDoesNotPause(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.livePlayURLFn = func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
		return bili.LivePlayback{
			RoomID:       roomID,
			LiveStatus:   1,
			Quality:      10000,
			QualityLabel: "原画",
			URLs:         []string{"https://live.example/a.flv"},
		}, nil
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.now = tt.Now
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 889, Title: "点击测试直播", UName: "主播乙"})
	waitUntil(t, a, tt, "live playing", func() bool {
		return a.bili.live != nil && a.bili.live.pl.vp != nil && !a.bili.live.loading && !a.bili.live.paused
	})
	lp := a.bili.live
	tt.SetSize(1400, 860)
	tt.Frame()
	tt.Frame()

	const sx, sy = 480, 420

	// Wait for HUD controls to auto-hide while pointer rests on the stage.
	tt.Move(sx, sy)
	tt.Frame()
	tt.Advance(controlsHideAfter + 500*time.Millisecond)
	tt.Frame()
	if _, ok := tt.Access("暂停"); ok {
		t.Fatal("expected live HUD controls to hide after idle")
	}

	// Single click on the live video surface must NOT pause, and wakes HUD controls.
	tt.ClickAt(sx, sy)
	tt.Frame()
	tt.Frame()
	if lp.paused {
		t.Fatal("single click on Bili live video surface paused playback")
	}
	if _, ok := tt.Access("暂停"); !ok {
		t.Fatalf("single click on Bili live video surface did not wake HUD controls; texts=%q", tt.Texts())
	}

	// Double click on the live video surface toggles fullscreen while staying playing,
	// even when minor mouse drift (12 DIPs) resets the platform click counter to 1.
	tt.Advance(time.Second)
	tt.ClickAt(sx, sy)
	tt.Advance(80 * time.Millisecond)
	tt.ClickAt(sx+12, sy+4)
	tt.Frame()
	if lp.paused || !a.theater {
		t.Fatalf("double click with drift on Bili live stage: paused=%v theater=%v, want false/true", lp.paused, a.theater)
	}
	a.winFS = true // headless tester has no OS window callback; mirror OS fullscreen state
	tt.Advance(time.Second)
	tt.ClickAt(sx, sy)
	tt.Advance(80 * time.Millisecond)
	tt.ClickAt(sx+10, sy-5)
	tt.Frame()
	if lp.paused || a.theater {
		t.Fatalf("second double click with drift on Bili live stage: paused=%v theater=%v, want false/false", lp.paused, a.theater)
	}
	a.winFS = false

	// Bottom bar pause/play button still pauses and resumes playback.
	tt.Move(sx, sy)
	tt.Frame()
	if err := tt.Click("暂停"); err != nil {
		t.Fatalf("click live toolbar pause button: %v", err)
	}
	tt.Frame()
	if !lp.paused {
		t.Fatal("toolbar pause button did not pause Bili live")
	}

	// Single click on the live surface while paused must not unexpectedly resume.
	tt.Advance(time.Second)
	tt.ClickAt(sx, sy)
	tt.Advance(pictureDoubleClickDelay + 50*time.Millisecond)
	tt.Frame()
	if !lp.paused {
		t.Fatal("single click on paused Bili live surface unexpectedly resumed playback")
	}

	// Toolbar resume button resumes playback.
	if err := tt.Click("继续"); err != nil {
		t.Fatalf("click live toolbar resume button: %v", err)
	}
	tt.Frame()
	if lp.paused {
		t.Fatal("toolbar resume button did not resume Bili live")
	}
}

func TestLongVideoDoubleClickNeverPausesAndToleratesMouseDrift(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	a.now = tt.Now
	bp := a.bili.player
	tt.SetSize(1400, 860)
	tt.Frame()
	tt.Frame()

	const sx, sy = 480, 380

	// Tap 1 must not pause immediately while waiting for double-click disambiguation.
	tt.ClickAt(sx, sy)
	tt.Frame()
	if bp.paused {
		t.Fatal("first tap of double click paused playback immediately")
	}

	// Tap 2 with 12 DIP mouse drift (exceeding Windows SM_CXDOUBLECLK/2 = 2-3px)
	// must still enter fullscreen and never pause playback.
	tt.Advance(100 * time.Millisecond)
	tt.ClickAt(sx+12, sy+6)
	tt.Frame()
	if bp.paused || !a.theater {
		t.Fatalf("double click with drift into fullscreen: paused=%v theater=%v, want false/true", bp.paused, a.theater)
	}
	tt.Advance(pictureDoubleClickDelay + 50*time.Millisecond)
	tt.Frame()
	if bp.paused {
		t.Fatal("pending single click fired after double click entered fullscreen")
	}

	// Double click again (with drift) exits fullscreen without pausing.
	a.winFS = true
	tt.ClickAt(sx, sy)
	tt.Advance(90 * time.Millisecond)
	tt.ClickAt(sx-10, sy+8)
	tt.Frame()
	if bp.paused || a.theater {
		t.Fatalf("double click with drift out of fullscreen: paused=%v theater=%v, want false/false", bp.paused, a.theater)
	}
	a.winFS = false
	tt.Advance(pictureDoubleClickDelay + 50*time.Millisecond)
	tt.Frame()
	if bp.paused {
		t.Fatal("pending single click fired after double click exited fullscreen")
	}

	// Standalone single click pauses cleanly once pictureDoubleClickDelay elapses.
	tt.ClickAt(sx, sy)
	tt.Advance(pictureDoubleClickDelay + 50*time.Millisecond)
	tt.Frame()
	if !bp.paused {
		t.Fatal("single click on long video did not pause after double-click delay")
	}
}
