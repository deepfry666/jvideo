package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/netease"
)

// 网易云音乐's 桌面歌词 (#292): the line being sung over the desktop, in a
// transparent window above the others. It is dragged by itself, stays where it
// was left, and locked lets every click through; the button in the player bar
// unlocks it again. Whatever hides the app hides it too (syncDeskLyric).

func init() {
	for zh, en := range map[string]string{
		"桌面歌词":   "Desktop lyrics",
		"打开桌面歌词": "Show desktop lyrics",
		"关闭桌面歌词": "Hide desktop lyrics",
		"解锁桌面歌词": "Unlock desktop lyrics",
		"锁定桌面歌词": "Lock desktop lyrics",
		"缩小歌词":   "Smaller lyrics",
		"放大歌词":   "Larger lyrics",
		"桌":      "D",
		"桌面歌词已锁定，鼠标可以点到后面的窗口。要解锁，点播放栏里的「桌」": "Desktop lyrics locked: clicks go to what is behind. To unlock, press D in the player bar",
		"桌面歌词已解锁，可以拖动": "Desktop lyrics unlocked. Drag to move",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

const (
	deskLyricWidth   = 900
	deskLyricMin     = 20
	deskLyricMax     = 48
	deskLyricDefault = 30
	deskLyricStep    = 4
	deskLyricBarH    = 32
	deskLyricTick    = 100 * time.Millisecond
)

// deskLyricWindow is the window as a test has it too.
type deskLyricWindow interface {
	ShowInactive()
	Hide()
	Destroy()
	Invalidate()
	SetSize(width, height int)
	SetIgnoreMouseEvents(bool)
}

type deskLyric struct {
	win    deskLyricWindow
	locked bool
	hidden bool
}

// deskLyricSize is the size of its text, as last set.
func (a *app) deskLyricSize() float32 {
	if a.neteaseDeskLyricSize < deskLyricMin || a.neteaseDeskLyricSize > deskLyricMax {
		return deskLyricDefault
	}
	return a.neteaseDeskLyricSize
}

// deskLyricHeight fits the buttons over a line and a smaller one under it.
func deskLyricHeight(size float32) int { return deskLyricBarH + int(size*2.8) + 16 }

// pressDeskLyric is the player bar's button: it opens the lyrics, unlocks
// them where they are locked, and closes them otherwise.
func (a *app) pressDeskLyric() {
	switch {
	case a.deskLyric.win == nil:
		a.openDeskLyric()
	case a.deskLyric.locked:
		a.lockDeskLyric(false)
	default:
		a.closeDeskLyric()
	}
}

func (a *app) deskLyricLabel() string {
	switch {
	case a.deskLyric.win == nil:
		return "打开桌面歌词"
	case a.deskLyric.locked:
		return "解锁桌面歌词"
	}
	return "关闭桌面歌词"
}

func (a *app) openDeskLyric() {
	open := a.newDeskLyricWindow
	if open == nil {
		if a.win == nil {
			return
		}
		open = a.makeDeskLyricWindow
	}
	a.deskLyric = deskLyric{win: open(deskLyricWidth, deskLyricHeight(a.deskLyricSize()))}
	a.redraw()
}

func (a *app) makeDeskLyricWindow(width, height int) deskLyricWindow {
	opts := mygo.WindowOptions{
		Title:           tl("桌面歌词"),
		Width:           width,
		Height:          height,
		StateKey:        "netease-desktop-lyric",
		Panel:           runtime.GOOS == "windows", // only the main window belongs in Alt+Tab
		Frameless:       true,
		Transparent:     true,
		DisableShadow:   true,
		DisableResize:   true,
		AlwaysOnTop:     true,
		BackgroundColor: "transparent",
		Content:         ui.View(a.deskLyricView),
	}
	if work := workAreaFor(a.win.Bounds()); work.Width > 0 && work.Height > 0 {
		opts.Position = &mygo.Point{X: work.X + (work.Width-width)/2, Y: work.Y + work.Height - height - 28}
	}
	w := mygo.NewWindow(opts)
	w.OnClosed(func() {
		if a.deskLyric.win == deskLyricWindow(w) {
			a.deskLyric = deskLyric{}
			a.redraw()
		}
	})
	return w
}

func (a *app) closeDeskLyric() {
	w := a.deskLyric.win
	if w == nil {
		return
	}
	a.deskLyric = deskLyric{}
	w.Destroy()
	a.redraw()
}

func (a *app) lockDeskLyric(on bool) {
	if a.deskLyric.win == nil {
		return
	}
	a.deskLyric.locked = on
	a.deskLyric.win.SetIgnoreMouseEvents(on)
	a.deskLyric.win.Invalidate()
	a.toast = onOff(on, "桌面歌词已锁定，鼠标可以点到后面的窗口。要解锁，点播放栏里的「桌」", "桌面歌词已解锁，可以拖动")
	a.redraw()
}

func (a *app) sizeDeskLyric(d float32) {
	a.neteaseDeskLyricSize = max(deskLyricMin, min(deskLyricMax, a.deskLyricSize()+d))
	if w := a.deskLyric.win; w != nil {
		w.SetSize(deskLyricWidth, deskLyricHeight(a.neteaseDeskLyricSize))
		w.Invalidate()
	}
	a.saveSettings()
}

// syncDeskLyric hides the lyrics with the app (老板键, 隐身, 托盘休眠) and shows
// them again with it, never taking the keyboard.
func (a *app) syncDeskLyric() {
	w := a.deskLyric.win
	if w == nil {
		return
	}
	hide := a.quitting || a.bossHidden || a.stealth.hid != nil || a.stealth.hidMain || a.inTray && a.trayHibernated
	if hide != a.deskLyric.hidden {
		a.deskLyric.hidden = hide
		if hide {
			w.Hide()
			return
		}
		w.ShowInactive()
	}
	w.Invalidate()
}

// deskLyricLines is the line being sung and, under it, its translation or the
// line that comes next.
func (a *app) deskLyricLines() (line, under string) {
	if !a.neteaseHasTrack() {
		return modeTitle(modeNetease), ""
	}
	p := a.netease.player
	title, artist := p.current.Name, p.current.ArtistText()
	if p.lyricsSongID != p.current.ID || len(p.lyrics) == 0 {
		return title, artist
	}
	i := netease.ActiveLyricIndex(p.lyrics, a.neteasePosition())
	if i < 0 {
		return title, p.lyrics[0].Text
	}
	if !a.neteaseShowTransOff && p.lyrics[i].Trans != "" {
		return p.lyrics[i].Text, p.lyrics[i].Trans
	}
	if i+1 < len(p.lyrics) {
		under = p.lyrics[i+1].Text
	}
	return p.lyrics[i].Text, under
}

func (a *app) deskLyricView(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	playing := a.neteasePlaying()
	if playing && !a.deskLyric.hidden {
		c.After(deskLyricTick)
	}
	size, locked := a.deskLyricSize(), a.deskLyric.locked
	line, under := a.deskLyricLines()
	root := ui.Column(c.Key("desk-lyric")).Fill().Padding(4, 16, 8, 16).Gap(2).Radius(14).AlignItems(ui.Center)
	over := !locked && root.Hovered()
	if over {
		root.Background(ui.RGBA(16, 18, 26, 0.76))
	}
	if !locked {
		root.DragWindow()
	}
	root.Children(func() {
		// Its room is kept as the buttons go, so the words do not jump.
		ui.Row(c.Key("bar")).Height(deskLyricBarH).Gap(6).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			if !over {
				return
			}
			button := func(key string, icon *ui.SVG, label string) bool {
				return iconButton(c.Key(key), icon, 14, white, label).Clicked()
			}
			if button("prev", iconPrevTrack, "上一首") {
				a.neteaseStepTrack(-1)
			}
			if button("play", onOff(playing, iconPause, iconPlay), onOff(playing, "暂停", "播放")) {
				a.neteaseTogglePlay()
			}
			if button("next", iconNextTrack, "下一首") {
				a.neteaseStepTrack(1)
			}
			if button("smaller", iconMinus, "缩小歌词") {
				a.sizeDeskLyric(-deskLyricStep)
			}
			if button("larger", iconPlus, "放大歌词") {
				a.sizeDeskLyric(deskLyricStep)
			}
			if button("lock", iconLock, "锁定桌面歌词") {
				a.lockDeskLyric(true)
			}
			if button("close", iconClose, "关闭桌面歌词") {
				a.closeDeskLyric()
			}
		})
		// An outline keeps the words readable over any desktop.
		words := func(key, text string, size float32, color ui.Color) {
			rawText(c, text).Key(key).FontSize(size).FontWeight(700).TextColor(color).SingleLine().
				TextStroke(max(1.4, size*0.07), ui.RGBA(12, 14, 20, 0.9)).MaxWidth(deskLyricWidth - 32)
		}
		words("line", line, size, ui.Hex("#ff7a7a"))
		if under != "" {
			words("under", under, size*0.62, ui.Hex("#f4f6fb"))
		}
	})
}
