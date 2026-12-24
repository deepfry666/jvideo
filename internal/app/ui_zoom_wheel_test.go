package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// wheelFeedApp is 推荐 playing, three videos long, in a window 1280×820.
func zoomIs(got, want float32) bool { return math.Abs(float64(got-want)) < 0.001 }

// #965: turned off, Ctrl + wheel does what it did before: over 推荐's
// picture it zooms the picture (#484), not the window.
func TestWheelZoomOffLeavesTheWheelAlone(t *testing.T) {
	a, tt := wheelFeedApp(t)
	tt.HoldModifiers(ui.Ctrl)
	tt.Wheel(640, 410, 0, -120)
	tt.Frame()
	if !zoomIs(a.zoomScale(), 1) || a.effectiveVideoZoom() < 1.09 {
		t.Fatalf("off: window zoom %v, picture zoom %v; want 1 and ~1.1", a.zoomScale(), a.effectiveVideoZoom())
	}
}

// #965: turned on, Ctrl (or ⌘) + wheel steps the window's zoom by the step
// chosen, within its range, over the picture as anywhere, showing the zoom
// in the corner for a moment; the plain wheel still steps 推荐, and
// Ctrl/⌘ + 0 puts the zoom back to 100%.
func TestWheelZoomStepsTheInterface(t *testing.T) {
	a, tt := wheelFeedApp(t)
	a.wheelZoom = true
	p := a.cur()

	tt.Wheel(640, 410, 0, 120)
	tt.Frame()
	if p.idx != 1 || !zoomIs(a.zoomScale(), 1) {
		t.Fatalf("plain wheel: idx %d, zoom %v; want the next video at 100%%", p.idx, a.zoomScale())
	}

	tt.HoldModifiers(ui.Ctrl)
	tt.Wheel(640, 410, 0, -120)
	tt.Frame()
	if !zoomIs(a.zoomScale(), 1.1) || p.idx != 1 || a.effectiveVideoZoom() > 1.001 {
		t.Fatalf("Ctrl+wheel up: zoom %v, idx %d, picture zoom %v; want 110%%, the same video, the picture as it was", a.zoomScale(), p.idx, a.effectiveVideoZoom())
	}
	if !tt.HasText("110%") {
		t.Fatalf("no 110%% in the corner: %q", tt.Texts())
	}
	tt.HoldModifiers(ui.Cmd) // ⌘ on macOS, Ctrl elsewhere
	tt.Wheel(640, 410, 0, -120)
	tt.Frame()
	if !zoomIs(a.zoomScale(), 1.2) {
		t.Fatalf("Cmd+wheel up: zoom %v, want 120%%", a.zoomScale())
	}
	tt.Advance(wheelZoomBadgeTime + 100*time.Millisecond)
	tt.Frame()
	if tt.HasText("120%") {
		t.Fatal("the corner still shows the zoom after its moment")
	}

	a.wheelZoomStep = 5
	tt.HoldModifiers(ui.Ctrl)
	tt.Wheel(640, 410, 0, 120)
	tt.Frame()
	if !zoomIs(a.zoomScale(), 1.15) {
		t.Fatalf("5%% step down: zoom %v, want 115%%", a.zoomScale())
	}

	a.wheelZoomMax = 125
	for range 4 {
		tt.Wheel(640, 410, 0, -120)
		tt.Frame()
	}
	if !zoomIs(a.zoomScale(), 1.25) {
		t.Fatalf("past the 125%% bound: zoom %v", a.zoomScale())
	}
	a.wheelZoomMin = 90
	for range 10 {
		tt.Wheel(640, 410, 0, 120)
		tt.Frame()
	}
	if !zoomIs(a.zoomScale(), 0.9) {
		t.Fatalf("past the 90%% bound: zoom %v", a.zoomScale())
	}

	tt.HoldModifiers(0)
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if !zoomIs(a.zoomScale(), 1) || !tt.HasText("100%") {
		t.Fatalf("Ctrl/Cmd+0: zoom %v, texts %q; want 100%% shown", a.zoomScale(), tt.Texts())
	}
}

// #965: over a grid of covers Ctrl + wheel zooms rather than scrolls it.
func TestWheelZoomOverAGridDoesNotScroll(t *testing.T) {
	a := picksApp(24)
	a.wheelZoom = true
	tt := newTesterSized(a, 1100, 760)
	tt.Frame()
	before, ok := tt.Find("精选视频0")
	if !ok {
		t.Fatalf("no first card: %q", tt.Texts())
	}
	tt.HoldModifiers(ui.Ctrl)
	tt.Wheel(before.X+before.W/2, before.Y+before.H/2, 0, 120)
	tt.Advance(time.Second)
	tt.Frame()
	after, ok := tt.Find("精选视频0")
	if !zoomIs(a.zoomScale(), 0.9) || !ok || math.Abs(float64(after.Y-before.Y*0.9)) > 8 {
		t.Fatalf("Ctrl+wheel down over the grid: zoom %v, first card at %v (was %v)", a.zoomScale(), after.Y, before.Y)
	}
}

// #965: the switch, step and range are in 设置 → 外观与窗口, off at first,
// and kept with a zoom between 界面缩放's steps across a restart.
// #965: over 红果's picture Ctrl + wheel zooms the window instead of going
// to another episode, and over 聚合直播's room instead of zooming the room's
// picture (#933).
