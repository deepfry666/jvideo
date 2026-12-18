package app

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/netease"
)

type fakeHGService struct {
	mu          sync.Mutex
	reconfigs   []hg.Config
	resetCalls  int
	reconfigErr error
	resetErr    error
}

func (f *fakeHGService) Discover(context.Context, string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) Search(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) Suggest(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakeHGService) HotSearch(context.Context) (hg.HotSearch, error)   { return hg.HotSearch{}, nil }
func (f *fakeHGService) ShortRank(context.Context, string, string, string) (hg.ShortRankPage, error) {
	return hg.ShortRankPage{}, nil
}
func (f *fakeHGService) ShortFilterPanel(context.Context, string) ([]hg.FilterRow, error) {
	return nil, nil
}
func (f *fakeHGService) ShortFilter(context.Context, string, map[string]string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) NewReleases(context.Context, string, string) (hg.NewReleasePage, error) {
	return hg.NewReleasePage{}, nil
}
func (f *fakeHGService) GetSeries(context.Context, string) (hg.Series, error) {
	return hg.Series{}, nil
}
func (f *fakeHGService) ListEpisodes(context.Context, string) ([]hg.Episode, error) {
	return nil, nil
}
func (f *fakeHGService) Seasons(context.Context, string) ([]hg.Season, error) { return nil, nil }
func (f *fakeHGService) GetSeriesBatch(context.Context, []string) ([]hg.Series, error) {
	return nil, nil
}
func (f *fakeHGService) SeriesRecommend(context.Context, string) ([]hg.Series, error) {
	return nil, nil
}
func (f *fakeHGService) Person(context.Context, string) (hg.Person, error) { return hg.Person{}, nil }
func (f *fakeHGService) PersonWorks(context.Context, string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) ResolvePlayback(context.Context, string) (hg.Playback, error) {
	return hg.Playback{}, nil
}
func (f *fakeHGService) ListDanmaku(context.Context, string, string, int64, string) (hg.DanmakuPage, error) {
	return hg.DanmakuPage{}, nil
}
func (f *fakeHGService) ListEpisodeComments(context.Context, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListEpisodeReplies(context.Context, string, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListSeriesComments(context.Context, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListSeriesReplies(context.Context, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) Image(context.Context, string) ([]byte, error) { return nil, nil }
func (f *fakeHGService) MediaClient() *http.Client                     { return nil }

func (f *fakeHGService) Reconfigure(cfg hg.Config) error {
	f.mu.Lock()
	f.reconfigs = append(f.reconfigs, cfg)
	err := f.reconfigErr
	f.mu.Unlock()
	return err
}

func (f *fakeHGService) ResetDevice(context.Context) error {
	f.mu.Lock()
	f.resetCalls++
	err := f.resetErr
	f.mu.Unlock()
	return err
}

func TestModeSwitchLazyHGAndDouyinRelease(t *testing.T) {
	feed := stub("推荐", 2)
	ready(t, feed.list[0])
	heldSlot := &slot{v: dy.Video{ID: "held"}}
	ready(t, heldSlot)

	initCalls := 0
	var fake *fakeHGService
	a := withRoots(&app{
		pages:    []*page{feed},
		held:     heldSlot,
		hgDirect: true,
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			initCalls++
			fake = &fakeHGService{}
			return fake, nil
		},
	})
	a.sync()
	if !feed.list[0].vp.Playing() {
		t.Fatal("expected Douyin slot to be playing before switching mode")
	}

	tt := newTester(a)
	tt.Frame()
	if a.hg != nil || initCalls != 0 {
		t.Fatalf("expected lazy HG init to stay idle in Douyin mode: hg=%v calls=%d", a.hg, initCalls)
	}

	// Open popover via brand switcher and switch to MyHongguo.
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.brandMenuOpen || !tt.HasText("红果短剧") || !tt.HasText("哔哩哔哩") {
		t.Fatalf("brand popover did not open: open=%v texts=%q", a.brandMenuOpen, tt.Texts())
	}
	for _, hidden := range []string{"刷抖音 · 直播 · 精选", "免费短剧 · 漫剧 · 榜单", "B站首页 · 热门 · 弹幕"} {
		if tt.HasText(hidden) {
			t.Fatalf("brand popover unexpectedly showed subtitle %q", hidden)
		}
	}
	if err := tt.Click("切换到 红果短剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if a.mode != modeHongguo || a.brandMenuOpen {
		t.Fatalf("after switch to Hongguo: mode=%v menuOpen=%v", a.mode, a.brandMenuOpen)
	}
	if initCalls != 1 || a.hg == nil || a.hg.svc != fake {
		t.Fatalf("expected HG initialized once: calls=%d hg=%+v", initCalls, a.hg)
	}
	if feed.list[0].vp != nil || a.held != nil {
		t.Fatalf("expected Douyin playback released on leave: vp=%v held=%v", feed.list[0].vp, a.held)
	}

	// Guard: sync and fill in modeHongguo must never play Douyin slots.
	ready(t, feed.list[0])
	feed.list[0].vp.Pause()
	a.sync()
	a.fill()
	if feed.list[0].vp.Playing() {
		t.Fatal("Douyin slot started playing while in Hongguo mode")
	}

	// Mode-switch shortcuts (Cmd/Ctrl+1/2/3) are intentionally unbound to avoid conflicts.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeHongguo {
		t.Fatalf("Cmd+1 should not switch mode: mode=%v", a.mode)
	}

	// Switch back to Douyin via brand switcher popover (no shortcut hint shown).
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("⌘1") || tt.HasText("Ctrl+1") || tt.HasText("⌘2") || tt.HasText("Ctrl+2") || tt.HasText("⌘3") || tt.HasText("Ctrl+3") {
		t.Fatalf("brand popover still shows mode shortcut hints: %q", tt.Texts())
	}
	if err := tt.Click("切换到 抖音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeDouyin {
		t.Fatalf("clicking 抖音 did not switch back to Douyin: mode=%v", a.mode)
	}
	if !feed.list[0].vp.Playing() {
		t.Fatal("expected Douyin slot to resume playing on returning to Douyin mode")
	}

	// Switch to Hongguo again via popover: must reuse existing hgApp.
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("切换到 红果短剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeHongguo || initCalls != 1 {
		t.Fatalf("second switch to Hongguo: mode=%v initCalls=%d", a.mode, initCalls)
	}
}

func TestBrandMenuEscapeAndOutsideClick(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1), stub("搜索：猫", 1)}})
	tt := newTester(a)
	tt.Frame()

	a.brandMenuOpen = true
	tt.Frame()
	if !tt.HasText("抖音") || !tt.HasText("红果短剧") || !tt.HasText("哔哩哔哩") {
		t.Fatalf("expected brand menu visible: %q", tt.Texts())
	}

	// First Escape closes brandMenuOpen without popping the child page.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.brandMenuOpen || len(a.pages) != 2 {
		t.Fatalf("first Escape: menuOpen=%v pages=%d", a.brandMenuOpen, len(a.pages))
	}

	// Second Escape pops the child page as usual.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(a.pages) != 1 {
		t.Fatalf("second Escape did not pop page: pages=%d", len(a.pages))
	}

	// Clicking outside the popover closes it.
	a.brandMenuOpen = true
	tt.Frame()
	tt.ClickAt(900, 500)
	tt.Frame()
	if a.brandMenuOpen {
		t.Fatal("outside click did not dismiss brand popover")
	}
}

func TestSettingsModeAndHGRoundTrip(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")

	// Backward compatibility: legacy settings.json without mode or hgDirect.
	if err := os.WriteFile(file, []byte(`{"autoNext":true,"volume":0.6}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.mode != modeDouyin || !a.hgDirect || !a.autoNext || a.volume != 0.6 {
		t.Fatalf("legacy load mismatch: mode=%v hgDirect=%v autoNext=%v volume=%v", a.mode, a.hgDirect, a.autoNext, a.volume)
	}

	// Mutate mode and Hongguo settings, save, and reload into a fresh app.
	a.mode = modeHongguo
	a.hgDirect = false
	a.hgSignerURL = "https://signer.example/sign"
	a.hgSignerToken = "secret-token"
	a.saveSettings()

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"mode": "hongguo"`, `"hgDirect": false`, `"hgSignerURL": "https://signer.example/sign"`, `"hgSignerToken": "secret-token"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("saved JSON missing %s:\n%s", want, text)
		}
	}

	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	if next.mode != modeHongguo || next.hgDirect || next.hgSignerURL != "https://signer.example/sign" || next.hgSignerToken != "secret-token" {
		t.Fatalf("round-trip mismatch: mode=%v hgDirect=%v url=%q tok=%q", next.mode, next.hgDirect, next.hgSignerURL, next.hgSignerToken)
	}
}

func TestHongguoShellViewAndAccentIsolation(t *testing.T) {
	origLightAccent := lightPal.accent
	origDarkAccent := darkPal.accent

	a := &app{
		mode:     modeHongguo,
		c:        &dy.Client{},
		hgDirect: true,
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return &fakeHGService{}, nil
		},
	}
	tt := newTester(a)
	tt.Frame()

	for _, want := range []string{"Jvideo · 红果", "推荐", "真人剧", "漫剧", "发现", "追剧"} {
		if !tt.HasText(want) {
			t.Fatalf("Hongguo view missing %q: %q", want, tt.Texts())
		}
	}
	// Douyin-only top-right controls must be hidden in MyHongguo mode.
	texts := tt.Texts()
	for _, forbidden := range []string{"登录", "私信", "通知"} {
		if slices.Contains(texts, forbidden) {
			t.Fatalf("Hongguo view unexpectedly rendered Douyin button %q: %q", forbidden, texts)
		}
		if err := tt.Click(forbidden); err == nil {
			t.Fatalf("Hongguo view unexpectedly allowed clicking Douyin button %q", forbidden)
		}
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("expected shared settings button in Hongguo view: %v", err)
	}
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("settings dialog did not open from Hongguo view")
	}
	if pal.accent != hongguoAccent {
		t.Fatalf("expected Hongguo accent %v, got %v", hongguoAccent, pal.accent)
	}
	if lightPal.accent != origLightAccent || darkPal.accent != origDarkAccent {
		t.Fatal("mode palette mutated package-level lightPal or darkPal")
	}
}

func TestHGSettingsReconfigureAndReset(t *testing.T) {
	fake := &fakeHGService{}
	a := withRoots(&app{
		pages:    []*page{stub("推荐", 1)},
		mode:     modeHongguo,
		hgDirect: true,
		posted:   make(chan func(), 16),
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return fake, nil
		},
	})
	tt := newTester(a)
	tt.Frame()

	// Open settings from Hongguo top-right controls (opens on 频道与账号).
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsChannels {
		t.Fatalf("settings did not open on 频道与账号: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "高级 · 红果签名与设备")
	tt.Frame()
	if !tt.HasText("红果绕过系统代理") || !tt.HasText("留空使用内置签名") || !tt.HasText("安全警告：仅限自建或可信签名服务") {
		t.Fatalf("Hongguo advanced settings missing: %q", tt.Texts())
	}

	// Toggling direct switch immediately calls Reconfigure.
	tvClickScrolled(t, a, tt, "红果直连开关")
	tt.Frame()
	fake.mu.Lock()
	if len(fake.reconfigs) != 1 || fake.reconfigs[0].Direct {
		t.Fatalf("expected Reconfigure(Direct=false), got %+v", fake.reconfigs)
	}
	fake.mu.Unlock()

	// The signer URL/Token changed apply as the settings close.
	a.hgSignerURL = "https://sign.local/v1"
	a.hgSignerToken = "abc"
	if err := tt.Click("关闭设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fake.mu.Lock()
	if len(fake.reconfigs) != 2 || fake.reconfigs[1].SignerURL != "https://sign.local/v1" || fake.reconfigs[1].SignerToken != "abc" {
		t.Fatalf("expected Reconfigure with signer settings, got %+v", fake.reconfigs)
	}
	fake.mu.Unlock()

	// 重置, the settings opened again, invokes ResetDevice asynchronously and posts toast.
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "重置")
	deadline := time.After(2 * time.Second)
	for a.hgResetBusy {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("resetHGDevice did not post completion")
		}
	}
	fake.mu.Lock()
	resets := fake.resetCalls
	fake.mu.Unlock()
	if resets != 1 {
		t.Fatalf("expected 1 ResetDevice call, got %d", resets)
	}
	if a.toast != "已重置红果匿名设备" {
		t.Fatalf("unexpected toast after reset: %q", a.toast)
	}
}

func TestBrandSwitcherPositionUnifiedAcrossModesAndPages(t *testing.T) {
	if got := brandBarLeftFor("windows"); got != 20 {
		t.Fatalf("brandBarLeftFor(windows) = %v, want 20", got)
	}
	if got := brandBarLeftFor("darwin"); got != contentLeft+8 {
		t.Fatalf("brandBarLeftFor(darwin) = %v, want %v", got, contentLeft+8)
	}

	feed := stub("推荐", 1)
	picks := stub("精选", 2)
	picks.grid = true
	a := &app{
		picks:    picks,
		feed:     feed,
		pages:    []*page{feed},
		hgDirect: true,
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return &fakeHGService{}, nil
		},
	}
	tt := newTester(a)

	measure := func(label string) (float32, float32) {
		tt.Frame()
		box, ok := tt.Find("切换模式")
		if !ok {
			t.Fatalf("%s: brand switcher not found", label)
		}
		if box.X != a.brandMenuLeft() {
			t.Fatalf("%s: brand switcher X=%v != brandMenuLeft=%v", label, box.X, a.brandMenuLeft())
		}
		return box.X, box.Y
	}

	dyFeedX, dyFeedY := measure("Douyin 推荐")

	a.root(picks)
	dyPicksX, dyPicksY := measure("Douyin 精选")

	a.switchMode(modeHongguo)
	hgDiscX, hgDiscY := measure("Hongguo 发现")

	a.hgSelectRoot(hgRootRank)
	hgRankX, hgRankY := measure("Hongguo 榜单")

	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{"Douyin 精选", dyPicksX, dyPicksY},
		{"Hongguo 发现", hgDiscX, hgDiscY},
		{"Hongguo 榜单", hgRankX, hgRankY},
	} {
		if tc.x != dyFeedX || tc.y != dyFeedY {
			t.Fatalf("brand switcher jumped on %s: got (%v, %v), want (%v, %v)", tc.name, tc.x, tc.y, dyFeedX, dyFeedY)
		}
	}
}

func TestBrandLogoPerMode(t *testing.T) {
	a := &app{}
	cases := []struct {
		mode appMode
		want *ui.Bitmap
	}{
		{modeDouyin, logo},
		{modeHongguo, hongguoLogo},
		{modeBili, biliLogo},
		{modeNetease, neteaseLogo},
	}
	seen := make(map[*ui.Bitmap]appMode, len(cases))
	for _, tc := range cases {
		a.mode = tc.mode
		got := a.brandLogo()
		if got == nil || got != tc.want {
			t.Fatalf("%s brandLogo = %v, want non-nil %v", tc.mode, got, tc.want)
		}
		if prev, dup := seen[got]; dup {
			t.Fatalf("%s shares bitmap with %s", tc.mode, prev)
		}
		seen[got] = tc.mode
	}
}

func TestModeLogosTransparentCorners(t *testing.T) {
	assets := []struct {
		name string
		raw  []byte
	}{
		{"logo.png", logoPNG},
		{"hongguo_logo.png", hongguoLogoPNG},
		{"bili_logo.png", biliLogoPNG},
		{"netease_logo.png", neteaseLogoPNG},
	}
	for _, asset := range assets {
		img, err := png.Decode(bytes.NewReader(asset.raw))
		if err != nil {
			t.Fatalf("decode %s: %v", asset.name, err)
		}
		b := img.Bounds()
		if b.Dx() != 128 || b.Dy() != 128 {
			t.Fatalf("%s size = %dx%d, want 128x128", asset.name, b.Dx(), b.Dy())
		}
		corners := [][2]int{
			{b.Min.X, b.Min.Y},
			{b.Max.X - 1, b.Min.Y},
			{b.Min.X, b.Max.Y - 1},
			{b.Max.X - 1, b.Max.Y - 1},
		}
		for _, pt := range corners {
			_, _, _, alpha := img.At(pt[0], pt[1]).RGBA()
			if alpha != 0 {
				t.Fatalf("%s corner (%d,%d) alpha = %d, want 0 (transparent rounded corner)", asset.name, pt[0], pt[1], alpha)
			}
		}
	}
}

func TestStartupRemembersLastModeAndFallsBackToDouyin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")

	// First launch without settings file defaults to Douyin.
	first := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	first.loadSettings(file)
	if first.mode != modeDouyin || first.windowTitle() != "Jvideo · 抖音" {
		t.Fatalf("first launch: mode=%v title=%q", first.mode, first.windowTitle())
	}

	// Switching mode persists immediately so next launch reopens it.
	first.newHGService = func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil }
	first.newBiliService = func(bili.Config) bili.Service { return &stubBiliService{} }
	first.switchMode(modeBili)

	second := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	second.loadSettings(file)
	if second.mode != modeBili || second.windowTitle() != "Jvideo · B站" {
		t.Fatalf("second launch: mode=%v title=%q", second.mode, second.windowTitle())
	}

	// Removed or unknown mode strings safely fall back to Douyin.
	for _, legacy := range []string{"tiktok", "youtube", "renren", "tvbox", "unknown"} {
		if got := parseAppMode(legacy); got != modeDouyin {
			t.Fatalf("parseAppMode(%q) = %v, want modeDouyin", legacy, got)
		}
	}
}

func TestOptionalModulesBrandMenuSettingsAndAddLater(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	// Simulate an installer that only enabled Bilibili while legacy mode was Douyin.
	if err := os.WriteFile(file, []byte(`{"mode":"douyin","enabledModes":["bilibili"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	hgCalls := 0
	a := withRoots(&app{
		pages: []*page{stub("推荐", 1)},
		newHGService: func(hg.Config) (hg.Service, error) {
			hgCalls++
			return &fakeHGService{}, nil
		},
		newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
	})
	a.loadSettings(file)
	a.openHubLog()

	// Startup must land on Bilibili instead of disabled Douyin.
	if a.mode != modeBili || a.windowTitle() != "Jvideo · B站" {
		t.Fatalf("startup mode=%v title=%q, want modeBili", a.mode, a.windowTitle())
	}
	// Disabled mode cannot be switched to directly, and Hongguo background tick is ignored.
	a.switchMode(modeHongguo)
	if a.mode != modeBili || hgCalls != 0 {
		t.Fatalf("disabled Hongguo should not activate: mode=%v hgCalls=%d", a.mode, hgCalls)
	}
	a.hgReleaseTick()
	if hgCalls != 0 {
		t.Fatalf("hgReleaseTick should skip when Hongguo is disabled, calls=%d", hgCalls)
	}

	// Single enabled mode cannot be turned off.
	if a.setModeEnabled(modeBili, false) {
		t.Fatalf("expected disabling last remaining module to fail")
	}

	a.ensureBili()
	tt := newTester(a)

	// With one visible module the top-left brand is a plain label with
	// direct actions (#523): no switcher menu, "添加更多功能" shown inline.
	tt.Frame()
	if _, found := tt.Find("切换模式"); found {
		t.Fatalf("single visible mode should not offer the brand switcher: %q", tt.Texts())
	}
	if _, ok := tt.Access("添加更多功能"); !ok {
		t.Fatalf("single visible mode missing add-more action: %q", tt.Texts())
	}
	if tt.HasText("抖音") || tt.HasText("红果短剧") || tt.HasText("网易云音乐") || tt.HasText("番茄小说") {
		t.Fatalf("top bar leaked disabled modules: %q", tt.Texts())
	}

	// Click "添加更多功能" -> opens Settings on 频道与账号 page.
	if err := tt.Click("添加更多功能"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsChannels {
		t.Fatalf("expected settingsChannels open, open=%v page=%v", a.settingsOpen, a.settingsPage)
	}
	if a.isModeEnabled(modeDouyin) || a.isModeEnabled(modeHongguo) || !a.isModeEnabled(modeBili) {
		t.Fatalf("unexpected enabled mode state")
	}

	// Add Hongguo from the module manager.
	tvClickScrolled(t, a, tt, "添加红果短剧")
	tt.Frame()
	if !a.isModeEnabled(modeHongguo) {
		t.Fatalf("Hongguo was not enabled after clicking 添加红果短剧")
	}

	// Open Hongguo directly from the module manager.
	tvClickScrolled(t, a, tt, "打开红果短剧")
	tt.Frame()
	if a.settingsOpen || a.mode != modeHongguo || hgCalls != 1 {
		t.Fatalf("after clicking 打开红果短剧: settingsOpen=%v mode=%v hgCalls=%d", a.settingsOpen, a.mode, hgCalls)
	}

	// Hub providers should only include enabled modes (Hongguo + Bilibili), never disabled Douyin/NetEase.
	ps := a.hubProviders()
	for _, p := range ps {
		if p.Source() == hub.Douyin || p.Source() == hub.Netease {
			t.Fatalf("hubProviders included disabled source %v", p.Source())
		}
	}

	// Disabling the currently active module (Hongguo) switches back to Bilibili and releases Hongguo state.
	if !a.setModeEnabled(modeHongguo, false) {
		t.Fatalf("expected disabling Hongguo to succeed")
	}
	if a.mode != modeBili || a.hg != nil {
		t.Fatalf("after disabling active Hongguo: mode=%v hg=%v", a.mode, a.hg)
	}

	// Verify persistence across reload.
	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	reloaded.loadSettings(file)
	if !slices.Equal(reloaded.enabledModeList(), []appMode{modeBili}) || reloaded.mode != modeBili {
		t.Fatalf("reloaded enabled=%v mode=%v, want [bilibili] modeBili", reloaded.enabledModeList(), reloaded.mode)
	}
}

func TestOptionalModuleAddAutoInstallsMissingResources(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(file, []byte(`{"mode":"netease","enabledModes":["netease"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	hevcInstalled := false
	wv2Installed := false
	hevcCalls := 0
	wv2Calls := 0

	a := withRoots(&app{
		pages:             []*page{stub("推荐", 1)},
		posted:            make(chan func(), 32),
		newNeteaseService: func(netease.Config) netease.Service { return &stubNeteaseService{} },
		hasHEVCFn: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return hevcInstalled
		},
		hasWebView2Fn: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return wv2Installed
		},
		installHEVCExt: func(_ context.Context, _ bool, progress func(int)) (bool, error) {
			progress(50)
			mu.Lock()
			hevcCalls++
			hevcInstalled = true
			mu.Unlock()
			progress(100)
			return false, nil
		},
		installWebView2Mod: func(_ context.Context, progress func(string, float64)) error {
			progress("正在安装 WebView2…", 0.5)
			mu.Lock()
			wv2Calls++
			wv2Installed = true
			mu.Unlock()
			return nil
		},
	})
	a.loadSettings(file)
	a.ensureNetease()
	a.openSettings(settingsChannels)

	tt := newTester(a)
	if !tt.HasText("缺少 WebView2 运行时（登录必需，添加后自动安装）") {
		t.Fatalf("missing WebView2 pre-warning in module list: %q", tt.Texts())
	}
	if !tt.HasText("缺少 HEVC 视频扩展（播放必需，添加后自动安装）") {
		t.Fatalf("missing HEVC pre-warning in module list: %q", tt.Texts())
	}

	// Add Hongguo -> must auto-start HEVC install and report readiness.
	tvClickScrolled(t, a, tt, "添加红果短剧")
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		tt.Frame()
		mu.Lock()
		done := hevcInstalled && hevcCalls == 1
		mu.Unlock()
		if done && tt.HasText("已安装 · 支持红果短剧播放与高清视频硬解") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.hasHEVCDecoder() || hevcCalls != 1 {
		t.Fatalf("expected auto HEVC install on adding Hongguo, installed=%v calls=%d", a.hasHEVCDecoder(), hevcCalls)
	}

	// Add Douyin -> must auto-start WebView2 install and report readiness.
	if err := tt.Click("添加抖音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		tt.Frame()
		mu.Lock()
		done := wv2Installed && wv2Calls == 1
		mu.Unlock()
		if done && tt.HasText("已安装 · 抖音登录与互动已就绪") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.hasWebView2Runtime() || wv2Calls != 1 {
		t.Fatalf("expected auto WebView2 install on adding Douyin, installed=%v calls=%d", a.hasWebView2Runtime(), wv2Calls)
	}
}

// #194: 循环切换模式 (M) cycles through every Jvideo mode, 网易云 and 番茄小说 too.
func TestCycleModeKey(t *testing.T) {
	a := withRoots(&app{
		pages:             []*page{stub("推荐", 1)},
		posted:            make(chan func(), 16),
		newHGService:      func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
		newBiliService:    func(bili.Config) bili.Service { return &stubBiliService{} },
		newNeteaseService: func(netease.Config) netease.Service { return &stubNeteaseService{} },
		newFQService:      newOfflineFQService,
		newWRClient:       offlineWRClient,
	})
	tt := newTester(a)
	tt.Frame()
	want := []appMode{modeHongguo, modeBili, modeNetease, modeFanqie, modeWeread, modeDouyin}
	for _, w := range want {
		tt.Key(0, ui.KeyM)
		tt.Frame()
		if a.mode != w {
			t.Fatalf("M went to %v, want %v", a.mode, w)
		}
	}
}

// #197: mode ordering and hiding persist in settings.json, govern brand menu,
// edge dock, and mode cycling, and keep at least one mode visible.
func TestModeLayoutSettingsAndEdgeDock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{
		pages:             []*page{stub("推荐", 1)},
		posted:            make(chan func(), 16),
		newHGService:      func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
		newBiliService:    func(bili.Config) bili.Service { return &stubBiliService{} },
		newNeteaseService: func(netease.Config) netease.Service { return &stubNeteaseService{} },
	})
	a.loadSettings(file)
	tt := newTester(a)
	a.openSettings(settingsChannels)
	tt.Frame()

	// Move 红果短剧 up to first and hide 网易云音乐.
	tvClickScrolled(t, a, tt, "红果短剧 上移")
	tt.Frame()
	tvClickScrolled(t, a, tt, "显示 网易云音乐")
	tt.Frame()
	if got := a.modes.ordered()[0]; got != modeHongguo {
		t.Fatalf("first mode = %v, want modeHongguo", got)
	}
	if slices.Contains(a.visibleModes(), modeNetease) {
		t.Fatalf("hidden modeNetease still in visibleModes: %v", a.visibleModes())
	}

	a.saveSettings()
	reloaded := &app{}
	reloaded.loadSettings(file)
	if reloaded.modes.ordered()[0] != modeHongguo || !reloaded.modes.hidden[modeNetease] {
		t.Fatalf("reloaded layout mismatch: order=%v hidden=%v", reloaded.modes.ordered(), reloaded.modes.hidden)
	}

	// Edge dock appears while playing after dwelling at the left edge and switches mode on click.
	a.settingsOpen = false
	tt.Frame()
	tt.Move(2, 300)
	tt.Frame()
	tt.Advance(dockDwell + 20*time.Millisecond)
	tt.Frame()
	if !a.edge.open {
		t.Fatal("edge mode dock did not open after dwelling at left edge")
	}
	if err := tt.Click("切换到 红果短剧"); err != nil {
		t.Fatalf("click mode in edge dock: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.mode != modeHongguo || a.edge.open {
		t.Fatalf("after edge dock click: mode=%v open=%v", a.mode, a.edge.open)
	}
}

// #261: 退出 Jvideo at the bottom of the top-left brand menu runs the shared quit path.
func TestBrandMenuQuits(t *testing.T) {
	quitCalled := 0
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		quitFn: func() { quitCalled++ },
	})
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("退出 Jvideo") {
		t.Fatalf("brand menu missing 退出 Jvideo: %q", tt.Texts())
	}
	if err := tt.Click("退出 Jvideo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quitCalled != 1 || a.brandMenuOpen {
		t.Fatalf("after 退出 Jvideo: quitCalled=%d brandMenuOpen=%v", quitCalled, a.brandMenuOpen)
	}
}

// #523: with one visible mode the brand menu has nothing to switch, so the
// brand shows as a label and its actions sit in the top bar; 退出 Jvideo asks
// first. Two visible modes bring the switcher back.
func TestSingleVisibleModeShowsBrandActionsDirectly(t *testing.T) {
	quits := 0
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		enabledModes: []appMode{modeDouyin},
		quitFn:       func() { quits++ },
	})
	tt := newTester(a)
	tt.Frame()
	a.brandMenuOpen = true
	tt.Frame()
	if _, found := tt.Access("切换模式"); found || a.brandMenuOpen {
		t.Fatalf("single mode still shows the switcher: open=%v texts=%q", a.brandMenuOpen, tt.Texts())
	}
	manage, hasManage := tt.Find("添加更多功能")
	quit, hasQuit := tt.Find("退出 Jvideo")
	if !hasManage || !hasQuit || manage.Y != quit.Y || manage.X >= quit.X {
		t.Fatalf("expected inline 添加更多功能 then 退出 Jvideo, got manage=%+v quit=%+v texts=%q", manage, quit, tt.Texts())
	}
	if search, ok := tt.Access("搜索"); ok && quit.X+quit.W > search.Bounds.X {
		t.Fatalf("退出 Jvideo %+v overlaps 搜索 %+v", quit, search.Bounds)
	}

	if err := tt.Click("退出 Jvideo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 0 || !tt.HasText("确定退出 Jvideo？") {
		t.Fatalf("expected confirmation before quitting, got %d quits and texts %q", quits, tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 0 || a.quitConfirmOpen {
		t.Fatalf("cancel: quit %d times, confirmation open %v", quits, a.quitConfirmOpen)
	}
	if err := tt.Click("退出 Jvideo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("退出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 1 || a.quitConfirmOpen {
		t.Fatalf("confirm: quit %d times, confirmation open %v", quits, a.quitConfirmOpen)
	}

	if err := tt.Click("添加更多功能"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsChannels {
		t.Fatalf("添加更多功能 opened settings=%v page=%v", a.settingsOpen, a.settingsPage)
	}
	a.settingsOpen = false

	a.enabledModes = []appMode{modeDouyin, modeBili}
	tt.Frame()
	if _, found := tt.Access("切换模式"); !found {
		t.Fatalf("switcher missing with two visible modes: %q", tt.Texts())
	}
	if _, found := tt.Find("退出 Jvideo"); found {
		t.Fatalf("退出 Jvideo shown outside the multi-mode menu: %q", tt.Texts())
	}
}

// #728: both root/home pages and search sub-pages across modes offer the left-edge mode dock.
func TestEdgeDockAcrossModes(t *testing.T) {
	a := withRoots(&app{
		pages:             []*page{stub("推荐", 1)},
		posted:            make(chan func(), 16),
		newHGService:      func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
		newBiliService:    func(bili.Config) bili.Service { return &stubBiliService{} },
		newNeteaseService: func(netease.Config) netease.Service { return &stubNeteaseService{} },
	})
	a.picks.grid = true
	tt := newTester(a)

	dwell := func(x, y float32, d time.Duration) {
		tt.Move(x, y)
		tt.Frame()
		tt.Advance(d)
		tt.Frame()
	}
	resetPointer := func() {
		a.edge = modeDock{}
		tt.Move(500, 380)
		tt.Frame()
	}

	for _, tc := range []struct {
		name string
		open func()
	}{
		{"douyin-picks", func() { a.switchMode(modeDouyin); a.root(a.picks) }},
		{"hongguo", func() { a.switchMode(modeHongguo) }},
		{"bili", func() { a.switchMode(modeBili) }},
		{"netease", func() { a.switchMode(modeNetease) }},
		{"fanqie", func() { a.switchMode(modeFanqie) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.open()
			resetPointer()
			if _, ok := tt.Find("切换模式"); !ok {
				t.Fatalf("%s root missing brandSwitcher: %q", tc.name, tt.Texts())
			}
			dwell(32, 380, 200*time.Millisecond)
			if a.edge.open {
				t.Fatal("hovering the sidebar opened the mode dock")
			}
			dwell(2, 380, 200*time.Millisecond)
			if _, ok := tt.Find("切换到 红果短剧"); !ok {
				t.Fatalf("%s root page did not show the mode dock on left-edge dwell", tc.name)
			}
			resetPointer()
			if err := tt.Click("切换模式"); err != nil {
				t.Fatal(err)
			}
			dwell(2, 380, 200*time.Millisecond)
			if !a.brandMenuOpen || a.edge.open {
				t.Fatal("the brand menu should keep exclusive control of the edge")
			}
			a.brandMenuOpen = false
			resetPointer()
		})
	}
}
