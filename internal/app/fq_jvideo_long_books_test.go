package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/epub/epubtest"
	"douyin/internal/fq/tts"
	"douyin/internal/weread"
)

// longBook opens a book of 250 chapters that 番茄's reader takes from
// elsewhere, at chapter 120, whose title title gives.
type longBook struct {
	name  string
	open  func(t *testing.T) (*app, *ui.Tester)
	title func(n int) string
}

const longBookChapters = 250

func longBooks() []longBook {
	title := func(n int) string { return fmt.Sprintf("第%d章 夜航", n) }
	paragraphs := func(n int) []string {
		var out []string
		for i := range 12 {
			out = append(out, fmt.Sprintf("船过%d章的第%d段，写了一些字。", n, i))
		}
		return out
	}
	local := func(write func(t *testing.T) string) func(*testing.T) (*app, *ui.Tester) {
		return func(t *testing.T) (*app, *ui.Tester) {
			a, tt := newFQTestApp(t, nil)
			a.switchMode(modeFanqie)
			path := write(t)
			it, err := a.fq.svc.ImportLocalBook(path, path)
			if err != nil || it.ChapterTotal != longBookChapters {
				t.Fatalf("imported %+v, %v", it, err)
			}
			a.fq.reloadLocal()
			a.fqOpenChapter(it.SourceID, it.BookID, "120", 120)
			return a, tt
		}
	}
	return []longBook{
		{"weread", func(t *testing.T) (*app, *ui.Tester) {
			a, tt, site := newWRTestApp(t)
			site.mu.Lock()
			site.chapter, site.length = 120, longBookChapters
			site.mu.Unlock()
			a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书"})
			waitFQ(t, a, tt, a.fqHosted, "the book, after signing in")
			return a, tt
		}, func(n int) string { return fmt.Sprintf("目录第%d章", n) }},
		{"txt", local(func(t *testing.T) string {
			var b strings.Builder
			for n := 1; n <= longBookChapters; n++ {
				fmt.Fprintf(&b, "%s\n%s\n", title(n), strings.Join(paragraphs(n), "\n"))
			}
			path := filepath.Join(t.TempDir(), "长夜.txt")
			if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}), title},
		{"epub", local(func(t *testing.T) string {
			var items, spine strings.Builder
			var files []string
			for n := 1; n <= longBookChapters; n++ {
				fmt.Fprintf(&items, `<item id="c%[1]d" href="c%[1]d.xhtml" media-type="application/xhtml+xml"/>`, n)
				fmt.Fprintf(&spine, `<itemref idref="c%d"/>`, n)
				files = append(files, fmt.Sprintf("OEBPS/c%d.xhtml", n),
					fmt.Sprintf(`<html><body><h1>%s</h1><p>%s</p></body></html>`, title(n), strings.Join(paragraphs(n), "</p><p>")))
			}
			return epubtest.Write(t, "long.epub", append([]string{"OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>长夜</dc:title></metadata><manifest>` + items.String() + `</manifest><spine>` + spine.String() + `</spine></package>`}, files...)...)
		}), title},
	}
}

// settled waits for the reader to have chapter item laid out.
func (b longBook) settled(t *testing.T, a *app, tt *ui.Tester, item string) {
	t.Helper()
	rd := &a.fq.reader
	waitFQ(t, a, tt, func() bool { return rd.itemID == item && rd.chapter != nil && rd.pendingPara < 0 }, "chapter "+item)
	for range 3 {
		tt.Frame()
	}
}

// 微信读书's books and imported ones list their chapters a hundred at a time
// too, from the one being read, and open one picked in another section (#321).
func TestJvideoLongBooksSections(t *testing.T) {
	for _, b := range longBooks() {
		t.Run(b.name, func(t *testing.T) {
			a, tt := b.open(t)
			installStubTTS(a, &stubTTSProvider{id: tts.ProviderSystem}, nil)
			b.settled(t, a, tt, "120")
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v; texts=%q", err, tt.Texts())
				}
				tt.Frame()
				tt.Frame()
			}
			a.fqReaderOpenTOC()
			waitFQ(t, a, tt, func() bool { return tt.HasText(b.title(122)) }, "the current section")
			if !tt.HasText("1-100") || !tt.HasText("201-250") || tt.HasText(b.title(1)) {
				t.Fatalf("the contents show %q", tt.Texts())
			}
			click("201-250")
			if !tt.HasText(b.title(202)) || tt.HasText(b.title(122)) {
				t.Fatalf("201-250 shows %q", tt.Texts())
			}
			click(b.title(202))
			b.settled(t, a, tt, "202")
			if rd := &a.fq.reader; rd.order != 202 || !strings.Contains(strings.Join(rd.chapter.Paragraphs, ""), "202章的第3段") {
				t.Fatalf("opened chapter %d: %q", rd.order, rd.chapter.Paragraphs)
			}
		})
	}
}
