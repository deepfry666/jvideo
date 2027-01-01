package dy

import (
	"cmp"
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/media"

	oadapters "douyin/internal/opendy/adapters"
	"douyin/internal/opendy/adapters/httptransport"
	osdk "douyin/internal/opendy/sdk"
	omodel "douyin/internal/opendy/sdk/model"
)

// appFeed serves Douyin's App (aid=1128) recommendation feed through the opendy
// SDK, as a phone of its own: one for guests, another for the login in use, so
// that watching as a guest does not tie the account to the guest's device
// (appFeedSource). It is separate from the web feed: it
// mixes 图文 in-stream and keeps a session (pull_type, recent_gids, cursor) that
// the web /tab/feed/ does not have.
type appFeed struct {
	client *osdk.Client
	room   func(ctx context.Context, roomID, secUID string) (Video, error) // a room on air by its ID, with its web_rid

	mu      sync.Mutex
	session *osdk.FeedSession
	login   string // the login session belongs to
}

// appFeedEmptyPages is how many pages in a row may bring nothing to show
// before the list stops, with the reason: App 推荐 never ends (#388).
const appFeedEmptyPages = 8

// sessionFor is the feed of the login l, a guest's if it holds none. Another
// login starts its own, so a list opened before the change goes on as the new.
func (f *appFeed) sessionFor(l login) *osdk.FeedSession {
	who := imSession(l)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.session == nil || who != f.login {
		var sess omodel.Session
		if who != "" {
			sess = osdk.SessionFromCookies(cookieMap(l.cookie))
		}
		f.client.SetSession(sess)
		f.session, f.login = f.client.NewFeedSession(), who
	}
	return f.session
}

func cookieMap(header string) map[string]string {
	m := map[string]string{}
	for _, part := range strings.Split(header, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			m[k] = v
		}
	}
	return m
}

// page is the feed's next videos, or with refresh a new batch from the top.
func (f *appFeed) page(l login, refresh bool) ([]Video, error) {
	s := f.sessionFor(l)
	next := s.Next
	if refresh && s.Snapshot().Started {
		next = s.Refresh
	}
	for range appFeedEmptyPages {
		p, err := next(context.Background())
		if err != nil {
			return nil, appFeedError(err, l.signedIn)
		}
		if vs := f.videos(p.Items); len(vs) > 0 {
			return vs, nil
		}
		next = s.Next
	}
	log.Printf("dy: App 推荐: %d pages in a row with nothing to show", appFeedEmptyPages)
	return nil, errors.New("App 推荐接连返回空内容，请稍后重试，或先看「推荐」")
}

// appFeedError is what the user reads for err, whose own text names the SDK's
// English status. Douyin's verification page is the web's and does not lift
// what it holds back from the App, so that points to 推荐 instead. A guest who is
// refused is not asked to sign in: App 推荐 uses the login only if told to.
func appFeedError(err error, signedIn bool) error {
	log.Printf("dy: App 推荐: %v", err)
	switch {
	case errors.Is(err, osdk.ErrNeedLogin) && signedIn:
		return ErrNeedLogin
	case errors.Is(err, osdk.ErrNeedLogin), errors.Is(err, osdk.ErrVerifyRequired), errors.Is(err, osdk.ErrRateLimited):
		return errors.New("抖音暂时限制了 App 推荐，请稍后再试，或先看「推荐」")
	case errors.Is(err, osdk.ErrTransport):
		return errors.New("连不上抖音的 App 推荐，请检查网络后重试")
	}
	return errors.New("抖音没有给出 App 推荐，请稍后再试，或先看「推荐」")
}

// appFeedSource builds the App feed of guests, or of logins, once. It sends
// through the client's own transport, and keeps its device beside cookies.json.
func (c *Client) appFeedSource(signedIn bool) (*appFeed, error) {
	c.appFeedMu.Lock()
	defer c.appFeedMu.Unlock()
	at, name := &c.appFeedGuest, "app-device-guest.json"
	if signedIn {
		at, name = &c.appFeedLogin, "app-device-login.json"
	}
	if *at != nil {
		return *at, nil
	}
	file, err := c.cookieFilePath()
	if err != nil {
		return nil, err
	}
	sdk, err := oadapters.NewClient(filepath.Join(filepath.Dir(file), name), osdk.Options{
		Transport: httptransport.NewWithClient(c.http), RetryAttempts: 2,
	})
	if err != nil {
		return nil, err
	}
	*at = &appFeed{client: sdk, room: c.liveRoomReflowPreview}
	return *at, nil
}

// UseLoginInAppFeed has App 推荐 ask as the login in use (使用当前账号) from its
// next page on, or as a guest, as it does unless told.
func (c *Client) UseLoginInAppFeed(on bool) { c.appFeedAsLogin.Store(on) }

// AppRecommend pages through the App's recommendations, each page as a guest or
// as the login in use then. A new pager starts with a new batch, as the App's
// refresh does.
func (c *Client) AppRecommend() Pager[Video] {
	refresh := true
	return func() ([]Video, error) {
		var l login
		if c.appFeedAsLogin.Load() {
			if l = c.cookies(); !l.signedIn {
				l = login{}
			}
		}
		f, err := c.appFeedSource(l.signedIn)
		if err != nil {
			return nil, err
		}
		vs, err := f.page(l, refresh)
		if err == nil {
			refresh = false
		}
		return vs, err
	}
}

// appRoomWait is how long a page waits for its rooms' addresses.
const appRoomWait = 3 * time.Second

// videos decodes a page's entries. The App may give a live room without the
// web_rid that its chat, 弹幕 and address on live.douyin.com go by, so that is
// asked for; a room it is not found for still plays.
func (f *appFeed) videos(items []omodel.Aweme) []Video {
	vs := appVideos(items)
	ctx, cancel := context.WithTimeout(context.Background(), appRoomWait)
	defer cancel()
	var wg sync.WaitGroup
	if f.room == nil {
		return vs
	}
	for _, v := range vs {
		if v.Live == nil || v.Live.WebRID != "" || v.Live.RoomID == "" {
			continue
		}
		wg.Go(func() {
			r, err := f.room(ctx, v.Live.RoomID, v.AuthorID)
			if err != nil {
				log.Printf("dy: web_rid of live room %s: %v", v.Live.RoomID, err)
				return
			}
			if r.Live == nil {
				return
			}
			v.Live.WebRID, v.Live.OwnerID = r.Live.WebRID, cmp.Or(v.Live.OwnerID, r.Live.OwnerID)
		})
	}
	wg.Wait()
	return vs
}

// appVideos decodes the App's entries as the web's lists are (videos), leaving
// out live rooms without the HLS address their cards play from.
func appVideos(items []omodel.Aweme) []Video {
	var out []Video
	for _, it := range items {
		for _, v := range videos([]aweme{webAweme(it)}) {
			if v.Live != nil && v.Live.HLS == "" {
				continue
			}
			if v.Live != nil && v.Live.RoomID == "" && it.LiveRoom != nil && it.LiveRoom.RoomID != 0 {
				v.Live.RoomID = strconv.FormatInt(it.LiveRoom.RoomID, 10)
				v.ID = "live:" + v.Live.RoomID
			}
			if v.Live == nil {
				v.AuthorHandle = it.Author.Handle()
			}
			out = append(out, v)
		}
	}
	return out
}

// webAweme is an App entry in the shape the web's API gives it.
func webAweme(a omodel.Aweme) aweme {
	var w aweme
	w.ID, w.Desc, w.Created, w.Type, w.Ads = a.ID, a.Desc, a.CreateTime, int(a.AwemeType), a.IsAd
	if a.Digged {
		w.Digged = 1
	}
	if a.Collected {
		w.Saved = 1
	}
	w.Risk.Content = a.RiskNotice
	w.Author.Nickname, w.Author.UID, w.Author.SecUID = a.Author.Nickname, a.Author.UID, a.Author.SecUID
	w.Author.Avatar, w.Author.FollowStatus = oneURL(a.Author.AvatarURL), int(a.Author.FollowStatus)
	w.Stats.Likes, w.Stats.Comments = int(a.Stats.DiggCount), int(a.Stats.CommentCount)
	w.Stats.Collects, w.Stats.Shares = int(a.Stats.CollectCount), int(a.Stats.ShareCount)
	if a.LiveRoom != nil {
		alloc(&w.Room).Raw = a.LiveRoom.RawData
	}
	if v := a.Video; v != nil {
		w.Video.Duration, w.Video.Meta = int(cmp.Or(v.Duration, a.Duration)), v.Meta
		w.Video.Cover, w.Video.Origin = oneURL(v.CoverURL), oneURL(v.OriginCoverURL)
		w.Video.PlayAddr = appAddr(v.PlayAddr)
		if t := v.SeekPreview; t != nil {
			w.Video.Thumbs = []media.BigThumb{{N: int(t.Count), URLs: t.URLs, Cols: int(t.Cols), Rows: int(t.Rows),
				W: int(t.Width), H: int(t.Height), Interval: t.Interval}}
		}
		for i, s := range v.Streams {
			g := grow(&w.Video.Gears, i)
			g.Name, g.Format, g.Addr = s.GearName, s.Format, appAddr(s)
			if s.IsH265 {
				g.H265 = 1
			}
		}
	}
	if al := a.PhotoAlbum; al != nil {
		for i, p := range al.Photos {
			im := grow(&w.Images, i)
			im.URLs, im.W, im.H = readablePictures(p.URLs), int(p.Width), int(p.Height)
			for _, u := range p.DownloadURLs { // Douyin's watermarked ones, where it gives no clean ones
				if !strings.Contains(u, "-water-") {
					im.CleanDownload = append(im.CleanDownload, u)
				}
			}
			if lv := p.LiveVideo; lv != nil {
				clip := alloc(&im.Video)
				clip.PlayAddr, clip.Duration = appAddr(lv.PlayAddr), int(lv.Duration)
				for j, s := range lv.Streams {
					g := grow(&clip.Gears, j)
					g.Addr = appAddr(s)
					if s.IsH265 {
						g.H265 = 1
					}
				}
			}
		}
	}
	music := a.Music
	if a.PhotoAlbum != nil {
		music = cmp.Or(a.PhotoAlbum.Music, music)
	}
	if music != nil {
		m := alloc(&w.Music)
		m.Title, m.Author, m.PlayURL = music.Title, music.Author, addr{URLs: music.PlayURLs}
		if music.ID != 0 {
			m.ID = flexID(strconv.FormatInt(music.ID, 10))
		}
	}
	if m := a.Mix; m != nil {
		x := alloc(&w.Mix)
		x.ID, x.Name, x.Statis.Episode, x.Statis.Updated = m.MixID, m.MixName, int(m.Episode), int(m.UpdatedTo)
	}
	for i, c := range a.Chapters {
		x := grow(&w.ChapterList, i)
		x.Desc, x.Timestamp = c.Desc, c.Timestamp
	}
	for i, c := range a.CoCreators {
		x := grow(&w.Cooperation.CoCreators, i)
		x.UID, x.SecUID, x.Nickname, x.Avatar = c.UID, c.SecUID, c.Nickname, oneURL(c.AvatarURL)
		x.Role, x.FollowStatus = c.RoleTitle, int(c.FollowStatus)
	}
	for _, e := range a.TextExtras {
		w.Extra = append(w.Extra, commentExtra{Start: int(e.Start), End: int(e.End), Type: int(e.Type), SecUID: e.SecUID})
	}
	return w
}

// readablePictures is urls without the VVIC originals the App lists first,
// which nothing here decodes: each would be downloaded whole before the JPEG
// after it (seen 2026-12-24). They stay where there is nothing else.
func readablePictures(urls []string) []string {
	out := slices.DeleteFunc(slices.Clone(urls), func(u string) bool { return strings.Contains(u, "_vvic~") })
	if len(out) == 0 {
		return urls
	}
	return out
}

func oneURL(u string) addr {
	if u == "" {
		return addr{}
	}
	return addr{URLs: []string{u}}
}

func appAddr(s omodel.PlayStream) addr {
	return addr{URLs: s.URLs, W: int(s.Width), H: int(s.Height), Size: s.DataSize}
}

// alloc and grow fill in aweme's parts, whose types have no names.
func alloc[T any](p **T) *T {
	*p = new(T)
	return *p
}

func grow[T any](s *[]T, i int) *T {
	var zero T
	*s = append(*s, zero)
	return &(*s)[i]
}
