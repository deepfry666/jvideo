package app

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/netease"
	"douyin/internal/wv2"
)

// appMode selects which top-level product surface is active in the window.
type appMode uint8

const (
	modeDouyin appMode = iota
	modeHongguo
	modeBili
	modeNetease
	modeFanqie
	modeWeread
	modeCount = iota // the number of modes, for per-mode arrays
)

func (m appMode) String() string {
	switch m {
	case modeHongguo:
		return "hongguo"
	case modeBili:
		return "bilibili"
	case modeNetease:
		return "netease"
	case modeFanqie:
		return "fanqie"
	case modeWeread:
		return "weread"
	}
	return "douyin"
}

func parseAppMode(s string) appMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "hongguo":
		return modeHongguo
	case "bilibili", "bili":
		return modeBili
	case "netease", "ncm", "music":
		return modeNetease
	case "fanqie", "fq", "novel", "myfanqie":
		return modeFanqie
	case "weread", "wxread", "myweread":
		return modeWeread
	}
	return modeDouyin
}

func parseAppModeStrict(s string) (appMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "douyin", "dy":
		return modeDouyin, true
	case "hongguo", "hg":
		return modeHongguo, true
	case "bilibili", "bili":
		return modeBili, true
	case "netease", "ncm", "music":
		return modeNetease, true
	case "fanqie", "fq", "novel", "myfanqie":
		return modeFanqie, true
	case "weread", "wxread", "myweread":
		return modeWeread, true
	default:
		return modeDouyin, false
	}
}

var allAppModes = [...]appMode{modeDouyin, modeHongguo, modeBili, modeNetease, modeFanqie, modeWeread}

type modeCatalogItem struct {
	mode    appMode
	title   string
	summary string
	icon    func() *ui.Bitmap
}

var modeCatalog = [...]modeCatalogItem{
	{
		mode:    modeDouyin,
		title:   "抖音",
		summary: "推荐/精选/关注、直播、弹幕评论与视频下载",
		icon:    func() *ui.Bitmap { return logo },
	},
	{
		mode:    modeHongguo,
		title:   "红果短剧",
		summary: "免登录看免费短剧与漫剧、榜单分类与本地追剧",
		icon:    func() *ui.Bitmap { return hongguoLogo },
	},
	{
		mode:    modeBili,
		title:   "哔哩哔哩",
		summary: "首页动态、热门排行、番剧直播、分段弹幕与 AI 字幕",
		icon:    func() *ui.Bitmap { return biliLogo },
	},
	{
		mode:    modeNetease,
		title:   "网易云音乐",
		summary: "发现歌单、排行榜、实时双语滚动歌词与无损音质",
		icon:    func() *ui.Bitmap { return neteaseLogo },
	},
	{
		mode:    modeFanqie,
		title:   "番茄小说",
		summary: "免费小说搜索、书架与续读、目录书签与听书",
		icon:    func() *ui.Bitmap { return fanqieLogo },
	},
	{
		mode:    modeWeread,
		title:   "微信读书",
		summary: "书架、榜单与分类找书、扫码登录同步阅读进度",
		icon:    func() *ui.Bitmap { return wereadLogo },
	},
}

func modeTitle(m appMode) string {
	for _, item := range modeCatalog {
		if item.mode == m {
			return item.title
		}
	}
	return "抖音"
}

func hubSourceMode(src hub.Source) appMode {
	switch src {
	case hub.Hongguo:
		return modeHongguo
	case hub.Bili:
		return modeBili
	case hub.Netease:
		return modeNetease
	case hub.Fanqie:
		return modeFanqie
	case hub.Weread:
		return modeWeread
	default:
		return modeDouyin
	}
}

func normalizeEnabledModes(modes []appMode) []appMode {
	if len(modes) == 0 {
		return nil
	}
	seen := make(map[appMode]bool, len(modes))
	for _, m := range modes {
		seen[m] = true
	}
	out := make([]appMode, 0, len(seen))
	for _, m := range allAppModes {
		if seen[m] {
			out = append(out, m)
		}
	}
	return out
}

func parseEnabledModes(raw []string) []appMode {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[appMode]bool, len(raw))
	for _, s := range raw {
		if m, ok := parseAppModeStrict(s); ok {
			seen[m] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]appMode, 0, len(seen))
	for _, m := range allAppModes {
		if seen[m] {
			out = append(out, m)
		}
	}
	return out
}

func enabledModeStrings(modes []appMode) []string {
	norm := normalizeEnabledModes(modes)
	if len(norm) == 0 || len(norm) == len(allAppModes) {
		return nil
	}
	out := make([]string, len(norm))
	for i, m := range norm {
		out[i] = m.String()
	}
	return out
}

func normalizeModeStrings(raw []string) []string {
	modes := parseEnabledModes(raw)
	if len(modes) == 0 || len(modes) == len(allAppModes) {
		return nil
	}
	out := make([]string, len(modes))
	for i, m := range modes {
		out[i] = m.String()
	}
	return out
}

// isModeEnabled reports whether m is installed/enabled for the current user.
// An empty enabledModes slice means all four modes are enabled (backward compatible).
func (a *app) isModeEnabled(m appMode) bool {
	if len(a.enabledModes) == 0 {
		return true
	}
	return slices.Contains(a.enabledModes, m)
}

func (a *app) enabledModeList() []appMode {
	if len(a.enabledModes) == 0 {
		out := make([]appMode, len(allAppModes))
		copy(out, allAppModes[:])
		return out
	}
	return normalizeEnabledModes(a.enabledModes)
}

func (a *app) disabledModeList() []appMode {
	if len(a.enabledModes) == 0 {
		return nil
	}
	var out []appMode
	for _, m := range allAppModes {
		if !a.isModeEnabled(m) {
			out = append(out, m)
		}
	}
	return out
}

func (a *app) firstEnabledMode() appMode {
	list := a.enabledModeList()
	if len(list) == 0 {
		return modeDouyin
	}
	return list[0]
}

func (a *app) isHubSourceEnabled(src hub.Source) bool {
	return a.isModeEnabled(hubSourceMode(src))
}

func (a *app) douyinDisableCleanup() {
	a.stopDMWatch()
	a.setPip(false)
	a.preload.close()
	a.closeLiveRoom()
	if a.held != nil {
		a.release(a.held)
	}
	for _, p := range a.pages {
		for _, s := range p.list {
			a.release(s)
		}
	}
	a.mainVideo.hide()
	a.mainVideo.player = nil
	a.cancelLogin()
	a.dl.open = false
	a.dlConfirm = nil
	a.web.destroy()
	a.douyinStarted = false
	if a.c != nil {
		a.c.CloseIdleConnections()
	}
}

func (a *app) hasWebView2Runtime() bool {
	if a.hasWebView2Fn != nil {
		return a.hasWebView2Fn()
	}
	return wv2.HasRuntime()
}

func (a *app) hasHEVCDecoder() bool {
	if a.hasHEVCFn != nil {
		return a.hasHEVCFn()
	}
	return media.HasHEVCDecoder()
}

func (a *app) installWebView2ForModule() {
	if a.wv2ModInstalling {
		return
	}
	a.wv2ModInstalling = true
	a.wv2ModErr = ""
	a.wv2ModStatus = "正在下载微软 Edge WebView2 运行时…"
	install := a.installWebView2Mod
	if install == nil {
		install = installWebView2Fn
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := install(ctx, func(stage string, frac float64) {
			a.post(func() {
				if !a.wv2ModInstalling {
					return
				}
				if frac > 0 && frac < 1 {
					a.wv2ModStatus = fmt.Sprintf("%s %d%%", stage, int(frac*100))
				} else if stage != "" {
					a.wv2ModStatus = stage
				}
			})
		})
		a.post(func() {
			a.wv2ModInstalling = false
			if err != nil {
				a.wv2ModErr = err.Error()
				a.wv2ModStatus = ""
				return
			}
			a.wv2ModErr = ""
			a.wv2ModStatus = ""
			a.toast = "WebView2 运行时安装完成，抖音已就绪"
		})
	}()
}

// ensureModuleResources checks and automatically starts installing any missing
// Windows runtime/codec required by a newly added platform module.
func (a *app) ensureModuleResources(m appMode) string {
	switch m {
	case modeDouyin:
		needWV2 := !a.hasWebView2Runtime()
		needHEVC := !a.hasHEVCDecoder()
		if needWV2 {
			a.installWebView2ForModule()
		}
		if needHEVC {
			a.startHEVCInstall(false, false, func() {
				a.toast = "HEVC 视频扩展安装完成，高清硬解已就绪"
			})
		}
		switch {
		case needWV2 && needHEVC:
			return "已添加 抖音，正在自动安装 WebView2 运行时与 HEVC 视频扩展…"
		case needWV2:
			return "已添加 抖音，正在自动安装所需的 WebView2 运行时…"
		case needHEVC:
			return "已添加 抖音，正在安装推荐的 HEVC 视频扩展…"
		}
	case modeHongguo:
		if !a.hasHEVCDecoder() {
			a.startHEVCInstall(false, false, func() {
				a.toast = "HEVC 视频扩展安装完成，红果短剧已就绪"
			})
			return "已添加 红果短剧，正在自动安装必需的 HEVC 视频扩展…"
		}
	case modeBili:
		if !a.hasHEVCDecoder() {
			a.startHEVCInstall(false, false, func() {
				a.toast = "HEVC 视频扩展安装完成，B站高清硬解已就绪"
			})
			return "已添加 哔哩哔哩，正在安装推荐的 HEVC 视频扩展…"
		}
	}
	return "已添加 " + modeTitle(m)
}

// setModeEnabled turns a platform module on or off at runtime, ensuring at least
// one module stays enabled, switching away cleanly if the active module is
// disabled, releasing its runtime resources, and persisting settings immediately.
func (a *app) setModeEnabled(m appMode, on bool) bool {
	cur := a.enabledModeList()
	has := slices.Contains(cur, m)
	if on {
		if has {
			return true
		}
		a.enabledModes = normalizeEnabledModes(append(cur, m))
		a.saveSettings()
		a.toast = a.ensureModuleResources(m)
		if m == modeDouyin {
			a.syncDMWatch()
		}
		a.redraw()
		return true
	}
	if !has {
		return true
	}
	if len(cur) <= 1 {
		a.toast = "至少需要保留一个功能模块"
		return false
	}
	nextList := make([]appMode, 0, len(cur)-1)
	for _, item := range cur {
		if item != m {
			nextList = append(nextList, item)
		}
	}
	a.enabledModes = nextList
	if a.mode == m {
		a.switchMode(nextList[0])
	}
	a.splitDropDisabled(m)
	switch m {
	case modeDouyin:
		a.douyinDisableCleanup()
	case modeHongguo:
		a.hgClose()
	case modeBili:
		a.biliClose()
	case modeNetease:
		a.neteaseClose()
	case modeFanqie:
		a.fqClose()
	case modeWeread:
		a.wrClose()
	}
	if a.hubUI.filter != "" && !a.isHubSourceEnabled(a.hubUI.filter) {
		a.hubUI.filter = ""
	}
	if !a.isSettingsPageVisible(a.settingsPage) {
		a.settingsPage = settingsChannels
	}
	a.saveSettings()
	a.toast = "已停用 " + modeTitle(m) + "（可随时重新添加）"
	a.redraw()
	return true
}

// isShortVideo reports whether the Douyin short-video surface owns the active
// window state.
func (a *app) isShortVideo() bool {
	return a.mode == modeDouyin
}

func (a *app) windowTitle() string {
	switch a.mode {
	case modeHongguo:
		return "Jvideo · 红果"
	case modeBili:
		return "Jvideo · B站"
	case modeNetease:
		return "Jvideo · 网易云"
	case modeFanqie:
		return "Jvideo · 番茄"
	case modeWeread:
		return "Jvideo · 微信读书"
	}
	return "Jvideo · 抖音"
}

func (a *app) brandLogo() *ui.Bitmap {
	switch a.mode {
	case modeHongguo:
		return hongguoLogo
	case modeBili:
		return biliLogo
	case modeNetease:
		return neteaseLogo
	case modeFanqie:
		return fanqieLogo
	case modeWeread:
		return wereadLogo
	}
	return logo
}

// hgDir returns the persistent directory for Hongguo profile and history files,
// or "" when running without a settings file (such as in tests).
func (a *app) hgDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) hgConfig() hg.Config {
	return hg.Config{
		ProfileDir:  a.hgDir(),
		SignerURL:   strings.TrimSpace(a.hgSignerURL),
		SignerToken: strings.TrimSpace(a.hgSignerToken),
		Direct:      a.hgDirect,
	}
}

// ensureHG lazily creates the MyHongguo service and its stores on first entry
// into MyHongguo mode, or for a timed check of reservations still to come
// (hgReleaseTick). Staying in MyDouyin mode without them never calls this.
func (a *app) ensureHG() *hgApp {
	if a.hg != nil {
		return a.hg
	}
	cfg := a.hgConfig()
	h := newHGApp(cfg)
	h.root = parseHGStartPageRoot(a.hgStartPage)
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		h.err = err.Error()
	} else {
		h.svc = svc
		h.initImages(a)
	}
	histPath := ""
	if dir := a.hgDir(); dir != "" {
		histPath = filepath.Join(dir, "hongguo-history.json")
	}
	hist, herr := hg.NewHistoryStore(histPath)
	if herr != nil {
		if h.err == "" {
			h.err = herr.Error()
		}
		hist, _ = hg.NewHistoryStore("")
	}
	h.hist = hist
	resPath := ""
	if dir := a.hgDir(); dir != "" {
		resPath = filepath.Join(dir, hgReservationsFile)
	}
	res, rerr := hg.NewReservationStore(resPath)
	if rerr != nil {
		if h.err == "" {
			h.err = rerr.Error()
		}
		res, _ = hg.NewReservationStore("")
	}
	h.res = res
	a.hg = h
	// Split view can load Discover before the main window checks cloud data.
	if api := a.hgAccount(); api == nil || !api.LoggedIn() {
		for _, ch := range hgDiscoverChannels {
			a.loadHGDiscoverCache(h, ch)
		}
		a.hgPrefetchDiscoverCovers(h, hgDiscoverChannels[0])
	}
	return h
}

// reconfigureHG applies updated Hongguo settings when the service is already
// initialized, leaving pure Douyin sessions untouched.
func (a *app) reconfigureHG() {
	if a.hg == nil {
		return
	}
	cfg := a.hgConfig()
	if a.hg.svc != nil {
		if err := a.hg.svc.Reconfigure(cfg); err != nil {
			a.hg.err = err.Error()
			a.toast = "红果配置应用失败：" + err.Error()
			return
		}
		a.hg.cfg = cfg
		a.hg.err = ""
		if api := a.hg.auth.api; api != nil {
			api.Reconfigure(cfg)
		}
		a.hg.initImages(a)
		a.hgRetryIfErrored()
		return
	}
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		a.hg.err = err.Error()
		a.toast = "红果配置应用失败：" + err.Error()
		return
	}
	a.hg.svc, a.hg.cfg, a.hg.err = svc, cfg, ""
	a.hgAccount()
	a.hg.initImages(a)
	a.hgRetryIfErrored()
}

// resetHGDevice resets the anonymous Hongguo device identity asynchronously.
func (a *app) resetHGDevice() {
	if a.hgResetBusy {
		return
	}
	h := a.ensureHG()
	if h.svc == nil {
		a.toast = "红果服务未就绪：" + h.err
		return
	}
	a.hgResetBusy = true
	svc := h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := svc.ResetDevice(ctx)
		cancel()
		a.post(func() {
			a.hgResetBusy = false
			if err != nil {
				a.toast = "重置匿名设备失败：" + err.Error()
				return
			}
			a.toast = "已重置红果匿名设备"
			a.hgRetryIfErrored()
		})
	}()
}

// hgSuspend checkpoints active Hongguo episode progress and releases media
// playback when leaving MyHongguo mode, while keeping hgPagePlayer on the stack
// so returning to MyHongguo resumes at the saved position.
func (a *app) hgSuspend() {
	if a.hg != nil {
		a.hgCloseAuthDialogs()
		a.hg.closeStackPrefetch()
		if a.hg.player != nil {
			hp := a.hg.player
			if hp.pl.vp != nil && !hp.finished {
				hp.resume = hp.currentPos()
			}
			a.hgCheckpoint(true)
			hp.releasePlayer()
			hp.closePrefetch()
		}
		a.hgFlushDeferredUploads(a.hg, a.hg.auth.gen)
		a.hg.img.clear()
	}
	a.dropPicture(modeHongguo)
}

// hgClose cleans up Hongguo resources on window close.
func (a *app) hgClose() {
	a.hgSuspend()
	if a.hg != nil {
		if a.hg.auth.histCancel != nil {
			a.hg.auth.histCancel()
		}
		a.hgFlushSyncUploads(hgCloseFlushTimeout)
		a.hg.discardStack()
		if a.hg.hist != nil {
			_ = a.hg.hist.Flush()
		}
	}
	a.hg = nil
}

func (a *app) biliDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) biliConfig() bili.Config {
	return bili.Config{
		ProfileDir: a.biliDir(),
		Direct:     true,
		// mygo draws Windows video into 8-bit BGRA (mf_windows.go), so an HDR
		// tier only tone-maps to a darker SDR picture than 4K; the web player
		// hides it on SDR screens too.
		SDROnly: runtime.GOOS == "windows",
	}
}

// ensureBili lazily creates the MyBili state and pure-Go Bilibili client on
// first entry into MyBili mode.
func (a *app) ensureBili() *biliApp {
	if a.bili != nil {
		return a.bili
	}
	cfg := a.biliConfig()
	b := newBiliApp(cfg)
	b.root = parseBiliStartPageRoot(a.biliStartPage)
	if a.biliSidebar.hidden[a.biliRootID(b.root)] {
		b.root = a.firstBiliRoot()
	}
	newSvc := a.newBiliService
	if newSvc == nil {
		newSvc = newDesktopBili
	}
	b.svc = newSvc(cfg)
	b.initImages(a)
	a.bili = b
	return b
}

// biliSuspend releases active Bilibili media playback when leaving MyBili mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) biliSuspend() {
	if a.bili != nil {
		a.bili.stopPreview()
		a.biliCloseLogin()
		a.bili.accountOpen = false
		a.bili.filterOpen = false
		a.bili.dlPickerOpen = false
		a.bili.cardMenuKey = ""
		if a.bili.mine != nil {
			a.bili.mine.favBatch.moveMenuOpen = false
		}
		if a.bili.player != nil {
			bp := a.bili.player
			if bp.pl.vp != nil && !bp.finished {
				bp.resume = bp.currentPos()
				a.biliReportProgress(bp, bp.resume, true)
			}
			if bp.paused {
				bp.resumePaused = true
			}
			bp.releasePlayer()
		}
		if a.bili.live != nil {
			a.bili.live.closeAll()
		}
		if !a.biliHasWindows() {
			a.bili.img.clear()
		}
	}
	a.dropPicture(modeBili)
	if a.mode == modeBili {
		a.pipVideo.hide()
		a.pipVideo.player = nil
	}
}

// biliClose cleans up Bilibili resources on window close.
func (a *app) biliClose() {
	if a.biliCDN.cancel != nil {
		a.biliCDN.cancel()
	}
	a.biliCloseAllWindows()
	a.biliSuspend()
	a.bili = nil
}

func (a *app) neteaseDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) neteaseConfig() netease.Config {
	return netease.Config{
		ProfileDir: a.neteaseDir(),
		Direct:     true,
	}
}

// ensureNetease lazily creates the NetEase Cloud Music state and pure-Go client
// on first entry into modeNetease.
func (a *app) ensureNetease() *neteaseApp {
	if a.netease != nil {
		return a.netease
	}
	cfg := a.neteaseConfig()
	n := newNeteaseApp(cfg, a.neteaseQuality)
	n.root = parseNeteaseStartPageRoot(a.neteaseStartPage)
	if n.player != nil {
		n.player.playMode = a.neteasePlayMode
		n.player.showTrans = !a.neteaseShowTransOff
	}
	newSvc := a.newNeteaseService
	if newSvc == nil {
		newSvc = func(c netease.Config) netease.Service {
			return netease.New(c)
		}
	}
	n.svc = newSvc(cfg)
	n.initImages(a)
	a.netease = n
	return n
}

// neteaseSuspend pauses active NetEase audio playback, closes auth dialogs,
// and releases decoded cover bitmaps when switching to another mode, preserving
// queue and current track position.
func (a *app) neteaseSuspend() {
	if a.netease == nil {
		return
	}
	a.neteaseCloseLogin()
	a.netease.accountOpen = false
	a.netease.queueOpen = false
	a.netease.qualityOpen = false
	a.netease.volumeOpen = false
	a.neteasePauseForSuspend()
	a.syncNowPlaying()
	if a.netease.img != nil {
		a.netease.img.clear()
	}
}

// neteaseClose releases all NetEase audio resources and cover bitmaps on window close.
func (a *app) neteaseClose() {
	if a.netease != nil {
		a.closeDeskLyric()
		a.neteaseCloseLogin()
		a.neteaseReleaseAudio()
		if a.netease.img != nil {
			a.netease.img.clear()
		}
		a.netease = nil
	}
}

// switchMode transitions cleanly between Douyin, Hongguo, and Bilibili,
// releasing active media from the outgoing mode and lazily initializing the
// target mode.
func (a *app) switchMode(next appMode) {
	returningToBili := next == modeBili && a.mode != modeBili
	a.changeMainMode(next, true)
	if returningToBili && a.biliMultiWindow() && !a.settingsSave.biliFocusMainOnReturn && a.bili != nil {
		if bw := a.bili.recentWindow(); bw != nil {
			focusBiliOSWindow(bw)
		}
	}
}

// Explicit navigation (browse, search, downloads) keeps the main window in front.
func (a *app) switchMainMode(next appMode) {
	a.changeMainMode(next, false)
}

func (a *app) changeMainMode(next appMode, returning bool) {
	a.brandMenuOpen = false
	if next == a.mode {
		if !returning {
			a.applyModeStage(modeMemory{})
		}
		return
	}
	if !a.isModeEnabled(next) {
		return
	}
	a.blurResume, a.blurPip = nil, false
	a.closeAISubSession()
	a.sheet, a.notes, a.dms = nil, nil, nil
	a.cancelSuggestions()
	a.shareOpen, a.moreOpen, a.qualityOpen, a.speedOpen, a.volumeOpen, a.subtitleOpen, a.dmSettingsOpen = false, false, false, false, false, false, false
	a.group.open = false
	a.picViewer.open = false
	if a.liveChat != nil {
		a.liveChat.gifts.open = false
	}
	a.rememberModeStage()

	out := a.mode
	if a.split.on && next == a.split.side { // 分屏: the side's mode comes here, this one goes beside it
		a.moveMainToSide(next)
		a.muted, a.split.sideMuted = a.split.sideMuted, a.muted // each pane's sound goes with what it plays
		a.volume, a.split.sideVolume, a.split.sideVolumeSet = a.sideVolume(), a.volume, true
	}
	if next == modeWeread && a.fqTTSBehind() {
		a.fqTTSStop() // it takes the reader
	}
	if out == modeFanqie && next != modeWeread {
		a.fqSuspendKeepTTS(a.fqTTSGoing())
	} else if !a.split.on || out != a.split.side {
		a.suspendMode(out)
	}
	if a.split.on { // the players changed panes: each surface places its own afresh, hiding none
		a.mainVideo.player, a.splitVideo.player = nil, nil
	}
	a.clearDanmakuCanvases()
	a.clearPictureClicks()
	a.videoClick.clear()

	a.split.prev = out
	a.mode = next
	a.muteAtStart()
	if a.win != nil {
		a.win.SetTitle(a.windowTitle())
	}
	a.resumeMainMode(next, returning)
	a.wrCameBack()
	if a.isShortVideo() && len(a.pages) > 0 {
		a.paused = a.cur().paused
		a.fill()
	}
	if a.fqTTSBehind() && a.fqTTSGoing() && a.bookYields() {
		a.fqTTSPause()
	}
	a.applyRate() // the decoders' speed follows the mode showing (#217)
	if a.split.on {
		a.applyVolume(a.volume, a.muted) // each player to the sound of the pane it is in now
		a.redrawerMode(next)
	}
	a.saveSettings()
	a.releaseIdleWebViews()
	a.scheduleHeapTrim()
	a.syncNowPlaying() // the media keys go to what the new mode plays (#786)
	a.redraw()
}

// releaseIdleWebViews destroys background WebViews that have no active eval,
// login modal, or pinned layout so hidden windows do not keep WebContent alive.
func (a *app) releaseIdleWebViews() {
	if a.web.warmIdle() && !a.commentsOnPage() {
		a.web.destroy()
	}
}

// scheduleHeapTrim coalesces an asynchronous FreeOSMemory pass after dropping
// an outgoing mode's bitmaps or hiding the window to the tray. Headless unit
// tests skip OS scavenging unless heapTrimFn is explicitly set.
func (a *app) scheduleHeapTrim() {
	fn := a.heapTrimFn
	if fn == nil {
		if a.win == nil {
			return
		}
		fn = debug.FreeOSMemory
	}
	if !a.heapTrimBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.heapTrimBusy.Store(false)
		fn()
	}()
}

// suspendMode lets m's players and streams go as it leaves the window,
// keeping where each got to for when it comes back.
func (a *app) suspendMode(m appMode) {
	switch m {
	case modeDouyin:
		wasLogin := a.loginOpen || a.web.layout || a.login.stop != nil
		if a.cancelLogin() {
			a.web.destroy()
		} else if wasLogin {
			a.web.touch()
		}
		a.dl.open = false
		a.dlConfirm = nil
		if len(a.pages) > 0 {
			a.cur().paused = a.paused
		}
		a.setPip(false)
		a.preload.close()
		a.clipPreload.close()
		a.closeLiveRoom()
		if a.held != nil {
			a.release(a.held)
		}
		for _, p := range a.pages {
			for _, s := range p.list {
				a.release(s)
			}
		}
		a.img.clear()
		a.photos.clear()
		a.mainVideo.hide()
		a.mainVideo.player = nil
	case modeHongguo:
		if m == a.mode { // 小窗 shows the main pane's episode, not the side's
			a.setPip(false)
		}
		a.hgSuspend()
	case modeBili:
		if m == a.mode {
			a.setPip(false)
		}
		a.biliSuspend()
	case modeNetease:
		a.neteaseSuspend()
	case modeFanqie:
		a.fqSuspend()
	case modeWeread:
		a.wrSuspend()
	}
}

// enterMode makes m ready to show: its service made once, what it shows
// loaded, its player opened again where it was left.
func (a *app) enterMode(m appMode) {
	switch m {
	case modeHongguo:
		a.ensureHG()
		a.hgEnsureActiveLoaded()
	case modeBili:
		a.ensureBili()
		a.biliEnsureActiveLoaded()
		if lp := a.bili.live; a.biliLivePlaying() && lp != nil && lp.pl.vp == nil && !lp.loading {
			a.biliLoadLiveStream(lp)
			a.biliConnectLiveWS(lp)
		}
	case modeNetease:
		a.ensureNetease()
		a.neteaseEnsureActiveLoaded()
	case modeFanqie:
		a.ensureFQ()
	case modeWeread:
		a.ensureWR()
	default:
		if err := a.ensureDouyin(); err != nil {
			a.toast = "抖音初始化失败：" + err.Error()
		}
		a.startDouyinServices()
	}
}

func brandBarLeftFor(goos string) float32 {
	if goos == "windows" {
		return 20
	}
	return contentLeft + 8
}

func brandBarLeft() float32 {
	return brandBarLeftFor(runtime.GOOS)
}

// windowButtonsInset is how far in from the left and right edges a strip
// along a player's top edge keeps, pad clear of the window's own buttons:
// macOS's traffic lights on the left, Windows' on the right. Only 网页全屏
// puts the player under them; full screen hides them, and TitleBar is zero.
func (a *app) windowButtonsInset(c *ui.Context, pad float32) (left, right float32) {
	if !a.theater {
		return pad, pad
	}
	bar := c.TitleBar()
	rightInset := bar.Right
	if a.splitHorizontal() {
		rightInset = 0
	}
	return bar.Left + pad, rightInset + pad
}

func (a *app) brandMenuLeft() float32 {
	return brandBarLeft()
}

// singleVisibleMode reports whether only one mode is left to switch to, so
// the brand menu would offer nothing but its actions (#523).
func (a *app) singleVisibleMode() bool {
	return len(a.visibleModes()) <= 1
}

// brandSwitcher renders the unified top-left brand pill button that opens the
// mode-switching popover menu. Using ui.ButtonBase ensures clicks are handled
// instead of being swallowed by a parent DragWindow region. With a single
// visible mode there is nothing to switch to: the brand shows as a plain label
// and the menu's actions sit beside it in the top bar instead (#523).
func (a *app) brandSwitcher(c *ui.Context) {
	if a.singleVisibleMode() {
		a.brandMenuOpen = false
		ui.Row(c.Key("brand-cluster")).Height(34).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("brand-label")).Height(34).Padding(0, 6, 0, 6).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Image(c, a.brandLogo()).Size(22, 22)
				ui.Text(c, tl(a.windowTitle())).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
			})
			a.brandActions(c)
		})
		return
	}
	b := ui.ButtonBase(c.Key("brand-switcher")).Row().Height(34).Padding(0, 10, 0, 6).Gap(7).Radius(10).
		AlignItems(ui.Center).FocusRing(false).Label(tl("切换模式"))
	switch {
	case a.brandMenuOpen:
		b.Background(pal.press).Border(1, pal.hairline)
	case b.Hovered():
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Image(c, a.brandLogo()).Size(22, 22)
		ui.Text(c, tl(a.windowTitle())).FontSize(16).FontWeight(700).TextColor(pal.text).SingleLine()
		ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(onOff(a.brandMenuOpen || b.Hovered(), pal.text, pal.muted))
	})
	if b.Clicked() {
		a.brandMenuOpen = !a.brandMenuOpen
	}
	a.backgroundBookBadge(c)
}

// brandMenu renders the floating glass mode-switcher popover and an outside
// click-catcher backdrop while a.brandMenuOpen is true.
func (a *app) brandMenu(c *ui.Context, x float32) {
	if !a.brandMenuOpen || a.singleVisibleMode() {
		a.brandMenuOpen = false
		return
	}
	ui.Box(c.Key("brand-menu-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(70).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				a.brandMenuOpen = false
				return true
			}
			return false
		})

	ui.Column(c.Key("brand-menu")).Absolute().Top(50).Left(x).Width(248).Padding(6).Gap(4).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow).ZIndex(75).Children(func() {
		for _, m := range a.visibleModes() {
			active := a.mode == m
			beside := a.split.on && m == a.split.side
			title := modeTitle(m)
			b := ui.ButtonBase(c.Key("mode:"+m.String())).Row().Padding(8, 10).Gap(10).Radius(10).
				AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + title)).Drag(modeDrag{mode: m})
			switch {
			case b.Hovered():
				b.Background(pal.hover)
			case active:
				b.Background(pal.press)
			}
			b.Children(func() {
				ui.Image(c, modeLogo(m)).Size(24, 24)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(title)).FontSize(13.5).FontWeight(onOff(active, 700, 600)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
					if beside {
						ui.Text(c, tl("在副栏播放 · 点这里换到主栏")).FontSize(11).TextColor(pal.muted).SingleLine()
					}
				})
				ui.Box(c).Size(14, 14).Center().Children(func() {
					if active {
						ui.Icon(c, iconCheck).Size(14, 14).TextColor(pal.accent)
					}
				})
			})
			if b.Clicked() {
				a.switchMode(m)
			}
			if b.Dragging() { // the menu and its backdrop go, for the drop targets under them
				a.brandMenuOpen = false
			}
		}

		a.brandMenuSplitActions(c)
		ui.Box(c.Key("mode-manage-sep")).Height(1).Margin(2, 6).Background(pal.hairline)
		disabledCount := len(a.disabledModeList())
		manageLabel := "管理功能模块"
		if disabledCount > 0 {
			manageLabel = "添加更多功能"
		}
		mb := ui.ButtonBase(c.Key("mode:manage-modules")).Row().Padding(8, 10).Gap(8).Radius(10).
			AlignItems(ui.Center).FocusRing(false).Label(tl(manageLabel))
		if mb.Hovered() {
			mb.Background(pal.hover)
		}
		mb.Children(func() {
			ui.Icon(c, onOff(disabledCount > 0, iconPlus, iconSettings)).Size(15, 15).
				TextColor(onOff(disabledCount > 0, pal.accent, pal.muted))
			ui.Text(c, tl(manageLabel)).FontSize(13).FontWeight(onOff(disabledCount > 0, 600, 500)).
				TextColor(onOff(disabledCount > 0, pal.accent, pal.muted)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if disabledCount > 0 {
				ui.Text(c, fmt.Sprintf("+%d", disabledCount)).FontSize(11.5).FontWeight(600).
					TextColor(pal.accent).SingleLine()
			}
		})
		if mb.Clicked() {
			a.brandMenuOpen = false
			a.openSettings(settingsChannels)
		}

		// 退出 Jvideo (#261): shares the same quit path as the tray's 退出.
		qb := ui.ButtonBase(c.Key("mode:quit")).Row().Padding(8, 10).Gap(8).Radius(10).
			AlignItems(ui.Center).FocusRing(false).Label(tl("退出 Jvideo"))
		if qb.Hovered() {
			qb.Background(pal.hover)
		}
		qb.Children(func() {
			ui.Icon(c, iconLogout).Size(15, 15).TextColor(pal.muted)
			ui.Text(c, tl("退出 Jvideo")).FontSize(13).FontWeight(500).
				TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		})
		if qb.Clicked() {
			a.brandMenuOpen = false
			a.quit()
		}
	})
}

// brandActions are the brand menu's own actions as compact top-bar buttons,
// for when a single visible mode leaves the menu nothing to switch (#523):
// 管理功能模块 (or 添加更多功能 while modules are off) and 退出 Jvideo, which
// asks first since it now sits one click away in the bar.
func (a *app) brandActions(c *ui.Context) {
	action := func(key string, icon *ui.SVG, title string, color ui.Color) bool {
		b := iconButton(c.Key(key), icon, 16, color, title)
		if width, _ := a.roomSize(c); width < 1100 {
			b.Size(32, 32)
		}
		return b.Shrink(0).Tooltip(tl(title)).Clicked()
	}
	manage, manageIcon, manageColor := "管理功能模块", iconSettings, pal.muted
	if len(a.disabledModeList()) > 0 {
		manage, manageIcon, manageColor = "添加更多功能", iconPlus, pal.accent
	}
	if action("brand-manage-modules", manageIcon, manage, manageColor) {
		a.openSettings(settingsChannels)
	}
	if action("brand-quit", iconLogout, "退出 Jvideo", pal.muted) {
		a.quitConfirmOpen = true
	}
}

// quitConfirmDialog asks before 退出 Jvideo from the single-mode top bar.
func (a *app) quitConfirmDialog(c *ui.Context) {
	if !a.quitConfirmOpen {
		return
	}
	width, _ := c.Size()
	ui.DialogBase(c.Key("quit-confirm"), &a.quitConfirmOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(min(360, max(240, width-32))).Radius(14).Padding(20).Gap(12).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("确定退出 Jvideo？"))
		ui.Text(c, tl("确定退出 Jvideo？")).FontSize(16).FontWeight(700).TextColor(pal.strong)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("cancel"), tl("取消")).Clicked() {
				a.quitConfirmOpen = false
			}
			if ui.Button(c.Key("confirm"), tl("退出")).Clicked() && a.quitConfirmOpen {
				a.quitConfirmOpen = false
				a.quit()
			}
		})
	})
}
