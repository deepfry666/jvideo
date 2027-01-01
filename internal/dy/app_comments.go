package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	oadapters "douyin/internal/opendy/adapters"
	"douyin/internal/opendy/adapters/httptransport"
	osdk "douyin/internal/opendy/sdk"
)

// Comments and replies the web holds back for its verification are read as the
// Douyin App reads them, by a guest's device: no login, CAPTCHA or ticket guard
// is asked there (2027-01-01, 4 pages of comments and 3 of replies in a row).
// A guest's answer does not say what the user liked; likedComments tells what
// they liked here.

// appCommentAPI reads a page of comments, or of a comment's replies, as JSON.
type appCommentAPI interface {
	Comments(ctx context.Context, awemeID string, cursor, count int) ([]byte, error)
	CommentReplies(ctx context.Context, awemeID, commentID string, cursor, count int) ([]byte, error)
}

const (
	appCommentTimeout = 10 * time.Second
	// appCommentPause is how long the App is not asked after it failed, so
	// that each page does not wait for it again before the verification shows.
	appCommentPause = time.Minute
)

// appComments reads comments as a guest of the App, once EnableAppComments
// turned it on.
type appComments struct {
	on         bool
	mu         sync.Mutex
	api        appCommentAPI
	pauseUntil time.Time
}

// EnableAppComments has comments and replies the web holds back be read as a
// guest of the App. Call it before the first read.
func (c *Client) EnableAppComments() { c.appComments.on = true }

func (c *Client) appCommentSource() (appCommentAPI, error) {
	f := &c.appComments
	f.mu.Lock()
	defer f.mu.Unlock()
	if c.now().Before(f.pauseUntil) {
		return nil, errors.New("dy: App comments failed a moment ago")
	}
	if f.api != nil {
		return f.api, nil
	}
	file, err := c.cookieFilePath()
	if err != nil {
		return nil, err
	}
	// A device of its own: what Douyin holds against one list is not held
	// against App 推荐's.
	sdk, err := oadapters.NewClient(filepath.Join(filepath.Dir(file), "app-device-comments.json"), osdk.Options{
		Transport: httptransport.NewWithClient(c.http), RetryAttempts: 2,
	})
	if err != nil {
		return nil, err
	}
	f.api = sdk
	return f.api, nil
}

// commentPage is a page of a list of comments.
type commentPage struct {
	status
	List    []comment `json:"comments"`
	Cursor  int       `json:"cursor"`
	HasMore int       `json:"has_more"`
}

// appCommentPage is the page at cursor of videoID's comments, or of the replies
// to commentID, as a guest of the App gets it.
func (c *Client) appCommentPage(videoID, commentID string, cursor int) (r commentPage, err error) {
	if !c.appComments.on || videoID == "" {
		return r, errors.New("dy: App comments are off")
	}
	api, err := c.appCommentSource()
	if err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), appCommentTimeout)
	defer cancel()
	var b []byte
	if commentID == "" {
		b, err = api.Comments(ctx, videoID, cursor, 20)
	} else {
		b, err = api.CommentReplies(ctx, videoID, commentID, cursor, 20)
	}
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		log.Printf("dy: App comments (replies %t): %v", commentID != "", err)
		if api, _ := errors.AsType[*osdk.APIError](err); api == nil || api.StatusCode == 0 || // else it is about this video alone
			errors.Is(err, osdk.ErrVerifyRequired) || errors.Is(err, osdk.ErrNeedLogin) || errors.Is(err, osdk.ErrRateLimited) {
			c.appComments.mu.Lock()
			c.appComments.pauseUntil = c.now().Add(appCommentPause)
			c.appComments.mu.Unlock()
		}
		return commentPage{}, err
	}
	for i := range r.List {
		x := &r.List[i]
		x.User.Avatar.preferPlain()
		for j := range x.Images {
			x.Images[j].Medium.preferPlain()
			x.Images[j].Thumb.preferPlain()
			x.Images[j].Origin.preferPlain()
		}
		if on, ok := c.likedComments.Load(c.likedKey(string(x.CID))); ok {
			x.Digged = b2i(on.(bool))
		}
	}
	return r, nil
}

// likedKey is the comment cid as the user logged in knows it.
func (c *Client) likedKey(cid string) string { return imSession(c.cookies()) + "/" + cid }

// preferPlain puts a's HEIC files last. The App lists them first, and the JPEG
// they are made from after them: that is what can be copied and saved.
func (a *addr) preferPlain() {
	slices.SortStableFunc(a.URLs, func(x, y string) int { return b2i(isHEIC(x)) - b2i(isHEIC(y)) })
}

func isHEIC(raw string) bool {
	path, _, _ := strings.Cut(raw, "?")
	return strings.HasSuffix(strings.ToLower(path), ".heic")
}

// commentPager pages through comments or replies read by web, which takes a
// cursor and whether the app's page may be asked. What the web holds back from
// the client the App gives, before the page is asked: a page takes 60 to 270 MB
// (#425). Once the App gave a page it gives the next ones too, its order not
// being the web's. Right after the page passed Douyin's verification it is
// asked first, as it knows what the user liked.
func (c *Client) commentPager(videoID, commentID, target string, web func(cursor int, page bool) (commentPage, error)) Pager[Comment] {
	cursor, onApp := 0, false
	read := func() (r commentPage, err error) {
		if target != "" || !c.appComments.on { // the App has no way to ask for target
			return web(cursor, true)
		}
		page := c.web != nil && c.onPage()
		if !onApp {
			if r, err = web(cursor, page); err == nil {
				return r, nil
			}
		}
		if a, aerr := c.appCommentPage(videoID, commentID, cursor); aerr == nil {
			onApp = true
			return a, nil
		}
		if onApp || !page && (c.web != nil || commentID != "") {
			return web(cursor, true)
		}
		return r, err
	}
	return pager(func() ([]Comment, bool, error) {
		r, err := read()
		if err != nil {
			return nil, false, err
		}
		out := make([]Comment, len(r.List))
		for i, x := range r.List {
			out[i] = x.comment()
		}
		more := r.HasMore != 0 && r.Cursor > cursor
		cursor = r.Cursor
		return out, more, nil
	})
}

// webComments reads a page of a video's comments from the web, and from the
// app's page too if page.
func (c *Client) webComments(videoID, target string, cursor int, page bool) (r commentPage, err error) {
	const path = "/aweme/v1/web/comment/list/"
	id := ""
	if cursor == 0 {
		id = target
	}
	q := fmt.Sprintf("aweme_id=%s&cursor=%d&count=20&item_type=0&insert_ids=%s&whale_cut_token=&cut_version=1&rcFT=", url.QueryEscape(videoID), cursor, url.QueryEscape(id))
	if !page {
		b, err := c.call("GET", path, q, "")
		return r, decodeReply(path, b, err, &r)
	}
	usedPage, err := c.getJSONOrPageTracked(path, q, &r)
	if errors.Is(err, ErrVerify) && !usedPage && c.web != nil {
		// As for Replies, the page may still be answered where the client is
		// held back: only held back there too is the verification shown (#1507).
		usedPage = true
		var b []byte
		b, err = c.pageGet(path, q)
		err = decodeReply(path, b, err, &r)
	}
	if err == nil && usedPage {
		c.KeepReplyPage()
	}
	return r, err
}
