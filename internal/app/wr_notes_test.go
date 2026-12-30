package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/fq"
	"douyin/internal/weread"
)

// 书签 in a 微信读书 book highlights the paragraph being read, keeps a thought
// on it, and lists both as the account has them; a refused one is not listed.
func TestWeReadNotes(t *testing.T) {
	a, tt, site := newWRTestApp(t)
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书"})
	waitFQ(t, a, tt, a.fqHosted, "the book, after signing in")
	rd := &a.fq.reader
	waitFQ(t, a, tt, func() bool { return rd.chapter != nil && rd.pendingPara < 0 && rd.itemID == "2" }, "its text")
	a.toast = ""

	wrClick(t, tt, "书签")
	waitFQ(t, a, tt, func() bool { return tt.HasText("这一章还没有划线或想法") }, "an empty list")
	para := rd.currentParagraphIndex()
	wrClick(t, tt, "划线这一段")
	waitFQ(t, a, tt, func() bool { return len(rd.notes.list) == 1 && !rd.notes.busy }, "the highlight")
	if !tt.HasText("已划线") {
		t.Errorf("no word of it: %q", tt.Texts())
	}
	wrClick(t, tt, "写想法（仅自己可见）")
	if rd.notes.busy || !tt.HasText("先在上面的备注里写下想法") {
		t.Fatalf("an empty thought was sent: %q", tt.Texts())
	}
	rd.bmNote = "记一笔"
	wrClick(t, tt, "写想法（仅自己可见）")
	waitFQ(t, a, tt, func() bool { return tt.HasText("记一笔") && rd.bmNote == "" }, "the thought")
	for _, n := range rd.notes.list {
		if n.Paragraph != para || !strings.HasPrefix(n.Text, "第2章的第12段") {
			t.Errorf("note %+v, reading paragraph %d", n, para)
		}
	}
	shot(t, tt, "400-notes.png")

	site.mu.Lock()
	site.refuse = true
	site.mu.Unlock()
	rd.bmNote = "留着"
	wrClick(t, tt, "写想法（仅自己可见）")
	waitFQ(t, a, tt, func() bool { return !rd.notes.busy }, "the refusal")
	if rd.bmNote != "留着" || len(rd.notes.list) != 2 || !tt.HasText("微信读书没有收下这条想法") {
		t.Errorf("refused: note %q, %d listed", rd.bmNote, len(rd.notes.list))
	}
	site.mu.Lock()
	site.refuse = false
	site.mu.Unlock()
	wrClick(t, tt, "重试")
	waitFQ(t, a, tt, func() bool { return !rd.notes.busy && rd.notes.err == "" }, "the list again")
	wrClick(t, tt, "删除想法")
	waitFQ(t, a, tt, func() bool { return len(rd.notes.list) == 1 && !rd.notes.busy }, "the thought gone")

	// Pressed, a note takes the reader to its paragraph.
	rd.jumpToParagraph(0, false, a.fqIsPagedMode())
	tt.Frame()
	wrClick(t, tt, rd.notes.list[0].Text)
	waitFQ(t, a, tt, func() bool { return !rd.bookmarksOpen && rd.pendingPara < 0 && rd.currentParagraphIndex() == para }, "its paragraph")

	// Signed out, nothing of the account's stays on show.
	a.fqReaderOpenBookmarks()
	if err := a.wr.client.SignOut(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("登录微信读书后查看和添加划线") || tt.HasText("划线这一段") {
		t.Errorf("signed out: %q", tt.Texts())
	}

	if a.readerNoter(&fqReaderState{sourceID: fq.BuiltinSourceID}) != nil {
		t.Error("番茄's own books have 微信读书's notes")
	}
}

// notes serves the account's highlights and thoughts.
func (s *wrSite) serveNotes(authed func(string, http.HandlerFunc), answer func(http.ResponseWriter, any)) {
	add := func(thought bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.refuse {
				answer(w, map[string]any{})
				return
			}
			s.made++
			p["id"], p["thought"] = fmt.Sprint("n", s.made), thought
			s.notes = append(s.notes, p)
			answer(w, map[string]any{"bookmarkId": p["id"], "reviewId": p["id"]})
		}
	}
	authed("POST /web/book/addBookmark", add(false))
	authed("POST /web/review/add", add(true))
	authed("POST /web/review/delete", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, n := range s.notes {
			if n["id"] == p["reviewId"] {
				s.notes = append(s.notes[:i:i], s.notes[i+1:]...)
				answer(w, map[string]any{"succ": 1})
				return
			}
		}
		answer(w, map[string]any{"succ": 0})
	})
	authed("GET /web/book/bookmarklist", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []any{}
		for _, n := range s.notes {
			if n["thought"] == false {
				out = append(out, map[string]any{"bookmarkId": n["id"], "type": 1, "chapterUid": n["chapterUid"], "range": n["range"], "markText": "第2章的第12段，写了一些字。"})
			}
		}
		answer(w, map[string]any{"updated": out})
	})
}

func (s *wrSite) thoughts() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []any{}
	for _, n := range s.notes {
		if n["thought"] == true {
			out = append(out, map[string]any{"reviewId": n["id"], "review": map[string]any{"chapterUid": n["chapterUid"], "range": n["range"], "abstract": n["abstract"], "content": n["content"]}})
		}
	}
	return out
}
