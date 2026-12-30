package app

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/weread"
)

// offlineWRClient reaches nothing.
func offlineWRClient(cfg weread.Config) *weread.Client {
	cfg.HTTPClient = &http.Client{Transport: fqOfflineRoundTripper{}}
	return weread.New(cfg)
}

// wrScramble encodes a chapter as weread.qq.com does.
func wrScramble(text string) string {
	s := []byte(base64.RawStdEncoding.EncodeToString([]byte(text)))
	digits := ""
	for i := len(s) - 1; i > len(s)-5; i-- {
		v, _ := strconv.ParseInt(strconv.FormatInt(int64(s[i]), 2), 4, 64)
		digits += strconv.FormatInt(v, 10)
	}
	limit := len(s) - 6
	w := len(strconv.Itoa(limit))
	var pos []int
	for off := 0; len(pos) < 10 && off+w < len(digits); off += w {
		for _, at := range []int{off, off + 1} {
			v, _ := strconv.Atoi(digits[at:min(len(digits), at+w)])
			pos = append(pos, v%limit)
		}
	}
	for i := 1; i < len(pos); i += 2 {
		for j := range 2 {
			x, y := pos[i]+j, pos[i-1]+j
			s[x], s[y] = s[y], s[x]
		}
	}
	body := "P" + string(s)
	sum := md5.Sum([]byte(body))
	return strings.ToUpper(hex.EncodeToString(sum[:])) + body
}

// wrSite is a weread.qq.com with a shelf of one book, left in its second
// chapter on another device.
type wrSite struct {
	mu      sync.Mutex
	at      int64 // when it was last read there
	chapter int   // where
	recent  bool  // 最近阅读 has a book off the shelf
	length  int   // the book's chapters
	reports []map[string]any
	notes   []map[string]any // highlights and thoughts
	made    int
	refuse  bool // of what is added
}

func (s *wrSite) reported() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.reports...)
}

func wrChapterText(n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<html><body><h1>第%d章标题</h1>", n)
	for i := range 30 {
		fmt.Fprintf(&b, "<p>第%d章的第%d段，写了一些字。</p>", n, i)
	}
	return b.String() + "</body></html>"
}

func newWRTestApp(t *testing.T) (*app, *ui.Tester, *wrSite) {
	t.Helper()
	site := &wrSite{at: time.Now().Add(-time.Hour).Unix(), chapter: 2, length: 3}
	answer := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	book := map[string]any{"bookId": "42", "title": "测试之书", "author": "某作者", "format": "epub"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/rank/indexPage", func(w http.ResponseWriter, r *http.Request) {
		hot := map[string]any{"CategoryId": "hot_search", "title": "热搜榜", "lectureBooks": []any{map[string]any{"bookInfo": map[string]any{"bookId": "7", "title": "热搜之书"}}}}
		rise := map[string]any{"CategoryId": "rising", "title": "飙升", "lectureBooks": []any{map[string]any{"bookInfo": map[string]any{"bookId": "8", "title": "飙升之书", "newRating": 912}}}}
		cat := map[string]any{"CategoryId": "300000", "title": "文学", "rank": 0, "totalCount": 5}
		answer(w, map[string]any{"data": []any{map[string]any{"categories": []any{hot, rise, cat}}}})
	})
	mux.HandleFunc("GET /api/promo/list", func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"books": []any{map[string]any{"bookId": "9", "title": "推荐之书"}}})
	})
	mux.HandleFunc("GET /web/bookListInCategory/300000", func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"books": []any{map[string]any{"bookInfo": map[string]any{"bookId": "10", "title": "文学之书"}}}, "hasMore": 0})
	})
	mux.HandleFunc("GET /web/search/global", func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"books": []any{map[string]any{"bookInfo": map[string]any{"bookId": "11", "title": "搜到：" + r.URL.Query().Get("keyword")}}}})
	})
	mux.HandleFunc("GET /api/auth/getLoginUid", func(w http.ResponseWriter, r *http.Request) { answer(w, map[string]any{"uid": "u"}) })
	mux.HandleFunc("GET /api/auth/getLoginInfo", func(w http.ResponseWriter, r *http.Request) {
		answer(w, map[string]any{"succeed": true, "webLoginVid": 777, "accessToken": "key"})
	})
	authed := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if ck, err := r.Cookie("wr_skey"); err != nil || ck.Value != "key" {
				answer(w, map[string]any{"errCode": -2010, "errMsg": "用户不存在"})
				return
			}
			h(w, r)
		})
	}
	authed("GET /web/user", func(w http.ResponseWriter, r *http.Request) { answer(w, map[string]any{"name": "读书人"}) })
	authed("GET /web/shelf/sync", func(w http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		defer site.mu.Unlock()
		answer(w, map[string]any{"books": []any{book}, "bookProgress": []any{map[string]any{"bookId": "42", "progress": 40, "updateTime": site.at}}})
	})
	authed("GET /web/book/info", func(w http.ResponseWriter, r *http.Request) { answer(w, book) })
	authed("POST /web/book/chapterInfos", func(w http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		defer site.mu.Unlock()
		var toc []any
		for i := 1; i <= site.length; i++ {
			toc = append(toc, map[string]any{"chapterUid": i, "chapterIdx": i, "title": fmt.Sprintf("目录第%d章", i)})
		}
		answer(w, map[string]any{"data": []any{map[string]any{"bookId": "42", "updated": toc}}})
	})
	authed("GET /web/book/getProgress", func(w http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		defer site.mu.Unlock()
		text := wrChapterText(site.chapter)
		off := len([]rune(text[:strings.Index(text, fmt.Sprintf("第%d章的第12段", site.chapter))]))
		answer(w, map[string]any{"book": map[string]any{"chapterUid": site.chapter, "chapterOffset": off, "progress": 30, "updateTime": site.at}})
	})
	authed("GET /api/storyfeed/getRecentBooks", func(w http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		defer site.mu.Unlock()
		var items []any
		if site.recent {
			items = append(items, map[string]any{"reason": "最近阅读", "book": map[string]any{"bookId": "77", "title": "手机上读的书"}})
		}
		answer(w, map[string]any{"items": items})
	})
	authed("POST /web/book/chapter/{part}", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]string
		_ = json.NewDecoder(r.Body).Decode(&p)
		// c is e(chapterUid): its MD5's head, "32", tail, then the number in hex after its length.
		size, _ := strconv.ParseInt(p["c"][7:9], 16, 0)
		uid, _ := strconv.ParseInt(p["c"][9:9+size], 16, 0)
		n := int(uid)
		text := wrChapterText(n)
		if n == 3 {
			text = "只能试读这几行文字，后面的内容需要购买之后才能接着往下看……"
		}
		// Each part leads with the MD5 of what follows.
		body := wrScramble(text)[32:]
		k := len(body) / 3
		part := map[string]string{"e_0": body[:k], "e_1": body[k : 2*k], "e_3": body[2*k:]}[r.PathValue("part")]
		sum := md5.Sum([]byte(part))
		fmt.Fprint(w, strings.ToUpper(hex.EncodeToString(sum[:]))+part)
	})
	authed("GET /web/getConfig", func(w http.ResponseWriter, r *http.Request) { answer(w, map[string]any{"token": "tok"}) })
	authed("POST /web/book/read", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		site.mu.Lock()
		site.reports = append(site.reports, p)
		site.mu.Unlock()
		answer(w, map[string]any{"succ": 1})
	})
	site.serveNotes(authed, answer)
	authed("GET /web/review/list", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mine") == "1" {
			answer(w, map[string]any{"reviews": site.thoughts()})
			return
		}
		answer(w, map[string]any{"reviews": []any{map[string]any{"reviewId": "r1", "likesCount": 3, "review": map[string]any{"content": "写得真好", "newRatingLevel": 1, "author": map[string]any{"name": "书友"}}}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	a, tt := newFQTestApp(t, nil)
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.newWRClient = func(cfg weread.Config) *weread.Client {
		cfg.BaseURL = srv.URL
		return weread.New(cfg)
	}
	var err error
	if a.hub, err = hub.OpenLog(filepath.Join(t.TempDir(), "hub.json")); err != nil {
		t.Fatal(err)
	}
	tt.SetSize(1200, 800)
	a.switchMode(modeWeread)
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return a.wr.home != nil && !a.wr.homeLoading }, "home")
	return a, tt, site
}

func wrClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v; texts=%q", label, err, tt.Texts())
	}
	tt.Frame()
}

// Signed out, a book asks for the sign-in and opens after it, where it was
// left on another device; leaving it reports the place read to.
func TestWeReadSignInReadAndReport(t *testing.T) {
	a, tt, site := newWRTestApp(t)
	for _, want := range []string{"登录微信读书", "猜你喜欢", "推荐之书", "飙升榜", "推荐值 91.2%", "文学"} {
		if !tt.HasText(want) {
			t.Errorf("home lacks %q: %q", want, tt.Texts())
		}
	}
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书", Author: "某作者"})
	waitFQ(t, a, tt, a.fqHosted, "the book, after signing in")
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil && a.fq.reader.pendingPara < 0 }, "its text laid out")
	rd := &a.fq.reader
	if rd.itemID != "2" || rd.order != 2 || rd.currentParagraphIndex() != 13 { // the heading is paragraph 0
		t.Fatalf("opened chapter %s (%d) at paragraph %d, want 2 at 13", rd.itemID, rd.order, rd.currentParagraphIndex())
	}
	if !a.wr.authInfo.SignedIn || !tt.HasText("目录第2章") {
		t.Errorf("signed in %v; texts=%q", a.wr.authInfo.SignedIn, tt.Texts())
	}

	a.fqReaderToggleComments()
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return tt.HasText("写得真好") }, "reviews")
	a.fqReaderToggleComments()

	a.escape()
	tt.Frame()
	if a.wr.top() != nil || a.fqHosted() || a.mode != modeWeread {
		t.Fatalf("Escape left the book open: %+v", a.wr.top())
	}
	waitFQ(t, a, tt, func() bool { return !a.wr.homeLoading && len(a.wr.home.Shelf) == 1 }, "the shelf")
	deadline := time.Now().Add(3 * time.Second)
	for len(site.reported()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	reports := site.reported()
	if len(reports) == 0 {
		t.Fatal("no progress reported")
	}
	if last := reports[len(reports)-1]; last["ci"] != 2.0 || !strings.HasPrefix(last["sm"].(string), "第2章的第12段") {
		t.Errorf("reported %v", last)
	}
	if got := a.wr.reading(); len(got) != 1 || got[0].Title != "测试之书" || got[0].Note != "读到 目录第2章" {
		t.Errorf("继续阅读 %+v", got)
	}
	if items := a.hub.Recent(0); len(items) != 1 || items[0].Source != hub.Weread || items[0].ID != "42" || items[0].Episode != 2 {
		t.Errorf("timeline %+v", items)
	}
	if len(a.fq.svc.ListRecent(0)) != 0 {
		t.Error("the book is listed among 番茄's")
	}

	// The place kept here is now the later one: it opens the same.
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书"})
	waitFQ(t, a, tt, func() bool { return a.fqHosted() && rd.chapter != nil && rd.pendingPara < 0 }, "the book again")
	if rd.itemID != "2" || rd.currentParagraphIndex() != 13 {
		t.Errorf("reopened at chapter %s paragraph %d", rd.itemID, rd.currentParagraphIndex())
	}

	// Another mode takes the reader; coming back opens the book again.
	a.switchMode(modeFanqie)
	tt.Frame()
	if top := a.fq.top(); top != nil {
		t.Fatalf("番茄 shows 微信读书's book: %+v", top)
	}
	a.switchMode(modeWeread)
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return a.fqHosted() && rd.chapter != nil }, "the book on return")

	// An unbought chapter shows its preview and why it stops.
	a.fqOpenChapter(wrSourceID, "42", "3", 3)
	waitFQ(t, a, tt, func() bool { return rd.chapter != nil && rd.itemID == "3" }, "the unbought chapter")
	if !rd.chapter.Locked || !tt.HasText(weread.LockedNotice) {
		t.Errorf("locked %v; texts=%q", rd.chapter.Locked, tt.Texts())
	}

	// Closed by the reader's own back button, its page goes too.
	a.fqPop()
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return a.wr.top() == nil }, "the page to close")

	a.wrLogout()
	if a.wr.authInfo.SignedIn || weread.New(weread.Config{SessionFile: filepath.Join(a.wrDir(), "session.json")}).SignedIn() {
		t.Error("still signed in")
	}
}

// What is read on a phone meanwhile shows on coming back: a book off the shelf
// in 继续阅读, and the open book at the later place.
func TestWeReadCatchesUpWithPhone(t *testing.T) {
	a, tt, site := newWRTestApp(t)
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书"})
	waitFQ(t, a, tt, a.fqHosted, "the book, after signing in")
	rd := &a.fq.reader
	waitFQ(t, a, tt, func() bool { return rd.chapter != nil && rd.pendingPara < 0 && rd.itemID == "2" }, "its text")

	a.toast = ""
	a.wrCameBack()
	waitFQ(t, a, tt, func() bool { return !a.wr.sync.bookBusy }, "a look at the account")
	if rd.itemID != "2" || a.toast != "" {
		t.Fatalf("moved to %s with nothing read elsewhere, toast %q", rd.itemID, a.toast)
	}

	site.mu.Lock()
	site.at, site.chapter, site.recent = time.Now().Add(time.Hour).Unix(), 1, true
	site.mu.Unlock()
	a.wrCameBack() // too soon to ask again
	if a.wr.sync.bookBusy {
		t.Fatal("asked again at once")
	}
	a.wr.sync.bookAt = time.Time{}
	a.wrCameBack()
	waitFQ(t, a, tt, func() bool {
		return rd.itemID == "1" && rd.chapter != nil && rd.chapter.ItemID == "1" && rd.pendingPara < 0
	}, "the phone's place")
	if got := rd.currentParagraphIndex(); got != 13 {
		t.Errorf("at paragraph %d, want 13", got)
	}

	a.wr.sync.at = time.Time{}
	a.escape()
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return tt.HasText("手机上读的书") }, "the phone's book in 继续阅读")
}

func TestWeReadBrowse(t *testing.T) {
	a, tt, _ := newWRTestApp(t)
	a.wrSelectRoot(wrRootCategories)
	tt.Frame()
	wrClick(t, tt, "文学")
	waitFQ(t, a, tt, func() bool { return tt.HasText("文学之书") }, "the category")
	a.escape()
	tt.Frame()
	if a.wr.top() != nil || a.wr.root != wrRootCategories {
		t.Error("Escape does not go back to the categories")
	}
	a.hubOpenNative(hub.Weread, "三体")
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return tt.HasText("搜到：三体") && tt.HasText("「三体」的搜索结果") }, "the search")
	a.wrSelectRoot(wrRootShelf)
	tt.Frame()
	if !tt.HasText("扫码登录") {
		t.Errorf("the shelf signed out: %q", tt.Texts())
	}
	a.wrOpenLogin(nil)
	tt.Frame()
	if !a.wrModalOpen() {
		t.Fatal("no dialog")
	}
	a.switchMode(modeFanqie) // closes it, and what it was waiting for
	if a.wr.login.open {
		t.Error("the sign-in outlives its mode")
	}
}

func TestWeReadEnglish(t *testing.T) {
	a, tt, _ := newWRTestApp(t)
	defer setUILang("")
	setUILang(langEnglish)
	tt.Frame()
	for _, want := range []string{"WeRead", "Sign in to WeRead", "For you", "Rising", "91.2% recommend"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	_ = a
}
