package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestUpdateKeyPair(t *testing.T) (pubB64 string, priv ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pub), priv
}

func signTestChecksum(priv ed25519.PrivateKey, content []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, content)) + "\n"
}

// A newer version shows as a compact pill in the top-right bar (never over the
// video controls), opens a release-notes dialog on click, tracks download
// progress in both dialog and pill, allows retry on failure, and can be
// dismissed with 稍后再说.
func TestUpdatePillAndDialog(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	tt := newTester(a)
	pump := func(what string) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: nothing came back", what)
		}
		tt.Frame()
	}

	a.upd.check = func(context.Context) (*release, error) { return nil, nil }
	a.checkUpdate(false)
	pump("the check, up to date")
	if tt.HasText("新版本 v9.9.9") || !a.upd.latest || a.upd.checking {
		t.Fatalf("up to date: latest %v, checking %v", a.upd.latest, a.upd.checking)
	}

	halfway := make(chan bool)
	a.upd.check = func(context.Context) (*release, error) {
		return &release{
			Version: "9.9.9",
			Notes:   "- 评论图片支持点击查看大图\n- 评论区底部新增发评论、表情和图片",
			install: func(_ context.Context, progress func(done, total int64)) error {
				progress(50, 100)
				<-halfway
				return errors.New("boom")
			},
		}, nil
	}
	a.checkUpdate(false)
	pump("the check")

	pillRect, ok := tt.Find("有新版本 v9.9.9")
	if !ok {
		t.Fatalf("missing top-right update pill: %q", tt.Texts())
	}
	if pillRect.Y+pillRect.H > topBarHeight {
		t.Fatalf("update pill must stay in top bar (<= %d), got %+v", topBarHeight, pillRect)
	}
	if searchRect, ok := tt.Find("搜索"); ok && searchRect.X+searchRect.W > pillRect.X {
		t.Fatalf("update pill overlaps search box: search=%+v pill=%+v", searchRect, pillRect)
	}

	if err := tt.Click("有新版本 v9.9.9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.upd.dialogOpen || !a.mainVideo.off {
		t.Fatalf("dialog did not open or hide native video: open=%v videoOff=%v", a.upd.dialogOpen, a.mainVideo.off)
	}
	if !tt.HasText("发现新版本 v9.9.9") || !tt.HasText("评论图片支持点击查看大图") {
		t.Fatalf("dialog missing version or notes: %q", tt.Texts())
	}

	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pump("the progress")
	if !tt.HasText("正在下载更新…") || !tt.HasText("50%") || !tt.HasText("下载 50%") {
		t.Fatalf("downloading progress missing: %q", tt.Texts())
	}
	a.checkUpdate(false) // a check while it installs does nothing
	if a.upd.checking {
		t.Fatal("a check while installing")
	}

	close(halfway)
	pump("the failure")
	if !tt.HasText("更新没装上：boom") || !tt.HasText("重试更新") || a.upd.busy {
		t.Fatalf("failed state wrong: busy=%v texts=%q", a.upd.busy, tt.Texts())
	}

	if err := tt.Click("稍后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.upd.dialogOpen || !a.upd.dismissed {
		t.Fatalf("later did not dismiss dialog: open=%v dismissed=%v", a.upd.dialogOpen, a.upd.dismissed)
	}
	// Clear error to confirm a dismissed clean update hides the top-right pill.
	a.upd.err = ""
	tt.Frame()
	if _, ok := tt.Find("有新版本 v9.9.9"); ok {
		t.Fatal("dismissed update pill should hide until next check")
	}
}

func TestParseSemverAndTrustedURL(t *testing.T) {
	v020, ok := parseSemver("v0.2.0")
	if !ok || v020.String() != "0.2.0" {
		t.Fatalf("parseSemver v0.2.0: %+v %v", v020, ok)
	}
	v0100, ok := parseSemver("0.10.0")
	if !ok || v0100.compare(v020) <= 0 {
		t.Fatalf("expected 0.10.0 > 0.2.0")
	}
	for _, bad := range []string{"", "dev", "0.2", "v0.2.0-beta.1", "v0.2.0+build", "1.a.0"} {
		if _, ok := parseSemver(bad); ok {
			t.Fatalf("parseSemver(%q) unexpectedly succeeded", bad)
		}
	}

	for _, good := range []string{
		"https://download.imfourj.cn/jvideo/latest.json",
		"https://jvideo.imfourj.cn/",
		"https://api.github.com/repos/deepfry666/jvideo/releases/latest",
		"https://github.com/deepfry666/jvideo/releases/download/v0.3.0/jvideo-setup-0.3.0-amd64.exe",
		"https://release-assets.githubusercontent.com/github-production-release-asset/123",
	} {
		if err := isTrustedUpdateURL(good); err != nil {
			t.Fatalf("expected trusted URL %q, got %v", good, err)
		}
	}
	if got := updateSourceLabel("https://download.imfourj.cn/jvideo/releases/v0.6.0/jvideo-setup-0.6.0-amd64.exe"); got != "国内镜像" {
		t.Fatalf("updateSourceLabel mirror = %q, want 国内镜像", got)
	}
	if got := updateSourceLabel("https://github.com/deepfry666/jvideo/releases/download/v0.6.0/jvideo-setup-0.6.0-amd64.exe"); got != "GitHub" {
		t.Fatalf("updateSourceLabel github = %q, want GitHub", got)
	}
	if got := updateSourceLabel("http://127.0.0.1:8080/setup.exe"); got != "" {
		t.Fatalf("updateSourceLabel loopback = %q, want empty", got)
	}
	for _, bad := range []string{
		"http://download.imfourj.cn/jvideo/latest.json",
		"https://evil.example.com/latest.json",
		"https://githubusercontent.com/file.exe",
		"https://user:pass@download.imfourj.cn/jvideo/latest.json",
		"https://pub-upstream.r2.dev/update.json",
	} {
		if err := isTrustedUpdateURL(bad); err == nil {
			t.Fatalf("expected untrusted URL %q to be rejected", bad)
		}
	}
}

// Older builds relaunch short feeds without a resume argument. The main
// window can still come back fullscreen from mygo's saved window state (#721).
func TestWindowsRelaunchRestoresCaption(t *testing.T) {
	for _, goos := range []string{"windows", "darwin", "linux"} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, winFS: true})
		a.restoreLaunchWindow(goos)
		tt := newTester(a)
		tt.Frame()
		if goos == "windows" {
			if a.fullScreen() || a.theater || a.buttonsHide {
				t.Fatal("relaunch left Windows caption buttons hidden")
			}
		} else if !a.fullScreen() {
			t.Fatalf("%s lost native fullscreen restoration", goos)
		}
	}
}

func TestReleaseUpdaterMirrorFallbackAndSHA256(t *testing.T) {
	pubB64, priv := newTestUpdateKeyPair(t)
	payload := []byte("fake-jvideo-installer-binary-payload-0.3.0")
	sumBytes := sha256.Sum256(payload)
	goodSum := hex.EncodeToString(sumBytes[:])
	installerName := "jvideo-setup-0.3.0-amd64.exe"
	serveBadSum := false
	currentSums := func() []byte {
		sum := goodSum
		if serveBadSum {
			sum = strings.Repeat("0", 64)
		}
		return []byte(fmt.Sprintf("%s  %s\n", sum, installerName))
	}

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "mirror unavailable", http.StatusServiceUnavailable)
	}))
	defer primary.Close()

	var fallback *httptest.Server
	fallback = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			feed := releaseFeed{
				TagName: "v0.3.0",
				Body:    "- 新增应用内检测更新\n- 支持一键静默升级",
				HTMLURL: fallback.URL + "/releases/tag/v0.3.0",
				Assets: []releaseAsset{
					{Name: installerName, Size: int64(len(payload)), BrowserDownloadURL: fallback.URL + "/files/" + installerName},
					{Name: checksumAssetName, Size: 100, BrowserDownloadURL: fallback.URL + "/files/" + checksumAssetName},
					{Name: signatureAssetName, Size: 89, BrowserDownloadURL: fallback.URL + "/files/" + signatureAssetName},
				},
			}
			_ = json.NewEncoder(w).Encode(feed)
		case "/files/" + checksumAssetName:
			_, _ = w.Write(currentSums())
		case "/files/" + signatureAssetName:
			_, _ = w.Write([]byte(signTestChecksum(priv, currentSums())))
		case "/files/" + installerName:
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fallback.Close()

	tmpBase := t.TempDir()
	var launchedPath string
	u := &releaseUpdater{
		feeds:          []string{primary.URL + "/latest.json", fallback.URL + "/latest.json"},
		currentVersion: func() string { return "0.2.0" },
		goos:           "windows",
		goarch:         "amd64",
		packaged:       func() bool { return true },
		httpClient:     fallback.Client(),
		allowAnyHost:   true,
		publicKey:      pubB64,
		tempDir:        tmpBase,
		launchSetup: func(p string) error {
			launchedPath = p
			return nil
		},
	}

	rel, err := u.Check(context.Background())
	if err != nil {
		t.Fatalf("Check fallback failed: %v", err)
	}
	if rel == nil || rel.Version != "0.3.0" || rel.openOnly || !strings.Contains(rel.Notes, "新增应用内检测更新") {
		t.Fatalf("unexpected release: %+v", rel)
	}

	var gotFinal bool
	if err := rel.install(context.Background(), func(done, total int64) {
		if total > 0 && done == total {
			gotFinal = true
		}
	}); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if !gotFinal || launchedPath == "" {
		t.Fatalf("expected final progress and launched installer: final=%v path=%q", gotFinal, launchedPath)
	}
	gotData, err := os.ReadFile(launchedPath)
	if err != nil || string(gotData) != string(payload) {
		t.Fatalf("downloaded installer mismatch: err=%v data=%q", err, gotData)
	}

	// Up-to-date check returns nil release.
	u.currentVersion = func() string { return "0.3.0" }
	if upToDate, err := u.Check(context.Background()); err != nil || upToDate != nil {
		t.Fatalf("expected up-to-date nil, got rel=%+v err=%v", upToDate, err)
	}

	// SHA-256 mismatch aborts install and cleans up temp directory.
	u.currentVersion = func() string { return "0.2.0" }
	serveBadSum = true
	launchedPath = ""
	relBad, err := u.Check(context.Background())
	if err != nil || relBad == nil {
		t.Fatalf("Check for bad sum test failed: rel=%+v err=%v", relBad, err)
	}
	badTmp := t.TempDir()
	u.tempDir = badTmp
	err = relBad.install(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected SHA-256 error, got %v", err)
	}
	if launchedPath != "" {
		t.Fatalf("installer should not launch on checksum failure: %q", launchedPath)
	}
	if entries, _ := os.ReadDir(badTmp); len(entries) != 0 {
		t.Fatalf("temp dir not cleaned up after checksum failure: %v", entries)
	}

	// Non-Windows platforms open the release page instead of running Windows setup.
	var openedURL string
	u.goos = "darwin"
	u.openURL = func(raw string) error {
		openedURL = raw
		return nil
	}
	relMac, err := u.Check(context.Background())
	if err != nil || relMac == nil || !relMac.openOnly {
		t.Fatalf("expected openOnly release on darwin: rel=%+v err=%v", relMac, err)
	}
	if err := relMac.install(context.Background(), nil); err != nil {
		t.Fatalf("openOnly install failed: %v", err)
	}
	if openedURL != fallback.URL+"/releases/tag/v0.3.0" {
		t.Fatalf("openedURL = %q", openedURL)
	}
}

func TestUpdateSettingsAndManualCheck(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	// Legacy v0.2.0 settings wrote "autoUpdate": false without a UI toggle;
	// upgrading must default autoCheckUpdate to enabled.
	if err := os.WriteFile(file, []byte(`{"danmaku":true,"volume":1,"playbackSpeed":1,"autoUpdate":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	a.loadSettings(file)
	if !a.upd.auto {
		t.Fatalf("expected autoCheckUpdate to default true when migrating from legacy settings")
	}

	var quitCalled bool
	a.quitFn = func() { quitCalled = true }

	tt := newTester(a)
	pump := func(what string) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: nothing came back", what)
		}
		tt.Frame()
	}

	a.upd.check = func(context.Context) (*release, error) { return nil, nil }
	a.openSettings(settingsGeneral)
	tt.Frame()
	if !tt.HasText("关于与更新") || !tt.HasText("自动检查更新") {
		t.Fatalf("missing update settings rows: %q", tt.Texts())
	}

	// Toggle off automatic checks and verify persistence.
	tvClickScrolled(t, a, tt, "自动检查更新开关")
	tt.Frame()
	if a.upd.auto {
		t.Fatalf("expected autoCheckUpdate switch to turn off")
	}
	reloaded := &app{}
	reloaded.loadSettings(file)
	if reloaded.upd.auto {
		t.Fatalf("expected autoCheckUpdate=false to persist across reload")
	}

	// Manual check -> up to date.
	tt.Scroll(550, 200, 0, -400)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tvClickScrolled(t, a, tt, "检查更新")
	tt.Frame()
	pump("up to date check")
	if !tt.HasText("已是最新版本") {
		t.Fatalf("expected 已是最新版本, texts=%q", tt.Texts())
	}

	// Manual check -> finds new version -> open dialog -> install quits app cleanly.
	a.upd.check = func(context.Context) (*release, error) {
		return &release{
			Version: "0.3.0",
			Notes:   "- 全新自动更新",
			install: func(context.Context, func(int64, int64)) error { return nil },
		}, nil
	}
	tvClickScrolled(t, a, tt, "检查更新")
	tt.Frame()
	pump("found update check")
	if !tt.HasText("发现新版本 v0.3.0") || !tt.HasText("查看更新") {
		t.Fatalf("expected new version status in settings: %q", tt.Texts())
	}
	if err := tt.Click("查看更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsOpen || !a.upd.dialogOpen {
		t.Fatalf("expected settings closed and update dialog opened: settings=%v dialog=%v", a.settingsOpen, a.upd.dialogOpen)
	}
	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pump("install complete")
	if !quitCalled || !a.quitting {
		t.Fatalf("expected clean quit after installer launch: quitCalled=%v quitting=%v", quitCalled, a.quitting)
	}
}

func TestReleaseUpdaterChecksGitHubWhenMirrorIsBehind(t *testing.T) {
	for _, mirrorTag := range []string{"v0.1.0", "v0.2.0"} {
		t.Run(mirrorTag, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tag := "v0.3.0"
				if r.URL.Path == "/mirror" {
					tag = mirrorTag
				}
				_ = json.NewEncoder(w).Encode(releaseFeed{TagName: tag})
			}))
			defer server.Close()
			u := &releaseUpdater{
				feeds:          []string{server.URL + "/mirror", server.URL + "/github"},
				currentVersion: func() string { return "0.1.0" },
				goos:           "darwin",
				allowAnyHost:   true,
			}
			r, err := u.Check(t.Context())
			if err != nil || r == nil || r.Version != "0.3.0" {
				t.Fatalf("expected v0.3.0 from GitHub, got %+v, %v", r, err)
			}
		})
	}
}

func TestParseChangelogAndMarkdownNotes(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read repo CHANGELOG.md: %v", err)
	}
	cfgRaw, err := os.ReadFile(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatalf("read repo mygo.json: %v", err)
	}
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		t.Fatalf("parse repo mygo.json: %v", err)
	}
	releases := parseChangelog(string(raw))
	if len(releases) < 4 {
		t.Fatalf("expected at least 4 Jvideo releases, got %d", len(releases))
	}
	if releases[0].Version != cfg.Version {
		t.Fatalf("expected newest release %s (from mygo.json), got %q", cfg.Version, releases[0].Version)
	}
	byVersion := make(map[string]changelogRelease, len(releases))
	for _, rel := range releases {
		if rel.Version == "0.2.67" || rel.Version == "0.2.66" {
			t.Fatalf("upstream MyDouyin version %s leaked into Jvideo changelog", rel.Version)
		}
		if len(rel.Items) == 0 {
			t.Fatalf("release %s has no items", rel.Version)
		}
		for _, item := range rel.Items {
			for _, field := range []string{item.Lead, item.Text} {
				if strings.Contains(field, "**") || strings.Contains(field, "`") || strings.Contains(field, "](") {
					t.Fatalf("uncleaned markdown in %s: %+v", rel.Version, item)
				}
			}
		}
		byVersion[rel.Version] = rel
	}
	if releases[0].Items[0].Lead == "" {
		t.Fatalf("expected newest release %s first item to have a bold lead, got %+v", cfg.Version, releases[0].Items[0])
	}
	if r022, ok := byVersion["0.2.2"]; !ok || len(r022.Items) == 0 || r022.Items[0].Lead != "抖音下载体验" {
		t.Fatalf("expected 0.2.2 first lead 抖音下载体验, got %+v", r022)
	}
	if r021, ok := byVersion["0.2.1"]; !ok || len(r021.Items) == 0 || r021.Items[0].Lead != "更新与安装" {
		t.Fatalf("expected 0.2.1 period-separated lead 更新与安装, got %+v", r021)
	}
}

func TestReleaseConfigInvariants(t *testing.T) {
	cfgRaw, err := os.ReadFile(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatalf("read repo mygo.json: %v", err)
	}
	var cfg struct {
		Out   string `json:"out"`
		MacOS struct {
			Icon                 string `json:"icon"`
			MinimumSystemVersion string `json:"minimumSystemVersion"`
		} `json:"macos"`
		Updates json.RawMessage `json:"updates"`
	}
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		t.Fatalf("parse repo mygo.json: %v", err)
	}
	if cfg.Out != "build.noindex" {
		t.Errorf("mygo.json out = %q, want %q", cfg.Out, "build.noindex")
	}
	// Go 1.27 links darwin binaries with minos 13.0; mygo's Info.plist default
	// is 12.0, which lets macOS 12 install an app that cannot launch (#248).
	if cfg.MacOS.MinimumSystemVersion != "13.0" {
		t.Errorf("mygo.json macos.minimumSystemVersion = %q, want %q to match the binary's minos", cfg.MacOS.MinimumSystemVersion, "13.0")
	}
	if cfg.MacOS.Icon == "" {
		t.Error("mygo.json macos.icon must not be empty")
	}
	if len(cfg.Updates) > 0 && string(cfg.Updates) != "null" {
		t.Errorf("mygo.json must not contain updates (Jvideo uses its own in-app updater), got %s", string(cfg.Updates))
	}
}

func TestUpdateDialogMarkdownRendering(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	a.upd.found = &release{
		Version: "0.2.3",
		Notes:   "- **抖音下载体验**：支持自定义目录与 `下载确认`\n- 评论图片支持点击查看大图",
		install: func(context.Context, func(int64, int64)) error { return nil },
	}
	a.upd.dialogOpen = true
	tt := newTester(a)
	tt.Frame()

	if !tt.HasText("抖音下载体验") || !tt.HasText("支持自定义目录与 下载确认") || !tt.HasText("评论图片支持点击查看大图") {
		t.Fatalf("expected cleaned markdown items in update dialog: %q", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "**") || strings.Contains(txt, "`") {
			t.Fatalf("found raw markdown marker in dialog text: %q", txt)
		}
	}
}

func TestUpdateSettingsChangelogAndExpand(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read repo CHANGELOG.md: %v", err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	a.upd.appVersion = func() string { return "0.2.2" }
	a.upd.changelog = parseChangelog(string(raw))
	a.upd.found = &release{
		Version: "0.3.0",
		Notes:   "- **更新日志展示**：设置页支持查看每个版本的更新内容",
		install: func(context.Context, func(int64, int64)) error { return nil },
	}

	tt := newTester(a)
	a.openSettings(settingsGeneral)
	tt.Frame()

	if !tt.HasText("新版本 v0.3.0 更新内容") || !tt.HasText("更新日志展示") {
		t.Fatalf("missing found release notes in settings: %q", tt.Texts())
	}
	if !tt.HasText("当前版本") || !tt.HasText("抖音下载体验") {
		t.Fatalf("expected current version 0.2.2 expanded by default: %q", tt.Texts())
	}
	if tt.HasText("Windows 卸载") {
		t.Fatalf("expected older version 0.2.1 collapsed by default: %q", tt.Texts())
	}

	tvClickScrolled(t, a, tt, "版本 v0.2.1 更新内容")
	tt.Frame()
	if !tt.HasText("Windows 卸载") {
		t.Fatalf("expected clicking v0.2.1 header to expand its notes: %q", tt.Texts())
	}

	tvClickScrolled(t, a, tt, "版本 v0.2.1 更新内容")
	tt.Frame()
	if tt.HasText("Windows 卸载") {
		t.Fatalf("expected clicking v0.2.1 header again to collapse its notes: %q", tt.Texts())
	}
}

func TestWhatsNewDialogAfterUpgrade(t *testing.T) {
	changelog := parseChangelog(`# 更新说明

## [0.2.3]

- **更新内容提示**：升级后首次启动自动展示本次更新亮点。

## [0.2.2]

- **抖音下载体验**：支持自定义下载目录与下载前确认。
`)

	// 1. Fresh install: no settings file -> do not interrupt user, record version.
	freshFile := filepath.Join(t.TempDir(), "settings.json")
	fresh := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	fresh.upd.appVersion = func() string { return "0.2.2" }
	fresh.upd.changelog = changelog
	fresh.loadSettings(freshFile)
	if fresh.upd.whatsNewOpen {
		t.Fatal("fresh install should not open whatsNewDialog")
	}
	if fresh.upd.lastSeenVersion != "0.2.2" {
		t.Fatalf("expected lastSeenVersion 0.2.2 on fresh install, got %q", fresh.upd.lastSeenVersion)
	}

	// 2. Existing legacy settings without lastSeenVersion -> open whatsNewDialog once.
	legacyFile := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(legacyFile, []byte(`{"danmaku":true,"volume":1,"playbackSpeed":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	upgraded := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	upgraded.upd.appVersion = func() string { return "0.2.2" }
	upgraded.upd.changelog = changelog
	upgraded.loadSettings(legacyFile)
	if !upgraded.upd.whatsNewOpen {
		t.Fatal("expected whatsNewDialog to open when upgrading from legacy settings")
	}

	tt := newTester(upgraded)
	tt.Frame()
	if !upgraded.mainVideo.off {
		t.Fatal("expected whatsNewDialog to hide native video")
	}
	if !tt.HasText("已更新至 v0.2.2") || !tt.HasText("抖音下载体验") {
		t.Fatalf("whatsNewDialog missing version or notes: %q", tt.Texts())
	}
	if err := tt.Click("知道了"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if upgraded.upd.whatsNewOpen {
		t.Fatal("clicking 知道了 should close whatsNewDialog")
	}

	// 3. Same version relaunch -> does not reopen.
	same := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	same.upd.appVersion = func() string { return "0.2.2" }
	same.upd.changelog = changelog
	same.loadSettings(legacyFile)
	if same.upd.whatsNewOpen {
		t.Fatal("same version relaunch should not reopen whatsNewDialog")
	}

	// 4. Downgrade -> does not open.
	down := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	down.upd.appVersion = func() string { return "0.2.1" }
	down.upd.changelog = changelog
	down.loadSettings(legacyFile)
	if down.upd.whatsNewOpen {
		t.Fatal("downgrade should not open whatsNewDialog")
	}

	// 5. Upgrade to 0.2.3 -> opens and "查看历史更新" jumps to settingsGeneral.
	next := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	next.upd.appVersion = func() string { return "0.2.3" }
	next.upd.changelog = changelog
	next.loadSettings(legacyFile)
	if !next.upd.whatsNewOpen {
		t.Fatal("expected whatsNewDialog to open on upgrade 0.2.2 -> 0.2.3")
	}
	ttNext := newTester(next)
	ttNext.Frame()
	if !ttNext.HasText("已更新至 v0.2.3") || !ttNext.HasText("更新内容提示") {
		t.Fatalf("missing 0.2.3 whatsNewDialog text: %q", ttNext.Texts())
	}
	if err := ttNext.Click("查看历史更新"); err != nil {
		t.Fatal(err)
	}
	ttNext.Frame()
	if next.upd.whatsNewOpen || !next.settingsOpen || next.settingsPage != settingsGeneral {
		t.Fatalf("expected jump to settingsGeneral: whatsNew=%v settings=%v page=%v", next.upd.whatsNewOpen, next.settingsOpen, next.settingsPage)
	}
}

func TestReleaseUpdaterSameVersionCandidateFallback(t *testing.T) {
	pubB64, priv := newTestUpdateKeyPair(t)
	installerName := "jvideo-setup-0.3.0-amd64.exe"
	githubPayload := []byte("github-verified-installer-binary-0.3.0")
	ghSumBytes := sha256.Sum256(githubPayload)
	githubSum := hex.EncodeToString(ghSumBytes[:])
	githubSumsContent := []byte(fmt.Sprintf("%s  %s\n", githubSum, installerName))
	githubSig := signTestChecksum(priv, githubSumsContent)

	mirrorPayload := []byte("mirror-installer-binary-0.3.0")
	mrSumBytes := sha256.Sum256(mirrorPayload)
	mirrorSum := hex.EncodeToString(mrSumBytes[:])
	mirrorSumsContent := []byte(fmt.Sprintf("%s  %s\n", mirrorSum, installerName))
	mirrorSig := signTestChecksum(priv, mirrorSumsContent)

	newDualFeedUpdater := func(
		t *testing.T,
		mirrorHandler http.HandlerFunc,
		githubHandler http.HandlerFunc,
		launchFn func(string) error,
	) (*releaseUpdater, *httptest.Server, *httptest.Server) {
		t.Helper()
		var mirrorSrv, githubSrv *httptest.Server
		mirrorSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/latest.json" {
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.3.0",
					Body:    "- 镜像说明",
					HTMLURL: mirrorSrv.URL + "/releases/tag/v0.3.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(mirrorPayload)), BrowserDownloadURL: mirrorSrv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: 100, BrowserDownloadURL: mirrorSrv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: 89, BrowserDownloadURL: mirrorSrv.URL + "/files/" + signatureAssetName},
					},
				})
				return
			}
			mirrorHandler(w, r)
		}))
		t.Cleanup(mirrorSrv.Close)

		githubSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/latest.json" {
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.3.0",
					Body:    "- GitHub 说明",
					HTMLURL: githubSrv.URL + "/releases/tag/v0.3.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(githubPayload)), BrowserDownloadURL: githubSrv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: 100, BrowserDownloadURL: githubSrv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: 89, BrowserDownloadURL: githubSrv.URL + "/files/" + signatureAssetName},
					},
				})
				return
			}
			githubHandler(w, r)
		}))
		t.Cleanup(githubSrv.Close)

		u := &releaseUpdater{
			feeds:          []string{mirrorSrv.URL + "/latest.json", githubSrv.URL + "/latest.json"},
			currentVersion: func() string { return "0.2.0" },
			goos:           "windows",
			goarch:         "amd64",
			packaged:       func() bool { return true },
			httpClient:     githubSrv.Client(),
			allowAnyHost:   true,
			publicKey:      pubB64,
			tempDir:        t.TempDir(),
			launchSetup:    launchFn,
		}
		return u, mirrorSrv, githubSrv
	}

	goodGitHub := func(hits *int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/files/" + checksumAssetName:
				*hits++
				_, _ = w.Write(githubSumsContent)
			case "/files/" + signatureAssetName:
				*hits++
				_, _ = w.Write([]byte(githubSig))
			case "/files/" + installerName:
				*hits++
				w.Header().Set("Content-Length", fmt.Sprint(len(githubPayload)))
				_, _ = w.Write(githubPayload)
			default:
				http.NotFound(w, r)
			}
		}
	}

	t.Run("mirror_404_falls_back_to_github", func(t *testing.T) {
		var ghHits int
		var launched string
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					_, _ = w.Write(mirrorSumsContent)
				case "/files/" + signatureAssetName:
					_, _ = w.Write([]byte(mirrorSig))
				default:
					http.NotFound(w, r)
				}
			},
			goodGitHub(&ghHits),
			func(p string) error { launched = p; return nil },
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install should fall back to GitHub on mirror 404: %v", err)
		}
		if ghHits < 3 || launched == "" {
			t.Fatalf("expected GitHub checksum+sig+installer fetch and launch: ghHits=%d launched=%q", ghHits, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || string(got) != string(githubPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("mirror_bad_hash_falls_back_to_github", func(t *testing.T) {
		var ghHits int
		var launched string
		badSums := []byte(fmt.Sprintf("%s  %s\n", strings.Repeat("a", 64), installerName))
		badSumsSig := signTestChecksum(priv, badSums)
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					_, _ = w.Write(badSums)
				case "/files/" + signatureAssetName:
					_, _ = w.Write([]byte(badSumsSig))
				case "/files/" + installerName:
					_, _ = w.Write(mirrorPayload)
				default:
					http.NotFound(w, r)
				}
			},
			goodGitHub(&ghHits),
			func(p string) error { launched = p; return nil },
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install should fall back to GitHub on mirror hash mismatch: %v", err)
		}
		if ghHits < 3 || launched == "" {
			t.Fatalf("expected GitHub fallback after mirror hash mismatch: ghHits=%d launched=%q", ghHits, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || string(got) != string(githubPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("mirror_bad_sig_falls_back_to_github", func(t *testing.T) {
		var ghHits int
		var mirrorInstallerHits int
		var launched string
		_, attackerPriv := newTestUpdateKeyPair(t)
		forgedSig := signTestChecksum(attackerPriv, mirrorSumsContent)
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					_, _ = w.Write(mirrorSumsContent)
				case "/files/" + signatureAssetName:
					_, _ = w.Write([]byte(forgedSig))
				case "/files/" + installerName:
					mirrorInstallerHits++
					_, _ = w.Write(mirrorPayload)
				default:
					http.NotFound(w, r)
				}
			},
			goodGitHub(&ghHits),
			func(p string) error { launched = p; return nil },
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install should fall back to GitHub on forged mirror signature: %v", err)
		}
		if mirrorInstallerHits != 0 {
			t.Fatalf("must not download installer from mirror with bad signature, got %d hits", mirrorInstallerHits)
		}
		if ghHits < 3 || launched == "" {
			t.Fatalf("expected GitHub fallback after mirror bad sig: ghHits=%d launched=%q", ghHits, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || string(got) != string(githubPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("both_sources_bad_fails_and_cleans_temp", func(t *testing.T) {
		var launchCount int
		badSums := []byte(fmt.Sprintf("%s  %s\n", strings.Repeat("b", 64), installerName))
		badSumsSig := signTestChecksum(priv, badSums)
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					_, _ = w.Write(badSums)
				case "/files/" + signatureAssetName:
					_, _ = w.Write([]byte(badSumsSig))
				case "/files/" + installerName:
					_, _ = w.Write(githubPayload)
				default:
					http.NotFound(w, r)
				}
			},
			func(string) error { launchCount++; return nil },
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err == nil {
			t.Fatal("expected error when both sources are bad")
		}
		if launchCount != 0 {
			t.Fatalf("installer launched %d times when both sources failed", launchCount)
		}
		if entries, _ := os.ReadDir(u.tempDir); len(entries) != 0 {
			t.Fatalf("leftover temp dirs: %v", entries)
		}
	})

	t.Run("mirror_timeout_falls_back_to_github", func(t *testing.T) {
		var ghHits int
		var launched string
		u, mirrorSrv, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "should be intercepted as dial timeout", http.StatusGatewayTimeout)
			},
			goodGitHub(&ghHits),
			func(p string) error { launched = p; return nil },
		)
		baseRT := u.httpClient.Transport
		if baseRT == nil {
			baseRT = http.DefaultTransport
		}
		u.httpClient = &http.Client{
			Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasPrefix(r.URL.String(), mirrorSrv.URL+"/files/") {
					return nil, fmt.Errorf("dial tcp: i/o timeout: %w", context.DeadlineExceeded)
				}
				return baseRT.RoundTrip(r)
			}),
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install failed on mirror timeout instead of falling back to GitHub: %v", err)
		}
		if ghHits == 0 || launched == "" {
			t.Fatalf("expected GitHub fallback after mirror timeout: ghHits=%d launched=%q", ghHits, launched)
		}
	})

	t.Run("cancel_does_not_fallback_to_github", func(t *testing.T) {
		var ghHits int
		ctx, cancel := context.WithCancel(context.Background())
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				cancel()
				<-r.Context().Done()
			},
			goodGitHub(&ghHits),
			func(string) error { return nil },
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		err = rel.install(ctx, nil)
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if ghHits != 0 {
			t.Fatalf("canceled install switched to GitHub (%d hits)", ghHits)
		}
	})

	t.Run("launch_failure_does_not_retry_next_source", func(t *testing.T) {
		var ghHits int
		var launchCalls int
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					_, _ = w.Write(mirrorSumsContent)
				case "/files/" + signatureAssetName:
					_, _ = w.Write([]byte(mirrorSig))
				case "/files/" + installerName:
					_, _ = w.Write(mirrorPayload)
				default:
					http.NotFound(w, r)
				}
			},
			goodGitHub(&ghHits),
			func(string) error {
				launchCalls++
				return errors.New("uac denied")
			},
		)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err == nil {
			t.Fatal("expected launch failure error")
		}
		if launchCalls != 1 || ghHits != 0 {
			t.Fatalf("launch failure must not switch source or relaunch: launchCalls=%d ghHits=%d", launchCalls, ghHits)
		}
	})
}

func TestReleaseUpdaterSignatureVerification(t *testing.T) {
	pubB64, priv := newTestUpdateKeyPair(t)
	_, otherPriv := newTestUpdateKeyPair(t)
	installerName := "jvideo-setup-0.4.0-amd64.exe"
	payload := []byte("signed-jvideo-installer-0.4.0")
	sumBytes := sha256.Sum256(payload)
	goodSum := hex.EncodeToString(sumBytes[:])
	goodSums := []byte(fmt.Sprintf("%s  %s\n", goodSum, installerName))
	goodSig := signTestChecksum(priv, goodSums)

	newServer := func(t *testing.T, includeSigAsset bool, sumsHandler, sigHandler http.HandlerFunc, installerHits *int) *httptest.Server {
		t.Helper()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/latest.json":
				assets := []releaseAsset{
					{Name: installerName, Size: int64(len(payload)), BrowserDownloadURL: srv.URL + "/files/" + installerName},
					{Name: checksumAssetName, Size: int64(len(goodSums)), BrowserDownloadURL: srv.URL + "/files/" + checksumAssetName},
				}
				if includeSigAsset {
					assets = append(assets, releaseAsset{
						Name:               signatureAssetName,
						Size:               int64(len(goodSig)),
						BrowserDownloadURL: srv.URL + "/files/" + signatureAssetName,
					})
				}
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.4.0",
					HTMLURL: srv.URL + "/releases/tag/v0.4.0",
					Assets:  assets,
				})
			case "/files/" + checksumAssetName:
				sumsHandler(w, r)
			case "/files/" + signatureAssetName:
				sigHandler(w, r)
			case "/files/" + installerName:
				if installerHits != nil {
					*installerHits++
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
				_, _ = w.Write(payload)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	newUpdater := func(t *testing.T, srv *httptest.Server, pub string, launched *string) *releaseUpdater {
		t.Helper()
		return &releaseUpdater{
			feeds:          []string{srv.URL + "/latest.json"},
			currentVersion: func() string { return "0.3.0" },
			goos:           "windows",
			goarch:         "amd64",
			packaged:       func() bool { return true },
			httpClient:     srv.Client(),
			allowAnyHost:   true,
			publicKey:      pub,
			tempDir:        t.TempDir(),
			launchSetup: func(p string) error {
				if launched != nil {
					*launched = p
				}
				return nil
			},
		}
	}

	t.Run("valid_signature_installs", func(t *testing.T) {
		var launched string
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(goodSig)) },
			nil,
		)
		u := newUpdater(t, srv, pubB64, &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install failed with valid signature: %v", err)
		}
		if launched == "" {
			t.Fatal("expected installer to launch")
		}
	})

	t.Run("wrong_signature_rejected", func(t *testing.T) {
		var launched string
		var installerHits int
		wrongSig := signTestChecksum(otherPriv, goodSums)
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(wrongSig)) },
			&installerHits,
		)
		u := newUpdater(t, srv, pubB64, &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		err = rel.install(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "签名验证失败") {
			t.Fatalf("expected signature verification failure, got %v", err)
		}
		if launched != "" || installerHits != 0 {
			t.Fatalf("must not download or launch installer on bad signature: launched=%q hits=%d", launched, installerHits)
		}
	})

	t.Run("tampered_checksums_rejected", func(t *testing.T) {
		var launched string
		var installerHits int
		// Append a single trailing space to SHA256SUMS.txt; signature is over original raw bytes.
		tamperedSums := append(append([]byte(nil), goodSums...), ' ')
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(tamperedSums) },
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(goodSig)) },
			&installerHits,
		)
		u := newUpdater(t, srv, pubB64, &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		err = rel.install(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "签名验证失败") {
			t.Fatalf("expected signature verification failure for tampered SHA256SUMS, got %v", err)
		}
		if launched != "" || installerHits != 0 {
			t.Fatalf("must not download or launch installer on tampered checksums: launched=%q hits=%d", launched, installerHits)
		}
	})

	t.Run("missing_signature_asset_in_feed_rejected", func(t *testing.T) {
		srv := newServer(t, false,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			nil,
		)
		u := newUpdater(t, srv, pubB64, nil)
		rel, err := u.Check(context.Background())
		if rel != nil || err == nil || !strings.Contains(err.Error(), signatureAssetName) {
			t.Fatalf("expected missing %s error, got rel=%+v err=%v", signatureAssetName, rel, err)
		}
	})

	t.Run("missing_signature_file_404_rejected", func(t *testing.T) {
		var launched string
		var installerHits int
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			&installerHits,
		)
		u := newUpdater(t, srv, pubB64, &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		err = rel.install(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "校验签名文件") {
			t.Fatalf("expected missing signature file error, got %v", err)
		}
		if launched != "" || installerHits != 0 {
			t.Fatalf("must not download or launch installer when .sig is 404: launched=%q hits=%d", launched, installerHits)
		}
	})

	t.Run("oversized_signature_rejected", func(t *testing.T) {
		var launched string
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(strings.Repeat("A", maxSignatureBytes+10)))
			},
			nil,
		)
		u := newUpdater(t, srv, pubB64, &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		err = rel.install(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "体积异常") {
			t.Fatalf("expected oversized signature error, got %v", err)
		}
		if launched != "" {
			t.Fatalf("must not launch installer on oversized signature")
		}
	})

	t.Run("placeholder_public_key_rejected", func(t *testing.T) {
		var launched string
		srv := newServer(t, true,
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(goodSums) },
			func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(goodSig)) },
			nil,
		)
		u := newUpdater(t, srv, "PLACEHOLDER_REPLACE_WITH_ED25519_PUBLIC_KEY_BASE64", &launched)
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		err = rel.install(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "公钥未配置") {
			t.Fatalf("expected unconfigured public key error, got %v", err)
		}
		if launched != "" {
			t.Fatalf("must not launch installer with placeholder public key")
		}
	})
}

// The shipped public key must be a real 32-byte Ed25519 key, not a placeholder.
func TestDefaultUpdatePublicKeyConfigured(t *testing.T) {
	if _, err := parseUpdatePublicKey(defaultUpdatePublicKey); err != nil {
		t.Fatalf("defaultUpdatePublicKey: %v", err)
	}
}

// A download on a slow network is never cut off by a deadline over the whole
// install, which ended a slow update as context deadline exceeded (#286).
func TestUpdateInstallHasNoTotalDeadline(t *testing.T) {
	t.Parallel()
	a := &app{posted: make(chan func(), 8)}
	deadline := make(chan bool, 1)
	a.upd.found = &release{Version: "9.9.9", install: func(ctx context.Context, _ func(done, total int64)) error {
		_, ok := ctx.Deadline()
		deadline <- ok
		return nil
	}}
	a.installUpdate()
	select {
	case ok := <-deadline:
		if ok {
			t.Fatal("installing has a deadline: a slow download that keeps arriving gets cut off")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("install never ran")
	}
}

// releaseUpdater lets a slow download finish as long as data keeps arriving,
// while aborting a stalled body and falling back to the next mirror (#286).
func TestReleaseUpdaterSlowProgressSucceedsAndStallFallsBack(t *testing.T) {
	t.Parallel()
	pubB64, priv := newTestUpdateKeyPair(t)
	payload := []byte("chunk-one|chunk-two|chunk-three|chunk-four")
	sumBytes := sha256.Sum256(payload)
	installerName := "jvideo-setup-0.9.0-amd64.exe"
	sums := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sumBytes[:]), installerName))
	sig := []byte(signTestChecksum(priv, sums))

	newFeedServer := func(t *testing.T, serveInstaller http.HandlerFunc) *httptest.Server {
		t.Helper()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/latest.json":
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.9.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(payload)), BrowserDownloadURL: srv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: int64(len(sums)), BrowserDownloadURL: srv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: int64(len(sig)), BrowserDownloadURL: srv.URL + "/files/" + signatureAssetName},
					},
				})
			case "/files/" + checksumAssetName:
				_, _ = w.Write(sums)
			case "/files/" + signatureAssetName:
				_, _ = w.Write(sig)
			case "/files/" + installerName:
				serveInstaller(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	t.Run("slow_steady_download_outlasts_stall_timeout", func(t *testing.T) {
		chunks := strings.Split(string(payload), "|")
		srv := newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			fl, _ := w.(http.Flusher)
			for i, ch := range chunks {
				if i > 0 {
					select {
					case <-time.After(250 * time.Millisecond):
					case <-r.Context().Done():
						return
					}
					_, _ = w.Write([]byte("|"))
				}
				_, _ = w.Write([]byte(ch))
				if fl != nil {
					fl.Flush()
				}
			}
		})
		var launched string
		u := &releaseUpdater{
			feeds:            []string{srv.URL + "/latest.json"},
			currentVersion:   func() string { return "0.8.0" },
			goos:             "windows",
			goarch:           "amd64",
			packaged:         func() bool { return true },
			httpClient:       srv.Client(),
			allowAnyHost:     true,
			publicKey:        pubB64,
			tempDir:          t.TempDir(),
			bodyStallTimeout: 600 * time.Millisecond,
			launchSetup:      func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("slow steady download failed: %v", err)
		}
		if launched == "" {
			t.Fatal("installer did not launch after slow steady download")
		}
	})

	t.Run("stalled_mirror_aborts_and_falls_back", func(t *testing.T) {
		stalled := newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload[:4])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done()
		})
		healthy := newFeedServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload)
		})
		var launched string
		u := &releaseUpdater{
			feeds:            []string{stalled.URL + "/latest.json", healthy.URL + "/latest.json"},
			currentVersion:   func() string { return "0.8.0" },
			goos:             "windows",
			goarch:           "amd64",
			packaged:         func() bool { return true },
			httpClient:       healthy.Client(),
			allowAnyHost:     true,
			publicKey:        pubB64,
			tempDir:          t.TempDir(),
			bodyStallTimeout: 1500 * time.Millisecond,
			launchSetup:      func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("expected fallback to healthy mirror after stall, got %v", err)
		}
		if launched == "" {
			t.Fatal("healthy fallback installer did not launch")
		}
	})
}

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReleaseUpdaterDarwinPrefersMirrorDMGAndFallsBack(t *testing.T) {
	t.Parallel()

	newMockFeed := func(t *testing.T, feed releaseFeed) *httptest.Server {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(feed)
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	t.Run("prefers_mirror_dmg_by_arch", func(t *testing.T) {
		mirrorDMGArm := "https://download.imfourj.cn/jvideo/releases/v0.6.0/jvideo-0.6.0-arm64.dmg"
		mirrorDMGAmd := "https://download.imfourj.cn/jvideo/releases/v0.6.0/jvideo-0.6.0-amd64.dmg"
		ghDMGArm := "https://github.com/deepfry666/jvideo/releases/download/v0.6.0/jvideo-0.6.0-arm64.dmg"

		mirror := newMockFeed(t, releaseFeed{
			TagName: "v0.6.0",
			Body:    "- Mirror release notes",
			Assets: []releaseAsset{
				{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: mirrorDMGArm},
				{Name: "jvideo-0.6.0-amd64.dmg", BrowserDownloadURL: mirrorDMGAmd},
			},
		})
		gh := newMockFeed(t, releaseFeed{
			TagName: "v0.6.0",
			HTMLURL: "https://github.com/deepfry666/jvideo/releases/tag/v0.6.0",
			Assets: []releaseAsset{
				{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: ghDMGArm},
			},
		})

		for _, tc := range []struct {
			arch string
			want string
		}{
			{"arm64", mirrorDMGArm},
			{"amd64", mirrorDMGAmd},
		} {
			var opened string
			u := &releaseUpdater{
				feeds:          []string{mirror.URL, gh.URL},
				currentVersion: func() string { return "0.5.0" },
				goos:           "darwin",
				goarch:         tc.arch,
				allowAnyHost:   true,
				openURL:        func(raw string) error { opened = raw; return nil },
			}
			rel, err := u.Check(context.Background())
			if err != nil || rel == nil || !rel.openOnly {
				t.Fatalf("arch=%s Check failed: rel=%+v err=%v", tc.arch, rel, err)
			}
			if rel.pageURL != tc.want {
				t.Fatalf("arch=%s pageURL = %q, want %q", tc.arch, rel.pageURL, tc.want)
			}
			if err := rel.install(context.Background(), nil); err != nil {
				t.Fatalf("arch=%s open failed: %v", tc.arch, err)
			}
			if opened != tc.want {
				t.Fatalf("arch=%s opened = %q, want %q", tc.arch, opened, tc.want)
			}
		}
	})

	t.Run("falls_back_to_github_when_no_matching_dmg", func(t *testing.T) {
		mirror := newMockFeed(t, releaseFeed{
			TagName: "v0.6.0",
			Assets: []releaseAsset{
				{Name: "jvideo-setup-0.6.0-amd64.exe", BrowserDownloadURL: "https://download.imfourj.cn/jvideo/releases/v0.6.0/jvideo-setup-0.6.0-amd64.exe"},
			},
		})
		ghPage := "https://github.com/deepfry666/jvideo/releases/tag/v0.6.0"
		gh := newMockFeed(t, releaseFeed{
			TagName: "v0.6.0",
			HTMLURL: ghPage,
		})
		var opened string
		u := &releaseUpdater{
			feeds:          []string{mirror.URL, gh.URL},
			currentVersion: func() string { return "0.5.0" },
			goos:           "darwin",
			goarch:         "arm64",
			allowAnyHost:   true,
			openURL:        func(raw string) error { opened = raw; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if opened != ghPage {
			t.Fatalf("opened = %q, want %q", opened, ghPage)
		}
	})

	t.Run("upgrades_to_newer_github_dmg_when_mirror_behind", func(t *testing.T) {
		mirror := newMockFeed(t, releaseFeed{
			TagName: "v0.5.0",
			Assets: []releaseAsset{
				{Name: "jvideo-0.5.0-arm64.dmg", BrowserDownloadURL: "https://download.imfourj.cn/jvideo/releases/v0.5.0/jvideo-0.5.0-arm64.dmg"},
			},
		})
		ghDMG := "https://github.com/deepfry666/jvideo/releases/download/v0.6.0/jvideo-0.6.0-arm64.dmg"
		gh := newMockFeed(t, releaseFeed{
			TagName: "v0.6.0",
			HTMLURL: "https://github.com/deepfry666/jvideo/releases/tag/v0.6.0",
			Assets: []releaseAsset{
				{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: ghDMG},
			},
		})
		u := &releaseUpdater{
			feeds:          []string{mirror.URL, gh.URL},
			currentVersion: func() string { return "0.4.0" },
			goos:           "darwin",
			goarch:         "arm64",
			allowAnyHost:   true,
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil || rel.Version != "0.6.0" || rel.pageURL != ghDMG {
			t.Fatalf("expected newer GitHub DMG, got rel=%+v err=%v", rel, err)
		}
	})

	t.Run("rejects_untrusted_dmg_host", func(t *testing.T) {
		rt := updateRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := json.Marshal(releaseFeed{
				TagName: "v0.6.0",
				Assets: []releaseAsset{
					{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: "https://evil.example/jvideo-0.6.0-arm64.dmg"},
				},
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(string(raw))),
				Header:     make(http.Header),
			}, nil
		})
		u := &releaseUpdater{
			feeds:          []string{defaultMirrorFeedURL},
			currentVersion: func() string { return "0.5.0" },
			goos:           "darwin",
			goarch:         "arm64",
			httpClient:     &http.Client{Transport: rt},
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		wantFallback := defaultReleasesPageURL + "/tag/v0.6.0"
		if rel.pageURL != wantFallback {
			t.Fatalf("untrusted DMG URL was not rejected: pageURL=%q, want %q", rel.pageURL, wantFallback)
		}
	})
}

func TestUpdateDialogCancelDownload(t *testing.T) {
	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	var attempts int
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 32),
	})
	a.upd.found = &release{
		Version: "0.6.0",
		Notes:   "- 支持取消下载",
		install: func(ctx context.Context, progress func(done, total int64)) error {
			attempts++
			progress(40, 100)
			started <- struct{}{}
			<-ctx.Done()
			canceled <- struct{}{}
			return ctx.Err()
		},
	}
	a.upd.dialogOpen = true

	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("download did not start")
	}
	drainPosted(t, a.posted)
	tt.Frame()
	if !a.upd.busy || a.upd.progress <= 0 || a.upd.progress >= 1 {
		t.Fatalf("expected busy download in progress: busy=%v progress=%v", a.upd.busy, a.upd.progress)
	}
	if !tt.HasText("取消下载") {
		t.Fatalf("missing 取消下载 button while downloading: %q", tt.Texts())
	}

	if err := tt.Click("取消下载"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("install context was not canceled")
	}
	drainPosted(t, a.posted)
	tt.Frame()

	if a.upd.busy || a.upd.progress != 0 || a.upd.err != "" {
		t.Fatalf("after cancel: busy=%v progress=%v err=%q", a.upd.busy, a.upd.progress, a.upd.err)
	}
	if !tt.HasText("更新并重启") {
		t.Fatalf("expected 更新并重启 ready to retry after cancel: %q", tt.Texts())
	}
}

func TestReleaseUpdaterCancelBeforeLaunchSkipsSetup(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	payload := bytes.Repeat([]byte("jvideo-installer-chunk"), 128)
	sum := sha256.Sum256(payload)
	sumsContent := fmt.Sprintf("%x  jvideo-setup-0.9.0-amd64.exe\n", sum)
	sigB64 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sumsContent)))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			_ = json.NewEncoder(w).Encode(releaseFeed{
				TagName: "v0.9.0",
				Assets: []releaseAsset{
					{Name: "jvideo-setup-0.9.0-amd64.exe", Size: int64(len(payload)), BrowserDownloadURL: srv.URL + "/setup.exe"},
					{Name: "SHA256SUMS.txt", Size: int64(len(sumsContent)), BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
					{Name: "SHA256SUMS.txt.sig", Size: int64(len(sigB64)), BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt.sig"},
				},
			})
		case "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(sumsContent))
		case "/SHA256SUMS.txt.sig":
			_, _ = w.Write([]byte(sigB64))
		case "/setup.exe":
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	var launched atomic.Bool
	var sawComplete atomic.Bool
	u := &releaseUpdater{
		feeds:          []string{srv.URL + "/latest.json"},
		currentVersion: func() string { return "0.8.0" },
		goos:           "windows",
		goarch:         "amd64",
		packaged:       func() bool { return true },
		httpClient:     srv.Client(),
		allowAnyHost:   true,
		publicKey:      pubB64,
		tempDir:        t.TempDir(),
		launchSetup: func(string) error {
			launched.Store(true)
			return nil
		},
	}
	rel, err := u.Check(context.Background())
	if err != nil || rel == nil {
		t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = rel.install(ctx, func(done, total int64) {
		if done >= total && total > 0 {
			sawComplete.Store(true)
		}
		// Cancel during the final pre-EOF progress update before SHA-256/launch.
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if sawComplete.Load() {
		t.Fatal("progress(done, done) should not be reported after cancel")
	}
	if launched.Load() {
		t.Fatal("launchSetup must not run when canceled before launch")
	}
}

func TestReleaseUpdaterParallelFeedsSecondaryGraceTimeout(t *testing.T) {
	t.Parallel()

	t.Run("mirror_succeeds_slow_github_cut_off_after_grace", func(t *testing.T) {
		var secondaryCanceled atomic.Bool
		mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(releaseFeed{
				TagName: "v0.6.0",
				Body:    "- Mirror fast response",
			})
		}))
		defer mirror.Close()

		slowGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			secondaryCanceled.Store(true)
		}))
		defer slowGH.Close()

		u := &releaseUpdater{
			feeds:          []string{mirror.URL, slowGH.URL},
			currentVersion: func() string { return "0.5.0" },
			goos:           "darwin",
			goarch:         "arm64",
			allowAnyHost:   true,
			secondaryGrace: 80 * time.Millisecond,
		}
		start := time.Now()
		rel, err := u.Check(context.Background())
		elapsed := time.Since(start)
		if err != nil || rel == nil || rel.Version != "0.6.0" {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("Check took %s, expected cut-off near secondaryGrace (80ms)", elapsed)
		}
		// Give server handler a brief moment to observe cancellation.
		deadline := time.Now().Add(time.Second)
		for !secondaryCanceled.Load() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !secondaryCanceled.Load() {
			t.Fatal("expected blocked secondary feed request to be canceled after grace period")
		}
	})

	t.Run("mirror_fails_slow_github_still_succeeds", func(t *testing.T) {
		mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "mirror down", http.StatusServiceUnavailable)
		}))
		defer mirror.Close()

		slowGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(150 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			_ = json.NewEncoder(w).Encode(releaseFeed{TagName: "v0.6.0"})
		}))
		defer slowGH.Close()

		u := &releaseUpdater{
			feeds:          []string{mirror.URL, slowGH.URL},
			currentVersion: func() string { return "0.5.0" },
			goos:           "darwin",
			goarch:         "arm64",
			allowAnyHost:   true,
			secondaryGrace: 40 * time.Millisecond,
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil || rel.Version != "0.6.0" {
			t.Fatalf("Check should wait for GitHub when primary mirror failed: rel=%+v err=%v", rel, err)
		}
	})
}

func TestReleaseUpdaterRefreshesMirrorBeforeInstall(t *testing.T) {
	t.Parallel()

	t.Run("windows_upgrades_github_cached_release_to_mirror_on_install", func(t *testing.T) {
		pubB64, priv := newTestUpdateKeyPair(t)
		installerName := "jvideo-setup-0.6.0-amd64.exe"
		mirrorPayload := []byte("fresh-mirror-payload-0.6.0")
		ghPayload := []byte("slow-github-payload-0.6.0")

		makeMeta := func(data []byte) ([]byte, []byte) {
			sum := sha256.Sum256(data)
			sums := []byte(fmt.Sprintf("%x  %s\n", sum, installerName))
			return sums, []byte(signTestChecksum(priv, sums))
		}
		mirrorSums, mirrorSig := makeMeta(mirrorPayload)
		ghSums, ghSig := makeMeta(ghPayload)

		var mirrorSynced atomic.Bool
		var mirrorDownloads, ghDownloads atomic.Int32

		var mirrorSrv *httptest.Server
		mirrorSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/latest.json":
				if !mirrorSynced.Load() {
					_ = json.NewEncoder(w).Encode(releaseFeed{TagName: "v0.4.0"})
					return
				}
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.6.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(mirrorPayload)), BrowserDownloadURL: mirrorSrv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: int64(len(mirrorSums)), BrowserDownloadURL: mirrorSrv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: int64(len(mirrorSig)), BrowserDownloadURL: mirrorSrv.URL + "/files/" + signatureAssetName},
					},
				})
			case "/files/" + checksumAssetName:
				_, _ = w.Write(mirrorSums)
			case "/files/" + signatureAssetName:
				_, _ = w.Write(mirrorSig)
			case "/files/" + installerName:
				mirrorDownloads.Add(1)
				w.Header().Set("Content-Length", fmt.Sprint(len(mirrorPayload)))
				_, _ = w.Write(mirrorPayload)
			default:
				http.NotFound(w, r)
			}
		}))
		defer mirrorSrv.Close()

		var ghSrv *httptest.Server
		ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/latest.json":
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.6.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(ghPayload)), BrowserDownloadURL: ghSrv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: int64(len(ghSums)), BrowserDownloadURL: ghSrv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: int64(len(ghSig)), BrowserDownloadURL: ghSrv.URL + "/files/" + signatureAssetName},
					},
				})
			case "/files/" + checksumAssetName:
				_, _ = w.Write(ghSums)
			case "/files/" + signatureAssetName:
				_, _ = w.Write(ghSig)
			case "/files/" + installerName:
				ghDownloads.Add(1)
				w.Header().Set("Content-Length", fmt.Sprint(len(ghPayload)))
				_, _ = w.Write(ghPayload)
			default:
				http.NotFound(w, r)
			}
		}))
		defer ghSrv.Close()

		var launched string
		u := &releaseUpdater{
			feeds:          []string{mirrorSrv.URL + "/latest.json", ghSrv.URL + "/latest.json"},
			currentVersion: func() string { return "0.4.0" },
			goos:           "windows",
			goarch:         "amd64",
			packaged:       func() bool { return true },
			httpClient:     mirrorSrv.Client(),
			allowAnyHost:   true,
			publicKey:      pubB64,
			tempDir:        t.TempDir(),
			launchSetup:    func(p string) error { launched = p; return nil },
		}

		// Mirror lags behind during Check -> release discovered via GitHub.
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil || rel.Version != "0.6.0" {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}

		// Mirror finishes syncing before user clicks install.
		mirrorSynced.Store(true)
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if mirrorDownloads.Load() != 1 || ghDownloads.Load() != 0 {
			t.Fatalf("expected download from refreshed mirror, got mirror=%d github=%d", mirrorDownloads.Load(), ghDownloads.Load())
		}
		got, err := os.ReadFile(launched)
		if err != nil || !bytes.Equal(got, mirrorPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("darwin_upgrades_github_cached_release_to_mirror_dmg_on_open", func(t *testing.T) {
		var mirrorSynced atomic.Bool
		mirrorDMG := "https://download.imfourj.cn/jvideo/releases/v0.6.0/jvideo-0.6.0-arm64.dmg"
		ghDMG := "https://github.com/deepfry666/jvideo/releases/download/v0.6.0/jvideo-0.6.0-arm64.dmg"

		mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if !mirrorSynced.Load() {
				_ = json.NewEncoder(w).Encode(releaseFeed{TagName: "v0.4.0"})
				return
			}
			_ = json.NewEncoder(w).Encode(releaseFeed{
				TagName: "v0.6.0",
				Assets:  []releaseAsset{{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: mirrorDMG}},
			})
		}))
		defer mirrorSrv.Close()

		ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(releaseFeed{
				TagName: "v0.6.0",
				Assets:  []releaseAsset{{Name: "jvideo-0.6.0-arm64.dmg", BrowserDownloadURL: ghDMG}},
			})
		}))
		defer ghSrv.Close()

		var opened string
		u := &releaseUpdater{
			feeds:          []string{mirrorSrv.URL, ghSrv.URL},
			currentVersion: func() string { return "0.4.0" },
			goos:           "darwin",
			goarch:         "arm64",
			allowAnyHost:   true,
			openURL:        func(raw string) error { opened = raw; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil || rel.pageURL != ghDMG {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		mirrorSynced.Store(true)
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("open failed: %v", err)
		}
		if opened != mirrorDMG {
			t.Fatalf("expected refreshed mirror DMG %q, opened %q", mirrorDMG, opened)
		}
	})
}

func TestReleaseUpdaterRangeParallelDownload(t *testing.T) {
	t.Parallel()

	pubB64, priv := newTestUpdateKeyPair(t)
	installerName := "jvideo-setup-0.7.0-amd64.exe"
	payload := make([]byte, 32*1024+137) // non-multiple of 4 to test uneven chunk sizes
	for i := range payload {
		payload[i] = byte((i*31 + i/17) & 0xff)
	}
	sumBytes := sha256.Sum256(payload)
	sums := []byte(fmt.Sprintf("%x  %s\n", sumBytes, installerName))
	sig := []byte(signTestChecksum(priv, sums))

	newRangeServer := func(t *testing.T, handler http.HandlerFunc) *httptest.Server {
		t.Helper()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/latest.json":
				_ = json.NewEncoder(w).Encode(releaseFeed{
					TagName: "v0.7.0",
					Assets: []releaseAsset{
						{Name: installerName, Size: int64(len(payload)), BrowserDownloadURL: srv.URL + "/files/" + installerName},
						{Name: checksumAssetName, Size: int64(len(sums)), BrowserDownloadURL: srv.URL + "/files/" + checksumAssetName},
						{Name: signatureAssetName, Size: int64(len(sig)), BrowserDownloadURL: srv.URL + "/files/" + signatureAssetName},
					},
				})
			case "/files/" + checksumAssetName:
				_, _ = w.Write(sums)
			case "/files/" + signatureAssetName:
				_, _ = w.Write(sig)
			case "/files/" + installerName:
				handler(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	t.Run("parallel_range_download_reassembles_and_verifies_sha256", func(t *testing.T) {
		var rangeHits atomic.Int32
		srv := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") != "" {
				rangeHits.Add(1)
			}
			w.Header().Set("ETag", `"v070-etag"`)
			http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
		})
		var launched string
		u := &releaseUpdater{
			feeds:                 []string{srv.URL + "/latest.json"},
			currentVersion:        func() string { return "0.6.0" },
			goos:                  "windows",
			goarch:                "amd64",
			packaged:              func() bool { return true },
			httpClient:            srv.Client(),
			allowAnyHost:          true,
			publicKey:             pubB64,
			tempDir:               t.TempDir(),
			downloadWorkers:       4,
			minRangeDownloadBytes: 4096,
			launchSetup:           func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		var prevDone int64
		var sawFinal bool
		if err := rel.install(context.Background(), func(done, total int64) {
			if done < prevDone {
				t.Errorf("progress went backwards: %d < %d", done, prevDone)
			}
			prevDone = done
			if total > 0 && done == total {
				sawFinal = true
			}
		}); err != nil {
			t.Fatalf("parallel range install failed: %v", err)
		}
		if rangeHits.Load() < 4 {
			t.Fatalf("expected >=4 range requests, got %d", rangeHits.Load())
		}
		if !sawFinal || launched == "" {
			t.Fatalf("missing final progress or launch: sawFinal=%v launched=%q", sawFinal, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("reassembled payload mismatch: err=%v len=%d want=%d", err, len(got), len(payload))
		}
	})

	t.Run("range_chunk_midstream_drop_retries_and_succeeds", func(t *testing.T) {
		var droppedOnce atomic.Bool
		var rangeHits atomic.Int32
		srv := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			rng := r.Header.Get("Range")
			if rng == "" {
				http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
				return
			}
			rangeHits.Add(1)
			// Parse bytes=start-end and truncate one non-zero chunk once to trigger resume retry.
			spec := strings.TrimPrefix(rng, "bytes=")
			sStr, eStr, _ := strings.Cut(spec, "-")
			var start, end int64
			_, _ = fmt.Sscanf(sStr+"-"+eStr, "%d-%d", &start, &end)
			if start > 0 && droppedOnce.CompareAndSwap(false, true) {
				fullLen := end - start + 1
				half := fullLen / 2
				w.Header().Set("ETag", `"v070-retry"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
				w.Header().Set("Content-Length", fmt.Sprint(fullLen))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[start : start+half])
				return // close early -> client gets unexpected EOF and resumes from start+half
			}
			w.Header().Set("ETag", `"v070-retry"`)
			http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
		})
		var launched string
		u := &releaseUpdater{
			feeds:                 []string{srv.URL + "/latest.json"},
			currentVersion:        func() string { return "0.6.0" },
			goos:                  "windows",
			goarch:                "amd64",
			packaged:              func() bool { return true },
			httpClient:            srv.Client(),
			allowAnyHost:          true,
			publicKey:             pubB64,
			tempDir:               t.TempDir(),
			downloadWorkers:       4,
			minRangeDownloadBytes: 4096,
			launchSetup:           func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("chunk retry install failed: %v", err)
		}
		if !droppedOnce.Load() || rangeHits.Load() < 5 {
			t.Fatalf("expected truncated chunk + retry (>=5 hits), dropped=%v hits=%d", droppedOnce.Load(), rangeHits.Load())
		}
		got, err := os.ReadFile(launched)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("resumed payload mismatch: err=%v len=%d want=%d", err, len(got), len(payload))
		}
	})

	t.Run("server_ignoring_range_falls_back_to_single_stream", func(t *testing.T) {
		var hits atomic.Int32
		srv := newRangeServer(t, func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload)
		})
		var launched string
		u := &releaseUpdater{
			feeds:                 []string{srv.URL + "/latest.json"},
			currentVersion:        func() string { return "0.6.0" },
			goos:                  "windows",
			goarch:                "amd64",
			packaged:              func() bool { return true },
			httpClient:            srv.Client(),
			allowAnyHost:          true,
			publicKey:             pubB64,
			tempDir:               t.TempDir(),
			downloadWorkers:       4,
			minRangeDownloadBytes: 4096,
			launchSetup:           func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("200 OK fallback install failed: %v", err)
		}
		if hits.Load() != 1 {
			t.Fatalf("expected single GET without wasted retry when server ignores Range, got %d hits", hits.Load())
		}
		got, err := os.ReadFile(launched)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("payload mismatch: err=%v", err)
		}
	})

	t.Run("range_etag_mismatch_aborts_and_falls_back_to_next_source", func(t *testing.T) {
		primary := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			rng := r.Header.Get("Range")
			if strings.HasPrefix(rng, "bytes=0-") {
				w.Header().Set("ETag", `"etag-a"`)
			} else {
				w.Header().Set("ETag", `"etag-b"`)
			}
			http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
		})
		var fallbackHits atomic.Int32
		fallback := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			fallbackHits.Add(1)
			w.Header().Set("ETag", `"etag-ok"`)
			http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
		})
		var launched string
		u := &releaseUpdater{
			feeds:                 []string{primary.URL + "/latest.json", fallback.URL + "/latest.json"},
			currentVersion:        func() string { return "0.6.0" },
			goos:                  "windows",
			goarch:                "amd64",
			packaged:              func() bool { return true },
			httpClient:            fallback.Client(),
			allowAnyHost:          true,
			publicKey:             pubB64,
			tempDir:               t.TempDir(),
			downloadWorkers:       4,
			minRangeDownloadBytes: 4096,
			launchSetup:           func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("expected fallback after ETag mismatch: %v", err)
		}
		if fallbackHits.Load() < 4 || launched == "" {
			t.Fatalf("expected fallback source to complete parallel download: hits=%d launched=%q", fallbackHits.Load(), launched)
		}
	})

	t.Run("range_parallel_stall_aborts_and_falls_back", func(t *testing.T) {
		stalled := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			rng := r.Header.Get("Range")
			if strings.HasPrefix(rng, "bytes=0-") {
				http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
				return
			}
			// Stall non-zero chunks after headers.
			spec := strings.TrimPrefix(rng, "bytes=")
			sStr, eStr, _ := strings.Cut(spec, "-")
			var start, end int64
			_, _ = fmt.Sscanf(sStr+"-"+eStr, "%d-%d", &start, &end)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprint(end-start+1))
			w.WriteHeader(http.StatusPartialContent)
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done()
		})
		healthy := newRangeServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, installerName, time.Unix(1700000000, 0), bytes.NewReader(payload))
		})
		var launched string
		u := &releaseUpdater{
			feeds:                 []string{stalled.URL + "/latest.json", healthy.URL + "/latest.json"},
			currentVersion:        func() string { return "0.6.0" },
			goos:                  "windows",
			goarch:                "amd64",
			packaged:              func() bool { return true },
			httpClient:            healthy.Client(),
			allowAnyHost:          true,
			publicKey:             pubB64,
			tempDir:               t.TempDir(),
			downloadWorkers:       4,
			minRangeDownloadBytes: 4096,
			bodyStallTimeout:      1500 * time.Millisecond,
			launchSetup:           func(p string) error { launched = p; return nil },
		}
		rel, err := u.Check(context.Background())
		if err != nil || rel == nil {
			t.Fatalf("Check failed: rel=%+v err=%v", rel, err)
		}
		if err := rel.install(context.Background(), nil); err != nil {
			t.Fatalf("expected fallback after parallel range stall: %v", err)
		}
		if launched == "" {
			t.Fatal("healthy fallback did not launch")
		}
	})
}

func TestUpdateDialogShowsSourceAndSpeed(t *testing.T) {
	doneCh := make(chan struct{})
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.upd.found = &release{
		Version: "0.7.0",
		Notes:   "- 多段并发加速下载",
		installEx: func(ctx context.Context, progress func(done, total int64), onSource func(source string)) error {
			onSource("国内镜像")
			time.Sleep(120 * time.Millisecond)
			progress(14<<20, 28<<20)
			select {
			case <-doneCh:
				return errors.New("stop")
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	a.upd.dialogOpen = true
	tt := newTester(a)
	tt.Frame()

	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	// Wait for both onSource and progress posts.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		tt.Frame()
		if a.upd.source == "国内镜像" && a.upd.speedBPS > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("来源：国内镜像") || !tt.HasText("正在下载更新…") || !tt.HasText("50%") {
		t.Fatalf("expected source and progress in dialog: source=%q speed=%d texts=%q", a.upd.source, a.upd.speedBPS, tt.Texts())
	}
	hasTransferSpeed := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "14.0 / 28.0 MB") && strings.Contains(txt, "/s") {
			hasTransferSpeed = true
			break
		}
	}
	if !hasTransferSpeed {
		t.Fatalf("expected transfer size and speed in dialog texts: %q", tt.Texts())
	}

	setUILang(langEnglish)
	t.Cleanup(func() { setUILang(langChinese) })
	tt.Frame()
	if !tt.HasText("Source: CN mirror") {
		t.Fatalf("expected English source translation, texts=%q", tt.Texts())
	}

	close(doneCh)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		if !a.upd.busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}
