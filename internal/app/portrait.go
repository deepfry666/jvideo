package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Mini portrait companion mode (小竖屏模式): morphs the main window into a
// compact 9:16 vertical player docked neatly to the edge of the screen and
// pinned on top, while keeping full native playback, scroll/keyboard switching,
// danmaku, captions, and floating overlays across 抖音, 红果短剧, and 哔哩哔哩.
const (
	portraitDefaultW      = 340
	portraitDefaultH      = 604 // 9:16 phone proportion (fallback & small-laptop floor)
	portraitMinW          = 270
	portraitMinH          = 400
	portraitSideMargin    = 20
	portraitAspect        = 9.0 / 16.0
	portraitHeightRatio   = 0.78 // ~78% of work area height (~75% of full screen height)
	portraitMaxWidthRatio = 0.42 // cap width on vertical/narrow displays while keeping 9:16
	portraitMarginRatio   = 0.02
	portraitMinMargin     = 16
	portraitMaxMargin     = 36

	pipDefaultW           = 480
	pipDefaultH           = 270 // 16:9 floating PiP fallback & small-laptop floor
	pipMinW               = 240
	pipMinH               = 135
	pipAspect             = 16.0 / 9.0
	pipWidthRatio         = 0.28 // ~28% of work area width on landscape displays
	pipPortraitWidthRatio = 0.45 // comfortable width share on vertical displays
	pipMaxHeightRatio     = 0.30 // prevents oversized PiP on ultrawide displays
)

var iconPortrait = strokeIcon(`<rect x="6.5" y="2.5" width="11" height="19" rx="2.2"/><path d="M10.5 18.2h3"/>`)

// workAreaFor returns the work area of the display best matching b, falling
// back to the primary display if DisplayMatching returns an empty rect.
func workAreaFor(b mygo.Rectangle) mygo.Rectangle {
	work := mygo.Screen.DisplayMatching(b).WorkArea
	if work.Width <= 0 || work.Height <= 0 {
		work = mygo.Screen.PrimaryDisplay().WorkArea
	}
	return work
}

// portraitMarginFor computes a comfortable screen-edge breathing margin scaled
// gently to the display's smaller dimension.
func portraitMarginFor(work mygo.Rectangle) int {
	if work.Width <= 0 || work.Height <= 0 {
		return portraitSideMargin
	}
	m := int(math.Round(float64(min(work.Width, work.Height)) * portraitMarginRatio))
	return min(portraitMaxMargin, max(portraitMinMargin, m))
}

// portraitZoomedMin returns portrait's minimum content size in window DIPs for zoom z.
func portraitZoomedMin(z float32) (int, int) {
	if z <= 0 {
		z = 1
	}
	return int(math.Ceil(float64(portraitMinW * z))), int(math.Ceil(float64(portraitMinH * z)))
}

// portraitDefaultRect computes a screen-adaptive 9:16 portrait window rectangle
// docked on the right (or left when leftSide is true) of work, vertically
// centered and clamped to fit within work. On larger/higher-resolution displays
// it scales proportionally to ~78% of work height (capped to 42% of work width
// on vertical/narrow displays), while small laptops keep at least the baseline
// 340x604*z size unless clamped by a short screen.
func portraitDefaultRect(work mygo.Rectangle, frameW, frameH int, z float32, leftSide bool) mygo.Rectangle {
	if z <= 0 {
		z = 1
	}
	if frameW < 0 {
		frameW = 0
	}
	if frameH < 0 {
		frameH = 0
	}
	margin := portraitMarginFor(work)
	minCW, minCH := portraitZoomedMin(z)
	cw := int(math.Round(float64(portraitDefaultW * z)))
	ch := int(math.Round(float64(portraitDefaultH * z)))

	if work.Width > 0 && work.Height > 0 {
		adaptCH := int(math.Round(float64(work.Height)*portraitHeightRatio)) - frameH
		if adaptCH > ch {
			ch = adaptCH
		}
		cw = int(math.Round(float64(ch) * portraitAspect))

		// Cap companion width on narrow/vertical displays while keeping 9:16.
		shareCW := int(math.Round(float64(work.Width)*portraitMaxWidthRatio)) - frameW
		if shareCW > 0 && cw > shareCW {
			cw = max(minCW, shareCW)
			ch = max(minCH, int(math.Round(float64(cw)/portraitAspect)))
		}

		// Always fit inside the display's work area with breathing margins.
		maxCH := work.Height - frameH - 2*margin
		if maxCH > 0 && ch > maxCH {
			ch = max(minCH, maxCH)
			cw = max(minCW, int(math.Round(float64(ch)*portraitAspect)))
		}
		maxCW := work.Width - frameW - 2*margin
		if maxCW > 0 && cw > maxCW {
			cw = max(minCW, maxCW)
		}
	}

	outerW := cw + frameW
	outerH := ch + frameH
	if work.Width <= 0 || work.Height <= 0 {
		return mygo.Rectangle{X: margin, Y: margin, Width: outerW, Height: outerH}
	}

	x := work.X + work.Width - outerW - margin
	if leftSide {
		x = work.X + margin
	}
	y := work.Y + (work.Height-outerH)/2
	return clampRectToWork(mygo.Rectangle{X: x, Y: y, Width: outerW, Height: outerH}, work)
}

// pipDefaultRect computes a screen-adaptive 16:9 floating PiP window rectangle
// docked at the bottom-right of work with comfortable margins.
func pipDefaultRect(work mygo.Rectangle, z float32) mygo.Rectangle {
	if z <= 0 {
		z = 1
	}
	margin := portraitMarginFor(work)
	minW := int(math.Ceil(float64(pipMinW * z)))
	minH := int(math.Ceil(float64(pipMinH * z)))
	w := int(math.Round(float64(pipDefaultW * z)))
	h := int(math.Round(float64(pipDefaultH * z)))
	if work.Width <= 0 || work.Height <= 0 {
		return mygo.Rectangle{X: margin, Y: margin, Width: w, Height: h}
	}

	widthRatio := pipWidthRatio
	if work.Width < work.Height {
		widthRatio = pipPortraitWidthRatio
	}
	adaptW := int(math.Round(float64(work.Width) * widthRatio))
	maxAdaptW := int(math.Round(float64(work.Height) * pipMaxHeightRatio * pipAspect))
	if maxAdaptW > 0 && adaptW > maxAdaptW {
		adaptW = maxAdaptW
	}
	if adaptW > w {
		w = adaptW
	}
	h = int(math.Round(float64(w) / pipAspect))

	maxW := work.Width - 2*margin
	if maxW > 0 && w > maxW {
		w = max(minW, maxW)
		h = max(minH, int(math.Round(float64(w)/pipAspect)))
	}
	maxH := work.Height - 2*margin
	if maxH > 0 && h > maxH {
		h = max(minH, maxH)
		w = max(minW, int(math.Round(float64(h)*pipAspect)))
	}
	if w < minW {
		w = minW
	}
	if h < minH {
		h = minH
	}

	x := work.X + work.Width - w - margin
	y := work.Y + work.Height - h - margin
	return clampRectToWork(mygo.Rectangle{X: x, Y: y, Width: w, Height: h}, work)
}

// portraitBoundsFor chooses the window bounds when entering 小竖屏模式: reuse
// saved if it was captured on the same display work area (or overlaps when
// savedWork is unknown) and has valid portrait dimensions; otherwise compute a
// fresh adaptive default docked on the right side of work.
func portraitBoundsFor(work mygo.Rectangle, frameW, frameH int, z float32, saved, savedWork mygo.Rectangle) mygo.Rectangle {
	minCW, minCH := portraitZoomedMin(z)
	minW := minCW + max(0, frameW)
	minH := minCH + max(0, frameH)
	sameDisplay := savedWork.Width <= 0 || savedWork.Height <= 0 || savedWork == work
	if sameDisplay && saved.Width >= minW && saved.Height >= minH {
		if work.Width <= 0 || work.Height <= 0 {
			return saved
		}
		// Ensure saved still overlaps the current display's work area.
		interW := min(saved.X+saved.Width, work.X+work.Width) - max(saved.X, work.X)
		interH := min(saved.Y+saved.Height, work.Y+work.Height) - max(saved.Y, work.Y)
		if interW >= 80 && interH >= 80 {
			r := saved
			if r.Width > work.Width {
				r.Width = work.Width
			}
			if r.Height > work.Height {
				r.Height = work.Height
			}
			return clampRectToWork(r, work)
		}
	}
	return portraitDefaultRect(work, frameW, frameH, z, false)
}

// clampRectToWork keeps r inside work without shrinking it unless work itself
// is smaller than r.
func clampRectToWork(r, work mygo.Rectangle) mygo.Rectangle {
	if work.Width <= 0 || work.Height <= 0 {
		return r
	}
	maxX := work.X + work.Width - r.Width
	maxY := work.Y + work.Height - r.Height
	if maxX < work.X {
		r.X = work.X
	} else {
		r.X = min(max(r.X, work.X), maxX)
	}
	if maxY < work.Y {
		r.Y = work.Y
	} else {
		r.Y = min(max(r.Y, work.Y), maxY)
	}
	return r
}

// togglePortrait switches 小竖屏模式 on or off.
func (a *app) togglePortrait() {
	if a.portrait {
		a.exitPortrait()
		return
	}
	a.enterPortrait()
}

// enterPortrait morphs the main window into a compact 9:16 vertical player
// docked to the side of the screen and pinned on top.
func (a *app) enterPortrait() {
	if a.portrait {
		return
	}
	if !a.showsPlayer() {
		a.toast = "请先打开一个视频播放"
		return
	}
	if a.pipOn {
		a.setPip(false)
	}

	// Dismiss open sidebars/panels so the portrait screen starts clean.
	a.sheet, a.notes, a.dms = nil, nil, nil
	if a.liveChat != nil {
		a.liveChat.hidden = true
	}
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.drawerOpen = false
		a.hg.player.drawerInit = true
	}
	if a.bili != nil && a.bili.player != nil {
		a.bili.player.drawerOpen = false
		a.bili.player.drawerInit = true
	}
	if a.bili != nil && a.bili.live != nil {
		a.bili.live.drawerOpen = false
		a.bili.live.drawerInit = true
	}

	// Snapshot window and player state for exact restoration on exit.
	if a.fullScreen() {
		// 小竖屏 sizes the window, so it leaves full screen, the user's own too:
		// that one had no 网页全屏 under it to come back to (#317).
		a.portraitPrevTheater = a.tookScreen && a.theaterPrev
		a.tookScreen = false
		a.setWindowFull(false)
	} else {
		a.portraitPrevTheater = a.theater && !a.autoTheater
	}
	a.portraitPrevPin = a.alwaysOnTop
	a.portraitPrevMax = false
	a.portraitPrevBounds = mygo.Rectangle{}
	a.portraitRestoring = false

	var work mygo.Rectangle
	var frameW, frameH int
	if a.win != nil {
		// Resolve display work area before Unmaximize so a window maximized on
		// a secondary monitor docks on that same monitor.
		work = workAreaFor(a.win.Bounds())
		a.portraitPrevMax = a.win.IsMaximized()
		if a.portraitPrevMax {
			a.win.Unmaximize()
		}
		b := a.win.Bounds()
		cb := a.win.ContentBounds()
		a.portraitPrevBounds = b
		frameW = max(0, b.Width-cb.Width)
		frameH = max(0, b.Height-cb.Height)
		if work.Width <= 0 || work.Height <= 0 {
			work = workAreaFor(b)
		}
	}

	a.portrait = true
	a.theater = true
	a.autoTheater = false
	a.alwaysOnTop = true
	a.syncAlwaysOnTop()

	if a.win != nil {
		z := a.fitZoom()
		minW, minH := portraitZoomedMin(z)
		a.minSize = [2]int{minW, minH}
		a.win.SetMinimumSize(minW, minH)
		target := portraitBoundsFor(work, frameW, frameH, z, a.portraitBounds, a.portraitSavedWork)
		a.win.SetBounds(target)
	}

	if k := a.bound(actPortrait).name; k != "" {
		a.toast = fmt.Sprintf("小竖屏模式 · Esc 或 %s 还原", k)
	} else {
		a.toast = "小竖屏模式 · Esc 还原"
	}
	a.redraw()
}

// exitPortrait restores the main window's previous layout, size, position, and
// always-on-top state.
func (a *app) exitPortrait() {
	if !a.portrait {
		return
	}
	if a.win != nil && !a.fullScreen() {
		b := a.win.Bounds()
		if b.Width > 0 && b.Height > 0 {
			a.portraitBounds = b
			a.portraitSavedWork = workAreaFor(b)
		}
	}

	a.portrait = false
	a.theater = a.portraitPrevTheater
	a.autoTheater = false
	a.alwaysOnTop = a.portraitPrevPin
	a.syncAlwaysOnTop()

	if a.win != nil {
		z := a.fitZoom()
		least := [2]int{
			int(math.Ceil(float64(minWinW * z))),
			int(math.Ceil(float64(minWinH * z))),
		}
		if a.showsPlayer() {
			least = [2]int{
				int(math.Ceil(float64(theaterMinW * z))),
				int(math.Ceil(float64(theaterMinH * z))),
			}
		}
		if least != a.minSize {
			a.minSize = least
			a.win.SetMinimumSize(least[0], least[1])
		}
		a.wasSmall = true
		a.portraitRestoring = true
		if a.portraitPrevBounds.Width > 0 && a.portraitPrevBounds.Height > 0 {
			a.win.SetBounds(a.portraitPrevBounds)
		} else if a.regularSize[0] > 0 && a.regularSize[1] > 0 {
			a.win.SetContentSize(
				int(math.Ceil(float64(float32(max(a.regularSize[0], minWinW))*z))),
				int(math.Ceil(float64(float32(max(a.regularSize[1], minWinH))*z))),
			)
		}
		if a.portraitPrevMax {
			a.win.Maximize()
		}
	}
	a.redraw()
}

// dockPortraitSide snaps the active portrait window to the left or right edge
// of its current display while keeping its current dimensions.
func (a *app) dockPortraitSide(leftSide bool) {
	if !a.portrait || a.win == nil {
		return
	}
	b := a.win.Bounds()
	work := workAreaFor(b)
	if work.Width <= 0 || work.Height <= 0 {
		return
	}
	margin := portraitMarginFor(work)
	x := work.X + work.Width - b.Width - margin
	if leftSide {
		x = work.X + margin
	}
	r := clampRectToWork(mygo.Rectangle{X: x, Y: b.Y, Width: b.Width, Height: b.Height}, work)
	a.portraitBounds = r
	a.portraitSavedWork = work
	a.win.SetBounds(r)
}

// resetPortraitSize resizes the active portrait window back to the current
// display's adaptive 9:16 default size, staying on whichever side it is closer to.
func (a *app) resetPortraitSize() {
	if !a.portrait || a.win == nil {
		return
	}
	b := a.win.Bounds()
	cb := a.win.ContentBounds()
	work := workAreaFor(b)
	frameW := max(0, b.Width-cb.Width)
	frameH := max(0, b.Height-cb.Height)
	leftSide := work.Width > 0 && b.X+b.Width/2 < work.X+work.Width/2
	r := portraitDefaultRect(work, frameW, frameH, a.fitZoom(), leftSide)
	a.portraitBounds = r
	a.portraitSavedWork = work
	a.win.SetBounds(r)
}

// closePortraitOverlays closes any floating drawer/sheet opened on top of the
// portrait player and reports whether one was closed.
func (a *app) closePortraitOverlays() bool {
	if a.sheet != nil || a.notes != nil || a.dms != nil {
		a.sheet, a.notes, a.dms = nil, nil, nil
		return true
	}
	if a.hg != nil && a.hg.player != nil && a.hg.player.drawerOpen {
		a.hg.player.drawerOpen = false
		return true
	}
	if a.bili != nil && a.bili.player != nil && a.bili.player.drawerOpen {
		a.bili.player.drawerOpen = false
		return true
	}
	if a.bili != nil && a.bili.live != nil && a.bili.live.drawerOpen {
		a.bili.live.drawerOpen = false
		return true
	}
	return false
}

// clampedDrawerW keeps side panels inside narrow portrait windows.
func clampedDrawerW(winW, want float32) float32 {
	if winW > 0 && winW < want+24 {
		return max(220, winW-16)
	}
	return want
}

// portraitButton renders the player bar button that toggles 小竖屏模式.
func (a *app) portraitButton(c *ui.Context, key string, accent ui.Color) ui.Element {
	label := onOff(a.portrait, "退出小竖屏", "小竖屏")
	tip := label
	if k := a.bound(actPortrait).name; k != "" {
		tip += " (" + k + ")"
	}
	b := iconButton(c.Key(key), iconPortrait, 16, onOff(a.portrait, accent, white), label)
	b.Tooltip(tl(tip))
	return b
}

// portraitPinButton renders a compact always-on-top toggle over the video stage
// (with right-click transparency steps), used in 小竖屏模式's top hover HUD.
func (a *app) portraitPinButton(c *ui.Context, key string, accent ui.Color) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, accent, white)
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), accent.Alpha(0.28), accent.Alpha(0.18))
	} else if b.Hovered() {
		bg = ui.RGBA(255, 255, 255, 0.18)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	a.contextMenu(b, func(m *ui.Menu) {
		for _, v := range seeThroughSteps {
			if m.Item(tl(seeThroughLabel(v))).Radio(a.seeThrough == v).Chosen() {
				a.pinSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 15) }).Tooltip(tl(a.pinTip(label)))
}

// portraitTopOverlay draws a compact draggable hover bar along the top of the
// Douyin stage while in 小竖屏模式, giving one-click restore and pin controls
// clear of OS window buttons.
func (a *app) portraitTopOverlay(c *ui.Context, key, title, badge string, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	padL, padR := a.windowButtonsInset(c, 10)
	row := ui.Row(c.Key(key)).Absolute().Top(0).Left(0).Right(0).Padding(10, padR, 22, padL).Gap(6).
		AlignItems(ui.Center).Opacity(alpha).
		Gradient(ui.RGBA(0, 0, 0, 0.62), ui.RGBA(0, 0, 0, 0), 180)
	if !active {
		row.PassThrough()
	} else if !a.fullScreen() {
		row.DragWindow()
	}
	hovered := false
	row.Children(func() {
		back := iconButton(c.Key(key+"-back"), iconBack, 17, white, "退出小竖屏")
		back.Tooltip(tl("退出小竖屏 (Esc)"))
		if back.Hovered() {
			hovered = true
		}
		if back.Clicked() {
			a.exitPortrait()
		}
		if badge != "" {
			ui.Row(c).Height(20).PaddingX(7).Radius(10).AlignItems(ui.Center).Background(pal.accent).Children(func() {
				ui.Text(c, tl(badge)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
			})
		}
		if title != "" {
			ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		} else {
			ui.Box(c).Grow(1)
		}
		pin := a.portraitPinButton(c, key+"-pin", pal.accent)
		if pin.Hovered() {
			hovered = true
		}
		if pin.Clicked() {
			a.toggleAlwaysOnTop()
		}
	})
	return hovered
}

// addPortraitContextItems appends 小竖屏模式 toggle and side-docking shortcuts
// to a player stage right-click menu.
func (a *app) addPortraitContextItems(m *ui.Menu) {
	if m.Item(tl(onOff(a.portrait, "退出小竖屏", "小竖屏模式"))).Chosen() {
		a.togglePortrait()
	}
	if a.portrait {
		if m.Item(tl("贴靠屏幕左侧")).Chosen() {
			a.dockPortraitSide(true)
		}
		if m.Item(tl("贴靠屏幕右侧")).Chosen() {
			a.dockPortraitSide(false)
		}
		if m.Item(tl("恢复推荐大小")).Chosen() {
			a.resetPortraitSize()
		}
	}
}
