package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

// Jvideo glue for MyFanqie: the pieces upstream (margbug01/MyDouyin) keeps in
// mode.go, split.go, tv_ui.go and theme.go, gathered here so the fq_*.go files
// can stay close to upstream for later ports.

// fqDir returns the persistent directory for the Fanqie shelf, cache and
// session files, or "" when running without a settings file (such as in tests).
func (a *app) fqDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "fanqie")
}

func (a *app) fqConfig() fq.Config {
	cfg := fq.DefaultConfig(a.fqDir())
	cfg.CacheLimitMB = a.fqCacheLimitMBValue()
	cfg.Secrets = a.fqNewSecretStore()
	cfg.Sidecar = fq.SidecarConfig{
		BaseURL:     strings.TrimSpace(a.fqSidecarURL),
		AllowRemote: a.fqSidecarAllowRemote,
		ChapterPath: strings.TrimSpace(a.fqSidecarChapterPath),
	}
	return cfg
}

// ensureFQ lazily creates the MyFanqie state and pure-Go Fanqie novel service
// on first entry into MyFanqie mode.
func (a *app) ensureFQ() *fqApp {
	if a.fq != nil {
		return a.fq
	}
	cfg := a.fqConfig()
	f := newFQApp(cfg)
	// Publish a.fq before newSvc(cfg) because reading OS secrets via
	// mygo.Secrets pumps the native event loop on the main thread and may
	// trigger a reentrant fqView() frame before newSvc returns.
	a.fq = f
	newSvc := a.newFQService
	if newSvc == nil {
		newSvc = fq.NewService
	}
	svc, err := newSvc(cfg)
	if err != nil {
		f.err = err.Error()
	} else {
		f.svc = svc
		f.initImages(a)
		f.reloadLocal()
		if moved := svc.RecoveredFiles(); len(moved) > 0 {
			a.toast = fmt.Sprintf(tl("番茄本地数据已损坏，已重置并备份为 %s"), filepath.Base(moved[0]))
		}
	}
	return f
}

// fqSuspend checkpoints reading progress and releases decoded cover bitmaps
// when leaving MyFanqie mode, keeping the page stack intact to resume cleanly.
func (a *app) fqSuspend() { a.fqSuspendKeepTTS(false) }

// fqSuspendKeepTTS is fqSuspend, with 番茄听书 going on behind if keep (#288).
func (a *app) fqSuspendKeepTTS(keep bool) {
	if a.fq != nil {
		if keep {
			a.fq.tts.toneMenuOpen, a.fq.tts.volumeOpen = false, false
		} else {
			a.fqTTSStop()
		}
		a.fqCloseDialogs()
		a.fqReaderCheckpoint()
		a.fq.img.clear()
	}
}

// fqClose cleans up MyFanqie resources on window close or when the module is
// turned off.
func (a *app) fqClose() {
	a.fqSuspend()
	if a.fq != nil {
		a.fqCancelBatchCache()
		if a.fq.imgHTTP != nil {
			a.fq.imgHTTP.CloseIdleConnections()
		}
		if a.fq.svc != nil {
			_ = a.fq.svc.Close()
		}
	}
	a.fq = nil
}

// fqTTSPlaying reports whether MyFanqie's read-aloud TTS engine is actively
// playing (or synthesizing) and not paused.
func (a *app) fqTTSPlaying() bool {
	if a.fq == nil || a.fq.tts.engine == nil {
		return false
	}
	st := a.fq.tts.engine.State()
	return st.Active && !st.Paused
}

// fqApplyVolume syncs the window's volume and mute state to an active MyFanqie
// read-aloud TTS engine.
func (a *app) fqApplyVolume(v float64, muted bool) {
	if a.fq == nil || a.fq.tts.engine == nil {
		return
	}
	if muted {
		v = 0
	}
	a.fq.tts.engine.SetVolume(v)
}

// sideRoom is the room the side pane lays out in: what the main pane leaves
// of the window, or all of it while the side is 全屏. MyFanqie is not offered
// beside yet (sideModes), so fqRoom only reaches it once it is.
func (a *app) sideRoom(c *ui.Context) (float32, float32) {
	w, h := c.Size()
	if a.split.zoomed {
		return w, h
	}
	mw, mh := a.roomSize(c)
	if a.split.vertical {
		return w, h - mh
	}
	return w - mw, h
}

var (
	// tvOKColor marks finished items (upstream shares it with MyTV).
	tvOKColor = ui.Hex("#34c759")
	iconInfo  = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 16v-4"/><circle cx="12" cy="8.2" r=".6" fill="currentColor"/>`)
)

func firstNonEmptyStr(xs ...string) string {
	for _, s := range xs {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// fqSavedPrefs holds the reader comment preferences that load from
// settings.json before ensureFQ makes a.fq. Upstream keeps them on its
// settingsWriter; Jvideo has none, so a.settingsSave is this alone.
type fqSavedPrefs struct {
	fqCommentsLayout      string
	fqParaBubblesOff      bool
	hgNewKind             hgNewKindFilter
	hgRankContent         string
	hgTrackWaterfall      bool   // Hongguo track layout preference persisted across restarts (#509)
	biliWindowMode        string // Bilibili video window mode persisted across restarts (#541)
	biliFocusMainOnReturn bool
	biliNoHoverPreview    bool
	biliWatchLaterReverse bool   // 稍后再看 shown and played last to first
	biliWatchLaterDrop    bool   // a video of 稍后再看 played through leaves it
	biliWindowSize        [2]int // last normal video window size in DIPs
}

// fqLoadSettings takes the 番茄小说 reader settings from s.
func (a *app) fqLoadSettings(s settings) {
	a.fqFontSize = clampFQFontSize(s.FQFontSize)
	a.fqLineHeightPct = clampFQLineHeightPct(s.FQLineHeight)
	a.fqPageWidth = clampFQPageWidth(s.FQPageWidth)
	a.fqPaperTheme = normalizeFQPaperTheme(s.FQPaperTheme)
	a.fqReaderFont = fqChoiceValue(fqReaderFonts, s.FQReaderFont)
	a.fqPageAnimation = fqChoiceValue(fqPageAnimations, s.FQPageAnimation)
	a.fqPageMode = normalizeFQPageMode(s.FQPageMode)
	a.fqSpineStyle = normalizeFQSpineStyle(s.FQSpineStyle)
	a.fqTraditional = s.FQTraditional
	a.fqTapTurn = normalizeFQTapTurn(s.FQTapTurn)
	a.fqCommentScalePct = normalizeFQCommentScale(s.FQCommentScale)
	a.settingsSave.fqCommentsLayout = normalizeFQCommentsLayout(s.FQCommentsLayout)
	a.settingsSave.fqParaBubblesOff = s.FQParaBubbles != nil && !*s.FQParaBubbles
	if a.fq != nil {
		a.fq.paraBubblesOff = a.settingsSave.fqParaBubblesOff
		a.fq.paraBubblesInit = true
	}
	if s.FQCacheLimitMB != nil {
		a.fqCacheLimitMB = clampFQCacheLimitMB(*s.FQCacheLimitMB)
		a.fqCacheLimitSet = true
	} else {
		a.fqCacheLimitMB = fq.DefaultCacheLimitMB
		a.fqCacheLimitSet = false
	}
	a.fqRecordHistoryOff = s.FQRecordHistory != nil && !*s.FQRecordHistory
	a.fqSidecarURL = strings.TrimSpace(s.FQSidecarURL)
	a.fqSidecarAllowRemote = s.FQSidecarAllowRemote
	a.fqSidecarChapterPath = strings.TrimSpace(s.FQSidecarChapterPath)
	a.applyFQTTSSettings(s.FQTTS)
}

// fqPutSettings writes the 番茄小说 reader settings into s, defaults left out.
func (a *app) fqPutSettings(s *settings) {
	off := func(b bool) *bool {
		if !b {
			return nil
		}
		f := false
		return &f
	}
	var cache *int
	if lim := a.fqCacheLimitMBValue(); lim != fq.DefaultCacheLimitMB {
		cache = &lim
	}
	font := a.fqFontSizeValue()
	line := a.fqLineHeightPctValue()
	width := a.fqPageWidthValue()
	theme := a.fqPaperThemeValue()
	mode := a.fqPageModeValue()
	spine := a.fqSpineStyleValue()
	tapTurn := a.fqTapTurnValue()
	layout := a.fqCommentsLayoutValue()
	s.FQFontSize = onOff(font == fqDefaultFontSize, 0, font)
	s.FQLineHeight = onOff(line == fqDefaultLineHeightPct, 0, line)
	s.FQPageWidth = onOff(width == fqDefaultPageWidth, 0, width)
	s.FQPaperTheme = onOff(theme == fqDefaultPaperTheme, "", theme)
	s.FQReaderFont = a.fqReaderFont
	s.FQPageAnimation = a.fqPageAnimation
	s.FQPageMode = onOff(mode == fqDefaultPageMode, "", mode)
	s.FQSpineStyle = onOff(spine == fqDefaultSpineStyle, "", spine)
	s.FQTraditional = a.fqTraditional
	s.FQTapTurn = onOff(tapTurn == fqDefaultTapTurn, "", tapTurn)
	s.FQCommentsLayout = onOff(layout == fqDefaultCommentsLayout, "", layout)
	scale := normalizeFQCommentScale(a.fqCommentScalePct)
	s.FQCommentScale = onOff(scale == 100, 0, scale)
	s.FQParaBubbles = off(a.fqParaBubblesOffValue())
	s.FQCacheLimitMB = cache
	s.FQRecordHistory = off(a.fqRecordHistoryOff)
	s.FQSidecarURL = strings.TrimSpace(a.fqSidecarURL)
	s.FQSidecarAllowRemote = a.fqSidecarAllowRemote
	s.FQSidecarChapterPath = strings.TrimSpace(a.fqSidecarChapterPath)
	s.FQTTS = a.exportFQTTSSettings()
}

// fqSettingsEqual compares the 番茄小说 part of two settings as saved.
func fqSettingsEqual(s, other settings) bool {
	cache := func(p *int) int {
		if p == nil {
			return fq.DefaultCacheLimitMB
		}
		return *p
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
	return clampFQFontSize(s.FQFontSize) == clampFQFontSize(other.FQFontSize) &&
		clampFQLineHeightPct(s.FQLineHeight) == clampFQLineHeightPct(other.FQLineHeight) &&
		clampFQPageWidth(s.FQPageWidth) == clampFQPageWidth(other.FQPageWidth) &&
		normalizeFQPaperTheme(s.FQPaperTheme) == normalizeFQPaperTheme(other.FQPaperTheme) &&
		s.FQReaderFont == other.FQReaderFont && s.FQPageAnimation == other.FQPageAnimation &&
		normalizeFQPageMode(s.FQPageMode) == normalizeFQPageMode(other.FQPageMode) &&
		normalizeFQSpineStyle(s.FQSpineStyle) == normalizeFQSpineStyle(other.FQSpineStyle) &&
		s.FQTraditional == other.FQTraditional &&
		normalizeFQTapTurn(s.FQTapTurn) == normalizeFQTapTurn(other.FQTapTurn) &&
		normalizeFQCommentsLayout(s.FQCommentsLayout) == normalizeFQCommentsLayout(other.FQCommentsLayout) &&
		normalizeFQCommentScale(s.FQCommentScale) == normalizeFQCommentScale(other.FQCommentScale) &&
		eqBoolPtr(s.FQParaBubbles, other.FQParaBubbles, true) &&
		cache(s.FQCacheLimitMB) == cache(other.FQCacheLimitMB) &&
		eqBoolPtr(s.FQRecordHistory, other.FQRecordHistory, true) &&
		strings.TrimSpace(s.FQSidecarURL) == strings.TrimSpace(other.FQSidecarURL) &&
		s.FQSidecarAllowRemote == other.FQSidecarAllowRemote &&
		strings.TrimSpace(s.FQSidecarChapterPath) == strings.TrimSpace(other.FQSidecarChapterPath) &&
		eqFQTTSSettings(s.FQTTS, other.FQTTS)
}

// fqAccountSummaryRow is 番茄小说's line under 设置 → 平台账号.
func (a *app) fqAccountSummaryRow(c *ui.Context, row func(string, string, func())) {
	// Never call ensureFQ() passively during settings rendering so opening
	// settings never touches the OS Keychain.
	who := "未登录（免费章节可直接阅读）"
	signedOrExpired := false
	if a.fq != nil && a.fq.svc != nil {
		st := a.fq.authStatus
		signedOrExpired = st.Authenticated || st.Expired
		switch {
		case st.Expired:
			who = "登录态已过期，请重新登录"
		case st.Authenticated && st.IsVIP:
			who = "已登录（SVIP 会员）"
		case st.Authenticated:
			who = "已登录"
		}
	}
	row("番茄小说账号", who, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("fq-acct-auth"), tl("登录 / 管理")).Clicked() {
				a.fqOpenAuthDialog()
			}
			if signedOrExpired {
				if ui.Button(c.Key("fq-acct-logout"), tl("退出")).Clicked() {
					a.fqLogout()
				}
			}
		})
	})
}
