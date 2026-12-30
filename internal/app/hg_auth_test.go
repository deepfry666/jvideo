package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

type fakeHGAccount struct {
	mu          sync.Mutex
	loggedIn    bool
	account     hg.Account
	polls       []hg.QRPollResult
	pollErr     error
	cancelled   []string
	logouts     int
	cookieCalls int
	cookieErr   error
	cookieAcc   hg.Account

	hist      []hg.CloudProgress
	singleErr error // book_type=4 history fails
	favs      []hg.CloudFavorite
	// shelfFront lists a series added to the shelf first, collected now, as
	// Hongguo's shelf does; without it the add goes last, undated.
	shelfFront bool
	upcoming   []hg.CloudReservation
	online     []hg.CloudReservation

	uploads       []hg.CloudProgress
	uploadGo      chan struct{} // when set, each upload waits for a value
	favWrites     []string
	favErr        error
	reserves      []string
	resvDeletes   []fakeHGResvDelete
	resvDeleteErr error
	uploadErr     error

	sentDanmaku []hg.Danmaku // with At and Text as sent, ID the series and episode
	danmakuErr  error
}

type fakeHGResvDelete struct {
	itemIDs []string
	online  bool
}

func qrPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var testQRImage []byte

func (f *fakeHGAccount) Reconfigure(hg.Config) {}
func (f *fakeHGAccount) LoggedIn() bool        { f.mu.Lock(); defer f.mu.Unlock(); return f.loggedIn }
func (f *fakeHGAccount) CurrentAccount() hg.Account {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.account
}
func (f *fakeHGAccount) Logout() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loggedIn, f.account = false, hg.Account{}
	f.logouts++
	return nil
}
func (f *fakeHGAccount) QRGenerate(context.Context) (hg.QRCode, error) {
	return hg.QRCode{AttemptID: "attempt-1", ImageBytes: testQRImage}, nil
}
func (f *fakeHGAccount) QRPoll(context.Context, string) (hg.QRPollResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pollErr != nil {
		err := f.pollErr
		f.pollErr = nil
		return hg.QRPollResult{}, err
	}
	if len(f.polls) == 0 {
		return hg.QRPollResult{Status: hg.QRWaiting}, nil
	}
	res := f.polls[0]
	f.polls = f.polls[1:]
	return res, nil
}
func (f *fakeHGAccount) QRComplete(context.Context, string) (hg.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loggedIn = true
	f.account = hg.Account{BizUserID: "7001", Name: "追剧达人"}
	return f.account, nil
}
func (f *fakeHGAccount) LoginWithCookies(_ context.Context, cookies map[string]string, _ string) (hg.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookieCalls++
	if f.cookieErr != nil {
		return hg.Account{}, f.cookieErr
	}
	if !hg.HasAuthSession(cookies) {
		return hg.Account{}, errors.New("官网尚未下发登录态，请重新完成登录")
	}
	f.loggedIn = true
	acc := f.cookieAcc
	if acc.BizUserID == "" {
		acc = hg.Account{BizUserID: "7002", Name: "短信追剧用户"}
	}
	f.account = acc
	return acc, nil
}
func (f *fakeHGAccount) QRCancel(id string) {
	f.mu.Lock()
	f.cancelled = append(f.cancelled, id)
	f.mu.Unlock()
}
func (f *fakeHGAccount) AccountProfile(context.Context) (hg.Account, error) {
	return f.CurrentAccount(), nil
}
func (f *fakeHGAccount) CloudHistory(_ context.Context, bookType, offset, _ int) (hg.CloudHistoryPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if bookType == hg.BookTypeSingle && f.singleErr != nil {
		return hg.CloudHistoryPage{}, f.singleErr
	}
	if offset > 0 {
		return hg.CloudHistoryPage{NextOffset: offset}, nil
	}
	var items []hg.CloudProgress
	for _, p := range f.hist {
		if cmp.Or(p.BookType, hg.BookTypeSeries) == bookType {
			items = append(items, p)
		}
	}
	return hg.CloudHistoryPage{Items: items, NextOffset: len(items), HasMore: true}, nil
}
func (f *fakeHGAccount) UploadCloudProgress(ctx context.Context, p hg.CloudProgress) error {
	f.mu.Lock()
	f.uploads = append(f.uploads, p)
	gate := f.uploadGo
	err := f.uploadErr
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}
func (f *fakeHGAccount) CloudFavorites(context.Context) ([]hg.CloudFavorite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.favs), nil
}
func (f *fakeHGAccount) SetCloudFavorite(_ context.Context, id string, add bool) ([]hg.CloudFavorite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.favWrites = append(f.favWrites, onOff(add, "+", "-")+id)
	if f.favErr != nil {
		return nil, f.favErr
	}
	f.favs = slices.DeleteFunc(f.favs, func(x hg.CloudFavorite) bool { return x.Series.ID == id })
	if add && f.shelfFront {
		f.favs = slices.Insert(f.favs, 0, hg.CloudFavorite{Series: hg.Series{ID: id}, CollectedAt: time.Now()})
	} else if add {
		f.favs = append(f.favs, hg.CloudFavorite{Series: hg.Series{ID: id}})
	}
	return slices.Clone(f.favs), nil
}
func (f *fakeHGAccount) CloudReservations(_ context.Context, online bool) ([]hg.CloudReservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(onOff(online, f.online, f.upcoming)), nil
}
func (f *fakeHGAccount) CloudReserve(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reserves = append(f.reserves, id)
	f.upcoming = append(f.upcoming, hg.CloudReservation{ItemID: id, Series: hg.Series{ID: id, Title: "新季"}})
	return nil
}

func (f *fakeHGAccount) DeleteCloudReservations(_ context.Context, itemIDs []string, online bool) ([]hg.CloudReservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resvDeletes = append(f.resvDeletes, fakeHGResvDelete{itemIDs: slices.Clone(itemIDs), online: online})
	if f.resvDeleteErr != nil {
		return nil, f.resvDeleteErr
	}
	drop := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		drop[id] = true
	}
	target := &f.upcoming
	if online {
		target = &f.online
	}
	*target = slices.DeleteFunc(*target, func(r hg.CloudReservation) bool {
		if r.ItemID != "" && drop[r.ItemID] {
			return true
		}
		return drop[strings.TrimPrefix(r.Series.ID, "reservation:")]
	})
	return slices.Clone(*target), nil
}

func (f *fakeHGAccount) SendDanmaku(_ context.Context, seriesID, episodeID string, at time.Duration, text string) (hg.Danmaku, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sentDanmaku = append(f.sentDanmaku, hg.Danmaku{ID: seriesID + "/" + episodeID, At: at, Text: text})
	if f.danmakuErr != nil {
		return hg.Danmaku{}, f.danmakuErr
	}
	return hg.Danmaku{ID: "7710000000000000001", At: at, Text: text}, nil
}

func (f *fakeHGAccount) snapshot() (uploads []hg.CloudProgress, favWrites []string, cancelled []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.uploads), slices.Clone(f.favWrites), slices.Clone(f.cancelled)
}

func newHGAuthTestApp(t *testing.T, acct *fakeHGAccount) (*app, *ui.Tester) {
	t.Helper()
	testQRImage = qrPNG(t)
	a, tt := newHGTestApp(t, &stubHGService{})
	a.newHGAccount = func(hg.Service) hgAccountAPI { return acct }
	a.switchMode(modeHongguo)
	tt.Frame()
	return a, tt
}

func TestHGDiscoverRefreshesOnAccountChange(t *testing.T) {
	acct := &fakeHGAccount{}
	svc := &stubHGService{discoverFn: func(_ context.Context, channel, cursor string) (hg.Page[hg.Series], error) {
		name := cmp.Or(acct.CurrentAccount().Name, "游客")
		return hg.Page[hg.Series]{Items: []hg.Series{{ID: name, Title: name + "的推荐", Score: "9"}}}, nil
	}}
	a, tt := newHGTestApp(t, svc)
	a.newHGAccount = func(hg.Service) hgAccountAPI { return acct }
	h := a.ensureHG()
	h.root = hgRootDiscover
	a.switchMode(modeHongguo)
	l := h.discoverList("推荐")
	waitFor := func(name string) {
		t.Helper()
		waitUntil(t, a, tt, name, func() bool { return l.loaded && !l.loading })
		tt.Frame()
		if len(l.items) != 1 || l.items[0].ID != name || !tt.HasText(name+"的推荐") {
			t.Fatalf("want %s, got %+v", name, l.items)
		}
	}
	waitFor("游客")
	for _, name := range []string{"甲", "乙"} {
		acc := hg.Account{BizUserID: name, Name: name}
		l.cursor = "old"
		acct.mu.Lock()
		acct.account, acct.loggedIn = acc, true
		acct.mu.Unlock()
		a.hgOnLoginSuccess(acc)
		if l.cursor != "" || len(l.items) != 0 {
			t.Fatal("previous recommendations survived login")
		}
		waitFor(name)
	}
	a.hgLogout()
	waitFor("游客")
}

func TestHGQRLoginModalSignsIn(t *testing.T) {
	old := hgQRPollInterval
	hgQRPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { hgQRPollInterval = old })
	acct := &fakeHGAccount{polls: []hg.QRPollResult{{Status: hg.QRScanned}, {Status: hg.QRConfirmed}}}
	a, tt := newHGAuthTestApp(t, acct)

	if err := tt.Click("登录"); err != nil {
		t.Fatalf("登录 pill: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if !a.hg.auth.loginOpen || !tt.HasText("扫码登录红果短剧") {
		t.Fatalf("login dialog not open: %q", tt.Texts())
	}
	waitUntil(t, a, tt, "signed in", func() bool { return a.hg.auth.signedIn })
	tt.Frame()
	if a.hg.auth.loginOpen || !tt.HasText("已登录红果账号：追剧达人") {
		t.Fatalf("after login: open=%v texts=%q", a.hg.auth.loginOpen, tt.Texts())
	}
	if !tt.HasText("追剧达人") {
		t.Fatalf("account capsule missing: %q", tt.Texts())
	}
}

func TestHGLoginDialogCloseCancelsAttempt(t *testing.T) {
	old := hgQRPollInterval
	hgQRPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { hgQRPollInterval = old })
	acct := &fakeHGAccount{}
	a, tt := newHGAuthTestApp(t, acct)
	a.hgOpenLogin()
	waitUntil(t, a, tt, "qr shown", func() bool { return a.hg.auth.qrBmp != nil && tt.HasText("请使用红果短剧 App 扫码登录") })
	a.switchMode(modeDouyin)
	if a.hg.auth.loginOpen {
		t.Fatal("login dialog survived the mode switch")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, cancelled := acct.snapshot(); slices.Contains(cancelled, "attempt-1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("QR attempt not cancelled")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestHGSettingsShowsHongguoAccount(t *testing.T) {
	acct := &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "1", Name: "追剧达人"}}
	a, tt := newHGAuthTestApp(t, acct)
	a.openSettings(settingsChannels)
	tt.Frame()
	if !tt.HasText("红果账号") || !tt.HasText("追剧达人") || !tt.HasText("退出登录") {
		t.Fatalf("channels page: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "高级 · 红果签名与设备")
	tt.Frame()
	if !tt.HasText("红果匿名设备") {
		t.Fatalf("hongguo advanced section: %q", tt.Texts())
	}
}

func TestHGTrackKeepsPhoneShelfOrder(t *testing.T) {
	newest := hg.Series{ID: "7300000000000000101", Title: "手机新收藏"}
	older := hg.Series{ID: "7300000000000000102", Title: "最近重看"}
	local := hg.Series{ID: "7300000000000000103", Title: "仅在电脑收藏"}
	acct := &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "1"}, favs: []hg.CloudFavorite{
		{Series: newest}, {Series: older, CollectedAt: time.Now().Add(-time.Hour)},
	}}
	a, tt := newHGAuthTestApp(t, acct)
	for _, s := range []hg.Series{older, local} {
		if _, err := a.hg.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.hg.hist.RecordProgress(older, hg.Episode{ID: "ep", Index: 3}, 12*time.Second); err != nil {
		t.Fatal(err)
	}
	a.hgSelectRoot(hgRootTrack)
	waitUntil(t, a, tt, "phone shelf", func() bool { return tt.HasText(newest.Title) })
	first, ok1 := tt.Find(newest.Title)
	second, ok2 := tt.Find(older.Title)
	third, ok3 := tt.Find(local.Title)
	if !ok1 || !ok2 || !ok3 || first.Y >= second.Y || second.Y >= third.Y || !tt.HasText("我的追剧 (3)") {
		t.Fatalf("phone shelf then local: %q", tt.Texts())
	}
}

// Signed in, 追剧 is one page: each tab lists this device's and the
// account's entries together, a series once, and logging out leaves only
// this device's.
func TestHGTrackMergesDeviceAndAccount(t *testing.T) {
	now := time.Now()
	const (
		localFav  = "7300000000000000010"
		both      = "7300000000000000011"
		cloudFav  = "7300000000000000001"
		single    = "7300000000000000012"
		cloudSoon = "7300000000000000004"
		localSoon = "7300000000000000005"
	)
	acct := &fakeHGAccount{
		loggedIn: true,
		account:  hg.Account{BizUserID: "1", Name: "追剧达人"},
		favs:     []hg.CloudFavorite{{Series: hg.Series{ID: cloudFav, Title: "云端追的剧", EpisodeCount: 80}, CollectedAt: now.Add(-time.Hour)}},
		hist: []hg.CloudProgress{
			{Series: hg.Series{ID: cloudFav, Title: "云端追的剧"}, EpisodeIndex: 12, Position: 75 * time.Second, UpdatedAt: now.Add(-time.Minute)},
			{Series: hg.Series{ID: both, Title: "两边都看的剧"}, EpisodeIndex: 5, Position: 30 * time.Second, UpdatedAt: now.Add(time.Hour)},
			{Series: hg.Series{ID: single, Title: "单集漫剧"}, EpisodeIndex: 1, EpisodeCount: 1, Position: 42 * time.Second, UpdatedAt: now.Add(-2 * time.Hour), BookType: hg.BookTypeSingle},
		},
		upcoming: []hg.CloudReservation{
			{Series: hg.Series{ID: "reservation:7500000000000000001", Title: "下月新剧", ReleaseStatus: hg.ReleaseUpcoming}, PublishText: "12月8日上线"},
			{Series: hg.Series{ID: cloudSoon, Title: "云端待上线", ReleaseStatus: hg.ReleaseUpcoming}, Playable: true},
		},
		online: []hg.CloudReservation{{Series: hg.Series{ID: "7300000000000000003", Title: "已开播的剧"}, Online: true, Playable: true}},
	}
	a, tt := newHGAuthTestApp(t, acct)
	h := a.hg
	if err := h.hist.RecordProgress(hg.Series{ID: localFav, Title: "本机追的剧"}, hg.Episode{ID: "e1", Index: 2}, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := h.hist.ToggleFavorite(hg.Series{ID: localFav, Title: "本机追的剧"}); err != nil {
		t.Fatal(err)
	}
	if err := h.hist.RecordProgress(hg.Series{ID: both, Title: "两边都看的剧"}, hg.Episode{ID: "e2", Index: 2}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := h.res.Reserve(hg.ReservationEntry{SeriesID: localSoon, Title: "本机待上线"}, now); err != nil {
		t.Fatal(err)
	}
	a.hgSelectRoot(hgRootTrack)
	waitUntil(t, a, tt, "cloud lists loaded", func() bool {
		au := &a.hg.auth
		return au.histLoaded && au.favLoaded && au.resvLoaded
	})
	tt.Frame()
	if texts := tt.Texts(); slices.Contains(texts, "本机") || slices.Contains(texts, "红果账号") {
		t.Fatalf("source switcher still shown: %q", texts)
	}
	for _, want := range []string{"我的追剧 (2)", "最近观看 (4)", "我的预约 (4)", "刷新",
		"云端追的剧", "看到第 12 集 · 01:15", "共80集", "本机追的剧", "仅本机", "同步到账号"} {
		if !tt.HasText(want) {
			t.Fatalf("我的追剧 lacks %q: %q", want, tt.Texts())
		}
	}
	if r, ok := tt.Find("看到第 12 集 · 01:15"); !ok || r.W >= 200 {
		t.Fatalf("progress pill stretched: %+v (%v)", r, ok)
	}
	if err := tt.Click("同步到账号"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "local favorite synced", func() bool { return !tt.HasText("仅本机") })
	if _, w, _ := acct.snapshot(); !slices.Equal(w, []string{"+" + localFav}) {
		t.Fatalf("writes = %v", w)
	}

	if err := tt.Click("最近观看 (4)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"两边都看的剧", "看到第 5 集 · 00:30", "单集漫剧", "看到第 1 集 · 00:42", "共1集", "删除记录"} {
		if !tt.HasText(want) {
			t.Fatalf("最近观看 lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("看到第 2 集 · 00:05") {
		t.Fatal("older device record shown over the account's newer one")
	}

	if err := tt.Click("我的预约 (4)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"下月新剧", "12月8日上线", "云端待上线", "开启本机提醒", "本机待上线", "取消预约", "已开播的剧", "立即观看"} {
		if !tt.HasText(want) {
			t.Fatalf("我的预约 lacks %q: %q", want, tt.Texts())
		}
	}
	_ = tt.Click("下月新剧")
	tt.Frame()
	if a.hg.top() != nil {
		t.Fatalf("non-playable reservation opened page %+v", a.hg.top())
	}
	if err := tt.Click("开启本机提醒"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := h.res.Get(cloudSoon); !ok || tt.HasText("开启本机提醒") {
		t.Fatalf("local reminder not added: %q", tt.Texts())
	}

	a.hgLogout()
	tt.Frame()
	for _, gone := range []string{"云端待上线", "下月新剧", "已开播的剧"} {
		if gone == "云端待上线" {
			continue // now reminded on this device too
		}
		if tt.HasText(gone) {
			t.Fatalf("account reservation %q left after logout: %q", gone, tt.Texts())
		}
	}
	if !tt.HasText("我的预约 (2)") || !tt.HasText("本机待上线") || !tt.HasText("取消预约") {
		t.Fatalf("device reservations after logout: %q", tt.Texts())
	}
	if !tt.HasText("我的追剧 (1)") || !tt.HasText("最近观看 (2)") {
		t.Fatalf("tab counts after logout: %q", tt.Texts())
	}
	if err := tt.Click("最近观看 (2)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("单集漫剧") || !tt.HasText("看到第 2 集 · 00:05") || !tt.HasText("本机追的剧") {
		t.Fatalf("最近观看 after logout: %q", tt.Texts())
	}
}

// A series the phone put in 追剧 shows as 追剧 on the detail page, and taking
// it out there takes it off the account.
func TestHGCloudFavoriteOnDetailPage(t *testing.T) {
	const id = "7300000000000000001"
	acct := &fakeHGAccount{
		loggedIn: true,
		account:  hg.Account{BizUserID: "1"},
		favs:     []hg.CloudFavorite{{Series: hg.Series{ID: id, Title: "手机追的剧"}}},
	}
	a, tt := newHGAuthTestApp(t, acct)
	waitUntil(t, a, tt, "shelf loaded", func() bool { return a.hg.auth.favLoaded })
	a.hgOpenDetail(hg.Series{ID: id, Title: "手机追的剧"})
	tt.Frame()
	if !tt.HasText("已追剧") {
		t.Fatalf("cloud favorite not shown: %q", tt.Texts())
	}
	if err := tt.Click("已追剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("已追剧") {
		t.Fatalf("still 已追剧 after removing: %q", tt.Texts())
	}
	waitUntil(t, a, tt, "removal written", func() bool { _, w, _ := acct.snapshot(); return slices.Equal(w, []string{"-" + id}) })
	if a.hg.hist.IsFavorited(id) || hgIsFavorited(a.hg, id) {
		t.Fatal("series still in 追剧")
	}
}

// Single videos are read after series; when they fail, the series still show.
func TestHGCloudHistoryKeepsSeriesWhenSingleVideosFail(t *testing.T) {
	acct := &fakeHGAccount{
		hist: []hg.CloudProgress{
			{Series: hg.Series{ID: "1"}, EpisodeIndex: 3, UpdatedAt: time.Unix(100, 0)},
			{Series: hg.Series{ID: "2"}, EpisodeIndex: 1, UpdatedAt: time.Unix(200, 0), BookType: hg.BookTypeSingle},
		},
	}
	got, _, err := hg.ReadCloudHistory(context.Background(), acct, nil)
	if err != nil || len(got) != 2 || got[0].Series.ID != "2" {
		t.Fatalf("both types = %+v, %v", got, err)
	}
	acct.singleErr = errors.New("boom")
	got, _, err = hg.ReadCloudHistory(context.Background(), acct, nil)
	if err != nil || len(got) != 1 || got[0].Series.ID != "1" {
		t.Fatalf("single videos failing = %+v, %v", got, err)
	}
}

func TestHGMergedProgressResumesNewerRecord(t *testing.T) {
	a, tt := newHGTestApp(t, &stubHGService{})
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	series := hg.Series{ID: "7300000000000000009", Title: "剧"}
	eps := make([]hg.Episode, 10)
	for i := range eps {
		eps[i] = hg.Episode{ID: "ep" + string(rune('a'+i)), Index: i + 1}
	}
	if err := h.hist.RecordProgress(series, eps[2], 40*time.Second); err != nil {
		t.Fatal(err)
	}
	local, _ := h.hist.Get(series.ID)

	h.auth.setCloudHistory([]hg.CloudProgress{{Series: series, EpisodeID: "epg", EpisodeIndex: 7, Position: 90 * time.Second, UpdatedAt: local.UpdatedAt.Add(time.Minute)}})
	e, ok := hgMergedProgress(h, series.ID)
	if !ok || hgResumeEpisodeIndex(eps, e) != 6 || h.savedPosition(series.ID, eps[6]) != 90*time.Second {
		t.Fatalf("newer cloud: idx=%d pos=%v", hgResumeEpisodeIndex(eps, e), h.savedPosition(series.ID, eps[6]))
	}
	if h.savedPosition(series.ID, eps[0]) != 0 {
		t.Fatal("cloud position applied to episode 1")
	}

	// The further record stands whichever is newer (#1026).
	h.auth.setCloudHistory([]hg.CloudProgress{{Series: series, EpisodeID: "epg", EpisodeIndex: 7, Position: 90 * time.Second, UpdatedAt: local.UpdatedAt.Add(-time.Hour)}})
	if e, _ := hgMergedProgress(h, series.ID); hgResumeEpisodeIndex(eps, e) != 6 {
		t.Fatal("older further cloud record did not stand")
	}
	h.auth.setCloudHistory([]hg.CloudProgress{{Series: series, EpisodeID: "epb", EpisodeIndex: 2, Position: 90 * time.Second, UpdatedAt: local.UpdatedAt.Add(time.Hour)}})
	if e, _ := hgMergedProgress(h, series.ID); hgResumeEpisodeIndex(eps, e) != 2 {
		t.Fatal("newer cloud record behind took this device back")
	}

	h.auth.setCloudHistory([]hg.CloudProgress{{Series: hg.Series{ID: "7300000000000000010"}, EpisodeID: "unknown", EpisodeIndex: 0, Position: time.Minute, UpdatedAt: time.Now().Add(time.Hour)}})
	if _, ok := hgMergedProgress(h, "7300000000000000010"); ok {
		t.Fatal("cloud record without an episode became a resume point")
	}
}

func TestHGProgressUploadThrottlesAndCoalesces(t *testing.T) {
	acct := &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "1"}, uploadGo: make(chan struct{})}
	a, _ := newHGAuthTestApp(t, acct)
	series := hg.Series{ID: "7300000000000000001", EpisodeCount: 50}
	ep := hg.Episode{ID: "7400000000000000001", Index: 3}

	a.hgSyncProgress(series, ep, 10*time.Second, time.Minute, true)
	a.hgSyncProgress(series, ep, 12*time.Second, time.Minute, false) // inside 30 s
	a.hgSyncProgress(series, ep, 20*time.Second, time.Minute, true)  // waits behind the first
	a.hgSyncProgress(series, ep, 25*time.Second, time.Minute, true)  // replaces the waiting one
	waitForUploads := func(n int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			if ups, _, _ := acct.snapshot(); len(ups) >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %d uploads", n)
			}
			select {
			case fn := <-a.posted:
				fn()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	waitForUploads(1)
	acct.uploadGo <- struct{}{}
	waitForUploads(2)
	acct.uploadGo <- struct{}{}
	ups, _, _ := acct.snapshot()
	if len(ups) != 2 || ups[0].Position != 10*time.Second || ups[1].Position != 25*time.Second || ups[1].EpisodeIndex != 3 || ups[1].EpisodeCount != 50 {
		t.Fatalf("uploads = %+v", ups)
	}
}

func TestHGLogoutWipesAccountStateAndDropsLateReplies(t *testing.T) {
	acct := &fakeHGAccount{
		loggedIn: true,
		account:  hg.Account{BizUserID: "1", Name: "追剧达人"},
		hist:     []hg.CloudProgress{{Series: hg.Series{ID: "7300000000000000002"}, EpisodeIndex: 2, UpdatedAt: time.Now()}},
		favs:     []hg.CloudFavorite{{Series: hg.Series{ID: "7300000000000000001", Title: "甲"}}},
		uploadGo: make(chan struct{}),
	}
	a, tt := newHGAuthTestApp(t, acct)
	waitUntil(t, a, tt, "cloud loaded", func() bool { return a.hg.auth.histLoaded && a.hg.auth.favLoaded })
	a.hgSyncProgress(hg.Series{ID: "7300000000000000005"}, hg.Episode{ID: "1", Index: 1}, time.Minute, 0, true)
	gen := a.hg.auth.gen

	a.hg.auth.accountOpen = true
	tt.Frame()
	if err := tt.Click("退出登录"); err != nil {
		t.Fatal(err)
	}
	au := &a.hg.auth
	if au.signedIn || len(au.hist) != 0 || len(au.favs) != 0 || au.histBy != nil || au.gen != gen+1 || acct.logouts != 1 {
		t.Fatalf("state after logout: %+v", au)
	}
	close(acct.uploadGo)
	deadline := time.After(200 * time.Millisecond)
	for done := false; !done; {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			done = true
		}
	}
	if _, ok := au.histBy["7300000000000000005"]; ok || au.upBusy {
		t.Fatal("upload reply from before logout landed in the new state")
	}
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("login pill missing after logout: %q", tt.Texts())
	}
}

func TestHGFavoriteToggleSyncsAccount(t *testing.T) {
	acct := &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "1"}}
	a, tt := newHGAuthTestApp(t, acct)
	s := hg.Series{ID: "7300000000000000001", Title: "甲"}
	a.hgToggleFavorite(s)
	waitUntil(t, a, tt, "favorite written", func() bool { _, w, _ := acct.snapshot(); return len(w) == 1 })

	acct.mu.Lock()
	acct.favErr = errors.New("收藏暂时未同步，请稍后重试")
	acct.mu.Unlock()
	a.hgToggleFavorite(s)
	waitUntil(t, a, tt, "failure toast", func() bool {
		return tt.HasText("红果账号追剧没同步上：收藏暂时未同步，请稍后重试")
	})
	if _, w, _ := acct.snapshot(); !slices.Equal(w, []string{"+7300000000000000001", "-7300000000000000001"}) {
		t.Fatalf("writes = %v", w)
	}
	if a.hg.hist.IsFavorited(s.ID) {
		t.Fatal("local favorite does not follow the user's toggle")
	}
}

func TestHGWebSMSLoginSignsIn(t *testing.T) {
	oldQR, oldWeb := hgQRPollInterval, hgWebPollInterval
	hgQRPollInterval = 5 * time.Millisecond
	hgWebPollInterval = 5 * time.Millisecond
	t.Cleanup(func() {
		hgQRPollInterval = oldQR
		hgWebPollInterval = oldWeb
	})

	acct := &fakeHGAccount{}
	a, tt := newHGAuthTestApp(t, acct)

	var cmu sync.Mutex
	cookies := map[string]string{}
	cleared := false
	a.hg.auth.webCookies = func() (map[string]string, error) {
		cmu.Lock()
		defer cmu.Unlock()
		out := make(map[string]string, len(cookies))
		for k, v := range cookies {
			out[k] = v
		}
		return out, nil
	}
	a.hg.auth.clearWebState = func() {
		cmu.Lock()
		cleared = true
		cookies = map[string]string{}
		cmu.Unlock()
	}

	if err := tt.Click("登录"); err != nil {
		t.Fatalf("登录 pill: %v", err)
	}
	tt.Frame()
	if err := tt.Click("短信 / 网页登录"); err != nil {
		t.Fatalf("短信 / 网页登录 button: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if !a.hg.auth.webMode || !tt.HasText("短信 / 网页登录红果短剧") {
		t.Fatalf("web login mode not open: webMode=%v texts=%q", a.hg.auth.webMode, tt.Texts())
	}
	waitUntil(t, a, tt, "stale cookies cleared", func() bool {
		cmu.Lock()
		defer cmu.Unlock()
		return cleared
	})

	cmu.Lock()
	cookies["sessionid"] = "sms-session-123"
	cmu.Unlock()

	waitUntil(t, a, tt, "signed in via web SMS", func() bool { return a.hg.auth.signedIn })
	tt.Frame()
	if a.hg.auth.loginOpen || a.hg.auth.webMode || !tt.HasText("已登录红果账号：短信追剧用户") {
		t.Fatalf("after SMS login: open=%v webMode=%v texts=%q", a.hg.auth.loginOpen, a.hg.auth.webMode, tt.Texts())
	}
}

func TestHGWebSMSLoginShowsErrorAndAllowsFreshSession(t *testing.T) {
	oldWeb := hgWebPollInterval
	hgWebPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { hgWebPollInterval = oldWeb })

	acct := &fakeHGAccount{cookieErr: hg.ErrAccountNotProvisioned}
	a, tt := newHGAuthTestApp(t, acct)

	var cmu sync.Mutex
	cookies := map[string]string{"sessionid": "unprovisioned-sess"}
	a.hg.auth.webCookies = func() (map[string]string, error) {
		cmu.Lock()
		defer cmu.Unlock()
		out := make(map[string]string, len(cookies))
		for k, v := range cookies {
			out[k] = v
		}
		return out, nil
	}
	// Do not clear so the initial session triggers immediately after start.
	a.hg.auth.clearWebState = func() {}
	a.hgOpenWebLogin()

	// Seed a fresh cookie after prevSig is captured.
	waitUntil(t, a, tt, "web login ready", func() bool {
		return a.hg.auth.webStatus == "支持手机号短信验证码、红果 App 或抖音扫码登录"
	})
	cmu.Lock()
	cookies["sessionid"] = "unprovisioned-sess-2"
	cmu.Unlock()
	waitUntil(t, a, tt, "unprovisioned error shown", func() bool {
		return a.hg.auth.webErr == hg.ErrAccountNotProvisioned.Error()
	})
	time.Sleep(25 * time.Millisecond)
	acct.mu.Lock()
	callsAfterFail := acct.cookieCalls
	acct.cookieErr = nil
	acct.mu.Unlock()
	if callsAfterFail != 1 {
		t.Fatalf("cookieCalls = %d, want 1 (should not spin on same failed session)", callsAfterFail)
	}

	cmu.Lock()
	cookies["sessionid"] = "provisioned-sess-3"
	cmu.Unlock()
	waitUntil(t, a, tt, "signed in with fresh session", func() bool { return a.hg.auth.signedIn })
}

func TestHGQRNonTransientErrorSurfaced(t *testing.T) {
	oldQR := hgQRPollInterval
	hgQRPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { hgQRPollInterval = oldQR })

	acct := &fakeHGAccount{pollErr: errors.New("官网要求额外安全验证，请改用短信/网页登录")}
	a, tt := newHGAuthTestApp(t, acct)
	a.hgOpenLogin()
	waitUntil(t, a, tt, "qr error surfaced", func() bool {
		return a.hg.auth.qrErr == "官网要求额外安全验证，请改用短信/网页登录"
	})
	tt.Frame()
	if !tt.HasText("官网要求额外安全验证，请改用短信/网页登录") {
		t.Fatalf("QR poll error not visible in UI: %q", tt.Texts())
	}
}
