package app

import (
	"slices"
	"strings"
	"testing"

	"douyin/internal/weread"
)

// 正文转为繁体 (#429) in a 微信读书 book: only what shows is converted. What is
// read aloud, a bookmark and a highlight keep the book's own text, and the
// paragraphs keep their places.
func TestWeReadTraditional429(t *testing.T) {
	a, tt, _ := newWRTestApp(t)
	a.fqTraditional = true
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书"})
	waitFQ(t, a, tt, a.fqHosted, "the book, after signing in")
	rd := &a.fq.reader
	waitFQ(t, a, tt, func() bool { return rd.chapter != nil && rd.pendingPara < 0 && rd.itemID == "2" }, "its text")
	tt.Frame()
	const own, shown = "写了一些字", "寫了一些字"
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, shown) }) {
		t.Fatalf("not converted: %q", tt.Texts())
	}
	shot(t, tt, "429-weread.png")
	para := rd.currentParagraphIndex()
	if len(rd.trimmedParas) != len(rd.chapter.Paragraphs) || len(rd.trimmedParas[para]) != len(strings.TrimSpace(rd.chapter.Paragraphs[para])) {
		t.Fatal("converting moved the text")
	}
	if p := rd.chapter.Paragraphs[para]; !strings.Contains(p, own) { // what fqTTS reads and the cache keeps
		t.Fatalf("the chapter itself changed: %q", p)
	}
	if got := rd.paragraphExcerpt(para); !strings.Contains(got, own) {
		t.Errorf("a bookmark keeps %q", got)
	}
	wrClick(t, tt, "书签")
	waitFQ(t, a, tt, func() bool { return !rd.notes.busy && tt.HasText("划线这一段") }, "the notes")
	wrClick(t, tt, "划线这一段")
	waitFQ(t, a, tt, func() bool { return len(rd.notes.list) == 1 && !rd.notes.busy }, "the highlight")
	if n := rd.notes.list[0]; n.Paragraph != para || !strings.Contains(n.Text, own) {
		t.Errorf("highlighted %+v, reading paragraph %d", n, para)
	}
}
