package app

import (
	"fmt"
	"strings"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

var (
	iconRefresh = strokeIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`)
	iconTrend   = strokeIcon(`<path d="m21 7-7.5 7.5-4.5-4.5L3 16"/><path d="M16 7h5v5"/>`)
	iconSun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	iconMoon    = strokeIcon(`<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/>`)
)

const (
	dockLeft       = float32(16)
	dockCollapsedW = float32(58)
	dockExpandedW  = float32(124)
	dockRowH       = float32(42) // a dock entry, its name beside the icon
	dockStackedH   = float32(52) // a dock entry with its name under the icon (#151)
	// dockPadX is the dock's side padding, and dockStackedPadX with names under
	// the icons: four characters at size 11 (本地收藏) are 44 wide (#318).
	dockPadX, dockStackedPadX = float32(7), float32(4)
	// contentLeft is where a page's content starts, right of the dock at rest;
	// the dock, opened, goes over it.
	contentLeft = dockLeft + dockCollapsedW + 14
	// dockAwayLeft is where it starts while the dock is away (pageLeft), and
	// dockEdgeW the strip along the window's left edge that brings it back.
	dockAwayLeft = float32(16)
	dockEdgeW    = float32(10)
)

type dockAwayMode string

const (
	dockAwayOff     = ""
	dockAwayPlaying = "playing"
	dockAwayAlways  = "always"
)

func normalizeDockAwayMode(mode string, legacyBool bool) string {
	switch mode {
	case dockAwayAlways, dockAwayPlaying:
		return mode
	case "":
		if legacyBool {
			return dockAwayPlaying
		}
	}
	return dockAwayOff
}

func (a *app) dockAway() bool {
	if a.split.on && a.split.zoomed {
		return false
	}
	if a.fqHosted() {
		return false
	}
	if a.mode == modeFanqie && (a.fqBeside() || a.fq != nil && a.fq.top() != nil && a.fq.top().kind == fqPageReader) {
		return false
	}
	return a.dockAwayMode == dockAwayAlways || a.dockAwayMode == dockAwayPlaying && a.showsPlayer()
}

// leftEdgeOwner identifies which control owns pointer hover along the left edge.
type leftEdgeOwner uint8

const (
	leftEdgeNone leftEdgeOwner = iota
	leftEdgePageDock
	leftEdgeModeDock
)

// 网页全屏 and 全屏 keep the mode's own dock sliding out of the left edge, even
// with auto-hide off, the other modes listed under it (#548, #890).
func (a *app) pageDockAtEdge() bool {
	if a.theater && a.showsPlayer() {
		return !(a.split.on && a.split.zoomed)
	}
	if a.biliImmersiveStage(nil) {
		return false
	}
	return a.dockAway()
}

// leftEdge resolves the single owner of the window's left edge (#538, #548, #890).
func (a *app) leftEdge(modalOpen bool) leftEdgeOwner {
	if modalOpen || a.brandMenuOpen {
		return leftEdgeNone
	}
	if a.pageDockAtEdge() {
		return leftEdgePageDock
	}
	if (a.mode == modeFanqie || a.fqHosted()) && a.fq != nil && a.fq.top() != nil && a.fq.top().kind == fqPageReader && a.fq.reader.tocOpen {
		return leftEdgeNone
	}
	if a.dockOff {
		return leftEdgeNone
	}
	return leftEdgeModeDock
}

// pageLeft is where a page's content starts: right of the dock at rest, or
// near the window's edge while the dock is away.
func (a *app) pageLeft() float32 { return onOff(a.dockAway(), dockAwayLeft, contentLeft) }

// coverFade fades a cover in once loaded, rather than popping over its card.
var coverFade = ui.ElementTransition{Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}}

// chrome is what every page shares, over it: the dock down the left and the
// buttons at the top right (including the update pill when a release is found).
func (a *app) chrome(c *ui.Context, p *page) {
	_, h := a.roomSize(c)
	a.dock(c, h)
	a.topRight(c)
}

func (a *app) themeButton(c *ui.Context) {
	icon := onOff(pal.dark, iconSun, iconMoon)
	label := onOff(pal.dark, "切换浅色主题", "切换深色主题")
	b := iconButton(c.Key("theme"), icon, 16, pal.muted, label)
	origin := func() ui.Point {
		if r := b.Bounds(); r.W > 0 && r.H > 0 {
			return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		}
		return ui.Point{}
	}
	a.contextMenu(b, func(m *ui.Menu) {
		for _, tc := range themeChoices {
			if m.Item(tl(tc.label)).Radio(a.theme == tc.key).Chosen() {
				a.setThemeAt(c, tc.key, origin())
			}
		}
	})
	b.Tooltip(tl(label + "，右键可选跟随系统"))
	if b.Clicked() {
		a.toggleThemeAt(c, origin())
	}
}

// topDownloadsButton opens 下载列表 from the top bar (#479), with a dot while
// one runs, in the modes whose sidebar has no entry of its own for it: 抖音's
// dock and 红果's sidebar already carry one with a count.
func (a *app) topDownloadsButton(c *ui.Context) {
	switch a.mode {
	case modeBili, modeNetease, modeFanqie, modeWeread:
	default:
		return
	}
	ui.Box(c.Key("top-dl-wrap")).Children(func() {
		active := a.hasActiveDownloads()
		if iconButton(c.Key("top-downloads"), iconDownload, 16, onOff(active, pal.accent, pal.muted), "下载列表").Clicked() {
			a.dl.open = true
		}
		if active {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).
				Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) pinButton(c *ui.Context) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, pal.accent, pal.muted)
	b := ui.ButtonBase(c.Key("pin")).Size(32, 32).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))
	} else if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	a.contextMenu(b, func(m *ui.Menu) { // 透明度 at a click, the keys' steps (#15)
		for _, v := range seeThroughSteps {
			if m.Item(tl(seeThroughLabel(v))).Radio(a.seeThrough == v).Chosen() {
				a.pinSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 16) }).Tooltip(tl(a.pinTip(label)))
}

// accountCardW is the card's width, and accountCardPad its own padding: the
// covers inside it are sized from the two, so that three of them close the
// row exactly.
const (
	accountCardW   = 296
	accountCardPad = 12
)

// accountCard is the card that fades in under the account's picture in the
// top bar, as Douyin's own does: who is signed in, their signature and
// counts, what they keep, and the way out. It fades in as the pointer comes
// over the picture and back out as it leaves the card, with a moment's
// grace to cross the gap between the two.
func (a *app) accountCard(c *ui.Context, anchor ui.Element) {
	// The pointer's place, read from the picture, whose box is always there.
	// The card counts as the picture's own: the pointer crosses into it from
	// the picture, and the gap between the two is bridged by nearby's pad.
	hover := anchor.Hovered()
	if bb := anchor.Bounds(); bb.W > 0 {
		if px, py, _ := anchor.PointerPosition(); a.accountRect.W > 0 {
			hover = hover || nearby(a.accountRect, bb.X+px, bb.Y+py, 8)
		}
	}
	if !hover {
		a.accountMute = false // left it: over the picture again opens it
	}
	hover = hover && !a.accountMute
	if hover {
		a.refreshMe() // its counts as they are now, at most once in accountCooldown
		a.warmLikes()
	}

	// Leaving it is not closing it at once: a pointer on its way somewhere
	// else crosses the gap first, which the fade's own delay covers, and is
	// back before it starts. A press inside closes it straight away.
	fade := ui.Animation{Duration: 180 * time.Millisecond, Ease: func(x float32) float32 { return x * x * (3 - 2*x) }}
	if !hover && !a.accountMute {
		fade.Delay = 200 * time.Millisecond
	}
	target := float32(0)
	if hover {
		target = 1
	}
	card := ui.Column(c.Key("account-card")).Absolute().Top(42).Right(0).Width(accountCardW).Padding(accountCardPad).Gap(9).Radius(14).
		Clip().Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 44, -10, pal.cardShadow).ZIndex(80)
	o := card.AnimateTo("card-fade", target, fade)
	if !hover && o <= 0.01 { // gone: no box left to cross into, no clicks taken
		a.accountRect = ui.Rect{}
		card.Opacity(0).HitTest(func(float32, float32, ui.Rect) bool { return false })
		return
	}
	card.Opacity(o).Translate(0, (1-o)*8)
	if r := card.Bounds(); r.W > 0 {
		a.accountRect = r
	}
	card.Children(func() {
		a.accountCardBody(c)
	})
}

// closeAccountCard shuts the card under the picture, and keeps it shut until
// the pointer has left the picture again: a press inside it goes where it
// says rather than leaving the card over the page it opened.
func (a *app) closeAccountCard() {
	a.accountMute = true
}

// nearby reports whether x, y is within pad of r.
func nearby(r ui.Rect, x, y, pad float32) bool {
	return x >= r.X-pad && x < r.X+r.W+pad && y >= r.Y-pad && y < r.Y+r.H+pad
}

// accountCardBody is the card's content: the account, its 喜欢 in covers,
// the lists it keeps, and 退出登录.
func (a *app) accountCardBody(c *ui.Context) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		a.avatar(c, pal, a.me.Avatar, a.me.Name, 44)
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(a.me.Name)).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				a.accountCounts(c, a.me, true, 11, 12)
			})
		})
	})
	if sig := strings.Join(strings.Fields(a.me.Signature), " "); sig != "" {
		ui.Text(c, tl(sig)).FontSize(11.5).TextColor(pal.faint).MaxLines(2)
	}
	var ids []string
	if h := a.me.Handle; h != "" {
		ids = append(ids, "抖音号 "+h)
	}
	if a.me.Place != "" {
		ids = append(ids, "IP属地 "+a.me.Place)
	}
	if len(ids) > 0 {
		ui.Text(c, tl(strings.Join(ids, "   "))).FontSize(10.5).TextColor(pal.faint).SingleLine()
	}

	// 我的喜欢, in its first covers, as Douyin's card has it.
	if p := a.mine["喜欢"]; p != nil {
		a.accountLikeBlock(c, p)
	}
	a.accountRow(c, "收藏", "我的收藏", iconStar, count(a.me.Saves))
	a.accountRow(c, "观看历史", "观看历史", iconHistory, "30天内")
	a.accountRow(c, "稍后再看", "稍后再看", iconLater, "")
	a.accountRow(c, "作品", "我的作品", iconGrid, count(a.me.Works))
	a.accountSwitcher(c)

	ui.Box(c).Height(1).Background(pal.hairline).Margin(2, 0, 2, 0)
	lb := ui.ButtonBase(c.Key("acc:out")).Row().Height(32).PaddingX(8).Gap(8).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("退出登录")).Cursor(ui.CursorPointer)
	if lb.Hovered() {
		lb.Background(pal.hover)
	}
	lb.Children(func() {
		ui.Icon(c, iconLogout).Size(15, 15).TextColor(pal.faint)
		ui.Text(c, tl("退出登录")).FontSize(13).TextColor(pal.muted).Grow(1)
	})
	if lb.Clicked() {
		a.closeAccountCard()
		a.logout()
	}
}

// relationTab is a list of the 关注 / 粉丝 dialog, in its order.
type relationTab int

const (
	relFollowing relationTab = iota
	relFollowers
)

var relationNames = [...]string{relFollowing: "关注", relFollowers: "粉丝"}

// relationList is one tab's accounts, a page at a time as it scrolls to its end.
type relationList struct {
	next          dy.Pager[dy.User]
	users         []dy.User
	loading, done bool
	err           string
	list          ui.ListState
}

// relationDialog lists the accounts the signed-in one follows and those
// following it, as the web's does from the counts, on the platform it was
// opened for.
type relationDialog struct {
	open  bool
	tab   relationTab
	lists [len(relationNames)]*relationList
}

// openRelations opens the 关注 / 粉丝 dialog at tab, over the account card,
// which it closes.
func (a *app) openRelations(tab relationTab) {
	if a.c == nil || a.me.ID == "" {
		return
	}
	following, followers := a.c.Following(a.me.ID), a.c.Followers(a.me.ID)
	a.closeAccountCard()
	a.relations = relationDialog{open: true, tab: tab,
		lists: [...]*relationList{relFollowing: {next: following}, relFollowers: {next: followers}}}
}

// moreRelations loads l's next page, unless one is on its way or there is none.
func (a *app) moreRelations(l *relationList) {
	if l.loading || l.done {
		return
	}
	l.loading, l.err = true, ""
	next := l.next
	go func() {
		us, err := next()
		a.post(func() {
			l.loading = false
			switch {
			case err != nil:
				l.err = "没载入：" + err.Error()
			case len(us) == 0:
				l.done = true
			default:
				l.users = append(l.users, us...)
			}
		})
	}()
}

// relationsDialog is the 关注 / 粉丝 dialog: a tab for each list, each
// account in it a press away from its videos, with its follow button.
func (a *app) relationsDialog(c *ui.Context) {
	d := &a.relations
	if !d.open {
		return
	}
	ui.DialogBase(c.Key("relations"), &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(400).Height(560).Padding(14, 0, 0, 0).Gap(4).Radius(14).Background(pal.raised).Label(tl("关注和粉丝"))
		ui.Row(c).Height(40).PaddingX(22).Gap(26).AlignItems(ui.Center).Children(func() {
			for tab, name := range relationNames {
				tab := relationTab(tab)
				on := tab == d.tab
				b := ui.ButtonBase(c.Key("rel-tab:" + name)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(name + "列表"))
				b.Children(func() {
					color := onOff(on || b.Hovered(), pal.strong, pal.muted)
					ui.Text(c, tl(name)).FontSize(15).FontWeight(onOff(on, 700, 500)).TextColor(color).SingleLine()
					bar := ui.Box(c).Width(16).Height(3).Radius(2)
					if on {
						bar.Background(pal.accent)
					}
				})
				if b.Clicked() {
					d.tab = tab
				}
			}
			ui.Box(c).Grow(1)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭关注和粉丝").Clicked() {
				d.open = false
			}
		})
		l := d.lists[d.tab]
		ui.List(c.Key("rel-list:"+relationNames[d.tab]), &l.list, len(l.users)+1, func(i int) {
			if i == len(l.users) {
				a.relationsFoot(c, l)
				return
			}
			u := l.users[i]
			fallback := u.FollowStatus
			if d.tab == relFollowing {
				fallback = max(fallback, 1) // followed, whatever the list says
			}
			ui.Row(c.Key("rel:"+u.ID)).Padding(6, 18, 6, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				b := ui.ButtonBase(c.Key("open")).Row().Gap(12).Padding(6, 8).Radius(10).Grow(1).Shrink(1).MinWidth(0).
					AlignItems(ui.Center).FocusRing(false).Label(tl(u.Name)).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					a.avatar(c, pal, u.Avatar, u.Name, 40)
					ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, tl(u.Name)).FontSize(14).FontWeight(600).TextColor(pal.text).SingleLine()
						if sig := strings.Join(strings.Fields(u.Signature), " "); sig != "" {
							ui.Text(c, tl(sig)).FontSize(12).TextColor(pal.faint).SingleLine()
						}
					})
				})
				if b.Clicked() {
					d.open = false
					a.openAuthor(a.cur(), u.Name, u.ID)
				}
				a.followPill(c, u.ID, u.UID, u.Name, fallback)
			})
		}).Grow(1)
	})
}

// relationsFoot ends a list of the 关注 / 粉丝 dialog: loading, why it did
// not load, or that there is no one. The list builds it only as it scrolls
// into view, which is when the next page loads; the pager knows without
// asking that there is none after the last.
func (a *app) relationsFoot(c *ui.Context, l *relationList) {
	if l.err == "" {
		a.moreRelations(l)
	}
	ui.Row(c.Key("foot")).Padding(12, 16, 16, 16).Justify(ui.Center).Children(func() {
		switch {
		case l.loading:
			ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
		case l.err != "":
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(l.err)).FontSize(12).TextColor(pal.faint)
				if ui.Button(c.Key("retry"), tl("重试")).Clicked() {
					a.moreRelations(l)
				}
			})
		case l.done && len(l.users) == 0:
			ui.Text(c, tl("还没有人")).FontSize(12).TextColor(pal.faint)
		}
	})
}

// warmLikes asks for 我的喜欢's first page as the account card opens, so its
// three covers are there before 主页-喜欢 has been entered. It asks only for a
// page that has nothing yet, nothing in flight and no error: a failed fetch
// would otherwise be retried every frame the card is open. Covers gone stale
// are asked for again.
func (a *app) warmLikes() {
	p := a.mine["喜欢"]
	if a.mineStale("喜欢") && !p.fetching {
		a.empty(p)
	}
	if p == nil || p.next == nil || len(p.list) > 0 || p.fetching || p.done || p.msg != "" {
		return
	}
	a.more(p)
}

// accountLikeBlock is 我的喜欢 in the card: its first covers, a press away
// from the list itself. The covers come from the page's first fetch, which
// accountCard asks for as the card opens (warmLikes), not only once 主页-喜欢
// has been entered.
func (a *app) accountLikeBlock(c *ui.Context, p *page) {
	b := ui.ButtonBase(c.Key("acc:喜欢")).Column().Gap(8).Padding(8).Radius(10).
		AlignItems(ui.Stretch).FocusRing(false).Label(tl("我的喜欢")).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHeartFill).Size(15, 15).TextColor(pal.accent)
			ui.Text(c, tl("我的喜欢")).FontSize(13).FontWeight(600).TextColor(pal.text).Grow(1)
			ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
		})
		if len(p.list) == 0 {
			return
		}
		ui.Row(c).Gap(6).Children(func() {
			// Widths by hand, so that the three of them close the row
			// exactly however the gaps are counted.
			w := float32(accountCardW-2*accountCardPad-2*8-2*6) / 3
			for i := 0; i < 3 && i < len(p.list); i++ {
				v := p.list[i].v
				cov := ui.Box(c).Width(w).AspectRatio(3.0 / 4).Radius(6).Clip().Background(pal.well)
				cov.Children(func() {
					if bmp := a.img.getSized(v.Cover, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				})
			}
		})
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine("喜欢")
	}
}

// accountRow is one of the card's lists: its mark, its name and its count,
// a press away from the list itself. A list the platform does not keep has
// no row.
func (a *app) accountRow(c *ui.Context, tab, label string, icon *ui.SVG, value string) {
	if a.mine[tab] == nil {
		return
	}
	b := ui.ButtonBase(c.Key("acc:" + tab)).Row().Height(32).PaddingX(8).Gap(9).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(pal.muted)
		ui.Text(c, tl(label)).FontSize(13).TextColor(pal.text).Grow(1)
		if value != "" {
			ui.Text(c, tl(value)).FontSize(12).TextColor(pal.faint)
		}
		ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine(tab)
	}
}

// windowTopControls renders the window-scoped controls (update pill, theme,
// always-on-top, settings). In a horizontal split they stay at the window's
// true top-right (inside the side pane's top bar, next to the OS caption
// buttons) instead of crowding the main pane.
func (a *app) windowTopControls(c *ui.Context, compact bool) {
	if !compact {
		a.updatePill(c)
	}
	a.themeButton(c)
	if a.pinButton(c).Clicked() {
		a.toggleAlwaysOnTop()
	}
	ui.Box(c.Key("settings-wrap")).Children(func() {
		if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
			a.settingsOpen = true
		}
		if a.upd.found != nil && (a.upd.dismissed || compact) && !a.upd.busy {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) topRight(c *ui.Context) {
	horizSplit := a.splitHorizontal()
	right := float32(18)
	if !horizSplit {
		right += windowTitleBarRight(c)
	} else {
		right = 14
	}
	row := ui.Row(c.Key("top-right")).Absolute().Top(11).Right(right).Gap(6).AlignItems(ui.Center).ZIndex(30)
	w, _ := a.roomSize(c)
	if b := row.Bounds(); b.W > 0 {
		measured(c, &a.topRightX, b.X)
	} else {
		measured(c, &a.topRightX, w-right)
	}
	nameW := onOff(w < 1100, float32(56), 100) // the search field's, in a narrow window
	row.Children(func() {
		if !horizSplit {
			a.updatePill(c)
			a.topDownloadsButton(c)
			a.themeButton(c)
			if a.pinButton(c).Clicked() {
				a.toggleAlwaysOnTop()
			}
		}
		if a.mode == modeHongguo && a.hg != nil && a.hg.showsGrid() {
			// Smaller cards, about twice the dramas to a screen (#199).
			if iconButton(c.Key("hg-dense"), iconGridDense, 16, onOff(a.hgDenseGrid, pal.strong, pal.muted), onOff(a.hgDenseGrid, "标准排列", "紧凑排列")).Clicked() {
				a.hgDenseGrid = !a.hgDenseGrid
			}
		}
		if a.isShortVideo() {
			switch {
			case a.signedIn || a.me.Name != "":
				mine := a.mine[a.mineTab]
				on := a.isMine(a.pages[0])
				b := ui.ButtonBase(c.Key("account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(mine != nil, "我的", a.me.Name))) // 我的 once it can open
				b.Background(onOff(on || b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, onOff(on, pal.tabActiveBd, pal.pillBorder)).Children(func() {
					a.avatar(c, pal, a.me.Avatar, a.me.Name, 22)
					ui.Text(c, tl(a.me.Name)).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
				})
				if b.Clicked() && mine != nil {
					a.closeAccountCard()
					a.showMine(a.mineTab)
				}
				// Until 我的 is known the card would have nothing to open.
				if a.mine != nil {
					a.accountCard(c, b)
				}
			case a.c != nil:
				b := ui.ButtonBase(c.Key("login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if b.Clicked() {
					a.openActiveLogin()
				}
			}
		} else if a.mode == modeHongguo && a.hg != nil {
			a.hgAccountCapsule(c, nameW)
		} else if a.mode == modeBili && a.bili != nil {
			b := a.bili
			if b.signedIn {
				btn := ui.ButtonBase(c.Key("bili-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(biliFirstNonEmpty(b.account.Name, "B站账号")))
				on := b.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || b.account.IsVIP(), pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.biliAvatar(c, b, b.account.Avatar, b.account.Name, 22)
					ui.Text(c, tl(biliFirstNonEmpty(b.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
				})
				if btn.Clicked() {
					b.accountOpen = !b.accountOpen
				}
			} else if b.svc != nil {
				btn := ui.ButtonBase(c.Key("bili-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.biliOpenLogin()
				}
			}
		} else if a.mode == modeNetease && a.netease != nil {
			a.neteaseAccountCapsule(c, nameW)
		} else if a.mode == modeFanqie && a.fq != nil {
			a.fqTopRight(c)
		} else if a.mode == modeWeread && a.wr != nil {
			a.wrAccountCapsule(c, nameW)
		}
		if !horizSplit {
			ui.Box(c.Key("settings-wrap")).Children(func() {
				if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
					a.settingsOpen = true
				}
				if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
					ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
						HitTest(func(float32, float32, ui.Rect) bool { return false })
				}
			})
		}
	})
}

// dockLook is how a dock's entries show their names: beside the icons as the
// pointer opens the dock, or always under them (设置 › 侧栏显示文字, #151),
// the dock then as narrow as at rest.
type dockLook struct {
	stacked    bool
	labelAlpha float32
	rowH       float32
}

type dockFrameMetrics struct {
	key    string
	top    float32
	bottom float32
	winH   float32
	atEdge bool
	shown  bool
}

type backToTopTarget struct {
	list   *ui.ListState
	scroll *ui.ScrollState
}

func (t backToTopTarget) scrolled() bool {
	switch {
	case t.list != nil:
		first, last := t.list.Visible()
		return last >= first && first > 0
	case t.scroll != nil:
		return t.scroll.Y > 180
	default:
		return false
	}
}

func (t backToTopTarget) scrollToTop() {
	switch {
	case t.list != nil:
		t.list.ScrollTo(0, ui.Start)
	case t.scroll != nil:
		t.scroll.ScrollTo(0, 0, ui.Smooth)
	}
}

func (a *app) beginDockBackToTop() {
	a.dockFrameRect = dockFrameMetrics{}
	a.backToTop = backToTopTarget{}
}

func (a *app) finishDockBackToTop(c *ui.Context) {
	if !a.dockBackToTopVisible {
		return
	}
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	if !shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = false
		c.Invalidate()
	}
}

// registerBackToTopList and registerBackToTopScroll name the page's grid,
// for 回到顶部 and the middle button's autoscroll.
func (a *app) registerBackToTopList(l *ui.ListState) {
	if l != nil {
		a.backToTop = backToTopTarget{list: l}
		a.scrollables.addList(l)
	}
}

func (a *app) registerBackToTopScroll(s *ui.ScrollState) {
	if s != nil {
		a.backToTop = backToTopTarget{scroll: s}
		a.scrollables.addScroll(s)
	}
}

const (
	dockMinTop        = float32(topBarHeight + 10)
	dockBottomClear   = float32(16)
	dockBackToTopSize = float32(44)
	dockBackToTopGap  = float32(10)
)

// dockFrame starts a mode's left dock of rows entries and divs dividers,
// centred down a window winH high, and tells its entries how to look.
// When the dock is taller than the safe vertical band in shorter windows,
// its height is capped and its container becomes vertically scrollable.
func (a *app) dockFrame(c *ui.Context, key string, winH float32, rows, divs int) (ui.Element, dockLook) {
	rowH := onOff(a.dockLabels, dockStackedH, dockRowH)
	look := dockLook{stacked: a.dockLabels, rowH: rowH}
	estH := float32(16) + float32(rows)*rowH + float32(divs)*5
	if children := rows + divs; children > 1 {
		estH += float32(children-1) * 5
	}
	bottomReserve := dockBottomClear
	if a.dockBackToTopKey == key && a.dockBackToTopVisible {
		bottomReserve += dockBackToTopGap + dockBackToTopSize
	}
	if a.edgeModesOffered() {
		bottomReserve += dockBackToTopGap + edgeModesH
	}
	maxH := max(rowH+16, winH-dockMinTop-bottomReserve)
	overflow := winH > 0 && estH > maxH
	dockH := estH
	if overflow {
		dockH = maxH
	}
	top := max(dockMinTop, (winH-dockH)/2)
	if winH > 0 {
		top = max(dockMinTop, min((winH-dockH)/2, winH-bottomReserve-dockH))
	}
	a.dockFrameRect = dockFrameMetrics{
		key:    key,
		top:    top,
		bottom: top + dockH,
		winH:   winH,
		atEdge: a.pageDockAtEdge(),
		shown:  winH > 0,
	}
	var dock ui.Element
	if overflow {
		dock = ui.Scroll(c.Key(key)).Height(dockH).ScrollbarInsets(14, 2, 14, 0)
	} else {
		dock = ui.Column(c.Key(key))
	}
	dock.Absolute().Left(dockLeft).Top(top).
		Padding(8, onOff(look.stacked, dockStackedPadX, dockPadX)).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	openW := onOff(uiEnglish.Load(), dockExpandedW+36, dockExpandedW) // room for New releases, Watch history
	if a.dockFrameRect.atEdge {
		// Away, it waits past the window's left edge: the pointer at that edge
		// brings it out over the page, until it leaves the dock.
		edge := ui.Box(c.Key(key + "-edge")).Absolute().Left(0).Top(topBarHeight).Bottom(0).ZIndex(34)
		modesHovered, drawModes := a.edgeModes(c, key, top+dockH, winH)
		out := edge.Hovered() || dock.Hovered() || modesHovered
		edge.Width(onOff(out, dockLeft+openW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dx := -(dockLeft + openW + 40) * (1 - shown)
		dock.Translate(dx, 0)
		away := !out && shown < 0.01
		if away && a.theater {
			// Put away over a video, the docks #890 brought to 全屏 take neither
			// focus nor the pointer, as 全屏 had no dock before (#285).
			dock.Invisible()
		}
		drawModes(dx, away, out, dock.Hovered())
	}
	if look.stacked {
		return dock.Width(dockCollapsedW), look
	}
	progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
	look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
	return dock.Width(dockCollapsedW + (openW-dockCollapsedW)*progress), look
}

// edgeModesH is 其他模式's height: one stacked dock entry and its frame.
const edgeModesH = dockStackedH + 16

// edgeModesOffered tells whether a dock at the left edge comes with 其他模式.
func (a *app) edgeModesOffered() bool {
	return a.pageDockAtEdge() && a.theater && a.showsPlayer() && !a.dockOff
}

// edgeModes is 其他模式, under a mode's dock come out of the left edge over
// a video in 网页全屏 or 全屏 (#890): resting on it lists the other modes
// beside it, so one edge gives the page's navigation and the switch to
// another mode without leaving the video first. 边缘浮窗 off leaves it out.
// hovered is whether the pointer is on the entry or its list; draw lays
// them out dx along with the dock, given whether the dock is put away, out,
// and under the pointer.
func (a *app) edgeModes(c *ui.Context, key string, dockBottom, winH float32) (hovered bool, draw func(dx float32, away, out, onDock bool)) {
	if !a.edgeModesOffered() {
		a.edgeModesOpen = false
		return false, func(float32, bool, bool, bool) {}
	}
	entryTop := max(dockMinTop, min(dockBottom+dockBackToTopGap, winH-dockBottomClear-edgeModesH))
	entry := ui.Column(c.Key(key+"-modes")).Absolute().Left(dockLeft).Top(entryTop).Width(dockCollapsedW).
		Padding(8, 3).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	modes := a.visibleModes()
	var list ui.Element
	listed, onList := a.edgeModesOpen, false
	if listed {
		listH := float32(len(modes))*38 + 10
		listTop := max(dockMinTop, min(entryTop+edgeModesH-listH, winH-dockBottomClear-listH))
		list = ui.Scroll(c.Key(key+"-mode-list")).Absolute().Left(dockLeft+dockCollapsedW+6).Top(listTop).
			MaxHeight(winH-listTop-dockBottomClear).Padding(5).Gap(4).Radius(14).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow).
			ZIndex(66).Transition(dockMotion).Label(tl("切换到其他模式"))
		onList = list.Hovered()
	}
	onEntry := entry.Hovered()
	return onEntry || onList, func(dx float32, away, out, onDock bool) {
		was := a.edgeModesOpen
		switch {
		case !out || onDock: // put away, or back on the page's navigation
			a.edgeModesOpen = false
		case onEntry:
			a.edgeModesOpen = true
		}
		if a.edgeModesOpen != was {
			c.Invalidate() // the list comes or goes next frame
		}
		if away {
			entry.Invisible()
		}
		entry.Translate(dx, 0).Children(func() {
			if dockRow(c, key+"-modes-open", iconGrid, "其他模式", a.edgeModesOpen, pal.strong, dockLook{stacked: true}, "") {
				a.edgeModesOpen = true
			}
		})
		if !listed {
			return
		}
		list.Children(func() {
			for _, m := range modes {
				active := m == a.mode
				name := modeAbout[m].short
				if a.split.on && m == a.split.side {
					name = name + "·副" // as edgeDock marks the side pane's
				}
				b := ui.ButtonBase(c.Key(key+"-mode:"+m.String())).Row().Height(34).Padding(0, 12, 0, 8).Gap(8).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + modeTitle(m))).
					Tooltip(tl(modeTitle(m) + " · " + modeAbout[m].sub))
				switch {
				case b.Hovered():
					b.Background(pal.hover)
				case active:
					b.Background(pal.press)
				}
				b.Children(func() {
					ui.Image(c, modeLogo(m)).Size(22, 22)
					ui.Text(c, tl(name)).FontSize(12.5).FontWeight(onOff(active, 600, 500)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
				})
				if b.Clicked() {
					a.edgeModesOpen = false
					if !active {
						a.switchMode(m)
					}
				}
			}
		})
	}
}

// renderDockBackToTop renders the standalone circular "回到顶部" button below
// the left navigation dock once the active video grid/list has scrolled past
// the top (#578).
func (a *app) renderDockBackToTop(c *ui.Context) {
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	prevVisible := a.dockBackToTopVisible
	if a.dockBackToTopKey != a.dockFrameRect.key || prevVisible != shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = shown
		if shown || prevVisible {
			c.Invalidate()
		}
	}
	if !shown {
		return
	}
	left := dockLeft + (dockCollapsedW-dockBackToTopSize)/2
	top := min(a.dockFrameRect.bottom+dockBackToTopGap, a.dockFrameRect.winH-dockBottomClear-dockBackToTopSize)
	b := ui.ButtonBase(c.Key("dock-back-to-top")).Absolute().Left(left).Top(top).
		Size(dockBackToTopSize, dockBackToTopSize).Radius(dockBackToTopSize/2).
		Center().FocusRing(false).Label(tl("回到顶部")).Tooltip(tl("回到顶部")).
		Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).
		Shadow(0, 10, 26, -6, pal.dockShadow).
		ZIndex(35)
	hoverBg := pal.dockHoverBg.Over(pal.dockTint).Alpha(float32(pal.dockTint.A) / 255)
	bg := onOff(b.Hovered(), hoverBg, pal.dockTint)
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	color := onOff(b.Hovered(), pal.strong, pal.muted)
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, iconBackToTop).Size(18, 18).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
	})
	if b.Clicked() {
		a.backToTop.scrollToTop()
	}
}

// dockActionRow draws a drawer/toggle entry in the left dock (such as 历史,
// 私信, 通知), with distinct accessible label vs display text, an optional
// unread badge, and an optional notification dot on the icon.
func dockActionRow(c *ui.Context, key string, icon *ui.SVG, text, accessLabel string, on bool, activeText ui.Color, look dockLook, badge int, dot string) bool {
	b := ui.ButtonBase(c.Key(key)).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(tl(accessLabel))
	rowH := look.rowH
	if rowH <= 0 {
		rowH = onOff(look.stacked, dockStackedH, dockRowH)
	}
	if look.stacked {
		b.Column().Height(rowH).Gap(3).Justify(ui.Center)
	} else {
		b.Row().Height(rowH).Padding(0, 6, 0, 11).Gap(10).Justify(ui.Start)
	}
	bg, color := ui.Transparent, pal.muted
	switch {
	case on:
		bg, color = pal.dockActiveBg, activeText
	case b.Hovered():
		bg, color = pal.dockHoverBg, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(22, 22).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
		if badge > 0 {
			ui.Box(c.Key(key + "-badge")).Absolute().Top(onOff(look.stacked, float32(3), 4)).Left(onOff(look.stacked, 22+dockPadX-dockStackedPadX, 22)).MinWidth(15).Height(15).PaddingX(4).Radius(8).
				Background(pal.accent).Center().
				HitTest(func(float32, float32, ui.Rect) bool { return false }).
				Children(func() {
					ui.Text(c, tl(fmt.Sprint(min(badge, 99)))).FontSize(9.5).FontWeight(700).TextColor(white)
				})
		}
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Absolute().Top(onOff(look.stacked, float32(6), 8)).Left(onOff(look.stacked, 27+dockPadX-dockStackedPadX, 27)).Size(8, 8).Radius(4).
				Background(pal.accent).Label(tl(dot))
		}
		switch {
		case look.stacked && uiEnglish.Load(): // two short lines under the icon, the dock no wider
			size := float32(9.5)
			for _, w := range strings.Fields(tl(text)) { // a long word smaller, not broken: Downloads
				size = min(size, onOff(len(w) > 10, float32(7.5), onOff(len(w) > 8, float32(8.5), size)))
			}
			ui.Text(c, tl(text)).FontSize(size).LineHeight(1.05).FontWeight(onOff(on, 600, 500)).TextColor(color).
				MaxLines(2).TextAlign(ui.Center).MaxWidth(dockCollapsedW - 12)
		case look.stacked:
			ui.Text(c, tl(text)).FontSize(11).FontWeight(onOff(on, 600, 500)).TextColor(color).SingleLine()
		case look.labelAlpha > 0.01:
			ui.Text(c, tl(text)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).
				TextColor(color).SingleLine().Opacity(look.labelAlpha).
				AnimatePose(ui.Pose{X: (1 - look.labelAlpha) * -6}, ui.Snappy)
		}
	})
	return b.Clicked()
}

// dockRow draws one entry of a mode's left dock and reports whether it was
// clicked. A dot, when named, marks something new behind the entry.
func dockRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, activeText ui.Color, look dockLook, dot string) bool {
	return dockActionRow(c, key, icon, label, label, on, activeText, look, 0, dot)
}

// dock is the navigation down the left of every page: icons at rest, their
// names as the pointer comes over it, or always under them (#151). The root
// shown is marked; pressed again it is refreshed.
func (a *app) dock(c *ui.Context, h float32) {
	a.renderDouyinDock(c, h)
}
