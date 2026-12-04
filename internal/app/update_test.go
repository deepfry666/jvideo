package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
		"https://api.github.com/repos/deepfry666/jvideo/releases/latest",
		"https://github.com/deepfry666/jvideo/releases/download/v0.3.0/jvideo-setup-0.3.0-amd64.exe",
		"https://release-assets.githubusercontent.com/github-production-release-asset/123",
	} {
		if err := isTrustedUpdateURL(good); err != nil {
			t.Fatalf("expected trusted URL %q, got %v", good, err)
		}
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

func TestReleaseUpdaterMirrorFallbackAndSHA256(t *testing.T) {
	payload := []byte("fake-jvideo-installer-binary-payload-0.3.0")
	sumBytes := sha256.Sum256(payload)
	goodSum := hex.EncodeToString(sumBytes[:])
	installerName := "jvideo-setup-0.3.0-amd64.exe"
	serveBadSum := false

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
				},
			}
			_ = json.NewEncoder(w).Encode(feed)
		case "/files/" + checksumAssetName:
			sum := goodSum
			if serveBadSum {
				sum = strings.Repeat("0", 64)
			}
			fmt.Fprintf(w, "%s  %s\n", sum, installerName)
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
	a.openSettings(settingsUpdate)
	tt.Frame()
	if !tt.HasText("版本与更新") || !tt.HasText("自动检查更新") {
		t.Fatalf("missing update settings rows: %q", tt.Texts())
	}

	// Toggle off automatic checks and verify persistence.
	if err := tt.Click("自动检查更新开关"); err != nil {
		t.Fatal(err)
	}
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
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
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
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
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
	a.openSettings(settingsUpdate)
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

	// 5. Upgrade to 0.2.3 -> opens and "查看历史更新" jumps to settingsUpdate.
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
	if next.upd.whatsNewOpen || !next.settingsOpen || next.settingsPage != settingsUpdate {
		t.Fatalf("expected jump to settingsUpdate: whatsNew=%v settings=%v page=%v", next.upd.whatsNewOpen, next.settingsOpen, next.settingsPage)
	}
}

func TestReleaseUpdaterSameVersionCandidateFallback(t *testing.T) {
	installerName := "jvideo-setup-0.3.0-amd64.exe"
	githubPayload := []byte("github-verified-installer-binary-0.3.0")
	ghSumBytes := sha256.Sum256(githubPayload)
	githubSum := hex.EncodeToString(ghSumBytes[:])

	mirrorPayload := []byte("mirror-installer-binary-0.3.0")
	mrSumBytes := sha256.Sum256(mirrorPayload)
	mirrorSum := hex.EncodeToString(mrSumBytes[:])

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
				fmt.Fprintf(w, "%s  %s\n", githubSum, installerName)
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
				if r.URL.Path == "/files/"+checksumAssetName {
					fmt.Fprintf(w, "%s  %s\n", mirrorSum, installerName)
					return
				}
				http.NotFound(w, r)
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
		if ghHits < 2 || launched == "" {
			t.Fatalf("expected GitHub checksum+installer fetch and launch: ghHits=%d launched=%q", ghHits, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || string(got) != string(githubPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("mirror_bad_hash_falls_back_to_github", func(t *testing.T) {
		var ghHits int
		var launched string
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					fmt.Fprintf(w, "%s  %s\n", strings.Repeat("a", 64), installerName)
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
		if ghHits < 2 || launched == "" {
			t.Fatalf("expected GitHub fallback after mirror hash mismatch: ghHits=%d launched=%q", ghHits, launched)
		}
		got, err := os.ReadFile(launched)
		if err != nil || string(got) != string(githubPayload) {
			t.Fatalf("launched payload mismatch: err=%v got=%q", err, got)
		}
	})

	t.Run("both_sources_bad_fails_and_cleans_temp", func(t *testing.T) {
		var launchCount int
		u, _, _ := newDualFeedUpdater(t,
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files/" + checksumAssetName:
					fmt.Fprintf(w, "%s  %s\n", strings.Repeat("b", 64), installerName)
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
					fmt.Fprintf(w, "%s  %s\n", mirrorSum, installerName)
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

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
