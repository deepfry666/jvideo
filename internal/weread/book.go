package weread

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LockedNotice is what a chapter the reader has not bought says.
const LockedNotice = "这一章需要在微信读书里购买或开通会员后才能读"

// SoldOutNotice is what it says in a book taken off sale, which a membership
// does not open.
const SoldOutNotice = "这本书已在微信读书下架，没买过的章节开通会员也不能读，只能看试读"

// ChapterMeta is a chapter in a book's table of contents.
type ChapterMeta struct {
	UID   int
	Index int // WeRead's own number for it
	Title string
	Words int
}

// Chapter is a chapter's text. A locked one holds at most its preview.
type Chapter struct {
	UID        int
	Title      string
	Pos, Total int // its place in the table of contents, from 0
	Prev, Next int // the chapters beside it, 0 for none
	Paragraphs []string
	Images     []Image
	Locked     bool
	Notice     string // why it is locked
	offsets    []int
	ends       []int // past each paragraph's last character, 0 where that is not known
}

// Position is where a book was last read, on any device.
type Position struct {
	ChapterUID int
	Offset     int // into the chapter, in WeRead's units
	Progress   int // percent of the book, 0 for a txt book
	At         time.Time
}

// bookState is what the client knows of a book it opened.
type bookState struct {
	info     *Book
	format   string
	toc      []ChapterMeta
	texts    []*Chapter // the latest read, to place a paragraph in the chapter
	lastSent time.Time  // when its reading time was last counted from
}

const keptTexts = 6

func (c *Client) book(bookID string) *bookState {
	b := c.books[bookID]
	if b == nil {
		b = &bookState{}
		c.books[bookID] = b
	}
	return b
}

// BookInfo loads a book's title, author, cover and description.
func (c *Client) BookInfo(ctx context.Context, bookID string) (*Book, error) {
	c.mu.Lock()
	known := c.book(bookID).info
	c.mu.Unlock()
	if known != nil {
		return known, nil
	}
	var out struct {
		bookJSON
		Info *bookJSON `json:"bookInfo"`
	}
	if err := c.get(ctx, "/web/book/info", url.Values{"bookId": {bookID}}, &out); err != nil {
		return nil, err
	}
	b := out.bookJSON
	if b.BookID == "" && out.Info != nil {
		b = *out.Info
	}
	info := b.book()
	info.ID = bookID
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.book(bookID)
	st.info, st.format = &info, firstNonEmpty(b.Format, "epub")
	return &info, nil
}

// Contents loads a book's table of contents.
func (c *Client) Contents(ctx context.Context, bookID string) ([]ChapterMeta, error) {
	var out struct {
		Data []struct {
			BookID  id `json:"bookId"`
			Updated []struct {
				UID   int    `json:"chapterUid"`
				Index int    `json:"chapterIdx"`
				Title string `json:"title"`
				Words int    `json:"wordCount"`
			} `json:"updated"`
		} `json:"data"`
	}
	body := map[string]any{"bookIds": []string{bookID}, "synckeys": []int{0}, "teenmode": 0}
	if err := c.post(ctx, "/web/book/chapterInfos", body, &out); err != nil {
		return nil, err
	}
	var toc []ChapterMeta
	for i, d := range out.Data {
		if d.BookID.String() != bookID && i != len(out.Data)-1 {
			continue
		}
		for n, ch := range d.Updated {
			m := ChapterMeta{UID: ch.UID, Index: ch.Index, Title: strings.TrimSpace(ch.Title), Words: ch.Words}
			if m.Index == 0 {
				m.Index = n + 1
			}
			if m.Title == "" {
				m.Title = fmt.Sprintf("第 %d 章", n+1)
			}
			toc = append(toc, m)
		}
		break
	}
	if len(toc) == 0 {
		return nil, errors.New("这本书没有可以阅读的目录")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.book(bookID).toc = toc
	return toc, nil
}

// place finds a chapter in the table of contents, loading that when it is
// not known or lacks the chapter.
func (c *Client) place(ctx context.Context, bookID string, uid int) (toc []ChapterMeta, at int, err error) {
	find := func() int {
		for i, ch := range toc {
			if ch.UID == uid {
				return i
			}
		}
		return -1
	}
	c.mu.Lock()
	toc = c.book(bookID).toc
	c.mu.Unlock()
	if at = find(); at >= 0 {
		return toc, at, nil
	}
	if toc, err = c.Contents(ctx, bookID); err != nil {
		return nil, 0, err
	}
	if at = find(); at < 0 {
		return nil, 0, errors.New("目录里没有这一章")
	}
	return toc, at, nil
}

// Opened starts counting the time a book is read from now.
func (c *Client) Opened(bookID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.book(bookID).lastSent = c.now()
}

// Chapter loads a chapter's text.
func (c *Client) Chapter(ctx context.Context, bookID string, uid int) (*Chapter, error) {
	toc, at, err := c.place(ctx, bookID, uid)
	if err != nil {
		return nil, err
	}
	info, err := c.BookInfo(ctx, bookID) // for its format too
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	txt := c.book(bookID).format == "txt"
	c.mu.Unlock()
	ch, err := c.loadText(ctx, bookID, toc[at], txt)
	if err != nil {
		return nil, err
	}
	ch.UID, ch.Title, ch.Pos, ch.Total = uid, toc[at].Title, at, len(toc)
	if at > 0 {
		ch.Prev = toc[at-1].UID
	}
	if at+1 < len(toc) {
		ch.Next = toc[at+1].UID
	}
	if ch.Locked {
		ch.Notice = LockedNotice
		if info.SoldOut {
			ch.Notice = SoldOutNotice
		}
	} else {
		c.mu.Lock()
		defer c.mu.Unlock()
		b := c.book(bookID)
		texts := []*Chapter{ch}
		for _, t := range b.texts {
			if t.UID != uid && len(texts) < keptTexts {
				texts = append(texts, t)
			}
		}
		b.texts = texts
	}
	return ch, nil
}

// chapterWaits is how long to wait before each further try of a chapter:
// about a quarter of WeRead's answers come back empty, free chapters too, in
// runs that asking again at once does not get past (upstream 1334f54).
var chapterWaits = []time.Duration{300 * time.Millisecond, 700 * time.Millisecond, 1500 * time.Millisecond}

// loadText fetches a chapter's fragments and puts its text together.
func (c *Client) loadText(ctx context.Context, bookID string, meta ChapterMeta, txt bool) (*Chapter, error) {
	parts := []string{"e_0", "e_1", "e_3"} // e_2 is the stylesheet
	if txt {
		parts = []string{"t_0", "t_1"}
	}
	page := "/web/reader/" + encodeE(bookID)
	var source string
	for renewed, tries := false, 0; ; {
		key := c.sessionKey()
		bodies := make([]string, len(parts))
		errs := make([]error, len(parts))
		var wg sync.WaitGroup
		for i, part := range parts {
			wg.Go(func() {
				bodies[i], errs[i] = c.do(ctx, http.MethodPost, "/web/book/chapter/"+part, fragmentParams(bookID, meta.UID, c.serverNow().Unix()), site+page)
			})
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		joined, code, missing := "", 0, false
		for _, b := range bodies {
			text, ec, err := fragment(b)
			if err != nil {
				return nil, err
			}
			joined += text
			missing = missing || text == ""
			if code == 0 {
				code = ec
			}
		}
		if code == 0 && missing && tries < len(chapterWaits) {
			// Without one part the rest is half a chapter or garbage.
			if err := c.wait(ctx, chapterWaits[tries]); err != nil {
				return nil, err
			}
			tries++
			continue
		}
		if code == 0 {
			source = unscramble(joined)
			break
		}
		if !expired(code) {
			return nil, &APIError{Code: code}
		}
		if renewed {
			return nil, ErrSignedOut
		}
		renewed = true
		if err := c.renew(ctx, page, key); err != nil {
			return nil, err
		}
	}

	ch := &Chapter{}
	switch {
	case source == "": // nothing at all: not bought
		ch.Locked = true
	case txt && strings.HasSuffix(trim(source), "...") && utf16Len(source) < meta.Words/2:
		// An unbought txt chapter is a few lines of it (176 words of 3078).
		ch.Locked, ch.Paragraphs = true, splitLines(source)
	case txt:
		ch.Paragraphs = splitLines(source)
	case !strings.Contains(source, "<"): // a few lines of plain text: the preview
		ch.Locked, ch.Paragraphs = true, splitLines(source)
	default:
		ch.Paragraphs, ch.Images = parseChapter(source)
	}
	if len(ch.Paragraphs) == 0 && !ch.Locked {
		ch.Paragraphs = []string{"（本章没有文字）"}
		if meta.Words <= 20 && meta.Title != "" { // a part's title page
			ch.Paragraphs[0] = meta.Title
		}
	}
	ch.offsets, ch.ends = paragraphSpans(source, ch.Paragraphs, ch.Images, txt || ch.Locked)
	return ch, nil
}

// fragment reads one answer of a chapter: its checked payload, or the error
// code it holds instead. {} is a fragment with nothing in it.
func fragment(raw string) (body string, code int, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return "", 0, nil
	}
	if raw[0] == '{' {
		var st status
		if json.Unmarshal([]byte(raw), &st) == nil && st.ErrCode != 0 {
			return "", st.ErrCode, nil
		}
		return "", 0, errors.New("微信读书返回了无法识别的正文")
	}
	if body = checkedBody(raw); body == "" {
		return "", 0, errors.New("正文校验失败，请重试")
	}
	return body, 0, nil
}

// LastPosition asks where a book was last read, nil when it never was.
func (c *Client) LastPosition(ctx context.Context, bookID string) (*Position, error) {
	var out struct {
		Book *struct {
			UID      int     `json:"chapterUid"`
			Offset   int     `json:"chapterOffset"`
			Progress float64 `json:"progress"`
			At       int64   `json:"updateTime"`
		} `json:"book"`
	}
	if err := c.get(ctx, "/web/book/getProgress", url.Values{"bookId": {bookID}}, &out); err != nil {
		return nil, err
	}
	if out.Book == nil || out.Book.UID == 0 {
		return nil, nil
	}
	p := &Position{ChapterUID: out.Book.UID, Offset: out.Book.Offset, Progress: int(out.Book.Progress)}
	if out.Book.At > 0 {
		p.At = time.Unix(out.Book.At, 0)
	}
	return p, nil
}

// ParagraphAt is the paragraph of ch a position's offset falls in.
func (ch *Chapter) ParagraphAt(offset int) int { return paragraphAt(ch.offsets, offset) }

// text is a chapter as it was read, loading it when it was read from the
// reader's own cache: only WeRead's text places a paragraph.
func (c *Client) text(ctx context.Context, bookID string, uid int) (*Chapter, error) {
	c.mu.Lock()
	for _, t := range c.book(bookID).texts {
		if t.UID == uid {
			c.mu.Unlock()
			return t, nil
		}
	}
	c.mu.Unlock()
	return c.Chapter(ctx, bookID, uid)
}

// maxReadTime caps what one report counts: longer is a window left open.
const maxReadTime = 30 * time.Minute

// SavePosition reports the paragraph of a chapter being read, and the time
// read since the last report, to the account.
func (c *Client) SavePosition(ctx context.Context, bookID string, uid, paragraph int) error {
	if !c.SignedIn() {
		return ErrSignedOut
	}
	toc, at, err := c.place(ctx, bookID, uid)
	if err != nil {
		return err
	}
	ch, err := c.text(ctx, bookID, uid)
	if err != nil {
		return err
	}
	if ch.Locked {
		return nil
	}
	token, err := c.readerToken(ctx)
	if err != nil {
		return err
	}

	now := c.now()
	c.mu.Lock()
	b := c.book(bookID)
	since := b.lastSent
	b.lastSent = now
	c.mu.Unlock()
	read := time.Duration(0)
	if !since.IsZero() {
		read = min(maxReadTime, max(0, now.Sub(since)))
	}

	p := max(0, min(paragraph, len(ch.Paragraphs)-1))
	within := 0.0
	if len(ch.Paragraphs) > 1 {
		within = float64(p) / float64(len(ch.Paragraphs)-1)
	}
	signedAt := c.serverNow()
	ms, ts, rn := signedAt.UnixMilli(), strconv.FormatInt(signedAt.Unix(), 10), rand.IntN(1000)
	body := map[string]any{
		"appId": appID(userAgent), "b": encodeE(bookID), "c": encodeE(strconv.Itoa(uid)),
		"ci": toc[at].Index, "co": ch.offsets[p], "sm": utf16Prefix(strings.Join(ch.Paragraphs[p:], ""), 20),
		"pr": int(math.Round(100 * (float64(at) + within) / float64(len(toc)))),
		"rt": int(read.Seconds()), "ts": ms, "rn": rn, "sg": sha256hex(fmt.Sprint(ms) + strconv.Itoa(rn) + token),
		"ct": signedAt.Unix(), "ps": encodeE(ts), "pc": encodeE(ts),
	}
	signed := make(map[string]string, len(body))
	for k, v := range body {
		signed[k] = fmt.Sprint(v)
	}
	body["s"] = sign(sortedQS(signed))
	var out struct {
		Succ flag `json:"succ"`
	}
	if err = c.post(ctx, "/web/book/read", body, &out); err == nil && !bool(out.Succ) {
		err = errors.New("微信读书没有接受这次阅读进度")
	}
	if err != nil {
		c.mu.Lock()
		if c.token == token {
			c.token = "" // it may be what was refused
		}
		if b.lastSent.Equal(now) {
			b.lastSent = since // the next report counts this time too
		}
		c.mu.Unlock()
	}
	return err
}

func (c *Client) readerToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	token, epoch := c.token, c.epoch
	c.mu.Unlock()
	if token != "" {
		return token, nil
	}
	var out struct {
		Token string `json:"token"`
		Data  struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/web/getConfig", nil, &out); err != nil {
		return "", err
	}
	token = firstNonEmpty(out.Token, out.Data.Token)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch == epoch {
		c.token = token
	}
	return token, nil
}
