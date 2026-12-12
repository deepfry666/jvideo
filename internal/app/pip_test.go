package app

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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

// A click on B 站's picture in 小窗 pauses it and a drag moves the window
// instead, as the other modes' do (#599).
func TestBiliPipPictureClickAndDrag(t *testing.T) {
	t.Parallel()
	a, _ := biliPipApp(t)
	bp := a.bili.player
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(240, 100)
	pt.Frame()
	pt.Press(240, 100)
	pt.Move(280, 110)
	pt.Release(280, 110)
	pt.Frame()
	if bp.paused {
		t.Fatal("dragging 小窗 paused the video")
	}
	for _, want := range []bool{true, false} {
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
