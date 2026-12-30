package weread

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Notes are placed and made by WeRead's own count of its text, tags, entities
// and pictures before and inside a paragraph included.
func TestNotes(t *testing.T) {
	f, c := newFakeSite(t)
	at := func(s string) int { return utf16Len(chapterXHTML[:strings.Index(chapterXHTML, s)]) }
	posts := map[string]map[string]any{}
	refuse := false
	site := f.Config.Handler
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		var body map[string]any
		record := func() {
			_ = json.NewDecoder(r.Body).Decode(&body)
			posts[r.URL.Path] = body
		}
		switch r.URL.Path {
		case "/web/book/bookmarklist":
			answer(map[string]any{"updated": []any{
				map[string]any{"bookmarkId": "last", "type": 1, "chapterUid": 12, "range": fmt.Sprintf("%d-%d", at("一段&amp;完"), at("</p></body>")), "markText": "一段&完"},
				map[string]any{"bookmarkId": "corner", "type": 0, "chapterUid": 12, "range": "1-2"},
				map[string]any{"bookmarkId": "other", "type": 1, "chapterUid": 11, "range": "1-2"},
			}})
		case "/web/review/list":
			if q := r.URL.Query(); q.Get("userVid") != "777" || q.Get("mine") != "1" {
				t.Errorf("asked for %v", q)
			}
			answer(map[string]any{"reviews": []any{
				map[string]any{"reviewId": "thought", "review": map[string]any{"chapterUid": 12, "range": fmt.Sprintf("%d-%d", at("，名某"), at("</p>\n<p/>")), "abstract": "，名某。", "content": "是谁"}},
				map[string]any{"reviewId": "whole", "review": map[string]any{"chapterUid": 12, "content": "整章的点评"}},
			}})
		case "/web/book/addBookmark":
			record()
			answer(map[string]any{"bookmarkId": onlyIf(!refuse, "new")})
		case "/web/review/add":
			record()
			answer(map[string]any{"reviewId": onlyIf(!refuse, "new")})
		case "/web/book/removeBookmark", "/web/review/delete":
			record()
			answer(map[string]any{"succ": onlyIf(!refuse, "1")})
		default:
			site.ServeHTTP(w, r)
		}
	})
	ctx := t.Context()
	if _, err := c.Notes(ctx, "42", 12); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	if err := c.signIn("777", "key-1"); err != nil {
		t.Fatal(err)
	}

	notes, err := c.Notes(ctx, "42", 12)
	if err != nil || len(notes) != 2 {
		t.Fatalf("notes %+v, %v", notes, err)
	}
	if n := notes[0]; n.ID != "thought" || !n.Thought || n.Paragraph != 1 || n.Note != "是谁" {
		t.Errorf("thought %+v", n)
	}
	if n := notes[1]; n.ID != "last" || n.Thought || n.Paragraph != 3 || n.Text != "一段&完" {
		t.Errorf("highlight %+v", n)
	}

	if err := c.AddNote(ctx, "42", 12, 1, ""); err != nil {
		t.Fatal(err)
	}
	mark := posts["/web/book/addBookmark"]
	text, _ := base64.StdEncoding.DecodeString(fmt.Sprint(mark["markText"]))
	if want := fmt.Sprintf("%d-%d", at("他姓"), at("</p>\n<p/>")); mark["range"] != want || string(text) != "他姓，名某。" || mark["chapterIdx"] != 2.0 {
		t.Errorf("highlight %v (%s), want range %s", mark, text, want)
	}
	if err := c.AddNote(ctx, "42", 12, 3, " 完了 "); err != nil {
		t.Fatal(err)
	}
	th := posts["/web/review/add"]
	if want := fmt.Sprintf("%d-%d", at("最后"), at("</p></body>")); th["range"] != want || th["content"] != "完了" || th["isPrivate"] != 1.0 || th["abstract"] != "最后一段&完" {
		t.Errorf("thought %v, want range %s", th, want)
	}

	clear(posts)
	for _, p := range []int{2, 99} { // a picture, and past the end
		if err := c.AddNote(ctx, "42", 12, p, ""); !errors.Is(err, ErrNoPlace) {
			t.Errorf("paragraph %d: %v", p, err)
		}
	}
	if err := c.AddNote(ctx, "42", 13, 0, ""); !errors.Is(err, ErrNoPlace) {
		t.Errorf("a preview was highlighted: %v", err)
	}
	if len(posts) != 0 {
		t.Errorf("sent %v", posts)
	}

	if err := c.RemoveNote(ctx, notes[1]); err != nil || posts["/web/book/removeBookmark"]["bookmarkId"] != "last" {
		t.Errorf("removed %v, %v", posts, err)
	}
	if err := c.RemoveNote(ctx, notes[0]); err != nil || posts["/web/review/delete"]["reviewId"] != "thought" {
		t.Errorf("removed %v, %v", posts, err)
	}
	refuse = true
	if c.AddNote(ctx, "42", 12, 1, "") == nil || c.AddNote(ctx, "42", 12, 1, "想法") == nil || c.RemoveNote(ctx, notes[0]) == nil {
		t.Error("what WeRead refused reads as done")
	}
}

func onlyIf(ok bool, s string) any {
	if ok {
		return s
	}
	return nil
}
