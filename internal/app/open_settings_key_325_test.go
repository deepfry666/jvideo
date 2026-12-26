package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// ⌘, (Ctrl+, off macOS) opens 设置 as its button does. Pressed again it leaves
// 设置 on the page it shows.
func TestOpenSettingsKey325(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	tt := newTester(a)
	tt.Frame()

	tt.Key(0, ui.KeyComma)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("a comma alone opened 设置")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if _, ok := tt.Access("关闭设置"); !ok {
		t.Fatal("设置 does not show after its key")
	}

	a.settingsPage = settingsLook
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsLook {
		t.Fatalf("the key pressed again: open %v, page %v; want 设置 left as it was", a.settingsOpen, a.settingsPage)
	}
}

// It shows in every mode, and over a video in 网页全屏, which has no button.
func TestOpenSettingsKeyEveryMode325(t *testing.T) {
	t.Parallel()
	check := func(name string, a *app, tt *ui.Tester) {
		t.Helper()
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyComma)
		tt.Frame()
		if _, ok := tt.Access("关闭设置"); !ok || !a.settingsOpen {
			t.Errorf("%s: 设置 open %v, shows %v", name, a.settingsOpen, ok)
		}
		a.settingsOpen = false
		tt.Frame()
	}
	a, tt := edgeHGPlaying(t)
	a.toggleTheater()
	check("网页全屏", a, tt)
	a.setFullScreen(false)
	for _, m := range []appMode{modeHongguo, modeDouyin, modeBili, modeNetease, modeFanqie, modeWeread} {
		a.switchMode(m)
		check(m.String(), a, tt)
	}
}

// In a text field the key still opens 设置, but bound to a letter it types.
func TestOpenSettingsKeyInTextField325(t *testing.T) {
	t.Parallel()
	focused := func(t *testing.T) (*app, *ui.Tester) {
		a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("搜索"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Type("a,")
		tt.Frame()
		if a.query != "a," || a.settingsOpen {
			t.Fatalf("typing in the search box: query %q, 设置 open %v", a.query, a.settingsOpen)
		}
		return a, tt
	}

	a, tt := focused(t)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen || a.query != "a," {
		t.Fatalf("⌘, in the search box: 设置 open %v, query %q", a.settingsOpen, a.query)
	}

	a, tt = focused(t)
	a.bindKey(actOpenSettings, keyCombo{0, ui.KeyU})
	tt.Frame()
	tt.Key(0, ui.KeyU)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("a letter bound to 打开设置 opened it from the search box")
	}
}

func TestOpenSettingsKeyWaitsBehindDialog325(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	a.hubUI.open = true
	tt := newTester(a)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("设置 opened over another dialog")
	}
}

// A user who had given ⌘, to another action keeps it there; one who cleared
// 打开设置 keeps it without a key.
func TestOpenSettingsKeyLeavesCustomBinding325(t *testing.T) {
	t.Parallel()
	comma := keyCombo{ui.Cmd, ui.KeyComma}
	for _, id := range []keyActionID{actClear, actFQPrevChapter} {
		b := resolveKeys(map[string]string{keyActions[id].id: comma.String()})
		if len(b[actOpenSettings].combos) != 0 || len(b[id].combos) != 1 {
			t.Fatalf("打开设置 %v, %s %v; want ⌘, left to it", b[actOpenSettings].combos, keyActions[id].what, b[id].combos)
		}
	}
	if b := resolveKeys(map[string]string{"openSettings": ""}); len(b[actOpenSettings].combos) != 0 {
		t.Fatalf("cleared, 打开设置 came back as %v", b[actOpenSettings].combos)
	}
	d := resolveKeys(nil)
	if owners := keyOwners(&d, actOpenSettings, actNone, comma); len(owners) != 0 {
		t.Fatalf("⌘, is also the default of %v", owners)
	}
}
