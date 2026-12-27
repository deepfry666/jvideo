package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

// 分屏 (#166) shares the window between two modes. The main pane is a.mode
// with everything it has: its pages, search, settings and shortcuts. The side
// pane is a second mode whose state stays as it was when it left the main
// pane (a.hg, a.bili), with only its player and a bar shown. Each mode has
// one state, so the two panes are always two modes, and opening the side's
// mode in the main pane swaps them.
//
// The side holds the long-video modes alone (红果短剧, 哔哩哔哩). 抖音 shares
// a.pages, a.paused and the live room, which isShortVideo ties to a.mode, and
// 网易云音乐 is an audio-only surface, so both play in the main pane only.
type splitState struct {
	on        bool
	side      appMode // the mode beside the main pane; modeNone while nothing is. Set with setSide
	sideMuted bool    // the side pane's 静音; the main pane's is a.muted
	// sideVolume is the side pane's volume, 0 to 1, once sideVolumeSet;
	// till then the side plays at the window's, a.volume.
	sideVolume    float64
	sideVolumeSet bool
	sideCover     bool // 去黑边: the side's picture fills its stage, its edges cut, rather than showing whole
	rotation      videoRotation
	vertical      bool    // 上下 rather than 左右
	percent       float32 // the main pane's share of the room, 0 for half
	zoomed        bool    // the side pane fills the window until 退出全屏 or Escape
	search        bool    // the side picker's search box takes the focus next frame
	prev          appMode // the mode the main pane showed before a.mode
	picker        splitPicker
	seeking       bool    // the side's progress bar is being dragged
	seekAt        float32 // where along it, 0 to 1

	menu   sideMenuKind // the side bar's open menu, one at a time (split_controls.go)
	reveal bool         // 选集 scrolls to the episode playing as it opens
}

// setSide puts m in the side pane. The side bar's menus and its seek drag
// were for what was there, so they close.
func (s *splitState) setSide(m appMode) {
	s.side, s.menu, s.seeking = m, sideMenuNone, false
	s.rotation = videoRotation{}
}

// Both a swap and a second pin can bring the old side back to the main pane.
// Keep the orientations with their videos, leaving in-progress presses behind.
func (a *app) moveMainToSide(next appMode) {
	var incoming videoRotation
	if next == a.split.side {
		incoming = a.split.rotation
	}
	a.split.setSide(onOff(sideable(a.mode), a.mode, modeNone))
	if a.split.side != modeNone {
		r := a.videoRotation
		a.split.rotation = videoRotation{target: r.target, player: r.player, orientation: r.orientation, keep: r.keep}
	}
	a.videoRotation = incoming
}

// modeNone is no mode: the side pane before one is put there.
const modeNone appMode = 255

// sideModes are the modes the side pane can play, in the mode menu's order.
var sideModes = []appMode{modeHongguo, modeBili}

// sideable reports whether m can play in the side pane.
func sideable(m appMode) bool {
	switch m {
	case modeHongguo, modeBili:
		return true
	}
	return false
}

// modeSummary returns m's short description from modeCatalog.
func modeSummary(m appMode) string {
	for _, item := range modeCatalog {
		if item.mode == m {
			return item.summary
		}
	}
	return ""
}

// splitHorizontal reports whether the main and side panes sit side-by-side
// (main on the left, side at the window's top-right).
func (a *app) splitHorizontal() bool {
	return a.split.on && !a.split.vertical && !a.split.zoomed
}

// windowTitleBarRight returns the width of OS caption buttons at the window's
// top-right corner (Windows/Linux minimize/maximize/close; 0 on macOS).
func windowTitleBarRight(c *ui.Context) float32 {
	if bar := c.TitleBar(); bar.Right > 0 {
		return bar.Right
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		return 138 // three native caption buttons, 46 DIPs each
	}
	return 0
}

// defaultSplitSide chooses an enabled sideable mode distinct from a.mode when
// opening split view without a playing video to pin.
func (a *app) defaultSplitSide() appMode {
	if side := a.split.prev; sideable(side) && side != a.mode && a.isModeEnabled(side) {
		return side
	}
	for _, m := range sideModes {
		if m != a.mode && a.isModeEnabled(m) {
			if _, playing := a.playback(m); playing {
				return m
			}
		}
	}
	for _, m := range sideModes {
		if m != a.mode && a.isModeEnabled(m) {
			return m
		}
	}
	return modeNone
}

// sound is the gain and the mute m's player plays at: the volume and the
// mute of the pane m shows in.
func (a *app) sound(m appMode) (float64, bool) {
	volume, muted := a.volume, a.muted
	if a.split.on && m == a.split.side {
		volume, muted = a.sideVolume(), a.split.sideMuted
	}
	if muted || a.globalMute || m == a.mode && a.shownVideoMuted() {
		return 0, true
	}
	return volume, false
}

// sideVolume is the side pane's volume: its own once set, else the window's.
func (a *app) sideVolume() float64 {
	if a.split.sideVolumeSet {
		return a.split.sideVolume
	}
	return a.volume
}

// setSideVolume sets the side pane's sound, muted or at v from 0 to 1; the
// main pane's stays as it is.
func (a *app) setSideVolume(v float64, muted bool) {
	a.split.sideVolume, a.split.sideVolumeSet, a.split.sideMuted = max(0, min(a.maxVolume(), v)), true, muted
	a.applyVolume(a.volume, a.muted) // each player to the sound of its pane
}

func (a *app) nudgeSideVolume(d float64) {
	a.setSideVolume(nudgedVolume(a.sideVolume(), d), false)
}

// roomSize is the room the main pane's mode lays out in: the window's, less
// the side pane's while 分屏 shows both. Dialogs over the whole window keep
// c.Size.
func (a *app) roomSize(c *ui.Context) (float32, float32) {
	w, h := c.Size()
	if !a.split.on || a.split.zoomed {
		return w, h
	}
	share := a.split.percent / 100
	if share <= 0 {
		share = 0.5
	}
	if a.split.vertical {
		return w, h * share
	}
	return w * share, h
}

// redrawerMode has m's player choose again whether its drawer starts open,
// as it does for the room it first shows in: m has just moved to a pane of
// another size.
func (a *app) redrawerMode(m appMode) {
	switch {
	case m == modeHongguo && a.hg != nil && a.hg.player != nil:
		a.hg.player.drawerInit = false
	case m == modeBili && a.bili != nil:
		if a.bili.player != nil {
			a.bili.player.drawerInit = false
		}
		if a.bili.live != nil {
			a.bili.live.drawerInit = false
		}
	}
}

// dropPicture hides the picture of m's player in the pane it shows in.
func (a *app) dropPicture(m appMode) {
	s := &a.mainVideo
	if a.split.on && m == a.split.side {
		s = &a.splitVideo
	}
	s.hide()
	s.player = nil
}

// splitDropDisabled handles disabling a mode that is currently in the side pane.
func (a *app) splitDropDisabled(m appMode) {
	if !a.split.on || a.split.side != m {
		return
	}
	a.split.setSide(modeNone)
	a.splitVideo.hide()
	a.splitVideo.player = nil
	if next := a.defaultSplitSide(); next != modeNone {
		a.splitSetSide(next)
		return
	}
	a.splitClose()
}

// splitOpen turns 分屏 on. What plays in a long-video mode moves to the side
// and plays on; otherwise the main pane stays as it is (#217) and the side
// takes the long-video mode shown last, which opens again where it was.
func (a *app) splitOpen() {
	if a.split.on {
		return
	}
	a.split.on, a.split.zoomed, a.split.sideMuted, a.split.sideVolumeSet, a.split.picker.open = true, false, false, false, false
	a.split.setSide(modeNone)
	if _, playing := a.playback(a.mode); playing {
		a.splitPin()
		return
	}
	a.splitSetSide(a.defaultSplitSide())
}

// splitKey is 分屏's shortcut (#288): it opens 分屏, moves what the main
// pane plays beside it as 固定到分屏 does, and closes 分屏 when the main
// pane plays nothing to move.
func (a *app) splitKey() {
	_, playing := a.playback(a.mode)
	switch {
	case !a.split.on:
		a.splitOpen()
	case sideable(a.mode) && playing:
		a.splitPin()
	default:
		a.splitClose()
	}
}

// splitKeyName is 分屏's shortcut as a label shows it, "" while it has none.
func (a *app) splitKeyName() string {
	if k := a.bound(actSplit); len(k.combos) > 0 {
		return k.name
	}
	return ""
}

// splitButton is the long-video player bars' 分屏: this player goes beside
// the main pane and plays on there.
func (a *app) splitButton(c *ui.Context) {
	label := onOff(a.split.on, "固定到分屏", "分屏")
	keys := a.splitKeyName()
	if keys != "" {
		keys = "  " + keys
	}
	if iconButton(c.Key("split"), iconLayers, 16, white, label).Tooltip(fmt.Sprintf("%s%s", label, keys)).Clicked() {
		if a.split.on {
			a.splitPin()
		} else {
			a.splitOpen()
		}
	}
}

// brandMenuSplitActions renders the split-pane controls inside the brand menu.
func (a *app) brandMenuSplitActions(c *ui.Context) {
	ui.Box(c.Key("split-menu-sep")).Height(1).Margin(2, 6).Background(pal.hairline)
	action := func(key string, icon *ui.SVG, title, sub, keys string) bool {
		b := ui.ButtonBase(c.Key(key)).Row().Padding(8, 10).Gap(10).Radius(10).AlignItems(ui.Center).FocusRing(false).Label(tl(title))
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Box(c).Size(24, 24).Center().Children(func() { ui.Icon(c, icon).Size(17, 17).TextColor(pal.text) })
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
				ui.Text(c, tl(sub)).FontSize(11).TextColor(pal.muted).SingleLine()
			})
			if keys != "" {
				ui.Text(c, tl(keys)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
		})
		return b.Clicked()
	}
	_, playing := a.playback(a.mode)
	splitKey, pinKey, closeKey := a.splitKeyName(), "", ""
	if sideable(a.mode) && playing {
		pinKey = splitKey
	} else {
		closeKey = splitKey
	}
	if !a.split.on {
		sub := "副栏接着播上次的长视频，主栏照常用"
		if playing {
			sub = "这里在播的挪到副栏，主栏回到上一个模式"
		}
		if action("split-open", iconLayers, "分屏", sub, splitKey) {
			a.brandMenuOpen = false
			a.splitOpen()
		}
		return
	}
	if sideable(a.mode) && action("split-pin", iconPin, "固定到分屏", "把这里在播的挪到副栏", pinKey) {
		a.brandMenuOpen = false
		a.splitPin()
	}
	if action("split-close", iconClose, "退出分屏", "副栏停止播放，只留主栏", closeKey) {
		a.brandMenuOpen = false
		a.splitClose()
	}
}

// splitPin, 固定到分屏, moves the main pane's mode to the side, where it plays
// on, in place of what was there; the main pane goes back to the mode before.
// A mode playing nothing stays in the main pane, where a video can be opened:
// beside, it would only say so (#217).
func (a *app) splitPin() {
	pin := a.mode
	if !a.split.on || !sideable(pin) {
		return
	}
	if _, playing := a.playback(pin); !playing {
		a.toast = modeTitle(pin) + " 现在没有在播：先在这里打开视频，再点「固定到分屏」"
		return
	}
	if old := a.split.side; old != modeNone && old != pin {
		a.suspendMode(old)
	}
	back := a.split.prev
	if back == pin || back == modeNone || !a.isModeEnabled(back) {
		back = modeDouyin
		if !a.isModeEnabled(back) || back == pin {
			for _, m := range a.enabledModeList() {
				if m != pin {
					back = m
					break
				}
			}
		}
	}
	if back == pin {
		// Only one mode enabled: cannot switch main away from pin.
		a.split.setSide(modeNone)
		return
	}
	a.moveMainToSide(back) // as loud as it played in the main pane
	a.split.sideMuted, a.split.sideVolumeSet, a.split.picker.open = a.muted, false, false
	a.switchMode(back) // leaves pin alone: it is the side now
}

// splitSetSide puts m beside the main pane, opening it where it was.
func (a *app) splitSetSide(m appMode) {
	if !a.split.on || !sideable(m) || !a.isModeEnabled(m) || m == a.mode || m == a.split.side {
		return
	}
	if old := a.split.side; old != modeNone {
		a.suspendMode(old)
	}
	a.split.setSide(m)
	a.split.picker.open = false
	a.enterMode(m)
	a.applyVolume(a.volume, a.muted)
}

// splitSwap brings the side's mode to the main pane and the main's beside
// it (switchMode does both). 抖音 and 网易云音乐 stay out of the side, which
// waits for 固定到分屏 then.
func (a *app) splitSwap() {
	if a.split.on && a.split.side != modeNone {
		if !sideable(a.mode) {
			a.toast = modeTitle(a.mode) + " 只能放主栏：在这里选好内容后，点「固定到分屏」放回副栏"
		}
		a.switchMode(a.split.side)
	}
}

var iconCloseMain = strokeIcon(`<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M14 4v16M6 10l4 4m0-4-4 4"/>`)

// splitCloseMain turns 分屏 off keeping the side: switchMode carries the side's
// player and audio into the main pane. It suspends a main-only mode itself, or
// leaves it on the side for splitClose.
func (a *app) splitCloseMain() {
	if !a.split.on || a.split.side == modeNone {
		return
	}
	a.setPip(false)
	a.switchMode(a.split.side)
	a.splitClose()
}

// splitClose turns 分屏 off, letting the side's player and its stream go.
func (a *app) splitClose() {
	if !a.split.on {
		return
	}
	side := a.split.side
	if side != modeNone {
		a.suspendMode(side) // while it is the side, so its picture goes from the side pane
	}
	a.split.on, a.split.zoomed = false, false
	a.split.setSide(modeNone)
	a.splitVideo.hide()
	a.splitVideo.player = nil
	a.applyVolume(a.volume, a.muted)
	a.redrawerMode(a.mode) // the window's room again
}

// splitSearch, 副栏's 搜索, opens the side's own picker with its search box
// focused, or closes it again over what the side plays. The main pane stays
// as it is.
func (a *app) splitSearch() {
	p := &a.split.picker
	if _, playing := a.sidePlayback(); playing && p.open {
		p.open = false
		return
	}
	p.open, a.split.search = true, true
}

// sidePlay is what the side pane shows of its mode's player, read each frame.
type sidePlay struct {
	vp               videoPlayer
	target           rotationTarget // same episode/part as in the main pane, even across stream changes
	title, err       string
	artist           string // who made or hosts it, where the mode says: the system's media controls show it (#786)
	paused, loading  bool
	at, dur          time.Duration
	toggle           func()
	seek             func(time.Duration) // nil for a live stream
	step             func(d int)         // nil where the mode has no other episode or part
	canPrev, canNext bool
	tick             func() // what the mode's own player view does each frame

	live      bool                // a live stream: no seek bar or speed, 直播 for the time
	quality   string              // the definition or line playing, "" where the mode offers no other
	qualities func() []sideOption // its menu, built while open
	episodes  func() []sideOption // the title's episodes or parts, nil where it has one
	// dmFly is the bullet comments flying over the picture, as danmakuLayer
	// asks for them; nil where the mode has none. dmLoad loads them once 弹
	// turns them on; nil where they come by themselves.
	dmFly  func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration)
	dmLoad func()
}

// sidePlayback reads the side mode's player; false while it has none.
func (a *app) sidePlayback() (sidePlay, bool) {
	if !a.split.on {
		return sidePlay{}, false
	}
	return a.playback(a.split.side)
}

// playback reads m's player; false while it has none.
func (a *app) playback(m appMode) (sidePlay, bool) {
	follow := func(vp videoPlayer) {
		if s, ok := vp.(*streamPlayer); ok {
			s.update()
		}
	}
	// errText is the mode's error, its player's, or, while it has no player,
	// why its video's detail did not load.
	errText := func(vp videoPlayer, msg, detailErr string) string {
		if msg != "" {
			return msg
		}
		if vp != nil && vp.Err() != nil {
			return vp.Err().Error()
		}
		if vp == nil {
			return detailErr
		}
		return ""
	}
	switch m {
	case modeHongguo:
		if a.hg == nil || a.hg.player == nil {
			break
		}
		hp := a.hg.player
		title := hp.series.Title
		if _, ok := hp.currentEpisode(); ok {
			title += fmt.Sprintf(" · 第%d集", hp.episodeNumber(hp.epIdx))
		}
		return sidePlay{
			target: rotationTarget{hp, hp.epIdx},
			vp:     hp.pl.vp, title: title, err: errText(hp.pl.vp, hp.errInfo.Message, ""), paused: hp.paused, loading: hp.loading,
			at: hp.at(), dur: hp.duration(), toggle: a.hgTogglePlay,
			seek:    func(t time.Duration) { a.hgSeek(hp, t) },
			step:    func(d int) { a.hgPlayEpisode(hp.epIdx + d) },
			canPrev: hp.epIdx > 0, canNext: hp.epIdx+1 < len(hp.episodes),
			tick:    func() { follow(hp.pl.vp); a.hgTick(hp, hp.at(), hp.duration()) },
			quality: hp.qualityShown(), qualities: a.hgSideQualities(hp), episodes: a.hgSideEpisodes(hp),
			dmFly: func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				return a.hgFly(hp, w, h, late, pt)
			},
			dmLoad: func() { a.hgEnsureDanmaku(hp) },
		}, true
	case modeBili:
		if a.bili == nil {
			break
		}
		if top := a.bili.top(); top != nil && top.kind == biliPageLive && a.bili.live != nil {
			lp := a.bili.live
			return sidePlay{
				target: rotationTarget{lp, 0},
				vp:     lp.pl.vp, title: lp.room.Title, artist: lp.room.UName, err: errText(lp.pl.vp, lp.errMsg, ""), paused: lp.paused, loading: lp.loading,
				toggle: a.biliToggleLivePlay, tick: func() { follow(lp.pl.vp) },
				live: true, quality: biliFirstNonEmpty(lp.pb.QualityLabel, "画质"), qualities: a.biliLiveSideQualities(lp),
				dmFly: func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
					return a.biliLiveFly(lp, w, h, late, pt)
				},
			}, true
		}
		bp := a.bili.player
		if bp == nil {
			break
		}
		hasPrev, hasNext, _ := bp.episodeNav()
		return sidePlay{
			target: bp.rotationTarget(),
			vp:     bp.pl.vp, title: bp.video.Title, artist: bp.video.Owner.Name, err: errText(bp.pl.vp, bp.errMsg, bp.detailErr), paused: bp.paused,
			loading: bp.loading || (bp.detailLoading && bp.pl.vp == nil),
			at:      bp.at(), dur: bp.duration(), toggle: a.biliTogglePlay, step: a.biliStepPart,
			seek:    func(t time.Duration) { a.biliSeek(bp, t) },
			canPrev: hasPrev, canNext: hasNext,
			tick:    func() { follow(bp.pl.vp); a.biliTick(bp, bp.at(), bp.duration()) },
			quality: bp.qualityLabel(), qualities: a.biliSideQualities(bp), episodes: a.biliSideEpisodes(bp),
			dmFly: func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				return a.biliFly(bp, w, h, late, pt)
			},
			dmLoad: func() { a.biliEnsureDanmaku(bp) },
		}, true
	}
	return sidePlay{}, false
}

// splitView lays the main pane, built by main, beside the side pane, each
// on its own player surface; with the side pane 全屏, the side alone.
func (a *app) splitView(c *ui.Context, main func()) {
	winW, _ := c.Size()
	sideW := winW
	sidePane := func() {
		// The main pane's 固定到分屏 button can move a video in this very frame.
		sp, playing := a.sidePlayback()
		if playing && sp.tick != nil {
			sp.tick()
		}
		a.sidePane(c, sp, playing, sideW)
	}
	if a.split.zoomed {
		sidePane()
		return
	}
	if a.split.percent <= 0 {
		a.split.percent = 50
	}
	if !a.split.vertical {
		sideW = winW * (1 - a.split.percent/100)
	}
	mainPane := func() { ui.Box(c.Key("split-main")).Fill().Children(main) }
	split := ui.SplitPercent
	limits := ui.SplitLimits{FirstMin: 320, SecondMin: 280}
	if a.split.vertical {
		split = ui.SplitVerticalPercent
		limits = ui.SplitLimits{FirstMin: 320, SecondMin: 240}
	}
	split(c, &a.split.percent, mainPane, sidePane).SplitReset(50).
		SplitLimits(limits).Label(tl("分屏分隔条")).Fill()
}

// sidePane is the side mode's player: whose it is, its title and buttons
// above, the picture, and play, the episodes and the time below.
func (a *app) sidePane(c *ui.Context, sp sidePlay, playing bool, sideW float32) {
	surface := &a.splitVideo
	surface.begin(a.win)
	defer surface.end()
	surface.rotation = &a.split.rotation
	surface.rotation.show(sp.target, sp.vp)
	// The side's picture sits above the window's web views: a main-pane dialog
	// with one (a login) would show the video in its place (#339). Each modal
	// check is false unless its mode is the main one.
	surface.off = a.settingsOpen || a.closePromptOpen || a.quitConfirmOpen || a.upd.modalOpen() || a.hubUI.open || a.bookmarkPick.open || a.picViewer.open || a.dl.open || a.loginOpen ||
		a.group.open || a.relations.open || (a.isShortVideo() && (a.dlConfirm != nil || a.lv.modalOpen())) ||
		a.hgModalOpen() || a.biliModalOpen() || a.neteaseModalOpen() || a.fqModalOpen()
	side := a.split.side
	button := func(icon *ui.SVG, label string) bool {
		return iconButton(c, icon, 16, pal.text, label).Tooltip(tl(label)).Clicked()
	}
	// In horizontal split (and side-pane zoomed), the side pane reaches the
	// window's top-right corner. Render an opaque pal.bg top bar matching the
	// main pane's topBarHeight: it prevents transparent-frame ghosting on
	// Windows, keeps OS caption buttons legible in light/dark themes, drags the
	// window, and hosts the window-level controls right beside OS buttons (#204).
	hasTopBar := a.splitHorizontal() || a.split.zoomed
	bar := c.TitleBar()
	topH := max(float32(topBarHeight), bar.Bottom)
	picking := side != modeNone && (a.split.picker.open || !playing)
	// A mode dragged out of the menu or the dock goes here (split_drag.go),
	// the hint over the picture, which would hide it.
	pane := ui.Column(c.Key("split-side")).Fill().Background(pal.bg)
	dragged, over := ui.DragOver[modeDrag](pane)
	a.dragTrack.see(dragged, over)
	if v, ok := ui.Drop[modeDrag](pane); ok {
		a.dropMode(v.mode)
	}
	surface.off = surface.off || over || picking
	if !surface.off && nativePlayer(sp.vp) { // the picture shows through the hole surface.background leaves (#338)
		pane.Background(ui.Color{})
	}
	pane.Children(func() {
		if over {
			defer a.dropHint(c, dragged.mode, onOff(!picking && playing && sp.vp != nil, vid, pal), true)
		}
		if hasTopBar {
			barRight := windowTitleBarRight(c)
			padLeft := float32(12)
			if a.split.zoomed && bar.Left > 0 {
				padLeft += bar.Left
			}
			compact := sideW-barRight-padLeft < 260
			ui.Row(c.Key("split-side-top")).Height(topH).Padding(0, 12+barRight, 0, padLeft).Gap(6).
				AlignItems(ui.Center).Justify(ui.End).Background(pal.bg).DragWindow().Children(func() {
				a.windowTopControls(c, compact)
			})
			ui.Box(c).Height(1).Background(pal.hairline)
		}
		title := func() {
			a.sideModeSwitcher(c)
			ui.Text(c, tl(sp.title)).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		}
		narrow := sideW < 440 // the buttons take the whole row
		if narrow {
			ui.Row(c.Key("split-side-title")).Height(34).PaddingX(10).Gap(4).AlignItems(ui.Center).Background(pal.raised).Children(title)
		}
		ui.Row(c.Key("split-side-bar")).Height(44).PaddingX(10).Gap(4).AlignItems(ui.Center).Justify(ui.End).Background(pal.raised).Children(func() {
			if !narrow {
				title()
			}
			if side != modeNone {
				if button(iconSearch, "副栏搜索") {
					a.splitSearch()
				}
				if button(iconShuffle, "交换主副栏") {
					a.splitSwap()
				}
			}
			if button(onOff(a.split.zoomed, iconShrink, iconExpand), onOff(a.split.zoomed, "退出副栏全屏", "副栏全屏")) {
				a.split.zoomed = !a.split.zoomed
			}
			if !a.split.zoomed && button(iconLayers, onOff(a.split.vertical, "改为左右分屏", "改为上下分屏")) {
				a.split.vertical = !a.split.vertical
			}
			if side != modeNone && iconButton(c.Key("split-close-main"), iconCloseMain, 16, pal.text, "关闭主栏").
				Tooltip(tl("关闭主栏，保留副栏")).Clicked() {
				a.splitCloseMain()
			}
			if iconButton(c.Key("split-close-side"), iconClose, 16, pal.text, "关闭分屏").
				Tooltip(tl("关闭副栏，保留主栏")).Clicked() {
				a.splitClose()
			}
		})
		if !a.split.on || a.split.side != side {
			return // the header closed or moved this pane
		}
		stage := ui.ButtonBase(c.Key("split-side-stage")).Grow(1).Clip().FocusRing(false).Label(tl("副栏画面"))
		stageBg := pal.bg
		if !picking && playing && sp.vp != nil {
			stageBg = ui.RGB(0, 0, 0)
		}
		stage.Children(func() {
			surface.background(c, stageBg)
			switch {
			case picking:
				a.sidePicker(c, playing, sideW)
				return
			case playing && sp.vp != nil:
				surface.video(c, sp.vp, a.split.sideCover, ui.Element{}, 0).Fill().Fit(onOff(a.split.sideCover, ui.Cover, ui.Contain))
				a.sideDanmaku(c, sp, stage.Bounds())
				if sp.paused && sp.err == "" {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
						ui.Icon(c, iconPlay).Size(48, 48).TextColor(white).Opacity(0.85)
					})
				}
			default:
				a.sideEmpty(c, sp, playing)
			}
			if sp.err != "" && sp.vp != nil { // without a picture, sideEmpty shows it centred
				ui.Text(c, tl("播放出错："+sp.err)).FontSize(12).TextColor(white).Absolute().Left(12).Right(12).Bottom(12)
			}
		})
		if stage.Clicked() && !picking && !sp.live && sp.toggle != nil && sp.vp != nil {
			sp.toggle()
		}
		if !playing {
			return
		}
		a.sideControls(c, sp, sideW)
		if !sp.paused {
			c.After(250 * time.Millisecond) // the time, and the side's tick while the main pane rests
		}
	})
}

// sideEmpty fills the side pane while its player opens, why it did not open
// with a way to pick another, or while no mode is beside: how to put one
// there, and the long-video modes to show.
func (a *app) sideEmpty(c *ui.Context, sp sidePlay, playing bool) {
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(12).Padding(20).Children(func() {
		if playing && sp.err != "" && sp.vp == nil {
			ui.Text(c, tl("播放出错："+sp.err)).FontSize(13).TextColor(pal.text).TextAlign(ui.Center).MaxLines(4)
			if ui.Button(c.Key("split-side-repick"), tl("重新选片")).Clicked() {
				a.split.picker.open = true
			}
			return
		}
		if playing && (sp.loading || sp.vp == nil) {
			ui.Text(c, tl("正在打开…")).FontSize(13).TextColor(pal.muted)
			return
		}
		ui.Text(c, tl("副栏还没有内容")).FontSize(15).FontWeight(600).TextColor(pal.strong)
		// A player page has no mode menu at its top left, so the way there
		// is the player bar's button, the shortcut, or the button below
		// while the main pane plays (#288).
		ui.Text(c, tl("在主栏打开红果短剧或哔哩哔哩的视频，点播放栏里的「固定到分屏」放到这里")).
			FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)
		if k := a.splitKeyName(); k != "" {
			ui.Text(c, tl("分屏快捷键："+k)).FontSize(12).TextColor(pal.muted)
		}
		if _, mainPlaying := a.playback(a.mode); mainPlaying && sideable(a.mode) {
			if ui.Button(c.Key("split-pin-main"), tl("把主栏的 "+modeTitle(a.mode)+" 放到副栏")).Clicked() {
				a.splitPin()
			}
		}
		if ui.Button(c.Key("split-side-choose"), tl("选择副栏模式")).Clicked() {
			a.split.menu = sideMenuMode
		}
	})
}
