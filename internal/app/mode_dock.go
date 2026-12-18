package app

import (
	"cmp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// modeLayout is the order the modes are listed in and the ones the lists
// leave out (#197), which the brand menu, the edge dock and 循环切换模式 go
// by alike. Its zero value lists every mode, in appMode's order.
type modeLayout struct {
	rank   [modeCount]int8 // where each mode is listed; ties keep appMode's order
	hidden [modeCount]bool
}

// ordered is every mode in the order the lists have them.
func (l modeLayout) ordered() []appMode {
	ms := make([]appMode, modeCount)
	for i := range ms {
		ms[i] = appMode(i)
	}
	slices.SortStableFunc(ms, func(x, y appMode) int { return cmp.Compare(l.rank[x], l.rank[y]) })
	return ms
}

// shown is the modes the lists show, in their order.
func (l modeLayout) shown() []appMode {
	return slices.DeleteFunc(l.ordered(), func(m appMode) bool { return l.hidden[m] })
}

// move swaps m with the mode d places from it, if there is one.
func (l *modeLayout) move(m appMode, d int) {
	ms := l.ordered()
	i := slices.Index(ms, m)
	if j := i + d; j >= 0 && j < len(ms) {
		ms[i], ms[j] = ms[j], ms[i]
	}
	for r, m := range ms {
		l.rank[m] = int8(r)
	}
}

// hide leaves m out of the lists, or puts it back; the last mode shown
// stays, so that the lists always offer one.
func (l *modeLayout) hide(m appMode, hidden bool) {
	if hidden && !l.hidden[m] && len(l.shown()) == 1 {
		return
	}
	l.hidden[m] = hidden
}

// names is l as the settings keep it, by appMode.String: nil for the
// order and the hidden of the zero layout.
func (l modeLayout) names() (order, hidden []string) {
	ms := l.ordered()
	for i, m := range ms {
		if m != appMode(i) {
			order = make([]string, len(ms))
			for i, m := range ms {
				order[i] = m.String()
			}
			break
		}
	}
	for _, m := range ms {
		if l.hidden[m] {
			hidden = append(hidden, m.String())
		}
	}
	return order, hidden
}

// parseModeLayout reads a layout as names writes it. Modes it does not
// list come after those it does, as one added in an update; a name it
// does not know is left out; and with every mode hidden, the first shows.
func parseModeLayout(order, hidden []string) modeLayout {
	byName := func(s string) (appMode, bool) {
		for i := range modeCount {
			if appMode(i).String() == s {
				return appMode(i), true
			}
		}
		return 0, false
	}
	var ms []appMode
	listed := [modeCount]bool{}
	for _, s := range order {
		if m, ok := byName(s); ok && !listed[m] {
			listed[m] = true
			ms = append(ms, m)
		}
	}
	for i := range modeCount {
		if !listed[i] {
			ms = append(ms, appMode(i))
		}
	}
	var l modeLayout
	for r, m := range ms {
		l.rank[m] = int8(r)
	}
	for _, s := range hidden {
		if m, ok := byName(s); ok {
			l.hidden[m] = true
		}
	}
	if len(l.shown()) == 0 {
		l.hidden[l.ordered()[0]] = false
	}
	return l
}

// visibleModes returns the modes shown in the brand menu, edge dock, and mode
// cycling: the user's ordered, non-hidden modes intersected with enabled modules.
// If every enabled module was hidden, falls back to the enabled modules in order.
func (a *app) visibleModes() []appMode {
	var out []appMode
	for _, m := range a.modes.shown() {
		if a.isModeEnabled(m) {
			out = append(out, m)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, m := range a.modes.ordered() {
		if a.isModeEnabled(m) {
			out = append(out, m)
		}
	}
	return out
}

// cycleMode switches to the mode after this one in visibleModes (#194),
// wrapping round through all enabled & shown modes (including NetEase Music).
func (a *app) cycleMode() {
	ms := a.visibleModes()
	if len(ms) == 0 {
		return
	}
	i := slices.Index(ms, a.mode)
	for n := 1; n <= len(ms); n++ {
		next := ms[(i+n)%len(ms)]
		if next == a.mode {
			continue
		}
		if a.switchMode(next); a.mode == next {
			return
		}
	}
}

func modeLogo(m appMode) *ui.Bitmap {
	switch m {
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

// modeAbout is what the mode settings and edge dock say for each mode.
var modeAbout = [modeCount]struct{ short, sub string }{
	modeDouyin:  {"抖音", "刷抖音 · 直播 · 精选"},
	modeHongguo: {"红果", "免费短剧 · 漫剧 · 榜单"},
	modeBili:    {"B站", "B站首页 · 热门 · 弹幕"},
	modeNetease: {"网易云", "发现歌单 · 排行榜 · 滚动歌词"},
	modeFanqie:  {"番茄", "番茄小说 · 书架 · 阅读"},
	modeWeread:  {"微信读书", "书架 · 榜单 · 进度同步"},
}

// modeDock slides out after dockDwell at the window's left edge and
// retracts after dockLinger away from it.
type modeDock struct {
	edgeAt time.Time // when the pointer came to the edge; zero away from it
	awayAt time.Time // when the pointer left the dock out; zero near it
	open   bool
}

const (
	dockEdge   = 6  // how near the left edge the pointer brings the dock out
	dockReach  = 96 // how near it the pointer keeps the dock out: its width and a margin
	dockDwell  = 150 * time.Millisecond
	dockLinger = 400 * time.Millisecond
)

var dockMotion = ui.ElementTransition{
	Duration: 160 * time.Millisecond,
	Ease:     smoothstep,
	Enter:    &ui.Motion{X: -12},
	Exit:     &ui.Motion{X: -12},
}

// edgeDock brings the dock out, or puts it away, by where the pointer is
// in the window (px, over), and draws it while it is out. offered is false
// where it has no place: no player showing, or a dialog or menu over it.
func (a *app) edgeDock(c *ui.Context, px float32, over, offered bool) {
	d := &a.edge
	if !offered || a.dockOff {
		*d = modeDock{}
		return
	}
	now := c.Now()
	wait := func(since *time.Time, dur time.Duration) bool {
		if since.IsZero() {
			*since = now
		}
		left := dur - now.Sub(*since)
		if left > 0 {
			c.After(left)
		}
		return left > 0
	}
	switch {
	case !d.open && over && px <= dockEdge:
		if !wait(&d.edgeAt, dockDwell) {
			*d = modeDock{open: true}
		}
	case !d.open:
		d.edgeAt = time.Time{}
	case over && px <= dockReach:
		d.awayAt = time.Time{}
	case !wait(&d.awayAt, dockLinger):
		*d = modeDock{}
	}
	_, h := c.Size()
	ui.Column(c.Key("mode-dock-rail")).Absolute().Top(0).Bottom(0).Left(8).Justify(ui.Center).ZIndex(65).
		HitTest(func(float32, float32, ui.Rect) bool { return false }).Children(func() {
		if !d.open {
			return
		}
		ui.Scroll(c.Key("mode-dock")).MaxHeight(h-16).Padding(6).Gap(4).Radius(14).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow).
			Transition(dockMotion).Label(tl("切换模式")).Children(func() {
			for _, m := range a.visibleModes() {
				a.dockItem(c, m)
			}
		})
	})
}

// dockItem is m in the edge dock: its logo and short name, a click from
// switching to it as the brand menu does.
func (a *app) dockItem(c *ui.Context, m appMode) {
	active := m == a.mode
	name, about := modeAbout[m].short, modeAbout[m].sub
	b := ui.ButtonBase(c.Key("dock:" + m.String())).Column().Width(60).PaddingY(7).Gap(4).Radius(10).
		AlignItems(ui.Center).Label(tl("切换到 " + modeTitle(m))).Tooltip(tl(modeTitle(m) + " · " + about)).Drag(modeDrag{mode: m})
	switch {
	case b.Hovered():
		b.Background(pal.hover)
	case active:
		b.Background(pal.press)
	}
	b.Children(func() {
		ui.Image(c, modeLogo(m)).Size(26, 26)
		ui.Text(c, tl(name)).FontSize(11).FontWeight(onOff(active, 600, 400)).TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
	})
	if b.Clicked() {
		a.edge = modeDock{}
		a.switchMode(m)
	}
	if b.Dragging() { // the dock goes, for the drop targets under it
		a.edge = modeDock{}
	}
}

// modeSettings renders 频道顺序与显示 and 启动与快捷切换 inside 设置 → 频道与账号 (#197).
func (a *app) modeSettings(c *ui.Context, group func(string, func()), row func(string, string, func())) {
	group("频道顺序与显示", func() {
		ms := a.modes.ordered()
		lastShown := len(a.modes.shown()) == 1
		moveBtn := func(key string, icon *ui.SVG, label string, disabled bool) bool {
			b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().FocusRing(false).
				Disabled(disabled).Label(tl(label)).Border(1, pal.hairline)
			if disabled {
				b.Opacity(0.32)
			} else if b.Hovered() || b.FocusVisible() {
				b.Background(pal.press)
			} else {
				b.Background(pal.pillBg)
			}
			b.Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(onOff(b.Hovered() && !disabled, pal.strong, pal.muted))
			})
			return !disabled && b.Clicked()
		}
		for i, m := range ms {
			row(modeTitle(m), modeAbout[m].sub, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if moveBtn("mode-up:"+m.String(), iconChevronUp, modeTitle(m)+" 上移", i == 0) {
						a.modes.move(m, -1)
					}
					if moveBtn("mode-down:"+m.String(), iconChevronDown, modeTitle(m)+" 下移", i == len(ms)-1) {
						a.modes.move(m, 1)
					}
					shown := !a.modes.hidden[m]
					sw := ui.Switch(c.Key("mode-shown:"+m.String()), &shown).Label(tl("显示 " + modeTitle(m))).Disabled(shown && lastShown)
					if sw.Changed() {
						a.modes.hide(m, !shown)
					}
				})
			})
		}
		if order, hidden := a.modes.names(); order != nil || hidden != nil {
			row("恢复默认", "顺序和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个", func() {
				if ui.Button(c.Key("modes-reset"), tl("恢复默认")).Clicked() {
					a.modes = modeLayout{}
				}
			})
		}
	})
	group("快捷切换", func() {
		row("左边缘呼出频道浮窗", "播放时把鼠标停在窗口最左边，弹出上面显示的模式，点一下直接切过去", func() {
			on := !a.dockOff
			if ui.Switch(c.Key("edgeDock"), &on).Label(tl("左边缘模式浮窗开关")).Changed() {
				a.dockOff = !on
			}
		})
	})
}
