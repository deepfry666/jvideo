package weread

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Book is a book in a list: on the shelf, in a ranking, or found by a search.
type Book struct {
	ID, Title, Author, Cover string
	Intro                    string
	Note                     string    // what the list says of it: its rating, readers or category
	Progress                 int       // percent read, on the shelf
	ReadAt                   time.Time // last read on any device, on the shelf
	Finished                 bool      // the book is complete
	SoldOut                  bool      // taken off sale: members too read only what they bought
}

// Reading reports whether the book is begun and not done.
func (b Book) Reading() bool { return b.Progress > 0 && b.Progress < 100 }

// id reads an identifier WeRead gives as a string in one place and as a
// number in the next.
type id string

func (v *id) UnmarshalJSON(b []byte) error {
	*v = id(strings.Trim(string(b), `"`))
	if *v == "null" {
		*v = ""
	}
	return nil
}

func (v id) String() string { return string(v) }

// flag reads a yes or no given as a boolean or as 0 and 1.
type flag bool

func (v *flag) UnmarshalJSON(b []byte) error {
	s := string(b)
	*v = flag(s != "false" && s != "0" && s != "null" && s != `""`)
	return nil
}

type bookJSON struct {
	BookID          id      `json:"bookId"`
	Title           string  `json:"title"`
	Author          string  `json:"author"`
	Cover           string  `json:"cover"`
	Intro           string  `json:"intro"`
	Category        string  `json:"category"`
	Format          string  `json:"format"`
	Finished        flag    `json:"finished"`
	SoldOut         int     `json:"soldout"`
	LPushName       string  `json:"lPushName"`
	NewRating       float64 `json:"newRating"`
	NewRatingDetail struct {
		Title string `json:"title"`
	} `json:"newRatingDetail"`
}

// entryJSON is a list's entry: a book, or one wrapped in bookInfo.
type entryJSON struct {
	bookJSON
	BookInfo     *bookJSON `json:"bookInfo"`
	ReadingCount int       `json:"readingCount"`
}

var smallCover = regexp.MustCompile(`/s_([^/]+)$`)

// coverURL is a cover's address in the size a card needs: lists give s_.
func coverURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	return smallCover.ReplaceAllString(raw, "/t6_$1")
}

func (b bookJSON) book() Book {
	return Book{
		ID: b.BookID.String(), Title: strings.TrimSpace(b.Title), Author: strings.TrimSpace(b.Author),
		Cover: coverURL(b.Cover), Intro: strings.TrimSpace(b.Intro), Finished: bool(b.Finished),
		SoldOut: b.SoldOut == 1 || b.SoldOut == 2,
	}
}

func entries(list []entryJSON, note func(entryJSON, bookJSON) string) []Book {
	var out []Book
	for _, e := range list {
		b := e.bookJSON
		if e.BookInfo != nil {
			b = *e.BookInfo
		}
		if b.BookID == "" {
			continue
		}
		book := b.book()
		book.Note = strings.TrimSpace(note(e, b))
		out = append(out, book)
	}
	return out
}

func ratingNote(b bookJSON) string {
	if b.NewRating <= 0 {
		return ""
	}
	return fmt.Sprintf("推荐值 %.1f%%", b.NewRating/10)
}

func rankNote(e entryJSON, b bookJSON) string {
	switch n := e.ReadingCount; {
	case b.NewRating > 0:
		return ratingNote(b)
	case n >= 10000:
		return fmt.Sprintf("%.1f 万人在读", float64(n)/10000)
	case n > 0:
		return fmt.Sprintf("%d 人在读", n)
	}
	return ""
}

// List is a ranking or a category: a few books of it on the home page, all
// of them through ListBooks.
type List struct {
	ID, Title, Cover string
	Rank             bool
	Count            int
	Books            []Book
}

// Home is the home page. Shelf is empty when signed out.
type Home struct {
	Hot        []Book // the most searched
	Shelf      []Book
	Promo      []Book // 猜你喜欢
	Ranks      []List
	Categories []List
}

// The rankings the home page shows, in order.
var homeRanks = []struct{ id, title string }{
	{"rising", "飙升榜"}, {"newbook", "新书榜"}, {"all", "总榜"}, {"newrating_publish", "神作榜"},
}

// Home loads the home page. A part that fails is left out; it errs only
// when none loads.
func (c *Client) Home(ctx context.Context) (*Home, error) {
	var (
		h    Home
		errs [3]error
		wg   sync.WaitGroup
	)
	wg.Go(func() { errs[0] = c.loadRanks(ctx, &h) })
	wg.Go(func() { h.Promo, errs[1] = c.promo(ctx) })
	wg.Go(func() {
		if !c.SignedIn() {
			errs[2] = ErrSignedOut
			return
		}
		h.Shelf, errs[2] = c.Shelf(ctx)
	})
	wg.Wait()
	if errs[0] != nil && errs[1] != nil && errs[2] != nil {
		return nil, errs[0]
	}
	return &h, nil
}

func (c *Client) loadRanks(ctx context.Context, h *Home) error {
	type category struct {
		ID         id          `json:"CategoryId"`
		Title      string      `json:"title"`
		Rank       int         `json:"rank"`
		TotalCount int         `json:"totalCount"`
		Covers     []string    `json:"covers"`
		Books      []entryJSON `json:"lectureBooks"`
	}
	var out struct {
		Data []struct {
			category
			Categories []category `json:"categories"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/api/rank/indexPage", nil, &out); err != nil {
		return err
	}
	ranks := map[string][]Book{}
	for _, g := range out.Data {
		cats := g.Categories
		if cats == nil {
			cats = []category{g.category}
		}
		for _, cat := range cats {
			switch {
			case cat.ID == "":
			case len(cat.Books) > 0:
				ranks[cat.ID.String()] = entries(cat.Books, rankNote)
			case cat.Rank == 0 && cat.Title != "":
				l := List{ID: cat.ID.String(), Title: cat.Title, Count: cat.TotalCount}
				if len(cat.Covers) > 0 {
					l.Cover = coverURL(cat.Covers[0])
				}
				h.Categories = append(h.Categories, l)
			}
		}
	}
	h.Hot = ranks["hot_search"]
	for _, r := range homeRanks {
		if books := ranks[r.id]; len(books) > 0 {
			h.Ranks = append(h.Ranks, List{ID: r.id, Title: r.title, Rank: true, Books: books})
		}
	}
	return nil
}

func (c *Client) promo(ctx context.Context) ([]Book, error) {
	c.mu.Lock()
	if c.guestID == "" {
		c.guestID = strconv.FormatInt(1e10+rand.Int64N(9e9), 10)
	}
	guest := c.guestID
	c.mu.Unlock()
	var out struct {
		Books []entryJSON `json:"books"`
	}
	err := c.get(ctx, "/api/promo/list", url.Values{"promoGuestId": {guest}, "type": {"recommend_web"}, "count": {"12"}}, &out)
	return entries(out.Books, func(_ entryJSON, b bookJSON) string { return firstNonEmpty(b.LPushName, ratingNote(b)) }), err
}

// ListBooks loads a ranking's or category's books from offset on.
func (c *Client) ListBooks(ctx context.Context, l List, offset int) (books []Book, more bool, err error) {
	q := url.Values{"maxIndex": {strconv.Itoa(offset)}}
	if l.Rank {
		q.Set("rank", "1")
	}
	var out struct {
		Books   []entryJSON `json:"books"`
		HasMore flag        `json:"hasMore"`
	}
	if err := c.get(ctx, "/web/bookListInCategory/"+url.PathEscape(l.ID), q, &out); err != nil {
		return nil, false, err
	}
	books = entries(out.Books, rankNote)
	return books, bool(out.HasMore) && len(books) > 0, nil
}

// Shelf loads the shelf, the books being read first.
func (c *Client) Shelf(ctx context.Context) ([]Book, error) {
	var out struct {
		Books    []bookJSON `json:"books"`
		Progress []struct {
			BookID     id      `json:"bookId"`
			Progress   float64 `json:"progress"`
			UpdateTime int64   `json:"updateTime"`
		} `json:"bookProgress"`
	}
	if err := c.get(ctx, "/web/shelf/sync", url.Values{"synckey": {"0"}, "teenmode": {"0"}, "lm": {"0"}, "lecture": {"0"}}, &out); err != nil {
		return nil, err
	}
	var reading, rest []Book
	for _, bj := range out.Books {
		b := bj.book()
		if b.ID == "" {
			continue
		}
		for _, p := range out.Progress {
			if p.BookID == bj.BookID {
				b.Progress = int(p.Progress)
				if p.UpdateTime > 0 {
					b.ReadAt = time.Unix(p.UpdateTime, 0)
				}
			}
		}
		if b.Reading() {
			b.Note = fmt.Sprintf("已读 %d%%", b.Progress)
			reading = append(reading, b)
			continue
		}
		if b.Progress >= 100 {
			b.Note = "已读完"
		}
		rest = append(rest, b)
	}
	return append(reading, rest...), nil
}

// recentChecks is how many books at most Recent asks the progress of.
const recentChecks = 10

// Recent is the reading done off the shelf, on any device: the books the
// site's own 继续阅读 says were read lately, and those in read, each with its
// latest progress. A book without a title is one of read's.
func (c *Client) Recent(ctx context.Context, shelf []Book, read []string) ([]Book, error) {
	var out struct {
		Items []struct {
			Reason string   `json:"reason"`
			Book   bookJSON `json:"book"`
		} `json:"items"`
	}
	err := c.get(ctx, "/api/storyfeed/getRecentBooks", url.Values{"count": {"50"}}, &out)
	if errors.Is(err, ErrSignedOut) {
		return nil, err
	}
	seen := map[string]bool{"": true}
	for _, b := range shelf {
		seen[b.ID] = true
	}
	var books []Book
	add := func(b Book) {
		if !seen[b.ID] && len(books) < recentChecks {
			seen[b.ID] = true
			books = append(books, b)
		}
	}
	for _, it := range out.Items {
		if it.Reason == "最近阅读" { // the others are on the shelf or fill the row
			add(it.Book.book())
		}
	}
	for _, id := range read {
		add(Book{ID: id})
	}
	var wg sync.WaitGroup
	for i := range books {
		wg.Go(func() {
			b := &books[i]
			pos, err := c.LastPosition(ctx, b.ID)
			if err != nil || pos == nil {
				return
			}
			b.Progress, b.ReadAt = pos.Progress, pos.At
			if b.Progress > 0 {
				b.Note = fmt.Sprintf("已读 %d%%", b.Progress)
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(books, func(b Book) bool { return b.ReadAt.IsZero() }), err
}

const searchPage = 20

// Search finds books from offset on. It works signed out.
func (c *Client) Search(ctx context.Context, query string, offset int) (books []Book, more bool, err error) {
	var out struct {
		Books []entryJSON `json:"books"`
	}
	// keyword, not query: with query the answer is always empty.
	q := url.Values{"keyword": {query}, "maxIdx": {strconv.Itoa(offset)}, "fragmentSize": {"120"}, "count": {strconv.Itoa(searchPage)}}
	if err := c.get(ctx, "/web/search/global", q, &out); err != nil {
		return nil, false, err
	}
	books = entries(out.Books, func(_ entryJSON, b bookJSON) string { return b.Category })
	return books, len(out.Books) >= searchPage, nil
}

// User is the signed-in account.
type User struct{ ID, Name, Avatar string }

// User asks whose sign-in this is.
func (c *Client) User(ctx context.Context) (*User, error) {
	c.mu.Lock()
	vid := c.cookies["wr_vid"]
	c.mu.Unlock()
	if vid == "" {
		return nil, ErrSignedOut
	}
	var out struct {
		Name   string `json:"name"`
		Avatar string `json:"avatar"`
	}
	if err := c.get(ctx, "/web/user", url.Values{"userVid": {vid}}, &out); err != nil {
		return nil, err
	}
	return &User{ID: vid, Name: out.Name, Avatar: out.Avatar}, nil
}

// LoginTTL is how long a sign-in code waits to be scanned.
const LoginTTL = 55 * time.Second

// LoginState is where a QR sign-in stands.
type LoginState int

const (
	LoginWaiting  LoginState = iota
	LoginNeedCode            // the phone shows a code to type in here
	LoginDone
	LoginExpired
)

// StartLogin begins a QR sign-in: scan is what the QR code holds.
func (c *Client) StartLogin(ctx context.Context) (uid, scan string, err error) {
	var out struct {
		UID string `json:"uid"`
	}
	if err := c.get(ctx, "/api/auth/getLoginUid", nil, &out); err != nil {
		return "", "", err
	}
	if out.UID == "" {
		return "", "", errors.New("获取登录二维码失败")
	}
	return out.UID, site + "/web/confirm?uid=" + url.QueryEscape(out.UID), nil
}

// PollLogin waits up to wait for the code to be confirmed, and keeps the
// sign-in once it is. otp is the code LoginNeedCode asked for.
func (c *Client) PollLogin(ctx context.Context, uid, otp string, wait time.Duration) (LoginState, error) {
	pctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var out struct {
		Succeed   flag   `json:"succeed"`
		LogicCode string `json:"logicCode"`
		VID       id     `json:"webLoginVid"`
		Token     string `json:"accessToken"`
		Refresh   string `json:"refreshToken"`
	}
	err := c.get(pctx, "/api/auth/getLoginInfo", url.Values{"uid": {uid}, "otp": {otp}}, &out)
	switch {
	case ctx.Err() != nil: // a dialog closed meanwhile signs nobody in
		return LoginWaiting, ctx.Err()
	case err != nil && pctx.Err() != nil:
		return LoginWaiting, nil // the server holds the request until something happens
	case err != nil:
		return LoginWaiting, err
	case bool(out.Succeed) && out.VID != "" && out.Token != "":
		if err := c.signIn(out.VID.String(), out.Token); err != nil {
			return LoginDone, err
		}
		c.keepRefresh(ctx, out.VID.String(), out.Token, out.Refresh)
		return LoginDone, nil
	}
	switch out.LogicCode {
	case "LOGIN_TIMEOUT":
		return LoginExpired, nil
	case "NEED_OTP":
		return LoginNeedCode, nil
	}
	return LoginWaiting, nil
}

// Review is a reader's review of a book.
type Review struct {
	ID, Author, Avatar, Text string
	Rating                   string // 推荐, 一般, 不行, or "" for none
	At                       time.Time
	Likes                    int
}

const reviewPage = 20

// Reviews loads a book's reviews, newest first, from offset on; next is the
// offset of the page after, 0 at the end.
func (c *Client) Reviews(ctx context.Context, bookID string, offset int) (reviews []Review, next int, err error) {
	if !c.SignedIn() {
		return nil, 0, ErrSignedOut // answered with nothing, as if there were none
	}
	var out struct {
		Reviews []struct {
			ID     id  `json:"reviewId"`
			Likes  int `json:"likesCount"`
			Review struct {
				Content string `json:"content"`
				Rating  int    `json:"newRatingLevel"`
				At      int64  `json:"createTime"`
				Author  struct {
					Name   string `json:"name"`
					Avatar string `json:"avatar"`
				} `json:"author"`
			} `json:"review"`
		} `json:"reviews"`
	}
	q := url.Values{
		"bookId": {bookID}, "listType": {"3"}, "listMode": {"2"}, "synckey": {"0"},
		"maxIdx": {strconv.Itoa(offset)}, "count": {strconv.Itoa(reviewPage)},
	}
	if err := c.get(ctx, "/web/review/list", q, &out); err != nil {
		return nil, 0, err
	}
	// The answer holds the first offset+count reviews, not the page alone.
	for _, r := range out.Reviews[min(offset, len(out.Reviews)):] {
		text := trim(r.Review.Content)
		if text == "" {
			continue
		}
		rv := Review{ID: r.ID.String(), Author: r.Review.Author.Name, Avatar: r.Review.Author.Avatar, Text: text, Likes: r.Likes}
		if n := r.Review.Rating; n >= 1 && n <= 3 {
			rv.Rating = [...]string{"推荐", "一般", "不行"}[n-1]
		}
		if r.Review.At > 0 {
			rv.At = time.Unix(r.Review.At, 0)
		}
		reviews = append(reviews, rv)
	}
	if len(out.Reviews) >= offset+reviewPage {
		next = offset + reviewPage
	}
	return reviews, next, nil
}
