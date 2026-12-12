package app

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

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

	a.setVolume(0.5, false)
	pt.Key(ui.Shift, ui.KeyEqual)
	pt.Frame()
	if a.volume < 0.55 {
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
	pt.Move(240, 100)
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
