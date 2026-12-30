package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// commentingHGAccount is a fakeHGAccount that writes comments, each call
// waiting for step when that is set.
type commentingHGAccount struct {
	*fakeHGAccount
	cmu  sync.Mutex
	sent []string
	err  error
	step chan struct{}
}

func (f *commentingHGAccount) did(format string, args ...any) error {
	if f.step != nil {
		<-f.step
	}
	f.cmu.Lock()
	defer f.cmu.Unlock()
	f.sent = append(f.sent, fmt.Sprintf(format, args...))
	return f.err
}

func (f *commentingHGAccount) calls() []string {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	return slices.Clone(f.sent)
}

func (f *commentingHGAccount) fail(err error) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	f.err = err
}

func (f *commentingHGAccount) PostEpisodeComment(_ context.Context, s, ep, text string) (hg.Comment, error) {
	err := f.did("post %s/%s %s", s, ep, text)
	return hg.Comment{ID: "new-" + text, Text: text, Author: "红果用户"}, err
}

func (f *commentingHGAccount) ReplyEpisodeComment(_ context.Context, s, ep, root, reply, text string) (hg.Comment, error) {
	err := f.did("reply %s/%s %s>%s %s", s, ep, root, reply, text)
	return hg.Comment{ID: "re-" + text, Text: text}, err
}

func (f *commentingHGAccount) LikeCommentByID(_ context.Context, id, ep string, like bool) error {
	return f.did("like %s/%s %v", ep, id, like)
}

func (f *commentingHGAccount) PostSeriesReview(_ context.Context, s string, score int, text string) (hg.Comment, error) {
	err := f.did("review %s %d %s", s, score, text)
	return hg.Comment{ID: "rv-" + text, Text: text, Score: fmt.Sprint(score)}, err
}

func (f *commentingHGAccount) LikeSeriesReview(_ context.Context, s, id string, like bool) error {
	return f.did("like review %s/%s %v", s, id, like)
}

func hgComposeApp(t *testing.T) (*app, *ui.Tester, *hgPlayer, *commentingHGAccount) {
	t.Helper()
	svc := &stubHGService{
		epCommentsFn: func(_ context.Context, _, ep, _ string) (hg.CommentPage, error) {
			return hg.CommentPage{Total: 1, Items: []hg.Comment{{ID: "c-" + ep, Author: "网友", Text: "评论在" + ep, Likes: 3, ReplyCount: 1}}}, nil
		},
		epRepliesFn: func(context.Context, string, string, string, string) (hg.CommentPage, error) {
			return hg.CommentPage{Total: 1, Items: []hg.Comment{{ID: "r1", Author: "路人", Text: "原有回复"}}}, nil
		},
		seriesCommentsFn: func(context.Context, string, string) (hg.CommentPage, error) {
			return hg.CommentPage{Total: 1, Items: []hg.Comment{{ID: "rv1", Author: "书友", Text: "原有剧评", Likes: 7}}}, nil
		},
	}
	acct := &commentingHGAccount{fakeHGAccount: &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "7", Name: "追剧达人"}}}
	hp := &hgPlayer{series: hg.Series{ID: "s"}, episodes: []hg.Episode{{ID: "ep1", Index: 1}, {ID: "ep2", Index: 2}}}
	a := &app{hg: &hgApp{svc: svc, player: hp}, posted: make(chan func(), 32)}
	a.hg.auth = hgAuth{api: acct, checked: true, signedIn: true, account: acct.account}
	tt := ui.NewTester(func(c *ui.Context) { a.hgCommentsDrawerBody(c, a.hg, hp) }, 420, 640)
	tt.Frame()
	waitUntil(t, a, tt, "the comments", func() bool { return tt.HasText("评论在ep1") })
	return a, tt, hp, acct
}

func hgWrite(t *testing.T, tt *ui.Tester, field, text string) {
	t.Helper()
	hgClick(t, tt, field)
	tt.Type(text)
	tt.Frame()
}

// A comment and a reply go to the episode on show once each, and show at once
// with the counts right; a refusal keeps what was written (#408).
func TestHGCommentAndReply(t *testing.T) {
	a, tt, hp, acct := hgComposeApp(t)
	hgWrite(t, tt, "发一条本集评论", "好看")
	acct.step = make(chan struct{})
	hgClick(t, tt, "发布")
	a.hgSendComment(hp.epComments) // Enter pressed too
	close(acct.step)
	waitUntil(t, a, tt, "the comment", func() bool { return tt.HasText("追剧达人") && !hp.epComments.draft.sending })
	if got := acct.calls(); !slices.Equal(got, []string{"post s/ep1 好看"}) {
		t.Fatalf("sent %q", got)
	}
	if f := hp.epComments; f.total != 2 || f.items[0].Text != "好看" || f.draft.text != "" || !tt.HasText("本集评论 2") {
		t.Fatalf("total %d, first %+v, draft %q", f.total, f.items[0], f.draft.text)
	}
	shot(t, tt, "408-comments.png")

	// Answer the old comment, then a reply in its thread.
	cm := hp.epComments.items[1]
	a.hgCommentActs(hp.epComments, cm, nil).reply()
	tt.Frame()
	if !tt.HasText("回复 @网友") {
		t.Fatalf("not said who is answered: %q", tt.Texts())
	}
	hgWrite(t, tt, "发一条本集评论", "同意")
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, a, tt, "the reply and the ones before it", func() bool { return tt.HasText("同意") && tt.HasText("原有回复") })
	if n := hp.epComments.items[1].ReplyCount; n != 2 || tt.HasText("回复 @网友") {
		t.Fatalf("%d replies counted; %q", n, tt.Texts())
	}
	rep := hp.epComments.threads[cm.ID].items[1]
	a.hgCommentActs(hp.epComments, cm, &rep).reply()
	acct.fail(errors.New("内容违规"))
	hgWrite(t, tt, "发一条本集评论", "再说")
	hgClick(t, tt, "发布")
	waitUntil(t, a, tt, "the refusal", func() bool { return !hp.epComments.draft.sending })
	if d := hp.epComments.draft; d.text != "再说" || d.replyID != rep.ID || hp.epComments.items[1].ReplyCount != 2 {
		t.Fatalf("after a refusal: %+v", d)
	}
	if got := acct.calls(); got[1] != "reply s/ep1 c-ep1> 同意" || got[2] != "reply s/ep1 c-ep1>"+rep.ID+" 再说" {
		t.Fatalf("sent %q", got)
	}
}

// What is sent under one episode never shows under another, nor for another
// account that signed in meanwhile.
func TestHGCommentStaysWithItsEpisodeAndAccount(t *testing.T) {
	a, tt, hp, acct := hgComposeApp(t)
	acct.step = make(chan struct{})
	hgWrite(t, tt, "发一条本集评论", "第一集的话")
	hgClick(t, tt, "发布")
	first := hp.epComments
	hp.epIdx = 1
	tt.Frame()
	waitUntil(t, a, tt, "the other episode", func() bool { return tt.HasText("评论在ep2") })
	acct.step <- struct{}{}
	waitUntil(t, a, tt, "it sent", func() bool { return !first.draft.sending })
	if len(hp.epComments.items) != 1 || tt.HasText("第一集的话") || first.items[0].Text != "第一集的话" {
		t.Fatalf("the other episode shows %+v", hp.epComments.items)
	}

	hgWrite(t, tt, "发一条本集评论", "换号之前")
	hgClick(t, tt, "发布")
	a.hg.auth.gen++
	acct.step <- struct{}{}
	waitUntil(t, a, tt, "it sent", func() bool { return !hp.epComments.draft.sending })
	if len(hp.epComments.items) != 1 {
		t.Fatalf("another account shows %+v", hp.epComments.items)
	}
}

// A like shows at once, is taken back by the next press, and goes when refused.
func TestHGCommentLike(t *testing.T) {
	a, tt, hp, acct := hgComposeApp(t)
	f := hp.epComments
	idle := func() bool { return len(f.likes.busy) == 0 }
	hgClick(t, tt, "点赞这条评论")
	if f.items[0].Likes != 4 || !tt.HasText("取消点赞这条评论") {
		t.Fatalf("%d likes, %q", f.items[0].Likes, tt.Texts())
	}
	waitUntil(t, a, tt, "liked", idle)
	hgClick(t, tt, "取消点赞这条评论")
	waitUntil(t, a, tt, "taken back", idle)
	acct.fail(errors.New("操作太频繁"))
	hgClick(t, tt, "点赞这条评论")
	waitUntil(t, a, tt, "refused", idle)
	if f.items[0].Likes != 3 || f.likes.on[f.items[0].ID] || !tt.HasText("点赞这条评论") {
		t.Fatalf("after a refusal: %d likes, on %v", f.items[0].Likes, f.likes.on)
	}
	if got := acct.calls(); !slices.Equal(got, []string{"like ep1/c-ep1 true", "like ep1/c-ep1 false", "like ep1/c-ep1 true"}) {
		t.Fatalf("sent %q", got)
	}
}

// A review of the whole series needs a score of 1 to 10.
func TestHGReview(t *testing.T) {
	a, tt, hp, acct := hgComposeApp(t)
	hgClick(t, tt, "剧评")
	waitUntil(t, a, tt, "the reviews", func() bool { return tt.HasText("原有剧评") })
	hgWrite(t, tt, "写下你对整部剧的看法", "一口气看完")
	hgClick(t, tt, "发布剧评")
	if len(acct.calls()) != 0 || a.toast != "先选一个评分" {
		t.Fatalf("sent without a score: %q, toast %q", acct.calls(), a.toast)
	}
	hgClick(t, tt, "评分 9")
	shot(t, tt, "408-review.png")
	hgClick(t, tt, "发布剧评")
	waitUntil(t, a, tt, "the review", func() bool { return tt.HasText("9分") && tt.HasText("一口气看完") })
	if tt.HasText("回复") {
		t.Fatal("reviews offer a reply, which 红果 has no way to send")
	}
	a.hgLikeComment(hp.seriesComments, hp.seriesComments.items[1])
	waitUntil(t, a, tt, "the like", func() bool { return len(acct.calls()) == 2 })
	if got := acct.calls(); got[0] != "review s 9 一口气看完" || got[1] != "like review s/rv1 true" {
		t.Fatalf("sent %q", got)
	}
}

// Signed out, the way to the login shows in the field's place.
func TestHGCommentSignedOut(t *testing.T) {
	a, tt, hp, acct := hgComposeApp(t)
	a.hg.auth.signedIn = false
	tt.Frame()
	if !tt.HasText("登录后发评论和点赞") || !tt.HasText("去登录") || strings.Contains(strings.Join(tt.Texts(), "|"), "发一条本集评论") {
		t.Fatalf("signed out: %q", tt.Texts())
	}
	hgClick(t, tt, "点赞这条评论")
	if !a.hg.auth.loginOpen || hp.epComments.items[0].Likes != 3 || len(acct.calls()) != 0 {
		t.Fatalf("a like signed out: login %v, %d likes, sent %q", a.hg.auth.loginOpen, hp.epComments.items[0].Likes, acct.calls())
	}
}

// Writing in the player's drawer leaves the player's keys alone.
func TestHGCommentFieldKeepsPlayerKeys(t *testing.T) {
	const duration = 2 * time.Minute
	svc := &playerStubHGService{resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: epID, Duration: duration, Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}}}, nil
	}}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, duration)
	a.switchMode(modeHongguo)
	acct := &commentingHGAccount{fakeHGAccount: &fakeHGAccount{loggedIn: true}}
	a.newHGAccount = func(hg.Service) hgAccountAPI { return acct }
	a.hg.auth = hgAuth{api: acct, checked: true, signedIn: true}
	a.hgOpenPlayer(hg.Series{ID: "s", Title: "短剧", EpisodeCount: 2}, []hg.Episode{{ID: "e1", Index: 1, Duration: duration}, {ID: "e2", Index: 2, Duration: duration}}, 0)
	tt.SetSize(1500, 900)
	hp := a.hg.player
	waitUntil(t, a, tt, "episode playing", func() bool { return hp.pl.vp != nil && !hp.loading })
	hgClick(t, tt, "评论")
	waitUntil(t, a, tt, "the comments", func() bool { return tt.HasText("发一条本集评论") })
	hgWrite(t, tt, "发一条本集评论", "一")
	paused := hp.paused
	for _, k := range []ui.Key{ui.KeyDown, ui.KeyUp, ui.KeyPageDown} {
		tt.Key(0, k)
		tt.Frame()
	}
	tt.TypeKey(0, ui.KeySpace, " ")
	tt.TypeKey(0, ui.KeyJ, "j")
	tt.Frame()
	if hp.epIdx != 0 || hp.paused != paused || hp.epComments.draft.text != "一 j" {
		t.Fatalf("writing ran the player's keys: episode %d, paused %v, draft %q", hp.epIdx, hp.paused, hp.epComments.draft.text)
	}
	shot(t, tt, "408-player.png")
}
