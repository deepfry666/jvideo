package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// An action has several keys, each replaced or taken away by itself (#211).
func TestActionKeysOneByOne(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	key := func(k ui.Key) keyCombo { return keyCombo{0, k} }
	has := func(id keyActionID, want ...keyCombo) {
		t.Helper()
		if got := a.bound(id).combos; !slices.Equal(got, want) {
			t.Errorf("%s has %v, want %v", keyActions[id].id, got, want)
		}
	}
	has(actNext, key(ui.KeyDown), key(ui.KeyS))
	a.bindKeyAt(actNext, 2, key(ui.KeyI))
	has(actNext, key(ui.KeyDown), key(ui.KeyI))
	a.bindKeyAt(actNext, -1, key(ui.KeyF13))
	has(actNext, key(ui.KeyDown), key(ui.KeyI), key(ui.KeyF13))
	a.unbindKey(actNext, 1)
	has(actNext, key(ui.KeyI), key(ui.KeyF13))

	// The key another action had goes: for the one it takes the place of, or
	// for nothing where it is one more.
	a.bindKeyAt(actNext, 1, key(ui.KeyJ))
	has(actNext, key(ui.KeyJ), key(ui.KeyF13))
	has(actClear, key(ui.KeyI))
	a.bindKeyAt(actNext, -1, key(ui.KeyI))
	has(actNext, key(ui.KeyJ), key(ui.KeyF13), key(ui.KeyI))
	has(actClear)

	// As the settings keep them.
	b := resolveKeys(a.keyOverrides)
	if !slices.Equal(b[actNext].combos, a.bound(actNext).combos) || len(b[actClear].combos) != 0 {
		t.Errorf("loaded again: %v and %v", b[actNext].combos, b[actClear].combos)
	}
}

func TestKeyPills(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	tt := newTester(a)
	a.openSettings(settingsKeys)
	a.settingsKeyQuery = keyActions[actClear].what
	tt.Frame()
	press := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v; %q", err, tt.Texts())
		}
		tt.Frame()
	}
	press("添加清屏的备用快捷键")
	tt.Key(0, ui.KeyU)
	tt.Frame()
	if got := a.bound(actClear).name; got != "J  或  U" {
		t.Fatalf("with one more: %q", got)
	}
	press("添加清屏的备用快捷键")
	tt.Key(0, ui.KeyZ) // 点赞's
	tt.Frame()
	press("继续")
	if got := a.bound(actClear).name; got != "J  或  U  或  Z" || len(a.bound(actLike).combos) != 0 {
		t.Fatalf("with 点赞's: %q, 点赞 %v", got, a.bound(actLike).combos)
	}
	press("删除清屏的快捷键 J")
	press("修改清屏的快捷键 Z")
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if got := a.bound(actClear).name; got != "U  或  O" {
		t.Fatalf("one gone, one changed: %q", got)
	}
}

// The window's keys can be others, or none (#211).
func TestWindowKeysBind(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	tt := newTester(a)
	tt.Frame()
	pin := keyCombo{ui.Cmd | ui.Shift, ui.KeyT}
	tt.Key(pin.mods, pin.key)
	if !a.alwaysOnTop {
		t.Fatal("the usual key does not pin")
	}
	a.bindKey(actWindowPin, keyCombo{ui.Alt, ui.KeyP})
	tt.Frame()
	tt.Key(pin.mods, pin.key)
	if !a.alwaysOnTop {
		t.Error("the key given up still pins")
	}
	tt.Key(ui.Alt, ui.KeyP)
	if a.alwaysOnTop {
		t.Error("the new key does not")
	}
	want := "置顶窗口 (" + a.bound(actWindowPin).name + ")，右键调透明度"
	if got := a.pinTip("置顶窗口"); got != want {
		t.Errorf("tip %q, want %q", got, want)
	}
	a.unbindKey(actWindowPin, 0)
	if got := a.pinTip("置顶窗口"); got != "置顶窗口，右键调透明度" {
		t.Errorf("tip without a key %q", got)
	}

	a.bindKey(actModeHongguo, keyCombo{ui.Alt, ui.Key2})
	tt.Frame()
	tt.Key(ui.Alt, ui.Key2)
	if a.mode != modeHongguo {
		t.Errorf("in mode %v", a.mode)
	}

	// While 快捷键 takes a key, the window's do nothing.
	scale := a.uiScale
	a.openSettings(settingsKeys)
	a.keyRec = &keyRecording{id: actClear, focus: true, other: actNone}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEqual)
	if a.uiScale != scale {
		t.Error("zoomed while recording")
	}
}
