package weread

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Values the live web reader sent.
func TestSigning(t *testing.T) {
	for in, want := range map[string]string{
		"25802407": "832322d07189b6a783291eb",
		"53":       "d8232f00235d82c8d161fb2",
		"54":       "a6832360236a684eceeee20",
	} {
		if got := encodeE(in); got != want {
			t.Errorf("encodeE(%q) = %q, want %q", in, got, want)
		}
	}
	qs := sortedQS(map[string]string{
		"b": "832322d07189b6a783291eb", "c": "d8232f00235d82c8d161fb2",
		"r": "90345025", "st": "1", "ct": "1797435085",
		"ps": "9d2320107ab6ab14g01486c", "pc": "26732f707ab6ab14g01516c", "sc": "0",
	})
	if got := sign(qs); got != "a6287e40" {
		t.Errorf("sign = %q, want a6287e40", got)
	}
	if got := escapeComponent("a b!'()*~中"); got != "a%20b!'()*~%E4%B8%AD" {
		t.Errorf("escapeComponent = %q", got)
	}
}

// scramble is what the server does to a chapter: unscramble's inverse.
func scramble(text string) string {
	s := []byte(strings.TrimRight(base64.StdEncoding.EncodeToString([]byte(text)), "="))
	pos := swapPositions(string(s))
	for i := 1; i < len(pos); i += 2 {
		for j := range 2 {
			if x, y := pos[i]+j, pos[i-1]+j; x < len(s) && y < len(s) {
				s[x], s[y] = s[y], s[x]
			}
		}
	}
	return "P" + string(s)
}

func checked(body string) string { return strings.ToUpper(md5hex(body)) + body }

func TestUnscramble(t *testing.T) {
	for n := range 60 {
		want := strings.Repeat("天地玄黄 abc，", n)
		if got := unscramble(scramble(want)); got != want {
			t.Fatalf("%d: got %q, want %q", n, got, want)
		}
	}
	if checkedBody(checked("Pabc")) != "Pabc" || checkedBody(strings.Repeat("0", 32)+"Pabc") != "" {
		t.Error("checkedBody does not check")
	}
}

// A capture of a live chapter, which is a book's text and so not kept here:
// WEREAD_CAPTURE names a directory holding one.
func TestLiveCapture(t *testing.T) {
	dir := os.Getenv("WEREAD_CAPTURE")
	if dir == "" {
		t.Skip("no capture")
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	got := unscramble(read("chapter5_input.bin"))
	if got != read("chapter5_html.txt") {
		t.Fatal("text differs from the live reader's")
	}
	var want []string
	if err := json.Unmarshal([]byte(read("chapter5_paragraphs.json")), &want); err != nil {
		t.Fatal(err)
	}
	paras, images := parseChapter(got)
	if len(images) != 1 || images[0].Index != len(want) || images[0].Ratio != 1.441 || !slices.Equal(paras[:len(want)], want) {
		t.Fatalf("%d paragraphs (want %d), images %+v", len(paras), len(want), images)
	}
}

const chapterXHTML = `<?xml version="1.0"?><html><head><title/></head><body>
<div class="basemap"><img src="https://res.weread.qq.com/texture"/></div>
<h1 title="a>b">第一章&#12288;开始</h1>
<p>他姓<img class="s-pic" src="https://res.weread.qq.com/rare" data-ratio="1.1"/>，名某<img class="qqreader-footnote" src="../note.png"/>。</p>
<p/>
<div class="bodyPic"><img src="https://res.weread.qq.com/pic" data-w="600" data-ratio="0.5"/></div>
<p>最后一段&amp;完</p></body></html>`

func TestParseChapter(t *testing.T) {
	paras, images := parseChapter(chapterXHTML)
	wantParas := []string{"第一章　开始", "他姓" + InlineMark + "，名某。", "", "最后一段&完"}
	wantImages := []Image{
		{Index: 1, URL: "https://res.weread.qq.com/rare", Ratio: 1.1, Inline: true},
		{Index: 2, URL: "https://res.weread.qq.com/pic", Ratio: 0.5},
	}
	if !slices.Equal(paras, wantParas) {
		t.Errorf("paragraphs %q", paras)
	}
	if !reflect.DeepEqual(images, wantImages) {
		t.Errorf("images %+v", images)
	}
	offs, ends := paragraphSpans(chapterXHTML, paras, images, false)
	if !slices.IsSorted(offs) || offs[1] == offs[0] || offs[3] == offs[2] {
		t.Errorf("offsets %v", offs)
	}
	units := func(s string) int { return utf16Len(chapterXHTML[:strings.Index(chapterXHTML, s)]) }
	if want := []int{units("第一章"), units("他姓"), units("https://res.weread.qq.com/pic"), units("最后")}; !slices.Equal(offs, want) {
		t.Errorf("offsets %v, want %v", offs, want)
	}
	if want := []int{units("</h1>"), units("</p>\n<p/>"), 0, units("</p></body>")}; !slices.Equal(ends, want) {
		t.Errorf("ends %v, want %v", ends, want)
	}
	same := "<p>他说的第一句</p><p>他说的第一句，又说</p><p>他说的第一句。</p>"
	if got, _ := paragraphSpans(same, []string{"他说的第一句", "他说的第一句，又说", "他说的第一句。"}, nil, false); !slices.Equal(got, []int{3, 16, 32}) {
		t.Errorf("paragraphs that begin alike are at %v", got)
	}
	if got := paragraphAt(offs, offs[2]+3); got != 2 {
		t.Errorf("paragraphAt = %d, want 2", got)
	}
}

// site is a weread.qq.com with one book of three chapters, the last unbought.
type fakeSite struct {
	*httptest.Server
	key      atomic.Value // the session key it accepts
	renewals atomic.Int32
	read     atomic.Value // the last progress report
	ahead    atomic.Int64 // how far its clock is ahead of this computer's, in seconds
	empty    atomic.Int32 // how many more chapter answers hold nothing
	soldOut  atomic.Int32
}

func newFakeSite(t *testing.T) (*fakeSite, *Client) {
	t.Helper()
	f := &fakeSite{}
	f.key.Store("key-1")
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if ck, err := r.Cookie("wr_skey"); err != nil || ck.Value != f.key.Load() {
				answer(w, map[string]any{"errCode": codeExpired, "errMsg": "登录超时"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("POST /web/login/renewal", func(w http.ResponseWriter, r *http.Request) {
		f.renewals.Add(1)
		if _, err := r.Cookie("wr_rt"); err != nil {
			answer(w, map[string]any{"errCode": -2013})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "wr_skey", Value: f.key.Load().(string)})
		answer(w, map[string]any{"succ": 1})
	})
	mux.HandleFunc("POST /web/login/session/init", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		if p["rt"] == "refresh" && p["skey"] == f.key.Load() && fmt.Sprint(p["vid"]) == "777" {
			http.SetCookie(w, &http.Cookie{Name: "wr_rt", Value: "rt"})
		}
		answer(w, map[string]any{"success": 1})
	})
	mux.HandleFunc("GET /web/book/info", authed(func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"bookId": "42", "title": "测试书", "author": "某人", "cover": "//cdn.weread.qq.com/a/s_x.jpg", "format": "epub", "soldout": f.soldOut.Load()})
	}))
	mux.HandleFunc("POST /web/book/chapterInfos", authed(func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"data": []any{map[string]any{"bookId": "42", "updated": []any{
			map[string]any{"chapterUid": 11, "chapterIdx": 1, "title": "序"},
			map[string]any{"chapterUid": 12, "chapterIdx": 2, "title": "一"},
			map[string]any{"chapterUid": 13, "chapterIdx": 3, "title": "二"},
			map[string]any{"chapterUid": 14, "chapterIdx": 4, "title": "第二部", "wordCount": 3},
		}}}})
	}))
	mux.HandleFunc("POST /web/book/chapter/{part}", authed(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]string
		_ = json.NewDecoder(r.Body).Decode(&p)
		s := p["s"]
		delete(p, "s")
		if s != sign(sortedQS(p)) {
			answer(w, map[string]any{"errCode": -1})
			return
		}
		if ct, _ := strconv.ParseInt(p["ct"], 10, 64); ct > time.Now().Unix()+f.ahead.Load() || f.empty.Add(-1) >= 0 {
			fmt.Fprint(w, "{}")
			return
		}
		text := scramble(chapterXHTML)
		if p["c"] == encodeE("13") {
			text = scramble("只有开头的几行...")
		}
		if p["c"] == encodeE("14") {
			text = scramble("<html><body><div></div></body></html>")
		}
		n := len(text) / 3
		switch r.PathValue("part") {
		case "e_0":
			fmt.Fprint(w, checked(text[:n]))
		case "e_1":
			fmt.Fprint(w, checked(text[n:2*n]))
		default:
			fmt.Fprint(w, checked(text[2*n:]))
		}
	}))
	mux.HandleFunc("GET /web/getConfig", authed(func(w http.ResponseWriter, r *http.Request) { answer(w, map[string]any{"token": "tok"}) }))
	mux.HandleFunc("POST /web/book/read", authed(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		_ = d.Decode(&p)
		f.read.Store(p)
		answer(w, map[string]any{"succ": 1})
	}))
	mux.HandleFunc("GET /api/auth/getLoginInfo", func(w http.ResponseWriter, r *http.Request) {
		switch q := r.URL.Query(); {
		case q.Get("uid") == "slow":
			<-r.Context().Done()
		case q.Get("uid") == "gone":
			answer(w, map[string]any{"logicCode": "LOGIN_TIMEOUT"})
		case q.Get("otp") != "1234":
			answer(w, map[string]any{"logicCode": "NEED_OTP"})
		default:
			answer(w, map[string]any{"succeed": true, "webLoginVid": 777, "accessToken": f.key.Load(), "refreshToken": "refresh"})
		}
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(time.Duration(f.ahead.Load())*time.Second).UTC().Format(http.TimeFormat))
		mux.ServeHTTP(w, r)
	})
	c := New(Config{BaseURL: f.URL, SessionFile: filepath.Join(t.TempDir(), "weread", "session.json")})
	c.wait = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return f, c
}

func TestLogin(t *testing.T) {
	_, c := newFakeSite(t)
	ctx := t.Context()
	for _, tc := range []struct {
		uid, otp string
		want     LoginState
	}{{"slow", "", LoginWaiting}, {"gone", "", LoginExpired}, {"u", "", LoginNeedCode}, {"u", "1234", LoginDone}} {
		if got, err := c.PollLogin(ctx, tc.uid, tc.otp, 200*time.Millisecond); err != nil || got != tc.want {
			t.Errorf("%s/%s: %v, %v; want %v", tc.uid, tc.otp, got, err, tc.want)
		}
	}
	if !c.SignedIn() {
		t.Fatal("not signed in")
	}
	st, err := os.Stat(c.file)
	if err != nil || st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("session file %v, %v: want it its owner's alone", st, err)
	}
	if !New(Config{SessionFile: c.file}).SignedIn() {
		t.Error("the sign-in is not kept")
	}
	if err := c.SignOut(); err != nil || c.SignedIn() || New(Config{SessionFile: c.file}).SignedIn() {
		t.Errorf("signed out: %v", err)
	}
}

func TestLoginClosedMeanwhile(t *testing.T) {
	_, c := newFakeSite(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.PollLogin(ctx, "u", "1234", time.Second); !errors.Is(err, context.Canceled) || c.SignedIn() {
		t.Errorf("err %v, signed in %v", err, c.SignedIn())
	}
}

func TestReadAndReport(t *testing.T) {
	f, c := newFakeSite(t)
	ctx := t.Context()
	if _, err := c.Chapter(ctx, "42", 12); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	if err := c.signIn("777", "key-1"); err != nil {
		t.Fatal(err)
	}
	c.cookies["wr_rt"] = "rt"
	now := time.Unix(1797435085, 0)
	c.now = func() time.Time { return now }
	c.Opened("42")

	f.key.Store("key-2") // the key the client holds runs out
	ch, err := c.Chapter(ctx, "42", 12)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Prev != 11 || ch.Next != 13 || ch.Pos != 1 || ch.Title != "一" || len(ch.Paragraphs) != 4 || ch.Locked {
		t.Errorf("chapter %+v", ch)
	}
	if n := f.renewals.Load(); n != 1 {
		t.Errorf("renewed %d times", n)
	}
	if locked, err := c.Chapter(ctx, "42", 13); err != nil || !locked.Locked || len(locked.Paragraphs) != 1 {
		t.Errorf("unbought chapter %+v, %v", locked, err)
	}

	now = now.Add(90 * time.Second)
	f.key.Store("key-3") // and again, with all fragments asking at once
	if _, err := c.Chapter(ctx, "42", 11); err != nil {
		t.Fatal(err)
	}
	if n := f.renewals.Load(); n != 2 {
		t.Errorf("renewed %d times, want once for each key", n)
	}
	if err := c.SavePosition(ctx, "42", 12, 3); err != nil {
		t.Fatal(err)
	}
	p := f.read.Load().(map[string]any)
	num := func(k string) string { return fmt.Sprint(p[k]) }
	if num("ci") != "2" || num("rt") != "90" || num("pr") != "50" || num("co") != fmt.Sprint(ch.offsets[3]) || p["sm"] != "最后一段&完" {
		t.Errorf("report %v", p)
	}
	if num("sg") != sha256hex(num("ts")+num("rn")+"tok") {
		t.Error("report's token signature is off")
	}
	signed := map[string]string{}
	for k := range p {
		if k != "s" {
			signed[k] = num(k)
		}
	}
	if p["s"] != sign(sortedQS(signed)) {
		t.Error("report's signature is off")
	}
}

// WeRead answers every chapter empty when the time signed is ahead of its own
// clock: a computer whose clock is fast must not see them all as unbought.
func TestChapterOnAFastClock(t *testing.T) {
	for _, off := range []time.Duration{time.Hour, 10 * time.Second, 0, -time.Hour} {
		_, c := newFakeSite(t)
		if err := c.signIn("777", "key-1"); err != nil {
			t.Fatal(err)
		}
		c.now = func() time.Time { return time.Now().Add(off) }
		ch, err := c.Chapter(t.Context(), "42", 12)
		if err != nil || ch.Locked || len(ch.Paragraphs) != 4 {
			t.Errorf("clock %v off: %+v, %v", off, ch, err)
		}
	}
}

// A chapter that comes back empty, whole or in part, is asked for again, and
// only then taken for an unbought one.
func TestChapterAsksAgain(t *testing.T) {
	f, c := newFakeSite(t)
	if err := c.signIn("777", "key-1"); err != nil {
		t.Fatal(err)
	}
	for _, empty := range []int32{1, 3, 9} {
		f.empty.Store(empty)
		if ch, err := c.Chapter(t.Context(), "42", 12); err != nil || ch.Locked || len(ch.Paragraphs) != 4 {
			t.Errorf("%d empty answers: %+v, %v", empty, ch, err)
		}
	}
	f.empty.Store(1000)
	if ch, err := c.Chapter(t.Context(), "42", 12); err != nil || !ch.Locked || ch.Notice != LockedNotice {
		t.Errorf("always empty: %+v, %v", ch, err)
	}
	if n := 1000 - f.empty.Load(); n != 12 {
		t.Errorf("%d requests, want 4 tries of 3", n)
	}
	f.empty.Store(1000)
	ctx, cancel := context.WithCancel(t.Context())
	c.wait = func(ctx context.Context, _ time.Duration) error { cancel(); return ctx.Err() }
	if _, err := c.Chapter(ctx, "42", 12); !errors.Is(err, context.Canceled) {
		t.Errorf("closed while waiting: %v", err)
	}
}

func TestSoldOutAndTitlePage(t *testing.T) {
	f, c := newFakeSite(t)
	f.soldOut.Store(1)
	if err := c.signIn("777", "key-1"); err != nil {
		t.Fatal(err)
	}
	if ch, err := c.Chapter(t.Context(), "42", 13); err != nil || !ch.Locked || ch.Notice != SoldOutNotice {
		t.Errorf("sold out: %+v, %v", ch, err)
	}
	if ch, err := c.Chapter(t.Context(), "42", 14); err != nil || ch.Locked || !slices.Equal(ch.Paragraphs, []string{"第二部"}) {
		t.Errorf("title page: %+v, %v", ch, err)
	}
}

// An unbought txt chapter is a few lines ending in "...", far short of its
// words; a whole one may end so too.
func TestTxtTrial(t *testing.T) {
	text := scramble("开头的几行。\n然后就没有了...")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "t_0") {
			fmt.Fprint(w, checked(text[:9]))
		} else {
			fmt.Fprint(w, checked(text[9:]))
		}
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL})
	for words, locked := range map[int]bool{3000: true, 16: false, 0: false} {
		ch, err := c.loadText(t.Context(), "42", ChapterMeta{UID: 1, Words: words}, true)
		if err != nil || ch.Locked != locked || len(ch.Paragraphs) != 2 {
			t.Errorf("%d words: %+v, %v", words, ch, err)
		}
	}
}

// Recent is the site's 最近阅读 and the books read here, off the shelf, each at
// its latest progress; what only fills the site's row stays out.
func TestRecent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/storyfeed/getRecentBooks":
			fmt.Fprint(w, `{"items":[{"reason":"最近阅读","book":{"bookId":"p1","title":"手机读的"}},{"reason":"书架","book":{"bookId":"s1"}},{"reason":"","book":{"bookId":"x1","title":"推荐"}}]}`)
		case "/web/book/getProgress":
			switch id := r.URL.Query().Get("bookId"); id {
			case "p1", "h1":
				fmt.Fprint(w, `{"book":{"chapterUid":3,"progress":12,"updateTime":2000}}`)
			case "never":
				fmt.Fprint(w, `{}`)
			default:
				t.Errorf("asked for the progress of %s", id)
			}
		}
	}))
	defer srv.Close()
	got, err := New(Config{BaseURL: srv.URL}).Recent(t.Context(), []Book{{ID: "s1"}}, []string{"h1", "s1", "p1", "never"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(2000, 0)
	want := []Book{{ID: "p1", Title: "手机读的", Note: "已读 12%", Progress: 12, ReadAt: at}, {ID: "h1", Note: "已读 12%", Progress: 12, ReadAt: at}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestExpiredForGood(t *testing.T) {
	f, c := newFakeSite(t)
	_ = c.signIn("777", "old")
	if _, err := c.BookInfo(t.Context(), "42"); !errors.Is(err, ErrSignedOut) {
		t.Errorf("err %v, want ErrSignedOut", err)
	}
	if n := f.renewals.Load(); n != 1 {
		t.Errorf("tried to renew %d times", n)
	}
}

// Run with WEREAD_LIVE=1 to check the pages anyone may read against the site.
func TestLiveSignedOut(t *testing.T) {
	if os.Getenv("WEREAD_LIVE") == "" {
		t.Skip("set WEREAD_LIVE=1")
	}
	c := New(Config{})
	h, err := c.Home(t.Context())
	if err != nil || len(h.Hot) == 0 || len(h.Promo) == 0 || len(h.Ranks) != len(homeRanks) || len(h.Categories) < 20 {
		t.Fatalf("home %+v, %v", h, err)
	}
	for _, l := range []List{h.Ranks[0], h.Categories[0]} {
		if books, more, err := c.ListBooks(t.Context(), l, 20); err != nil || len(books) == 0 || !more {
			t.Errorf("%s: %d books, more %v, %v", l.Title, len(books), more, err)
		}
	}
	books, more, err := c.Search(t.Context(), "三体", 0)
	if err != nil || len(books) == 0 || !more || books[0].ID == "" || !strings.Contains(books[0].Cover, "/t6_") {
		t.Errorf("search %+v, %v, %v", books, more, err)
	}
	if uid, scan, err := c.StartLogin(t.Context()); err != nil || !strings.HasSuffix(scan, uid) {
		t.Errorf("login %q, %v", scan, err)
	}
	if _, err := c.BookInfo(t.Context(), books[0].ID); !errors.Is(err, ErrSignedOut) {
		t.Errorf("book signed out: %v", err)
	}
}

// A QR sign-in goes on once its session key has run out, 90 minutes later,
// also when WeRead takes the key's cookie back (upstream #1754).
func TestQRLoginOutlivesItsKey1754(t *testing.T) {
	f, c := newFakeSite(t)
	if st, err := c.PollLogin(t.Context(), "u", "1234", time.Second); st != LoginDone || err != nil {
		t.Fatal(st, err)
	}
	for i, drop := range []bool{false, true} {
		f.key.Store(fmt.Sprintf("key-%d", i+2))
		if drop {
			delete(c.cookies, "wr_skey")
		}
		if !c.SignedIn() {
			t.Fatalf("drop=%v: signed out", drop)
		}
		if _, err := c.Chapter(t.Context(), "42", 11); err != nil {
			t.Fatalf("drop=%v: %v", drop, err)
		}
	}
}
