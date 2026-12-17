package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestWheelZoomGestures(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   ui.InputEvent
		want float32
		ok   bool
	}{
		{"plain wheel", ui.InputEvent{Kind: ui.InputScroll, DY: -120}, 1.5, false},
		{"Ctrl+Wheel up", ui.InputEvent{Kind: ui.InputScroll, DY: -120, Mods: ui.Ctrl}, 1.6, true},
		{"Cmd+Wheel down", ui.InputEvent{Kind: ui.InputScroll, DY: 120, Mods: ui.Super}, 1.4, true},
		{"trackpad Ctrl+scroll", ui.InputEvent{Kind: ui.InputScroll, DY: -16, Precise: true, Mods: ui.Ctrl}, 1.6, true},
		{"momentum", ui.InputEvent{Kind: ui.InputScroll, DY: -120, Momentum: true, Mods: ui.Ctrl}, 1.5, true},
		{"pinch", ui.InputEvent{Kind: ui.InputZoom, Scale: 2}, 3, true},
		{"pinch without scale", ui.InputEvent{Kind: ui.InputZoom}, 1.5, false},
		{"a click", ui.InputEvent{Kind: ui.InputPointerDown}, 1.5, false},
	} {
		got, ok := wheelZoom(tc.ev, 1.5)
		if ok != tc.ok || got < tc.want-0.001 || got > tc.want+0.001 {
			t.Errorf("%s: wheelZoom = %v, %v; want %v, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	var st dyZoomState
	if st.level() != 1 || st.zoomed() {
		t.Fatalf("a fresh zoom is %v, zoomed %v", st.level(), st.zoomed())
	}
	st.zoomTo(9)
	if st.zoom != dyZoomMax {
		t.Fatalf("zoomTo(9) = %v, want %v", st.zoom, dyZoomMax)
	}
	st.panX, st.panY = 30, -20
	st.zoomTo(1.004)
	if st.zoom != 1 || st.panX != 0 || st.panY != 0 {
		t.Fatalf("back to 100%%: %+v, want centered", st)
	}
}

// #933: a Douyin live room's zoom and pan go as it does, stepping to
// another item or leaving the feed; between videos the zoom stays (#484).
func TestDouyinLiveRoomZoomResets(t *testing.T) {
	p := stub("推荐", 4)
	for _, s := range p.list {
		s.v.Duration = time.Minute
		ready(t, s)
	}
	p.list[0].v.Live = &dy.Live{RoomID: "933"}
	p.list[3].v.Live = &dy.Live{RoomID: "934"}
	a := withRoots(&app{pages: []*page{p}, paused: true})
	tt := newTester(a)
	tt.SetSize(1280, 820)
	tt.Frame()
	cx, cy := float32(640), float32(410)
	zoomIn := func() {
		t.Helper()
		tt.HoldModifiers(ui.Ctrl)
		tt.Wheel(cx, cy, 0, -120)
		tt.HoldModifiers(0)
		tt.Frame()
	}
	step := func(dy float32, want int) {
		t.Helper()
		a.lastNav = time.Time{}
		tt.Wheel(cx, cy, 0, dy)
		tt.Frame()
		tt.Frame()
		if p.idx != want {
			t.Fatalf("wheel %v: at %d, want %d", dy, p.idx, want)
		}
	}
	zoomIn()
	a.dyZoom().pan(12, 8)
	if !a.hasCustomZoom() {
		t.Fatal("Ctrl+Wheel did not zoom the live room")
	}
	step(120, 1)
	if st := a.dyZoom(); a.hasCustomZoom() || st.panX != 0 || st.panY != 0 {
		t.Fatalf("leaving the live room kept %+v", *st)
	}
	zoomIn()
	z := a.effectiveVideoZoom()
	step(120, 2)
	if a.effectiveVideoZoom() != z {
		t.Fatalf("between videos the zoom went from %v to %v", z, a.effectiveVideoZoom())
	}
	step(120, 3)
	if a.hasCustomZoom() {
		t.Fatalf("opening a live room kept zoom %v", a.effectiveVideoZoom())
	}
	zoomIn()
	a.switchMode(modeBili)
	tt.Frame()
	a.switchMode(modeDouyin)
	tt.Frame()
	if a.hasCustomZoom() {
		t.Fatalf("leaving Douyin from a live room kept zoom %v", a.effectiveVideoZoom())
	}
}

func TestWheelZoomListedInShortcuts(t *testing.T) {
	prev := uiLang()
	setUILang(langEnglish)
	t.Cleanup(func() { setUILang(prev) })
	for _, g := range keyGroups {
		for _, k := range g.fixed {
			if k.what == "缩放画面（抖音与直播），放大后左键拖动画面" {
				if g.title != "播放" || hasHan(tl(k.name)) || hasHan(tl(k.what)) {
					t.Fatalf("zoom listed under %s as %q: %q", g.title, tl(k.name), tl(k.what))
				}
				return
			}
		}
	}
	t.Fatal("快捷键 does not list the wheel zoom")
}
