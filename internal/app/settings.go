package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/atomicfile"
	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/netease"
	"douyin/internal/settingsfile"
)

// settings are what the app keeps between launches: the choices of the
// settings dialog, and of the bar under the video that are the same ones
// (连播, the bullet comments, the definition, the volume). They live beside
// the login's cookies, and are saved as soon as one changes.
type settings settingsfile.Profile[extEnhance, fqTTSSettingsJSON, aisub.Config]

// Keep the upstream reader type unchanged while checking its on-disk shape.
var _ = settingsfile.Speech(fqTTSSettingsJSON{})

func (s settings) equal(other settings) bool {
	d1, d2 := true, true
	if s.HGDirect != nil {
		d1 = *s.HGDirect
	}
	if other.HGDirect != nil {
		d2 = *other.HGDirect
	}
	eqBoolPtr := func(a, b *bool, def bool) bool {
		va, vb := def, def
		if a != nil {
			va = *a
		}
		if b != nil {
			vb = *b
		}
		return va == vb
	}
	eqAISub := func(a, b *aisub.Config) bool {
		var va, vb aisub.Config
		if a != nil {
			va = a.Normalized()
		}
		if b != nil {
			vb = b.Normalized()
		}
		return va == vb
	}
	return s.AutoNext == other.AutoNext &&
		s.ReverseNext == other.ReverseNext &&
		s.FollowLatest == other.FollowLatest &&
		s.SearchVideos == other.SearchVideos &&
		maps.Equal(s.IsolatedSearch, other.IsolatedSearch) &&
		s.SkipLive == other.SkipLive &&
		s.SkipAds == other.SkipAds &&
		s.AppFeed == other.AppFeed && s.AppFeedLogin == other.AppFeedLogin &&
		dyFilter(s.DouyinFilter).equal(dyFilter(other.DouyinFilter)) &&
		s.HideDouyinHot == other.HideDouyinHot &&
		s.QuietLikes == other.QuietLikes &&
		s.AutoHideHUD == other.AutoHideHUD &&
		s.RevealOnSwitch == other.RevealOnSwitch &&
		s.LiveChatHidden == other.LiveChatHidden &&
		s.WorksStepOff == other.WorksStepOff &&
		s.TurnToastsOff == other.TurnToastsOff &&
		s.KeepIdleCaption == other.KeepIdleCaption &&
		s.LoudnessNorm == other.LoudnessNorm &&
		s.Danmaku == other.Danmaku &&
		maps.Equal(s.DanmakuByMode, other.DanmakuByMode) &&
		s.DanmakuSpeed == other.DanmakuSpeed &&
		s.DanmakuSize == other.DanmakuSize &&
		s.DanmakuWeight == other.DanmakuWeight &&
		s.DanmakuStroke == other.DanmakuStroke &&
		s.DanmakuOpacity == other.DanmakuOpacity &&
		s.DanmakuArea == other.DanmakuArea &&
		s.DanmakuOffSubs == other.DanmakuOffSubs &&
		eqBoolPtr(s.DanmakuMerge, other.DanmakuMerge, true) &&
		s.DanmakuMergeText == other.DanmakuMergeText &&
		s.DanmakuOverBars == other.DanmakuOverBars &&
		s.DanmakuHoverHold == other.DanmakuHoverHold &&
		slices.Equal(s.DanmakuBlock, other.DanmakuBlock) &&
		s.Quality == other.Quality &&
		s.LiveQuality == other.LiveQuality &&
		s.Volume == other.Volume &&
		s.PlaybackSpeed == other.PlaybackSpeed &&
		s.DouyinDoubleClick == other.DouyinDoubleClick &&
		maps.Equal(s.ModeSpeeds, other.ModeSpeeds) &&
		s.WheelVolumeStepPct == other.WheelVolumeStepPct &&
		s.VolumeStepPercent == other.VolumeStepPercent &&
		s.SpeedStep == other.SpeedStep &&
		s.DouyinDefaultSpeed == other.DouyinDefaultSpeed &&
		s.BiliDefaultSpeed == other.BiliDefaultSpeed &&
		normalizeBoostRate(s.BoostRate) == normalizeBoostRate(other.BoostRate) &&
		s.Muted == other.Muted &&
		eqBoolPtr(s.StartMute, other.StartMute, true) &&
		eqBoolPtr(s.AutoCheckUpdate, other.AutoCheckUpdate, true) &&
		s.LastSeenVersion == other.LastSeenVersion &&
		s.Theme == other.Theme &&
		s.StartPage == other.StartPage &&
		s.DownloadDir == other.DownloadDir &&
		s.WebCacheClearNext == other.WebCacheClearNext &&
		eqBoolPtr(s.DownloadConfirm, other.DownloadConfirm, true) &&
		s.DownloadCover == other.DownloadCover &&
		s.DownloadDanmakuSub == other.DownloadDanmakuSub &&
		s.SubtitleSidebar == other.SubtitleSidebar && s.DownloadWithSubtitles == other.DownloadWithSubtitles && s.AISubAutoCache == other.AISubAutoCache &&
		s.DownloadDanmakuFormat == other.DownloadDanmakuFormat &&
		s.Mode == other.Mode &&
		slices.Equal(normalizeModeStrings(s.EnabledModes), normalizeModeStrings(other.EnabledModes)) &&
		slices.Equal(s.ModeOrder, other.ModeOrder) &&
		slices.Equal(s.HiddenModes, other.HiddenModes) &&
		slices.Equal(s.DockOrder, other.DockOrder) &&
		slices.Equal(s.HiddenDock, other.HiddenDock) &&
		slices.Equal(s.HiddenDouyinPickTabs, other.HiddenDouyinPickTabs) &&
		s.PickLayout == other.PickLayout && s.FeedView == other.FeedView && s.FeedCardRatio == other.FeedCardRatio &&
		slices.Equal(s.BiliDockOrder, other.BiliDockOrder) &&
		slices.Equal(s.HiddenBiliDock, other.HiddenBiliDock) &&
		s.EdgeDockOff == other.EdgeDockOff &&
		s.ExtPlayer == other.ExtPlayer &&
		s.ExtPlayerPath == other.ExtPlayerPath &&
		s.ExtPlayerArgs == other.ExtPlayerArgs &&
		normalizeExtEnhance(s.ExtEnhance) == normalizeExtEnhance(other.ExtEnhance) &&
		s.HGStartPage == other.HGStartPage &&
		eqBoolPtr(s.HGAutoNext, other.HGAutoNext, true) &&
		normalizeHGWheelAction(s.HGWheelAction) == normalizeHGWheelAction(other.HGWheelAction) &&
		eqBoolPtr(s.HGNextSeason, other.HGNextSeason, true) &&
		s.HGQuality == other.HGQuality &&
		s.BiliStartPage == other.BiliStartPage &&
		eqBoolPtr(s.BiliAutoPip, other.BiliAutoPip, true) &&
		eqBoolPtr(s.BiliAutoNext, other.BiliAutoNext, true) &&
		s.BiliQuality == other.BiliQuality &&
		s.BiliAudioQuality == other.BiliAudioQuality &&
		s.BiliGridDensity == other.BiliGridDensity &&
		s.BiliDynamicGridDensity == other.BiliDynamicGridDensity &&
		s.BiliWatchLayout == other.BiliWatchLayout &&
		s.BiliImmersivePanel == other.BiliImmersivePanel &&
		normalizeBiliWindowMode(s.BiliWindowMode) == normalizeBiliWindowMode(other.BiliWindowMode) &&
		s.BiliFocusMainOnReturn == other.BiliFocusMainOnReturn &&
		s.BiliNoHoverPreview == other.BiliNoHoverPreview &&
		s.BiliWatchLaterReverse == other.BiliWatchLaterReverse &&
		s.BiliWatchLaterDrop == other.BiliWatchLaterDrop &&
		s.BiliWindowSize == other.BiliWindowSize &&
		s.BiliRightClick == other.BiliRightClick &&
		s.BiliRightDouble == other.BiliRightDouble &&
		s.BiliDrawerWidth == other.BiliDrawerWidth &&
		s.BiliSponsor == other.BiliSponsor &&
		s.BiliSponsorServer == other.BiliSponsorServer &&
		maps.Equal(s.BiliSponsorPolicy, other.BiliSponsorPolicy) &&
		s.NeteaseStartPage == other.NeteaseStartPage &&
		s.NeteaseQuality == other.NeteaseQuality &&
		s.NeteasePlayMode == other.NeteasePlayMode &&
		eqBoolPtr(s.NeteaseShowTrans, other.NeteaseShowTrans, true) &&
		s.NeteaseDeskLyricSize == other.NeteaseDeskLyricSize &&
		fqSettingsEqual(s, other) &&
		d1 == d2 &&
		s.HGSignerURL == other.HGSignerURL &&
		s.HGSignerToken == other.HGSignerToken &&
		s.HGNewKind == other.HGNewKind &&
		s.HGRankContent == other.HGRankContent &&
		s.HGSourceReader == other.HGSourceReader &&
		(s.HGOneEngine == nil) == (other.HGOneEngine == nil) && eqBoolPtr(s.HGOneEngine, other.HGOneEngine, false) &&
		s.HGDenseGrid == other.HGDenseGrid &&
		s.HGTrackWaterfall == other.HGTrackWaterfall &&
		s.SubtitleSize == other.SubtitleSize &&
		eqAISub(s.AISub, other.AISub) &&
		s.AISubAuto == other.AISubAuto &&
		s.Lang == other.Lang &&
		s.SeeThrough == other.SeeThrough &&
		s.SeeThroughUnpinned == other.SeeThroughUnpinned &&
		s.PipShape == other.PipShape &&
		s.CloseAction == other.CloseAction &&
		s.CloseToTray == other.CloseToTray &&
		s.MinimizeToTray == other.MinimizeToTray &&
		s.AlwaysShowTray == other.AlwaysShowTray &&
		s.TrayKeepsPlaying == other.TrayKeepsPlaying &&
		s.CommentsWidth == other.CommentsWidth &&
		s.CommentsBelow == other.CommentsBelow &&
		s.CommentsHeight == other.CommentsHeight &&
		s.BlurAction == other.BlurAction &&
		s.HideMusic == other.HideMusic &&
		s.ExtLocalDefault == other.ExtLocalDefault &&
		normalizeSearchRetentionDays(s.SearchRetentionDays) == normalizeSearchRetentionDays(other.SearchRetentionDays) &&
		s.HideDouyinGuess == other.HideDouyinGuess &&
		normalizeVolumeMax(s.VolumeMax) == normalizeVolumeMax(other.VolumeMax) &&
		s.VolumeBoost == other.VolumeBoost &&
		s.StageClockTZ == other.StageClockTZ &&
		s.StageClockHideYear == other.StageClockHideYear &&
		s.StageClockDate == other.StageClockDate &&
		s.StageClockSeconds == other.StageClockSeconds &&
		s.StageClockFixed == other.StageClockFixed &&
		s.StageClockLeft == other.StageClockLeft &&
		s.StageClock == other.StageClock &&
		s.KeyHintKey == other.KeyHintKey &&
		s.KeyHintsOff == other.KeyHintsOff &&
		s.WheelZoomMax == other.WheelZoomMax &&
		s.WheelZoomMin == other.WheelZoomMin &&
		s.WheelZoomStep == other.WheelZoomStep &&
		s.WheelZoom == other.WheelZoom &&
		s.BiliWheelVolumeOff == other.BiliWheelVolumeOff &&
		s.MiddleClickAction == other.MiddleClickAction &&
		s.RightClickAction == other.RightClickAction &&
		s.StageWheel == other.StageWheel &&
		s.BiliPauseOnSwitch == other.BiliPauseOnSwitch &&
		s.LiveVolume == other.LiveVolume &&
		s.LiveOwnVolume == other.LiveOwnVolume &&
		s.StartupVolumePct == other.StartupVolumePct &&
		s.BlurKeepLive == other.BlurKeepLive &&
		slices.Equal(s.MutedVideos, other.MutedVideos) &&
		s.BookOverlap == other.BookOverlap &&
		s.ClearScreen == other.ClearScreen &&
		s.ClearDanmaku == other.ClearDanmaku &&
		s.DockLabels == other.DockLabels &&
		s.DockAway == other.DockAway &&
		s.DockAwayMode == other.DockAwayMode &&
		s.SoftwareRender == other.SoftwareRender &&
		s.FullScreenMaximized == other.FullScreenMaximized &&
		s.UIScale == other.UIScale &&
		strings.TrimSpace(s.UIFont) == strings.TrimSpace(other.UIFont) &&
		maps.Equal(s.KeyBindings, other.KeyBindings) &&
		s.DMNotifications == other.DMNotifications &&
		maps.EqualFunc(s.HiddenDMs, other.HiddenDMs, maps.Equal[map[string]int64, map[string]int64]) &&
		s.BossKey == other.BossKey
}

// defaultSettings are a first launch's. HGDirect stays nil so unmarshaling
// cannot mutate a shared pointer and absent values default to true.
var defaultSettings = settings{Danmaku: true, Volume: 1, PlaybackSpeed: 1}

// negated flips each value: the app keeps each mode's 弹 as hidden, the file
// as shown, as danmaku is.
func negated(m map[string]bool) map[string]bool {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = !v
	}
	return out
}

// settingsFile is where they are kept; "" without a configuration
// directory, as in a test.
func settingsFile() string {
	if dir := portableConfigRoot(); dir != "" { // 便携数据模式 (#479)
		return filepath.Join(dir, "Jvideo", "settings.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Jvideo", "settings.json")
}

// settingsIODelay is the retry backoff for transient file read/rename locks
// (e.g. antivirus or installer scanners right after an upgrade, #504). Tests
// may lower it to keep retry tests instantaneous.
var settingsIODelay = 25 * time.Millisecond

func settingsBackupPath(path string) string {
	if path == "" {
		return ""
	}
	return path + ".bak"
}

func isValidSettingsJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return settingsfile.Valid(trimmed)
}

// parseSettingsJSON fills dst from raw over the defaults, leaving dst alone
// when raw is not a settings object.
func parseSettingsJSON(raw []byte, dst *settings) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	parsed := defaultSettings
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return false
	}
	*dst = parsed
	return true
}

func readFileWithRetry(path string) ([]byte, error) {
	const maxAttempts = 5
	var (
		b   []byte
		err error
	)
	for attempt := range maxAttempts {
		b, err = os.ReadFile(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return b, err
		}
		if attempt < maxAttempts-1 && settingsIODelay > 0 {
			time.Sleep(settingsIODelay * time.Duration(attempt+1))
		}
	}
	return b, err
}

// writeFileAtomicSynced writes data to path through a synced temporary file
// in the same owner-only directory, then renames it into place.
func writeFileAtomicSynced(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmp, perm)
	if err := atomicfile.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func quarantineCorruptSettings(file string, raw []byte) {
	if file == "" || len(raw) == 0 {
		return
	}
	dst := fmt.Sprintf("%s.corrupt-%s", file, time.Now().Format("20060102-150405"))
	if err := writeFileAtomicSynced(dst, raw, 0o600); err != nil {
		log.Printf("settings: quarantine corrupt %s failed: %v", file, err)
	}
}

// loadSettings reads the settings, the defaults for what is not there, and
// puts them in place. When settings.json is transiently locked, truncated, or
// missing after an upgrade, it retries and recovers from settings.json.bak,
// and refuses to clobber an unreadable existing file with defaults (#504).
func (a *app) loadSettings(file string) {
	s := defaultSettings
	settingsExisted := false
	a.settingsLoadBlocked = ""
	if file != "" {
		bakPath := settingsBackupPath(file)
		tryLoadBackup := func() ([]byte, bool) {
			bakBytes, bErr := readFileWithRetry(bakPath)
			if bErr != nil || !parseSettingsJSON(bakBytes, &s) {
				return nil, false
			}
			return bakBytes, true
		}
		b, err := readFileWithRetry(file)
		switch {
		case err == nil:
			settingsExisted = true
			if parseSettingsJSON(b, &s) {
				if bakBytes, bErr := os.ReadFile(bakPath); bErr != nil || !isValidSettingsJSONObject(bakBytes) {
					_ = writeFileAtomicSynced(bakPath, b, 0o600)
				}
			} else {
				quarantineCorruptSettings(file, b)
				if bakBytes, ok := tryLoadBackup(); ok {
					log.Printf("settings: %s is corrupt; recovered from backup %s", file, bakPath)
					_ = writeFileAtomicSynced(file, bakBytes, 0o600)
				} else {
					log.Printf("settings: %s is corrupt and no valid backup exists; using defaults", file)
				}
			}
		case errors.Is(err, os.ErrNotExist):
			if bakBytes, ok := tryLoadBackup(); ok {
				settingsExisted = true
				log.Printf("settings: %s missing; recovered from backup %s", file, bakPath)
				_ = writeFileAtomicSynced(file, bakBytes, 0o600)
			}
		default:
			settingsExisted = true
			if _, ok := tryLoadBackup(); ok {
				log.Printf("settings: read %s failed (%v); recovered from backup %s", file, err, bakPath)
			} else {
				a.toast = "设置没读出来：" + err.Error()
				log.Printf("settings: read %s failed (%v); preserving existing file on disk", file, err)
				a.settingsLoadBlocked = file
			}
		}
	}
	setUILang(s.Lang)
	hgDirect := true
	if s.HGDirect != nil {
		hgDirect = *s.HGDirect
	}
	autoCheckUpdate := true
	if s.AutoCheckUpdate != nil {
		autoCheckUpdate = *s.AutoCheckUpdate
	}
	a.setLiveChatHidden(s.LiveChatHidden)
	a.worksStepOff = s.WorksStepOff
	a.turnToastsOff = s.TurnToastsOff
	a.autoNext, a.autoHideHUD, a.revealOnSwitch, a.keepIdleCaption, a.dmOff, a.quality, a.liveQuality, a.upd.auto = s.AutoNext, s.AutoHideHUD, s.RevealOnSwitch, s.KeepIdleCaption, !s.Danmaku, s.Quality, s.LiveQuality, autoCheckUpdate
	a.reverseNext, a.followLatest, a.searchVideos = s.ReverseNext, s.FollowLatest, s.SearchVideos
	a.isolatedSearch = maps.Clone(s.IsolatedSearch)
	a.dmOffBy = negated(s.DanmakuByMode)
	if a.follow != nil && a.follow.restart != nil && len(a.follow.list) == 0 && !a.follow.fetching {
		a.follow.next = a.follow.restart()
	}
	a.upd.lastSeenVersion = strings.TrimSpace(s.LastSeenVersion)
	a.setSkipLive(s.SkipLive)
	a.dyf.rules = dyFilter(s.DouyinFilter).normalized()
	a.setSkipAds(s.SkipAds)
	a.setAppFeed(s.AppFeed)
	a.setAppFeedLogin(s.AppFeedLogin)
	a.hideDouyinHot = s.HideDouyinHot
	a.quietLikes = s.QuietLikes
	a.setDanmakuStyle(danmakuStyle{
		Speed:   s.DanmakuSpeed,
		Size:    s.DanmakuSize,
		Weight:  s.DanmakuWeight,
		Stroke:  s.DanmakuStroke,
		Opacity: s.DanmakuOpacity,
		Area:    s.DanmakuArea,
		OffSubs: s.DanmakuOffSubs,
	})
	a.dmMergeOff = s.DanmakuMerge != nil && !*s.DanmakuMerge
	a.dmMergeText = s.DanmakuMergeText
	a.dmOverBars = s.DanmakuOverBars
	a.dmHoverHold = s.DanmakuHoverHold
	a.setDanmakuBlock(s.DanmakuBlock)
	a.theme = s.Theme
	a.startPage = parseStartPage(s.StartPage)
	a.downloadDir = strings.TrimSpace(s.DownloadDir)
	a.webCache.clearNext = s.WebCacheClearNext
	a.downloadConfirmOff = s.DownloadConfirm != nil && !*s.DownloadConfirm
	a.dl.saveCover = s.DownloadCover
	a.dl.saveDanmakuSub = s.DownloadDanmakuSub
	a.subPanel.sidebar, a.subPanel.dlSubs, a.subPanel.aiCache = s.SubtitleSidebar, s.DownloadWithSubtitles, s.AISubAutoCache
	switch {
	case strings.TrimSpace(s.DownloadDanmakuFormat) != "":
		a.dl.danmakuFormat = normalizeDanmakuFormat(s.DownloadDanmakuFormat)
	case settingsExisted: // kept before #473's ASS: go on saving .xml alone
		a.dl.danmakuFormat = danmakuFormatXML
	default:
		a.dl.danmakuFormat = danmakuFormatBoth
	}
	a.enabledModes = parseEnabledModes(s.EnabledModes)
	a.modes, a.dockOff = parseModeLayout(s.ModeOrder, s.HiddenModes), s.EdgeDockOff
	a.dyDock = parseDyDockLayout(s.DockOrder, s.HiddenDock)
	a.setHiddenPickTabs(s.HiddenDouyinPickTabs)
	a.setPickLayout(pickLayout(s.PickLayout))
	a.setFeedCardRatio(s.FeedCardRatio)
	if s.FeedView != a.saved.FeedView { // read anew, as a restored backup is: the view it had before stays otherwise
		a.setFeedGrid(s.FeedView == "grid")
	}
	a.biliSidebar = biliDockCatalog.parse(s.BiliDockOrder, s.HiddenBiliDock)
	a.ext.id, a.ext.path, a.ext.args = s.ExtPlayer, s.ExtPlayerPath, s.ExtPlayerArgs
	a.ext.enhance = normalizeExtEnhance(s.ExtEnhance)
	a.mode = parseAppMode(s.Mode)
	if !a.isModeEnabled(a.mode) {
		a.mode = a.firstEnabledMode()
	}
	a.hgStartPage = parseHGStartPage(s.HGStartPage)
	a.hgAutoNextOff = s.HGAutoNext != nil && !*s.HGAutoNext
	a.hgWheelEpisode = normalizeHGWheelAction(s.HGWheelAction) == "episode"
	a.hgNextSeasonOff = s.HGNextSeason != nil && !*s.HGNextSeason
	a.hgQuality = parseHGQuality(s.HGQuality)
	a.biliStartPage = parseBiliStartPage(s.BiliStartPage)
	a.biliAutoPipOff = s.BiliAutoPip != nil && !*s.BiliAutoPip
	a.biliAutoNextOff = s.BiliAutoNext != nil && !*s.BiliAutoNext
	a.biliQuality = parseBiliQuality(s.BiliQuality)
	a.biliAudioQuality = bili.NormalizeAudioTier(s.BiliAudioQuality)
	a.biliGridDensity = normalizeBiliGridDensity(s.BiliGridDensity)
	a.biliDynamicGridDensity = normalizeBiliDynamicGridDensity(s.BiliDynamicGridDensity)
	a.biliWatchLayout = normalizeBiliWatchLayout(s.BiliWatchLayout)
	a.biliImmersivePanel = onOff(s.BiliImmersivePanel == "open" || s.BiliImmersivePanel == "closed", s.BiliImmersivePanel, "")
	a.settingsSave.biliWindowMode = normalizeBiliWindowMode(s.BiliWindowMode)
	a.settingsSave.biliFocusMainOnReturn = s.BiliFocusMainOnReturn
	a.settingsSave.biliNoHoverPreview = s.BiliNoHoverPreview
	a.settingsSave.biliWatchLaterReverse = s.BiliWatchLaterReverse
	a.settingsSave.biliWatchLaterDrop = s.BiliWatchLaterDrop
	a.settingsSave.biliWindowSize = s.BiliWindowSize
	a.biliRight = [2]biliRightAction{parseBiliRightAction(s.BiliRightClick), parseBiliRightAction(s.BiliRightDouble)}
	a.biliDrawerW = max(0, s.BiliDrawerWidth)
	a.sponsor.on, a.sponsor.server, a.sponsor.policy = s.BiliSponsor, s.BiliSponsorServer, loadSponsorPolicy(s.BiliSponsorPolicy)
	a.neteaseStartPage = parseNeteaseStartPage(s.NeteaseStartPage)
	a.neteaseQuality = netease.ParseQuality(s.NeteaseQuality)
	a.neteasePlayMode = parseNeteasePlayMode(s.NeteasePlayMode)
	a.neteaseDeskLyricSize = s.NeteaseDeskLyricSize
	a.neteaseShowTransOff = s.NeteaseShowTrans != nil && !*s.NeteaseShowTrans
	a.fqLoadSettings(s)
	a.hgDirect = hgDirect
	a.hgSignerURL = strings.TrimSpace(s.HGSignerURL)
	a.hgSignerToken = strings.TrimSpace(s.HGSignerToken)
	a.hgSourceReader = s.HGSourceReader
	a.hgOneEngineSet = s.HGOneEngine
	a.hgDenseGrid = s.HGDenseGrid
	if s.HGNewKind < 0 || s.HGNewKind > int(hgNewKindComic) {
		s.HGNewKind = 0
	}
	// Content IDs accepted by the Hongguo SDK's ShortRankQuery.
	switch s.HGRankContent {
	case "all", "human", "comic_series_rank", "ai_playlet", "series_album":
	default:
		s.HGRankContent = ""
	}
	a.settingsSave.hgNewKind = hgNewKindFilter(s.HGNewKind)
	a.settingsSave.hgRankContent = s.HGRankContent
	a.settingsSave.hgTrackWaterfall = s.HGTrackWaterfall
	if a.hg != nil {
		a.hg.trackWaterfall = s.HGTrackWaterfall
	}
	a.applyThemeSource()
	a.loudnessNorm = s.LoudnessNorm
	loudnessNormNow.Store(a.loudnessNorm)
	a.startMuteOff = s.StartMute != nil && !*s.StartMute
	if a.startupVolPct = max(0, min(100, s.StartupVolumePct)); a.startupVolPct > 0 && a.settingsFile == "" { // a launch, not a backup read back
		s.Volume = float64(a.startupVolPct) / 100
		s.LiveVolume = s.Volume
	}
	a.volumeBoost, a.volumeMaxPct = s.VolumeBoost, normalizeVolumeMax(s.VolumeMax)
	a.liveVolumeOn = false
	a.applyVolume(s.Volume, s.Muted)
	for i := range modeCount {
		m := appMode(i)
		sp := s.ModeSpeeds[m.String()] // 0, read as 1x, for one left out
		if s.ModeSpeeds == nil {       // kept before #217: one speed for all
			sp = s.PlaybackSpeed
		}
		a.speeds[m] = clampSpeed(sp)
	}
	a.defaultSpeeds = [modeCount]float64{}
	a.douyinDoubleClick = dyDoubleClick(s.DouyinDoubleClick)
	if a.douyinDoubleClick < doubleLike || a.douyinDoubleClick > doubleLocalBookmark {
		a.douyinDoubleClick = doubleLike
	}
	if s.DouyinDefaultSpeed > 0 && !math.IsNaN(s.DouyinDefaultSpeed) && !math.IsInf(s.DouyinDefaultSpeed, 0) {
		a.defaultSpeeds[modeDouyin] = clampSpeed(s.DouyinDefaultSpeed)
		a.speeds[modeDouyin] = a.defaultSpeeds[modeDouyin]
	}
	if s.BiliDefaultSpeed > 0 && !math.IsNaN(s.BiliDefaultSpeed) && !math.IsInf(s.BiliDefaultSpeed, 0) {
		a.defaultSpeeds[modeBili] = clampSpeed(s.BiliDefaultSpeed)
		a.speeds[modeBili] = a.defaultSpeeds[modeBili]
	}
	a.boostRate = normalizeBoostRate(s.BoostRate)
	a.applyRate()
	a.volumeStepPct = s.VolumeStepPercent
	a.wheelStepPct = s.WheelVolumeStepPct
	a.speedStep = s.SpeedStep
	a.setKeyBindings(resolveKeys(s.KeyBindings))
	a.hiddenDMs = s.HiddenDMs
	a.dmPrefs = dmNotificationSettings(s.DMNotifications)
	a.dmPrefs.normalize()
	a.bossKey = parseBossKey(s.BossKey)
	a.subSize = s.SubtitleSize
	if s.AISub != nil {
		a.aiSub.cfg = s.AISub.Normalized()
	} else {
		a.aiSub.cfg = aisub.Config{}
	}
	a.setAISubAuto(s.AISubAuto)
	a.seeThrough = min(maxSeeThrough, max(0, s.SeeThrough))
	a.seeThroughUnpinned = s.SeeThroughUnpinned
	a.syncAlwaysOnTop() // sync already-open windows on restoreSettings (#485)
	if slices.ContainsFunc(pipShapes, func(p struct{ value, label string }) bool { return p.value == s.PipShape }) {
		a.pipShape = s.PipShape
	}
	switch {
	case strings.TrimSpace(s.CloseAction) != "":
		a.setCloseAction(parseCloseAction(s.CloseAction))
	case s.CloseToTray:
		a.setCloseAction(closeActionTray)
	default:
		a.setCloseAction(closeActionAsk)
	}
	a.minimizeToTray, a.trayKeepsPlaying = s.MinimizeToTray, s.TrayKeepsPlaying
	// Sync tray lifecycle on settings load/restore (#503): turning 常驻 off
	// tears down a resident tray icon (or drops it on show if in tray), while
	// leaving it off preserves the legacy tray-stays-until-quit behavior.
	if s.AlwaysShowTray {
		a.setAlwaysShowTray(true)
	} else if a.alwaysShowTray {
		a.setAlwaysShowTray(false)
	} else {
		a.syncTray() // before the window, Run calls it again
	}
	a.commentsW = max(0, s.CommentsWidth)
	a.commentsBelow = s.CommentsBelow
	a.commentsH = max(0, s.CommentsHeight)
	a.bookOverlap = s.BookOverlap
	a.ext.localDefault = s.ExtLocalDefault
	a.setSearchRetentionDays(s.SearchRetentionDays)
	a.hideGuess = s.HideDouyinGuess
	a.stageClockTZ = parseStageClockTZ(s.StageClockTZ)
	a.stageClockHideYear = s.StageClockHideYear
	a.stageClockDate = s.StageClockDate
	a.stageClockSeconds = s.StageClockSeconds
	a.stageClockFixed = s.StageClockFixed
	a.stageClockLeft = s.StageClockLeft
	a.stageClock = parseStageClock(s.StageClock)
	a.keyHintTrigger = parseKeyHintTrigger(s.KeyHintKey)
	a.keyHintsOff = s.KeyHintsOff
	a.wheelZoomMax = s.WheelZoomMax
	a.wheelZoomMin = s.WheelZoomMin
	a.wheelZoomStep = s.WheelZoomStep
	a.wheelZoom = s.WheelZoom
	a.biliWheelVolumeOff = s.BiliWheelVolumeOff
	a.middleClick = parsePictureAction(s.MiddleClickAction)
	a.rightClick = parsePictureAction(s.RightClickAction)
	a.stageWheel = parseStageWheel(s.StageWheel)
	a.biliPauseOnSwitch = s.BiliPauseOnSwitch
	a.liveVolume = s.LiveVolume
	a.liveOwnVolume = s.LiveOwnVolume
	a.blurKeepLive = s.BlurKeepLive
	a.videoMutes.load(s.MutedVideos)
	if slices.ContainsFunc(blurActions, func(b struct{ value, label string }) bool { return b.value == s.BlurAction }) {
		a.blurAction = s.BlurAction
	}
	a.hideMusic = s.HideMusic
	a.setClear(s.ClearScreen)
	a.clearDanmaku = s.ClearDanmaku
	a.dockLabels = s.DockLabels
	a.dockAwayMode = dockAwayMode(normalizeDockAwayMode(s.DockAwayMode, s.DockAway))
	a.softwareRender = s.SoftwareRender
	a.fullScreenMaximized = s.FullScreenMaximized
	if validUIScale(s.UIScale) {
		a.uiScale = s.UIScale
	}
	a.setUIFont(s.UIFont)
	a.backup.dav = loadWebDAV(webdavFile(file))
	a.backup.saved = a.backup.dav
	a.settingsFile, a.saved = file, a.current()
	if a.win != nil {
		a.syncDMWatch()
	}
	a.maybeOpenWhatsNew(settingsExisted)
}

// current is the settings as they are now.
func (a *app) current() settings {
	playbackSpeed := a.playSpeed()
	if def := a.defaultSpeedOf(a.mode); def > 0 {
		playbackSpeed = def
	}
	hgDirect := a.hgDirect
	dm := a.danmakuStyle()
	boolFalse := func(off bool) *bool {
		if !off {
			return nil
		}
		f := false
		return &f
	}
	autoCheckUpdate := boolFalse(!a.upd.auto)
	dmMerge := boolFalse(a.dmMergeOff)
	bossKey := ""
	if a.bossKey.key != 0 {
		bossKey = a.bossKey.String()
	}
	var aiSubCfg *aisub.Config
	if norm := a.aiSub.cfg.Normalized(); !norm.IsZero() {
		aiSubCfg = &norm
	}
	modeOrder, hiddenModes := a.modes.names()
	dockOrder, hiddenDock := a.dyDock.names()
	biliOrder, hiddenBili := a.biliSidebar.names()
	dynamicDensity := normalizeBiliDynamicGridDensity(a.biliDynamicGridDensity)
	s := settings{
		AutoNext:               a.autoNext,
		ReverseNext:            a.reverseNext,
		FollowLatest:           a.followLatest,
		SearchVideos:           a.searchVideos,
		IsolatedSearch:         maps.Clone(a.isolatedSearch),
		SkipLive:               a.skipLive,
		SkipAds:                a.skipAds,
		AppFeed:                a.appFeedOn,
		AppFeedLogin:           a.appFeedLogin,
		DouyinFilter:           settingsfile.DouyinFilter(a.dyf.rules),
		HideDouyinHot:          a.hideDouyinHot,
		QuietLikes:             a.quietLikes,
		AutoHideHUD:            a.autoHideHUD,
		RevealOnSwitch:         a.revealOnSwitch,
		LiveChatHidden:         a.liveChatHidden,
		WorksStepOff:           a.worksStepOff,
		TurnToastsOff:          a.turnToastsOff,
		KeepIdleCaption:        a.keepIdleCaption,
		LoudnessNorm:           a.loudnessNorm,
		Danmaku:                !a.dmOff,
		DanmakuByMode:          negated(a.dmOffBy),
		DanmakuSpeed:           dm.Speed,
		DanmakuSize:            dm.Size,
		DanmakuWeight:          dm.Weight,
		DanmakuStroke:          dm.Stroke,
		DanmakuOpacity:         dm.Opacity,
		DanmakuArea:            dm.Area,
		DanmakuOffSubs:         dm.OffSubs,
		DanmakuMerge:           dmMerge,
		DanmakuMergeText:       a.dmMergeText,
		DanmakuOverBars:        a.dmOverBars,
		DanmakuHoverHold:       a.dmHoverHold,
		DanmakuBlock:           a.dmBlock,
		Quality:                a.quality,
		LiveQuality:            a.liveQuality,
		Volume:                 onOff(a.liveVolumeOn, a.vodVolume, a.volume),
		PlaybackSpeed:          playbackSpeed,
		DouyinDoubleClick:      int(a.douyinDoubleClick),
		DouyinDefaultSpeed:     a.defaultSpeedOf(modeDouyin),
		BiliDefaultSpeed:       a.defaultSpeedOf(modeBili),
		ModeSpeeds:             a.modeSpeeds(),
		WheelVolumeStepPct:     a.wheelVolumeStep(),
		VolumeStepPercent:      a.volumeStep(),
		SpeedStep:              a.playSpeedStep(),
		BoostRate:              onOff(a.boostRateValue() == defaultBoostRate, 0, a.boostRateValue()),
		Muted:                  a.muted && !a.startMuted,
		StartMute:              boolFalse(a.startMuteOff),
		AutoCheckUpdate:        autoCheckUpdate,
		LastSeenVersion:        strings.TrimSpace(a.upd.lastSeenVersion),
		Theme:                  a.theme,
		StartPage:              a.startPage,
		DownloadDir:            strings.TrimSpace(a.downloadDir),
		WebCacheClearNext:      a.webCache.clearNext,
		DownloadConfirm:        boolFalse(a.downloadConfirmOff),
		DownloadCover:          a.dl.saveCover,
		DownloadDanmakuSub:     a.dl.saveDanmakuSub,
		SubtitleSidebar:        a.subPanel.sidebar,
		DownloadWithSubtitles:  a.subPanel.dlSubs,
		AISubAutoCache:         a.subPanel.aiCache,
		Mode:                   a.mode.String(),
		EnabledModes:           enabledModeStrings(a.enabledModes),
		ModeOrder:              modeOrder,
		HiddenModes:            hiddenModes,
		DockOrder:              dockOrder,
		HiddenDock:             hiddenDock,
		HiddenDouyinPickTabs:   slices.Clone(a.hiddenPickTabs),
		PickLayout:             string(a.pickLayout),
		FeedCardRatio:          a.feedRatio,
		FeedView:               onOff(a.feedGrid(), "grid", ""),
		BiliDockOrder:          biliOrder,
		HiddenBiliDock:         hiddenBili,
		EdgeDockOff:            a.dockOff,
		ExtPlayer:              a.ext.id,
		ExtPlayerPath:          a.ext.path,
		ExtPlayerArgs:          a.ext.args,
		ExtEnhance:             normalizeExtEnhance(a.ext.enhance),
		HGStartPage:            a.hgStartPage,
		HGAutoNext:             boolFalse(a.hgAutoNextOff),
		HGWheelAction:          onOff(a.hgWheelEpisode, "episode", "volume"),
		HGNextSeason:           boolFalse(a.hgNextSeasonOff),
		HGQuality:              a.hgQuality,
		BiliStartPage:          a.biliStartPage,
		BiliAutoPip:            boolFalse(a.biliAutoPipOff),
		BiliAutoNext:           boolFalse(a.biliAutoNextOff),
		BiliQuality:            a.biliQuality,
		BiliAudioQuality:       bili.NormalizeAudioTier(a.biliAudioQuality),
		BiliGridDensity:        normalizeBiliGridDensity(a.biliGridDensity),
		BiliDynamicGridDensity: onOff(dynamicDensity == "medium", "", dynamicDensity),
		BiliWatchLayout:        normalizeBiliWatchLayout(a.biliWatchLayout),
		BiliImmersivePanel:     a.biliImmersivePanel,
		BiliWindowMode:         a.biliWindowModeValue(),
		BiliFocusMainOnReturn:  a.settingsSave.biliFocusMainOnReturn,
		BiliNoHoverPreview:     a.settingsSave.biliNoHoverPreview,
		BiliWatchLaterReverse:  a.settingsSave.biliWatchLaterReverse,
		BiliWatchLaterDrop:     a.settingsSave.biliWatchLaterDrop,
		BiliWindowSize:         a.settingsSave.biliWindowSize,
		BiliRightClick:         string(a.biliRight[0]),
		BiliRightDouble:        string(a.biliRight[1]),
		BiliDrawerWidth:        a.biliDrawerW,
		BiliSponsor:            a.sponsor.on,
		BiliSponsorServer:      strings.TrimSpace(a.sponsor.server),
		BiliSponsorPolicy:      cloneSponsorPolicy(a.sponsor.policy),
		NeteaseStartPage:       a.neteaseStartPage,
		NeteaseQuality:         string(a.neteaseQuality),
		NeteasePlayMode:        neteasePlayModeKey(a.neteasePlayMode),
		NeteaseShowTrans:       boolFalse(a.neteaseShowTransOff),
		NeteaseDeskLyricSize:   a.neteaseDeskLyricSize,
		HGDirect:               &hgDirect,
		HGSignerURL:            strings.TrimSpace(a.hgSignerURL),
		HGSignerToken:          strings.TrimSpace(a.hgSignerToken),
		HGNewKind:              int(a.settingsSave.hgNewKind),
		HGRankContent:          a.settingsSave.hgRankContent,
		HGSourceReader:         a.hgSourceReader,
		HGOneEngine:            a.hgOneEngineSet,
		HGDenseGrid:            a.hgDenseGrid,
		HGTrackWaterfall:       a.hgTrackWaterfallValue(),
		SubtitleSize:           a.subSize,
		AISub:                  aiSubCfg,
		AISubAuto:              a.aiSub.autoEnable,
		Lang:                   uiLang(),
		SeeThrough:             a.seeThrough,
		SeeThroughUnpinned:     a.seeThroughUnpinned,
		PipShape:               a.pipShape,
		CloseAction:            onOff(a.closeAction == closeActionAsk, "", a.closeAction.String()),
		CloseToTray:            a.closeAction == closeActionTray,
		MinimizeToTray:         a.minimizeToTray,
		AlwaysShowTray:         a.alwaysShowTray,
		TrayKeepsPlaying:       a.trayKeepsPlaying,
		CommentsWidth:          a.commentsW,
		CommentsBelow:          a.commentsBelow,
		CommentsHeight:         a.commentsH,
		MutedVideos:            slices.Clone(a.videoMutes.ids),
		BlurKeepLive:           a.blurKeepLive,
		StartupVolumePct:       a.startupVolPct,
		LiveOwnVolume:          a.liveOwnVolume,
		LiveVolume:             onOff(a.liveVolumeOn, a.volume, a.liveVolume),
		BiliPauseOnSwitch:      a.biliPauseOnSwitch,
		StageWheel:             string(a.stageWheel),
		RightClickAction:       string(a.rightClick),
		MiddleClickAction:      string(a.middleClick),
		BiliWheelVolumeOff:     a.biliWheelVolumeOff,
		WheelZoom:              a.wheelZoom,
		WheelZoomStep:          a.wheelZoomStep,
		WheelZoomMin:           a.wheelZoomMin,
		WheelZoomMax:           a.wheelZoomMax,
		KeyHintsOff:            a.keyHintsOff,
		KeyHintKey:             keyHintTriggerIDs[a.keyHintTrigger],
		StageClock:             string(a.stageClock),
		StageClockLeft:         a.stageClockLeft,
		StageClockFixed:        a.stageClockFixed,
		StageClockSeconds:      a.stageClockSeconds,
		StageClockDate:         a.stageClockDate,
		StageClockHideYear:     a.stageClockHideYear,
		StageClockTZ:           onOff(a.stageClockTZ == stageClockTZDefault, "", a.stageClockTZ),
		VolumeBoost:            a.volumeBoost,
		VolumeMax:              a.volumeMaxPct,
		HideDouyinGuess:        a.hideGuess,
		SearchRetentionDays:    a.effectiveSearchRetentionDays(),
		ExtLocalDefault:        a.ext.localDefault,
		BlurAction:             a.blurAction,
		HideMusic:              a.hideMusic,
		BookOverlap:            a.bookOverlap,
		ClearScreen:            a.clear,
		ClearDanmaku:           a.clearDanmaku,
		DockLabels:             a.dockLabels,
		DockAway:               a.dockAwayMode != dockAwayOff,
		DockAwayMode:           string(a.dockAwayMode),
		SoftwareRender:         a.softwareRender,
		FullScreenMaximized:    a.fullScreenMaximized,
		UIScale:                onOff(a.uiScale == 1, 0, a.uiScale),
		UIFont:                 strings.TrimSpace(a.uiFont),
		KeyBindings:            a.keyOverrides,
		HiddenDMs:              a.hiddenDMs,
		DMNotifications:        settingsfile.DMNotifications(a.dmPrefs.withDefaults()),
		BossKey:                bossKey,
	}
	s.DownloadDanmakuFormat = a.dl.danmakuFormat
	a.fqPutSettings(&s)
	return s
}

const settingsSaveDebounce = 400 * time.Millisecond

func (s settings) clone() settings {
	s.DanmakuBlock = slices.Clone(s.DanmakuBlock)
	s.EnabledModes = slices.Clone(s.EnabledModes)
	s.ModeOrder = slices.Clone(s.ModeOrder)
	s.HiddenModes = slices.Clone(s.HiddenModes)
	s.DockOrder = slices.Clone(s.DockOrder)
	s.HiddenDock = slices.Clone(s.HiddenDock)
	s.HiddenDouyinPickTabs = slices.Clone(s.HiddenDouyinPickTabs)
	s.DouyinFilter.Keywords = slices.Clone(s.DouyinFilter.Keywords)
	s.DouyinFilter.BlockedAuthors = slices.Clone(s.DouyinFilter.BlockedAuthors)
	s.BiliDockOrder = slices.Clone(s.BiliDockOrder)
	s.HiddenBiliDock = slices.Clone(s.HiddenBiliDock)
	s.KeyBindings = maps.Clone(s.KeyBindings)
	if s.HiddenDMs != nil {
		cp := make(hiddenDMs, len(s.HiddenDMs))
		for k, v := range s.HiddenDMs {
			cp[k] = maps.Clone(v)
		}
		s.HiddenDMs = cp
	}
	s.BiliSponsorPolicy = maps.Clone(s.BiliSponsorPolicy)
	s.ModeSpeeds = maps.Clone(s.ModeSpeeds)
	s.IsolatedSearch = maps.Clone(s.IsolatedSearch)
	s.DanmakuByMode = maps.Clone(s.DanmakuByMode)
	if s.AISub != nil {
		cp := *s.AISub
		s.AISub = &cp
	}
	if s.FQTTS != nil {
		cp := *s.FQTTS
		s.FQTTS = &cp
	}
	return s
}

// knownSettingsJSONKeys caches the JSON object field names defined on settings
// so unknown keys from newer app versions can be preserved on save without
// reviving cleared omitempty fields (#504).
var knownSettingsJSONKeys = sync.OnceValue(func() map[string]struct{} {
	t := reflect.TypeFor[settings]()
	keys := make(map[string]struct{}, t.NumField())
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		keys[name] = struct{}{}
	}
	return keys
})

func extractUnknownSettingsFields(raw []byte) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil || len(all) == 0 {
		return nil
	}
	known := knownSettingsJSONKeys()
	var unknown map[string]json.RawMessage
	for k, v := range all {
		if _, ok := known[k]; ok {
			continue
		}
		if unknown == nil {
			unknown = make(map[string]json.RawMessage)
		}
		unknown[k] = slices.Clone(v)
	}
	return unknown
}

// writeSettings saves s over file, keeping the keys a newer (or older)
// version wrote there that this one does not know (#504).
func writeSettings(file string, s *settings) error {
	var (
		unknown   map[string]json.RawMessage
		prevValid []byte
	)
	if existing, err := readFileWithRetry(file); err == nil {
		unknown = extractUnknownSettingsFields(existing)
		if isValidSettingsJSONObject(existing) {
			prevValid = existing
		}
	}
	var (
		b   []byte
		err error
	)
	if len(unknown) == 0 {
		b, err = json.MarshalIndent(s, "", "  ")
	} else {
		rawKnown, mErr := json.Marshal(s)
		if mErr != nil {
			return mErr
		}
		merged := make(map[string]json.RawMessage, len(unknown)+32)
		if uErr := json.Unmarshal(rawKnown, &merged); uErr != nil {
			return uErr
		}
		for k, v := range unknown {
			merged[k] = v
		}
		b, err = json.MarshalIndent(merged, "", "  ")
	}
	if err != nil {
		return err
	}
	// Keep the last good file as settings.json.bak so a later truncated or
	// missing settings.json (an interrupted upgrade, a crash mid-write) can be
	// recovered at the next start (#504).
	bakPath := settingsBackupPath(file)
	if len(prevValid) > 0 {
		if curBak, bErr := os.ReadFile(bakPath); bErr != nil || !bytes.Equal(curBak, prevValid) {
			if err := writeFileAtomicSynced(bakPath, prevValid, 0o600); err != nil {
				log.Printf("settings: backup %s failed: %v", bakPath, err)
			}
		}
	}
	if err := writeFileAtomicSynced(file, b, 0o600); err != nil {
		return err
	}
	if len(prevValid) == 0 {
		if curBak, bErr := os.ReadFile(bakPath); bErr != nil || !isValidSettingsJSONObject(curBak) {
			if err := writeFileAtomicSynced(bakPath, b, 0o600); err != nil {
				log.Printf("settings: initial backup %s failed: %v", bakPath, err)
			}
		}
	}
	return nil
}

// flushSettings writes any pending debounced settings immediately.
func (a *app) flushSettings() error {
	a.settingsRetryAt = time.Time{}
	a.settingsDirtyAt = time.Time{}
	a.settingsPendingValid = false
	if a.settingsFile == "" || a.settingsLoadBlocked == a.settingsFile {
		return nil
	}
	s := a.current()
	if s.equal(a.saved) {
		return nil
	}
	if err := writeSettings(a.settingsFile, &s); err != nil {
		return err
	}
	a.saved = s.clone()
	return nil
}

func (a *app) saveSettings() {
	a.saveSettingsAt(time.Now(), true)
}

// saveSettingsAt persists changed settings atomically (owner-only 0600) and
// returns when the view should try again (for debounce or after a failed write).
func (a *app) saveSettingsAt(now time.Time, force bool) time.Duration {
	const retryDelay = 5 * time.Second
	s := a.current()
	if a.settingsFile == "" || a.settingsLoadBlocked == a.settingsFile || s.equal(a.saved) {
		a.settingsRetryAt = time.Time{}
		a.settingsDirtyAt = time.Time{}
		a.settingsPendingValid = false
		return 0
	}
	if !force && a.settingsDebounce > 0 {
		if !a.settingsPendingValid || !s.equal(a.settingsPending) {
			a.settingsPending = s.clone()
			a.settingsPendingValid = true
			a.settingsDirtyAt = now
			return a.settingsDebounce
		}
		if wait := a.settingsDirtyAt.Add(a.settingsDebounce).Sub(now); wait > 0 {
			return wait
		}
	}
	if wait := a.settingsRetryAt.Sub(now); !force && wait > 0 {
		return wait
	}
	if err := writeSettings(a.settingsFile, &s); err != nil {
		firstFailure := a.settingsRetryAt.IsZero()
		a.settingsRetryAt = now.Add(retryDelay)
		if firstFailure {
			a.toast = "设置没存上：" + err.Error()
			return time.Millisecond
		}
		return retryDelay
	}
	a.saved = s.clone()
	a.settingsRetryAt = time.Time{}
	a.settingsDirtyAt = time.Time{}
	a.settingsPendingValid = false
	return 0
}

var hgQualityChoices = []string{"智能", "1080P", "720P", "540P"}

func parseHGQuality(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "1080P":
		return "1080P"
	case "720P":
		return "720P"
	case "540P":
		return "540P"
	default:
		return ""
	}
}

type startPageSpec struct {
	key   string
	label string
}

// douyinStartPages lists the selectable opening pages for Douyin mode.
// The empty key defaults to 推荐, which immediately plays the first video.
var douyinStartPages = []startPageSpec{
	{key: "", label: "推荐"},
	{key: "picks", label: "精选"},
	{key: "follow", label: "关注"},
	{key: "friends", label: "朋友"},
	{key: "live", label: "直播"},
	{key: "drama", label: "短剧"},
}

func parseStartPage(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "picks":
		return "picks"
	case "follow":
		return "follow"
	case "friends":
		return "friends"
	case "live":
		return "live"
	case "drama":
		return "drama"
	default:
		return ""
	}
}

var hgStartPages = []startPageSpec{
	{key: "", label: "发现"},
	{key: "rank", label: "榜单"},
	{key: "filter", label: "分类"},
	{key: "new", label: "上新"},
	{key: "track", label: "追剧"},
}

func normalizeHGWheelAction(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "episode") {
		return "episode"
	}
	return "volume"
}

func parseHGStartPage(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "rank":
		return "rank"
	case "filter":
		return "filter"
	case "new":
		return "new"
	case "track":
		return "track"
	default:
		return ""
	}
}

func parseHGStartPageRoot(s string) hgRootKind {
	switch parseHGStartPage(s) {
	case "rank":
		return hgRootRank
	case "filter":
		return hgRootFilter
	case "new":
		return hgRootNew
	case "track":
		return hgRootTrack
	default:
		return hgRootDiscover
	}
}

var biliStartPages = []startPageSpec{
	{key: "", label: "首页"},
	{key: "dynamic", label: "动态"},
	{key: "popular", label: "热门"},
	{key: "rank", label: "排行榜"},
	{key: "pgc", label: "番剧"},
	{key: "live", label: "直播"},
	{key: "mine", label: "我的"},
}

func parseBiliStartPage(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "dynamic":
		return "dynamic"
	case "popular":
		return "popular"
	case "rank":
		return "rank"
	case "pgc":
		return "pgc"
	case "live":
		return "live"
	case "mine":
		return "mine"
	default:
		return ""
	}
}

func parseBiliStartPageRoot(s string) biliRootKind {
	switch parseBiliStartPage(s) {
	case "dynamic":
		return biliRootDynamic
	case "popular":
		return biliRootPopular
	case "rank":
		return biliRootRank
	case "pgc":
		return biliRootPGC
	case "live":
		return biliRootLive
	case "mine":
		return biliRootMine
	default:
		return biliRootHome
	}
}

type biliQualitySpec struct {
	qn    int
	label string
}

var biliQualitySpecs = []biliQualitySpec{
	{qn: 0, label: "智能"},
	{qn: 120, label: "4K"},
	{qn: 116, label: "1080P60"},
	{qn: 112, label: "1080P+"},
	{qn: 80, label: "1080P"},
	{qn: 64, label: "720P"},
	{qn: 32, label: "480P"},
	{qn: 16, label: "360P"},
}

func parseBiliQuality(qn int) int {
	for _, spec := range biliQualitySpecs {
		if spec.qn == qn {
			return qn
		}
	}
	return 0
}

func biliQualitySettingLabel(qn int) string {
	for _, spec := range biliQualitySpecs {
		if spec.qn == qn {
			return spec.label
		}
	}
	return "智能"
}

var neteaseStartPages = []startPageSpec{
	{key: "", label: "发现"},
	{key: "playlists", label: "歌单"},
	{key: "toplists", label: "排行榜"},
	{key: "mine", label: "我的"},
}

func parseNeteaseStartPage(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "playlists":
		return "playlists"
	case "toplists":
		return "toplists"
	case "mine":
		return "mine"
	default:
		return ""
	}
}

func parseNeteaseStartPageRoot(s string) neteaseRootKind {
	switch parseNeteaseStartPage(s) {
	case "playlists":
		return neteaseRootPlaylists
	case "toplists":
		return neteaseRootToplists
	case "mine":
		return neteaseRootMine
	default:
		return neteaseRootDiscover
	}
}

type neteasePlayModeSpec struct {
	mode  neteasePlayMode
	key   string
	label string
}

var neteasePlayModeSpecs = []neteasePlayModeSpec{
	{mode: neteaseModeListLoop, key: "", label: "列表循环"},
	{mode: neteaseModeSingleLoop, key: "single", label: "单曲循环"},
	{mode: neteaseModeShuffle, key: "shuffle", label: "随机播放"},
}

func parseNeteasePlayMode(s string) neteasePlayMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "single":
		return neteaseModeSingleLoop
	case "shuffle":
		return neteaseModeShuffle
	default:
		return neteaseModeListLoop
	}
}

func neteasePlayModeKey(m neteasePlayMode) string {
	switch m {
	case neteaseModeSingleLoop:
		return "single"
	case neteaseModeShuffle:
		return "shuffle"
	default:
		return ""
	}
}

// settingsUI bundles the dialog's section/row helpers for modular sections.
type settingsUI struct {
	c          *ui.Context
	group      func(string, func())
	row        func(string, string, func())
	seg        func(string, string, string, []string, func(string))
	disclosure func(string, string, string, string, bool, *bool, func())
}

// settingsPage is a page of the settings, which the dialog's side lists.
type settingsPage int

const (
	settingsWatch settingsPage = iota
	settingsLook
	settingsChannels
	settingsKeys
	settingsGeneral
)

var settingsPageNames = [...]string{"观影", "外观与窗口", "频道与账号", "快捷键", "通用"}

var (
	iconSettingsWatch    = strokeIcon(`<polygon points="6 3 20 12 6 21 6 3"/>`)
	iconSettingsLook     = strokeIcon(`<rect x="3" y="4" width="18" height="14" rx="2"/><path d="M8 21h8"/><path d="M12 18v3"/>`)
	iconSettingsChannels = strokeIcon(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`)
	iconSettingsKeys     = strokeIcon(`<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M18 13h.01M9 15h6"/>`)
	iconChevronUp        = strokeIcon(`<path d="m18 15-6-6-6 6"/>`)
	settingsOKColor      = ui.Hex("#22c55e")
)

var settingsPageIcons = [...]*ui.SVG{
	settingsWatch:    iconSettingsWatch,
	settingsLook:     iconSettingsLook,
	settingsChannels: iconSettingsChannels,
	settingsKeys:     iconSettingsKeys,
	settingsGeneral:  iconSettings,
}

func (a *app) isSettingsPageVisible(p settingsPage) bool {
	return p >= settingsWatch && p <= settingsGeneral
}

type savedAccountHint struct {
	signedIn bool
	name     string
}

// peekBiliSavedAccount reads persisted Bilibili login state from disk without
// lazily initializing a.bili or triggering network/Keychain work.
func peekBiliSavedAccount(dir string) savedAccountHint {
	if strings.TrimSpace(dir) == "" {
		return savedAccountHint{}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "bilibili-accounts.json")); err == nil {
		var file struct {
			ActiveMID string              `json:"active_mid"`
			Accounts  []bili.SavedAccount `json:"accounts"`
		}
		if json.Unmarshal(data, &file) == nil {
			var valid []bili.SavedAccount
			for _, acc := range file.Accounts {
				if strings.TrimSpace(acc.Session.SESSDATA) == "" {
					continue
				}
				valid = append(valid, acc)
			}
			if len(valid) > 0 {
				want := strings.TrimSpace(file.ActiveMID)
				if want == "" {
					return savedAccountHint{}
				}
				chosen := valid[0]
				for _, acc := range valid {
					mid := strings.TrimSpace(acc.MID)
					if mid == "" && acc.Session.Account.MID > 0 {
						mid = strconv.FormatInt(acc.Session.Account.MID, 10)
					}
					if mid == "" {
						mid = strings.TrimSpace(acc.Session.DedeUserID)
					}
					if mid == want {
						chosen = acc
						break
					}
				}
				name := strings.TrimSpace(chosen.Name)
				if name == "" {
					name = strings.TrimSpace(chosen.Session.Account.Name)
				}
				return savedAccountHint{signedIn: true, name: name}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "bilibili-session.json")); err == nil {
		var sess bili.Session
		if json.Unmarshal(data, &sess) == nil && strings.TrimSpace(sess.SESSDATA) != "" {
			return savedAccountHint{signedIn: true, name: strings.TrimSpace(sess.Account.Name)}
		}
	}
	return savedAccountHint{}
}

// peekNeteaseSavedAccount reads persisted NetEase login state from disk without
// lazily initializing a.netease or making network calls.
func peekNeteaseSavedAccount(dir string) savedAccountHint {
	if strings.TrimSpace(dir) == "" {
		return savedAccountHint{}
	}
	data, err := os.ReadFile(filepath.Join(dir, "netease-session.json"))
	if err != nil {
		return savedAccountHint{}
	}
	var sess struct {
		Cookies map[string]string `json:"cookies"`
		Account struct {
			Nickname string `json:"nickname"`
		} `json:"account"`
	}
	if json.Unmarshal(data, &sess) != nil || strings.TrimSpace(sess.Cookies["MUSIC_U"]) == "" {
		return savedAccountHint{}
	}
	return savedAccountHint{signedIn: true, name: strings.TrimSpace(sess.Account.Nickname)}
}

func (a *app) refreshSettingsAccountHints() {
	if a.bili == nil {
		a.biliSavedAcct = peekBiliSavedAccount(a.biliDir())
	} else {
		a.biliSavedAcct = savedAccountHint{}
	}
	if a.netease == nil {
		a.neteaseSavedAcct = peekNeteaseSavedAccount(a.neteaseDir())
	} else {
		a.neteaseSavedAcct = savedAccountHint{}
	}
}

// openSettings opens the settings on page p rather than the mode's own.
func (a *app) openSettings(p settingsPage) {
	a.settingsOpen, a.settingsWasOpen, a.settingsPage = true, true, p
	a.refreshSettingsAccountHints()
}

// openAISubSettings opens 观影 with the AI 实时字幕接口 panel expanded.
func (a *app) openAISubSettings() {
	a.settingsAISubOpen = true
	a.openSettings(settingsWatch)
}

// settingsDialog is the settings, over the window while open: 5 pages listed
// down the side with icons and a quiet version footer, the chosen page beside
// them in grouped cards.
func (a *app) settingsDialog(c *ui.Context) {
	if a.settingsOpen && !a.settingsWasOpen {
		a.refreshSettingsAccountHints()
		switch a.mode {
		case modeHongguo:
			a.settingsPage = settingsChannels
		default:
			a.settingsPage = settingsWatch
		}
	}
	if !a.isSettingsPageVisible(a.settingsPage) {
		a.settingsPage = settingsChannels
	}
	// The signer's fields apply as they lose focus, the page or the dialog
	// closing with them.
	urlFocused, tokFocused := c.Focused(a.hgSignerURLBox), c.Focused(a.hgSignerTokenBox)
	if (a.hgSignerURLFocused && !urlFocused || a.hgSignerTokenFocused && !tokFocused) && a.hg != nil && a.hgConfig() != a.hg.cfg {
		a.reconfigureHG()
	}
	a.hgSignerURLFocused, a.hgSignerTokenFocused = urlFocused, tokFocused
	panelW, panelH, topPad := dialogSafeSize(c, 740, 560, 32, 48)
	navW := min(float32(188), max(float32(120), panelW*0.34))
	ui.DialogBase(c.Key("settings"), &a.settingsOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Height(panelH).Radius(14).Clip().Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("设置"))
		// Window theme leaves Background transparent for the native video hole;
		// restore an opaque background inside the dialog so ui.Select popups do
		// not render transparent over the rows behind them.
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).Grow(1).Background(ui.Transparent).Children(func() {
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("settings-nav")).Width(navW).Padding(20, 12, 14, 12).Gap(4).
					Background(onOff(pal.dark, pal.raised, pal.bg)).Role(ui.RoleTabList).Children(func() {
					ui.Text(c, tl("设置")).FontSize(16).FontWeight(700).TextColor(pal.strong).Padding(0, 10, 14, 10)
					for i, name := range settingsPageNames {
						p := settingsPage(i)
						on := p == a.settingsPage
						b := ui.ButtonBase(c.Key("settings-nav-"+name)).Role(ui.RoleTab).AccessSelected(on).Label(tl(name)).
							Row().Height(38).Padding(0, 10, 0, 0).Gap(10).Radius(8).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
						switch {
						case on:
							b.Background(pal.press)
						case b.Hovered() || b.FocusVisible():
							b.Background(pal.hover)
						}
						b.Children(func() {
							ui.Box(c).Width(3).Height(18).Radius(2).Background(onOff(on, pal.accent, ui.Transparent))
							ui.Icon(c, settingsPageIcons[p]).Size(15, 15).TextColor(onOff(on, pal.strong, pal.muted))
							ui.Text(c, tl(name)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
						})
						if b.Clicked() {
							a.settingsPage = p
							if p != settingsKeys {
								a.keyRec = nil
							}
							a.cancelBossKeyRec()
						}
					}
					ui.Spacer(c)
					ui.Box(c).Height(1).Margin(8, 4, 8, 4).Background(pal.hairline)
					verTag := "开发版"
					if v := a.currentAppVersion(); v != "" {
						verTag = "v" + v
					}
					vb := ui.ButtonBase(c.Key("settings-nav-version")).Row().Height(30).PaddingX(10).Gap(6).Radius(7).
						AlignItems(ui.Center).FocusRing(false).Label(tl("关于与更新"))
					if vb.Hovered() || vb.FocusVisible() {
						vb.Background(pal.hover)
					}
					vb.Children(func() {
						ui.Text(c, "Jvideo").FontSize(12).TextColor(pal.muted).Grow(1)
						if a.upd.found != nil {
							ui.Box(c).Size(6, 6).Radius(3).Background(pal.accent)
						}
						ui.Text(c, tl(verTag)).FontSize(12).TextColor(pal.muted).SingleLine()
					})
					if vb.Clicked() {
						a.settingsPage = settingsGeneral
						a.keyRec = nil
						a.cancelBossKeyRec()
					}
				})
				ui.Box(c).Width(1).Background(pal.hairline)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Row(c).Height(54).AlignItems(ui.Center).Padding(0, 18, 0, 24).Gap(8).Children(func() {
						ui.Text(c, tl(settingsPageNames[a.settingsPage])).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0).SingleLine()
						if a.settingsPage == settingsKeys {
							rst := ui.Button(c.Key("keys-reset"), tl("恢复默认"))
							if a.keyOverrides == nil && a.currentBossKey() == defaultBossKey {
								rst.Disabled(true)
							} else if rst.Clicked() {
								a.resetKeys()
							}
						}
						if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭设置").Clicked() {
							a.settingsOpen = false
						}
					})
					ui.Box(c).Height(1).Background(pal.hairline)
					ui.Scroll(c.Key(fmt.Sprint("settings-page", a.settingsPage))).Grow(1).Padding(12, 24, 24, 24).Children(func() {
						a.settingsBody(c)
					})
				})
			})
		})
	})
	if a.settingsWasOpen && !a.settingsOpen {
		a.keyRec = nil
		a.cancelBossKeyRec()
		a.hgSignerURLFocused, a.hgSignerTokenFocused = false, false
		if a.hg != nil && a.hgConfig() != a.hg.cfg {
			a.reconfigureHG()
		}
		if err := a.saveWebDAV(); err != nil {
			a.toast = err.Error()
		}
	}
	a.settingsWasOpen = a.settingsOpen
}

func segmented(c *ui.Context, key, label, cur string, opts []string, onPick func(string)) {
	ui.Row(c.Key(key)).Padding(3).Gap(2).Radius(9).AlignItems(ui.Center).
		Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.28), ui.RGBA(17, 20, 30, 0.06))).
		Border(1, pal.hairline).Label(tl(label)).Children(func() {
		for _, opt := range opts {
			on := opt == cur
			b := ui.ButtonBase(c.Key(key + ":" + opt)).Height(26).PaddingX(10).Radius(6).Center().FocusRing(false).
				AccessSelected(on).Label(tl(opt))
			switch {
			case on:
				b.Background(onOff(pal.dark, ui.Hex("#2c2e38"), ui.Hex("#ffffff")))
			case b.Hovered() || b.FocusVisible():
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Text(c, tl(opt)).FontSize(12).FontWeight(onOff(on, 600, 500)).
					TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
			})
			if b.Clicked() && !on {
				onPick(opt)
			}
		}
	})
}

// settingsBody renders the chosen settings page in grouped cards.
func (a *app) settingsBody(c *ui.Context) {
	rows := 0 // in the card being built, each after the first under a hairline
	groupIdx := 0
	group := func(title string, body func()) {
		if title != "" {
			top := float32(18)
			if groupIdx == 0 {
				top = 4
			}
			ui.Text(c, tl(title)).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(top, 4, 8, 4)
		} else if groupIdx > 0 {
			ui.Box(c).Height(14)
		}
		groupIdx++
		ui.Column(c).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
			rows = 0
			body()
		})
	}
	row := func(label, note string, control func()) {
		if rows > 0 {
			ui.Box(c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
		}
		rows++
		ui.Row(c).Gap(16).AlignItems(ui.Center).MinHeight(52).Padding(11, 16, 11, 16).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(label)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
				if note != "" {
					ui.Text(c, tl(note)).FontSize(12).TextColor(pal.muted)
				}
			})
			if control != nil {
				control()
			}
		})
	}
	segAt := func(key, label, cur string, opts []string, onPick func(string, ui.Point)) {
		ui.Row(c.Key(key)).Padding(3).Gap(2).Radius(9).AlignItems(ui.Center).
			Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.28), ui.RGBA(17, 20, 30, 0.06))).
			Border(1, pal.hairline).Label(tl(label)).Children(func() {
			for _, opt := range opts {
				on := opt == cur
				b := ui.ButtonBase(c.Key(key + ":" + opt)).Height(26).PaddingX(10).Radius(6).Center().FocusRing(false).
					AccessSelected(on).Label(tl(opt))
				switch {
				case on:
					b.Background(onOff(pal.dark, ui.Hex("#2c2e38"), ui.Hex("#ffffff")))
				case b.Hovered() || b.FocusVisible():
					b.Background(pal.hover)
				}
				b.Children(func() {
					ui.Text(c, tl(opt)).FontSize(12).FontWeight(onOff(on, 600, 500)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				})
				if b.Clicked() && !on {
					var origin ui.Point
					if r := b.Bounds(); r.W > 0 && r.H > 0 {
						origin = ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
					}
					onPick(opt, origin)
				}
			}
		})
	}
	seg := func(key, label, cur string, opts []string, onPick func(string)) {
		segmented(c, key, label, cur, opts, onPick)
	}
	disclosure := func(key, title, note, pillText string, pillOK bool, open *bool, body func()) {
		if rows > 0 {
			ui.Box(c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
		}
		rows++
		hdr := ui.ButtonBase(c.Key(key+"-toggle")).Row().Gap(12).AlignItems(ui.Center).
			MinHeight(50).Padding(10, 16, 10, 16).FocusRing(false).Label(tl(title))
		if hdr.Hovered() || hdr.FocusVisible() {
			hdr.Background(pal.hover)
		}
		hdr.Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
				if note != "" {
					ui.Text(c, tl(note)).FontSize(12).TextColor(pal.muted)
				}
			})
			if pillText != "" {
				bg := onOff(pillOK, settingsOKColor.Alpha(0.14), pal.press)
				fg := onOff(pillOK, settingsOKColor, pal.muted)
				ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(bg).Children(func() {
					ui.Text(c, tl(pillText)).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
				})
			}
			ui.Icon(c, onOff(*open, iconChevronDown, iconNext)).Size(14, 14).TextColor(pal.muted)
		})
		if hdr.Clicked() {
			*open = !*open
		}
		if *open {
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Column(c.Key(key + "-body")).Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.16), ui.RGBA(17, 20, 30, 0.025))).Children(func() {
				saved := rows
				rows = 0
				body()
				rows = saved
			})
		}
	}
	pill := func(e ui.Element, name string, color ui.Color) {
		e.Height(26).PaddingX(10).Radius(6).AlignItems(ui.Center).Background(pal.raised).Border(1, color).Children(func() {
			ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
		})
	}
	bossKeyRow := func(title, desc string) {
		r := a.bossKeyRec
		if r == nil {
			note := desc
			if a.bossKeyErr != "" {
				note = a.bossKeyErr
			}
			row(title, note, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					bk := a.currentBossKey()
					b := ui.ButtonBase(c.Key("boss-key-btn")).FocusRing(false).Label(tl("修改老板键"))
					border := onOff(a.bossKeyErr != "", pal.accent, pal.hairline)
					pill(b, bossKeyLabel(bk), onOff(b.Hovered(), pal.accent, border))
					if b.Clicked() {
						a.startBossKeyRec()
					}
					if bk.key != 0 {
						clr := ui.ButtonBase(c.Key("boss-key-clear")).Height(26).PaddingX(8).Radius(6).
							AlignItems(ui.Center).FocusRing(false).Label(tl("清除老板键"))
						if clr.Hovered() {
							clr.Background(pal.press)
						}
						clr.Children(func() {
							ui.Text(c, tl("清除")).FontSize(12).TextColor(pal.muted).SingleLine()
						})
						if clr.Clicked() {
							a.setBossKey(keyCombo{})
						}
					}
				})
			})
			return
		}
		note := desc
		if r.note != "" {
			note = r.note
		}
		row(title, note, func() {
			rec := ui.Row(c.Key("boss-key-rec")).Gap(8).Focusable().FocusRing(false).Label(tl("录制老板键")).ObserveInput(a.recordBossKey)
			rec.OnShortcut(0, ui.KeyEscape, func() { a.cancelBossKeyRec() })
			if r.focus {
				rec.Focus()
				r.focus = false
			} else if rec.FocusLeft() {
				a.cancelBossKeyRec()
			}
			pill(rec, "按下新的老板键，Esc 取消", pal.accent)
		})
	}
	field := func(key string, box *ui.Handle, text *string, placeholder, label string) {
		ui.Row(c.Key(key+"-wrap")).Width(220).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
			in := ui.TextInputBase(c.Key(key), text).Bind(box).Grow(1).Placeholder(tl(placeholder)).FontSize(12.5).Label(tl(label))
			if in.Submitted() {
				a.reconfigureHG()
				a.toast = "已应用红果签名配置"
			}
		})
	}
	startPageRow := func(key, title, note, labelName string, specs []startPageSpec, cur *string) {
		row(title, note, func() {
			labels := make([]string, len(specs))
			label := specs[0].label
			for i, sp := range specs {
				labels[i] = sp.label
				if sp.key == *cur {
					label = sp.label
				}
			}
			if trSelect(c.Key(key), &label, labels).Width(120).Label(tl(labelName)).Changed() {
				*cur = specs[slices.Index(labels, label)].key
			}
		})
	}
	douyinAccountRow := func() {
		who := "没登录"
		if a.signedIn {
			who = a.me.Name
		}
		row("抖音账号", who, func() {
			if !a.signedIn {
				if ui.Button(c.Key("login"), tl("扫码登录")).Label(tl("登录抖音账号")).Clicked() {
					a.settingsOpen = false
					if !a.isShortVideo() {
						a.switchMode(modeDouyin)
					}
					if a.openLoginFn != nil {
						a.openLoginFn()
					} else {
						a.openLogin()
					}
				}
			} else if ui.Button(c.Key("logout"), tl("退出登录")).Clicked() {
				a.settingsOpen = false
				a.logout()
			}
		})
	}
	biliAccountRow := func() {
		var signedIn bool
		var name string
		switch {
		case a.bili != nil && (a.bili.signedIn || a.bili.authChecked):
			signedIn, name = a.bili.signedIn, a.bili.account.Name
		case a.bili != nil && a.bili.svc != nil:
			signedIn, name = a.bili.svc.LoggedIn(), a.bili.svc.CurrentAccount().Name
		case a.bili != nil:
			signedIn, name = a.bili.signedIn, a.bili.account.Name
		default:
			signedIn, name = a.biliSavedAcct.signedIn, a.biliSavedAcct.name
		}
		who := "没登录"
		if signedIn {
			who = strings.TrimSpace(name)
			if who == "" {
				who = "已登录"
			}
		}
		row("哔哩哔哩账号", who, func() {
			if !signedIn {
				if ui.Button(c.Key("bili-settings-login"), tl("扫码登录")).Label(tl("登录哔哩哔哩账号")).Clicked() {
					a.settingsOpen = false
					if a.mode != modeBili {
						a.switchMode(modeBili)
					}
					a.ensureBili()
					a.biliOpenLogin()
				}
			} else if ui.Button(c.Key("bili-settings-logout"), tl("退出登录")).Clicked() {
				a.settingsOpen = false
				a.ensureBili()
				a.biliLogout()
				a.biliSavedAcct = savedAccountHint{}
			}
		})
	}
	neteaseAccountRow := func() {
		var signedIn bool
		var name string
		switch {
		case a.netease != nil && (a.netease.signedIn || a.netease.authChecked):
			signedIn, name = a.netease.signedIn, a.netease.account.Nickname
		case a.netease != nil && a.netease.svc != nil:
			signedIn, name = a.netease.svc.LoggedIn(), a.netease.svc.CurrentAccount().Nickname
		case a.netease != nil:
			signedIn, name = a.netease.signedIn, a.netease.account.Nickname
		default:
			signedIn, name = a.neteaseSavedAcct.signedIn, a.neteaseSavedAcct.name
		}
		who := "没登录"
		if signedIn {
			who = strings.TrimSpace(name)
			if who == "" {
				who = "已登录"
			}
		}
		row("网易云音乐账号", who, func() {
			if !signedIn {
				if ui.Button(c.Key("netease-settings-login"), tl("扫码登录")).Label(tl("登录网易云音乐账号")).Clicked() {
					a.settingsOpen = false
					if a.mode != modeNetease {
						a.switchMode(modeNetease)
					}
					a.ensureNetease()
					a.neteaseOpenLogin()
				}
			} else if ui.Button(c.Key("netease-settings-logout"), tl("退出登录")).Clicked() {
				a.settingsOpen = false
				a.ensureNetease()
				a.neteaseLogout()
				a.neteaseSavedAcct = savedAccountHint{}
			}
		})
	}

	sui := &settingsUI{c: c, group: group, row: row, seg: seg, disclosure: disclosure}
	switch a.settingsPage {
	case settingsWatch:
		group("播放与过滤", func() {
			row("播完自动连播", "当前视频结束后自动切到下一个", func() {
				ui.Switch(c.Key("autoNext"), &a.autoNext).Label(tl("连播开关"))
			})
			row("倒序连播", "在作者主页或合集里播完自动切到上一条", func() {
				ui.Switch(c.Key("reverseNext"), &a.reverseNext).Label(tl("倒序连播开关"))
			})
			row("关注按最新排序", "「关注」页按发布时间从新到旧排序", func() {
				ui.Switch(c.Key("followLatest"), &a.followLatest).Label(tl("关注按最新排序开关"))
			})
			row("启动音量", "默认记住上次的音量。选固定音量后，下次启动从这个音量开始", func() {
				cur := onOff(a.startupVolPct > 0, "固定音量", "记住上次")
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if a.startupVolPct > 0 {
						pct := float64(a.startupVolPct)
						if ui.Slider(c.Key("startupVolumePct"), &pct, 1, 100).Step(1).Width(120).Label(tl("启动音量百分比")).Changed() {
							a.startupVolPct = int(pct)
						}
						ui.Text(c, rawStr(fmt.Sprintf("%d%%", a.startupVolPct))).FontSize(13).TextColor(pal.muted).Width(36)
					}
					seg("startupVolume", "启动音量选择", cur, []string{"记住上次", "固定音量"}, func(v string) {
						a.startupVolPct = onOff(v == "固定音量", 50, 0)
					})
				})
			})
			row("直播单独记住音量", "抖音和 B 站直播使用自己的音量，和视频互不影响", func() {
				ui.Switch(c.Key("liveOwnVolume"), &a.liveOwnVolume).Label(tl("直播单独记住音量开关"))
			})
			row("启动时静音", "打开应用进入抖音时先不出声，手动开启声音后恢复原音量", func() {
				on := !a.startMuteOff
				if ui.Switch(c.Key("startMute"), &on).Label(tl("启动时静音开关")).Changed() {
					a.startMuteOff = !on
					a.soundChosen = true // for the next launch, not what plays now
				}
			})
			row("跳过直播间", "推荐与关注流自动跳过直播，直播页不受影响", func() {
				on := a.skipLive
				if ui.Switch(c.Key("skipLive"), &on).Label(tl("跳过直播开关")).Changed() {
					a.setSkipLive(on)
				}
			})
			row("跳过广告带货", "推荐流自动跳过广告与带货推广", func() {
				on := a.skipAds
				if ui.Switch(c.Key("skipAds"), &on).Label(tl("跳过广告带货开关")).Changed() {
					a.setSkipAds(on)
				}
			})
			a.dyFilterSettings(sui)
			row("默认展开抖音直播互动面板", "在直播间手动开关面板也会更新此设置", func() {
				on := !a.liveChatHidden
				if ui.Switch(c.Key("liveChat"), &on).Label(tl("默认展开抖音直播互动面板开关")).Changed() {
					a.setLiveChatHidden(!on)
				}
			})
			row("打开「TA的作品」时优先切换作者作品", "用滚轮或上下切换键浏览作者作品，离开面板后继续浏览原列表", func() {
				on := !a.worksStepOff
				if ui.Switch(c.Key("worksStep"), &on).Label(tl("打开「TA的作品」时优先切换作者作品开关")).Changed() {
					a.worksStepOff = !on
				}
			})
			row("点赞 / 收藏操作提示", "关闭后仍会更新图标和数量，并提示操作失败", func() {
				on := !a.turnToastsOff
				if ui.Switch(c.Key("turnToasts"), &on).Label(tl("点赞 / 收藏操作提示开关")).Changed() {
					a.turnToastsOff = !on
				}
			})
			row("音量均衡", "自动平衡不同视频、直播间和音乐的响度差异", func() {
				on := a.loudnessNorm
				if ui.Switch(c.Key("loudnessNorm"), &on).Label(tl("音量均衡开关")).Changed() {
					a.setLoudnessNorm(on)
				}
			})
		})

		group("画面与交互", func() {
			row("自动隐藏界面", "鼠标静止时自动隐藏底栏、标题与互动栏；关闭则常驻显示（清屏时仍隐藏）", func() {
				ui.Switch(c.Key("autoHideHUD"), &a.autoHideHUD).Label(tl("自动隐藏界面开关"))
			})
			if a.autoHideHUD {
				row("切换视频时显示文案", "自动隐藏界面时切到新视频，先显示文案与控制栏，鼠标不动 2.5 秒后再隐藏", func() {
					ui.Switch(c.Key("revealOnSwitch"), &a.revealOnSwitch).Label(tl("切换视频时显示文案开关"))
				})
				row("空闲时保留标题", "控制栏隐藏后，在底部保留单行作者与标题，不显示简介和遮罩", func() {
					ui.Switch(c.Key("keepIdleCaption"), &a.keepIdleCaption).Label(tl("空闲时保留标题开关"))
				})
			}
			row("互动面板位置", "评论区、直播聊天和红果选集在视频右侧还是下方展开；下方展开时拖动分隔条调高度，适合竖屏", func() {
				cur := onOff(a.commentsBelow, "下方", "右侧")
				seg("commentsBelow", "互动面板位置选择", cur, []string{"右侧", "下方"}, func(v string) {
					a.commentsBelow = v == "下方"
				})
			})
			row("音量步进", "每次按音量快捷键增减的百分比，不影响滚轮", func() {
				step := float64(a.volumeStep())
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("volumeStep"), &step, 1, maxVolumeStep).Step(1).Width(150).Label(tl("音量快捷键步进")).Changed() {
						a.volumeStepPct = int(step)
					}
					ui.Text(c, fmt.Sprintf("%d%%", a.volumeStep())).FontSize(13).TextColor(pal.muted).Width(36)
				})
			})
			a.pictureRows(c, row, seg)
			row("超 100% 音量增益", "音量可以调到上限，超出 100% 的部分会防止爆音；直播等部分内容受系统播放器限制，仍为 100%", func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if a.volumeBoost {
						labels := make([]string, len(volumeMaxSteps))
						for i, pct := range volumeMaxSteps {
							labels[i] = fmt.Sprintf("%d%%", pct)
						}
						seg("volumeMax", "音量上限选择", fmt.Sprintf("%d%%", normalizeVolumeMax(a.volumeMaxPct)), labels, func(v string) {
							a.setVolumeBoost(true, volumeMaxSteps[slices.Index(labels, v)])
						})
					}
					on := a.volumeBoost
					if ui.Switch(c.Key("volumeBoost"), &on).Label(tl("超 100% 音量增益开关")).Changed() {
						a.setVolumeBoost(on, a.volumeMaxPct)
					}
				})
			})
			row("滚轮音量步进", "鼠标滚轮在喇叭、音量弹窗和播放画面上每格增减的百分比", func() {
				step := float64(a.wheelVolumeStep())
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("wheelVolumeStep"), &step, 1, maxVolumeStep).Step(1).Width(150).Label(tl("鼠标滚轮音量步进")).Changed() {
						a.wheelStepPct = int(step)
					}
					ui.Text(c, fmt.Sprintf("%d%%", a.wheelVolumeStep())).FontSize(13).TextColor(pal.muted).Width(36)
				})
			})
			row("调速步进", "按 [ / ] 快捷键增减倍速的幅度", func() {
				labels := make([]string, len(speedSteps))
				for i, step := range speedSteps {
					labels[i] = fmt.Sprintf("%gx", step)
				}
				cur := fmt.Sprintf("%gx", a.playSpeedStep())
				seg("speedStep", "调速步进选择", cur, labels, func(v string) {
					a.speedStep = speedSteps[slices.Index(labels, v)]
				})
			})
			row("长按前进倍速", "按住 → 时的临时倍速", func() {
				labels := make([]string, len(boostRates))
				for i, r := range boostRates {
					labels[i] = fmt.Sprintf("%gx", r)
				}
				cur := fmt.Sprintf("%gx", a.boostRateValue())
				seg("boostRate", "长按前进倍速选择", cur, labels, func(v string) {
					if idx := slices.Index(labels, v); idx >= 0 {
						a.setBoostRate(boostRates[idx])
					}
				})
			})
			a.defaultSpeedRow(c, row, modeDouyin, "抖音全局倍速", "douyinDefaultSpeed", "抖音全局倍速选择", "每条抖音视频起播时的默认倍速，临时调速仅对当前视频生效，直播保持原速")
			a.defaultSpeedRow(c, row, modeBili, "B 站全局倍速", "biliDefaultSpeed", "B 站全局倍速选择", "每条 B 站视频、分 P 与剧集起播时的默认倍速，临时调速仅对当前视频生效，直播保持原速")
		})

		group("字幕与弹幕", func() {
			row("字幕大小", "所有播放页的字幕，会随画面大小自动缩放；播放时也能在字幕菜单里调", func() {
				labels := make([]string, len(subSizes))
				label := "标准"
				for i, s := range subSizes {
					labels[i] = s.label
					if s.scale == a.subtitleScale() {
						label = s.label
					}
				}
				if trSelect(c.Key("subtitleSize"), &label, labels).Width(120).Label(tl("字幕大小选择")).Changed() {
					a.subSize = subSizes[slices.Index(labels, label)].scale
				}
			})
			merge := !a.dmMergeOff
			row("合并重复弹幕", "刷屏内容折叠为单条，如「来了×12」", func() {
				if ui.Switch(c.Key("dmMerge"), &merge).Label(tl("合并重复弹幕开关")).Changed() {
					a.dmMergeOff = !merge
				}
			})
			if merge {
				row("合并计数样式", "彩色角标「来了×12」，或同色括号「来了(12)」", func() {
					cur := onOff(a.dmMergeText, "同色括号", "彩色角标")
					seg("dmMergeText", "合并计数样式", cur, []string{"彩色角标", "同色括号"}, func(v string) {
						a.dmMergeText = v == "同色括号"
					})
				})
			}
			hoverHold := a.dmHoverHold
			row("悬停高亮弹幕", "鼠标移到弹幕上时原地停住并高亮显示；默认关闭以避免与点击暂停冲突", func() {
				if ui.Switch(c.Key("dmHoverHold"), &hoverHold).Label(tl("悬停高亮弹幕开关")).Changed() {
					a.dmHoverHold = hoverHold
				}
			})
			row("弹幕屏蔽词", "含以下词的弹幕不显示，仅保存在本机", func() {
				ui.Row(c.Key("dmBlock-wrap")).Width(210).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
					Background(pal.searchTint).Border(1, onOff(c.Focused(a.dmBlockBox), pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key("dmBlock"), &a.dmBlockText).Bind(&a.dmBlockBox).Grow(1).Placeholder(tl("输入词，回车添加")).FontSize(12.5).Label(tl("添加屏蔽词"))
					if in.Submitted() && strings.TrimSpace(a.dmBlockText) != "" {
						a.setDanmakuBlock(append(slices.Clone(a.dmBlock), a.dmBlockText))
						a.dmBlockText = ""
					}
				})
			})
			if len(a.dmBlock) > 0 {
				ui.Row(c.Key("dmBlock-list")).Wrap().Gap(6).Padding(0, 16, 12, 16).Children(func() {
					for i, w := range a.dmBlock {
						b := ui.ButtonBase(c.Key("dmBlock:"+w)).Row().Height(24).PaddingX(10).Gap(5).Radius(12).AlignItems(ui.Center).
							FocusRing(false).Label(tl("移除屏蔽词 "+w)).Border(1, pal.hairline)
						b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg))
						b.Children(func() {
							ui.Text(c, tl(w)).FontSize(12).TextColor(pal.text).SingleLine()
							ui.Icon(c, iconClose).Size(10, 10).TextColor(pal.muted)
						})
						if b.Clicked() {
							a.setDanmakuBlock(slices.Delete(slices.Clone(a.dmBlock), i, i+1))
						}
					}
				})
			}
			row("启用侧栏字幕列表", "播放器侧栏显示「字幕」，列出全部字幕，可搜索、点击跳转", func() {
				ui.Switch(c.Key("subtitleSidebar"), &a.subPanel.sidebar).Label(tl("启用侧栏字幕列表开关"))
			})
			row("AI 字幕识别完成后自动缓存为本地 .srt", "视频播放到结尾且识别完整时保存，再次播放直接载入，不再重复识别", func() {
				ui.Switch(c.Key("aiSubAutoCache"), &a.subPanel.aiCache).Label(tl("AI 字幕自动缓存开关"))
			})
			aiPill := onOff(a.aiSub.cfg.Ready(), "已配置", "未配置")
			disclosure("aisub", "AI 实时字幕接口", "自填 OpenAI 兼容语音识别与翻译接口", aiPill, a.aiSub.cfg.Ready(), &a.settingsAISubOpen, func() {
				a.aiSubRows(c, row)
			})
		})
		ui.Text(c, tl("倍速、清晰度、清屏与弹幕样式请在播放栏实时调整")).FontSize(12).TextColor(pal.muted).Margin(10, 4, 0, 4)

	case settingsLook:
		group("界面外观", func() {
			row("主题模式", "切换界面的明暗外观", func() {
				labels := make([]string, len(themeChoices))
				cur := themeChoices[0].label
				for i, tc := range themeChoices {
					labels[i] = tc.label
					if tc.key == a.theme {
						cur = tc.label
					}
				}
				segAt("themeMode", "外观主题选择", cur, labels, func(v string, origin ui.Point) {
					if idx := slices.Index(labels, v); idx >= 0 {
						a.setThemeAt(c, themeChoices[idx].key, origin)
					}
				})
			})
			row("界面语言 · Language", "界面菜单与提示文字语言", func() {
				wasEn := uiEnglish.Load()
				langSegmented(c)
				if uiEnglish.Load() != wasEn {
					a.refreshTrayMenu()
				}
			})
			zoomNote := "文字与按钮整体缩放"
			if name := a.keysName(zoomKeyName, actZoomIn, actZoomOut, actZoomReset); name != "" {
				zoomNote = "文字与按钮整体缩放，也可按 " + name
			}
			row("界面缩放", zoomNote, func() {
				labels := make([]string, len(uiScales))
				cur := ""
				for i, s := range uiScales {
					labels[i] = fmt.Sprintf("%d%%", int(math.Round(float64(s)*100)))
					if s == a.zoomScale() {
						cur = labels[i]
					}
				}
				seg("uiScale", "界面大小选择", cur, labels, func(v string) {
					a.uiScale = uiScales[slices.Index(labels, v)]
				})
			})
			a.wheelZoomRows(c, row, seg)
			fontDesc := "优化文字显示清晰度，支持选择常用字体或输入系统已安装的自定义字体"
			if res := a.resolveCurrentUIFont(); res.missing {
				fontDesc = "未安装所选字体，暂用系统字体。安装后重启应用即可使用"
			} else if a.uiFont == "" && res.matched != "" {
				fontDesc = fmt.Sprintf(tl("已自动选择 %s。想用系统字体，请选「跟随系统」"), res.matched)
			} else if res.matched != "" {
				fontDesc = fmt.Sprintf(tl("当前使用的字体：%s"), res.matched)
			}
			row("界面字体", fontDesc, func() {
				labels := make([]string, 0, len(uiFontPresets)+1)
				for _, p := range uiFontPresets {
					labels = append(labels, p.label)
				}
				labels = append(labels, uiFontCustomLabel)
				choice := a.uiFontSelectLabel()
				if trSelect(c.Key("uiFont"), &choice, labels).Width(176).Label(tl("界面字体选择")).Changed() {
					if choice == uiFontCustomLabel {
						a.uiFontCustom = true
						if strings.TrimSpace(a.uiFontDraft) == "" && a.uiFont != "" {
							a.uiFontDraft = a.uiFont
						}
					} else {
						for _, p := range uiFontPresets {
							if p.label == choice {
								a.setUIFont(p.value)
								if p.value != "" {
									if res := a.resolveCurrentUIFont(); res.missing {
										a.toast = fmt.Sprintf(tl("系统未安装「%s」，已回退到系统默认字体"), tl(p.label))
									}
								}
								break
							}
						}
					}
				}
			})
			if a.uiFontCustom {
				row("自定义字体", "输入已安装的字体名称，多个字体用逗号分隔，按顺序尝试。留空恢复默认", func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						in := ui.TextInput(c.Key("uiFontCustom"), &a.uiFontDraft).Bind(&a.uiFontBox).Width(176).Height(28).
							Placeholder(tl("例如 Sarasa Gothic SC")).Label(tl("自定义字体名称"))
						if in.Submitted() {
							a.applyCustomUIFont(a.uiFontDraft)
						}
						if ui.Button(c.Key("uiFontApply"), tl("应用")).Clicked() {
							a.applyCustomUIFont(a.uiFontDraft)
						}
					})
				})
			}
			row("侧栏显示文字", "左侧栏图标下方常驻名称，宽度不变", func() {
				ui.Switch(c.Key("dockLabels"), &a.dockLabels).Label(tl("侧栏显示文字开关"))
			})
			row("自动隐藏侧栏", "左侧栏收起让内容用满宽度，鼠标移到窗口左边缘时滑出", func() {
				modes := []dockAwayMode{dockAwayOff, dockAwayPlaying, dockAwayAlways}
				labels := []string{onOff(uiEnglish.Load(), "Off", "关闭"), "仅播放", "始终"}
				cur := labels[slices.Index(modes, a.dockAwayMode)]
				seg("dockAway", "自动隐藏侧栏选择", cur, labels, func(v string) {
					a.dockAwayMode = modes[slices.Index(labels, v)]
				})
			})
		})

		group("窗口行为", func() {
			row("切走窗口时", "切到其他程序或最小化窗口时的播放行为（小窗支持抖音、红果和 B 站，网易云音乐不弹小窗）", func() {
				labels, cur := make([]string, len(blurActions)), ""
				for i, b := range blurActions {
					labels[i] = b.label
					if b.value == a.blurAction {
						cur = b.label
					}
				}
				seg("blurAction", "切走窗口时选择", cur, labels, func(v string) {
					a.blurAction, a.blurResume, a.blurPip = blurActions[slices.Index(labels, v)].value, nil, false
				})
			})
			if a.blurAction == blurPause {
				row("直播时不自动暂停", "切到其他程序或最小化窗口时，直播继续播放，视频仍会暂停", func() {
					ui.Switch(c.Key("blurKeepLive"), &a.blurKeepLive).Label(tl("直播时不自动暂停开关"))
				})
			}
			row("关闭主窗口时", "保留到后台会释放播放器、网页内核与缓存，保持极低占用；点托盘图标恢复，右键退出", func() {
				cur := a.closeAction.label()
				seg("closeAction", "关闭主窗口时行为", cur, closeActionLabels, func(v string) {
					a.setCloseAction(closeActionForLabel(v))
				})
			})
			row("最小化窗口时缩到托盘", "最小化时可按设置暂停或打开小窗。缩到托盘后，任务栏图标会隐藏，第三方 Dock 也可能不再显示窗口", func() {
				ui.Switch(c.Key("minimizeToTray"), &a.minimizeToTray).Label(tl("最小化窗口时缩到托盘"))
			})
			row("托盘图标常驻", "启动后始终在系统托盘显示图标，关闭或恢复窗口后仍保持常驻", func() {
				on := a.alwaysShowTray
				if ui.Switch(c.Key("alwaysShowTray"), &on).Label(tl("托盘图标常驻开关")).Changed() {
					a.setAlwaysShowTray(on)
				}
			})
			row("缩到托盘时继续播放", "适合听音乐。关闭或最小化到托盘后继续在后台播放，不会自动暂停或打开小窗", func() {
				ui.Switch(c.Key("trayKeepsPlaying"), &a.trayKeepsPlaying).Label(tl("缩到托盘时继续播放"))
			})
			row("小窗方向", "自动跟随视频横竖；固定后换视频不再翻转窗口，画面加黑边完整显示，小窗底栏也能切换", func() {
				labels, cur := make([]string, len(pipShapes)), ""
				for i, p := range pipShapes {
					labels[i] = p.label
					if p.value == a.pipShape {
						cur = p.label
					}
				}
				seg("pipShape", "小窗方向选择", cur, labels, func(v string) {
					a.setPipShape(pipShapes[slices.Index(labels, v)].value)
				})
			})
			seeThroughNote := onOff(a.seeThroughUnpinned, "调节主窗口与小窗透明度，也可右键置顶按钮", "窗口置顶和小窗时生效，也可右键置顶按钮") // #485
			if name := a.keysName(seeThroughKeyName, actSeeThroughDown, actSeeThroughUp); name != "" {
				seeThroughNote = "窗口置顶和小窗时生效，也可按 " + name + " 或右键置顶按钮"
				if a.seeThroughUnpinned {
					seeThroughNote = "调节主窗口与小窗透明度，也可按 " + name + " 或右键置顶按钮"
				}
			}
			row("透明度", seeThroughNote, func() {
				tenths := math.Round(a.seeThrough * 10) // whole steps: a step of 0.1 snaps 0.7 down to 0.6
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("seeThrough"), &tenths, 0, maxSeeThrough*10).Step(1).Width(150).Label(tl("窗口透明度")).Changed() {
						a.setSeeThrough(tenths / 10)
					}
					ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(a.seeThrough*100)))).FontSize(13).TextColor(pal.muted).Width(36)
				})
			})
			row("未置顶时也应用透明度", "关闭时只有置顶窗口和小窗变透明，快捷键调透明度会先置顶；开启后主窗口不置顶也按透明度显示", func() {
				if ui.Switch(c.Key("seeThroughUnpinned"), &a.seeThroughUnpinned).Label(tl("未置顶时也应用透明度开关")).Changed() {
					a.syncAlwaysOnTop()
				}
			})
			if runtime.GOOS == "windows" {
				row("兼容渲染模式（禁用 GPU 界面渲染）", "遇到画面泛白、过曝、花屏或与游戏监控叠加层冲突时开启，重启后生效", func() {
					if ui.Switch(c.Key("softwareRender"), &a.softwareRender).Label(tl("兼容渲染模式开关")).Changed() {
						a.toast = tl(onOff(a.softwareRender, "已开启兼容渲染模式，重启 Jvideo 后生效", "已恢复 GPU 加速渲染，重启 Jvideo 后生效"))
					}
				})
				row("全屏时使用最大化窗口形态", "下次进入全屏时，仍可从屏幕顶边呼出灵动岛、顶部状态栏等工具", func() {
					ui.Switch(c.Key("fullScreenMaximized"), &a.fullScreenMaximized).Label(tl("全屏时使用最大化窗口形态"))
				})
			}
		})

	case settingsChannels:
		group("平台账号", func() {
			if (a.c != nil || a.newDouyinClient != nil || a.openLoginFn != nil) && a.isModeEnabled(modeDouyin) {
				douyinAccountRow()
			}
			if a.isModeEnabled(modeHongguo) {
				a.hgAccountSettingsRow(c, row)
			}
			if a.isModeEnabled(modeBili) {
				biliAccountRow()
			}
			if a.isModeEnabled(modeNetease) {
				neteaseAccountRow()
			}
			if a.isModeEnabled(modeFanqie) {
				a.fqAccountSummaryRow(c, row)
			}
			if a.isModeEnabled(modeWeread) {
				a.wrAccountRow(c, row)
			}
		})

		enabledCount := len(a.enabledModeList())
		group(fmt.Sprintf("功能模块（已启用 %d / %d 个）", enabledCount, len(modeCatalog)), func() {
			for idx, item := range modeCatalog {
				item := item
				enabled := a.isModeEnabled(item.mode)
				active := a.mode == item.mode
				onlyOne := enabled && enabledCount <= 1
				if idx > 0 {
					ui.Box(c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
				}
				rows++
				ui.Row(c.Key("mod-row-"+item.mode.String())).Gap(14).AlignItems(ui.Center).MinHeight(60).Padding(11, 16, 11, 16).Children(func() {
					ui.Image(c, item.icon()).Size(26, 26).Shrink(0)
					ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(item.title)).FontSize(13.5).FontWeight(600).TextColor(onOff(enabled, pal.strong, pal.muted)).SingleLine()
							statusText := "未安装"
							statusBg := pal.raised
							statusCol := pal.faint
							switch {
							case active:
								statusText = "当前使用"
								statusBg = pal.accent.Alpha(0.16)
								statusCol = pal.accent
							case enabled:
								statusText = "已启用"
								statusBg = pal.raised
								statusCol = pal.muted
							}
							ui.Box(c).Padding(2, 7).Radius(999).Background(statusBg).Children(func() {
								ui.Text(c, tl(statusText)).FontSize(11).FontWeight(600).TextColor(statusCol).SingleLine()
							})
						})
						desc := item.summary
						switch item.mode {
						case modeDouyin:
							if !a.hasWebView2Runtime() {
								desc += " · 缺少 WebView2 运行时（登录必需，添加后自动安装）"
							}
						case modeHongguo:
							if !a.hasHEVCDecoder() {
								desc += " · 缺少 HEVC 视频扩展（播放必需，添加后自动安装）"
							}
						case modeBili:
							if !a.hasHEVCDecoder() {
								desc += " · 推荐安装 HEVC 视频扩展（开启高清硬解）"
							}
						case modeNetease, modeFanqie, modeWeread:
							desc += " · 无需额外系统组件"
						}
						ui.Text(c, tl(desc)).FontSize(12).TextColor(pal.muted)
					})
					ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
						if enabled {
							if !active {
								if ui.Button(c.Key("mod-open-"+item.mode.String()), tl("打开")).Label(tl("打开" + item.title)).Clicked() {
									a.settingsOpen = false
									a.switchMode(item.mode)
								}
							}
							on := true
							sw := ui.Switch(c.Key("mod-sw-"+item.mode.String()), &on).Label(tl("启用" + item.title))
							if onlyOne {
								sw.Disabled(true).Tooltip(tl("至少保留一个功能模块"))
							} else if sw.Changed() {
								a.setModeEnabled(item.mode, on)
							}
						} else {
							if ui.Button(c.Key("mod-add-"+item.mode.String()), tl("添加")).Label(tl("添加" + item.title)).Clicked() {
								a.setModeEnabled(item.mode, true)
							}
						}
					})
				})
			}
			if disabled := a.disabledModeList(); len(disabled) > 0 {
				row("启用全部功能", "一次性添加所有未启用的平台模块，并自动补齐所需组件", func() {
					if ui.Button(c.Key("mod-enable-all"), tl("全部添加")).Clicked() {
						a.enabledModes = nil
						a.saveSettings()
						a.toast = fmt.Sprintf("已启用全部 %d 个功能模块", len(modeCatalog))
						for _, dm := range disabled {
							if msg := a.ensureModuleResources(dm); msg != "已添加 "+modeTitle(dm) {
								a.toast = "已启用全部功能，正在自动补齐所需运行组件…"
							}
						}
						a.redraw()
					}
				})
			}
		})

		needWV2 := a.isModeEnabled(modeDouyin)
		needHEVC := a.isModeEnabled(modeHongguo) || a.isModeEnabled(modeDouyin) || a.isModeEnabled(modeBili)
		if (needWV2 && !a.hasWebView2Runtime()) || (needHEVC && !a.hasHEVCDecoder()) || a.wv2ModInstalling || a.wv2ModErr != "" || a.hevc.state == hevcFixInstalling || a.hevc.state == hevcFixFailed {
			group("所需运行组件", func() {
				if needWV2 {
					wvReady := a.hasWebView2Runtime()
					note := "抖音登录与互动必需，当前未检测到可用运行时"
					switch {
					case wvReady:
						note = "已安装 · 抖音登录与互动已就绪"
					case a.wv2ModInstalling:
						note = a.wv2ModStatus
						if note == "" {
							note = "正在安装 WebView2 运行时…"
						}
					case a.wv2ModErr != "":
						note = "自动安装未完成：" + a.wv2ModErr
					}
					row("WebView2 运行时", note, func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							switch {
							case wvReady:
								ui.Text(c, tl("已就绪")).FontSize(12.5).FontWeight(600).TextColor(pal.muted).SingleLine()
							case a.wv2ModInstalling:
								ui.Button(c.Key("mod-wv2-installing"), tl("安装中…")).Disabled(true)
							default:
								if a.wv2ModErr != "" {
									if ui.Button(c.Key("mod-wv2-browser"), tl("浏览器下载")).Clicked() {
										a.openWebView2DownloadPage()
									}
								}
								btnLabel := onOff(a.wv2ModErr != "", "重试安装", "一键安装")
								if ui.Button(c.Key("mod-wv2-install"), tl(btnLabel)).Label(tl("安装 WebView2 运行时")).Clicked() {
									a.installWebView2ForModule()
								}
							}
						})
					})
				}
				if needHEVC {
					hevcReady := a.hasHEVCDecoder()
					note := "红果短剧播放必需，抖音/B站 1080P/4K 高清硬解推荐"
					switch {
					case hevcReady:
						note = "已安装 · 支持红果短剧播放与高清视频硬解"
					case a.hevc.state == hevcFixInstalling:
						note = fmt.Sprintf("正在下载并安装微软免费 HEVC 视频扩展… %d%%", a.hevc.percent)
					case a.hevc.state == hevcFixFailed:
						note = "自动安装未成功，可重试或前往微软商店免费获取"
					}
					row("HEVC 视频扩展", note, func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							switch {
							case hevcReady:
								ui.Text(c, tl("已就绪")).FontSize(12.5).FontWeight(600).TextColor(pal.muted).SingleLine()
							case a.hevc.state == hevcFixInstalling:
								ui.Button(c.Key("mod-hevc-installing"), tl("安装中…")).Disabled(true)
							default:
								if a.hevc.state == hevcFixFailed {
									if ui.Button(c.Key("mod-hevc-store"), tl("打开微软商店")).Clicked() {
										if a.openExternalURL != nil {
											_ = a.openExternalURL(hevcStoreURL)
										} else {
											_ = openExternalBrowser(hevcStoreURL)
										}
									}
								}
								btnLabel := onOff(a.hevc.state == hevcFixFailed, "重试安装", "一键安装")
								if ui.Button(c.Key("mod-hevc-install"), tl(btnLabel)).Label(tl("安装 HEVC 视频扩展")).Clicked() {
									a.startHEVCInstall(false, false, func() {
										a.toast = "HEVC 视频扩展安装完成"
									})
								}
							}
						})
					})
				}
			})
		}

		a.modeSettings(c, group, row)
		group("搜索历史", func() {
			disclosure("isolated-search", "独立搜索历史", "开启后只显示本模式的搜索记录，也不向其他模式共享", "", false, &a.hubUI.isolationOpen, func() {
				for _, src := range hub.Sources() {
					label := src.Label()
					row(label, "", func() {
						on := a.isolatedSearch[src]
						if ui.Switch(c.Key("isolated-search:"+string(src)), &on).Label(tl(fmt.Sprintf("%s 独立搜索历史", label))).Changed() {
							a.toggleSearchIsolation(src)
						}
					})
				}
			})
			a.settingsSearchRetentionRows(sui)
		})
		if a.isModeEnabled(modeDouyin) {
			a.dyDockSettings(c, group, row)
		}
		if a.isModeEnabled(modeBili) {
			a.biliLayout().settings(c, group, row, "bili-dock", "B 站侧栏", "恢复 B 站侧栏的默认顺序并显示所有入口", nil, a.leaveHiddenBiliPage)
		}

		// Downloads work in 抖音, 红果短剧 and 哔哩哔哩, so their options show
		// whenever any of them is on, not only with 抖音 (#473, #479).
		if a.isModeEnabled(modeDouyin) || a.isModeEnabled(modeHongguo) || a.isModeEnabled(modeBili) {
			group("下载", func() {
				dlDir, _, custom, _ := a.resolvedDownloadDir()
				dirNote := "默认：系统「下载」文件夹"
				if dlDir != "" {
					if custom {
						dirNote = dlDir
					} else {
						dirNote = "默认：" + dlDir
					}
				}
				row("下载目录", dirNote, func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						pickBtn := ui.Button(c.Key("download-dir-pick"), tl(onOff(a.pickingDownloadDir, "选择中…", "选择目录"))).Label(tl("选择下载目录"))
						if a.pickingDownloadDir {
							pickBtn.Disabled(true)
						} else if pickBtn.Clicked() {
							a.chooseDownloadDir(dlDir, func(picked string) {
								a.downloadDir = picked
								a.saveSettings()
								a.toast = "下载目录已设为 " + picked
							})
						}
						if dlDir != "" {
							if ui.Button(c.Key("download-dir-open"), tl("打开")).Label(tl("打开下载目录")).Clicked() {
								a.openDownloadPath(dlDir, false)
							}
						}
						if custom {
							if ui.Button(c.Key("download-dir-reset"), tl("恢复默认")).Label(tl("恢复默认下载目录")).Clicked() {
								a.downloadDir = ""
								a.saveSettings()
								a.toast = "已恢复默认下载目录"
							}
						}
					})
				})
				confirmBefore := !a.downloadConfirmOff
				row("下载前确认", "点击下载时先确认保存位置和文件名，避免误触直接开始下载", func() {
					if ui.Switch(c.Key("downloadConfirm"), &confirmBefore).Label(tl("下载前确认开关")).Changed() {
						a.downloadConfirmOff = !confirmBefore
					}
				})
				row("下载时保存封面", "剧集与合集目录保存 poster.jpg，单视频保存同名 .jpg，适配 Emby / Jellyfin / Plex 媒体库", func() {
					ui.Switch(c.Key("downloadCover"), &a.dl.saveCover).Label(tl("下载时保存封面开关"))
				})
				row("下载时保存字幕与弹幕", "同时保存可用的 .srt 字幕与 .ass / .xml 弹幕到视频同目录，获取失败不影响视频下载", func() {
					ui.Switch(c.Key("downloadDanmakuSub"), &a.dl.saveDanmakuSub).Label(tl("下载时保存字幕与弹幕开关"))
				})
				row("下载视频时同步下载可用字幕", "抖音与 B 站视频有字幕时，同时保存同名 .srt 到视频旁，不含弹幕", func() {
					ui.Switch(c.Key("downloadWithSubtitles"), &a.subPanel.dlSubs).Label(tl("下载视频时同步下载可用字幕开关"))
				})
				row("弹幕保存格式", "ASS 可被 PotPlayer / MPV / VLC / Jellyfin / Emby 自动加载，XML 供内置离线播放与归档工具使用", func() {
					cur := "ASS + XML"
					switch normalizeDanmakuFormat(a.dl.danmakuFormat) {
					case danmakuFormatASS:
						cur = "仅 ASS"
					case danmakuFormatXML:
						cur = "仅 XML"
					}
					seg("downloadDanmakuFormat", "弹幕保存格式选择", cur, []string{"ASS + XML", "仅 ASS", "仅 XML"}, func(v string) {
						switch v {
						case "仅 ASS":
							a.dl.danmakuFormat = danmakuFormatASS
						case "仅 XML":
							a.dl.danmakuFormat = danmakuFormatXML
						default:
							a.dl.danmakuFormat = danmakuFormatBoth
						}
					})
				})
				row("批量转换已有弹幕", "将当前下载目录中已有的 .xml 弹幕批量转换为 .ass，已存在同名 .ass 时自动跳过", func() {
					b := ui.Button(c.Key("dl-convert-xml-ass"), tl(onOff(a.dl.convertingASS, "转换中…", "转换 XML 为 ASS")))
					if a.dl.convertingASS {
						b.Disabled(true)
					} else if b.Clicked() {
						a.startBatchConvertDanmakuASS()
					}
				})
			})
		}

		group("各频道专属选项", func() {
			if a.isModeEnabled(modeDouyin) {
				dyCol := ui.Column(c.Key("settings-mode-douyin")).FillWidth()
				if a.settingsScrollMode == modeDouyin.String() {
					a.settingsScrollMode = ""
					dyCol.ScrollIntoView()
				}
				dyCol.Children(func() {
					disclosure("pick-tabs", "精选分类管理", "选择精选页顶部显示的分类，至少保留一个", "", false, &a.settingsPickTabsOpen, func() {
						for _, tab := range dy.Tabs {
							row(tab.Name, "", func() {
								shown := !slices.Contains(a.hiddenPickTabs, tab.ID)
								last := shown && len(a.hiddenPickTabs) == len(dy.Tabs)-1
								if ui.Switch(c.Key(fmt.Sprintf("pick-tab-%d", tab.ID)), &shown).Label(tl("显示 " + tab.Name)).Disabled(last).Changed() {
									if shown {
										a.setHiddenPickTabs(slices.DeleteFunc(slices.Clone(a.hiddenPickTabs), func(id int) bool { return id == tab.ID }))
									} else {
										a.setHiddenPickTabs(append(a.hiddenPickTabs, tab.ID))
									}
								}
							})
						}
						if len(a.hiddenPickTabs) > 0 {
							row("显示全部精选分类", "", func() {
								if ui.Button(c.Key("pick-tabs-reset"), tl("恢复默认")).Clicked() {
									a.setHiddenPickTabs(nil)
								}
							})
						}
					})
					a.dmNotificationRows(c, row)
					row("点赞不计入通知红点", "通知铃铛的未读数只算评论、回复与关注，下次启动生效", func() {
						ui.Switch(c.Key("quietLikes"), &a.quietLikes).Label(tl("点赞不计入通知红点开关"))
					})
					row("隐藏抖音热搜", "搜索框下不再展示热搜榜，输入时的联想词照常", func() {
						on := a.hideDouyinHot
						if ui.Switch(c.Key("hideDouyinHot"), &on).Label(tl("隐藏抖音热搜开关")).Changed() {
							a.setHideDouyinHot(on)
						}
					})
					row("隐藏抖音猜你想搜", "搜索框下不再显示抖音推荐的搜索词，也不再请求；与「隐藏抖音热搜」互不影响", func() {
						on := a.hideGuess
						if ui.Switch(c.Key("hideDouyinGuess"), &on).Label(tl("隐藏抖音猜你想搜开关")).Changed() {
							a.setHideDouyinGuess(on)
						}
					})
					a.appFeedRows(sui)
					a.gridLayoutRows(sui)
					startPageRow("startPage", "抖音启动默认页", "打开抖音时默认进入的页面，选「推荐」直接播放第一个视频", "启动默认页选择", douyinStartPages, &a.startPage)
					qualityRow := func(key, title, label, cur string, choices []string, set func(string)) {
						row(title, "所选档位不可用时优先选择较低档位，播放栏显示实际档位", func() {
							if cur == "" {
								cur = "智能"
							}
							if trSelect(c.Key(key), &cur, choices).Width(140).Label(tl(label)).Changed() {
								set(cur)
							}
						})
					}
					qualityRow("douyinQuality", "视频清晰度", "视频清晰度选择", a.quality, qualityChoices, a.setQuality)
					qualityRow("douyinLiveQuality", "直播清晰度", "直播清晰度选择", a.liveQuality, dyLiveQualityChoices, a.setLiveQuality)
					row("双击视频画面", "仅影响鼠标左键，双击空格仍为点赞", func() {
						labels := []string{doubleLike: "点赞", doubleFullscreen: "全屏", doublePlayPause: "播放/暂停", doubleNone: "无", doubleLocalBookmark: "加入本地收藏夹"}
						seg("douyinDoubleClick", "双击视频画面", labels[a.douyinDoubleClick], labels, func(v string) {
							a.douyinDoubleClick = dyDoubleClick(slices.Index(labels, v))
						})
					})
				})
			}

			if a.isModeEnabled(modeHongguo) {
				startPageRow("hgStartPage", "红果启动默认页", "打开红果短剧时默认进入的页面", "红果启动默认页选择", hgStartPages, &a.hgStartPage)
				row("播放页鼠标滚轮", "按住 Alt 滚动可临时切换操作", func() {
					cur := onOff(a.hgWheelEpisode, "上下集切换", "音量调节")
					seg("hgWheelAction", "播放页鼠标滚轮", cur, []string{"音量调节", "上下集切换"}, func(v string) {
						a.hgWheelEpisode = v == "上下集切换"
					})
				})
				hgAutoNext := !a.hgAutoNextOff
				row("红果自动连播下一集", "播完当前剧集后自动切换到下一集", func() {
					if ui.Switch(c.Key("hgAutoNext"), &hgAutoNext).Label(tl("红果自动连播开关")).Changed() {
						a.hgAutoNextOff = !hgAutoNext
					}
				})
				hgNextSeason := !a.hgNextSeasonOff
				row("红果短剧自动连播下一季", "多季短剧播完末集后自动续播下一季第 1 集", func() {
					if ui.Switch(c.Key("hgNextSeason"), &hgNextSeason).Label(tl("自动连播下一季开关")).Changed() {
						a.hgNextSeasonOff = !hgNextSeason
					}
				})
				hgQ := a.hgQuality
				if hgQ == "" {
					hgQ = "智能"
				}
				row("红果默认清晰度", "智能：按网速自动选择", func() {
					if trSelect(c.Key("hgQuality"), &hgQ, hgQualityChoices).Width(120).Label(tl("红果清晰度")).Changed() {
						a.setHGDefaultQuality(hgQ)
					}
				})
				if a.hgOpenAhead { // Windows
					row("单解码引擎", "播放快结束时卡死可开启：不再提前打开下一集，切集会慢一点，封面预览也会停用。较旧的核显默认开启", func() {
						on := a.oneEngine()
						if ui.Switch(c.Key("hgOneEngine"), &on).Label(tl("红果单解码引擎开关")).Changed() {
							a.setOneEngine(on)
						}
					})
				}
			}

			if a.isModeEnabled(modeBili) {
				biliCol := ui.Column(c.Key("settings-mode-bili")).FillWidth()
				if a.settingsScrollMode == modeBili.String() {
					a.settingsScrollMode = ""
					biliCol.ScrollIntoView()
				}
				biliCol.Children(func() {
					startPageRow("biliStartPage", "B站启动默认页", "打开哔哩哔哩时默认进入的页面", "B站启动默认页选择", biliStartPages, &a.biliStartPage)
					row("窗口模式", "多窗口模式下，点击 B 站视频会独立弹出播放窗口，可同时观看多个视频", func() {
						cur := onOff(a.biliMultiWindow(), "多窗口", "单窗口")
						seg("biliWindowMode", "窗口模式选择", cur, []string{"单窗口", "多窗口"}, func(v string) {
							a.setBiliWindowMode(onOff(v == "多窗口", biliWindowModeMulti, biliWindowModeSingle))
						})
					})
					if a.biliMultiWindow() {
						row("自动聚焦播放窗口", "多窗口模式下，切回 B 站时聚焦最近活跃的播放窗口，关闭后聚焦主窗口", func() {
							cur := onOff(a.settingsSave.biliFocusMainOnReturn, "关", "开")
							seg("biliFocusPlayerOnReturn", "自动聚焦播放窗口", cur, []string{"关", "开"}, func(v string) {
								a.settingsSave.biliFocusMainOnReturn = v == "关"
							})
						})
						row("切换窗口时暂停", "切到 Jvideo 的其他窗口时暂停播放，切回来后手动继续", func() {
							ui.Switch(c.Key("biliPauseOnSwitch"), &a.biliPauseOnSwitch).Label(tl("切换窗口时暂停开关"))
						})
					}
					autoPip := !a.biliAutoPipOff
					row("离开播放页自动小窗", "视频、番剧或直播播放时，返回或切换页面自动弹出小窗继续播放", func() {
						if ui.Switch(c.Key("biliAutoPip"), &autoPip).Label(tl("B站自动小窗开关")).Changed() {
							a.biliAutoPipOff = !autoPip
						}
					})
					biliAutoNext := !a.biliAutoNextOff
					row("分 P / 番剧自动连播", "播完当前分 P 或剧集后自动播放下一集", func() {
						if ui.Switch(c.Key("biliAutoNext"), &biliAutoNext).Label(tl("B站自动连播开关")).Changed() {
							a.biliAutoNextOff = !biliAutoNext
						}
					})
					row("B站默认清晰度", "智能：按账号权限自动选择最高画质", func() {
						labels := make([]string, len(biliQualitySpecs))
						for i, spec := range biliQualitySpecs {
							labels[i] = spec.label
						}
						label := biliQualitySettingLabel(a.biliQuality)
						if trSelect(c.Key("biliQuality"), &label, labels).Width(120).Label(tl("B站清晰度")).Changed() {
							a.setBiliDefaultQuality(biliQualitySpecs[slices.Index(labels, label)].qn)
						}
					})
					row("默认最高音质", "不支持杜比解码的设备可选「无损」或「192K」，也可在每个视频播放栏单独切换音质", func() {
						labels := []string{"最高（含杜比）", "无损", "192K", "132K", "64K"}
						tiers := []string{bili.AudioTierHighest, bili.AudioTierFLAC, bili.AudioTier192K, bili.AudioTier132K, bili.AudioTier64K}
						cur := labels[slices.Index(tiers, bili.NormalizeAudioTier(a.biliAudioQuality))]
						seg("biliAudioQuality", "默认最高音质", cur, labels, func(v string) {
							a.biliAudioQuality = tiers[slices.Index(labels, v)]
						})
					})
					density := func(scope, key, label string) {
						labels := make([]string, len(biliGridSpecs))
						cur := ""
						norm := normalizeBiliGridDensity(a.biliDensity(scope))
						for i, spec := range biliGridSpecs {
							labels[i] = spec.label
							if spec.key == norm {
								cur = spec.label
							}
						}
						seg(key, label, cur, labels, func(v string) {
							a.setBiliDensity(scope, biliGridSpecs[slices.Index(labels, v)].key)
						})
					}
					row("首页卡片密度", "控制 B 站首页与热门页每行视频卡片列数", func() {
						density("home", "biliGridDensity", "首页卡片密度选择")
					})
					row("动态卡片密度", "控制 B 站关注动态页每行卡片列数（默认 4 列）", func() {
						density("dynamic", "biliDynamicGridDensity", "动态卡片密度选择")
					})
					a.biliCDNSection(sui)
					row("视频卡片悬停预览", "鼠标停在封面上时静音播放视频片段", func() {
						on := !a.settingsSave.biliNoHoverPreview
						if ui.Switch(c.Key("biliHoverPreview"), &on).Label(tl("视频卡片悬停预览开关")).Changed() {
							a.settingsSave.biliNoHoverPreview = !on
							if !on && a.bili != nil {
								a.bili.stopPreview()
							}
						}
					})
					row("稍后再看播完移出", biliWatchLaterDropNote, func() {
						ui.Switch(c.Key("biliWatchLaterDrop"), &a.settingsSave.biliWatchLaterDrop).Label(tl("稍后再看播完移出开关"))
					})
					for i, what := range [2]struct{ key, title, note string }{
						{"biliRightClick", "B 站画面右键单击", "在 B 站视频画面上按一下鼠标右键"},
						{"biliRightDouble", "B 站画面右键双击", "设了双击时，单击会稍等片刻确认不是双击"},
					} {
						row(what.title, what.note, func() {
							labels, cur := make([]string, len(biliRightActions)), ""
							for j, r := range biliRightActions {
								labels[j] = r.label
								if r.value == a.biliRight[i] {
									cur = r.label
								}
							}
							if trSelect(c.Key(what.key), &cur, labels).Width(120).Label(tl(what.title)).Changed() {
								a.biliRight[i] = biliRightActions[slices.Index(labels, cur)].value
							}
						})
					}
					sponsorActive := a.sponsor.on && strings.TrimSpace(a.sponsor.server) != ""
					disclosure("bili-sponsor", "B 站空降助手", "按社区标注跳过广告、片头片尾（SponsorBlock 协议）", onOff(sponsorActive, "已开启", "未配置"), sponsorActive, &a.settingsSponsorOpen, func() {
						a.sponsorRows(c, row)
					})
				})
			}

			if a.isModeEnabled(modeNetease) {
				startPageRow("neteaseStartPage", "网易云启动默认页", "打开网易云音乐时默认进入的页面", "网易云启动默认页选择", neteaseStartPages, &a.neteaseStartPage)
				row("网易云默认音质", "无损音质可能需要网易云会员账号", func() {
					labels := make([]string, len(netease.AllQualities))
					curQ := netease.ParseQuality(string(a.neteaseQuality))
					label := curQ.Label()
					for i, q := range netease.AllQualities {
						labels[i] = q.Label()
					}
					if trSelect(c.Key("neteaseQuality"), &label, labels).Width(120).Label(tl("网易云音质")).Changed() {
						a.neteaseSetQuality(netease.AllQualities[slices.Index(labels, label)])
					}
				})
				row("网易云默认播放模式", "队列播完后的切换方式", func() {
					labels := make([]string, len(neteasePlayModeSpecs))
					label := neteasePlayModeSpecs[0].label
					for i, spec := range neteasePlayModeSpecs {
						labels[i] = spec.label
						if spec.mode == a.neteasePlayMode {
							label = spec.label
						}
					}
					if trSelect(c.Key("neteasePlayMode"), &label, labels).Width(120).Label(tl("网易云播放模式")).Changed() {
						a.neteaseSetPlayMode(neteasePlayModeSpecs[slices.Index(labels, label)].mode)
					}
				})
				showTrans := !a.neteaseShowTransOff
				row("显示翻译歌词", "外语歌曲在歌词页同时显示中文翻译", func() {
					if ui.Switch(c.Key("neteaseShowTrans"), &showTrans).Label(tl("翻译歌词开关")).Changed() {
						a.neteaseSetShowTrans(showTrans)
					}
				})
			}

			if a.isModeEnabled(modeHongguo) {
				disclosure("channel-adv", "高级 · 红果签名与设备", "直连开关、自定义签名服务与匿名设备重置", "", false, &a.settingsChanAdvOpen, func() {
					row("红果绕过系统代理", "浏览和播放红果短剧时不使用系统代理", func() {
						if ui.Switch(c.Key("hgDirect"), &a.hgDirect).Label(tl("红果直连开关")).Changed() {
							a.reconfigureHG()
						}
					})
					row("红果匿名设备", "短剧加载失败时，可尝试重置匿名设备标识", func() {
						b := ui.Button(c.Key("hg-reset-device"), tl(onOff(a.hgResetBusy, "重置中…", "重置")))
						if a.hgResetBusy {
							b.Disabled(true)
						} else if b.Clicked() {
							a.resetHGDevice()
						}
					})
					warnBg := onOff(pal.dark, ui.RGBA(245, 158, 11, 0.12), ui.RGBA(245, 158, 11, 0.10))
					warnBd := onOff(pal.dark, ui.RGBA(251, 191, 36, 0.28), ui.RGBA(217, 119, 6, 0.28))
					warnInk := onOff(pal.dark, ui.Hex("#fbbf24"), ui.Hex("#b45309"))
					warnBody := onOff(pal.dark, ui.RGBA(253, 230, 138, 0.88), ui.RGBA(146, 64, 14, 0.90))
					ui.Row(c.Key("hg-signer-warning")).Gap(10).Padding(10, 14).Margin(8, 16, 4, 16).Radius(10).
						AlignItems(ui.Start).Background(warnBg).Border(1, warnBd).Children(func() {
						ui.Icon(c, iconWarning).Size(15, 15).TextColor(warnInk).Margin(2, 0, 0, 0)
						ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							ui.Text(c, tl("安全警告：仅限自建或可信签名服务")).FontSize(12.5).FontWeight(600).TextColor(warnInk)
							ui.Text(c, tl("日常请留空使用内置签名。配置外部签名服务会将红果请求参数发送至该服务器，请勿填写不可信的第三方地址，远程服务建议使用 HTTPS 并配置 Token。")).
								FontSize(11.5).LineHeight(1.45).TextColor(warnBody)
						})
					})
					row("红果签名服务地址", "留空使用内置签名", func() {
						field("hgSignerURL", &a.hgSignerURLBox, &a.hgSignerURL, "https://...", "红果签名服务地址")
					})
					row("红果签名 Token", "可选", func() {
						field("hgSignerToken", &a.hgSignerTokenBox, &a.hgSignerToken, "Token", "红果签名服务 Token")
					})
				})
			}
		})

		if a.isModeEnabled(modeFanqie) {
			fqCol := ui.Column(c.Key("settings-mode-fanqie"))
			if a.settingsScrollMode == modeFanqie.String() {
				a.settingsScrollMode = ""
				fqCol.ScrollIntoView()
			}
			fqCol.Children(func() {
				a.fqSettingsSection(c, group, row, seg, disclosure)
			})
		}

		if a.isModeEnabled(modeDouyin) {
			a.localSettings(c, group, row)
		}

	case settingsKeys:
		ui.Row(c.Key("keys-search-wrap")).Height(34).PaddingX(12).Gap(8).Radius(9).Margin(0, 0, 12, 0).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(a.settingsKeyBox), pal.focusBorder, pal.searchBorder)).Children(func() {
			ui.TextInputBase(c.Key("keys-search"), &a.settingsKeyQuery).Bind(&a.settingsKeyBox).Grow(1).
				Placeholder(tl("搜索快捷键，如「老板键」「清屏」「点赞」")).FontSize(12.5).Label(tl("搜索快捷键"))
			if a.settingsKeyQuery != "" {
				if iconButton(c.Key("keys-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					a.settingsKeyQuery = ""
				}
			}
		})
		q := strings.ToLower(strings.TrimSpace(a.settingsKeyQuery))
		matches := func(parts ...string) bool {
			if q == "" {
				return true
			}
			for _, p := range parts {
				if p != "" && strings.Contains(strings.ToLower(p), q) {
					return true
				}
			}
			return false
		}
		matchedAny := false
		if q == "" {
			group("", func() { a.keySchemeRows(c, row, seg) })
		}
		for _, g := range keyGroups {
			showBoss := g.title == "窗口" && matches(g.title, "老板键", "全局快捷键，按下立即暂停并隐藏到托盘，再按恢复", bossKeyLabel(a.currentBossKey()))
			var fixed []fixedKey
			for _, k := range g.fixed {
				if matches(g.title, k.what, k.name) {
					fixed = append(fixed, k)
				}
			}
			var acts []keyActionID
			for _, id := range g.acts {
				act := keyActions[id]
				desc := a.keyNote(id)
				if matches(g.title, act.what, desc, a.bound(id).name) {
					acts = append(acts, id)
				}
			}
			if !showBoss && len(fixed) == 0 && len(acts) == 0 {
				continue
			}
			matchedAny = true
			group(g.title, func() {
				if showBoss {
					bossKeyRow("老板键", "全局快捷键，按下立即暂停并隐藏到托盘，再按恢复")
				}
				for _, k := range fixed {
					row(k.what, "", func() { pill(ui.Row(c), k.name, pal.hairline) })
				}
				for _, id := range acts {
					act := keyActions[id]
					r := a.keyRec
					if r == nil || r.id != id {
						desc := a.keyNote(id)
						row(act.what, desc, func() {
							a.keyPills(c, id, pill)
						})
						continue
					}
					row(act.what, r.note, func() {
						// It holds the focus, so that Escape comes to it before 设置,
						// which would close.
						rec := ui.Row(c.Key("key-rec")).Gap(8).Focusable().FocusRing(false).Label(tl("录制" + act.what + "的快捷键")).ObserveInput(a.recordKey)
						rec.OnShortcut(0, ui.KeyEscape, func() { a.keyRec = nil })
						if r.focus {
							rec.Focus()
							r.focus = false
						} else if rec.FocusLeft() {
							a.keyRec = nil
						}
						if r.other == actNone {
							if id == actPrev || id == actNext {
								pill(rec, "按新快捷键，退格清空，Esc 取消", pal.accent)
							} else {
								pill(rec, "按下新的快捷键或鼠标侧键，Esc 取消", pal.accent)
							}
							return
						}
						rec.Children(func() {
							if ui.Button(c.Key("key-swap"), tl(onOff(r.slot < 0, "继续", "交换"))).Clicked() {
								a.bindKeyAt(id, r.slot, r.combo)
								a.keyRec = nil
							}
							if ui.Button(c.Key("key-cancel"), tl("取消")).Clicked() {
								a.keyRec = nil
							}
						})
					})
				}
			})
		}
		if !matchedAny {
			ui.Text(c, tl("没有匹配的快捷键")).FontSize(13).TextColor(pal.muted).Padding(24, 0, 24, 0)
		}

	case settingsGeneral:
		group("外部播放器", func() {
			a.extPlayerRow(c, row)
			disclosure("ext-adv", "外部播放器高级选项（4K 超分 / 插帧）", "本地视频默认外部打开、启动参数与 mpv 超分 / 画面增强 / 60·90·120 补帧", "", false, &a.settingsExtAdvOpen, func() {
				a.extPlayerAdvRows(c, row, seg)
			})
		})

		group("备份与同步", func() {
			a.backupInlineRows(c, row, disclosure)
			a.portableModeRow(c, row)
		})
		if a.webCache.roots != nil {
			group("存储空间", func() { a.webCacheRow(c, row) })
		}

		cur := a.currentAppVersion()
		verTitle := "当前版本（开发版）"
		if cur != "" {
			verTitle = "当前版本 v" + cur
		}
		note := "优先通过国内直连镜像检查，失败自动回退 GitHub Release"
		switch {
		case a.upd.checking:
			note = "正在检查新版本…"
		case a.upd.busy && a.upd.progress < 1:
			note = "正在下载新版本 " + percent(a.upd.progress)
		case a.upd.busy:
			note = "正在安装更新，完成后自动重启"
		case a.upd.err != "":
			note = a.upd.err
		case a.upd.checkErr != "":
			note = a.upd.checkErr
		case a.upd.found != nil:
			note = "发现新版本 v" + a.upd.found.Version
		case a.upd.latest:
			note = "已是最新版本"
		}
		group("关于与更新", func() {
			row(verTitle, note, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if a.upd.found != nil {
						actionLabel := "查看更新"
						if a.upd.busy {
							actionLabel = "查看进度"
						}
						if ui.Button(c.Key("update-open-dialog"), tl(actionLabel)).Clicked() {
							a.settingsOpen = false
							a.upd.whatsNewOpen = false
							a.upd.dialogOpen = true
						}
					}
					checkLabel := "检查更新"
					if a.upd.checking {
						checkLabel = "检查中…"
					}
					b := ui.Button(c.Key("update-check-now"), tl(checkLabel))
					if a.upd.checking || a.upd.busy || a.upd.check == nil {
						b.Disabled(true)
					} else if b.Clicked() {
						a.checkUpdate(true)
					}
				})
			})
			row("自动检查更新", "启动时与后台定期检查 Jvideo 正式版更新", func() {
				ui.Switch(c.Key("autoCheckUpdate"), &a.upd.auto).Label(tl("自动检查更新开关"))
			})
			row("发布页面", "在浏览器中查看 Jvideo 正式版与完整更新日志", func() {
				if ui.Button(c.Key("update-open-releases"), tl("打开发布页")).Clicked() {
					if err := mygo.Shell.OpenExternal(defaultWebsiteURL); err != nil {
						a.toast = "无法打开发布页：" + err.Error()
					}
				}
			})
			row("诊断信息", "反馈问题时附上：版本、系统、显卡、最近的日志和闪退记录", func() {
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key("diag-folder"), tl("打开文件夹")).Clicked() {
						if err := mygo.Shell.OpenPath(logDir()); err != nil {
							a.toast = "打不开日志文件夹：" + err.Error()
						}
					}
					if ui.Button(c.Key("diag-copy"), tl("复制")).Clicked() {
						a.copyDiagnostics()
					}
					if ui.Button(c.Key("github-home"), tl("GitHub 主页")).Clicked() {
						a.openInBrowser("https://github.com/deepfry666/jvideo")
					}
				})
			})
		})

		if a.upd.found != nil {
			foundItems := parseReleaseNoteItems(a.upd.found.Notes)
			group("新版本 v"+a.upd.found.Version+" 更新内容", func() {
				ui.Column(c).Gap(8).Padding(12, 16, 14, 16).Children(func() {
					if len(foundItems) > 0 {
						renderReleaseNoteItems(c, foundItems)
					} else {
						ui.Text(c, tl("包含最新功能改进与问题修复，点击上方「查看更新」了解详情并安装。")).FontSize(12.5).TextColor(pal.muted)
					}
				})
			})
		}

		if releases := a.changelogReleases(); len(releases) > 0 {
			defaultOpenVer := releases[0].Version
			if cur != "" {
				for _, rel := range releases {
					if rel.Version == cur {
						defaultOpenVer = rel.Version
						break
					}
				}
			}
			group("更新内容", func() {
				for idx, rel := range releases {
					if idx > 0 {
						ui.Box(c).Height(1).Background(pal.hairline)
					}
					expanded, hasState := a.upd.changelogOpen[rel.Version]
					if !hasState {
						expanded = rel.Version == defaultOpenVer
					}
					hdr := ui.ButtonBase(c.Key("changelog-ver-"+rel.Version)).MinHeight(46).Padding(10, 12, 10, 12).Margin(2, 4).
						Radius(10).AlignItems(ui.Center).FocusRing(false).Label(tl("版本 v" + rel.Version + " 更新内容"))
					if hdr.Hovered() {
						hdr.Background(pal.press)
					}
					hdr.Children(func() {
						ui.Row(c).Gap(8).Grow(1).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl("v"+rel.Version)).FontSize(14).FontWeight(600).TextColor(pal.strong)
							tag := ""
							switch {
							case cur != "" && rel.Version == cur:
								tag = "当前版本"
							case idx == 0 && cur == "":
								tag = "最新"
							}
							if tag != "" {
								ui.Box(c).Height(20).PaddingX(7).Radius(6).AlignItems(ui.Center).
									Background(pal.accent.Alpha(0.14)).Children(func() {
									ui.Text(c, tl(tag)).FontSize(11).FontWeight(600).TextColor(pal.accent).SingleLine()
								})
							}
							ui.Box(c).Grow(1)
							ui.Icon(c, onOff(expanded, iconChevronDown, iconNext)).Size(14, 14).TextColor(pal.faint)
						})
					})
					if hdr.Clicked() {
						if a.upd.changelogOpen == nil {
							a.upd.changelogOpen = map[string]bool{}
						}
						a.upd.changelogOpen[rel.Version] = !expanded
					}
					if expanded {
						ui.Column(c).Gap(8).Padding(2, 16, 14, 16).Children(func() {
							if rel.Intro != "" {
								ui.Text(c, tl(rel.Intro)).FontSize(12.5).TextColor(pal.muted)
							}
							renderReleaseNoteItems(c, rel.Items)
						})
					}
				}
			})
		}
	}
}

// modeSpeeds is each mode's speed as the settings keep it: nil while every
// mode plays at 1x.
func (a *app) modeSpeeds() map[string]float64 {
	var out map[string]float64
	for i := range modeCount {
		m := appMode(i)
		sp := a.speedOf(m)
		if def := a.defaultSpeedOf(m); def > 0 {
			sp = def
		}
		if sp != 1 {
			if out == nil {
				out = map[string]float64{}
			}
			out[m.String()] = sp
		}
	}
	return out
}

// defaultSpeedOptions are the choices for per-mode 全局倍速 (#576).
var defaultSpeedOptions = []struct {
	value float64
	label string
}{
	{0, "记住上次"},
	{0.75, "0.75x"},
	{1, "1x"},
	{1.25, "1.25x"},
	{1.5, "1.5x"},
	{1.75, "1.75x"},
	{2, "2x"},
	{2.5, "2.5x"},
	{3, "3x"},
}

// defaultSpeedRow is 设置's 全局倍速 picker for mode m (#576).
func (a *app) defaultSpeedRow(c *ui.Context, row func(string, string, func()), m appMode, title, key, a11y, note string) {
	row(title, note, func() {
		curVal := a.defaultSpeedOf(m)
		labels := make([]string, len(defaultSpeedOptions))
		cur := defaultSpeedOptions[0].label
		for i, opt := range defaultSpeedOptions {
			labels[i] = opt.label
			if curVal == opt.value {
				cur = opt.label
			}
		}
		if curVal > 0 && cur == defaultSpeedOptions[0].label {
			cur = fmt.Sprintf("%gx", curVal)
			labels = append(labels, cur)
		}
		if trSelect(c.Key(key), &cur, labels).Width(108).Label(tl(a11y)).Changed() {
			for _, opt := range defaultSpeedOptions {
				if opt.label == cur {
					a.setDefaultSpeed(m, opt.value)
					break
				}
			}
		}
	})
}

type dmNotificationSettings settingsfile.DMNotifications

func (p dmNotificationSettings) withDefaults() dmNotificationSettings {
	if p.Start == "" {
		p.Start = "23:00"
	}
	if p.End == "" {
		p.End = "08:00"
	}
	return p
}

func (p *dmNotificationSettings) normalize() {
	if _, err := time.Parse("15:04", p.Start); err != nil || len(p.Start) != 5 {
		p.Start = ""
	}
	if _, err := time.Parse("15:04", p.End); err != nil || len(p.End) != 5 {
		p.End = ""
	}
	*p = p.withDefaults()
}

func (p dmNotificationSettings) quietAt(now time.Time) bool {
	if !p.Quiet || p.Start == p.End {
		return false
	}
	t := now.Format("15:04")
	if p.Start < p.End {
		return p.Start <= t && t < p.End
	}
	return t >= p.Start || t < p.End
}

func (a *app) dmNotificationRows(c *ui.Context, row func(title, note string, control func())) {
	p := &a.dmPrefs
	row("抖音私信桌面通知", "未在前台查看该会话时，显示新消息预览和托盘未读提示", func() {
		if ui.Switch(c.Key("dmNotifications"), &p.Enabled).Label(tl("抖音私信桌面通知开关")).Changed() {
			if p.Enabled {
				a.syncDMWatch()
			}
			a.syncTray()
		}
	})
	row("同步私信已读", "在这里看过的私信，手机上也标为已读，对方可能看到。关闭时，手机上看过的仍会在这里清除红点", func() {
		ui.Switch(c.Key("dmMarkRead"), &p.MarkRead).Label(tl("同步私信已读开关"))
	})
	if !p.Enabled {
		return
	}
	row("私信免打扰时段", "仅保留托盘未读提示，不弹出桌面通知", func() {
		ui.Switch(c.Key("dmQuiet"), &p.Quiet).Label(tl("私信免打扰开关"))
	})
	if !p.Quiet {
		return
	}
	row("免打扰时间", "按本地时间，可跨午夜。起止时间相同时不静音", func() {
		input := func(key, label string, value *string) {
			t, _ := time.Parse("15:04", *value)
			if ui.TimeInput(c.Key(key), &t).Label(tl(label)).Changed() {
				*value = t.Format("15:04")
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			input("dmQuietStart", "免打扰开始时间", &p.Start)
			ui.Text(c, "–").TextColor(pal.muted)
			input("dmQuietEnd", "免打扰结束时间", &p.End)
		})
	})
}
