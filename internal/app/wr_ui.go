package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/weread"
)

const (
	wrTileMinW = 230
	wrTileRows = 2
	wrRankRows = 6
)

var (
	iconWRHome = strokeIcon(`<path d="m3 11 9-8 9 8"/><path d="M5 10v10h14V10"/><path d="M10 20v-6h4v6"/>`)
	iconWRGrid = strokeIcon(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`)
)

var wrRoots = []struct {
	key, label string
	icon       *ui.SVG
	root       wrRoot
}{
	{"home", "首页", iconWRHome, wrRootHome},
	{"shelf", "书架", fqIconBook, wrRootShelf},
	{"categories", "分类", iconWRGrid, wrRootCategories},
}

// wrView is the 微信读书 mode.
func (a *app) wrView(c *ui.Context) {
	x := a.ensureWR()
	a.wrEnsureActiveLoaded()
	_, winH := a.roomSize(c)
	ui.Box(c.Key("wr-root")).Fill().Background(pal.bg).Children(func() {
		p := x.top()
		if p != nil && p.reader() {
			a.wrReaderView(c, x, p)
			return
		}
		dock, look := a.dockFrame(c, "wr-dock", winH, len(wrRoots)+1, 1)
		dock.Children(func() {
			if dockRow(c, "wr-dock:hist", iconHistory, "历史", a.hubUI.open, pal.accent, look, "") {
				a.openHubHistory()
			}
			ui.Box(c.Key("wr-dock-div")).Height(1).Margin(2, 10).Background(pal.hairline)
			for _, it := range wrRoots {
				if dockRow(c, "wr-dock:"+it.key, it.icon, it.label, p == nil && x.root == it.root, pal.accent, look, "") {
					a.wrSelectRoot(it.root)
				}
			}
		})
		a.topRight(c)
		ui.Column(c.Key("wr-shell")).Fill().Children(func() {
			a.wrTopBar(c, x)
			ui.Column(c.Key("wr-body")).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
				switch {
				case p != nil:
					a.wrListView(c, x, p)
				case x.root == wrRootShelf:
					a.wrShelfView(c, x)
				default:
					a.wrHomeView(c, x)
				}
			})
		})
	})
}

func (a *app) wrTopBar(c *ui.Context, x *wrApp) {
	ui.Row(c.Key("wr-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).
		AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "wr-top-left", func() {
			p := x.top()
			if p == nil {
				a.brandSwitcher(c)
				return
			}
			if iconButton(c.Key("wr-back"), iconBack, 18, pal.muted, "返回").Clicked() {
				a.wrPop()
			}
			ui.Text(c, tl(p.title)).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
		})
		left, fieldW := a.searchField(c)
		focused := c.Focused(x.searchBox)
		x.searchFieldEl = ui.Row(c.Key("wr-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		x.searchFieldEl.Children(func() {
			in := ui.TextInputBase(c.Key("wr-search"), &a.query).Bind(&x.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl("搜索书名或作者")).FontSize(13.5).Label(tl("搜索微信读书"))
			if searchEntered(c, in, a.query) {
				a.wrSearch(a.query)
			}
			if a.query != "" && iconButton(c.Key("wr-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
				a.query = ""
			}
			if searchButton(c, "wr-go", fieldW, pal.text, pal.hover).Clicked() {
				a.wrSearch(a.query)
			}
		})
	})
}

// wrSearchList drops from the focused search field: the latest and the most
// searched while it is empty.
func (a *app) wrSearchList(c *ui.Context) {
	x := a.wr
	if x == nil || !x.searchFieldEl.Valid() {
		return
	}
	q := strings.TrimSpace(a.query)
	history := a.searchHistory(hub.Weread)
	var hot []weread.Book
	if x.home != nil {
		hot = x.home.Hot[:min(10, len(x.home.Hot))]
	}
	if q != "" && a.hub == nil || q == "" && len(hot) == 0 && len(history.Searches(1)) == 0 {
		return
	}
	r := x.searchFieldEl.Bounds()
	ui.Column(c.Key("wr-search-list")).Absolute().Top(r.Y+r.H+4).Left(r.X).Width(r.W).Padding(10, 8).Gap(4).Radius(10).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		if q != "" {
			a.hubEverywhereRow(c, q)
			return
		}
		a.hubRecentRows(c, history, a.wrSearch)
		if len(hot) > 0 {
			ui.Text(c, tl("热搜榜")).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(0, 8, 4, 8)
		}
		for i, b := range hot {
			row := ui.Row(c.Key("wr-hot:" + b.ID)).Height(32).PaddingX(8).Gap(10).Radius(6).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(rawStr(b.Title))
			if row.Hovered() {
				row.Background(pal.hover)
			}
			row.HandleInput(func(ev ui.InputEvent) bool { // a press: losing the focus takes the list away
				if ev.Kind != ui.InputPointerDown || ev.Button != 0 {
					return false
				}
				a.wrSearch(b.Title)
				return true
			})
			row.Children(func() {
				rawText(c, strconv.Itoa(i+1)).FontSize(12.5).FontWeight(700).TextColor(onOff(i < 3, pal.accent, pal.faint)).Width(18)
				rawText(c, b.Title).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}

// --- Books ---

func (a *app) wrCover(c *ui.Context, x *wrApp, b weread.Book, w, h, radius float32, edge int) {
	ui.Box(c).Size(w, h).Radius(radius).Clip().Shrink(0).Background(pal.well).Border(1, pal.cardBorder).Children(func() {
		if b.Cover != "" {
			if bmp := x.img.getSized(b.Cover, edge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				return
			}
		}
		if w < 80 {
			return
		}
		fqCoverPlaceholder(c, b.Title)
	})
}

// wrCard is a book as a cover with its title under it.
func (a *app) wrCard(c *ui.Context, x *wrApp, b weread.Book, w float32) {
	btn := ui.ButtonBase(c.Key("card:" + b.ID)).Column().Width(w).AlignItems(ui.Stretch).Justify(ui.Start).Gap(7).
		FocusRing(false).Label(rawStr(b.Title))
	hovered := btn.Hovered()
	btn.Children(func() {
		ui.Box(c).AnimatePose(ui.Pose{Y: onOff(hovered, float32(-2), 0)}, ui.Snappy).Children(func() {
			a.wrCover(c, x, b, w, w*1.42, 8, coverEdge)
		})
		ui.Column(c).Gap(2).Children(func() {
			rawText(c, b.Title).FontSize(13.5).FontWeight(600).LineHeight(1.32).TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
			if b.Author != "" {
				rawText(c, b.Author).FontSize(11.5).TextColor(pal.muted).SingleLine()
			}
			if b.Note != "" {
				ui.Text(c, tl(b.Note)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.wrOpenBook(b)
	}
}

// wrRow is a book, or a category, as a small cover beside two lines.
func (a *app) wrRow(c *ui.Context, x *wrApp, key string, b weread.Book, rank int, w float32, open func()) {
	row := ui.ButtonBase(c.Key(key)).Width(w).Height(84).Padding(0, 12).Gap(12).Radius(10).AlignItems(ui.Center).
		FocusRing(false).Label(rawStr(b.Title))
	hovered := row.Hovered()
	if rank == 0 {
		row.Background(onOff(hovered, pal.hover, pal.raised)).Border(1, pal.cardBorder)
	} else if hovered {
		row.Background(pal.hover)
	}
	row.Children(func() {
		if rank > 0 {
			rawText(c, strconv.Itoa(rank)).FontSize(15).FontWeight(700).TextColor(onOff(rank <= 3, pal.accent, pal.faint)).Width(18).Shrink(0)
		}
		a.wrCover(c, x, b, 42, 58, 4, thumbEdge)
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			rawText(c, b.Title).FontSize(14).FontWeight(600).TextColor(onOff(hovered, pal.accent, pal.strong)).SingleLine()
			if b.Author != "" {
				rawText(c, b.Author).FontSize(12).TextColor(pal.muted).SingleLine()
			}
			if b.Note != "" {
				ui.Text(c, tl(b.Note)).FontSize(12).TextColor(onOff(b.Author == "", pal.muted, pal.faint)).SingleLine()
			}
		})
	})
	if row.Clicked() {
		open()
	}
}

// --- Home ---

// wrInner is the width a page's content has, and its side margin.
func (a *app) wrInner(c *ui.Context) (inner, inset float32) {
	w, _ := a.roomSize(c)
	w -= a.pageLeft()
	inset = fqPageInset(w)
	return max(320, w-inset*2-barGutter), inset
}

func (a *app) wrHomeView(c *ui.Context, x *wrApp) {
	inner, inset := a.wrInner(c)
	if x.home == nil {
		ui.Column(c.Key("wr-home-wait")).Fill().Center().Gap(12).Padding(24).Children(func() {
			if x.homeErr == "" {
				ui.Text(c, tl("正在加载微信读书…")).FontSize(13.5).TextColor(pal.muted)
				return
			}
			ui.Text(c, tl(x.homeErr)).FontSize(13.5).TextColor(pal.muted)
			if ui.Button(c.Key("wr-home-retry"), tl("重试")).Clicked() {
				a.wrLoadHome(x)
			}
		})
		return
	}
	ui.Scroll(c.Key("wr-home:" + strconv.Itoa(int(x.root)))).Fill().TrackScroll(&x.homeScroll).Children(func() {
		ui.Column(c.Key("wr-home")).Padding(10, inset+barGutter, 40, inset).Gap(30).Children(func() {
			if x.root == wrRootCategories {
				a.wrTiles(c, x, "cats", "全部分类", inner, wrCategoryBooks(x.home.Categories), 0, func(i int) { a.wrOpenList(x.home.Categories[i]) })
				return
			}
			if !x.authInfo.SignedIn {
				a.wrSignInCard(c)
			}
			if books := x.reading(); len(books) > 0 {
				a.wrTiles(c, x, "reading", "继续阅读", inner, books, wrTileRows, func(i int) { a.wrOpenBook(books[i]) })
			}
			if shelf := x.home.Shelf; len(shelf) > 0 {
				a.wrCovers(c, x, "shelf", "我的书架", "查看全部", inner, shelf, 0, func() { a.wrSelectRoot(wrRootShelf) })
			}
			if promo := x.home.Promo; len(promo) > 0 {
				a.wrCovers(c, x, "promo", "猜你喜欢", "换一批", inner, promo, x.promoAt, func() { x.promoAt += wrCols(inner) })
			}
			a.wrRanks(c, x, inner)
			if cats := x.home.Categories; len(cats) > 0 {
				a.wrTiles(c, x, "cats", "分类", inner, wrCategoryBooks(cats), wrTileRows, func(i int) { a.wrOpenList(cats[i]) })
			}
		})
	})
}

func (a *app) wrSignInCard(c *ui.Context) {
	card := ui.ButtonBase(c.Key("wr-signin")).Row().Height(84).Padding(14, 20).Gap(16).Radius(14).AlignItems(ui.Center).
		FocusRing(false).Label(tl("扫码登录微信读书"))
	card.Background(onOff(card.Hovered(), pal.hover, pal.raised)).Border(1, onOff(card.Hovered(), pal.accent.Alpha(0.45), pal.cardBorder)).Children(func() {
		ui.Image(c, wereadLogo).Size(48, 48)
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl("登录微信读书")).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Text(c, tl("同步你的书架和阅读进度；看书需要登录，搜索和榜单不用")).FontSize(12.5).TextColor(pal.muted).SingleLine()
		})
		ui.Row(c).Height(32).PaddingX(14).Radius(16).AlignItems(ui.Center).Shrink(0).Background(pal.accent.Alpha(0.14)).Children(func() {
			ui.Text(c, tl("扫码登录")).FontSize(12.5).FontWeight(600).TextColor(pal.accent)
		})
	})
	if card.Clicked() {
		a.wrOpenLogin(nil)
	}
}

// wrHead is a section's title with its action at the right.
func wrHead(c *ui.Context, key, title, action string) bool {
	clicked := false
	ui.Row(c.Key(key + ":head")).Height(28).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(title)).FontSize(17).FontWeight(700).TextColor(pal.strong).Grow(1)
		if action == "" {
			return
		}
		b := ui.ButtonBase(c.Key(key + ":more")).Height(28).PaddingX(8).Radius(6).Center().FocusRing(false).Label(tl(title + action))
		b.Children(func() {
			ui.Text(c, tl(action)).FontSize(12.5).TextColor(onOff(b.Hovered(), pal.accent, pal.muted)).SingleLine()
		})
		clicked = b.Clicked()
	})
	return clicked
}

func wrCols(inner float32) int {
	return max(2, min(8, int((inner+fqCardGap)/(fqCardMinW+fqCardGap))))
}

// wrCovers is one row of a section's books, from the one at start on.
func (a *app) wrCovers(c *ui.Context, x *wrApp, key, title, action string, inner float32, books []weread.Book, start int, act func()) {
	cols := wrCols(inner)
	if len(books) <= cols {
		start = 0
		if key == "promo" {
			action = ""
		}
	}
	w := (inner - fqCardGap*float32(cols-1)) / float32(cols)
	ui.Column(c.Key("wr-sec:" + key)).Gap(12).Children(func() {
		if wrHead(c, "wr-sec:"+key, title, action) {
			act()
		}
		ui.Row(c.Key("row")).Gap(fqCardGap).AlignItems(ui.Start).Children(func() {
			for i := range min(cols, len(books)) {
				a.wrCard(c, x, books[(start+i)%len(books)], w)
			}
		})
	})
}

func wrCategoryBooks(cats []weread.List) []weread.Book {
	out := make([]weread.Book, len(cats))
	for i, l := range cats {
		out[i] = weread.Book{ID: l.ID, Title: l.Title, Cover: l.Cover}
		if l.Count > 0 {
			out[i].Note = fmt.Sprintf("%d 本书", l.Count)
		}
	}
	return out
}

// wrTiles is a section of small cards, rows of them, or all when 0.
func (a *app) wrTiles(c *ui.Context, x *wrApp, key, title string, inner float32, books []weread.Book, rows int, open func(int)) {
	const gap = 14
	cols := max(1, min(4, int((inner+gap)/(wrTileMinW+gap))))
	w := (inner - gap*float32(cols-1)) / float32(cols)
	shown, action := len(books), ""
	if rows > 0 && shown > rows*cols {
		shown = rows * cols
		if key == "cats" {
			action = "查看全部"
		}
	}
	ui.Column(c.Key("wr-sec:" + key)).Gap(12).Children(func() {
		if wrHead(c, "wr-sec:"+key, title, action) {
			a.wrSelectRoot(wrRootCategories)
		}
		for at := 0; at < shown; at += cols {
			ui.Row(c.Key("row:" + strconv.Itoa(at))).Gap(gap).Children(func() {
				for i := at; i < min(shown, at+cols); i++ {
					a.wrRow(c, x, key+":"+books[i].ID, books[i], 0, w, func() { open(i) })
				}
			})
		}
	})
}

// wrRanks is the rankings, panels of their first books, two to a row.
func (a *app) wrRanks(c *ui.Context, x *wrApp, inner float32) {
	ranks := x.home.Ranks
	if len(ranks) == 0 {
		return
	}
	const gap, pad = 18, 10
	cols := onOff(inner >= 720, 2, 1)
	w := (inner - gap*float32(cols-1)) / float32(cols)
	ui.Column(c.Key("wr-ranks")).Gap(gap).Children(func() {
		wrHead(c, "wr-ranks", "榜单", "")
		for at := 0; at < len(ranks); at += cols {
			ui.Row(c.Key("row:" + strconv.Itoa(at))).Gap(gap).AlignItems(ui.Start).Children(func() {
				for _, l := range ranks[at:min(len(ranks), at+cols)] {
					ui.Column(c.Key("rank:"+l.ID)).Width(w).Padding(14, pad).Gap(2).Radius(14).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
						ui.Column(c).Padding(0, 6, 6, 10).Children(func() {
							if wrHead(c, "wr-rank:"+l.ID, l.Title, "查看全部") {
								a.wrOpenList(l)
							}
						})
						for i, b := range l.Books[:min(wrRankRows, len(l.Books))] {
							a.wrRow(c, x, "book:"+b.ID, b, i+1, w-pad*2, func() { a.wrOpenBook(b) })
						}
					})
				}
			})
		}
	})
}

// --- Shelf and lists ---

func (a *app) wrShelfView(c *ui.Context, x *wrApp) {
	switch {
	case !x.authInfo.SignedIn:
		_, inset := a.wrInner(c)
		ui.Column(c.Key("wr-shelf-out")).Padding(10, inset+barGutter, 24, inset).Children(func() { a.wrSignInCard(c) })
	case x.home == nil || x.homeLoading && len(x.home.Shelf) == 0:
		a.wrHomeNote(c, x, "正在加载书架…")
	case len(x.home.Shelf) == 0:
		a.wrHomeNote(c, x, "书架还是空的，或者没能加载")
	default:
		a.wrGrid(c, x, "wr-shelf", &x.shelfScroll, x.home.Shelf, "", nil)
	}
}

func (a *app) wrHomeNote(c *ui.Context, x *wrApp, text string) {
	ui.Column(c.Key("wr-note")).Fill().Center().Gap(12).Children(func() {
		ui.Text(c, tl(firstNonEmptyStr(x.homeErr, text))).FontSize(13.5).TextColor(pal.muted)
		if !x.homeLoading && ui.Button(c.Key("wr-note-retry"), tl("刷新")).Clicked() {
			a.wrLoadHome(x)
		}
	})
}

func (a *app) wrListView(c *ui.Context, x *wrApp, p *wrPage) {
	l := p.list
	loadOnListEnd(&l.scroll, l.more && !l.loading && l.err == "", func() { a.wrLoadList(x, l) })
	a.wrGrid(c, x, "wr-list", &l.scroll, l.books, l.query, func() {
		_, inset := a.wrInner(c)
		ui.Column(c.Key("wr-list-foot")).Padding(12, inset+barGutter, 32, inset).Gap(10).AlignItems(ui.Center).Children(func() {
			switch {
			case l.loading:
				ui.Text(c, tl("载入中…")).FontSize(12.5).TextColor(pal.faint)
			case l.err != "":
				ui.Text(c, tl(l.err)).FontSize(13).TextColor(pal.muted)
				if ui.Button(c.Key("wr-list-retry"), tl("重试")).Clicked() {
					a.wrLoadList(x, l)
				}
			case l.loaded && len(l.books) == 0:
				ui.Text(c, tl("没有找到相关的书")).FontSize(13).TextColor(pal.faint)
			case l.more:
				if ui.Button(c.Key("wr-list-more"), tl("加载更多")).Clicked() {
					a.wrLoadList(x, l)
				}
			default:
				ui.Text(c, tl("没有更多了")).FontSize(12).TextColor(pal.faint)
			}
		})
	})
}

// wrGrid is a page of covers, the rows on show alone laid out.
func (a *app) wrGrid(c *ui.Context, x *wrApp, key string, st *ui.ListState, books []weread.Book, query string, foot func()) {
	inner, inset := a.wrInner(c)
	cols := wrCols(inner)
	w := (inner - fqCardGap*float32(cols-1)) / float32(cols)
	rows := (len(books) + cols - 1) / cols
	head := onOff(query != "", 1, 0)
	ui.List(c.Key(key), st, head+rows+onOff(foot != nil, 1, 0), func(i int) {
		switch i -= head; {
		case i < 0:
			ui.Box(c.Key("head")).Padding(6, inset, 12, inset).Children(func() {
				ui.Text(c, tl("「"+query+"」的搜索结果")).FontSize(13.5).TextColor(pal.muted).SingleLine()
			})
		case i == rows:
			foot()
		default:
			ui.Row(c.Key("row:"+strconv.Itoa(i))).Padding(6, inset+barGutter, 16, inset).Gap(fqCardGap).AlignItems(ui.Start).Children(func() {
				for _, b := range books[i*cols : min(len(books), (i+1)*cols)] {
					a.wrCard(c, x, b, w)
				}
			})
		}
	}).Grow(1)
}

// --- Account ---

func (a *app) wrAvatar(c *ui.Context, x *wrApp, raw, name string, size float32) {
	ui.Box(c).Size(size, size).Radius(size / 2).Clip().Shrink(0).Background(pal.well).Center().Children(func() {
		if raw != "" {
			if bmp := x.img.getSized(raw, avatarEdge); bmp != nil {
				ui.Image(c, bmp).Size(size, size).Fit(ui.Cover)
				return
			}
		}
		initial := "书"
		for _, r := range name {
			initial = string(r)
			break
		}
		rawText(c, initial).FontSize(size * 0.45).FontWeight(700).TextColor(pal.muted)
	})
}

func (x *wrApp) accountName() string {
	if x.user != nil && x.user.Name != "" {
		return x.user.Name
	}
	return tl("微信读书账号")
}

func (a *app) wrAccountCapsule(c *ui.Context, nameW float32) {
	x := a.wr
	if !x.authInfo.SignedIn {
		b := ui.ButtonBase(c.Key("wr-login")).Height(32).PaddingX(12).Gap(6).Radius(16).AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
		b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
			ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
			ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
		})
		if b.Clicked() {
			a.wrOpenLogin(nil)
		}
		return
	}
	name, avatar := x.accountName(), ""
	if x.user != nil {
		avatar = x.user.Avatar
	}
	b := ui.ButtonBase(c.Key("wr-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).AlignItems(ui.Center).FocusRing(false).Label(rawStr(name))
	b.Background(onOff(x.accountOpen || b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
		a.wrAvatar(c, x, avatar, name, 22)
		rawText(c, name).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().MaxWidth(nameW)
	})
	if b.Clicked() {
		x.accountOpen = true
	}
}

func (a *app) wrDialogs(c *ui.Context) {
	if a.wr == nil {
		return
	}
	a.wrLoginDialog(c, a.wr)
	a.wrAccountDialog(c, a.wr)
}

func (a *app) wrLoginDialog(c *ui.Context, x *wrApp) {
	l := &x.login
	if !l.open {
		return
	}
	dlg := ui.DialogBase(c.Key("wr-login-dialog"), &l.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.56))
		panel.Width(356).Padding(22, 24).Gap(14).Radius(18).AlignItems(ui.Center).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 20, 48, -12, pal.cardShadow).Label(tl("扫码登录微信读书"))
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Image(c, wereadLogo).Size(22, 22)
			ui.Text(c, tl("扫码登录微信读书")).FontSize(15.5).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("wr-login-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				a.wrCloseLogin()
			}
		})
		if l.needOTP {
			ui.Text(c, tl("请输入手机上显示的验证码")).FontSize(13).TextColor(pal.text)
			in := ui.TextInput(c.Key("wr-otp"), &l.otp).Bind(&l.otpBox).Width(180).Label(tl("验证码"))
			if l.err != "" {
				ui.Text(c, tl(l.err)).FontSize(12.5).TextColor(pal.accent).TextAlign(ui.Center)
			}
			if ui.Button(c.Key("wr-otp-go"), tl("确认")).Disabled(strings.TrimSpace(l.otp) == "").Clicked() || in.Submitted() {
				a.wrSubmitOTP(x)
			}
			return
		}
		ui.Box(c.Key("wr-qr")).Size(216, 216).Padding(12).Radius(14).Background(white).Border(1, pal.hairline).Center().Children(func() {
			ink := ui.Hex("#555a66")
			if l.code != nil {
				ui.Image(c, l.code).Size(192, 192).Fit(ui.Contain)
			}
			switch {
			case l.loading:
				ui.Text(c, tl("正在生成二维码…")).FontSize(12.5).TextColor(ink)
			case l.err != "" || l.expired:
				ui.Column(c.Key("wr-qr-dead")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(14).Background(ui.RGBA(255, 255, 255, 0.94)).
					Center().Gap(10).Padding(16).Children(func() {
					ui.Text(c, tl(firstNonEmptyStr(l.err, "二维码已过期"))).FontSize(13).FontWeight(600).TextColor(ink).TextAlign(ui.Center)
					if ui.Button(c.Key("wr-qr-retry"), tl("重新获取")).Clicked() {
						a.wrStartQR(x)
					}
				})
			}
		})
		ui.Text(c, tl("用微信扫一扫，在手机上确认登录")).FontSize(13).FontWeight(500).TextColor(pal.text)
		ui.Text(c, tl("登录信息只保存在这台电脑上")).FontSize(12).TextColor(pal.muted)
	})
	if dlg.Dismissed() {
		a.wrCloseLogin()
	}
}

func (a *app) wrAccountDialog(c *ui.Context, x *wrApp) {
	if !x.accountOpen {
		return
	}
	ui.DialogBase(c.Key("wr-account-dialog"), &x.accountOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(320).Padding(20, 22).Gap(16).Radius(16).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 18, 44, -10, pal.cardShadow).Label(tl("微信读书账号"))
		name, avatar := x.accountName(), ""
		if x.user != nil {
			avatar = x.user.Avatar
		}
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			a.wrAvatar(c, x, avatar, name, 48)
			rawText(c, name).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if iconButton(c.Key("wr-account-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				x.accountOpen = false
			}
		})
		if ui.Button(c.Key("wr-logout"), tl("退出登录")).Clicked() {
			a.wrLogout()
		}
	})
}

// wrAccountRow is the mode's line under 设置 → 平台账号.
func (a *app) wrAccountRow(c *ui.Context, row func(string, string, func())) {
	x := a.ensureWR() // reads the saved sign-in, asks nothing of the site
	in, who := x.authInfo.SignedIn, "没登录"
	if in {
		who = "已登录"
		if x.user != nil && x.user.Name != "" {
			who = x.user.Name
		}
	}
	row("微信读书账号", who, func() {
		if !in {
			if ui.Button(c.Key("wr-settings-login"), tl("扫码登录")).Label(tl("登录微信读书账号")).Clicked() {
				a.settingsOpen = false
				a.switchMode(modeWeread)
				a.wrOpenLogin(nil)
			}
		} else if ui.Button(c.Key("wr-settings-logout"), tl("退出登录")).Label(tl("退出微信读书账号")).Clicked() {
			a.wrLogout()
		}
	})
}
