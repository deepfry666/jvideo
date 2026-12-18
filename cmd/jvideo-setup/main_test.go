package main

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/installer"
)

type stubPlatform struct {
	defaultDir string
	existing   installer.ExistingInstall
	freeSpace  uint64
	running    bool
	launched   string
	regWritten bool
	regDeleted bool
	userWiped  bool
	shortcuts  map[string]string
}

func (p *stubPlatform) DefaultInstallDir() string                  { return p.defaultDir }
func (p *stubPlatform) ExistingInstall() installer.ExistingInstall { return p.existing }
func (p *stubPlatform) FreeDiskSpace(string) (uint64, error)       { return p.freeSpace, nil }
func (p *stubPlatform) HasRunningApp(string) (bool, error)         { return p.running, nil }
func (p *stubPlatform) CloseRunningApp(string) error               { p.running = false; return nil }
func (p *stubPlatform) CreateShortcut(lnk, target, _, _, _ string) error {
	if p.shortcuts == nil {
		p.shortcuts = map[string]string{}
	}
	p.shortcuts[lnk] = target
	return nil
}
func (p *stubPlatform) RemoveShortcut(lnk string) error { delete(p.shortcuts, lnk); return nil }
func (p *stubPlatform) DesktopShortcutPath() string     { return "/desktop/Jvideo.lnk" }
func (p *stubPlatform) StartMenuShortcutPath() string   { return "/startmenu/Jvideo.lnk" }
func (p *stubPlatform) WriteUninstallRegistry(installer.Metadata, string, string) error {
	p.regWritten = true
	return nil
}
func (p *stubPlatform) DeleteUninstallRegistry() error     { p.regDeleted = true; return nil }
func (p *stubPlatform) DeleteLoginEntry() error            { return nil }
func (p *stubPlatform) RemoveUserDataDirs() error          { p.userWiped = true; return nil }
func (p *stubPlatform) LaunchApp(exe string) error         { p.launched = exe; return nil }
func (p *stubPlatform) ScheduleSelfDeleteDir(string) error { return nil }
func (p *stubPlatform) RefreshShellIcons(...string)        {}

func makeTestBundle(t *testing.T) *installer.Bundle {
	t.Helper()
	tmp := t.TempDir()
	stage := filepath.Join(tmp, "stage")
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "Jvideo.exe"), []byte("jvideo-app-bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload, meta, err := installer.PackPayload(stage, installer.Metadata{Version: "0.2.0", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(tmp, "stub.exe")
	if err := os.WriteFile(stub, []byte("stub-bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "jvideo-setup-0.2.0-amd64.exe")
	if err := installer.AppendBundle(stub, out, payload, meta); err != nil {
		t.Fatal(err)
	}
	b, err := installer.OpenBundle(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitScreen(t *testing.T, s *setupApp, tt *ui.Tester, want setupScreen) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		got := s.screen
		s.mu.Unlock()
		if got == want {
			tt.Frame()
			return
		}
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	s.mu.Lock()
	got := s.screen
	s.mu.Unlock()
	t.Fatalf("timed out waiting for screen %v, got %v (err=%q)", want, got, s.errMsg)
}

func TestParseCLIArgs(t *testing.T) {
	c := parseCLIArgs(`C:\Temp\jvideo-setup-0.1.0-amd64.exe`, []string{"/S", "--launch", `/D=D:\Apps\Jvideo`, "--modes=bili,netease"})
	if !c.silent || !c.launch || c.uninstall || c.dir != `D:\Apps\Jvideo` || !slices.Equal(c.modes, []string{"bilibili", "netease"}) {
		t.Fatalf("unexpected cli: %+v", c)
	}
	u := parseCLIArgs(`C:\Users\me\AppData\Local\Programs\Jvideo\Uninstall.exe`, nil)
	if !u.uninstall || u.silent || u.launch {
		t.Fatalf("expected uninstall mode from Uninstall.exe: %+v", u)
	}
}

func TestRunSilentInstallAndLaunch(t *testing.T) {
	bundle := makeTestBundle(t)
	dest := filepath.Join(t.TempDir(), "Jvideo")
	plat := &stubPlatform{
		defaultDir: dest,
		running:    true,
	}
	if err := runSilent(cliArgs{silent: true, launch: true, dir: dest}, bundle, plat); err != nil {
		t.Fatalf("runSilent launch failed: %v", err)
	}
	if !plat.regWritten {
		t.Fatalf("expected uninstall registry to be written")
	}
	wantExe := filepath.Join(dest, installer.ExeName)
	if plat.launched != wantExe {
		t.Fatalf("launched = %q, want %q", plat.launched, wantExe)
	}

	// Without --launch, silent install must not launch the app.
	plat2 := &stubPlatform{defaultDir: dest}
	if err := runSilent(cliArgs{silent: true, dir: dest}, bundle, plat2); err != nil {
		t.Fatalf("runSilent no-launch failed: %v", err)
	}
	if plat2.launched != "" {
		t.Fatalf("unexpected launch without --launch: %q", plat2.launched)
	}
}

func TestInstallerUIChineseCustomOptionsAndContextMenu(t *testing.T) {
	bundle := makeTestBundle(t)
	dest := filepath.Join(t.TempDir(), "Jvideo")
	plat := &stubPlatform{
		defaultDir: dest,
		freeSpace:  128 << 30,
		running:    true,
	}
	s := newSetupApp(cliArgs{}, bundle, plat)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	s.dark = true
	s.themePicked = true
	var quitCalled bool
	s.quitFn = func() { quitCalled = true }

	tt := ui.NewTester(s.view, winWidth, winHeight)
	if !tt.HasText("立即安装") || !tt.HasText("v0.2.0") || !tt.HasText("自定义安装选项") {
		t.Fatalf("missing Chinese install screen texts: %q", tt.Texts())
	}

	// Expand custom options and verify modern Chinese in-app right-click menu on path input.
	if err := tt.Click("自定义安装选项"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(450 * time.Millisecond)
	if !tt.HasText("创建桌面快捷方式") || !tt.HasText("浏览…") {
		t.Fatalf("custom options did not expand: %q", tt.Texts())
	}
	r, ok := tt.Find("安装目录")
	if !ok {
		t.Fatalf("install directory input not found")
	}
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if !slices.Contains(tt.Menu(), "全选") || !tt.HasText("全选") {
		t.Fatalf("expected in-app Chinese context menu on install path input, menu=%q", tt.Menu())
	}
	tt.CloseMenu()
	tt.Frame()

	// Start install -> running app prompt -> confirm close -> install done.
	if err := tt.Click("立即安装"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenConfirmClose)
	if !tt.HasText("检测到 Jvideo 正在运行") {
		t.Fatalf("expected running-app prompt, texts=%q", tt.Texts())
	}
	if err := tt.Click("关闭 Jvideo 并继续"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenInstallDone)
	if !tt.HasText("Jvideo 安装完成") || !plat.regWritten {
		t.Fatalf("expected install complete, texts=%q reg=%v", tt.Texts(), plat.regWritten)
	}
	if err := tt.Click("立即启动 Jvideo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !quitCalled || plat.launched != filepath.Join(dest, "Jvideo.exe") {
		t.Fatalf("expected launch & quit: quit=%v launched=%q", quitCalled, plat.launched)
	}
}

func TestUninstallerUI(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "Jvideo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "Jvideo.exe"), []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	plat := &stubPlatform{defaultDir: dest, existing: installer.ExistingInstall{Found: true, InstallDir: dest, Version: "0.2.0"}}
	s := newSetupApp(cliArgs{uninstall: true}, nil, plat)
	s.dark = false
	s.themePicked = true
	tt := ui.NewTester(s.view, winWidth, winHeight)

	if !tt.HasText("卸载 Jvideo") || !tt.HasText("确认卸载") {
		t.Fatalf("missing Chinese uninstall screen texts: %q", tt.Texts())
	}
	if err := tt.Click("确认卸载"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenUninstallDone)
	if !tt.HasText("已卸载 Jvideo") || !plat.regDeleted {
		t.Fatalf("expected uninstall complete, texts=%q regDeleted=%v", tt.Texts(), plat.regDeleted)
	}
}

func TestInstallerUIContentNotObscuredByBackdrop(t *testing.T) {
	bundle := makeTestBundle(t)
	for _, tc := range []struct {
		name   string
		dark   bool
		screen setupScreen
		cta    string
	}{
		{"light-ready", false, screenInstallReady, "立即安装"},
		{"dark-ready", true, screenInstallReady, "立即安装"},
		{"light-done", false, screenInstallDone, "立即启动 Jvideo"},
		{"dark-done", true, screenInstallDone, "立即启动 Jvideo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "Jvideo")
			plat := &stubPlatform{defaultDir: dest, freeSpace: 64 << 30}
			s := newSetupApp(cliArgs{}, bundle, plat)
			s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
			s.dark = tc.dark
			s.themePicked = true
			s.screen = tc.screen
			s.finalInstallDir = dest

			tt := ui.NewTester(s.view, winWidth, winHeight)
			img := tt.Image()
			r, ok := tt.Find(tc.cta)
			if !ok {
				t.Fatalf("CTA %q not found", tc.cta)
			}

			// The CTA button fills with accent #fe2c55; if the backdrop veil paints above
			// the frame, these pixels are washed out to light white/gray or dark #0b0c10.
			accentPixels := 0
			total := 0
			x0, x1 := int(r.X)+2, int(r.X+r.W)-2
			y0, y1 := int(r.Y)+2, int(r.Y+r.H)-2
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					px := img.RGBAAt(x, y)
					total++
					if px.R > 220 && px.G < 80 && px.B < 110 {
						accentPixels++
					}
				}
			}
			if total == 0 || accentPixels < total/3 {
				sample := img.RGBAAt(int(r.X)+6, int(r.Y+r.H/2))
				t.Fatalf("CTA %q obscured by backdrop: accentPixels=%d/%d sampleRGBA=%+v rect=%+v",
					tc.cta, accentPixels, total, sample, r)
			}
		})
	}
}

func TestInstallerUIProgressAndCelebrationAnimations(t *testing.T) {
	bundle := makeTestBundle(t)
	dest := filepath.Join(t.TempDir(), "Jvideo")
	plat := &stubPlatform{defaultDir: dest, freeSpace: 64 << 30}
	s := newSetupApp(cliArgs{}, bundle, plat)
	s.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	s.dark = false
	s.themePicked = true
	s.screen = screenInstalling
	s.progress = installer.Progress{Fraction: 0.52, Stage: "正在解压应用文件…", Detail: "Jvideo.exe"}

	tt := ui.NewTester(s.view, winWidth, winHeight)
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("解压应用文件") || !tt.HasText("快捷方式与配置") || !tt.HasText("安装所需组件") || !tt.HasText("52%") {
		t.Fatalf("missing progress milestone texts: %q", tt.Texts())
	}

	// Transition to install done and advance through the celebration animation to rest.
	s.mu.Lock()
	s.screen = screenInstallDone
	s.finalInstallDir = dest
	s.mu.Unlock()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Advance(1400 * time.Millisecond)
	if !tt.HasText("Jvideo 安装完成") || !tt.HasText("立即启动 Jvideo") {
		t.Fatalf("missing install done texts after celebration: %q", tt.Texts())
	}

	// Verify ReduceMotion renders cleanly without panics or stuck layout.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Jvideo 安装完成") {
		t.Fatalf("missing text under ReduceMotion: %q", tt.Texts())
	}
}

func TestInstallerLogoMatchesJvideoBrand(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(logoPNG))
	if err != nil {
		t.Fatalf("decode embedded logo.png: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() || b.Dx() < 128 {
		t.Fatalf("unexpected logo dimensions: %dx%d", b.Dx(), b.Dy())
	}
	// Verify the center play triangle uses the Jvideo red accent rather than
	// the legacy cyan/black tie icon.
	r, g, bl, a := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	if a>>8 < 200 || r>>8 < 180 || g>>8 > 120 || bl>>8 > 100 {
		t.Fatalf("center pixel (%d,%d,%d,%d) does not match Jvideo red play triangle", r>>8, g>>8, bl>>8, a>>8)
	}
}

func TestInstallerFeatureSelectionUIAndPersistence(t *testing.T) {
	bundle := makeTestBundle(t)
	tmp := t.TempDir()
	dest := filepath.Join(tmp, "Jvideo")
	settingsPath := filepath.Join(tmp, "settings.json")
	plat := &stubPlatform{defaultDir: dest, freeSpace: 64 << 30}

	s := newSetupApp(cliArgs{}, bundle, plat)
	s.settingsPath = settingsPath
	s.dark = true
	s.themePicked = true

	tt := ui.NewTester(s.view, winWidth, winHeight)
	if !tt.HasText("选择要安装的功能") || !tt.HasText("已选 6/6 项 · 后续可随时增减") {
		t.Fatalf("missing feature picker header: %q", tt.Texts())
	}

	// Uncheck all the others -> only Bilibili remains.
	for _, label := range []string{"抖音", "红果短剧", "网易云音乐", "番茄小说", "微信读书"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tt.Frame()
	}
	if !slices.Equal(s.selectedFeatures(), []string{installer.FeatureBili}) {
		t.Fatalf("selectedFeatures = %v, want [bilibili]", s.selectedFeatures())
	}

	// Attempting to uncheck the last remaining feature keeps it checked and shows warning hint.
	if err := tt.Click("哔哩哔哩"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(s.selectedFeatures(), []string{installer.FeatureBili}) || !tt.HasText("至少保留 1 个功能") {
		t.Fatalf("expected last feature guard, selected=%v texts=%q", s.selectedFeatures(), tt.Texts())
	}

	// Add NetEase back, then run install.
	if err := tt.Click("网易云音乐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("立即安装"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenInstallDone)

	if !tt.HasText("已启用 哔哩哔哩与网易云音乐。后续可在应用内「设置 → 功能模块」随时新增或调整。") {
		t.Fatalf("install done screen did not summarize chosen features: %q", tt.Texts())
	}
	saved, ok := installer.ReadEnabledModes(settingsPath)
	if !ok || !slices.Equal(saved, []string{installer.FeatureBili, installer.FeatureNetease}) {
		t.Fatalf("persisted enabledModes = %v (ok=%v), want [bilibili netease]", saved, ok)
	}
}

type resourceStubPlatform struct {
	stubPlatform
	mu        sync.Mutex
	installed map[string]bool
	failNext  map[string]error
}

func (p *resourceStubPlatform) CheckResource(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.installed[id]
}

func (p *resourceStubPlatform) EnsureResource(_ context.Context, id string, _ func(string)) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.installed[id] {
		return true, nil
	}
	if err := p.failNext[id]; err != nil {
		delete(p.failNext, id)
		return false, err
	}
	if p.installed == nil {
		p.installed = map[string]bool{}
	}
	p.installed[id] = true
	return false, nil
}

func TestInstallerResourcePreflightAndRetryUI(t *testing.T) {
	bundle := makeTestBundle(t)
	tmp := t.TempDir()
	dest := filepath.Join(tmp, "Jvideo")
	settingsPath := filepath.Join(tmp, "settings.json")
	plat := &resourceStubPlatform{
		stubPlatform: stubPlatform{defaultDir: dest, freeSpace: 64 << 30},
		installed:    map[string]bool{},
		failNext:     map[string]error{installer.ResourceHEVC: errors.New("连接微软服务器超时")},
	}

	s := newSetupApp(cliArgs{}, bundle, plat)
	s.settingsPath = settingsPath
	s.dark = true
	s.themePicked = true

	tt := ui.NewTester(s.view, winWidth, winHeight)
	if !tt.HasText("所需运行组件") || !tt.HasText("缺少 2 项 · 安装时将自动下载并安装") || !tt.HasText("WebView2 运行时") || !tt.HasText("HEVC 视频扩展") {
		t.Fatalf("preflight did not show missing WebView2 + HEVC: %q", tt.Texts())
	}

	// Keep only NetEase -> preflight should show zero extra system components required.
	for _, label := range []string{"抖音", "红果短剧", "哔哩哔哩"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !tt.HasText("当前所选功能无需额外系统组件，可直接轻量安装使用") {
		t.Fatalf("NetEase-only preflight mismatch: %q", tt.Texts())
	}

	// Re-select Hongguo -> requires HEVC; install fails HEVC once, then retry succeeds.
	if err := tt.Click("红果短剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("缺少 1 项 · 安装时将自动下载并安装") || !tt.HasText("HEVC 视频扩展") {
		t.Fatalf("Hongguo preflight should show missing HEVC: %q", tt.Texts())
	}
	if err := tt.Click("立即安装"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenInstallDone)

	if !tt.HasText("重试安装组件") || !tt.HasText("· HEVC 视频扩展：连接微软服务器超时") {
		t.Fatalf("done screen should report HEVC install failure and offer retry: %q", tt.Texts())
	}
	if err := tt.Click("重试安装组件"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("所需运行组件已全部就绪：HEVC 视频扩展") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("retry did not transition to ready state: %q", tt.Texts())
}

func TestRunSilentInstallFailureLogsNotifiesAndRelaunchesExistingExe(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "Jvideo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	existingExe := filepath.Join(dest, installer.ExeName)
	oldBytes := []byte("old-working-jvideo")
	if err := os.WriteFile(existingExe, oldBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	logDir := filepath.Join(t.TempDir(), "logs")
	origLogDirFn := silentErrorLogDirFn
	origNotifyFn := notifySilentErrorFn
	t.Cleanup(func() {
		silentErrorLogDirFn = origLogDirFn
		notifySilentErrorFn = origNotifyFn
	})
	silentErrorLogDirFn = func() string { return logDir }
	var notifiedTitle, notifiedMsg string
	notifySilentErrorFn = func(title, msg string) {
		notifiedTitle = title
		notifiedMsg = msg
	}

	plat := &stubPlatform{defaultDir: dest, freeSpace: 64 << 30}
	err := runSilent(cliArgs{silent: true, launch: true, dir: dest}, nil, plat)
	if err == nil {
		t.Fatalf("expected runSilent with nil bundle to fail")
	}
	if plat.launched != existingExe {
		t.Fatalf("expected existing exe to be relaunched on failed silent upgrade: got %q, want %q", plat.launched, existingExe)
	}
	logBytes, readErr := os.ReadFile(filepath.Join(logDir, "setup-error.log"))
	if readErr != nil {
		t.Fatalf("expected setup-error.log to be written: %v", readErr)
	}
	if !strings.Contains(string(logBytes), "silent-install failed") {
		t.Fatalf("unexpected setup-error.log contents: %q", string(logBytes))
	}
	if notifiedTitle == "" || !strings.Contains(notifiedMsg, "setup-error.log") || !strings.Contains(notifiedMsg, "重新启动原有版本") {
		t.Fatalf("unexpected silent error notification: title=%q msg=%q", notifiedTitle, notifiedMsg)
	}
	gotExe, err := os.ReadFile(existingExe)
	if err != nil || !bytes.Equal(gotExe, oldBytes) {
		t.Fatalf("existing exe damaged: got=%q err=%v", gotExe, err)
	}
}

type silentResourcePlatform struct {
	stubPlatform
	ensured []string
}

func (p *silentResourcePlatform) CheckResource(string) bool { return false }

func (p *silentResourcePlatform) EnsureResource(_ context.Context, id string, _ func(string)) (bool, error) {
	p.ensured = append(p.ensured, id)
	return false, nil
}

func TestRunSilentUpgradeSkipsResourcesWhileFreshSilentInstallsThem(t *testing.T) {
	bundle := makeTestBundle(t)

	// 1. In-place silent upgrade with existing installation skips background resource downloads.
	upgradeDir := filepath.Join(t.TempDir(), "Jvideo")
	upgradePlat := &silentResourcePlatform{
		stubPlatform: stubPlatform{
			defaultDir: upgradeDir,
			existing:   installer.ExistingInstall{Found: true, InstallDir: upgradeDir, Version: "0.1.0"},
		},
	}
	if err := runSilent(cliArgs{silent: true, launch: true, dir: upgradeDir}, bundle, upgradePlat); err != nil {
		t.Fatalf("silent upgrade failed: %v", err)
	}
	if len(upgradePlat.ensured) != 0 {
		t.Fatalf("silent upgrade should skip EnsureResources, got %v", upgradePlat.ensured)
	}

	// 2. Fresh silent install (no existing installation and no Jvideo.exe on disk) still ensures resources.
	freshDir := filepath.Join(t.TempDir(), "JvideoFresh")
	freshPlat := &silentResourcePlatform{
		stubPlatform: stubPlatform{defaultDir: freshDir},
	}
	if err := runSilent(cliArgs{silent: true, dir: freshDir}, bundle, freshPlat); err != nil {
		t.Fatalf("fresh silent install failed: %v", err)
	}
	if len(freshPlat.ensured) == 0 {
		t.Fatal("fresh silent install should ensure required system resources")
	}
}

func TestPortableUpgradePickerAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	dest := filepath.Join(tmp, "Jvideo")
	path := filepath.Join(dest, "data", "config", "Jvideo", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "portable.flag"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".bak", []byte(`{"enabledModes":["bilibili"],"volume":0.3}`), 0600); err != nil {
		t.Fatal(err)
	}
	sys := filepath.Join(tmp, "user.json")
	const original = `{"enabledModes":["douyin"]}`
	if err := os.WriteFile(sys, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	plat := &stubPlatform{defaultDir: dest, existing: installer.ExistingInstall{Found: true, InstallDir: dest}}
	s := newSetupApp(cliArgs{}, makeTestBundle(t), plat)
	s.settingsPath = sys
	if !slices.Equal(s.selectedFeatures(), []string{"bilibili"}) {
		t.Fatalf("initial portable selection: %v", s.selectedFeatures())
	}
	s.browseFn = func() (string, bool) { return filepath.Join(tmp, "normal"), true }
	s.browseDir()
	if !slices.Equal(s.selectedFeatures(), []string{"douyin"}) {
		t.Fatal("normal selection not refreshed")
	}
	s.browseFn = func() (string, bool) { return dest, true }
	s.browseDir()
	tt := ui.NewTester(s.view, winWidth, winHeight)
	if err := tt.Click("网易云音乐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("立即升级"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, s, tt, screenInstallDone)
	if modes, ok := installer.ReadEnabledModes(path); !ok || !slices.Equal(modes, []string{"bilibili", "netease"}) {
		t.Fatalf("portable modes %v", modes)
	}
	if b, err := os.ReadFile(sys); err != nil || string(b) != original {
		t.Fatal("wrote to regular user profile")
	}
}
