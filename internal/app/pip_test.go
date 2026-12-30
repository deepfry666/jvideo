package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

func TestPipTooltip(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	ready(t, a.feed.list[0])
	a.setPip(true)
	var bg, fg ui.Color
	pt := ui.NewTester(func(c *ui.Context) {
		a.pipView(c)
		bg, fg = c.Theme().Inverse, c.Theme().InverseText
	}, 480, 270)
	pt.Move(100, 200)
	pt.Frame()
	r, ok := pt.Find("取消置顶")
	if !ok {
		t.Fatal("pin button missing")
	}
	pt.Move(r.X+r.W/2, r.Y+r.H/2)
	pt.Advance(time.Second)
	pt.Frame()
	if !pt.HasText("取消置顶") {
		t.Fatal("hovering the pin did not show its tooltip")
	}
	brightness := func(c ui.Color) int { return (299*int(c.R) + 587*int(c.G) + 114*int(c.B)) / 1000 }
	if bg.A != 255 || fg.A != 255 || math.Abs(float64(brightness(bg)-brightness(fg))) < 150 {
		t.Fatalf("unreadable tooltip: background %v, text %v", bg, fg)
	}
}

// #1848: 抖音's 小窗 leaves the picture alone, the mouse gone too, while the
// pointer is on its upper half, and has its bar on the lower one; paused, it
// has the bar all over.
func TestPipUpperHalfShowsPictureAlone1848(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{480, 270}, {240, 135}, {135, 240}} {
		w, h := float32(size[0]), float32(size[1])
		p := stub("推荐", 2)
		ready(t, p.list[0])
		a := withRoots(&app{pages: []*page{p}})
		a.setPip(true)
		pt := newPipTester(a, size[0], size[1])
		see := func(where string, x, y float32, want bool) {
			t.Helper()
			pt.Move(x, y)
			pt.Frame()
			if _, bar := pt.Find("关闭小窗"); bar != want || (pt.Cursor() != ui.CursorNone) != want {
				t.Fatalf("%v, %s: bar %v, cursor %v; want them shown: %v", size, where, bar, pt.Cursor(), want)
			}
		}
		see("upper half", w/2, 10, false)
		see("lower half", w/2, h-20, true)
		top := h
		for _, label := range []string{"进度", "暂停"} {
			if r, ok := pt.Find(label); ok {
				top = min(top, r.Y+r.H/2)
			}
		}
		see("the top of the bar", w/2, top, true)
		see("upper half again", w/2, 10, false)
		pt.Scroll(w/2, 10, 0, 40)
		if p.idx != 1 {
			t.Fatalf("%v: the wheel over the picture alone did not go on", size)
		}
		a.paused = true
		see("paused", w/2, 11, true)
	}
}

func TestPipLoadingVideo(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 3)
	a := withRoots(&app{mode: modeDouyin, pages: []*page{p}})
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(240, 200)
	pt.Frame()
	if pt.HasText("在主窗口里") || !pt.HasText("正在加载…") {
		t.Fatalf("waiting for video: %q", pt.Texts())
	}
	if err := pt.Click("下一个"); err != nil || p.idx != 1 {
		t.Fatalf("next while loading: index %d, click: %v", p.idx, err)
	}
	pt.Key(0, ui.KeyDown)
	if p.idx != 2 {
		t.Fatal("↓ could not skip a loading video")
	}
	p.list = nil
	pt.Frame()
	if !pt.HasText("在主窗口里选一个视频播放") {
		t.Fatalf("empty feed: %q", pt.Texts())
	}
}

func TestPipSpeedHover(t *testing.T) {
	p := stub("推荐", 2)
	ready(t, p.list[0])
	a := withRoots(&app{pages: []*page{p}})
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(50, 200)
	pt.Frame()
	r, ok := pt.Find("倍速：1.0x")
	if !ok {
		t.Fatal("no speed button")
	}
	hover := func() {
		pt.Move(r.X+r.W/2, r.Y+r.H/2)
		pt.Frame()
		pt.Advance(250 * time.Millisecond)
		pt.Frame()
		if !pt.HasText("1.25x") {
			t.Fatalf("hover did not open the speed menu: %q", pt.Texts())
		}
	}
	hover()
	shot(t, pt, "pip-speed.png")
	pt.ClickAt(20, 20)
	pt.Frame()
	if a.paused || pt.HasText("1.25x") {
		t.Fatal("picture click should only dismiss the menu")
	}
	hover()
	pt.Move(20, 220)
	pt.Frame()
	pt.Advance(250 * time.Millisecond)
	pt.Frame()
	if pt.HasText("1.25x") {
		t.Fatal("moving away left the menu open")
	}
	hover()
	pt.Key(0, ui.KeyEscape)
	pt.Frame()
	if !a.pipOn || pt.HasText("1.25x") {
		t.Fatal("first Escape should only dismiss the menu")
	}
	pt.Key(0, ui.KeyEscape)
	if a.pipOn {
		t.Fatal("second Escape should leave PiP")
	}
}

func TestPipSpeed(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{360, 200}, {270, 480}, {240, 135}, {135, 240}} {
		w, h := size[0], size[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			p := stub("推荐", 2)
			ready(t, p.list[0])
			a := withRoots(&app{pages: []*page{p}})
			a.setPip(true)
			pt := ui.NewTester(a.pipView, w, h)
			pt.Move(50, float32(h)-20)
			pt.Frame()
			if r, ok := pt.Find("关闭小窗"); !ok || r.X+r.W > float32(w) {
				t.Fatalf("close button outside window: %+v", r)
			}
			click(t, pt, "倍速：1.0x")
			pt.Move(-1, -1)
			pt.Frame()
			if _, ok := pt.Find("回到主窗口"); !ok || a.playSpeed() != 1 {
				t.Fatal("opening the menu hid the controls or changed speed")
			}
			pt.ClickAt(3, 3)
			pt.Frame()
			if pt.HasText("2x") || a.paused {
				t.Fatal("clicking outside should only dismiss the menu")
			}
			for _, rate := range []float64{2, 1.5, 1.25, 0.75, 1} {
				a.setSpeed(a.mode, 1)
				pt.Move(50, float32(h)-20) // off the picture alone (#1848)
				pt.Frame()
				click(t, pt, "倍速：1.0x")
				pt.Advance(time.Second)
				pt.Frame()
				label := fmt.Sprintf("%gx", rate)
				item, ok := pt.AccessByRole(ui.RoleMenuItemRadio, label)
				r := item.Bounds
				if !ok || r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 ||
					r.X+r.W > float32(w) || r.Y+r.H > float32(h) || item.Checked != (rate == 1) {
					t.Fatalf("%s not visible or incorrectly checked: %+v", label, item)
				}
				pt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				pt.Frame()
				if a.paused || a.playSpeed() != rate || math.Float64frombits(a.speedBits.Load()) != rate || pt.HasText("2x") {
					t.Fatalf("select %s: paused=%v speed=%g texts=%q", label, a.paused, a.playSpeed(), pt.Texts())
				}
			}
			p.list[0].v.Live = &dy.Live{}
			pt.Frame()
			if _, ok := pt.Find("倍速：1.0x"); ok {
				t.Fatal("speed control on live video")
			}
		})
	}
}

func TestPipSpeedPlayers(t *testing.T) {
	t.Parallel()
	for _, mode := range []appMode{modeDouyin, modeHongguo, modeBili} {
		t.Run(mode.String(), func(t *testing.T) {
			a := withRoots(&app{mode: mode, pages: []*page{stub("推荐", 1)}})
			var vp *fakeHGVideoPlayer
			switch mode {
			case modeDouyin:
				ready(t, a.feed.list[0])
			case modeHongguo:
				vp = &fakeHGVideoPlayer{dur: time.Minute, playing: true}
				a.ensureHG()
				a.hg.stack = []*hgPage{{kind: hgPagePlayer}}
				a.hg.player = &hgPlayer{pl: players{vp: vp}}
			case modeBili:
				a, _ = biliPipApp(t)
				vp = a.bili.player.pl.vp.(*fakeHGVideoPlayer)
			}
			a.setPip(true)
			a.setSpeed(mode, 1.25)
			pt := ui.NewTester(a.pipView, 360, 220)
			pt.Move(100, 180)
			pt.Frame()
			click(t, pt, "倍速：1.25x")
			click(t, pt, "1.5x")
			checkRate := func(want float64) {
				t.Helper()
				rate, playing := math.Float64frombits(a.speedBits.Load()), !a.paused
				if vp != nil {
					vp.mu.Lock()
					rate, playing = vp.speed, vp.playing
					vp.mu.Unlock()
				}
				if !playing || rate != want || a.playSpeed() != 1.5 {
					t.Fatalf("want %gx: playing=%v rate=%g base=%g", want, playing, rate, a.playSpeed())
				}
			}
			checkRate(1.5)
			pt.KeyDown(ui.KeyRight)
			pt.Frame()
			pt.Advance(350 * time.Millisecond)
			pt.Frame()
			checkRate(2)
			pt.KeyUp(ui.KeyRight)
			pt.Frame()
			checkRate(1.5)
		})
	}
}

func TestPipPictureDoubleClick(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	ready(t, p.list[0])
	a := withRoots(&app{pages: []*page{p}})
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Frame()
	pt.Press(240, 100)
	pt.Move(260, 200)
	pt.Release(240, 100)
	pt.ClickAt(240, 100)
	if !a.paused || !a.pipOn {
		t.Fatal("first click after dragging did not pause in PiP")
	}
	pt.Press(240, 100)
	pt.Move(260, 200)
	pt.Release(240, 100)
	if !a.paused || !a.pipOn {
		t.Fatal("drag after a click resumed playback or left PiP")
	}
	pt.Advance(time.Second)
	pt.ClickAt(240, 100)
	pt.ClickAt(240, 100)
	if !a.paused || a.pipOn {
		t.Fatalf("double click: paused %v, PiP %v", a.paused, a.pipOn)
	}
}

// #371: in 小窗 the wheel and ↑/↓ go to the next or previous video as its
// 上一个 and 下一个 do, at most once in 400 ms, and the player's keys work
// there: → seeks, ⇧= turns the sound up.
func TestPipWheelAndKeys(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 4)
	for _, s := range p.list {
		ready(t, s)
	}
	now := time.Unix(1000, 0)
	a := withRoots(&app{pages: []*page{p}, now: func() time.Time { return now }})
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Frame()

	pt.Wheel(240, 120, 0, 40)
	pt.Frame()
	if p.idx != 1 {
		t.Fatalf("the wheel down in 小窗: playing %d, want 1", p.idx)
	}
	pt.Wheel(240, 120, 0, 40) // the same turn's next notch
	pt.Frame()
	if p.idx != 1 {
		t.Fatalf("a second notch within 400 ms went on to %d", p.idx)
	}
	now = now.Add(500 * time.Millisecond)
	pt.Key(0, ui.KeyDown)
	pt.Frame()
	if p.idx != 2 {
		t.Fatalf("↓ in 小窗: playing %d, want 2", p.idx)
	}
	now = now.Add(500 * time.Millisecond)
	pt.Wheel(240, 120, 0, -40)
	pt.Frame()
	if p.idx != 1 {
		t.Fatalf("the wheel up in 小窗: playing %d, want 1", p.idx)
	}

	now = now.Add(500 * time.Millisecond)
	a.setVolume(0.5, false)
	pt.HoldModifiers(ui.Alt)
	pt.Wheel(240, 120, 0, 40)
	pt.HoldModifiers(0)
	if p.idx != 1 || math.Abs(a.volume-0.4) > 0.001 {
		t.Fatalf("Alt+wheel: index %d, volume %g", p.idx, a.volume)
	}
	a.setVolume(0.5, false)
	a.volumeStepPct = 3
	pt.Key(ui.Shift, ui.KeyEqual)
	pt.Frame()
	if a.volume != .53 {
		t.Fatalf("⇧= in 小窗 left the volume at %v", a.volume)
	}
}

// #371: 小窗方向 fixed to 竖屏 or 横屏 keeps 小窗 9:16 or 16:9 as videos of
// either shape play; 自动 shapes it to each. 小窗's bar goes through them,
// and the choice is kept across a restart.
func TestPipShape(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	p := stub("推荐", 2)
	ready(t, p.list[0])
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(240, 200)
	pt.Frame()

	shapedTo := func(vw, vh int) float64 {
		a.fitPip(vw, vh)
		return a.pipRatio
	}
	if r := shapedTo(1080, 1920); math.Abs(r-9.0/16) > 0.01 {
		t.Fatalf("自动, a portrait video: 小窗 %.3f", r)
	}
	if r := shapedTo(1920, 1080); math.Abs(r-16.0/9) > 0.01 {
		t.Fatalf("自动, a landscape video: 小窗 %.3f", r)
	}
	for _, want := range []struct {
		shape string
		ratio float64
	}{{"portrait", 9.0 / 16}, {"landscape", 16.0 / 9}} {
		if err := pt.Click("小窗方向：" + map[string]string{"portrait": "自动", "landscape": "竖屏"}[want.shape]); err != nil {
			t.Fatal(err)
		}
		pt.Frame()
		if a.pipShape != want.shape {
			t.Fatalf("小窗方向 is %q, want %q", a.pipShape, want.shape)
		}
		for _, v := range [][2]int{{1920, 1080}, {1080, 1920}, {1280, 720}} {
			if r := shapedTo(v[0], v[1]); math.Abs(r-want.ratio) > 0.01 {
				t.Fatalf("%s, a %d×%d video: 小窗 %.3f, want %.3f", want.shape, v[0], v[1], r, want.ratio)
			}
		}
	}

	a.saveSettings()
	next := &app{}
	next.loadSettings(file)
	if next.pipShape != "landscape" {
		t.Fatalf("after a restart 小窗方向 is %q", next.pipShape)
	}
}

// A click on B 站's picture in 小窗 pauses it and a drag moves the window
// instead, as the other modes' do (#599).
func TestBiliPipPictureClickAndDrag(t *testing.T) {
	t.Parallel()
	a, _ := biliPipApp(t)
	bp := a.bili.player
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(240, 200)
	pt.Frame()
	pt.Press(240, 100)
	pt.Move(280, 210)
	pt.Release(280, 110)
	pt.Frame()
	if bp.paused {
		t.Fatal("dragging 小窗 paused the video")
	}
	for _, want := range []bool{true, false} {
		pt.Advance(time.Second)
		pt.ClickAt(240, 100)
		pt.Frame()
		if bp.paused != want {
			t.Fatalf("after a click on the picture: paused %v, want %v", bp.paused, want)
		}
	}
}

// 小窗 with an error over its picture still takes a drag, and its 重试 a click.
func TestBiliPipErrorKeepsDragAndRetry(t *testing.T) {
	t.Parallel()
	a, _ := biliPipApp(t)
	bp := a.bili.player
	a.setPip(true)
	bp.errMsg = "线路失败"
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Frame()
	pt.Press(60, 60)
	if !a.pipPress.down {
		t.Fatal("the error covers the picture's drag")
	}
	pt.Release(60, 60)
	bp.errMsg = "线路失败"
	pt.Frame()
	if err := pt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if bp.errMsg != "" {
		t.Fatal("重试 did not retry")
	}
}

func TestPipCloseButtonTopRightAlwaysVisible(t *testing.T) {
	t.Parallel()
	const w, h = 480, 270
	assertTopRightClose := func(t *testing.T, pt *ui.Tester) {
		t.Helper()
		r, ok := pt.Find("关闭小窗")
		if !ok {
			t.Fatal("关闭小窗 button should be visible even without hovering")
		}
		if r.W < 28 || r.H < 28 {
			t.Fatalf("关闭小窗 size = %.1fx%.1f, want at least 28x28", r.W, r.H)
		}
		if r.X < w-50 || r.Y > 20 {
			t.Fatalf("关闭小窗 rect = %+v, want top-right corner of %dx%d", r, w, h)
		}
	}

	t.Run("douyin playing without hover", func(t *testing.T) {
		p := stub("推荐", 1)
		ready(t, p.list[0])
		a := withRoots(&app{pages: []*page{p}})
		a.setPip(true)
		pt := ui.NewTester(a.pipView, w, h)
		pt.Frame()
		assertTopRightClose(t, pt)
		if err := pt.Click("关闭小窗"); err != nil {
			t.Fatal(err)
		}
		if a.pipOn || !a.paused {
			t.Fatalf("after clicking top-right close: pipOn=%v paused=%v", a.pipOn, a.paused)
		}
	})

	t.Run("douyin empty state", func(t *testing.T) {
		a := withRoots(&app{pages: []*page{stub("推荐", 0)}})
		a.setPip(true)
		pt := ui.NewTester(a.pipView, w, h)
		pt.Frame()
		assertTopRightClose(t, pt)
		if err := pt.Click("关闭小窗"); err != nil {
			t.Fatal(err)
		}
		if a.pipOn {
			t.Fatal("empty 小窗 did not close")
		}
	})

	t.Run("bili video auto-pip without hover", func(t *testing.T) {
		a, _ := biliPipApp(t)
		a.biliTryAutoPip()
		a.biliSelectRoot(biliRootHome)
		pt := ui.NewTester(a.pipView, w, h)
		pt.Frame()
		assertTopRightClose(t, pt)
		if err := pt.Click("关闭小窗"); err != nil {
			t.Fatal(err)
		}
		if a.pipOn || a.bili.player != nil {
			t.Fatalf("after closing detached bili video 小窗: pipOn=%v player=%v", a.pipOn, a.bili.player != nil)
		}
	})

	t.Run("bili live auto-pip without hover", func(t *testing.T) {
		room := bili.LiveRoom{RoomID: 8888, UID: 99, UName: "主播", Title: "AG vs LEV"}
		svc := &stubBiliService{
			livePlayURLFn: func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
				return bili.LivePlayback{
					RoomID:       roomID,
					LiveStatus:   1,
					URLs:         []string{"https://live.example/8888.m3u8"},
					Quality:      10000,
					QualityLabel: "原画",
				}, nil
			},
		}
		a, tt, _ := newBiliTestApp(t, svc)
		a.switchMode(modeBili)
		a.biliOpenLive(room)
		waitUntil(t, a, tt, "live ready", func() bool {
			return a.bili.live != nil && a.bili.live.pl.vp != nil && !a.bili.live.loading
		})
		a.biliSelectRoot(biliRootHome)
		if !a.pipOn {
			t.Fatal("leaving live room should auto-open 小窗")
		}
		pt := ui.NewTester(a.pipView, w, h)
		pt.Frame()
		assertTopRightClose(t, pt)
		if err := pt.Click("关闭小窗"); err != nil {
			t.Fatal(err)
		}
		if a.pipOn || a.bili.live != nil {
			t.Fatalf("after closing detached bili live 小窗: pipOn=%v live=%v", a.pipOn, a.bili.live != nil)
		}
	})
}
