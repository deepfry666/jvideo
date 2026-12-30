package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func init() {
	for zh, en := range map[string]string{
		"登录后发评论和点赞":      "Sign in to comment and like",
		"登录后写剧评和点赞":      "Sign in to review and like",
		"发一条本集评论":        "Comment on this episode",
		"回复 @%s":         "Reply to @%s",
		"写下你对整部剧的看法":     "What do you think of the whole drama?",
		"评分 %d":          "Score %d",
		"打几分":            "Your score",
		"先选一个评分":         "Pick a score first",
		"发布剧评":           "Post review",
		"评论最多 %d 个字":     "Comments can be up to %d characters",
		"评论没发出去：%s":      "Comment not sent: %s",
		"剧评没发出去：%s":      "Review not sent: %s",
		"点赞没成功：%s":       "Like failed: %s",
		"取消点赞没成功：%s":     "Unlike failed: %s",
		"剧评已发布":          "Review posted",
		"取消回复":           "Cancel reply",
		"点赞这条评论":         "Like this comment",
		"取消点赞这条评论":       "Unlike this comment",
		"登录红果账号后才能评论和点赞": "Sign in to Hongguo to comment and like",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

// hgCommenter is an account that writes comments (#408): on an episode, with
// replies, and reviews of a whole series, each with a score of 1 to 10.
type hgCommenter interface {
	PostEpisodeComment(ctx context.Context, seriesID, episodeID, text string) (hg.Comment, error)
	ReplyEpisodeComment(ctx context.Context, seriesID, episodeID, commentID, replyToReplyID, text string) (hg.Comment, error)
	LikeCommentByID(ctx context.Context, commentID, groupID string, like bool) error
	PostSeriesReview(ctx context.Context, seriesID string, score int, text string) (hg.Comment, error)
	LikeSeriesReview(ctx context.Context, seriesID, commentID string, like bool) error
}

const hgCommentRunes = 1000

// hgCommentDraft is what is being written under a feed.
type hgCommentDraft struct {
	text    string
	score   int // a review's, 0 for none picked
	box     ui.Handle
	sending bool
	// The comment answered, and the reply in its thread, "" for the comment.
	rootID, replyID, replyTo string
}

// hgLikes are the comments of a feed the account liked here: 红果 is read as a
// guest, whose answers do not tell. They are of the account account.
type hgLikes struct {
	account int // hgAuth.gen
	on      map[string]bool
	busy    map[string]bool
}

func (f *hgCommentFeed) likesOf(account int) *hgLikes {
	if l := &f.likes; l.on == nil || l.account != account {
		*l = hgLikes{account: account, on: map[string]bool{}, busy: map[string]bool{}}
	}
	return &f.likes
}

// hgCommentAccount is who writes comments, nil when nobody is signed in: the
// login opens then, if asked.
func (a *app) hgCommentAccount(login bool) hgCommenter {
	h := a.hg
	if h == nil || h.auth.api == nil {
		return nil
	}
	who, ok := h.auth.api.(hgCommenter)
	if !ok {
		return nil
	}
	if !h.auth.signedIn {
		if login {
			a.toast = "登录红果账号后才能评论和点赞"
			a.hgOpenLogin()
		}
		return nil
	}
	return who
}

// hgSendComment posts f's draft. What comes back goes in f alone, the feed of
// the episode it was written under, and only while the same account is on.
func (a *app) hgSendComment(f *hgCommentFeed) {
	d := &f.draft
	text := strings.TrimSpace(d.text)
	if text == "" || d.sending {
		return
	}
	who := a.hgCommentAccount(true)
	if who == nil {
		return
	}
	if n := len([]rune(text)); n > hgCommentRunes {
		a.toast = fmt.Sprintf("评论最多 %d 个字", hgCommentRunes)
		return
	}
	review := f.isSeries()
	if review && d.score == 0 {
		a.toast = "先选一个评分"
		return
	}
	d.sending = true
	h, account := a.hg, a.hg.auth.gen
	me, sent, feedGen := h.auth.account, *d, f.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		var (
			cm  hg.Comment
			err error
		)
		switch {
		case review:
			cm, err = who.PostSeriesReview(ctx, f.seriesID, sent.score, text)
		case sent.rootID != "":
			cm, err = who.ReplyEpisodeComment(ctx, f.seriesID, f.episodeID, sent.rootID, sent.replyID, text)
		default:
			cm, err = who.PostEpisodeComment(ctx, f.seriesID, f.episodeID, text)
		}
		a.post(func() {
			d.sending = false
			if a.hg != h || h.auth.gen != account {
				return // signed out, or in as another
			}
			if err != nil {
				a.toast = "评论没发出去：" + err.Error()
				if review {
					a.toast = "剧评没发出去：" + err.Error()
				}
				return
			}
			if d.text == sent.text {
				d.text = ""
			}
			d.score = 0
			d.rootID, d.replyID, d.replyTo = "", "", ""
			a.toast = onOff(review, "剧评已发布", "评论已发送")
			if f.gen != feedGen {
				return // read again meanwhile, with it in or to come
			}
			cm.Author, cm.AvatarURL = hgFirstNonEmpty(me.Name, cm.Author), hgFirstNonEmpty(me.AvatarURL, cm.AvatarURL)
			f.addSent(cm, sent)
			if th := f.threads[sent.rootID]; th != nil && !th.loaded && !th.loading {
				a.hgLoadCommentReplies(f, sent.rootID, false) // those before it, below
			}
		})
	}()
}

// addSent puts cm, just posted from draft d, where it shows.
func (f *hgCommentFeed) addSent(cm hg.Comment, d hgCommentDraft) {
	if cm.ID == "" { // keyed by it: another sent the same way is another row
		cm.ID = "sent:" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	if d.rootID == "" {
		if f.seen[cm.ID] {
			return
		}
		if f.seen == nil {
			f.seen = map[string]bool{}
		}
		f.seen[cm.ID] = true
		f.items = append([]hg.Comment{cm}, f.items...)
		f.total++
		f.list.ScrollTo(0, ui.Start)
		return
	}
	for i := range f.items {
		if f.items[i].ID == d.rootID {
			f.items[i].ReplyCount++
		}
	}
	if d.replyID != "" {
		cm.ReplyTo = d.replyTo
	}
	if f.threads == nil {
		f.threads = map[string]*hgReplyThread{}
	}
	th := f.threads[d.rootID]
	if th == nil {
		th = &hgReplyThread{seen: map[string]bool{}}
		f.threads[d.rootID] = th
	}
	th.open = true
	before := len(th.items)
	th.appendUnique([]hg.Comment{cm})
	if len(th.items) > before && th.total > 0 {
		th.total++
	}
}

// hgLikeComment likes cm of f, or takes the like back. It shows at once, and
// goes back if 红果 refuses.
func (a *app) hgLikeComment(f *hgCommentFeed, cm hg.Comment) {
	who := a.hgCommentAccount(true)
	if who == nil || cm.ID == "" || strings.HasPrefix(cm.ID, "sent:") {
		return
	}
	h, account := a.hg, a.hg.auth.gen
	likes := f.likesOf(account)
	if likes.busy[cm.ID] {
		return
	}
	on := !likes.on[cm.ID]
	set := func(on bool) {
		likes.on[cm.ID] = on
		for i := range f.items {
			if f.items[i].ID == cm.ID {
				f.items[i].Likes = max(0, f.items[i].Likes+onOff[int64](on, 1, -1))
			}
		}
	}
	likes.busy[cm.ID] = true
	set(on)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		var err error
		if f.isSeries() {
			err = who.LikeSeriesReview(ctx, f.seriesID, cm.ID, on)
		} else {
			err = who.LikeCommentByID(ctx, cm.ID, f.episodeID, on)
		}
		a.post(func() {
			delete(likes.busy, cm.ID)
			if err == nil {
				return
			}
			set(!on)
			if a.hg == h && h.auth.gen == account {
				a.toast = "点赞没成功：" + err.Error()
				if !on {
					a.toast = "取消点赞没成功：" + err.Error()
				}
			}
		})
	}()
}

// hgCommentActs are what can be done with a comment on show, none for a feed
// nobody can write under.
type hgCommentActs struct {
	liked       bool
	like, reply func()
}

func (a *app) hgCommentActs(f *hgCommentFeed, cm hg.Comment, rep *hg.Comment) hgCommentActs {
	h := a.hg
	if h == nil || h.auth.api == nil {
		return hgCommentActs{}
	}
	if _, ok := h.auth.api.(hgCommenter); !ok {
		return hgCommentActs{}
	}
	var acts hgCommentActs
	if rep == nil {
		acts.liked = f.likesOf(h.auth.gen).on[cm.ID]
		acts.like = func() { a.hgLikeComment(f, cm) }
	}
	if !f.isSeries() && !strings.HasPrefix(cm.ID, "sent:") {
		acts.reply = func() {
			if a.hgCommentAccount(true) == nil {
				return
			}
			d := &f.draft
			d.rootID, d.replyID, d.replyTo = cm.ID, "", hgFirstNonEmpty(cm.Author, "红果用户")
			if rep != nil && !strings.HasPrefix(rep.ID, "sent:") {
				d.replyID, d.replyTo = rep.ID, hgFirstNonEmpty(rep.Author, "红果用户")
			}
			d.box.Focus()
		}
	}
	return acts
}

// hgComposer is where a comment on the episode of f, or a review of its whole
// series, is written, and the way to the login for who is signed out.
func (a *app) hgComposer(c *ui.Context, f *hgCommentFeed) {
	h := a.hg
	if h == nil || h.auth.api == nil || f == nil {
		return
	}
	if _, ok := h.auth.api.(hgCommenter); !ok {
		return
	}
	review, d := f.isSeries(), &f.draft
	if !h.auth.signedIn {
		ui.Row(c.Key("hg-cm-login")).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(onOff(review, "登录后写剧评和点赞", "登录后发评论和点赞"))).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if ui.Button(c.Key("login"), tl("去登录")).Clicked() {
				a.hgOpenLogin()
			}
		})
		return
	}
	ui.Column(c.Key("hg-cm-composer")).Padding(10, 14, 12, 14).Gap(8).Children(func() {
		if d.rootID != "" {
			ui.Row(c.Key("to")).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("回复 @"+d.replyTo)).FontSize(11.5).FontWeight(600).TextColor(pal.accent).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("cancel"), iconClose, 11, pal.muted, "取消回复").Clicked() {
					d.rootID, d.replyID, d.replyTo = "", "", ""
				}
			})
		}
		if review {
			ui.Row(c.Key("score")).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("打几分")).FontSize(12).TextColor(pal.muted).SingleLine().Margin(0, 4, 0, 0)
				for n := 1; n <= 10; n++ {
					on := n == d.score
					b := ui.ButtonBase(c.Key(n)).Size(26, 26).Radius(7).Center().FocusRing(false).Label(tl(fmt.Sprintf("评分 %d", n))).Checked(on)
					b.Background(onOff(on, pal.accent, onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg))).Children(func() {
						ui.Text(c, strconv.Itoa(n)).FontSize(12).FontWeight(600).TextColor(onOff(on, white, pal.text)).SingleLine()
					})
					if b.Clicked() {
						d.score = n
					}
				}
			})
		}
		ui.Row(c.Key("write")).Gap(8).AlignItems(ui.Center).Children(func() {
			hint := onOff(review, "写下你对整部剧的看法", "发一条本集评论")
			focused := c.Focused(d.box)
			ui.Row(c.Key("field")).Grow(1).Shrink(1).MinWidth(0).Height(34).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.well).Border(1, onOff(focused, pal.accent.Alpha(0.6), pal.hairline)).Children(func() {
				in := ui.TextInputBase(c.Key("text"), &d.text).Bind(&d.box).Grow(1).MinWidth(0).FontSize(13).
					TextColor(pal.text).PlaceholderColor(pal.faint).Placeholder(tl(hint)).Label(tl(hint))
				if in.Submitted() && !in.Composing() {
					a.hgSendComment(f)
				}
			})
			ready := strings.TrimSpace(d.text) != "" && !d.sending
			label := onOff(d.sending, "发送中…", onOff(review, "发布剧评", "发布"))
			if ui.Button(c.Key("send"), tl(label)).Disabled(!ready).Clicked() {
				a.hgSendComment(f)
			}
		})
	})
}
