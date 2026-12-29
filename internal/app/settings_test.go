package app

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/netease"
)

// The settings start from the defaults, open from the dock, take a
// switch, and are written once changed, as the bar's changes are; the next
// launch reads them back.
func TestSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.autoNext || a.autoHideHUD || a.dmOff || a.dmHoverHold || a.volume != 1 || a.playSpeed() != 1 || !a.upd.auto {
		t.Fatalf("defaults: %+v", a.current())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsWatch || !tt.HasText("播完自动连播") || !tt.HasText("音量均衡") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	for _, tab := range []string{"观影", "外观与窗口", "频道与账号", "快捷键", "通用"} {
		if !tt.HasText(tab) {
			t.Fatalf("missing 5-tab nav item %q: %q", tab, tt.Texts())
		}
	}
	if err := tt.Click("连播开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "自动隐藏界面开关")
	tt.Frame()
	if !a.autoHideHUD {
		t.Fatal("autoHideHUD not enabled from settings")
	}
	tvClickScrolled(t, a, tt, "悬停高亮弹幕开关")
	tt.Frame()
	if !a.dmHoverHold {
		t.Fatal("dmHoverHold not enabled from settings")
	}
	a.setSpeed(a.mode, 2)
	if a.playSpeed() != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("global playback speed: %v", a.playSpeed())
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75, OffSubs: true})
	tt.Frame()
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"autoNext": true`) || !strings.Contains(string(b), `"autoHideHUD": true`) || !strings.Contains(string(b), `"danmakuHoverHold": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.autoNext || !next.autoHideHUD || !next.dmHoverHold || next.volume != 0.4 || next.playSpeed() != 2 || next.dmOff {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 || !got.OffSubs {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

func TestSettingsRetryAfterWriteFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "settings")
	path := filepath.Join(dir, "settings.json")
	a := &app{}
	a.loadSettings(path)
	a.upd.auto = false
	if err := os.WriteFile(dir, []byte("temporary obstacle"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	a.saveSettingsAt(now, false)
	if a.toast == "" {
		t.Fatal("expected failed write to be reported")
	}
	a.toast = ""
	if delay := a.saveSettingsAt(now.Add(time.Second), false); delay != 4*time.Second || a.toast != "" {
		t.Fatalf("a redraw retried early or repeated the failure notification: delay=%s toast=%q", delay, a.toast)
	}
	if delay := a.saveSettingsAt(now.Add(5*time.Second), false); delay != 5*time.Second || a.toast != "" {
		t.Fatalf("continued failure should wait and stay quiet: delay=%s toast=%q", delay, a.toast)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	a.saveSettingsAt(now.Add(10*time.Second), false)
	var reloaded app
	reloaded.loadSettings(path)
	if reloaded.upd.auto {
		t.Fatal("update preference was lost after storage recovered and saveSettings ran again")
	}
}

// ⌘⇧] makes the window see-through for watching over other work (#15),
// pinning it, up to 70%; ⌘⇧[ takes it back; the next launch has it again.
func TestSeeThroughKeys(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if !a.alwaysOnTop || !tt.HasText("透明度 10%") {
		t.Fatalf("after ⌘⇧]: pinned %v, texts %q", a.alwaysOnTop, tt.Texts())
	}
	for range 9 {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	tt.Frame()
	if !tt.HasText("透明度 60%") {
		t.Fatalf("past the most see-through and one back: texts %q, want 透明度 60%%", tt.Texts())
	}
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != 0.6 {
		t.Fatalf("read back: %v, want 0.6", next.seeThrough)
	}
}

// The pin button's context menu picks a 透明度 and pins the window; 不透明
// takes it back. The settings' slider sets it without pinning.
func TestSeeThroughMenuAndSlider(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.RightClick("窗口置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fmt.Sprint(tt.Menu()); got != "[不透明 透明度 20% 透明度 40% 透明度 60%]" {
		t.Fatalf("pin menu: %s", got)
	}
	if err := tt.ChooseMenuItem("透明度 40%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.alwaysOnTop || a.seeThrough != 0.4 {
		t.Fatalf("after 透明度 40%%: pinned %v, see-through %v", a.alwaysOnTop, a.seeThrough)
	}
	if err := tt.RightClick("取消置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("不透明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.seeThrough != 0 {
		t.Fatalf("after 不透明: see-through %v", a.seeThrough)
	}

	a.alwaysOnTop = false
	a.openSettings(settingsLook)
	tt.Frame()
	if !tt.HasText("透明度") || !tt.HasText("0%") {
		t.Fatalf("settings 窗口行为 group: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "窗口透明度")
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.seeThrough != maxSeeThrough || a.alwaysOnTop || !tt.HasText("70%") {
		t.Fatalf("slider at its end: see-through %v, pinned %v", a.seeThrough, a.alwaysOnTop)
	}
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != maxSeeThrough {
		t.Fatalf("read back: %v", next.seeThrough)
	}
}

// Changing only the bar's playback speed must save it for the next launch,
// including returning to normal speed after choosing 2x.
func TestPlaybackSpeedSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(a.mode, speed)
		a.saveSettings()
		next := &app{}
		next.loadSettings(file)
		if next.playSpeed() != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.playSpeed())
		}
	}
}

func TestVolumeStepSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyMinus)
	if a.volume != .9 {
		t.Fatalf("default volume down = %g", a.volume)
	}
	a.openSettings(settingsWatch)
	tt.Frame()
	tvClickScrolled(t, a, tt, "音量快捷键步进")
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if !tt.HasText("1%") {
		t.Fatalf("missing step readout: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	for range 7 {
		tt.Key(ui.Shift, ui.KeyMinus)
	}
	if a.volume != .83 || a.indicator.value != "83%" {
		t.Fatalf("seven 1%% steps: volume %g, indicator %q", a.volume, a.indicator.value)
	}
	flushTestSettings(t, a)
	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	tt = newTester(next)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyEqual)
	if next.volume != .84 {
		t.Fatalf("volume up after reload = %g", next.volume)
	}
	flushTestSettings(t, next)
}

func TestVolumeStepBounds(t *testing.T) {
	for _, tc := range []struct{ raw, want int }{{-1, 1}, {0, 10}, {26, 25}} {
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(file, []byte(fmt.Sprintf(`{"volumeStepPercent":%d}`, tc.raw)), 0o600); err != nil {
			t.Fatal(err)
		}
		a := &app{}
		a.loadSettings(file)
		if got := a.current().VolumeStepPercent; got != tc.want {
			t.Errorf("saved step for %d = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

// 调速步进 is chosen in 设置 → 播放 and kept for the next launch; a speed the
// keys set between the presets shows in 全局倍速 as it is.
func TestSpeedStepSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.playSpeedStep() != 0.25 {
		t.Fatalf("default step %g", a.playSpeedStep())
	}
	a.setSpeed(a.mode, 1.1)
	a.openSettings(settingsWatch)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "0.5x")
	tt.Frame()
	next := &app{}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.5 || next.playSpeed() != 1.1 {
		t.Fatalf("read back: step %g speed %g", next.playSpeedStep(), next.playSpeed())
	}
	if err := os.WriteFile(file, []byte(`{"speedStep":0.3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.25 {
		t.Fatalf("unknown step read as %g", next.playSpeedStep())
	}
}

// 快捷键 binds a key as it is pressed: a modifier alone waits, a key the app
// keeps is refused, one another action has asks to 交换, and Esc cancels
// without closing 设置. Only the changed keys are saved, read back on the next
// launch, until 恢复默认.
func TestKeyBindingSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"keyBindings":{"fullscreen":"Bogus+H","theater":"T","gone":"K"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if got := a.bound(actTheater).combos; len(got) != 1 || got[0] != (keyCombo{0, ui.KeyT}) {
		t.Fatalf("theater read as %v", got)
	}
	if got := a.bound(actFullscreen).combos; got[0] != (keyCombo{0, ui.KeyH}) || a.keyOverrides["fullscreen"] != "" {
		t.Fatalf("an invalid binding: fullscreen %v, overrides %v", got, a.keyOverrides)
	}
	if len(a.bound(actSplit).combos) != 0 { // T was the user's before 分屏 had it (#288)
		t.Fatalf("分屏 took the user's T: overrides %v", a.keyOverrides)
	}

	a.openSettings(settingsKeys)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyUnknown)
	tt.Key(ui.Shift, ui.KeySlash)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("Shift + / 留给了「快捷键列表」") {
		t.Fatalf("? while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !tt.HasText("J 已用于「清屏」") {
		t.Fatalf("J while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("Esc at 交换: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}
	tvClickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if err := tt.Click("交换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.keyRec != nil || a.bound(actSpeedUp).name != "J" || a.bound(actClear).name != "]" {
		t.Fatalf("after 交换: 加速 %q, 清屏 %q", a.bound(actSpeedUp).name, a.bound(actClear).name)
	}

	tvClickScrolled(t, a, tt, "修改减速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedDown).name != "[" {
		t.Fatalf("Esc: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}

	next := &app{}
	next.loadSettings(file)
	if next.bound(actSpeedUp).name != "J" || next.bound(actClear).name != "]" || next.bound(actTheater).name != "T" {
		t.Fatalf("read back: %v", next.keyOverrides)
	}

	tvClickScrolled(t, a, tt, "恢复默认")
	tt.Frame()
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "keyBindings") || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("after 恢复默认: %s", b)
	}

	// Rebinding a global player key onto X must swap both Douyin's X and
	// Hongguo's X so neither disjoint mode stays in conflict with it.
	a.bindKey(actSpeedUp, keyCombo{0, ui.KeyX})
	if a.bound(actSpeedUp).name != "X" || a.bound(actComments).name != "]" || a.bound(actHGComments).name != "]" {
		t.Fatalf("swap across disjoint scopes: speedUp=%q comments=%q hgComments=%q",
			a.bound(actSpeedUp).name, a.bound(actComments).name, a.bound(actHGComments).name)
	}
}

// Existing settings without a speed stay at 1x; invalid values cannot reach
// the audio/video players, and any other speed is kept within 0.25x to 4x.
func TestLoadPlaybackSpeed(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"legacy", `{}`, 1},
		{"zero", `{"playbackSpeed":0}`, 1},
		{"negative", `{"playbackSpeed":-2}`, 1},
		{"between presets", `{"playbackSpeed":3}`, 3},
		{"half", `{"playbackSpeed":0.5}`, 0.5},
		{"too fast", `{"playbackSpeed":9}`, maxSpeed},
		{"too slow", `{"playbackSpeed":0.1}`, minSpeed},
		{"hundredths", `{"playbackSpeed":1.234}`, 1.23},
		{"double", `{"playbackSpeed":2}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.playSpeed() != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want || a.current().PlaybackSpeed != tc.want {
				t.Fatalf("speed: got %v, want %v", a.playSpeed(), tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(a.mode, speed)
			if a.playSpeed() != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.playSpeed())
			}
		})
	}
}

// Logged out, the dock and the settings offer the login; logged in, the
// settings name the account and offer to log out, and the dock does not.
func TestLoginEntries(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("logged out dock: %q", tt.Texts())
	}
	openAccount := func() {
		a.settingsOpen = true
		tt.Frame()
		if err := tt.Click("频道与账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	openAccount()
	if !tt.HasText("没登录") || !tt.HasText("扫码登录") {
		t.Fatalf("logged out settings: %q", tt.Texts())
	}
	a.signedIn, a.me, a.settingsOpen = true, dy.User{Name: "小明"}, false
	tt.Frame()
	if tt.HasText("登录") {
		t.Fatalf("logged in dock: %q", tt.Texts())
	}
	openAccount()
	if !tt.HasText("小明") || !tt.HasText("退出登录") {
		t.Fatalf("logged in settings: %q", tt.Texts())
	}
}

// The login shows natively: the code's place and how the scan goes, a way
// out, and no page of Douyin's.
func TestLoginPanel(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.loginOpen, a.login = true, login{status: "已扫码，请在手机上确认登录"}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("扫码登录抖音") || !tt.HasText("已扫码，请在手机上确认登录") {
		t.Fatalf("panel: %q", tt.Texts())
	}
	if err := tt.Click("以后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.loginOpen || tt.HasText("扫码登录抖音") {
		t.Fatal("以后再说 left it open")
	}
}

// Settings dropdown popups must paint an opaque panel background even though
// the window theme leaves Background transparent for the native video layer.
func TestSettingsSelectPopupBackgroundOpaque(t *testing.T) {
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true})
			a.theme = theme
			tt := newTester(a)
			tt.Frame()
			tvClickScrolled(t, a, tt, "字幕大小选择")
			tt.Frame()
			if !tt.HasText("标准") || !tt.HasText("特大") {
				t.Fatalf("select popup did not open: %q", tt.Texts())
			}
			r, ok := tt.Find("特大")
			if !ok {
				t.Fatal("missing 特大 option")
			}
			want := paletteFor(theme == "dark", modeDouyin).popover
			img := tt.Image()
			px := img.RGBAAt(int(r.X+r.W+24), int(r.Y+r.H/2))
			diff := func(a, b uint8) int {
				if a > b {
					return int(a - b)
				}
				return int(b - a)
			}
			if diff(px.R, want.R) > 3 || diff(px.G, want.G) > 3 || diff(px.B, want.B) > 3 || px.A != 255 {
				t.Fatalf("theme=%s select popup pixel at (%d,%d) = rgba(%d,%d,%d,%d), want opaque popover rgb(%d,%d,%d)",
					theme, int(r.X+r.W+24), int(r.Y+r.H/2), px.R, px.G, px.B, px.A, want.R, want.G, want.B)
			}
		})
	}
}

// In 频道与账号, platform accounts including 红果账号 are shown together.
func TestHongguoSettingsAccount(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}, mode: modeHongguo})
	tt := newTester(a)
	a.openSettings(settingsChannels)
	tt.Frame()
	if !tt.HasText("红果账号") || !tt.HasText("抖音账号") {
		t.Fatalf("频道与账号 page: %q", tt.Texts())
	}
}

func tvClickScrolled(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	// 频道与账号 lists every mode's options; Windows CI's taller fonts make
	// it longer still, so allow a long page before giving up.
	for range 160 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
			t.Fatal(err)
		}
		tt.Scroll(550, 200, 0, 80)
		tt.Advance(100 * time.Millisecond)
		for len(a.posted) > 0 {
			(<-a.posted)()
		}
		tt.Frame()
	}
	t.Fatalf("could not scroll %q into view", label)
}

func clickScrolled(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for range 160 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
			t.Fatal(err)
		}
		scrollX, scrollY, scrollTop := float32(550), float32(260), float32(150)
		if closeRect, ok := tt.Find(tl("关闭设置")); ok {
			scrollX = closeRect.X - 120
			scrollTop = closeRect.Y + 45
			scrollY = scrollTop + 120
		}
		dy := float32(80)
		if r, ok := tt.Find(label); ok && r.Y < scrollTop {
			dy = -80
		}
		tt.Scroll(scrollX, scrollY, 0, dy)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	t.Fatalf("could not scroll %q into view", label)
}

// tvClickSelectScrolled scrolls label (a select) into the window's upper half
// before clicking it, so the menu it opens has room below it whatever the
// platform's font metrics put the row at (Windows CI's fonts run taller).
func tvClickSelectScrolled(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	const maxBottom = 760 * 0.55
	for range 160 {
		r, ok := tt.Find(label)
		switch {
		case ok && r.W > 0 && r.H > 0 && r.Y >= 0 && r.Y+r.H <= maxBottom:
			// Advance past the double-click window so consecutive select clicks
			// in overlapping rows are never grouped into a double-click.
			tt.Advance(600 * time.Millisecond)
			tt.Frame()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			return
		case ok && r.Y < 0:
			tt.Scroll(550, 200, 0, -80)
		default:
			tt.Scroll(550, 200, 0, 80)
		}
		tt.Advance(100 * time.Millisecond)
		for len(a.posted) > 0 {
			(<-a.posted)()
		}
		tt.Frame()
	}
	t.Fatalf("could not scroll %q into the upper half", label)
}

func TestStartPageSettingAndInitialPage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.follow = stub("关注", 1)
	a.follow.grid = true
	a.friends = stub("朋友", 1)
	a.friends.grid = true
	a.live = stub("直播", 1)
	a.live.grid = true
	a.drama = stub("短剧", 1)
	a.drama.grid = true
	a.loadSettings(file)

	// Default startup page is 推荐 (direct playback of first video).
	if got := a.initialPage(); got != a.feed || !got.plays() {
		t.Fatalf("default initialPage() = %v (plays=%v), want 推荐 (plays=true)", got, got != nil && got.plays())
	}

	// Change via settings UI and verify persistence across reload.
	a.openSettings(settingsChannels)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "启动默认页选择")
	tt.Frame()
	if err := tt.Click("精选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.startPage != "picks" || a.initialPage() != a.picks {
		t.Fatalf("after selecting 精选: startPage=%q initialPage=%v", a.startPage, a.initialPage())
	}

	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	reloaded.follow = a.follow
	reloaded.friends = a.friends
	reloaded.live = a.live
	reloaded.drama = a.drama
	reloaded.loadSettings(file)
	if reloaded.startPage != "picks" || reloaded.initialPage() != reloaded.picks {
		t.Fatalf("reloaded startPage=%q initialPage=%v, want picks", reloaded.startPage, reloaded.initialPage())
	}

	// Verify all supported startPage keys resolve properly and unknown falls back to 推荐.
	cases := []struct {
		key  string
		want *page
	}{
		{"", reloaded.feed},
		{"feed", reloaded.feed},
		{"unknown", reloaded.feed},
		{"picks", reloaded.picks},
		{"follow", reloaded.follow},
		{"friends", reloaded.friends},
		{"live", reloaded.live},
		{"drama", reloaded.drama},
	}
	for _, tc := range cases {
		reloaded.startPage = parseStartPage(tc.key)
		if got := reloaded.initialPage(); got != tc.want {
			t.Fatalf("startPage=%q -> %v, want %v", tc.key, got, tc.want)
		}
	}
}

func TestNoOrbitInDouyinAndHongguoDocks(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	tt.Frame()
	if _, ok := tt.Find("引力场"); ok {
		t.Fatal("Douyin dock still contains 引力场")
	}
	if _, ok := tt.Find("推荐"); !ok {
		t.Fatal("Douyin dock missing 推荐")
	}

	a.switchMode(modeHongguo)
	tt.Frame()
	if _, ok := tt.Find("引力场"); ok {
		t.Fatal("Hongguo dock still contains 引力场")
	}
	if a.hg == nil || a.hg.root != hgRootDiscover {
		t.Fatalf("Hongguo default root = %v, want hgRootDiscover", a.hg)
	}
}

func TestPerInterfaceSettingsPagesAndPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{
		pages:         []*page{stub("推荐", 1)},
		hasHEVCFn:     func() bool { return true },
		hasWebView2Fn: func() bool { return true },
	})
	a.loadSettings(file)
	tt := newTester(a)

	// Opening settings in each mode lands on 观影 (or 频道与账号 for Hongguo).
	modeCases := []struct {
		mode     appMode
		wantPage settingsPage
	}{
		{modeDouyin, settingsWatch},
		{modeHongguo, settingsChannels},
		{modeBili, settingsWatch},
		{modeNetease, settingsWatch},
	}
	for _, tc := range modeCases {
		a.mode = tc.mode
		a.settingsOpen, a.settingsWasOpen = true, false
		tt.Frame()
		if a.settingsPage != tc.wantPage {
			t.Fatalf("mode %v opened settingsPage=%v, want %v", tc.mode, a.settingsPage, tc.wantPage)
		}
		a.settingsOpen = false
		tt.Frame()
	}

	// Visiting 频道与账号 from Douyin mode must keep Bili & NetEase lazily uninitialized.
	a.mode = modeDouyin
	a.bili, a.netease = nil, nil
	a.openSettings(settingsChannels)
	tt.Frame()
	for _, tab := range []string{"观影", "外观与窗口", "频道与账号", "快捷键", "通用"} {
		if !tt.HasText(tab) {
			t.Fatalf("settings sidebar missing %q: %q", tab, tt.Texts())
		}
	}

	// Edit 红果短剧 settings via UI.
	tvClickSelectScrolled(t, a, tt, "红果启动默认页选择")
	tt.Frame()
	if err := tt.Click("榜单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "红果自动连播开关")
	tt.Frame()
	tvClickSelectScrolled(t, a, tt, "红果清晰度")
	tt.Frame()
	if err := tt.Click("720P"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Edit 哔哩哔哩 settings via UI.
	if a.bili != nil {
		t.Fatal("opening 频道与账号 should not eagerly initialize Bilibili service")
	}
	tvClickSelectScrolled(t, a, tt, "B站启动默认页选择")
	tt.Frame()
	if err := tt.Click("热门"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "B站自动小窗开关")
	tt.Frame()
	tvClickScrolled(t, a, tt, "B站自动连播开关")
	tt.Frame()
	tvClickSelectScrolled(t, a, tt, "B站清晰度")
	tt.Frame()
	if err := tt.Click("1080P"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Edit 网易云音乐 settings via UI.
	if a.netease != nil {
		t.Fatal("opening 频道与账号 should not eagerly initialize NetEase service")
	}
	tvClickScrolled(t, a, tt, "网易云启动默认页选择")
	tt.Frame()
	if err := tt.Click("歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "网易云音质")
	tt.Frame()
	if err := tt.Click("无损"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "网易云播放模式")
	tt.Frame()
	if err := tt.Click("随机播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "翻译歌词开关")
	tt.Frame()

	// Reload settings into a fresh app and verify full persistence + mode initialization.
	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	reloaded.loadSettings(file)
	if reloaded.hgStartPage != "rank" || !reloaded.hgAutoNextOff || reloaded.hgQuality != "720P" {
		t.Fatalf("hongguo settings reload mismatch: start=%q autoNextOff=%v quality=%q",
			reloaded.hgStartPage, reloaded.hgAutoNextOff, reloaded.hgQuality)
	}
	if reloaded.biliStartPage != "popular" || !reloaded.biliAutoPipOff || !reloaded.biliAutoNextOff || reloaded.biliQuality != 80 {
		t.Fatalf("bili settings reload mismatch: start=%q autoPipOff=%v autoNextOff=%v qn=%d",
			reloaded.biliStartPage, reloaded.biliAutoPipOff, reloaded.biliAutoNextOff, reloaded.biliQuality)
	}
	if reloaded.neteaseStartPage != "playlists" || reloaded.neteaseQuality != netease.QualityLossless ||
		reloaded.neteasePlayMode != neteaseModeShuffle || !reloaded.neteaseShowTransOff {
		t.Fatalf("netease settings reload mismatch: start=%q quality=%v playMode=%v showTransOff=%v",
			reloaded.neteaseStartPage, reloaded.neteaseQuality, reloaded.neteasePlayMode, reloaded.neteaseShowTransOff)
	}

	if parseHGStartPageRoot(reloaded.hgStartPage) != hgRootRank {
		t.Fatalf("hg start root = %v, want hgRootRank", parseHGStartPageRoot(reloaded.hgStartPage))
	}
	if parseBiliStartPageRoot(reloaded.biliStartPage) != biliRootPopular {
		t.Fatalf("bili start root = %v, want biliRootPopular", parseBiliStartPageRoot(reloaded.biliStartPage))
	}
	if parseNeteaseStartPageRoot(reloaded.neteaseStartPage) != neteaseRootPlaylists {
		t.Fatalf("netease start root = %v, want neteaseRootPlaylists", parseNeteaseStartPageRoot(reloaded.neteaseStartPage))
	}
}

func TestThemeSettingInWindowGroup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsFile: file})
	tt := newTester(a)
	tt.Frame()

	// Top bar exposes the quick theme toggle button.
	if _, ok := tt.Find("切换深色主题"); !ok {
		t.Fatalf("top bar missing theme toggle button")
	}

	// Open 设置 → 外观与窗口 and switch 主题模式.
	a.openSettings(settingsLook)
	tt.Frame()
	if !tt.HasText("主题模式") {
		t.Fatalf("window settings group missing 主题模式: %q", tt.Texts())
	}

	pick := func(option, wantTheme string, wantDark bool) {
		t.Helper()
		if err := tt.Click(option); err != nil {
			t.Fatalf("choose %q: %v", option, err)
		}
		tt.Frame()
		if a.themeFx.capturePending {
			tt.Frame()
		}
		if a.theme != wantTheme {
			t.Fatalf("after %q: a.theme = %q, want %q", option, a.theme, wantTheme)
		}
		if pal.dark != wantDark {
			t.Fatalf("after %q: pal.dark = %v, want %v", option, pal.dark, wantDark)
		}
	}

	pick("深色", "dark", true)
	pick("浅色", "light", false)
	pick("跟随系统", "", false)
}

func TestSettingsDebounceCoalescesRapidChangesAndFlushesOnForce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	a.settingsDebounce = settingsSaveDebounce

	t0 := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	// Simulate 30 rapid slider frames (every 16ms) — none should write to disk yet.
	for i := 1; i <= 30; i++ {
		a.setVolume(float64(i)/100.0, false)
		delay := a.saveSettingsAt(t0.Add(time.Duration(i)*16*time.Millisecond), false)
		if delay != settingsSaveDebounce {
			t.Fatalf("frame %d: delay=%v, want %v", i, delay, settingsSaveDebounce)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("expected no disk write during rapid slider drag, stat err=%v", err)
	}

	// Halfway through debounce window: still waiting, returning remaining time.
	lastChange := t0.Add(30 * 16 * time.Millisecond)
	if wait := a.saveSettingsAt(lastChange.Add(150*time.Millisecond), false); wait != settingsSaveDebounce-150*time.Millisecond {
		t.Fatalf("mid-debounce wait = %v, want %v", wait, settingsSaveDebounce-150*time.Millisecond)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("expected no disk write before debounce elapses, stat err=%v", err)
	}

	// Once debounce elapses, one write flushes the latest value.
	if wait := a.saveSettingsAt(lastChange.Add(settingsSaveDebounce), false); wait != 0 {
		t.Fatalf("post-debounce wait = %v, want 0", wait)
	}
	reloaded := &app{}
	reloaded.loadSettings(file)
	if math.Abs(reloaded.volume-0.30) > 1e-9 {
		t.Fatalf("reloaded volume = %v, want 0.30", reloaded.volume)
	}

	// Force save (e.g. app quit) flushes immediately without waiting for debounce.
	a.setVolume(0.85, false)
	if wait := a.saveSettingsAt(lastChange.Add(settingsSaveDebounce+10*time.Millisecond), false); wait != settingsSaveDebounce {
		t.Fatalf("expected pending debounce, got %v", wait)
	}
	if wait := a.saveSettingsAt(lastChange.Add(settingsSaveDebounce+20*time.Millisecond), true); wait != 0 {
		t.Fatalf("force save wait = %v, want 0", wait)
	}
	reloaded2 := &app{}
	reloaded2.loadSettings(file)
	if math.Abs(reloaded2.volume-0.85) > 1e-9 {
		t.Fatalf("reloaded2 volume = %v, want 0.85", reloaded2.volume)
	}
}

func TestSettingsFilePermissionsOwnerOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "settings.json")
	a := &app{}
	a.loadSettings(file)
	a.hgSignerToken = "secret-signer-token"
	a.saveSettings()

	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat settings.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("settings.json mode = %#o, want 0600", perm)
		}
	}
}

// #151: 侧栏显示文字 puts each dock entry's name under its icon with the
// pointer away, the dock no wider than at rest, and it stays on after a restart.
func TestDockLabelsSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	names := func() int { return strings.Count(strings.Join(tt.Texts(), "\n"), "精选") }
	if n := names(); n != 1 {
		t.Fatalf("dock at rest should name 精选 once, for its button: %d in %q", n, tt.Texts())
	}
	rest, _ := tt.Find("精选")

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("外观与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "侧栏显示文字开关")
	a.settingsOpen = false
	tt.Move(600, 400)
	tt.Frame()
	if n := names(); n != 2 {
		t.Fatalf("侧栏显示文字 on: 精选 should show as text under its icon: %d in %q", n, tt.Texts())
	}
	// The dock ends as far past an entry as the entry starts past the dock.
	dockRight := func(entry ui.Rect) float32 { return entry.X + entry.W + entry.X - dockLeft }
	if on, _ := tt.Find("精选"); dockRight(on) > dockRight(rest)+0.5 {
		t.Fatalf("侧栏显示文字 widened the dock: it ends at %v, at rest %v", dockRight(on), dockRight(rest))
	}

	a.saveSettings()
	reloaded := &app{}
	reloaded.loadSettings(file)
	if !reloaded.dockLabels {
		t.Fatal("reloaded settings lost 侧栏显示文字")
	}
}

// speedsAll is every mode at s, as one speed for all was before #217.
func speedsAll(s float64) (out [modeCount]float64) {
	for i := range out {
		out[i] = s
	}
	return out
}

// #217: each mode keeps its own speed, across a restart; settings written
// before kept one speed for all, which every mode takes.
func TestModeSpeedsKeptApart(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	a := &app{settingsFile: file}
	a.setSpeed(modeDouyin, 2)
	a.setSpeed(modeHongguo, 1.5)
	if a.speedOf(modeBili) != 1 || a.rateOf(modeHongguo) != 1.5 || a.playSpeed() != 2 {
		t.Fatalf("speeds %v", a.speeds)
	}
	a.saveSettings()
	next := &app{}
	next.loadSettings(file)
	if next.speedOf(modeDouyin) != 2 || next.speedOf(modeHongguo) != 1.5 || next.speedOf(modeBili) != 1 {
		t.Fatalf("read back %v", next.speeds)
	}

	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"playbackSpeed": 1.25}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := &app{}
	prev.loadSettings(old)
	for m := range modeCount {
		if got := prev.speedOf(appMode(m)); got != 1.25 {
			t.Fatalf("%v from old settings at %gx, want 1.25x", appMode(m), got)
		}
	}
}

// clickScrolledTo clicks label on the settings page, wheeling the page at the
// point at (from settingsWheelAt) until label scrolls into view: rows are
// taller on Windows, so what shows unscrolled on macOS may sit under the fold
// there.
func clickScrolledTo(t *testing.T, tt *ui.Tester, at ui.Rect, label string) {
	t.Helper()
	for i := 0; ; i++ {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if i == 20 {
			t.Fatal(err)
		}
		tt.Wheel(at.X+at.W/2, at.Y+at.H/2, 0, 120)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
}

// settingsWheelAt is where to wheel the settings page: over row, one near the
// page's top, on screen whatever the platform's font.
func settingsWheelAt(t *testing.T, tt *ui.Tester, row string) ui.Rect {
	t.Helper()
	at, ok := tt.Find(row)
	if !ok || at.W <= 0 || at.H <= 0 {
		t.Fatalf("settings show no %q to scroll by", row)
	}
	return at
}

// 3bb0f3d: live search on 快捷键 filters groups & actions and shows empty state.
func TestSettingsKeysSearchFilter(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	a.openSettings(settingsKeys)
	tt.Frame()

	if err := tt.Click("搜索快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Type("老板键")
	tt.Frame()
	if !tt.HasText("老板键") || tt.HasText("赞 / 取消赞") {
		t.Fatalf("search for 老板键 did not filter shortcuts: %q", tt.Texts())
	}

	a.settingsKeyQuery = "绝对不存在的快捷键"
	tt.Frame()
	if !tt.HasText("没有匹配的快捷键") {
		t.Fatalf("expected empty state for non-matching query: %q", tt.Texts())
	}
}

// #504: keys this version does not know (written by a newer one) survive a
// save, and cleared omitempty fields are not brought back.
func TestSettingsPreserveUnknownFieldsOnSave(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	initial := `{
  "autoNext": true,
  "danmaku": true,
  "volume": 0.8,
  "playbackSpeed": 1,
  "autoUpdate": true,
  "closeToTray": true,
  "futureFeatureFlag": true,
  "futureNumeric": 42,
  "futureNested": {
    "endpoint": "https://example.test/v2",
    "tags": ["alpha", "beta"]
  }
}`
	if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	s := defaultSettings
	s.Volume = 0.55
	s.CloseToTray = false
	if err := writeSettings(file, &s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal saved settings: %v\n%s", err, raw)
	}
	if got["volume"] != 0.55 {
		t.Fatalf("volume = %v, want 0.55", got["volume"])
	}
	if _, exists := got["closeToTray"]; exists {
		t.Fatalf("cleared omitempty field closeToTray was resurrected: %v", got["closeToTray"])
	}
	if got["futureFeatureFlag"] != true || got["futureNumeric"] != float64(42) {
		t.Fatalf("unknown scalars lost: %s", raw)
	}
	nested, ok := got["futureNested"].(map[string]any)
	if !ok || nested["endpoint"] != "https://example.test/v2" {
		t.Fatalf("futureNested = %#v, want preserved object", got["futureNested"])
	}
}

func TestSettingsAccountHintsWithoutLazyInit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")

	// Seed persisted Bilibili and NetEase sessions on disk without initializing services.
	biliAccountsJSON := `{
  "active_mid": "42",
  "accounts": [
    {
      "mid": "42",
      "name": "B站老用户",
      "session": {"sessdata": "tok-42", "account": {"mid": 42, "name": "B站老用户"}}
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "bilibili-accounts.json"), []byte(biliAccountsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	neteaseSessJSON := `{
  "cookies": {"MUSIC_U": "music-u-token"},
  "account": {"userId": 7, "nickname": "云村听友"}
}`
	if err := os.WriteFile(filepath.Join(dir, "netease-session.json"), []byte(neteaseSessJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	a.openSettings(settingsChannels)
	tt := newTester(a)
	tt.Frame()

	if a.bili != nil || a.netease != nil {
		t.Fatalf("settings account hints must not eagerly initialize services: bili=%v netease=%v", a.bili != nil, a.netease != nil)
	}
	if !tt.HasText("B站老用户") {
		t.Fatalf("expected persisted Bilibili account name in settings: %q", tt.Texts())
	}
	if !tt.HasText("云村听友") {
		t.Fatalf("expected persisted NetEase account name in settings: %q", tt.Texts())
	}

	// Explicit signed-out bilibili-accounts.json (empty active_mid) must show signed out,
	// even if a stale legacy bilibili-session.json exists beside it.
	if err := os.WriteFile(filepath.Join(dir, "bilibili-session.json"), []byte(`{"sessdata":"old","account":{"name":"旧号"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	signedOutBili := `{"active_mid":"","accounts":[{"mid":"42","name":"B站老用户","session":{"sessdata":"tok-42"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "bilibili-accounts.json"), []byte(signedOutBili), 0o600); err != nil {
		t.Fatal(err)
	}
	if hint := peekBiliSavedAccount(dir); hint.signedIn {
		t.Fatalf("expected signed out when active_mid is empty, got %+v", hint)
	}

	// Removing bilibili-accounts.json falls back to legacy bilibili-session.json.
	if err := os.Remove(filepath.Join(dir, "bilibili-accounts.json")); err != nil {
		t.Fatal(err)
	}
	if hint := peekBiliSavedAccount(dir); !hint.signedIn || hint.name != "旧号" {
		t.Fatalf("expected legacy bilibili-session.json fallback, got %+v", hint)
	}
}

func TestSettingsCrossModeAccountLoginSwitchesMode(t *testing.T) {
	newApp := func(startMode appMode) (*app, *bool) {
		var dyLoginCalled bool
		a := withRoots(&app{
			mode:              startMode,
			pages:             []*page{stub("推荐", 1)},
			posted:            make(chan func(), 64),
			c:                 &dy.Client{},
			openLoginFn:       func() { dyLoginCalled = true; a := startMode; _ = a },
			newHGService:      func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
			newBiliService:    func(bili.Config) bili.Service { return &stubBiliService{} },
			newNeteaseService: func(netease.Config) netease.Service { return &stubNeteaseService{} },
			newFQService:      newOfflineFQService,
		})
		a.openLoginFn = func() {
			dyLoginCalled = true
			a.loginOpen = true
		}
		return a, &dyLoginCalled
	}

	t.Run("douyin_from_fanqie", func(t *testing.T) {
		a, dyLoginCalled := newApp(modeFanqie)
		a.openSettings(settingsChannels)
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("登录抖音账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settingsOpen || a.mode != modeDouyin || !*dyLoginCalled || !a.loginOpen {
			t.Fatalf("douyin cross-mode login: settings=%v mode=%v called=%v loginOpen=%v", a.settingsOpen, a.mode, *dyLoginCalled, a.loginOpen)
		}
	})

	t.Run("bili_from_douyin", func(t *testing.T) {
		a, _ := newApp(modeDouyin)
		a.openSettings(settingsChannels)
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("登录哔哩哔哩账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settingsOpen || a.mode != modeBili || a.bili == nil || !a.bili.loginOpen {
			t.Fatalf("bili cross-mode login: settings=%v mode=%v bili=%v", a.settingsOpen, a.mode, a.bili)
		}
		a.biliCloseLogin()
	})

	t.Run("netease_from_douyin", func(t *testing.T) {
		a, _ := newApp(modeDouyin)
		a.openSettings(settingsChannels)
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("登录网易云音乐账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settingsOpen || a.mode != modeNetease || a.netease == nil || !a.netease.loginOpen {
			t.Fatalf("netease cross-mode login: settings=%v mode=%v netease=%v", a.settingsOpen, a.mode, a.netease)
		}
		if !tt.HasText("扫码登录网易云音乐") {
			t.Fatalf("expected NetEase login dialog visible after mode switch: %q", tt.Texts())
		}
		a.neteaseCloseLogin()
	})

	t.Run("hongguo_from_douyin", func(t *testing.T) {
		a, _ := newApp(modeDouyin)
		a.ensureHG()
		a.hg.auth.api = &fakeHGAccount{}
		a.openSettings(settingsChannels)
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("红果扫码登录"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settingsOpen || a.mode != modeHongguo || !a.hg.auth.loginOpen {
			t.Fatalf("hongguo cross-mode login: settings=%v mode=%v loginOpen=%v", a.settingsOpen, a.mode, a.hg.auth.loginOpen)
		}
		if !tt.HasText("扫码登录红果短剧") {
			t.Fatalf("expected Hongguo login dialog visible after mode switch: %q", tt.Texts())
		}
		a.hgCloseAuthDialogs()
	})
}

func TestSettingsEnableAllModulesToastDynamicCount(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{
		mode:          modeNetease,
		pages:         []*page{stub("推荐", 1)},
		enabledModes:  []appMode{modeNetease},
		hasWebView2Fn: func() bool { return true },
		hasHEVCFn:     func() bool { return true },
		newNeteaseService: func(netease.Config) netease.Service {
			return &stubNeteaseService{}
		},
	})
	a.settingsFile = file
	a.ensureNetease()
	a.openSettings(settingsChannels)

	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "全部添加")
	tt.Frame()
	want := fmt.Sprintf("已启用全部 %d 个功能模块", len(modeCatalog))
	if !tt.HasText(want) {
		t.Fatalf("expected toast %q in view, got %q", want, tt.Texts())
	}
}

func TestSettingsBackupCreationAndRecovery(t *testing.T) {
	origDelay := settingsIODelay
	settingsIODelay = 0
	t.Cleanup(func() { settingsIODelay = origDelay })

	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	bak := settingsBackupPath(file)

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	a.autoNext = true
	a.theme = "dark"
	a.setVolume(0.72, false)
	flushTestSettings(t, a)

	// First write creates both settings.json and settings.json.bak.
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("expected backup created on initial save: %v", err)
	}

	// Second write rotates the previous valid JSON into settings.json.bak.
	a.setVolume(0.64, false)
	flushTestSettings(t, a)
	bakBytes, err := os.ReadFile(bak)
	if err != nil || !strings.Contains(string(bakBytes), "0.72") {
		t.Fatalf("expected rotated backup to hold previous valid volume 0.72, got %s (%v)", bakBytes, err)
	}

	// Case 1: Truncated / corrupt settings.json recovers from settings.json.bak,
	// restores settings.json, and quarantines non-empty corrupt bytes.
	if err := os.WriteFile(file, []byte(`{"volume": 0.64, "broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	recovered.loadSettings(file)
	if !recovered.autoNext || recovered.theme != "dark" || recovered.volume != 0.72 {
		t.Fatalf("corrupt recovery mismatch: autoNext=%v theme=%q volume=%v", recovered.autoNext, recovered.theme, recovered.volume)
	}
	restoredBytes, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(restoredBytes), "0.72") {
		t.Fatalf("expected settings.json restored from backup, got %s (%v)", restoredBytes, err)
	}
	matches, err := filepath.Glob(file + ".corrupt-*")
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected corrupt file quarantined next to settings.json, matches=%v err=%v", matches, err)
	}

	// Case 2: Empty or JSON "null" settings.json also recovers from settings.json.bak.
	for _, bad := range []string{"", "   \n", "null"} {
		if err := os.WriteFile(file, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		r := withRoots(&app{pages: []*page{stub("推荐", 1)}})
		r.loadSettings(file)
		if !r.autoNext || r.volume != 0.72 {
			t.Fatalf("bad content %q did not recover from backup: autoNext=%v volume=%v", bad, r.autoNext, r.volume)
		}
	}

	// Case 3: Missing settings.json with surviving settings.json.bak recovers automatically.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	missingRec := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	missingRec.loadSettings(file)
	if !missingRec.autoNext || missingRec.theme != "dark" || missingRec.volume != 0.72 {
		t.Fatalf("missing-primary recovery mismatch: autoNext=%v theme=%q volume=%v", missingRec.autoNext, missingRec.theme, missingRec.volume)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("expected missing settings.json restored from backup: %v", err)
	}
}

func TestSettingsLoadFailureDoesNotClobberExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("POSIX chmod 000 unreadability test requires non-root Unix")
	}
	origDelay := settingsIODelay
	settingsIODelay = 0
	t.Cleanup(func() { settingsIODelay = origDelay })

	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	origContent := `{"autoNext":true,"danmaku":true,"volume":0.66,"playbackSpeed":1,"autoUpdate":true,"theme":"dark"}`
	if err := os.WriteFile(file, []byte(origContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })

	// Without .bak: loadSettings warns and blocks saving defaults over the unreadable file.
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if !strings.Contains(a.toast, "设置没读出来") {
		t.Fatalf("expected read-failure toast, got %q", a.toast)
	}
	a.setVolume(0.25, false)
	a.autoNext = false
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings on blocked file returned err: %v", err)
	}

	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != origContent {
		t.Fatalf("unreadable settings.json was clobbered:\ngot:  %s\nwant: %s", got, origContent)
	}

	// With readable .bak: loadSettings recovers from .bak even when primary is unreadable.
	if err := os.WriteFile(settingsBackupPath(file), []byte(origContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o000); err != nil {
		t.Fatal(err)
	}
	b := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	b.loadSettings(file)
	if !b.autoNext || b.theme != "dark" || b.volume != 0.66 {
		t.Fatalf("unreadable primary did not recover from backup: autoNext=%v theme=%q volume=%v", b.autoNext, b.theme, b.volume)
	}
}

func TestSettingsHGWheelAction(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"volume":0.5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.hgWheelEpisode || a.current().HGWheelAction != "volume" {
		t.Fatalf("legacy settings should keep volume wheel, got hgWheelEpisode=%v action=%q", a.hgWheelEpisode, a.current().HGWheelAction)
	}
	tt := newTester(a)
	a.openSettings(settingsChannels)
	tt.Frame()
	for _, step := range []struct{ label, action string }{{"上下集切换", "episode"}, {"音量调节", "volume"}} {
		tvClickScrolled(t, a, tt, step.label)
		tt.Frame()
		flushTestSettings(t, a)
		raw, err := os.ReadFile(file)
		var saved settings
		if err != nil || json.Unmarshal(raw, &saved) != nil || saved.HGWheelAction != step.action {
			t.Fatalf("%s saved as %q, read error %v", step.label, saved.HGWheelAction, err)
		}
		next := &app{}
		next.loadSettings(file)
		if next.hgWheelEpisode != (step.action == "episode") {
			t.Fatalf("lost %s on restart", step.label)
		}
	}
}

func TestSettingsTrayHints(t *testing.T) {
	defer setUILang("")
	for _, lang := range []string{"", langEnglish} {
		setUILang(lang)
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
		a.openSettings(settingsLook)
		tt := newTester(a)
		tt.Frame()
		for _, note := range []string{
			"切到其他程序或最小化窗口时的播放行为（小窗支持抖音、红果和 B 站，网易云音乐不弹小窗）",
			"最小化时可按设置暂停或打开小窗。缩到托盘后，任务栏图标会隐藏，第三方 Dock 也可能不再显示窗口",
			"适合听音乐。关闭或最小化到托盘后继续在后台播放，不会自动暂停或打开小窗",
		} {
			want := note
			if lang == langEnglish {
				want = enText[note]
				if want == "" || hasHan(want) {
					t.Fatalf("missing English translation for %q", note)
				}
			}
			if !tt.HasText(want) {
				t.Errorf("language %q missing tray hint %q in %q", lang, want, tt.Texts())
			}
		}
	}
}
