package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/fq"
	"douyin/internal/hub"
	"douyin/internal/weread"
)

// The 微信读书 mode: its home, shelf, categories and searches, over the
// internal/weread client. Books open in 番茄's reader (wr_reader.go).

const (
	wrRequestTimeout = 25 * time.Second
	wrImageMaxBytes  = 8 << 20
	wrReadingKept    = 60
)

type wrRoot uint8

const (
	wrRootHome wrRoot = iota
	wrRootShelf
	wrRootCategories
)

// wrPage is a page over a root: a list of books, or the reader.
type wrPage struct {
	title string
	list  *wrList // nil for the reader

	// The reader's page, 番茄's reader once it is shown.
	book    weread.Book
	opening bool
	shown   bool
	err     string
}

func (p *wrPage) reader() bool { return p.list == nil }

// wrList is books loaded a page at a time: a search, a ranking or a category.
type wrList struct {
	query   string
	from    weread.List
	books   []weread.Book
	next    int
	more    bool
	loaded  bool
	loading bool
	err     string
	scroll  ui.ListState
}

// wrRead is a book read here, for 继续阅读.
type wrRead struct {
	Title   string    `json:"title"`
	Author  string    `json:"author,omitempty"`
	Cover   string    `json:"cover,omitempty"`
	Chapter string    `json:"chapter,omitempty"`
	At      time.Time `json:"at"`
}

// wrHistory keeps the books read here in a file of its own.
type wrHistory struct {
	path  string
	books map[string]wrRead
}

func (h *wrHistory) load() {
	h.books = map[string]wrRead{}
	if h.path == "" {
		return
	}
	if data, err := os.ReadFile(h.path); err == nil {
		_ = json.Unmarshal(data, &h.books)
	}
	if h.books == nil {
		h.books = map[string]wrRead{}
	}
}

// Put records what 番茄's reader saved of a book read here.
func (h *wrHistory) Put(it fq.ShelfItem) {
	old := h.books[it.BookID]
	h.books[it.BookID] = wrRead{
		Title: cmp.Or(it.Title, old.Title), Author: cmp.Or(it.Author, old.Author), Cover: cmp.Or(it.CoverURL, old.Cover),
		Chapter: it.LastTitle, At: fqFirstNonZeroTime(it.LastReadAt, it.UpdatedAt),
	}
	for len(h.books) > wrReadingKept {
		oldest := ""
		for id, r := range h.books {
			if oldest == "" || r.At.Before(h.books[oldest].At) {
				oldest = id
			}
		}
		delete(h.books, oldest)
	}
	h.save()
}

func (h *wrHistory) save() {
	if h.path == "" {
		return
	}
	data, err := json.Marshal(h.books)
	if err != nil || os.MkdirAll(filepath.Dir(h.path), 0o700) != nil {
		return
	}
	tmp := h.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, h.path)
	}
}

// wrLogin is the sign-in dialog.
type wrLogin struct {
	open    bool
	cancel  context.CancelFunc
	gen     int
	loading bool
	code    *ui.Bitmap
	expired bool
	err     string

	needOTP bool // the phone shows a code to type in
	otp     string
	otpBox  ui.Handle
	submit  chan string

	then func() // what asked for the sign-in goes on once it is done
}

type wrApp struct {
	client *weread.Client
	img    *images
	imgHC  *http.Client
	hist   wrHistory

	authInfo    struct{ SignedIn bool }
	user        *weread.User
	userChecked bool
	accountOpen bool
	login       wrLogin

	root  wrRoot
	stack []*wrPage

	home        *weread.Home
	homeLoading bool
	homeErr     string
	homeGen     int
	homeScroll  ui.ScrollState
	promoAt     int
	shelfScroll ui.ListState

	searchBox     ui.Handle
	searchFieldEl ui.Element

	source *wrBookSource
	sync   wrReadSync
}

// wrReadSync is what the account last said of the reading done on any device,
// for 继续阅读 and the open book.
type wrReadSync struct {
	books          []weread.Book // off the shelf, which home holds
	at, bookAt     time.Time     // when they and the open book were last asked for
	busy, bookBusy bool
}

func (x *wrApp) top() *wrPage {
	if x == nil || len(x.stack) == 0 {
		return nil
	}
	return x.stack[len(x.stack)-1]
}

func (x *wrApp) hubSource() hub.Source { return hub.Weread }

func (a *app) wrDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "weread")
}

// ensureWR makes the mode's state on its first use.
func (a *app) ensureWR() *wrApp {
	if a.wr != nil {
		return a.wr
	}
	x := &wrApp{imgHC: &http.Client{Timeout: 15 * time.Second}}
	var cfg weread.Config
	if dir := a.wrDir(); dir != "" {
		cfg.SessionFile = filepath.Join(dir, "session.json")
		x.hist.path = filepath.Join(dir, "reading.json")
	}
	if a.newWRClient != nil {
		x.client = a.newWRClient(cfg)
	} else {
		x.client = weread.New(cfg)
	}
	x.hist.load()
	x.authInfo.SignedIn = x.client.SignedIn()
	x.source = &wrBookSource{client: x.client, books: map[string]weread.Book{}}
	x.img = newImages(x.fetchImage, a.post)
	if a.cacheDir != "" {
		x.img.cacheDir = filepath.Join(a.cacheDir, "weread-covers")
	}
	x.img.releasePixels = a.win != nil
	a.wr = x
	return x
}

func (x *wrApp) fetchImage(raw string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("weread: bad picture address")
	}
	resp, err := x.imgHC.Get(u.String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("weread: picture: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, wrImageMaxBytes+1))
	if err == nil && len(data) > wrImageMaxBytes {
		err = errors.New("weread: picture too large")
	}
	return data, err
}

// wrRun calls work off the UI thread, then done on it, unless the mode was
// closed meanwhile.
func wrRun[T any](a *app, x *wrApp, work func(context.Context) (T, error), done func(T, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wrRequestTimeout)
		v, err := work(ctx)
		cancel()
		a.post(func() {
			if a.wr == x {
				done(v, err)
			}
		})
	}()
}

func wrErrText(err error) string {
	var api *weread.APIError
	switch {
	case errors.Is(err, weread.ErrSignedOut), errors.As(err, &api):
		return err.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "连接微信读书超时，请重试"
	}
	var ne *url.Error
	if errors.As(err, &ne) {
		return "无法连接微信读书，请检查网络"
	}
	return err.Error()
}

func (a *app) wrEnsureActiveLoaded() {
	x := a.ensureWR()
	if x.home == nil && !x.homeLoading && x.homeErr == "" {
		a.wrLoadHome(x)
	}
	if x.authInfo.SignedIn && !x.userChecked {
		a.wrCheckUser(x)
	}
}

// wrLoadHome loads the home page, which holds the shelf too.
func (a *app) wrLoadHome(x *wrApp) {
	x.homeGen++
	gen := x.homeGen
	x.homeLoading, x.homeErr = true, ""
	wrRun(a, x, x.client.Home, func(h *weread.Home, err error) {
		if gen != x.homeGen {
			return
		}
		x.homeLoading = false
		if err != nil {
			x.homeErr = wrErrText(err)
			return
		}
		x.home = h
		a.wrSyncReading(x, h.Shelf)
	})
}

// wrSyncEvery is how often at most the account is asked again unasked.
const wrSyncEvery = 30 * time.Second

// wrSyncReading asks what was read on other devices. shelf is one just
// loaded, or nil to load it again too.
func (a *app) wrSyncReading(x *wrApp, shelf []weread.Book) {
	if !x.authInfo.SignedIn || x.sync.busy {
		return
	}
	x.sync.busy, x.sync.at = true, a.clockNow()
	gen, fresh := x.homeGen, shelf == nil
	read := slices.SortedFunc(maps.Keys(x.hist.books), func(a, b string) int { return x.hist.books[b].At.Compare(x.hist.books[a].At) })
	var books []weread.Book
	wrRun(a, x, func(ctx context.Context) (_ []weread.Book, err error) {
		if fresh {
			if shelf, err = x.client.Shelf(ctx); err != nil {
				return nil, err
			}
		}
		books, err = x.client.Recent(ctx, shelf, read)
		return shelf, err
	}, func(shelf []weread.Book, err error) {
		x.sync.busy = false
		if err != nil {
			log.Printf("weread: reading on other devices: %v", err)
		}
		if gen != x.homeGen || !x.authInfo.SignedIn {
			return
		}
		if len(books) > 0 || err == nil {
			x.sync.books = books
		}
		if fresh && shelf != nil && x.home != nil {
			x.home.Shelf = shelf
		}
	})
}

// wrCameBack catches up with the reading done elsewhere as 微信读书 shows
// again: the open book moves on, or 继续阅读 does.
func (a *app) wrCameBack() {
	x := a.wr
	if a.mode != modeWeread || x == nil || x.home == nil {
		return
	}
	if a.fqHosted() {
		a.wrSyncOpenBook(x)
	} else if a.clockNow().Sub(x.sync.at) >= wrSyncEvery {
		a.wrSyncReading(x, nil)
	}
}

// wrRefresh is F5: the home and what was read elsewhere, anew.
func (a *app) wrRefresh() {
	if x := a.ensureWR(); x.top() == nil && !x.homeLoading {
		a.wrLoadHome(x)
	}
}

// wrCheckUser asks whose sign-in is kept, and drops one the site refuses.
func (a *app) wrCheckUser(x *wrApp) {
	x.userChecked = true
	wrRun(a, x, x.client.User, func(u *weread.User, err error) {
		if err == nil {
			x.user = u
			return
		}
		if errors.Is(err, weread.ErrSignedOut) && x.authInfo.SignedIn {
			a.wrForgetUser(x)
			a.toast = "微信读书登录已过期，请重新登录"
		}
	})
}

func (a *app) wrForgetUser(x *wrApp) {
	if err := x.client.SignOut(); err != nil {
		a.toast = "清除微信读书登录信息失败：" + err.Error()
	}
	x.authInfo.SignedIn, x.user, x.accountOpen = false, nil, false
	if x.home != nil {
		x.home.Shelf = nil
	}
	x.sync.books = nil
}

func (a *app) wrLogout() {
	x := a.ensureWR()
	a.wrForgetUser(x)
	a.wrLoadHome(x) // and drop the answer of one under way
	if a.toast == "" {
		a.toast = "已退出微信读书"
	}
}

// --- Sign-in ---

// wrOpenLogin shows the sign-in dialog; then runs once signed in.
func (a *app) wrOpenLogin(then func()) {
	x := a.ensureWR()
	if x.login.open {
		return
	}
	x.login.open, x.login.then = true, then
	a.wrStartQR(x)
}

func (a *app) wrCloseLogin() {
	if a.wr == nil {
		return
	}
	l := &a.wr.login
	if l.cancel != nil {
		l.cancel()
	}
	*l = wrLogin{gen: l.gen + 1}
}

// wrStartQR gets a fresh code and waits for it to be confirmed.
func (a *app) wrStartQR(x *wrApp) {
	l := &x.login
	if l.cancel != nil {
		l.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	submit := make(chan string, 1)
	*l = wrLogin{open: true, gen: l.gen + 1, cancel: cancel, loading: true, submit: submit, then: l.then}
	gen := l.gen
	show := func(f func()) {
		a.post(func() {
			if a.wr == x && x.login.gen == gen {
				f()
			}
		})
	}
	go func() {
		defer cancel()
		sctx, stop := context.WithTimeout(ctx, wrRequestTimeout)
		uid, scan, err := x.client.StartLogin(sctx)
		stop()
		var bmp *ui.Bitmap
		if err == nil {
			bmp = decodeQRBitmap(qrcode.Encode(scan, qrcode.Medium, 384))
		}
		show(func() {
			l.loading, l.code = false, bmp
			if bmp == nil {
				l.err = "获取二维码失败，请重试"
			}
		})
		if bmp == nil {
			return
		}
		otp, failures := "", 0
		for deadline := time.Now().Add(weread.LoginTTL); time.Now().Before(deadline); {
			began := time.Now()
			state, err := x.client.PollLogin(ctx, uid, otp, 20*time.Second)
			if ctx.Err() != nil && state != weread.LoginDone {
				return
			}
			if state == weread.LoginDone {
				show(func() { a.wrSignedIn(x, err) })
				return
			}
			switch {
			case err != nil:
				if failures++; failures == 3 {
					show(func() { l.err = wrErrText(err) })
					return
				}
			case state == weread.LoginExpired:
				deadline = time.Time{}
				continue
			case state == weread.LoginNeedCode:
				wrong := otp != ""
				show(func() {
					l.needOTP, l.otp = true, ""
					if wrong {
						l.err = "验证码不正确，请重新输入"
					}
				})
				select {
				case otp = <-submit:
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Minute):
					deadline = time.Time{}
				}
				if !deadline.IsZero() {
					deadline = time.Now().Add(weread.LoginTTL)
				}
				continue
			default:
				failures = 0
			}
			select { // the site holds each request; pace one it did not
			case <-ctx.Done():
				return
			case <-time.After(time.Second - time.Since(began)):
			}
		}
		show(func() { l.expired, l.needOTP = true, false })
	}()
}

func (a *app) wrSubmitOTP(x *wrApp) {
	code := strings.TrimSpace(x.login.otp)
	if code == "" || x.login.submit == nil {
		return
	}
	select {
	case x.login.submit <- code:
		x.login.err = ""
	default:
	}
}

func (a *app) wrSignedIn(x *wrApp, saveErr error) {
	then := x.login.then
	a.wrCloseLogin()
	x.authInfo.SignedIn, x.user = true, nil
	a.toast = "已登录微信读书"
	if saveErr != nil {
		a.toast = "已登录微信读书，但登录信息没能保存，下次需要重新扫码"
	}
	a.wrCheckUser(x)
	a.wrLoadHome(x)
	if then != nil {
		then()
	}
}

// --- Lists and navigation ---

func (a *app) wrSelectRoot(root wrRoot) {
	x := a.ensureWR()
	for len(x.stack) > 0 {
		a.wrPop()
	}
	if x.root != root {
		x.root, x.homeScroll = root, ui.ScrollState{}
	}
}

func (a *app) wrPush(x *wrApp, p *wrPage) {
	if t := x.top(); t != nil && t.reader() {
		a.wrPop()
	}
	x.stack = append(x.stack, p)
}

func (a *app) wrPop() {
	x := a.wr
	if x == nil || len(x.stack) == 0 {
		return
	}
	p := x.top()
	x.stack = x.stack[:len(x.stack)-1]
	if p.reader() {
		a.wrReleaseReader()
		a.wrCameBack()
	}
}

func (a *app) wrOpenList(l weread.List) {
	x := a.ensureWR()
	p := &wrPage{title: l.Title, list: &wrList{from: l}}
	a.wrPush(x, p)
	a.wrLoadList(x, p.list)
}

func (a *app) wrSearch(raw string) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return
	}
	x := a.ensureWR()
	a.query = q
	if a.hub != nil {
		a.hub.RecordSearch(q, hub.Weread)
	}
	for len(x.stack) > 0 { // a search from a search's results takes their place
		a.wrPop()
	}
	p := &wrPage{title: "搜索", list: &wrList{query: q}}
	a.wrPush(x, p)
	a.wrLoadList(x, p.list)
}

func (a *app) wrLoadList(x *wrApp, l *wrList) {
	if l.loading || l.loaded && !l.more {
		return
	}
	l.loading, l.err = true, ""
	type page struct {
		books []weread.Book
		more  bool
	}
	from := l.next
	wrRun(a, x, func(ctx context.Context) (p page, err error) {
		if l.query != "" {
			p.books, p.more, err = x.client.Search(ctx, l.query, from)
		} else {
			p.books, p.more, err = x.client.ListBooks(ctx, l.from, from)
		}
		return p, err
	}, func(p page, err error) {
		l.loading = false
		if err != nil {
			l.err = wrErrText(err)
			return
		}
		l.loaded, l.more, l.next = true, p.more, from+len(p.books)
		for _, b := range p.books {
			if !slices.ContainsFunc(l.books, func(o weread.Book) bool { return o.ID == b.ID }) {
				l.books = append(l.books, b)
			}
		}
	})
}

// reading is 继续阅读, the latest first: the books read here, and those the
// account says were read on any device. Of a book in both, the later counts.
func (x *wrApp) reading() []weread.Book {
	byID := map[string]weread.Book{}
	for id, r := range x.hist.books {
		b := weread.Book{ID: id, Title: r.Title, Author: r.Author, Cover: r.Cover, ReadAt: r.At}
		if r.Chapter != "" {
			b.Note = "读到 " + r.Chapter
		}
		byID[id] = b
	}
	// This app's own report comes back a little later than the reading here.
	elsewhere := func(b weread.Book) {
		here, ok := byID[b.ID]
		if ok && !b.ReadAt.After(here.ReadAt.Add(wrProgressSlack)) {
			return
		}
		b.Title, b.Author, b.Cover = cmp.Or(b.Title, here.Title), cmp.Or(b.Author, here.Author), cmp.Or(b.Cover, here.Cover)
		if b.Title != "" {
			byID[b.ID] = b
		}
	}
	if x.home != nil {
		for _, b := range x.home.Shelf {
			if b.Reading() {
				elsewhere(b)
			}
		}
	}
	for _, b := range x.sync.books {
		elsewhere(b)
	}
	out := make([]weread.Book, 0, len(byID))
	for _, b := range byID {
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b weread.Book) int {
		return cmp.Or(b.ReadAt.Compare(a.ReadAt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (a *app) wrModalOpen() bool {
	return a.mode == modeWeread && a.wr != nil && (a.wr.login.open || a.wr.accountOpen)
}

func (a *app) wrEscape() {
	x := a.wr
	switch {
	case x == nil:
	case x.login.open:
		a.wrCloseLogin()
	case x.accountOpen:
		x.accountOpen = false
	case a.fqHosted():
		a.fqEscape() // its drawers first, then out of the book
		if !a.wrHasReader() {
			a.wrPop()
		}
	default:
		a.wrPop()
	}
}

// wrSuspend puts the mode away while another shows.
func (a *app) wrSuspend() {
	x := a.wr
	if x == nil {
		return
	}
	a.wrCloseLogin()
	x.accountOpen = false
	if p := x.top(); p != nil && p.reader() { // 番茄 may want the reader; wrReaderView opens the book again
		p.shown, p.opening = false, false
	}
	a.wrReleaseReader()
	x.img.clear()
}

func (a *app) wrClose() {
	if a.wr == nil {
		return
	}
	a.wrSuspend()
	a.wr.imgHC.CloseIdleConnections()
	a.wr = nil
}
