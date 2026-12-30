package weread

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Note is a highlight the account made in a chapter or, Thought, what it
// wrote on one: Text is the passage, Note the thought.
type Note struct {
	ID        string
	Thought   bool
	Paragraph int // the one it starts in
	Text      string
	Note      string
	At        time.Time
}

// ErrNoPlace answers a highlight of a paragraph WeRead's own text does not
// have, a picture's say.
var ErrNoPlace = errors.New("这一段对不上微信读书的原文位置，不能划线")

// Notes loads the account's highlights and thoughts on a chapter, in the
// order of its text. The endpoints, their fields and the unit of a range (that
// of a reading position, its end excluded) are the web reader's own (upstream
// d133447).
func (c *Client) Notes(ctx context.Context, bookID string, uid int) ([]Note, error) {
	account := c.Account()
	if account == "" {
		return nil, ErrSignedOut
	}
	var marks struct {
		Updated []struct {
			ID    id     `json:"bookmarkId"`
			Type  int    `json:"type"` // 0 is a bookmark
			UID   int    `json:"chapterUid"`
			Range string `json:"range"`
			Text  string `json:"markText"`
			At    int64  `json:"createTime"`
		} `json:"updated"`
	}
	if err := c.get(ctx, "/web/book/bookmarklist", url.Values{"bookId": {bookID}}, &marks); err != nil {
		return nil, err
	}
	var thoughts struct {
		Reviews []struct {
			ID     id `json:"reviewId"`
			Review struct {
				UID     int    `json:"chapterUid"`
				Range   string `json:"range"` // "" for one on the whole chapter or book
				Text    string `json:"abstract"`
				Content string `json:"content"`
				At      int64  `json:"createTime"`
			} `json:"review"`
		} `json:"reviews"`
	}
	q := url.Values{
		"bookId": {bookID}, "listType": {"11"}, "userVid": {account}, "mine": {"1"},
		"maxIdx": {"0"}, "count": {"0"}, "listMode": {"2"}, "synckey": {"0"},
	}
	if err := c.get(ctx, "/web/review/list", q, &thoughts); err != nil {
		return nil, err
	}

	type placed struct {
		Note
		start int
	}
	var found []placed
	add := func(n Note, place string, at int64) {
		start, _, _ := strings.Cut(place, "-")
		from, err := strconv.Atoi(start)
		if err != nil {
			return
		}
		if at > 0 {
			n.At = time.Unix(at, 0)
		}
		found = append(found, placed{n, from})
	}
	for _, m := range marks.Updated {
		if m.Type == 1 && m.UID == uid {
			add(Note{ID: m.ID.String(), Text: trim(m.Text)}, m.Range, m.At)
		}
	}
	for _, r := range thoughts.Reviews {
		if rv := r.Review; rv.UID == uid {
			add(Note{ID: r.ID.String(), Thought: true, Text: trim(rv.Text), Note: trim(rv.Content)}, rv.Range, rv.At)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	ch, err := c.text(ctx, bookID, uid)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(found, func(a, b placed) int { return cmp.Compare(a.start, b.start) })
	notes := make([]Note, len(found))
	for i, f := range found {
		notes[i] = f.Note
		notes[i].Paragraph = ch.ParagraphAt(f.start)
	}
	return notes, nil
}

// AddNote highlights a paragraph of a chapter or, with a thought, writes that
// on it, for the account alone to see.
func (c *Client) AddNote(ctx context.Context, bookID string, uid, paragraph int, thought string) error {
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
	if ch.Locked || paragraph < 0 || paragraph >= len(ch.ends) || ch.ends[paragraph] == 0 {
		return ErrNoPlace
	}
	var info struct {
		Version int `json:"version"`
		Info    *struct {
			Version int `json:"version"`
		} `json:"bookInfo"`
	}
	if err := c.get(ctx, "/web/book/info", url.Values{"bookId": {bookID}}, &info); err != nil {
		return err
	}
	if info.Info != nil {
		info.Version = cmp.Or(info.Version, info.Info.Version)
	}
	text := trim(strings.ReplaceAll(ch.Paragraphs[paragraph], InlineMark, ""))
	body := map[string]any{
		"bookId": bookID, "chapterUid": uid, "bookVersion": info.Version, "type": 1,
		"range": strconv.Itoa(ch.offsets[paragraph]) + "-" + strconv.Itoa(ch.ends[paragraph]),
	}
	if thought = trim(thought); thought != "" {
		body["abstract"], body["content"], body["isPrivate"] = text, thought, 1
		var out struct {
			ID id `json:"reviewId"`
		}
		if err := c.post(ctx, "/web/review/add", body, &out); err != nil {
			return err
		}
		if out.ID == "" {
			return errors.New("微信读书没有收下这条想法")
		}
		return nil
	}
	body["chapterIdx"], body["style"], body["colorStyle"] = toc[at].Index, 1, 0
	body["markText"] = base64.StdEncoding.EncodeToString([]byte(text))
	var out struct {
		ID id `json:"bookmarkId"`
	}
	if err := c.post(ctx, "/web/book/addBookmark", body, &out); err != nil {
		return err
	}
	if out.ID == "" {
		return errors.New("微信读书没有收下这条划线")
	}
	return nil
}

// RemoveNote deletes a highlight or thought of the account's.
func (c *Client) RemoveNote(ctx context.Context, n Note) error {
	if !c.SignedIn() {
		return ErrSignedOut
	}
	path, body := "/web/book/removeBookmark", map[string]any{"bookmarkId": n.ID}
	if n.Thought {
		path, body = "/web/review/delete", map[string]any{"reviewId": n.ID}
	}
	var out struct {
		Succ flag `json:"succ"`
	}
	if err := c.post(ctx, path, body, &out); err != nil {
		return err
	}
	if !bool(out.Succ) {
		return errors.New("微信读书没有删除这一条")
	}
	return nil
}
