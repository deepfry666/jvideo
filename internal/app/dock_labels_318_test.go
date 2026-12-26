package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// #318: 侧栏显示文字 shows four-character names in full under their icons, not
// cut to an ellipsis, in every mode's dock, and the dock no wider.
func TestDockLabelsFit318(t *testing.T) {
	for _, name := range []string{"本地收藏", "下载列表", "我的喜欢", "我的收藏", "稍后再看", "关注直播", "App 推荐"} {
		for _, on := range []bool{false, true} {
			a := &app{dockLabels: true}
			var cut bool
			tt := ui.NewTester(func(c *ui.Context) {
				dock, look := a.dockFrame(c, "dock", 900, 1, 0)
				dock.Children(func() { dockRow(c, "row", iconStar, name, on, pal.strong, look, "") })
				cut = dock.Truncated()
			}, 400, 900)
			tt.Frame()
			tt.Frame()
			if !tt.HasText(name) {
				t.Fatalf("dock missing %s: %q", name, tt.Texts())
			}
			if cut {
				t.Errorf("侧栏显示文字 cuts %s short (active %v)", name, on)
			}
		}
	}
}

// The whole 抖音 dock fits its names too.
func TestDouyinDockLabelsFit318(t *testing.T) {
	a := fullDouyinDockApp(t, true)
	a.dockLabels = true
	var cut bool
	tt := ui.NewTester(func(c *ui.Context) {
		dock := ui.Box(c.Key("dock-labels"))
		dock.Children(func() { a.dock(c, 900) })
		cut = dock.Truncated()
	}, 1100, 900)
	tt.Frame()
	tt.Frame()
	for _, name := range []string{"本地收藏", "下载列表", "我的喜欢", "我的收藏"} {
		if !tt.HasText(name) {
			t.Fatalf("dock missing %s: %q", name, tt.Texts())
		}
	}
	if cut {
		t.Fatalf("侧栏显示文字 cut a name short: %q", tt.Texts())
	}
}
