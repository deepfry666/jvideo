package dy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	osdk "douyin/internal/opendy/sdk"
	"douyin/internal/sign"
)

// stubAppComments answers as the App does, a page for each cursor.
type stubAppComments struct {
	asked []string
	pages map[string]string
	err   error
}

func (s *stubAppComments) get(key string) ([]byte, error) {
	s.asked = append(s.asked, key)
	return []byte(s.pages[key]), s.err
}

func (s *stubAppComments) Comments(_ context.Context, id string, cursor, _ int) ([]byte, error) {
	return s.get(fmt.Sprintf("%s@%d", id, cursor))
}

func (s *stubAppComments) CommentReplies(_ context.Context, id, cid string, cursor, _ int) ([]byte, error) {
	return s.get(fmt.Sprintf("%s/%s@%d", id, cid, cursor))
}

// heldClient is a client, signed in, whose every read Douyin holds back.
func heldClient(t *testing.T, app *stubAppComments) (c *Client, direct *int) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	direct = new(int)
	c = &Client{http: &http.Client{Transport: verifyRT{direct}}, signer: sign.New(ua), configDir: dir}
	c.login.Store(&login{cookie: "sessionid=s"})
	c.appComments.on, c.appComments.api = true, app
	return c, direct
}

// The App's entries, as it gave them 2027-01-01, show as the web's do: the
// picture's JPEG, the reply answered, the time and place. Its pages go on from
// one another, with the page never asked.
func TestAppCommentsWhenHeldBack425(t *testing.T) {
	app := &stubAppComments{pages: map[string]string{
		"v@0": `{"status_code":0,"cursor":20,"has_more":1,"comments":[{"cid":"7","text":"@阿猫 好看","create_time":1700000000,"digg_count":5,"user_digged":0,"ip_label":"江苏","reply_comment_total":8,
			"text_extra":[{"start":0,"end":3,"type":0,"sec_uid":"sec-cat"}],
			"user":{"nickname":"小明","sec_uid":"sec1","avatar_thumb":{"url_list":["https://p3/a.heic?from=1","https://p3/a.jpeg?from=1"]}},
			"image_list":[{"origin_url":{"url_list":["https://p3/o.heic?x=1","https://p3/o.jpeg?x=1"]},"medium_url":{"url_list":["https://p3/m.heic","https://p3/m.jpeg"]}}]}]}`,
		"v@20":   `{"status_code":0,"cursor":40,"has_more":0,"comments":[{"cid":"8","text":"第二页"}]}`,
		"v/7@0":  `{"status_code":0,"cursor":20,"has_more":1,"comments":[{"cid":"71","text":"回一","reply_to_reply_id":"0"}]}`,
		"v/7@20": `{"status_code":0,"cursor":40,"has_more":0,"comments":[{"cid":"72","text":"回二","reply_to_reply_id":"71","reply_to_username":"甲"}]}`,
	}}
	c, direct := heldClient(t, app)
	w := &fakeWeb{replies: []string{`{"http":200,"text":"","verify":true}`}}
	c.SetWeb(w)
	next := c.Comments("v")
	cs, err := next()
	if err != nil || len(cs) != 1 {
		t.Fatalf("comments: %+v %v", cs, err)
	}
	cm := cs[0]
	if cm.ID != "7" || cm.Author != "小明" || cm.AuthorID != "sec1" || cm.Avatar != "https://p3/a.jpeg?from=1" || cm.Place != "江苏" ||
		cm.Likes != 5 || cm.Replies != 8 || cm.Liked || cm.Time.Unix() != 1700000000 {
		t.Errorf("comment %+v", cm)
	}
	if len(cm.Pics) != 1 || cm.Pics[0].Thumb != "https://p3/m.jpeg" || cm.Pics[0].Origin != "https://p3/o.jpeg?x=1" {
		t.Errorf("pictures %+v", cm.Pics)
	}
	if len(cm.Links) != 1 || cm.Links[0].Target != "sec-cat" || cm.Text[cm.Links[0].Start:cm.Links[0].End] != "@阿猫" {
		t.Errorf("links %+v", cm.Links)
	}
	if cs, err = next(); err != nil || len(cs) != 1 || cs[0].ID != "8" || *direct != 1 {
		t.Fatalf("second page: %+v %v, the web asked %d times", cs, err, *direct)
	}
	if cs, err = next(); err != nil || cs != nil {
		t.Fatalf("past the end: %+v %v", cs, err)
	}

	// A login without ticket guard material reads replies so too.
	next = c.Replies("v", "7")
	if cs, err = next(); err != nil || len(cs) != 1 || cs[0].ID != "71" || cs[0].ReplyToReplyID != "" {
		t.Fatalf("replies: %+v %v", cs, err)
	}
	if cs, err = next(); err != nil || len(cs) != 1 || cs[0].ReplyToReplyID != "71" || cs[0].ReplyTo != "甲" {
		t.Fatalf("more replies: %+v %v", cs, err)
	}
	if want := "v@0 v@20 v/7@0 v/7@20"; strings.Join(app.asked, " ") != want || len(w.scripts) != 0 {
		t.Fatalf("the App was asked %q, the page %d times", app.asked, len(w.scripts))
	}
}

// What the user liked here shows as liked in a guest's answer, and no longer
// once they took it back.
func TestAppCommentsKnowLikesMadeHere425(t *testing.T) {
	app := &stubAppComments{pages: map[string]string{"v@0": `{"status_code":0,"comments":[{"cid":"7","text":"好"}]}`}}
	c, _ := heldClient(t, app)
	c.SetWeb(&fakeWeb{replies: []string{reply(`{"status_code":0}`)}})
	for _, on := range []bool{true, false} {
		if err := c.SetCommentLiked("v", "7", false, on); err != nil {
			t.Fatal(err)
		}
		if cs, err := c.Comments("v")(); err != nil || len(cs) != 1 || cs[0].Liked != on {
			t.Fatalf("liked %v: %+v %v", on, cs, err)
		}
	}
}

// With the App failing as well, the page is asked, and held back there too it
// is ErrVerify as before. The App is left alone for a while then, unless it
// failed for that one video. A comment to be shown is never asked of it.
func TestAppCommentsFail425(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	app := &stubAppComments{err: errors.New("连不上")}
	c, _ := heldClient(t, app)
	c.nowFunc = func() time.Time { return now }
	if _, err := c.Comments("v")(); !errors.Is(err, ErrVerify) {
		t.Fatalf("no page: %v", err)
	}
	w := &fakeWeb{replies: []string{`{"http":200,"text":"","verify":true}`}}
	c.SetWeb(w)
	if _, err := c.Comments("v")(); !errors.Is(err, ErrVerify) || len(app.asked) != 1 || len(w.scripts) != 1 {
		t.Fatalf("right after: %v, the App asked %d times, the page %d", err, len(app.asked), len(w.scripts))
	}
	now = now.Add(appCommentPause)
	app.err = &osdk.APIError{HTTPStatus: 200, StatusCode: 3002, StatusMsg: "评论已关闭"}
	for range 2 {
		if _, err := c.Comments("v")(); !errors.Is(err, ErrVerify) {
			t.Fatal(err)
		}
	}
	if len(app.asked) != 3 {
		t.Fatalf("one video without comments stopped the App: asked %d times", len(app.asked))
	}
	if _, err := c.CommentsAt("v", "9")(); !errors.Is(err, ErrVerify) || len(app.asked) != 3 {
		t.Fatalf("a comment to be shown: %v, the App asked %d times", err, len(app.asked))
	}

	// Right after the page passed the verification it answers, not the App.
	app.err = nil
	w.replies = []string{reply(`{"status_code":0,"comments":[{"cid":"5","text":"网页","user_digged":1}]}`)}
	c.KeepReplyPage()
	if cs, err := c.Comments("v")(); err != nil || len(cs) != 1 || !cs[0].Liked || len(app.asked) != 3 {
		t.Fatalf("the page passed: %+v %v, the App asked %d times", cs, err, len(app.asked))
	}
}
