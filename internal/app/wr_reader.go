package app

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/weread"
)

// 微信读书's books open in 番茄's reader, which takes them as an external
// source: paging, fonts, themes, bookmarks, auto-reading and the local place
// in a book are the reader's own, the text and the account's progress come
// from internal/weread.
//
// The fq_*.go files are kept as upstream MyDouyin has them, where a reader's
// host is a plugin. The plugin* names below are the ones they call; the one
// host here is 微信读书.

const wrSourceID = fq.ExternalSourcePrefix + "weread"

type pluginApp = wrApp

// pluginOfSource is the host of an external source's books.
func (a *app) pluginOfSource(sourceID string) *pluginApp {
	if sourceID != wrSourceID {
		return nil
	}
	return a.wr
}

func (a *app) pluginOpenAuth(*pluginApp) {
	a.wrOpenLogin(func() {
		if rd := &a.fq.reader; a.fqHosted() {
			a.fqOpenChapterAt(rd.sourceID, rd.bookID, rd.itemID, rd.order, -1, false, true)
		}
	})
}

// pluginBookSummary names a book for the record the reader keeps of it.
func (a *app) pluginBookSummary(sourceID, bookID string) (fq.BookSummary, bool) {
	x := a.pluginOfSource(sourceID)
	if x == nil {
		return fq.BookSummary{}, false
	}
	b, ok := x.source.known(bookID)
	return wrSummary(b), ok
}

func pluginReadingEntry(it fq.ShelfItem) fq.ShelfItem { return it }

// pluginUploadReadProgress reports the place in a book to the account.
func (a *app) pluginUploadReadProgress(sourceID, bookID, itemID string, paragraph int) {
	x := a.pluginOfSource(sourceID)
	uid, err := strconv.Atoi(itemID)
	if x == nil || err != nil || bookID == "" || !x.authInfo.SignedIn {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wrRequestTimeout)
		defer cancel()
		// One at a time, as they were made: the last is where the book is.
		x.source.reports.Lock()
		defer x.source.reports.Unlock()
		if err := x.client.SavePosition(ctx, bookID, uid, paragraph); err != nil {
			log.Printf("weread: reading progress: %v", err)
		}
	}()
}

// wrBookSource serves 微信读书's books to 番茄's reader.
type wrBookSource struct {
	client  *weread.Client
	reports sync.Mutex

	mu    sync.Mutex
	books map[string]weread.Book
	ready *fq.ChapterContent // loaded to find the place in it, for the reader to take
}

func (s *wrBookSource) remember(b weread.Book) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.books[b.ID]; b.Title == "" {
		b = old
	}
	if b.ID != "" {
		s.books[b.ID] = b
	}
}

func (s *wrBookSource) known(id string) (weread.Book, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.books[id]
	return b, ok
}

func wrSummary(b weread.Book) fq.BookSummary {
	return fq.BookSummary{BookID: b.ID, SourceID: wrSourceID, Title: b.Title, Author: b.Author, CoverURL: b.Cover}
}

func (s *wrBookSource) BookDetail(ctx context.Context, bookID string) (*fq.BookDetail, error) {
	b, err := s.client.BookInfo(ctx, bookID)
	if err != nil {
		return nil, err
	}
	s.remember(*b)
	d := &fq.BookDetail{BookSummary: wrSummary(*b)}
	d.Abstract = b.Intro
	return d, nil
}

func (s *wrBookSource) Directory(ctx context.Context, bookID string) (*fq.Directory, error) {
	toc, err := s.client.Contents(ctx, bookID)
	if err != nil {
		return nil, err
	}
	dir := &fq.Directory{BookID: bookID, SourceID: wrSourceID}
	for i, ch := range toc {
		id := strconv.Itoa(ch.UID)
		dir.AllItemIDs = append(dir.AllItemIDs, id)
		dir.Chapters = append(dir.Chapters, fq.ChapterMeta{ItemID: id, BookID: bookID, SourceID: wrSourceID, Title: ch.Title, Order: i + 1})
	}
	return dir, nil
}

func (s *wrBookSource) Chapter(ctx context.Context, bookID, itemID string) (*fq.ChapterContent, error) {
	s.mu.Lock()
	ready := s.ready
	s.ready = nil
	s.mu.Unlock()
	if ready != nil && ready.BookID == bookID && ready.ItemID == itemID {
		return ready, nil
	}
	uid, err := strconv.Atoi(itemID)
	if err != nil {
		return nil, fq.ErrNotFound
	}
	ch, err := s.client.Chapter(ctx, bookID, uid)
	if err != nil {
		return nil, err
	}
	return s.content(bookID, ch), nil
}

func (s *wrBookSource) content(bookID string, ch *weread.Chapter) *fq.ChapterContent {
	book, _ := s.known(bookID)
	beside := func(uid int) string {
		if uid == 0 {
			return ""
		}
		return strconv.Itoa(uid)
	}
	out := &fq.ChapterContent{
		BookID: bookID, ItemID: strconv.Itoa(ch.UID), SourceID: wrSourceID, SourceName: "微信读书",
		Title: ch.Title, BookName: book.Title, Author: book.Author,
		Order: ch.Pos + 1, PrevItemID: beside(ch.Prev), NextItemID: beside(ch.Next),
		Paragraphs: ch.Paragraphs, Locked: ch.Locked,
	}
	if ch.Locked {
		out.LockReason = ch.Notice
	}
	for _, im := range ch.Images {
		pic := fq.ChapterImage{URL: im.URL, Ratio: im.Ratio}
		if im.Inline {
			if out.InlineImages == nil {
				out.InlineImages = map[int][]fq.ChapterImage{}
			}
			out.InlineImages[im.Index] = append(out.InlineImages[im.Index], pic)
			continue
		}
		if out.Images == nil {
			out.Images = map[int]fq.ChapterImage{}
		}
		out.Images[im.Index] = pic
	}
	return out
}

// wrStart is where a book opens.
type wrStart struct {
	item      string
	order     int
	paragraph int // -1 for the place the reader itself kept
}

// wrProgressSlack: a report reaches the account a little after the place is
// saved here, and is not newer reading for it.
const wrProgressSlack = time.Minute

// start finds where to open a book: the account's place in it, or the one
// kept here when that is as late, or its beginning.
func (s *wrBookSource) start(ctx context.Context, bookID string, saved fq.ShelfItem) (wrStart, error) {
	local := wrStart{item: saved.LastItemID, order: saved.LastOrder, paragraph: -1}
	if _, err := s.BookDetail(ctx, bookID); err != nil {
		if local.item != "" {
			return local, nil // a chapter kept here opens offline
		}
		return local, err
	}
	pos, err := s.client.LastPosition(ctx, bookID)
	if err != nil && local.item == "" {
		return local, err
	}
	if local.item != "" && (pos == nil || !pos.At.After(fq.LocalReadTime(saved).Add(wrProgressSlack))) {
		return local, nil
	}
	if pos == nil {
		toc, err := s.client.Contents(ctx, bookID)
		if err != nil {
			return local, err
		}
		return wrStart{item: strconv.Itoa(toc[0].UID), order: 1}, nil
	}
	ch, err := s.client.Chapter(ctx, bookID, pos.ChapterUID)
	if err != nil {
		return local, err
	}
	content := s.content(bookID, ch)
	s.mu.Lock()
	s.ready = content
	s.mu.Unlock()
	return wrStart{item: content.ItemID, order: content.Order, paragraph: ch.ParagraphAt(pos.Offset)}, nil
}

// wrSyncOpenBook moves the open book on to where it was read since on another
// device, as opening it would.
func (a *app) wrSyncOpenBook(x *wrApp) {
	f, bookID, now := a.fq, a.fq.reader.bookID, a.clockNow()
	if bookID == "" || !x.authInfo.SignedIn || x.sync.bookBusy || now.Sub(x.sync.bookAt) < wrSyncEvery {
		return
	}
	x.sync.bookBusy, x.sync.bookAt = true, now
	saved, ok := f.shelfLookup(wrSourceID, bookID)
	if !ok {
		x.sync.bookBusy = false
		return
	}
	wrRun(a, x, func(ctx context.Context) (wrStart, error) {
		return x.source.start(ctx, bookID, saved)
	}, func(at wrStart, err error) {
		x.sync.bookBusy = false
		if err != nil || at.paragraph < 0 || !a.fqHosted() || f.reader.bookID != bookID {
			return
		}
		if still, _ := f.shelfLookup(wrSourceID, bookID); fq.LocalReadTime(still).After(fq.LocalReadTime(saved)) {
			return // read on here meanwhile
		}
		a.fqOpenChapterAt(wrSourceID, bookID, at.item, at.order, at.paragraph, false, false)
		a.toast = "已跳到其他设备读到的位置"
	})
}

// wrOpenBook opens a book where it was last read.
func (a *app) wrOpenBook(b weread.Book) {
	x := a.ensureWR()
	if b.ID = strings.TrimSpace(b.ID); b.ID == "" {
		return
	}
	p := &wrPage{title: b.Title, book: b}
	a.wrPush(x, p)
	x.source.remember(b)
	a.wrStartReader(x, p)
}

func (a *app) wrStartReader(x *wrApp, p *wrPage) {
	p.opening, p.err = true, ""
	f := a.ensureFQ()
	if f.svc == nil {
		p.err = "阅读器还没准备好，请稍后重试"
		return
	}
	f.svc.SetExternalSource(wrSourceID, x.source)
	saved, _ := f.shelfLookup(wrSourceID, p.book.ID)
	x.client.Opened(p.book.ID)
	wrRun(a, x, func(ctx context.Context) (wrStart, error) {
		return x.source.start(ctx, p.book.ID, saved)
	}, func(at wrStart, err error) {
		if x.top() != p || a.mode != modeWeread {
			return
		}
		if err != nil {
			p.err = wrErrText(err)
			if errors.Is(err, weread.ErrSignedOut) {
				p.err = "登录微信读书后就能看这本书"
				if !x.authInfo.SignedIn {
					a.wrLoginForBook(x, p)
				}
			}
			return
		}
		p.opening = false
		if f := a.ensureFQ(); f.top() != nil && f.top().kind == fqPageReader {
			a.fqPop() // a book left open in 番茄
		}
		a.fqOpenChapterAt(wrSourceID, p.book.ID, at.item, at.order, at.paragraph, false, false)
	})
}

func (a *app) wrLoginForBook(x *wrApp, p *wrPage) {
	a.wrOpenLogin(func() {
		if x.top() == p {
			a.wrStartReader(x, p)
		}
	})
}

// wrHasReader reports whether 番茄's reader shows a book of 微信读书.
func (a *app) wrHasReader() bool {
	if a.fq == nil {
		return false
	}
	top := a.fq.top()
	return top != nil && top.kind == fqPageReader && a.fq.reader.sourceID == wrSourceID
}

// wrReleaseReader closes the book in 番茄's reader, which saves its place.
func (a *app) wrReleaseReader() {
	if a.wrHasReader() {
		a.fqPop()
	}
}

// fqHosted reports whether the mode on show is 微信读书 with 番茄's reader
// in it, which then has the keys and edges it has in its own mode.
func (a *app) fqHosted() bool {
	if a.mode != modeWeread {
		return false
	}
	p := a.wr.top()
	return p != nil && p.reader() && !p.opening && a.wrHasReader()
}

func (a *app) wrReaderView(c *ui.Context, x *wrApp, p *wrPage) {
	if a.fqHosted() {
		p.shown = true
		a.fqReaderView(c)
		return
	}
	if !p.opening {
		closed := p.shown // from inside, by its own back button
		a.post(func() {
			switch {
			case x.top() != p || p.opening || a.fqHosted():
			case closed:
				a.wrPop()
			default: // back from another mode
				a.wrStartReader(x, p)
			}
		})
	}
	a.topRight(c)
	ui.Column(c.Key("wr-open")).Fill().Center().Gap(16).Padding(24).Children(func() {
		rawText(c, p.book.Title).FontSize(17).FontWeight(700).TextColor(pal.strong).MaxLines(2).TextAlign(ui.Center)
		if p.err == "" {
			ui.Text(c, tl("正在打开…")).FontSize(13.5).TextColor(pal.muted)
			return
		}
		ui.Text(c, tl(p.err)).FontSize(13.5).TextColor(pal.muted).TextAlign(ui.Center).MaxWidth(420)
		ui.Row(c).Gap(10).Children(func() {
			if ui.Button(c.Key("wr-open-back"), tl("返回")).Clicked() {
				a.wrPop()
			}
			if !x.authInfo.SignedIn {
				if ui.Button(c.Key("wr-open-login"), tl("扫码登录")).Clicked() {
					a.wrLoginForBook(x, p)
				}
			} else if ui.Button(c.Key("wr-open-retry"), tl("重试")).Clicked() {
				a.wrStartReader(x, p)
			}
		})
	})
}

// --- 书评, in the reader's comment pane ---

type pluginComments struct {
	workID  string
	items   []weread.Review
	next    int
	loaded  bool
	loading bool
	err     string
}

func newPluginComments(bookID string) *pluginComments { return &pluginComments{workID: bookID} }

func (x *wrApp) commentsCapable() (*weread.Client, bool) { return x.client, true }

func (a *app) wrLoadReviews(x *wrApp, cm *pluginComments) {
	if cm.loading {
		return
	}
	cm.loading, cm.err = true, ""
	type page struct {
		items []weread.Review
		next  int
	}
	from := cm.next
	wrRun(a, x, func(ctx context.Context) (p page, err error) {
		p.items, p.next, err = x.client.Reviews(ctx, cm.workID, from)
		return p, err
	}, func(p page, err error) {
		cm.loading, cm.loaded = false, true
		if err != nil {
			cm.err = wrErrText(err)
			return
		}
		cm.items, cm.next = append(cm.items, p.items...), p.next
	})
}

func (a *app) pluginCommentsSection(c *ui.Context, x *pluginApp, cm *pluginComments, _ string) {
	if !cm.loaded && !cm.loading {
		a.wrLoadReviews(x, cm)
	}
	rp := fqReaderPaletteFor(a.fqPaperThemeValue(), pal)
	fs := a.fqCommentSize
	note := func(text string) {
		ui.Text(c, tl(text)).FontSize(fs(12.5)).TextColor(rp.muted).Padding(10, 0)
	}
	ui.Column(c.Key("wr-reviews")).Gap(16).Children(func() {
		for _, r := range cm.items {
			ui.Column(c.Key("wr-review:" + r.ID)).Gap(6).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.wrAvatar(c, x, r.Avatar, r.Author, fs(26))
					rawText(c, r.Author).FontSize(fs(12.5)).FontWeight(600).TextColor(rp.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if r.Rating != "" {
						ui.Text(c, tl(r.Rating)).FontSize(fs(11)).FontWeight(600).TextColor(rp.accent).Shrink(0)
					}
				})
				rawText(c, r.Text).FontSize(fs(13)).LineHeight(1.55).TextColor(rp.text).Selectable()
				ui.Row(c).Gap(10).Children(func() {
					if !r.At.IsZero() {
						ui.Text(c, tl(ago(r.At, time.Now()))).FontSize(fs(11)).TextColor(rp.faint)
					}
					if r.Likes > 0 {
						ui.Text(c, tl("赞 "+strconv.Itoa(r.Likes))).FontSize(fs(11)).TextColor(rp.faint)
					}
				})
				ui.Box(c).Height(1).Margin(8, 0, 0, 0).Background(rp.hairline)
			})
		}
		switch {
		case cm.loading:
			note("正在加载书评…")
		case cm.err != "":
			note(cm.err)
			if !x.authInfo.SignedIn {
				if ui.Button(c.Key("wr-reviews-login"), tl("扫码登录")).Clicked() {
					a.wrOpenLogin(func() { a.wrLoadReviews(x, cm) })
				}
			} else if ui.Button(c.Key("wr-reviews-retry"), tl("重试")).Clicked() {
				a.wrLoadReviews(x, cm)
			}
		case cm.next > 0:
			if ui.Button(c.Key("wr-reviews-more"), tl("加载更多")).Clicked() {
				a.wrLoadReviews(x, cm)
			}
		case len(cm.items) == 0:
			note("还没有书评")
		}
	})
}
