package app

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"net/http"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
)

// tray.png is the Jvideo app icon at 32 pixels, the size a tray icon is drawn at.
//
//go:embed tray.png
var trayPNG []byte

var unreadTrayPNG = sync.OnceValue(func() []byte {
	src, err := png.Decode(bytes.NewReader(trayPNG))
	if err != nil {
		return trayPNG
	}
	icon := image.NewRGBA(src.Bounds())
	draw.Draw(icon, icon.Bounds(), src, image.Point{}, draw.Src)
	// White keyline keeps the red dot distinct over both halves of the logo.
	for y := 0; y < 15; y++ {
		for x := 17; x < 32; x++ {
			r2 := (x-24)*(x-24) + (y-7)*(y-7)
			switch {
			case r2 <= 30:
				icon.SetRGBA(x, y, color.RGBA{243, 42, 69, 255})
			case r2 <= 49:
				icon.Set(x, y, color.White)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, icon); err != nil {
		return trayPNG
	}
	return buf.Bytes()
})

// closeAction determines what clicking the main window's close button does.
type closeAction uint8

const (
	closeActionAsk closeAction = iota
	closeActionTray
	closeActionQuit
)

var closeActionLabels = []string{"每次询问", "保留到后台", "直接退出"}

func (c closeAction) String() string {
	switch c {
	case closeActionTray:
		return "tray"
	case closeActionQuit:
		return "quit"
	default:
		return "ask"
	}
}

func (c closeAction) label() string {
	switch c {
	case closeActionTray:
		return "保留到后台"
	case closeActionQuit:
		return "直接退出"
	default:
		return "每次询问"
	}
}

func parseCloseAction(s string) closeAction {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "tray":
		return closeActionTray
	case "quit":
		return closeActionQuit
	default:
		return closeActionAsk
	}
}

func closeActionForLabel(label string) closeAction {
	switch label {
	case "保留到后台":
		return closeActionTray
	case "直接退出":
		return closeActionQuit
	default:
		return closeActionAsk
	}
}

func (a *app) setCloseAction(act closeAction) {
	a.closeAction = act
	a.closeToTray = act == closeActionTray
}

// effectiveCloseAction returns the active close policy, honoring direct
// closeToTray toggles from legacy callers/tests alongside closeAction.
func (a *app) effectiveCloseAction() closeAction {
	if a.closeToTray && a.closeAction == closeActionAsk {
		return closeActionTray
	}
	return a.closeAction
}

type closeDecision uint8

const (
	closeDecisionQuit closeDecision = iota
	closeDecisionTray
	closeDecisionPrompt
)

func (a *app) decideClose() closeDecision {
	if a.quitting {
		return closeDecisionQuit
	}
	switch a.effectiveCloseAction() {
	case closeActionQuit:
		return closeDecisionQuit
	case closeActionTray:
		return closeDecisionTray
	default:
		return closeDecisionPrompt
	}
}

// onWindowCloseRequest handles a main-window close event. It returns true when
// the default window close must be prevented (either to hibernate to the tray
// or to show the close choice dialog).
func (a *app) onWindowCloseRequest() bool {
	switch a.decideClose() {
	case closeDecisionQuit:
		if a.portrait {
			a.exitPortrait()
		}
		return false
	case closeDecisionTray:
		a.hideToTray()
		return true
	default:
		a.closePromptOpen = true
		a.closePromptRemember = false
		a.redraw()
		return true
	}
}

// closePromptDialog asks the user whether closing the main window should
// hibernate to the background tray or exit completely, with an option to
// remember the choice.
func (a *app) closePromptDialog(c *ui.Context) {
	if !a.closePromptOpen {
		return
	}
	winW, _ := c.Size()
	panelW := float32(420)
	if winW > 0 {
		panelW = min(panelW, max(240, winW-24))
	}
	ui.DialogBase(c.Key("close-prompt"), &a.closePromptOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(panelW).Padding(20, 22, 20, 22).Gap(14).Radius(14).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("关闭主窗口"))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).Background(ui.Transparent).Gap(14).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("关闭主窗口")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
				if iconButton(c.Key("close-prompt-x"), iconClose, 16, pal.muted, "取消关闭").Clicked() {
					a.closePromptOpen = false
				}
			})
			ui.Column(c).Gap(6).Padding(12, 14).Radius(10).Background(pal.hover).Children(func() {
				ui.Text(c, tl("是否将 Jvideo 保留在后台托盘运行？")).FontSize(13.5).FontWeight(600).TextColor(pal.text)
				ui.Text(c, tl(onOff(a.trayKeepsPlaying,
					"已开启「缩到托盘时继续播放」，保留到后台将继续播放当前内容；点击托盘图标可随时恢复。",
					"保留到后台时将自动暂停并释放视频播放器、网页内核与图片缓存，仅维持极低内存与零渲染占用；点击托盘图标可随时恢复。"))).
					FontSize(12).TextColor(pal.muted)
			})
			ui.Checkbox(c.Key("close-prompt-remember"), &a.closePromptRemember, tl("记住我的选择（可在「设置 → 外观与窗口」中修改）")).
				Label(tl("记住关闭主窗口的选择"))
			ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
				cancelBtn := ui.ButtonBase(c.Key("close-prompt-cancel")).Height(32).PaddingX(14).Radius(8).
					Center().FocusRing(false).Label(tl("取消"))
				cancelBtn.Background(onOff(cancelBtn.Hovered(), pal.press, pal.hover)).Children(func() {
					ui.Text(c, tl("取消")).FontSize(13).TextColor(pal.text).SingleLine()
				})
				if cancelBtn.Clicked() {
					a.closePromptOpen = false
				}

				quitBtn := ui.ButtonBase(c.Key("close-prompt-quit")).Height(32).PaddingX(14).Radius(8).
					Center().FocusRing(false).Label(tl("直接退出"))
				quitBtn.Background(onOff(quitBtn.Hovered(), pal.press, pal.hover)).Border(1, pal.hairline).Children(func() {
					ui.Text(c, tl("直接退出")).FontSize(13).TextColor(pal.text).SingleLine()
				})
				if quitBtn.Clicked() {
					a.confirmClosePrompt(closeActionQuit)
				}

				trayBtn := ui.ButtonBase(c.Key("close-prompt-tray")).Height(32).PaddingX(16).Radius(8).
					Center().FocusRing(false).Label(tl("保留到后台"))
				trayBtn.Background(onOff(trayBtn.Hovered(), pal.accent.Alpha(0.9), pal.accent)).Children(func() {
					ui.Text(c, tl("保留到后台")).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
				})
				if trayBtn.Clicked() {
					a.confirmClosePrompt(closeActionTray)
				}
			})
		})
	})
}

func (a *app) confirmClosePrompt(choice closeAction) {
	remember := a.closePromptRemember
	a.closePromptOpen = false
	a.closePromptRemember = false
	if remember {
		a.setCloseAction(choice)
	}
	a.saveSettings()
	if choice == closeActionTray {
		a.hideToTray()
		return
	}
	a.quit()
}

// quit closes every window, saving settings cleanly, and ends the app:
// shared by the close prompt, the tray's 退出, and the brand menu's 退出 Jvideo (#261).
func (a *app) quit() {
	a.quitting = true
	a.destroyTray()
	if a.quitFn != nil {
		a.quitFn()
		return
	}
	if a.win != nil {
		mygo.App.Quit()
	}
}

func (a *app) setInTray(on bool) {
	if on {
		a.leaveHoverPreviews()
	}
	a.inTray = on
	a.inTrayAtom.Store(on)
}

// pausePlayback pauses the player showing, if it plays, and returns what
// plays it on again; nil when nothing played.
func (a *app) pausePlayback() func() {
	toggle := a.playToggle()
	if toggle != nil {
		toggle()
	}
	if a.fqTTSBehind() && a.fqTTSPlaying() { // both played (bookOverlap), and pause together
		video := toggle
		a.fqTTSPause()
		toggle = func() {
			if video != nil {
				video()
			}
			a.fqTTSResume()
		}
	}
	var sideToggle func()
	if sp, ok := a.sidePlayback(); ok && sp.vp != nil && !sp.paused && sp.toggle != nil {
		sideToggle = sp.toggle
		sideToggle()
	}
	switch {
	case toggle != nil && sideToggle != nil:
		return func() { toggle(); sideToggle() }
	case sideToggle != nil:
		return sideToggle
	default:
		return toggle
	}
}

// shortPlays reports whether the Douyin surface shows a video to play or
// pause: the stage, or a search result playing in the single-column list
// (#744), both of which a.toggle pauses.
func (a *app) shortPlays() bool {
	return len(a.pages) > 0 && a.cur().plays() || a.searchInline != nil
}

// playToggle is what pauses the player showing, nil while none plays.
func (a *app) playToggle() func() {
	switch {
	case a.dyMusicSounds():
		return a.toggleDyMusic
	case a.isShortVideo():
		if !a.paused && a.shortPlays() {
			return a.flipPlayback
		}
	case a.hgPlaying():
		if hp := a.hg.player; hp != nil && hp.pl.vp != nil && !hp.paused && !hp.finished {
			return a.hgTogglePlay
		}
	case a.mode == modeBili && a.bili != nil && a.bili.player != nil:
		if bp := a.bili.player; bp.pl.vp != nil && !bp.paused && !bp.finished {
			return a.biliTogglePlay
		}
	case a.mode == modeBili && a.bili != nil && a.bili.live != nil:
		if lp := a.bili.live; lp.pl.vp != nil && !lp.paused {
			return a.biliToggleLivePlay
		}
	}
	if a.neteasePlaying() {
		return a.neteaseTogglePlay
	}
	if a.fqTTSPlaying() {
		return a.fq.tts.engine.Toggle
	}
	return nil
}

// globalPlayKeyNote is what 快捷键 says of 全局播放 / 暂停's key (#531).
const globalPlayKeyNote = "暂停或继续当前播放，不隐藏窗口；在别的程序里也能按"

func (a *app) mainPlayControl() (toggle func(), playing bool) {
	switch {
	case a.isShortVideo():
		if p := a.cur(); p != nil && p.plays() {
			return a.toggle, !a.paused
		}
	case a.hgPlaying():
		hp := a.hg.player
		return a.hgTogglePlay, hp != nil && !hp.paused && !hp.finished
	case a.biliPlaying():
		bp := a.bili.player
		return a.biliTogglePlay, bp != nil && !bp.paused && !bp.finished
	case a.biliLivePlaying():
		lp := a.bili.live
		return a.biliToggleLivePlay, lp != nil && !lp.paused
	case a.mode == modeNetease && a.neteaseHasTrack():
		return a.neteaseTogglePlay, a.neteasePlaying()
	}
	if a.neteaseHasTrack() {
		return a.neteaseTogglePlay, a.neteasePlaying()
	}
	if a.fq != nil && a.fq.tts.engine != nil {
		if st := a.fq.tts.engine.State(); st.Active {
			return a.fq.tts.engine.Toggle, !st.Paused
		}
	}
	return nil, false
}

// globalPlayPause pauses or resumes active playback across the main window,
// 小窗, and split playback without hiding or focusing any window (#531).
func (a *app) globalPlayPause() {
	if a.trayHibernated {
		return
	}
	a.blurResume = nil
	mainToggle, mainPlaying := a.mainPlayControl()
	var sideToggle func()
	sidePlaying := false
	if sp, ok := a.sidePlayback(); ok && sp.toggle != nil {
		sideToggle, sidePlaying = sp.toggle, !sp.paused
	}
	switch {
	case mainPlaying && sidePlaying:
		a.globalPausedBoth, a.globalPausedSide = true, false
		mainToggle()
		sideToggle()
	case mainPlaying:
		a.globalPausedBoth, a.globalPausedSide = false, false
		mainToggle()
	case sidePlaying:
		a.globalPausedBoth, a.globalPausedSide = false, true
		sideToggle()
	case a.globalPausedBoth && mainToggle != nil && sideToggle != nil:
		a.globalPausedBoth = false
		mainToggle()
		sideToggle()
	case a.globalPausedSide && sideToggle != nil:
		a.globalPausedSide = false
		sideToggle()
	case mainToggle != nil:
		mainToggle()
	case sideToggle != nil:
		sideToggle()
	default:
		return
	}
	a.syncNowPlaying()
	a.syncFollowAway()
	a.syncAwake()
	a.redraw()
}

func (a *app) boundGlobalAccelerator(id keyActionID) string {
	if ks := a.bound(id).combos; len(ks) > 0 && validGlobalKey(ks[0]) {
		if acc, ok := ks[0].accelerator(); ok {
			return acc
		}
	}
	return ""
}

// applyGlobalActionKeys updates 隐身模式 and 全局播放 / 暂停 together, releasing
// changed bindings first so swapping keys between them never collides (#531).
func (a *app) applyGlobalActionKeys() {
	if a.win == nil && a.registerGlobalKey == nil {
		return
	}
	wantStealth := a.boundGlobalAccelerator(actStealth)
	wantPlay := a.boundGlobalAccelerator(actGlobalPlay)
	if a.stealth.acc != "" && a.stealth.acc != wantStealth {
		a.unregisterGlobal(a.stealth.acc)
		a.stealth.acc = ""
	}
	if a.globalPlayAcc != "" && a.globalPlayAcc != wantPlay {
		a.unregisterGlobal(a.globalPlayAcc)
		a.globalPlayAcc = ""
	}
	if a.globalMuteAcc != "" && a.globalMuteAcc != a.boundGlobalAccelerator(actGlobalMute) {
		a.unregisterGlobal(a.globalMuteAcc)
		a.globalMuteAcc = ""
	}
	a.applyStealthKey()
	a.applyGlobalPlayKey()
	a.applyGlobalMuteKey()
}

func (a *app) applyGlobalPlayKey() {
	if a.win == nil && a.registerGlobalKey == nil {
		return
	}
	want := a.boundGlobalAccelerator(actGlobalPlay)
	if want == a.globalPlayAcc && a.globalPlayErr == "" {
		return
	}
	if a.globalPlayAcc != "" {
		a.unregisterGlobal(a.globalPlayAcc)
	}
	a.globalPlayAcc, a.globalPlayErr = "", ""
	if want == "" {
		return
	}
	if err := a.registerGlobal(want, a.globalPlayPause); err != nil {
		log.Printf("jvideo: 全局播放 / 暂停 %s: %v", want, err)
		a.globalPlayErr = "这个键被别的程序占用了，换一个"
		return
	}
	a.globalPlayAcc = want
}

func (a *app) unregisterGlobalPlayKey() {
	if a.globalPlayAcc != "" {
		a.unregisterGlobal(a.globalPlayAcc)
		a.globalPlayAcc = ""
	}
}

// What leaving the app for another's window does to what plays, as
// 切走窗口时 chooses (#220): nothing, a pause, or 小窗.
const (
	blurKeep  = ""
	blurPause = "pause"
	blurPip   = "pip"
)

var blurActions = []struct{ value, label string }{{blurKeep, "不处理"}, {blurPause, "自动暂停"}, {blurPip, "自动小窗播放"}}

// blurSettle is how long after the main window loses the keyboard the app
// looks whether it is still the active one: a window or a menu of its own
// that took the keyboard is not leaving it.
const blurSettle = 150 * time.Millisecond

func (a *app) blurPipBlocked() bool {
	if a.portrait || a.pickingDownloadDir || a.settingsOpen || a.closePromptOpen || a.quitConfirmOpen ||
		a.upd.modalOpen() || a.picViewer.open || a.hubUI.open || a.dl.open ||
		a.hgModalOpen() || a.biliModalOpen() || a.neteaseModalOpen() || a.fqModalOpen() {
		return true
	}
	if a.isShortVideo() && (a.loginOpen || a.dlConfirm != nil || a.group.open || a.relations.open || (a.liveChat != nil && a.liveChat.gifts.open)) {
		return true
	}
	return false
}

// blurResumeClickWindow is how long after cameBack auto-resumes playback that
// the window-activating pointer click on a video surface or play/pause button
// is absorbed instead of immediately pausing playback again (#510).
const blurResumeClickWindow = 200 * time.Millisecond

// blurResumeDoubleWindow bounds how long after an absorbed click 1 on a
// long-video surface its paired click 2 (ev.Clicks == 2) skips videoInput's
// undo-toggle so double-clicking an unfocused video enters full screen while
// staying playing.
const blurResumeDoubleWindow = time.Second

// blurResumeClick tracks the single window-activating click paired with
// cameBack's auto-resume across both OS event orderings (focus-before-press and
// press-before-focus).
const (
	blurPressNone uint8 = iota
	blurPressPending
	blurPressAbsorbed
)

type blurResumeClick struct {
	armedAt  time.Time // non-zero while cameBack's auto-resume can still absorb a click
	press    uint8     // active primary press state on a video surface
	doubleAt time.Time // when videoInput absorbed click 1 so click 2 skips its undo-toggle
}

func (b *blurResumeClick) reset() { *b = blurResumeClick{} }

// cancelArmed clears an unused post-focus window (for example after a keyboard
// toggle) without disturbing a pointer press already held before cameBack.
func (b *blurResumeClick) cancelArmed() {
	b.armedAt = time.Time{}
	b.doubleAt = time.Time{}
}

func blurWithin(now, since time.Time, limit time.Duration) bool {
	if since.IsZero() {
		return false
	}
	d := now.Sub(since)
	return d >= 0 && d <= limit
}

func (b *blurResumeClick) arm(now time.Time) {
	b.doubleAt = time.Time{}
	if b.press == blurPressPending {
		b.press = blurPressAbsorbed
		b.armedAt = time.Time{}
		return
	}
	b.armedAt = now
}

func (b *blurResumeClick) onPointerDown(now time.Time, clicks int, blurPaused bool) {
	if clicks <= 1 {
		b.doubleAt = time.Time{}
	}
	b.press = blurPressNone
	if !b.armedAt.IsZero() {
		within := blurWithin(now, b.armedAt, blurResumeClickWindow)
		b.armedAt = time.Time{}
		if within && clicks <= 1 {
			b.press = blurPressAbsorbed
			return
		}
	}
	if blurPaused && clicks <= 1 {
		b.press = blurPressPending
	}
}

func (b *blurResumeClick) onPointerUp(now time.Time, clicks int, canceled, trackDouble bool) bool {
	absorbed := b.press == blurPressAbsorbed
	b.press = blurPressNone
	if absorbed {
		if !canceled && trackDouble {
			b.doubleAt = now
		}
		return true
	}
	if !canceled && trackDouble && clicks == 2 && blurWithin(now, b.doubleAt, blurResumeDoubleWindow) {
		b.doubleAt = time.Time{}
		return true
	}
	return false
}

func (b *blurResumeClick) consumeClick(now time.Time) bool {
	if b.armedAt.IsZero() {
		return false
	}
	within := blurWithin(now, b.armedAt, blurResumeClickWindow)
	b.armedAt = time.Time{}
	return within
}

// leftApp runs as the user goes to another app (#220): with 自动暂停 it
// pauses what plays, with 自动小窗播放 it plays it on in 小窗, where
// there is one (抖音、红果和 B 站；网易云音乐为纯音频模式，不弹小窗).
// 小窗 open already, 后台托盘/老板键隐藏, 锁屏 and a quit are left alone.
func (a *app) leftApp() {
	a.clearHeldPlayerKey()
	// The tray decided what plays there as the window went (minimizedToTray).
	if a.pipOn || a.stealth.hidMain || a.bossHidden || a.inTray || a.quitting || a.screenLocked {
		return
	}
	a.leaveAs(a.blurAction)
}

// leaveAs does one of 切走窗口时's choices to what plays as the app is left.
func (a *app) leaveAs(action string) {
	a.blurClick.reset()
	switch action {
	case blurPause:
		a.blurAutoPause = true
		if a.blurResume == nil && !(a.blurKeepLive && a.liveShowing()) {
			a.blurResume = a.pausePlayback()
		}
	case blurPip:
		if a.blurPipBlocked() {
			return
		}
		pip := (a.isShortVideo() && len(a.pages) > 0 && a.cur().plays()) ||
			a.hgPlaying() ||
			a.biliPlaying() || a.biliLivePlaying()
		if pip && a.playToggle() != nil {
			if a.mode == modeBili {
				a.setPipMode(true, true)
			} else {
				a.setPip(true)
			}
			a.blurPip = a.pipOn
		}
	}
	a.syncNowPlaying()
	a.syncFollowAway()
}

// cameBack undoes leftApp as the main window has the keyboard again: what
// it paused plays on, unless it plays already, and the 小窗 it opened
// closes, the video back in the main window. What the user paused stays.
func (a *app) cameBack() {
	a.restoreExternalTray()
	a.blurAutoPause = false
	if resume := a.blurResume; resume != nil {
		a.blurResume = nil
		if a.playToggle() == nil {
			resume()
			a.blurClick.arm(a.clockNow())
		}
	}
	if a.blurPip {
		a.blurPip = false
		a.setPip(false)
	}
	a.syncNowPlaying()
	a.syncFollowAway()
}

// pauseOnScreenLock pauses what plays when Windows locks the screen (#212).
// Unlocking does not resume it.
func (a *app) pauseOnScreenLock() {
	a.screenLocked = true
	a.screenLocks++
	a.blurAutoPause, a.blurResume = false, nil
	a.stealth.resume, a.stealth.sideResume = nil, nil
	if a.blurPip {
		a.blurPip = false
		a.setPip(false)
	}
	a.pausePlayback()
	a.syncNowPlaying()
	a.syncFollowAway()
	a.syncAwake()
	a.redraw()
}

// pauseOnOpen captures whether playback should start paused when a stream
// finishes opening, even if the screen has unlocked by then.
func (a *app) pauseOnOpen() func() bool { return a.pauseOnStreamOpen(false) }

// pauseOnStreamOpen is pauseOnOpen for a live stream too, which 直播时不自动暂停
// leaves playing (#259).
func (a *app) pauseOnStreamOpen(live bool) func() bool {
	if a.reopeningPaused {
		return func() bool { return true }
	}
	locked, locks := a.screenLocked, a.screenLocks
	return func() bool {
		if locked || locks != a.screenLocks || a.bossHidden {
			return true
		}
		if a.blurAutoPause && !(live && a.blurKeepLive) {
			if a.blurResume == nil {
				a.blurResume = a.playToggle()
			}
			return true
		}
		return a.inTray && !a.trayKeepsPlaying
	}
}

// releaseAllDouyinSlots releases every open Douyin video/album/live slot while
// preserving each slot's resume timestamp so reopening restores where it left off.
func (a *app) releaseAllDouyinSlots() {
	seen := make(map[*page]bool, len(a.pages)+len(a.tabPages)+len(a.mine)+8)
	releasePage := func(p *page) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, s := range p.list {
			if s == nil {
				continue
			}
			if s.opened() || s.loading || s.cancel != nil || len(s.danmaku) > 0 || a.held == s {
				a.release(s)
			}
		}
	}
	for _, p := range a.pages {
		releasePage(p)
	}
	for _, p := range []*page{a.feed, a.appFeed, a.picks, a.follow, a.friends, a.live, a.drama, a.lv.page} {
		releasePage(p)
	}
	for _, p := range a.tabPages {
		releasePage(p)
	}
	for _, p := range a.mine {
		releasePage(p)
	}
}

func (a *app) closeIdleHTTPConnections() {
	type idleCloser interface{ CloseIdleConnections() }
	media.CloseIdleConnections()
	if a.c != nil {
		a.c.CloseIdleConnections()
	}
	if a.hg != nil && a.hg.svc != nil {
		if ic, ok := a.hg.svc.(idleCloser); ok {
			ic.CloseIdleConnections()
		}
	}
	if a.bili != nil && a.bili.svc != nil {
		if ic, ok := a.bili.svc.(idleCloser); ok {
			ic.CloseIdleConnections()
		}
	}
	if a.netease != nil && a.netease.svc != nil {
		if ic, ok := a.netease.svc.(idleCloser); ok {
			ic.CloseIdleConnections()
		}
	}
	if a.fq != nil && a.fq.imgHTTP != nil {
		a.fq.imgHTTP.CloseIdleConnections()
	}
	if a.wr != nil {
		a.wr.imgHC.CloseIdleConnections()
	}
	if tr, ok := http.DefaultTransport.(*http.Transport); ok && tr != nil {
		tr.CloseIdleConnections()
	}
}

// hibernateForTray strips the running app down to the minimal background
// footprint: pauses and releases all video/audio decoders, preloads, live
// streams/WebSockets, WebViews, image/bitmap caches, danmaku GPU canvases,
// idle HTTP sockets, wake locks, and the 1-second main-thread watchdog.
func (a *app) hibernateForTray() {
	a.blurResume, a.blurPip = nil, false
	a.closePromptOpen = false
	a.closePromptRemember = false

	// Remember paused state so returning from the tray never blasts audio.
	a.paused = true
	if len(a.pages) > 0 {
		a.cur().paused = true
	}
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.resumePaused = true
		a.hg.player.paused = true
	}
	if a.bili != nil {
		if a.bili.player != nil {
			a.bili.player.resumePaused = true
			a.bili.player.paused = true
		}
		if a.bili.live != nil {
			a.bili.live.resumePaused = true
			a.bili.live.paused = true
		}
	}

	// Close auxiliary windows, popups, and fullscreen before hiding.
	a.setPip(false)
	if a.win != nil && a.win.IsFullScreen() {
		a.tookScreen = false
		a.win.SetFullScreen(false) // the user's own too: a hidden window leaves an empty Space
	}
	a.brandMenuOpen = false
	a.split.menu = sideMenuNone
	a.barMoreOpen = false
	a.shareOpen, a.moreOpen, a.qualityOpen, a.speedOpen, a.volumeOpen, a.dmSettingsOpen, a.chaptersOpen, a.scaleOpen = false, false, false, false, false, false, false, false
	a.cancelLogin()
	a.dl.open = false
	a.dlConfirm = nil

	// Release Douyin decoders, preloads, live chat/WebView, and live photo clips.
	a.preload.close()
	a.closeLiveRoom()
	a.closeClip()
	if a.held != nil {
		a.release(a.held)
	}
	a.releaseAllDouyinSlots()

	// Release Hongguo and Bilibili players, preloads, live WebSockets, and QR pollers.
	a.hgSuspend()
	if a.hg != nil && a.hg.hist != nil {
		_ = a.hg.hist.Flush()
	}
	a.biliSuspend()
	a.neteaseHibernate()
	a.fqSuspend()

	a.mainVideo.hide()
	a.mainVideo.player = nil
	a.splitVideo.hide()
	a.splitVideo.player = nil

	// Destroy hidden WebView immediately instead of waiting for webIdle.
	a.web.destroy()
	a.destroyGuestLiveSigner()

	// Stop pending watched-history timer and persist safely without launching WebView.
	if a.watchTimer != nil {
		a.watchTimer.Stop()
		a.watchTimer = nil
	}
	a.keepWatched()
	if a.hub != nil {
		_ = a.hub.Flush()
	}

	// Stop background timers/watchdogs while hibernated in the tray.
	a.followAway(false)
	a.disableStealthForTray()
	a.stopMainWatch()

	// Release any power/display sleep assertion.
	a.syncAwake()

	// Drop all cached bitmaps, danmaku GPU canvases, and parsed emoji spans.
	a.img.clear()
	a.photos.clear()
	if a.hg != nil {
		a.hg.img.clear()
	}
	if a.bili != nil {
		a.bili.img.clear()
	}
	if a.netease != nil && a.netease.img != nil {
		a.netease.img.clear()
	}
	if a.fq != nil && a.fq.img != nil {
		a.fq.img.clear()
	}
	if a.wr != nil {
		a.wr.img.clear()
	}
	a.clearDanmakuCanvases()
	clear(a.dmBadges)
	clear(a.emojiCache)

	// Drop idle keep-alive sockets across media proxy and all API clients.
	a.closeIdleHTTPConnections()
}

func (a *app) cancelTrayMemoryTrim() {
	a.trayTrimGen++
	if a.trayTrimTimer != nil {
		a.trayTrimTimer.Stop()
		a.trayTrimTimer = nil
	}
}

// scheduleTrayMemoryTrim returns freed heap and OS working-set pages once the
// hidden empty scene has dropped bitmap references and again after MyGo's
// frameIdle (2s) trims GPU textures and surface drawables.
func (a *app) scheduleTrayMemoryTrim() {
	a.cancelTrayMemoryTrim()
	gen := a.trayTrimGen
	var runPass func(delay time.Duration, next time.Duration)
	runPass = func(delay time.Duration, next time.Duration) {
		a.trayTrimTimer = time.AfterFunc(delay, func() {
			if !a.inTrayAtom.Load() {
				return
			}
			runtime.GC()
			debug.FreeOSMemory()
			trimProcessMemory()
			if next <= 0 {
				return
			}
			a.post(func() {
				if !a.inTray || a.trayTrimGen != gen {
					return
				}
				runPass(next, 0)
			})
		})
	}
	runPass(250*time.Millisecond, 2600*time.Millisecond)
}

// trayHandle is the subset of *mygo.Tray used by the tray's lifecycle and
// menu, so tests can stand in for the native icon (#503).
type trayHandle interface {
	OnClick(fn func()) func()
	OnRightClick(fn func()) func()
	OnVisibleChange(fn func(bool)) func()
	SetMenu(m *mygo.Menu)
	SetIcon([]byte, bool) error
	SetToolTip(tip string)
	Visible() bool
	Occluded() bool
	SetVisible(bool)
	PopUpMenu()
	Destroy()
}

func defaultNewTray() (trayHandle, error) {
	opts := mygo.TrayOptions{Icon: trayPNG, ToolTip: tl("Jvideo（后台运行）")}
	if runtime.GOOS == "darwin" {
		// A stable name lets macOS keep the icon's place and visibility
		// across launches (upstream #1214).
		opts.ID = "main"
	}
	return mygo.NewTray(opts)
}

func (a *app) setDockVisible(visible bool) {
	switch {
	case a.setDockVisFn != nil:
		a.setDockVisFn(visible)
	case a.win == nil:
	case visible:
		mygo.App.Dock.Show()
	default:
		mygo.App.Dock.Hide()
	}
}

// trayReachable reports whether the tray icon can be clicked: macOS's menu
// bar settings may suppress it, and a MacBook's notch cover it (#200).
func (a *app) trayReachable() bool {
	return a.tray != nil && a.tray.Visible() && !a.tray.Occluded()
}

// hideDock hides the Dock icon with the window, unless it is then the only
// way back: the tray icon out of reach, and no 老板键 having hidden the
// window. A new icon is looked at again once the menu bar has laid it out.
func (a *app) hideDock() {
	if !a.bossHidden && !a.trayReachable() {
		log.Printf("jvideo: tray icon out of reach; keeping the Dock icon")
		return
	}
	a.setDockVisible(false)
	if !a.bossHidden && (runtime.GOOS == "darwin" && a.win != nil || a.trayCheckWait > 0) {
		a.cancelTrayVisCheck()
		a.trayVisTimer = time.AfterFunc(cmp.Or(a.trayCheckWait, 400*time.Millisecond), func() {
			a.post(func() {
				a.trayVisTimer = nil
				a.restoreDockIfTrayLost()
			})
		})
	}
}

func (a *app) restoreDockIfTrayLost() {
	if a.inTray && !a.bossHidden && !a.quitting && !a.trayReachable() {
		log.Printf("jvideo: tray icon went out of reach; showing the Dock icon")
		a.cancelTrayVisCheck()
		a.setDockVisible(true)
	}
}

func (a *app) cancelTrayVisCheck() {
	if a.trayVisTimer != nil {
		a.trayVisTimer.Stop()
		a.trayVisTimer = nil
	}
}

func (a *app) dmUnread() int {
	if a.dmWatch == nil {
		return 0
	}
	return a.dmWatch.total
}

// trayToolTip is the icon's hover text: Jvideo while the window shows beside
// a resident icon (#503), Jvideo（后台运行） while it waits in the tray.
func (a *app) trayToolTip() string {
	tip := tl(onOff(a.inTray, "Jvideo（后台运行）", "Jvideo"))
	if n := a.trayDMUnread(); n > 0 {
		tip += " (" + fmt.Sprintf(tl("%d 条未读私信"), n) + ")"
	}
	return tip
}

func (a *app) ensureTray() error {
	if a.tray != nil {
		if !a.tray.Visible() {
			a.tray.SetVisible(true)
		}
		a.tray.SetToolTip(a.trayToolTip())
		return nil
	}
	if a.quitting {
		return errors.New("quitting")
	}
	create := a.newTray
	if create == nil {
		create = defaultNewTray
	}
	tray, err := create()
	if err != nil {
		return err
	}
	a.tray = tray
	if !tray.Visible() {
		tray.SetVisible(true)
	}
	tray.SetToolTip(a.trayToolTip())
	tray.OnClick(a.showFromTray)
	tray.OnVisibleChange(func(bool) { a.post(a.restoreDockIfTrayLost) })
	tray.OnRightClick(func() {
		tray.SetMenu(mygo.NewMenu(a.trayMenuItems()))
		defer tray.SetMenu(nil)
		tray.PopUpMenu()
	})
	return nil
}

// syncTray makes the tray icon while 托盘图标常驻 is on, the window is in
// the tray, or unread Douyin DMs wait to be read (#503, #691), and removes it
// once a quit is under way. A temporary icon made solely for unread DMs is
// removed again once read; with the setting off, an icon made by going to the
// tray stays until Jvideo quits unless setAlwaysShowTray turned it off.
func (a *app) syncTray() {
	if a.quitting {
		a.destroyTray()
		return
	}
	unread := a.trayDMUnread()
	if !a.alwaysShowTray && !a.inTray && unread == 0 {
		if a.trayDMOnly {
			a.destroyTray()
			return
		}
		a.refreshTrayMenu()
		return
	}
	if a.win == nil && a.newTray == nil {
		return // not yet: Run calls it again once the window is there
	}
	dmOnly := a.tray == nil && !a.alwaysShowTray && !a.inTray && unread > 0
	if err := a.ensureTray(); err != nil {
		log.Printf("jvideo: tray: %v", err)
		return
	}
	if dmOnly {
		a.trayDMOnly = true
	} else if a.alwaysShowTray || a.inTray {
		a.trayDMOnly = false
	}
	a.refreshTrayMenu()
}

// setAlwaysShowTray is 托盘图标常驻's switch (#503). Turning it off removes
// the icon at once while the window shows (unless unread DMs hold it), or as
// it comes back from the tray.
func (a *app) setAlwaysShowTray(on bool) {
	a.alwaysShowTray = on
	a.trayDropOnShow = false
	if on {
		a.trayDMOnly = false
	} else {
		if a.inTray {
			a.trayDropOnShow = true
		} else if a.trayDMUnread() > 0 {
			a.trayDMOnly = true
		} else {
			a.destroyTray()
		}
	}
	a.syncTray()
	if on && a.tray != nil && !a.trayReachable() {
		a.toast = "菜单栏没有显示托盘图标，请在「系统设置 → 菜单栏」里允许 Jvideo，或减少刘海旁的图标"
	}
}

func (a *app) destroyTray() {
	a.cancelTrayVisCheck()
	if a.tray == nil {
		return
	}
	tray := a.tray
	a.tray = nil
	a.trayDMCount = 0
	a.trayDMEnglish = false
	a.trayDMOnly = false
	tray.Destroy()
}

// trayDMUnread is the tray's mark of unread DMs, which only desktop
// notifications promise (their settings row, #764).
func (a *app) trayDMUnread() int {
	if !a.dmPrefs.Enabled {
		return 0
	}
	return a.dmUnread()
}

func (a *app) refreshTrayMenu() {
	if a.tray == nil || a.quitting {
		return
	}
	n, english := a.trayDMUnread(), uiEnglish.Load()
	if n != a.trayDMCount || n > 0 && english != a.trayDMEnglish {
		if (n > 0) != (a.trayDMCount > 0) {
			icon := trayPNG
			if n > 0 {
				icon = unreadTrayPNG()
			}
			if err := a.tray.SetIcon(icon, false); err != nil {
				log.Printf("jvideo: tray icon: %v", err)
			}
		}
		a.tray.SetToolTip(a.trayToolTip())
		a.trayDMCount, a.trayDMEnglish = n, english
	}
}

// trayMenuItems is the icon's right-click menu (#503): unread DMs if any,
// 播放/暂停 and 静音 for what plays, then 打开 Jvideo, 隐藏到托盘 while the
// window shows, and 退出.
func (a *app) trayMenuItems() []*mygo.MenuItem {
	var items []*mygo.MenuItem
	if n := a.trayDMUnread(); n > 0 && a.dmWatch != nil {
		id := dmNoticePrefix + a.dmWatch.account + ":"
		items = append(items, &mygo.MenuItem{
			Label: rawStr(fmt.Sprintf(tl("%d 条未读私信"), n)),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openDMNotice(id) },
		}, mygo.Separator())
	}
	if !a.trayHibernated {
		toggle, playing := a.mainPlayControl()
		side := false
		if sp, ok := a.sidePlayback(); ok && sp.toggle != nil {
			side = true
			playing = playing || !sp.paused
		}
		if toggle != nil || side {
			items = append(items, &mygo.MenuItem{
				Label: tl(onOff(playing, "暂停", "播放")),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.globalPlayPause() },
			})
		}
	}
	items = append(items,
		&mygo.MenuItem{
			Label: tl(onOff(a.muted || a.volume == 0 || a.globalMute, "取消静音", "静音")),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.toggleMute()
				a.redraw()
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{Label: tl("打开 Jvideo"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showFromTray() }},
	)
	if !a.inTray {
		items = append(items, &mygo.MenuItem{
			Label: tl("隐藏到托盘"),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.hideToTray() },
		})
	}
	return append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: tl("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { a.quit() }},
	)
}

// minimizedToTray runs as the main window is minimized: with 最小化窗口时缩
// 到托盘 on (#362) the window goes on to the tray. Minimizing is leaving the
// app, so 切走窗口时 still decides what plays (#785): 自动暂停 pauses it to
// play on as the window comes back, 自动小窗播放 opens 小窗 instead of the
// tray, the window left minimized for 小窗 to return to. 缩到托盘时继续播放
// overrides both and plays on in the tray; with 不处理, or nothing for 小窗
// to play, the tray pauses as a close does. 小窗 minimizes the window
// itself, and 老板键 and a quit hide it their own way. Without a tray the
// window stays minimized, and the blur that follows does 切走窗口时.
func (a *app) minimizedToTray() {
	if !a.minimizeToTray || a.pipOn || a.bossHidden || a.quitting || a.inTray {
		return
	}
	follow := !a.trayKeepsPlaying
	if follow && a.blurAction == blurPip {
		if a.leaveAs(blurPip); a.pipOn {
			return
		}
	}
	if follow && a.blurAction == blurPause {
		if !a.hideToTrayWithMode(true, true) {
			return
		}
		a.leaveAs(blurPause)
		return
	}
	a.blurAutoPause, a.blurResume = false, nil
	a.hideToTrayWithMode(a.trayKeepsPlaying, true)
}

// hideToTray hides the window (and macOS Dock icon) behind a tray icon whose
// click restores the app and whose menu quits. Unless 缩到托盘时继续播放 is on,
// it hibernates all heavy resources to keep idle footprint minimal.
func (a *app) hideToTray() bool {
	a.blurAutoPause, a.blurResume = false, nil
	return a.hideToTrayWithMode(a.trayKeepsPlaying, false)
}

func (a *app) hideToTrayWithMode(keepPlaying, requireTray bool) bool {
	if a.win != nil || a.newTray != nil {
		if err := a.ensureTray(); err != nil {
			log.Printf("jvideo: tray: %v", err)
			if requireTray {
				return false
			}
			if a.bossKeyReg == "" { // without a tray or boss key nothing could bring the window back
				a.toast = "无法创建系统托盘图标：" + err.Error()
				a.showFromTray()
				return false
			}
		}
	}
	// Persist settings when hiding to tray so an installer closing the main
	// window and later terminating the tray process cannot lose them (#504).
	if err := a.flushSettings(); err != nil {
		log.Printf("settings: flush on hide to tray: %v", err)
	}
	a.setInTray(true)
	a.trayDMOnly = false
	a.trayHibernated = !keepPlaying
	if a.tray != nil {
		a.tray.SetToolTip(a.trayToolTip())
	}
	if a.searchInline != nil {
		a.release(a.searchInline)
	}
	if keepPlaying {
		a.blurResume, a.blurPip = nil, false
		a.closePromptOpen = false
		a.closePromptRemember = false
		a.setPip(false)
		if a.win != nil {
			a.win.Hide()
		}
		a.hideDock()
		a.syncNowPlaying()
		a.syncFollowAway()
		return true
	}
	a.hibernateForTray()
	a.syncNowPlaying()
	a.syncFollowAway()
	if a.win != nil {
		a.win.Hide()
	}
	a.hideDock()
	a.scheduleTrayMemoryTrim()
	return true
}

// A Dock can restore or activate the window without a tray click.
// Never call Show or Focus from inside those notifications.
func (a *app) restoreExternalTray() {
	if !a.inTray || a.bossHidden || a.quitting || (a.win != nil && (!a.win.IsVisible() || a.win.IsMinimized())) {
		return
	}
	wasHibernated := a.inTray && a.trayHibernated
	a.setInTray(false)
	a.trayHibernated = false
	a.cancelTrayMemoryTrim()
	a.cancelTrayVisCheck()
	a.setDockVisible(true)
	a.awayMainOff = false
	a.awayMainMin = a.win != nil && a.win.IsMinimized()
	a.syncFollowAway()
	if a.trayDropOnShow && !a.alwaysShowTray {
		a.trayDropOnShow = false
		if a.trayDMUnread() > 0 {
			a.trayDMOnly = true
			if a.tray != nil {
				a.tray.SetToolTip(a.trayToolTip())
			}
		} else {
			a.destroyTray()
		}
	} else if a.tray != nil {
		a.tray.SetToolTip(a.trayToolTip())
	}
	if wasHibernated {
		a.resumeFromTray()
	} else {
		a.syncNowPlaying()
	}
}

func (a *app) showFromTray() {
	wasHibernated := a.inTray && a.trayHibernated
	a.bossHidden = false
	a.setInTray(false)
	a.trayHibernated = false
	a.cancelTrayMemoryTrim()
	a.cancelTrayVisCheck()
	a.setDockVisible(true)
	if a.win != nil {
		a.win.Show()
		a.win.Restore()
		a.win.Focus()
		mygo.App.Focus()
	}
	a.awayMainOff = false
	a.awayMainMin = a.win != nil && a.win.IsMinimized()
	a.syncFollowAway()
	if a.trayDropOnShow && !a.alwaysShowTray { // 托盘图标常驻 turned off while in the tray (#503)
		a.trayDropOnShow = false
		if a.trayDMUnread() > 0 {
			a.trayDMOnly = true
			if a.tray != nil {
				a.tray.SetToolTip(a.trayToolTip())
			}
		} else {
			a.destroyTray()
		}
	} else if a.tray != nil {
		a.tray.SetToolTip(a.trayToolTip())
	}
	if wasHibernated {
		a.resumeFromTray()
	} else {
		a.syncNowPlaying()
		a.redraw()
	}
}

func (a *app) resumeFromTray() {
	a.startMainWatch()
	if len(a.watched) > 0 && a.signedIn && a.watchTimer == nil {
		a.sendWatchedLater()
	}
	switch a.mode {
	case modeHongguo:
		if a.hg != nil {
			a.hgEnsureActiveLoaded()
		}
	case modeBili:
		if a.bili != nil {
			a.biliEnsureActiveLoaded()
		}
	case modeNetease:
		a.neteaseEnsureActiveLoaded()
	case modeFanqie:
		if a.fq != nil {
			a.fqEnsureActiveLoaded()
		}
	case modeWeread:
		a.wrEnsureActiveLoaded()
	default:
		if len(a.pages) > 0 {
			a.fill()
		}
	}
	a.syncNowPlaying()
	a.redraw()
}

// toggleBossHide pauses playback and hides the window to the tray when visible,
// or brings it back to the front when hidden or minimized.
func (a *app) toggleBossHide() {
	if a.quitting {
		return
	}
	hidden := a.inTray
	if a.win != nil {
		// 隐身模式 hides it for the task switcher alone, the app still in use.
		hidden = hidden || !a.win.IsVisible() && !a.stealth.hidMain || a.win.IsMinimized()
	}
	if hidden {
		a.showFromTray()
		return
	}
	a.bossHidden = true
	a.pausePlayback()
	a.hideToTrayWithMode(false, false)
	a.syncNowPlaying()
}
