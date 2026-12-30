package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/hg"
)

var (
	hgCloudUploadInterval  = 30 * time.Second
	hgCloudUploadMinDelta  = 5 * time.Second
	hgCloudUploadRetryWait = 15 * time.Second
	hgCloudRefreshInterval = 2 * time.Minute
	hgCloudRefocusMinIdle  = 45 * time.Second
	hgCloseFlushTimeout    = 2 * time.Second
)

const (
	hgDesktopUploadMaxRetries = 5
	hgCloudHistoryCacheFile   = "hongguo-cloud-history.json"
)

type hgCloudHistoryCache struct {
	AccountID string             `json:"account_id"`
	Items     []hg.CloudProgress `json:"items"`
}

func (a *app) hgCloudHistoryCachePath() string {
	dir := a.hgDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, hgCloudHistoryCacheFile)
}

func (a *app) hgLoadCloudHistoryCache(au *hgAuth) {
	path := a.hgCloudHistoryCachePath()
	if path == "" || au == nil || !au.signedIn || au.account.BizUserID == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cache hgCloudHistoryCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return
	}
	if cache.AccountID != au.account.BizUserID || len(cache.Items) == 0 {
		return
	}
	au.setCloudHistory(cache.Items)
}

func (a *app) hgSaveCloudHistoryCache(accountID string, items []hg.CloudProgress) {
	path := a.hgCloudHistoryCachePath()
	if path == "" || accountID == "" {
		return
	}
	data, err := json.Marshal(hgCloudHistoryCache{AccountID: accountID, Items: items})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hg-cloud-history-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	_ = f.Chmod(0o600)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = os.Rename(tmp, path)
}

func (a *app) hgRemoveCloudHistoryCache() {
	if path := a.hgCloudHistoryCachePath(); path != "" {
		_ = os.Remove(path)
	}
}

const (
	hgWebLoginURL     = "https://hongguoduanju.com/"
	hgWebCookieDomain = "hongguoduanju.com"

	hgWebLoginScrollableDialog = `document.addEventListener("DOMContentLoaded", () => {
	const style = document.createElement("style");
	style.textContent = '[role="dialog"]{overflow-x:hidden!important;overflow-y:auto!important;overscroll-behavior:contain}';
	document.head.appendChild(style);
});`
)

var (
	hgQRPollInterval  = 2 * time.Second
	hgWebPollInterval = 500 * time.Millisecond
)

// hgAccountAPI is what MyHongguo needs from the signed-in account side;
// *hg.AccountService implements it.
type hgAccountAPI interface {
	Reconfigure(cfg hg.Config)
	LoggedIn() bool
	CurrentAccount() hg.Account
	Logout() error
	QRGenerate(ctx context.Context) (hg.QRCode, error)
	QRPoll(ctx context.Context, attemptID string) (hg.QRPollResult, error)
	QRComplete(ctx context.Context, attemptID string) (hg.Account, error)
	QRCancel(attemptID string)
	LoginWithCookies(ctx context.Context, cookies map[string]string, token string) (hg.Account, error)
	AccountProfile(ctx context.Context) (hg.Account, error)
	CloudHistory(ctx context.Context, bookType, offset, limit int) (hg.CloudHistoryPage, error)
	UploadCloudProgress(ctx context.Context, p hg.CloudProgress) error
	CloudFavorites(ctx context.Context) ([]hg.CloudFavorite, error)
	SetCloudFavorite(ctx context.Context, seriesID string, add bool) ([]hg.CloudFavorite, error)
	CloudReservations(ctx context.Context, online bool) ([]hg.CloudReservation, error)
	CloudReserve(ctx context.Context, seriesID string) error
	DeleteCloudReservations(ctx context.Context, itemIDs []string, online bool) ([]hg.CloudReservation, error)
	SendDanmaku(ctx context.Context, seriesID, episodeID string, at time.Duration, text string) (hg.Danmaku, error)
}

// hgAuth is the signed-in account state. Logout replaces it wholesale, so
// the cloud caches go with the account and gen moves on.
type hgAuth struct {
	api      hgAccountAPI
	checked  bool
	gen      int
	signedIn bool
	account  hg.Account

	loginOpen   bool
	accountOpen bool
	qrID        string
	qrBmp       *ui.Bitmap
	qrStatus    hg.QRStatus
	qrMsg       string
	qrErr       string
	qrLoading   bool
	qrGen       int
	qrCancel    context.CancelFunc

	webMode       bool
	webView       *mygo.WebView
	webStatus     string
	webErr        string
	webGen        int
	webCancel     context.CancelFunc
	webVerifying  bool
	webCookies    func() (map[string]string, error)
	clearWebState func()

	profileLoading bool
	profileErr     string
	hist           []hg.CloudProgress
	histBy         map[string]hg.CloudProgress
	histLoaded     bool
	histLoading    bool
	histRead       *hgHistoryRead
	histCancel     context.CancelFunc
	histWholeAt    time.Time // when the whole history was last read
	histErr        string
	favs           []hg.CloudFavorite
	favLoaded      bool
	favLoading     bool
	favErr         string
	resvOnline     []hg.CloudReservation
	resvUpcoming   []hg.CloudReservation
	resvLoaded     bool
	resvLoading    bool
	resvErr        string
	reserveBusy    map[string]bool
	resvDeleting   map[string]bool
	histSyncBusy   map[string]bool
	trackRev       uint64
	resRev         uint64

	upBusy       bool
	upPending    []hg.CloudProgress
	upDeferred   map[string]hg.CloudProgress
	upRetryTimer *time.Timer
	upRetries    int
	upCancel     context.CancelFunc
	upDone       chan struct{}
	upLastAt     time.Time
	upLastPos    time.Duration
	upLastEp     string
	upSentEp     string
	upSentPos    time.Duration

	lastRefreshAt  time.Time
	autoSyncAt     time.Time
	refreshStamped bool
	wasFocused     bool
	blurAt         time.Time
	windowFocused  func() bool // optional test hook for focus-regain sync
}

// hgAccount returns the account service, creating it on first use. It is
// nil when the service cannot hold an account (no profile directory).
func (a *app) hgAccount() hgAccountAPI {
	h := a.hg
	if h == nil || h.svc == nil {
		return nil
	}
	if h.auth.api == nil {
		if a.newHGAccount != nil {
			h.auth.api = a.newHGAccount(h.svc)
		} else if c, ok := h.svc.(*hg.Client); ok && h.cfg.ProfileDir != "" {
			h.auth.api = hg.NewAccountService(c)
		}
	}
	return h.auth.api
}

// hgCheckAuth restores a saved session once per app run and refreshes the
// account's cloud data behind it.
func (a *app) hgCheckAuth() {
	a.hgRestoreAuth()
	if h := a.hg; h != nil && h.auth.signedIn && h.auth.lastRefreshAt.IsZero() {
		a.hgRefreshCloud()
	}
}

// The global history panel only needs the session and history, not the shelf.
func (a *app) hgRestoreAuth() {
	h := a.hg
	if h == nil || h.auth.checked {
		return
	}
	api := a.hgAccount()
	if api == nil {
		return
	}
	h.auth.checked = true
	h.auth.signedIn = api.LoggedIn()
	h.auth.account = api.CurrentAccount()
	if h.auth.signedIn {
		a.hgLoadCloudHistoryCache(&h.auth)
	}
}

// hgRefreshCloud rereads the profile, history, shelf and reservations of the
// signed-in account. Each part skips while its last read is in flight.
func (a *app) hgRefreshCloud() {
	a.hgRefreshCloudAt(time.Now())
}

func (a *app) hgRefreshCloudAt(now time.Time) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn {
		return
	}
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	au.lastRefreshAt = now
	au.refreshStamped = true
	stale := func() bool { return a.hg != h || h.auth.gen != gen }
	if !au.profileLoading {
		au.profileLoading = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
			acc, err := api.AccountProfile(ctx)
			cancel()
			a.post(func() {
				if stale() {
					return
				}
				au.profileLoading = false
				au.profileErr = errText(err)
				if err == nil {
					au.account = acc
				}
			})
		}()
	}
	a.hgRefreshHistory()
	if !au.favLoading {
		au.favLoading = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
			favs, err := api.CloudFavorites(ctx)
			cancel()
			a.post(func() {
				if stale() {
					return
				}
				au.favLoading = false
				au.favErr = errText(err)
				if err == nil {
					au.favs, au.favLoaded = favs, true
					au.trackRev++
				}
			})
		}()
	}
	if !au.resvLoading {
		au.resvLoading = true
		go func() {
			// Both lists read every page, 20 a request (#344).
			ctx, cancel := context.WithTimeout(context.Background(), 2*hgRequestTimeout)
			upcoming, err := api.CloudReservations(ctx, false)
			var online []hg.CloudReservation
			if err == nil {
				online, err = api.CloudReservations(ctx, true)
			}
			cancel()
			a.post(func() {
				if stale() {
					return
				}
				au.resvLoading = false
				au.resvErr = errText(err)
				if err == nil {
					au.resvUpcoming, au.resvOnline, au.resvLoaded = upcoming, online, true
					au.resRev++
					a.hgApplyCloudOnlineReservations(h, online)
				}
			})
		}()
	}
}

// The Hub and 最近观看 share an in-flight read. Publish a private copy only
// after the UI has installed the same progress for the player to resume.
type hgHistoryRead struct {
	done  chan struct{}
	items []hg.CloudProgress
}

// The account's history has no limit, and is read whole now and then: every
// time while it is short, else at hgHistoryWholeEvery, with only what changed
// since read in between.
const (
	hgHistoryShort      = 2000
	hgHistoryWholeEvery = 30 * time.Minute
	hgRecentProgress    = 50 // the latest rows asked for before the history
)

// hgRecentReader is an account that tells its latest progress of every kind
// in one answer (#409).
type hgRecentReader interface {
	CloudReadProgress(ctx context.Context, bookTypes []int, limit int, lastMinReadTimestamps map[int]int64) (hg.CloudHistoryPage, error)
}

func (a *app) hgRefreshHistory() {
	h := a.hg
	if h == nil || !h.auth.signedIn || h.auth.api == nil || h.auth.histLoading {
		return
	}
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	read := &hgHistoryRead{done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	au.histLoading, au.histRead, au.histCancel = true, read, cancel
	var known func(hg.CloudProgress) bool
	if len(au.hist) > hgHistoryShort && time.Since(au.histWholeAt) < hgHistoryWholeEvery {
		have := maps.Clone(au.histBy)
		known = func(p hg.CloudProgress) bool {
			q, ok := have[p.Series.ID]
			return ok && !p.UpdatedAt.After(q.UpdatedAt)
		}
	}
	stale := func() bool { return a.hg != h || h.auth.gen != gen }
	go func() {
		defer cancel()
		// The latest rows first, so that what was watched on another device
		// just now resumes here before the whole history is in. They only add
		// to what is known: failing or empty, they change nothing.
		if r, ok := api.(hgRecentReader); ok {
			rctx, stop := context.WithTimeout(ctx, hgRequestTimeout)
			page, err := r.CloudReadProgress(rctx, []int{hg.BookTypeSeries, hg.BookTypeAlbum, hg.BookTypeSingle}, hgRecentProgress, nil)
			stop()
			if err != nil {
				log.Printf("hongguo: latest account progress: %v", err)
			} else if len(page.Items) > 0 {
				a.post(func() {
					if !stale() {
						au.addCloudHistory(page.Items)
					}
				})
			}
		}
		items, whole, err := hg.ReadCloudHistory(ctx, api, known)
		a.post(func() {
			defer close(read.done)
			if stale() {
				return
			}
			au.histLoading, au.histRead, au.histCancel = false, nil, nil
			au.histErr = errText(err)
			if err == nil {
				if whole {
					au.setCloudHistory(items)
					au.histWholeAt = time.Now()
				} else { // the rows not read stay as they were
					au.addCloudHistory(items)
				}
				a.hgSaveCloudHistoryCache(au.account.BizUserID, au.hist)
			}
			read.items = slices.Clone(au.hist)
		})
	}()
}

// addCloudHistory puts items over the rows known, the others staying.
func (au *hgAuth) addCloudHistory(items []hg.CloudProgress) {
	all := slices.Concat(items, au.hist)
	hg.SortCloudHistory(all)
	au.setCloudHistory(all)
}

func (au *hgAuth) setCloudHistory(items []hg.CloudProgress) {
	au.histBy = make(map[string]hg.CloudProgress, len(items))
	dedup := make([]hg.CloudProgress, 0, len(items))
	at := make(map[string]int, len(items))
	for _, p := range items {
		if p.Series.ID == "" {
			continue
		}
		if i, ok := at[p.Series.ID]; !ok {
			at[p.Series.ID] = len(dedup)
			dedup = append(dedup, p)
			au.histBy[p.Series.ID] = p
		} else {
			best := hg.MergeCloudProgressRecords(dedup[i], p)
			dedup[i] = best
			au.histBy[p.Series.ID] = best
		}
	}
	au.hist, au.histLoaded = dedup, true
	au.trackRev++
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// hgLogout drops the session and everything read under it.
func (a *app) hgLogout() {
	h := a.hg
	if h == nil || h.auth.api == nil {
		return
	}
	a.hgCloseLogin()
	if h.auth.histCancel != nil {
		h.auth.histCancel()
	}
	if h.auth.upCancel != nil {
		h.auth.upCancel()
	}
	if h.auth.upRetryTimer != nil {
		h.auth.upRetryTimer.Stop()
	}
	clearWeb := h.auth.clearWebState
	err := h.auth.api.Logout()
	a.hgRemoveCloudHistoryCache()
	h.auth = hgAuth{api: h.auth.api, checked: true, gen: h.auth.gen + 1}
	a.hubHongguoAccountChanged()
	a.hgResetDiscover()
	if clearWeb != nil {
		go clearWeb()
	} else if a.win != nil {
		go clearHGWebCookies()
	}
	if err != nil {
		a.toast = "红果账号退出时没能删除登录文件：" + err.Error()
		return
	}
	a.toast = "已退出红果账号"
}

// hgAutoSyncTick performs debounced periodic and window-refocus cloud refresh
// while Hongguo mode is active and signed in (#506 C-D1 / C-D2).
func (a *app) hgAutoSyncTick(c *ui.Context) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn {
		return
	}
	au := &h.auth
	now := c.Now()
	if au.refreshStamped {
		au.autoSyncAt = now
		au.refreshStamped = false
	}

	var (
		hasFocus bool
		focused  bool
	)
	if au.windowFocused != nil {
		hasFocus, focused = true, au.windowFocused()
	} else if a.win != nil {
		hasFocus, focused = true, a.win.IsFocused()
	}
	if hasFocus {
		if au.wasFocused && !focused {
			au.blurAt = now
		} else if !au.wasFocused && focused {
			if !au.blurAt.IsZero() &&
				now.Sub(au.blurAt) >= hgCloudRefocusMinIdle &&
				(au.autoSyncAt.IsZero() || now.Sub(au.autoSyncAt) >= hgCloudRefocusMinIdle) {
				a.hgRefreshCloudAt(now)
				au.autoSyncAt = now
				au.refreshStamped = false
			}
			au.blurAt = time.Time{}
		}
		au.wasFocused = focused
	}

	if au.autoSyncAt.IsZero() {
		a.hgRefreshCloudAt(now)
		au.autoSyncAt = now
		au.refreshStamped = false
		c.After(hgCloudRefreshInterval)
	} else if elapsed := now.Sub(au.autoSyncAt); elapsed >= hgCloudRefreshInterval {
		a.hgRefreshCloudAt(now)
		au.autoSyncAt = now
		au.refreshStamped = false
		c.After(hgCloudRefreshInterval)
	} else {
		c.After(hgCloudRefreshInterval - elapsed)
	}
}

// hgMergedProgress is where a series resumes: the newer of this device's
// record and the account's, using progress-aware merge so a stale lower
// progress timestamp does not regress a further-ahead local position (#506).
func hgMergedProgress(h *hgApp, seriesID string) (hg.WatchEntry, bool) {
	var local hg.WatchEntry
	hasLocal := false
	if h.hist != nil {
		local, hasLocal = h.hist.Get(seriesID)
	}
	cloud, hasCloud := h.auth.histBy[seriesID]
	if !hasCloud || !hg.ShouldPreferCloudProgress(local, hasLocal, cloud) {
		if hasCloud && hasLocal {
			local.MarkCloudProgress(cloud.EpisodeIndex, cloud.Position, cloud.Duration) // played through there
			if local.Duration == 0 && local.EpisodeIndex == cloud.EpisodeIndex && cloud.Duration > 0 {
				local.Duration = cloud.Duration
			}
			local.OfferEpisodeCount(cloud.EpisodeCount)
			local.AlbumID = cmp.Or(local.AlbumID, cloud.Series.AlbumID)
		}
		return local, hasLocal
	}
	return hgApplyCloudProgress(local, cloud), true
}

// hgWatched is whether this device or the account played an episode of the
// series. A drama someone watched is out, whatever an answer listing none of
// its episodes says (#924).
func hgWatched(h *hgApp, seriesID string) bool {
	if e, ok := hgMergedProgress(h, seriesID); ok && e.EpisodeIndex > 0 {
		return true
	}
	return h.auth.histBy[seriesID].EpisodeIndex > 0
}

// hgSettleRelease takes back the 暂未上线 of a series its history shows was
// watched.
func hgSettleRelease(h *hgApp, s *hg.Series) {
	if !s.IsUpcoming() || !hgWatched(h, s.ID) {
		return
	}
	s.ReleaseStatus = hg.ReleaseReleased
	if s.StatusText == "暂未上线" || s.StatusText == "待上线" {
		s.StatusText = ""
	}
}

// hgEpisodesMissing is a watched series coming back with no episodes: the
// list did not load, so it is offered again rather than called 暂未上线.
var hgEpisodesMissing = hg.ErrorInfo{
	Kind:            hg.ErrKindAnonymousLimited,
	Message:         "红果没有返回这部剧的剧集列表，可重试或重置设备",
	Retryable:       true,
	CanResetDevice:  true,
	CanOpenSettings: true,
}

func hgApplyCloudProgress(local hg.WatchEntry, cloud hg.CloudProgress) hg.WatchEntry {
	e := local
	if cloud.EpisodeID != local.EpisodeID || cloud.EpisodeIndex != local.EpisodeIndex {
		e.Finished, e.Duration = false, 0
	}
	if cloud.Duration > 0 {
		e.Duration = cloud.Duration
	}
	e.SeriesID = cloud.Series.ID
	e.AlbumID = cmp.Or(local.AlbumID, cloud.Series.AlbumID)
	e.Title = hgFirstNonEmpty(local.Title, cloud.Series.Title)
	e.CoverURL = hgFirstNonEmpty(local.CoverURL, cloud.Series.CoverURL)
	e.MarkCloudProgress(cloud.EpisodeIndex, cloud.Position, cloud.Duration)
	e.Positions = maps.Clone(local.Positions)
	e.SetEpisodeProgress(cloud.EpisodeID, cloud.EpisodeIndex, cloud.Position)
	if cloud.UpdatedAt.After(e.UpdatedAt) {
		e.UpdatedAt = cloud.UpdatedAt
	}
	e.OfferEpisodeCount(cloud.EpisodeCount)
	return e
}

// hgTrackEntry is one card of 追剧's 我的追剧 or 最近观看: what this device,
// the signed-in Hongguo account, and (for 我的追剧) Fanqie's cloud video shelf
// know of a series, merged for display only.
type hgTrackEntry struct {
	hg.WatchEntry
	AlbumID          string
	ContentType      int
	InLocal, InCloud bool
	InFanqie         bool
	update           string
	// next is a later season of the same drama, watched but not followed,
	// that the drama's 继续观看 plays (#937). The row stays its own season (#1078).
	next hg.WatchEntry
}

func (e hgTrackEntry) InHongguo() bool {
	return e.InLocal || e.InCloud
}

// followed is false for the season under way that 我的追剧 → 未看完 lists
// without it being followed (#1528).
func (e hgTrackEntry) followed() bool {
	return e.InHongguo() || e.InFanqie
}

func (e hgTrackEntry) FanqieOnly() bool {
	return e.InFanqie && !e.InLocal && !e.InCloud
}

func (e *hgTrackEntry) fill(s hg.Series) {
	e.Title = hgFirstNonEmpty(e.Title, s.Title)
	e.CoverURL = hgFirstNonEmpty(e.CoverURL, s.CoverURL)
	e.AlbumID = hgFirstNonEmpty(e.AlbumID, s.AlbumID)
	e.OfferEpisodeCount(s.EpisodeCount)
	if e.ContentType == 0 {
		e.ContentType = s.ContentType
	}
}

// resumeEntry is where e's drama resumes: its next season if there is one.
func (e hgTrackEntry) resumeEntry() hgTrackEntry {
	if e.next.SeriesID == "" {
		return e
	}
	return hgTrackEntry{WatchEntry: e.next, AlbumID: cmp.Or(e.next.AlbumID, e.AlbumID), ContentType: e.ContentType}
}

// nextUnderWay is whether e's drama goes on in a later season not followed.
func (e hgTrackEntry) nextUnderWay() bool {
	return e.next.EpisodeIndex > 0 && !hgSeriesDone(e.next)
}

func (e hgTrackEntry) series() hg.Series {
	return hg.Series{
		ID:           e.SeriesID,
		Title:        e.Title,
		CoverURL:     e.CoverURL,
		AlbumID:      e.AlbumID,
		EpisodeCount: e.EpisodeCount,
		ContentType:  e.ContentType,
	}
}

const (
	hgFavSourceAll = iota
	hgFavSourceHongguo
	hgFavSourceFanqie
)

var hgFavSourcePills = [3]string{"全部", "红果", "番茄"}

func hgFavSourceBadge(e hgTrackEntry, showHongguo bool) (string, ui.Color) {
	switch {
	case e.InHongguo() && e.InFanqie:
		return "两端", ui.Hex("#fa541c")
	case e.InFanqie:
		return "番茄", ui.Hex("#fa541c")
	case showHongguo && e.InHongguo():
		return "红果", pal.accent
	default:
		return "", ui.Color{}
	}
}

func hgFilterFavoritesBySource(entries []hgTrackEntry, sourceFilter int) []hgTrackEntry {
	switch sourceFilter {
	case hgFavSourceHongguo:
		out := make([]hgTrackEntry, 0, len(entries))
		for _, e := range entries {
			if e.InHongguo() {
				out = append(out, e)
			}
		}
		return out
	case hgFavSourceFanqie:
		out := make([]hgTrackEntry, 0, len(entries))
		for _, e := range entries {
			if e.InFanqie {
				out = append(out, e)
			}
		}
		return out
	default:
		return entries
	}
}

// hgSeriesDone tells whether e's whole series is watched, watched again or not.
func hgSeriesDone(e hg.WatchEntry) bool { return e.SeriesDone() }

// hgSplit is items under each pill of a 全部 / A / B row, in their order:
// all of them, those without b, those with b.
func hgSplit[T any](items []T, b func(T) bool) [3][]T {
	var out [3][]T
	out[0] = items
	for _, it := range items {
		i := 1
		if b(it) {
			i = 2
		}
		out[i] = append(out[i], it)
	}
	return out
}

const hgTrackUpdated = 3

var (
	hgWatchPills = []string{"全部", "未看完", "已看完", hgTrackUpdated: "有更新"}
	hgResPills   = []string{"全部", "待上线", "已上线"}
)

func hgSortTrack(out []hgTrackEntry) {
	slices.SortStableFunc(out, func(x, y hgTrackEntry) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
}

// hgMergedFavorites is 我的追剧: this device's favorites and, signed in, the
// account's shelf, each with where it resumes.
func hgMergedFavorites(h *hgApp) []hgTrackEntry {
	return hgMergedFavoritesWithFanqie(h, nil)
}

// hgMergedFavoritesWithFanqie merges Hongguo local/cloud favorites with
// read-only Fanqie cloud video favorites for display in 我的追剧 (#542).
func hgMergedFavoritesWithFanqie(h *hgApp, fqFavs []fq.CloudVideoFavorite) []hgTrackEntry {
	return hgFavoritesFromHistory(h, fqFavs, hgMergedHistory(h))
}

// The shelf supplies membership and metadata. Take progress from the same
// visible history as 最近观看, which honors local removals of old cloud rows.
func hgFavoritesFromHistory(h *hgApp, fqFavs []fq.CloudVideoFavorite, history []hgTrackEntry) []hgTrackEntry {
	progress := make(map[string]int, len(history))
	for i, e := range history {
		progress[e.SeriesID] = i
	}
	var out []hgTrackEntry
	at := map[string]int{}
	// First appearance fixes the row's place: phone shelf, device-only, then Fanqie-only.
	entry := func(id string) *hgTrackEntry {
		if i, ok := at[id]; ok {
			return &out[i]
		}
		e := hgTrackEntry{WatchEntry: hg.WatchEntry{SeriesID: id}}
		if i, ok := progress[id]; ok {
			e.WatchEntry, e.AlbumID, e.ContentType = history[i].WatchEntry, history[i].AlbumID, history[i].ContentType
		} else if h.hist != nil {
			if local, ok := h.hist.Get(id); ok {
				e.WatchEntry, e.AlbumID = local, local.AlbumID
			}
		}
		at[id] = len(out)
		out = append(out, e)
		return &out[len(out)-1]
	}
	if h.auth.signedIn {
		for _, f := range hgShelfByCollectTime(h.auth.favs) {
			e := entry(f.Series.ID)
			e.InCloud = true
			e.fill(f.Series)
			if f.CollectedAt.After(e.UpdatedAt) {
				e.UpdatedAt = f.CollectedAt
			}
		}
	}
	if h.hist != nil {
		for _, f := range h.hist.Favorites() {
			e := entry(f.SeriesID)
			e.InLocal = true
			e.fill(hg.Series{Title: f.Title, CoverURL: f.CoverURL, AlbumID: f.AlbumID, EpisodeCount: f.EpisodeCount})
		}
	}
	h.rollupFavorites(out, at, history)
	for _, vf := range fqFavs {
		id := strings.TrimSpace(vf.SeriesID)
		if id == "" {
			continue
		}
		e := entry(id)
		e.InFanqie = true
		e.fill(hg.Series{
			ID:           id,
			Title:        vf.Title,
			CoverURL:     vf.CoverURL,
			Abstract:     vf.Abstract,
			EpisodeCount: vf.EpisodeCount,
			ContentType:  vf.ContentType,
		})
		ts := vf.UpdatedAt
		if vf.CollectedAt.After(ts) {
			ts = vf.CollectedAt
		}
		if ts.After(e.UpdatedAt) {
			e.UpdatedAt = ts
		}
	}
	return out
}

// hgShelfByCollectTime is the account's shelf newest collected first
// (#841): Hongguo may list it by what was watched last. A series the shelf
// gives no collect time for keeps its place.
func hgShelfByCollectTime(favs []hg.CloudFavorite) []hg.CloudFavorite {
	out := slices.Clone(favs)
	var slots []int
	var dated []hg.CloudFavorite
	for i, f := range out {
		if !f.CollectedAt.IsZero() {
			slots = append(slots, i)
			dated = append(dated, f)
		}
	}
	slices.SortStableFunc(dated, func(a, b hg.CloudFavorite) int { return b.CollectedAt.Compare(a.CollectedAt) })
	for k, i := range slots {
		out[i] = dated[k]
	}
	return out
}

// rollupFavorites points each followed season at the newest season of its
// drama watched. Each row stays the season followed, with its own status: a
// season watched but not followed is no row, only where the drama resumes
// (#1078).
func (h *hgApp) rollupFavorites(rows []hgTrackEntry, at map[string]int, history []hgTrackEntry) {
	if len(rows) == 0 {
		return
	}
	entries := func(items []hgTrackEntry) []hg.WatchEntry {
		out := make([]hg.WatchEntry, len(items))
		for i, row := range items {
			out[i] = row.WatchEntry
			out[i].AlbumID = row.AlbumID
		}
		return out
	}
	resumes := hg.FavoriteResumes(entries(rows), entries(history), func(id string) []hg.Season {
		if d := h.detailCache[id]; d != nil {
			return d.seasons
		}
		return nil
	})
	for i := range rows {
		row := &rows[i]
		id := row.SeriesID
		latest, ok := resumes[id]
		if !ok {
			continue
		}
		if latest.SeriesID == id {
			row.UpdatedAt = latest.UpdatedAt
			continue
		}
		// The first row in a group supplies its collapsed card.
		if j, exists := at[latest.SeriesID]; exists {
			if j > i {
				rows[i], rows[j] = rows[j], rows[i]
				at[latest.SeriesID], at[id] = i, j
				rows[i].UpdatedAt = latest.UpdatedAt
			}
			continue
		}
		row.next = latest
	}
}

// hgFanqieVideoFavorites lazily surfaces synced Fanqie cloud video favorites
// for MyHongguo's 我的追剧 without initializing Fanqie (or touching Keychain)
// for pure-Hongguo users whose Fanqie directory does not exist on disk.
func (a *app) hgFanqieVideoFavorites() []fq.CloudVideoFavorite {
	if a.fq == nil {
		dir := a.fqDir()
		if dir == "" {
			return nil
		}
		if _, err := os.Stat(dir); err != nil {
			return nil
		}
		a.ensureFQ()
	}
	if a.fq == nil {
		return nil
	}
	a.fqMaybeAutoSyncShelf(false)
	a.fqMaybeHydrateVideoFavorites(a.fq)
	return a.fq.videoFavs
}

// hgMergedHistory is 最近观看: this device's history and, signed in, the
// account's, one card a series at its newer record. An account record no
// newer than the series' removal here stays out (#348).
func hgMergedHistory(h *hgApp) []hgTrackEntry {
	return hgMergeHistory(h.hist, h.auth.cloudHistory())
}

func (au *hgAuth) cloudHistory() []hg.CloudProgress {
	if !au.signedIn {
		return nil
	}
	return au.hist
}

func hgMergeHistory(hist *hg.HistoryStore, cloud []hg.CloudProgress) []hgTrackEntry {
	var out []hgTrackEntry
	at := map[string]int{}
	if hist != nil {
		for _, e := range hist.Recent() {
			at[e.SeriesID] = len(out)
			out = append(out, hgTrackEntry{WatchEntry: e, AlbumID: e.AlbumID, InLocal: true})
		}
	}
	for _, p := range cloud {
		if hist != nil {
			if gone, hidden := hist.HiddenAt(p.Series.ID); hidden && !p.UpdatedAt.After(gone) {
				continue
			}
		}
		i, ok := at[p.Series.ID]
		if ok {
			if hg.ShouldPreferCloudProgress(out[i].WatchEntry, true, p) {
				out[i].WatchEntry = hgApplyCloudProgress(out[i].WatchEntry, p)
			} else {
				out[i].MarkCloudProgress(p.EpisodeIndex, p.Position, p.Duration)
				if out[i].Duration == 0 && out[i].EpisodeIndex == p.EpisodeIndex && p.Duration > 0 {
					out[i].Duration = p.Duration
				}
				if p.UpdatedAt.After(out[i].UpdatedAt) {
					out[i].UpdatedAt = p.UpdatedAt // watched there last, not as far
				}
			}
			out[i].OfferEpisodeCount(p.EpisodeCount)
		} else {
			i = len(out)
			at[p.Series.ID] = i
			out = append(out, hgTrackEntry{WatchEntry: hgApplyCloudProgress(hg.WatchEntry{}, p)})
		}
		out[i].InCloud = true
		out[i].fill(p.Series)
	}
	hgSortTrack(out)
	return out
}

// hgReservation is one card of 我的预约: a reservation on this device, in
// the account, or both.
type hgReservation struct {
	Series           hg.Series
	SeasonLabel      string
	CloudItemID      string
	InLocal, InCloud bool
	CloudOnline      bool
	Online, Unread   bool
	Playable         bool // false for an account entry without a series id
	When             string
	publish          time.Time
}

// hgMergedReservations lists this device's reservations and, signed in, the
// account's: unread releases first, then what is to come, the soonest
// first, then releases already opened.
func hgMergedReservations(h *hgApp) []hgReservation {
	var out []hgReservation
	at := map[string]int{}
	if h.res != nil {
		for _, e := range h.res.List() {
			at[strings.TrimPrefix(e.SeriesID, "reservation:")] = len(out)
			out = append(out, hgReservation{
				Series:      hg.Series{ID: e.SeriesID, Title: e.Title, CoverURL: e.CoverURL, EpisodeCount: e.EpisodeCount},
				SeasonLabel: e.SeasonLabel,
				InLocal:     true,
				Online:      e.Online(),
				Unread:      e.Online() && !e.SeenOnline,
				Playable:    !strings.HasPrefix(e.SeriesID, "reservation:"),
				When:        hgExpectedRelease(e),
				publish:     e.ExpectedPublishAt,
			})
		}
	}
	if h.auth.signedIn {
		for _, r := range slices.Concat(h.auth.resvUpcoming, h.auth.resvOnline) {
			key := strings.TrimPrefix(r.Series.ID, "reservation:")
			i, ok := at[key]
			if !ok {
				i = len(out)
				at[key] = i
				out = append(out, hgReservation{Series: r.Series})
			}
			it := &out[i]
			it.InCloud = true
			it.CloudOnline = it.CloudOnline || r.Online
			if r.ItemID != "" {
				it.CloudItemID = r.ItemID
			} else if it.CloudItemID == "" {
				it.CloudItemID = key
			}
			if r.Playable && !it.Playable {
				it.Series.ID, it.Playable = r.Series.ID, true
			}
			it.Series.Title = hgFirstNonEmpty(it.Series.Title, r.Series.Title)
			it.Series.CoverURL = hgFirstNonEmpty(it.Series.CoverURL, r.Series.CoverURL)
			it.Series.AlbumID = hgFirstNonEmpty(it.Series.AlbumID, r.Series.AlbumID)
			it.Series.EpisodeCount = cmp.Or(it.Series.EpisodeCount, r.Series.EpisodeCount)
			it.Online = it.Online || r.Online
			if it.publish.IsZero() {
				it.publish = r.PublishAt
			}
			if !it.InLocal {
				it.When = hgFirstNonEmpty(r.PublishText, it.When)
				if it.When == "" && !r.PublishAt.IsZero() {
					it.When = r.PublishAt.Local().Format("1月2日上线")
				}
			}
		}
	}
	group := func(r hgReservation) int {
		switch {
		case r.Unread:
			return 0
		case !r.Online:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(x, y hgReservation) int {
		if c := cmp.Compare(group(x), group(y)); c != 0 || x.Online {
			return c
		}
		return cmp.Compare(hgPublishOrder(x.publish), hgPublishOrder(y.publish))
	})
	return out
}

func hgPublishOrder(t time.Time) int64 {
	if t.IsZero() {
		return math.MaxInt64
	}
	return t.Unix()
}

func hgAccountCooldownWait(api hgAccountAPI) time.Duration {
	type cooldownReporter interface {
		ReportCooldownRemaining() time.Duration
	}
	if cr, ok := api.(cooldownReporter); ok {
		if rem := cr.ReportCooldownRemaining(); rem > 0 {
			return rem + time.Second
		}
	}
	return hgCloudUploadRetryWait
}

// hgEnqueuePending keeps the latest queued position for each series while
// letting other series upload in order.
func (a *app) hgEnqueuePending(au *hgAuth, p hg.CloudProgress) {
	if i := slices.IndexFunc(au.upPending, func(queued hg.CloudProgress) bool {
		return queued.Series.ID == p.Series.ID
	}); i >= 0 {
		au.upPending = slices.Delete(au.upPending, i, i+1)
	}
	au.upPending = append(au.upPending, p)
}

func (a *app) hgScheduleUploadRetry(h *hgApp, gen int, delay time.Duration) {
	if h == nil || a.hg != h || h.auth.gen != gen || !h.auth.signedIn {
		return
	}
	au := &h.auth
	if delay < 10*time.Millisecond {
		delay = 10 * time.Millisecond
	}
	if au.upRetryTimer != nil {
		au.upRetryTimer.Stop()
	}
	au.upRetryTimer = time.AfterFunc(delay, func() {
		a.post(func() {
			a.hgFlushDeferredUploads(h, gen)
		})
	})
}

func (a *app) hgFlushDeferredUploads(h *hgApp, gen int) {
	if h == nil || a.hg != h || h.auth.gen != gen || !h.auth.signedIn {
		return
	}
	au := &h.auth
	if au.upRetryTimer != nil {
		au.upRetryTimer.Stop()
		au.upRetryTimer = nil
	}
	if len(au.upDeferred) == 0 {
		return
	}
	maps.DeleteFunc(au.upDeferred, func(_ string, p hg.CloudProgress) bool { return hgBehindAccount(h, p) })
	// Preserve any newer item already queued in upPending.
	queued := make(map[string]bool, len(au.upPending))
	for _, x := range au.upPending {
		queued[x.Series.ID] = true
	}
	keys := slices.Sorted(maps.Keys(au.upDeferred))
	for _, id := range keys {
		if !queued[id] {
			a.hgEnqueuePending(au, au.upDeferred[id])
		}
	}
	clear(au.upDeferred)
	if !au.upBusy && len(au.upPending) > 0 {
		next := au.upPending[0]
		au.upPending = slices.Delete(au.upPending, 0, 1)
		au.upLastAt, au.upLastPos, au.upLastEp = time.Now(), next.Position, next.EpisodeID
		a.hgSendProgress(next)
	}
}

// hgSyncProgress reports the playing episode to the account: at once on a
// forced checkpoint (switch, pause, stop), otherwise every 30 s once the
// position moved 5 s. Throttled or failed progress is retained per series and
// flushed by a trailing retry timer instead of being silently dropped (#506).
func (a *app) hgSyncProgress(series hg.Series, ep hg.Episode, pos, dur time.Duration, force bool) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || series.ID == "" || ep.Index <= 0 {
		return
	}
	au := &h.auth
	if series.Title == "" || series.CoverURL == "" || series.EpisodeCount == 0 {
		if h.hist != nil {
			if local, ok := h.hist.Get(series.ID); ok {
				series.Title = hgFirstNonEmpty(series.Title, local.Title)
				series.CoverURL = hgFirstNonEmpty(series.CoverURL, local.CoverURL)
				series.EpisodeCount = cmp.Or(series.EpisodeCount, local.EpisodeCount)
			}
		}
		if cloud, ok := au.histBy[series.ID]; ok {
			series.Title = hgFirstNonEmpty(series.Title, cloud.Series.Title)
			series.CoverURL = hgFirstNonEmpty(series.CoverURL, cloud.Series.CoverURL)
			series.EpisodeCount = cmp.Or(series.EpisodeCount, cloud.EpisodeCount, cloud.Series.EpisodeCount)
		}
	}
	now := time.Now()
	p := hg.CloudProgress{
		Series:       series,
		EpisodeID:    ep.ID,
		EpisodeIndex: ep.Index,
		Position:     pos,
		Duration:     dur,
		UpdatedAt:    now,
		EpisodeCount: series.EpisodeCount,
		BookType:     cmp.Or(au.histBy[series.ID].BookType, hg.BookTypeForContent(ep.ContentType), hg.BookTypeForContent(series.ContentType)),
	}
	if !force {
		moved := au.upLastEp != ep.ID || (pos-au.upLastPos).Abs() >= hgCloudUploadMinDelta
		if !moved {
			return
		}
		if elapsed := now.Sub(au.upLastAt); elapsed < hgCloudUploadInterval {
			if au.upDeferred == nil {
				au.upDeferred = map[string]hg.CloudProgress{}
			}
			au.upDeferred[series.ID] = p
			a.hgScheduleUploadRetry(h, au.gen, hgCloudUploadInterval-elapsed)
			return
		}
	} else {
		_, hasDeferred := au.upDeferred[series.ID]
		if !hasDeferred && au.upSentEp == ep.ID && (pos-au.upSentPos).Abs() < time.Second &&
			au.upLastEp == ep.ID && (pos-au.upLastPos).Abs() < time.Second {
			return
		}
	}
	if hgBehindAccount(h, p) {
		return
	}
	delete(au.upDeferred, series.ID)
	au.upRetries = 0
	au.upLastAt, au.upLastPos, au.upLastEp = now, pos, ep.ID
	if au.upBusy {
		a.hgEnqueuePending(au, p)
		return
	}
	a.hgSendProgress(p)
}

// hgBehindAccount reports whether the account has the series further on than
// p from a record this device did not go back from by hand: sending p would
// take every device back (#1026).
func hgBehindAccount(h *hgApp, p hg.CloudProgress) bool {
	cloud, ok := h.auth.histBy[p.Series.ID]
	if !ok || !hg.Ahead(cloud.EpisodeIndex, cloud.Position, p.EpisodeIndex, p.Position) {
		return false
	}
	// Replaying an episode played through, as 继续播放 does a finished series' last (#346).
	// The account's record may lack the episode's length (#1653).
	if cloud.EpisodeIndex == p.EpisodeIndex && hg.PlayedThrough(cloud.Position, cmp.Or(p.Duration, cloud.Duration)) {
		return false
	}
	if h.hist == nil {
		return true
	}
	local, _ := h.hist.Get(p.Series.ID)
	return !local.RewoundAt.After(cloud.UpdatedAt)
}

func (a *app) hgSendProgress(p hg.CloudProgress) {
	h := a.hg
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
	done := make(chan struct{})
	au.upBusy, au.upCancel, au.upDone = true, cancel, done
	go func() {
		err := api.UploadCloudProgress(ctx, p)
		cancel()
		close(done)
		a.post(func() {
			if a.hg != h || h.auth.gen != gen {
				return
			}
			au.upBusy, au.upCancel, au.upDone = false, nil, nil
			if err == nil {
				au.upRetries = 0
				au.upSentEp, au.upSentPos = p.EpisodeID, p.Position
				if au.histBy == nil {
					au.histBy = map[string]hg.CloudProgress{}
				}
				au.histBy[p.Series.ID] = p
				au.hist = slices.DeleteFunc(au.hist, func(x hg.CloudProgress) bool { return x.Series.ID == p.Series.ID })
				au.hist = slices.Insert(au.hist, 0, p)
				au.trackRev++
				a.hgSaveCloudHistoryCache(au.account.BizUserID, au.hist)
				if len(au.upPending) > 0 {
					next := au.upPending[0]
					au.upPending[0] = hg.CloudProgress{}
					au.upPending = au.upPending[1:]
					a.hgSendProgress(next)
				}
				return
			}
			// Upload failed or hit server rate-limit cooldown: retain this
			// item and any queued items in upDeferred and retry with backoff.
			if au.upDeferred == nil {
				au.upDeferred = map[string]hg.CloudProgress{}
			}
			if _, newer := au.upDeferred[p.Series.ID]; !newer {
				au.upDeferred[p.Series.ID] = p
			}
			for _, q := range au.upPending {
				au.upDeferred[q.Series.ID] = q
			}
			au.upPending = nil
			if errors.Is(err, hg.ErrReportCooling) {
				a.hgScheduleUploadRetry(h, gen, hgAccountCooldownWait(api))
			} else if au.upRetries < hgDesktopUploadMaxRetries {
				delay := min(hgCloudUploadRetryWait<<min(au.upRetries, 3), 5*time.Minute)
				au.upRetries++
				a.hgScheduleUploadRetry(h, gen, delay)
			}
		})
	}()
}

// hgSyncLocalHistory uploads a local-only watch record to the signed-in
// Hongguo account so progress watched before sign-in (or after retries were
// exhausted) appears in the official app and other devices.
func (a *app) hgSyncLocalHistory(e hgTrackEntry) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || e.SeriesID == "" {
		return
	}
	if e.EpisodeIndex <= 0 {
		a.toast = "暂无可同步的观看进度"
		return
	}
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	if au.histSyncBusy == nil {
		au.histSyncBusy = map[string]bool{}
	}
	if au.histSyncBusy[e.SeriesID] {
		return
	}
	au.histSyncBusy[e.SeriesID] = true
	pos := e.Position
	if e.Finished && pos <= 0 && e.Duration > 0 {
		pos = e.Duration
	}
	updatedAt := e.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	bookType := au.histBy[e.SeriesID].BookType
	if bookType == 0 && e.EpisodeCount == 1 && e.EpisodeID == e.SeriesID {
		bookType = hg.BookTypeSingle
	}
	p := hg.CloudProgress{
		Series:       e.series(),
		EpisodeID:    e.EpisodeID,
		EpisodeIndex: e.EpisodeIndex,
		Position:     pos,
		Duration:     e.Duration,
		UpdatedAt:    updatedAt,
		EpisodeCount: e.EpisodeCount,
		BookType:     bookType,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		err := api.UploadCloudProgress(ctx, p)
		cancel()
		a.post(func() {
			if a.hg != h || h.auth.gen != gen {
				return
			}
			delete(au.histSyncBusy, e.SeriesID)
			if err != nil {
				a.toast = "观看进度同步失败：" + err.Error()
				return
			}
			delete(au.upDeferred, p.Series.ID)
			if au.histBy == nil {
				au.histBy = map[string]hg.CloudProgress{}
			}
			au.histBy[p.Series.ID] = p
			au.hist = slices.DeleteFunc(au.hist, func(x hg.CloudProgress) bool { return x.Series.ID == p.Series.ID })
			au.hist = slices.Insert(au.hist, 0, p)
			au.trackRev++
			a.hgSaveCloudHistoryCache(au.account.BizUserID, au.hist)
			a.toast = "已同步观看进度到红果账号"
		})
	}()
}

// hgFlushSyncUploads waits briefly for any in-flight progress upload and
// synchronously flushes remaining pending/deferred watch progress before exit.
func (a *app) hgFlushSyncUploads(timeout time.Duration) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || timeout <= 0 {
		return
	}
	au, api := &h.auth, h.auth.api
	if au.upRetryTimer != nil {
		au.upRetryTimer.Stop()
		au.upRetryTimer = nil
	}
	deadline := time.Now().Add(timeout)
	if au.upBusy && au.upDone != nil {
		rem := time.Until(deadline)
		if rem <= 0 {
			if au.upCancel != nil {
				au.upCancel()
			}
			return
		}
		timer := time.NewTimer(rem)
		select {
		case <-au.upDone:
			timer.Stop()
		case <-timer.C:
			if au.upCancel != nil {
				au.upCancel()
			}
			return
		}
	}
	var batch []hg.CloudProgress
	seen := map[string]bool{}
	for _, p := range au.upPending {
		seen[p.Series.ID] = true
		batch = append(batch, p)
	}
	for _, id := range slices.Sorted(maps.Keys(au.upDeferred)) {
		if !seen[id] {
			batch = append(batch, au.upDeferred[id])
		}
	}
	au.upPending = nil
	clear(au.upDeferred)
	for _, p := range batch {
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), rem)
		err := api.UploadCloudProgress(ctx, p)
		cancel()
		if err == nil {
			if au.histBy == nil {
				au.histBy = map[string]hg.CloudProgress{}
			}
			au.histBy[p.Series.ID] = p
			au.hist = slices.DeleteFunc(au.hist, func(x hg.CloudProgress) bool { return x.Series.ID == p.Series.ID })
			au.hist = slices.Insert(au.hist, 0, p)
			a.hgSaveCloudHistoryCache(au.account.BizUserID, au.hist)
		}
	}
}

// hgSyncFavorite mirrors a 追剧 toggle on the account's shelf. The device's
// own favorite stays as the user set it whatever the account answers. A
// removal leaves the shelf at once and comes back if the account refuses.
func (a *app) hgSyncFavorite(series hg.Series, add bool) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || series.ID == "" {
		return
	}
	hgNoteContentType(h, series)
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	before := au.favs
	if !add {
		au.favs = slices.DeleteFunc(slices.Clone(au.favs), func(f hg.CloudFavorite) bool { return f.Series.ID == series.ID })
		au.trackRev++
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		favs, err := api.SetCloudFavorite(ctx, series.ID, add)
		cancel()
		a.post(func() {
			if a.hg != h || h.auth.gen != gen {
				return
			}
			if err != nil {
				a.toast = "红果账号追剧没同步上：" + err.Error()
				if !add {
					au.favs = before
					au.trackRev++
				}
				return
			}
			au.favs, au.favLoaded, au.favErr = favs, true, ""
			au.trackRev++
		})
	}()
}

// hgReserve asks the account to reserve an upcoming series, then rereads the
// upcoming list: only a listed reservation counts as done.
func (a *app) hgReserve(series hg.Series) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || series.ID == "" || h.auth.reserveBusy[series.ID] {
		return
	}
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	if au.reserveBusy == nil {
		au.reserveBusy = map[string]bool{}
	}
	au.reserveBusy[series.ID] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		err := api.CloudReserve(ctx, series.ID)
		var upcoming []hg.CloudReservation
		var listErr error
		if err == nil {
			upcoming, listErr = api.CloudReservations(ctx, false)
		}
		a.post(func() {
			if a.hg != h || h.auth.gen != gen {
				return
			}
			delete(au.reserveBusy, series.ID)
			switch {
			case err != nil:
				a.toast = "预约失败：" + err.Error()
			case listErr != nil:
				a.toast = "红果已接受预约请求，尚未在账号列表确认"
			default:
				au.resvUpcoming, au.resvLoaded = upcoming, true
				au.resRev++
				a.toast = onOff(hgCloudReservedIn(au, series.ID), "已预约「"+series.Title+"」", "红果已接受预约请求，尚未在账号列表确认")
			}
		})
	}()
}

func hgCloudReservedIn(au *hgAuth, seriesID string) bool {
	_, ok := hgCloudReservationFor(au, seriesID, false)
	return ok
}

func hgCloudReservationFor(au *hgAuth, seriesID string, online bool) (hg.CloudReservation, bool) {
	if au == nil || seriesID == "" {
		return hg.CloudReservation{}, false
	}
	list := au.resvUpcoming
	if online {
		list = au.resvOnline
	}
	key := strings.TrimPrefix(seriesID, "reservation:")
	for _, r := range list {
		if r.ItemID == key || r.Series.ID == seriesID || strings.TrimPrefix(r.Series.ID, "reservation:") == key {
			return r, true
		}
	}
	return hg.CloudReservation{}, false
}

func hgReservationCloudID(it hgReservation) string {
	if it.CloudItemID != "" {
		return it.CloudItemID
	}
	return strings.TrimPrefix(it.Series.ID, "reservation:")
}

func hgCloudReservationMatches(r hg.CloudReservation, keys map[string]bool) bool {
	if r.ItemID != "" && keys[r.ItemID] {
		return true
	}
	return keys[strings.TrimPrefix(r.Series.ID, "reservation:")]
}

// hgSyncDeleteReservations removes one or more cloud reservations from the
// signed-in account (either 已上线 or 待上线), optimistically updating the UI
// and rolling back if the server rejects or fails to confirm deletion.
func (a *app) hgSyncDeleteReservations(items []hgReservation, online bool, okToast string) {
	h := a.hg
	if h == nil || h.auth.api == nil || !h.auth.signedIn || len(items) == 0 {
		return
	}
	au, api, gen := &h.auth, h.auth.api, h.auth.gen
	if au.resvDeleting == nil {
		au.resvDeleting = map[string]bool{}
	}
	var ids []string
	matchKeys := map[string]bool{}
	for _, it := range items {
		cid := hgReservationCloudID(it)
		if cid == "" || au.resvDeleting[cid] {
			continue
		}
		au.resvDeleting[cid] = true
		ids = append(ids, cid)
		matchKeys[cid] = true
		if sk := strings.TrimPrefix(it.Series.ID, "reservation:"); sk != "" {
			matchKeys[sk] = true
		}
	}
	if len(ids) == 0 {
		return
	}
	target := &au.resvUpcoming
	if online {
		target = &au.resvOnline
	}
	var kept, removed []hg.CloudReservation
	for _, r := range *target {
		if hgCloudReservationMatches(r, matchKeys) {
			removed = append(removed, r)
		} else {
			kept = append(kept, r)
		}
	}
	*target = kept
	au.resRev++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*hgRequestTimeout)
		updated, err := api.DeleteCloudReservations(ctx, ids, online)
		cancel()
		a.post(func() {
			if a.hg != h || h.auth.gen != gen {
				return
			}
			for _, id := range ids {
				delete(au.resvDeleting, id)
			}
			dst := &au.resvUpcoming
			if online {
				dst = &au.resvOnline
			}
			if err != nil {
				for _, r := range removed {
					rKey := map[string]bool{strings.TrimPrefix(r.Series.ID, "reservation:"): true}
					if r.ItemID != "" {
						rKey[r.ItemID] = true
					}
					if !slices.ContainsFunc(*dst, func(x hg.CloudReservation) bool { return hgCloudReservationMatches(x, rKey) }) {
						*dst = append(*dst, r)
					}
				}
				au.resRev++
				if online {
					a.toast = "红果账号移除预约失败：" + err.Error()
				} else {
					a.toast = "红果账号取消预约失败：" + err.Error()
				}
				return
			}
			if len(au.resvDeleting) > 0 {
				updated = slices.DeleteFunc(slices.Clone(updated), func(r hg.CloudReservation) bool {
					return hgCloudReservationMatches(r, au.resvDeleting)
				})
			}
			*dst, au.resvLoaded, au.resvErr = updated, true, ""
			au.resRev++
			if okToast != "" {
				a.toast = okToast
			}
		})
	}()
}

// hgStartQR fetches a fresh login code and polls it until it is confirmed,
// expires or the dialog closes.
func (a *app) hgStartQR() {
	h := a.hg
	api := a.hgAccount()
	if h == nil || api == nil {
		return
	}
	au := &h.auth
	a.hgStopWebLogin()
	a.hgStopQR()
	ctx, cancel := context.WithCancel(context.Background())
	au.qrCancel = cancel
	au.qrGen++
	gen := au.qrGen
	au.qrLoading, au.qrErr, au.qrBmp, au.qrStatus = true, "", nil, hg.QRWaiting
	au.qrMsg = "正在生成登录二维码…"
	live := func() bool { return a.hg == h && au.qrGen == gen && au.loginOpen && !au.webMode }
	go func() {
		gctx, gcancel := context.WithTimeout(ctx, hgRequestTimeout)
		qr, err := api.QRGenerate(gctx)
		gcancel()
		bmp := decodeQRBitmap(qr.ImageBytes, err)
		a.post(func() {
			if !live() {
				if err == nil {
					api.QRCancel(qr.AttemptID)
				}
				return
			}
			au.qrLoading = false
			if err == nil && bmp == nil {
				err = errors.New("二维码图片无法显示，请刷新")
			}
			if err != nil {
				au.qrErr, au.qrMsg = err.Error(), ""
				return
			}
			au.qrID, au.qrBmp, au.qrMsg = qr.AttemptID, bmp, "请使用红果短剧 App 扫码登录"
		})
		if err != nil {
			return
		}
		tk := time.NewTicker(hgQRPollInterval)
		defer tk.Stop()
		transientFails := 0
		for {
			select {
			case <-ctx.Done():
				api.QRCancel(qr.AttemptID)
				return
			case <-tk.C:
			}
			pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
			res, perr := api.QRPoll(pctx, qr.AttemptID)
			pcancel()
			if ctx.Err() != nil {
				api.QRCancel(qr.AttemptID)
				return
			}
			if perr != nil && hg.IsTransientQRError(perr) {
				transientFails++
				if transientFails < 5 {
					continue
				}
			} else {
				transientFails = 0
			}
			refreshed := decodeQRBitmap(res.ImageBytes, nil)
			var acc hg.Account
			var cerr error
			if perr == nil && res.Status == hg.QRConfirmed {
				a.post(func() {
					if live() {
						au.qrStatus, au.qrMsg = hg.QRConfirmed, "正在校验账号数据…"
					}
				})
				cctx, ccancel := context.WithTimeout(ctx, hgRequestTimeout)
				acc, cerr = api.QRComplete(cctx, qr.AttemptID)
				ccancel()
			}
			a.post(func() {
				if !live() {
					return
				}
				a.hgApplyQRPoll(res, perr, refreshed, acc, cerr)
			})
			if perr != nil || res.Status == hg.QRExpired || res.Status == hg.QRCancelled || res.Status == hg.QRConfirmed {
				return
			}
		}
	}()
}

func decodeQRBitmap(img []byte, err error) *ui.Bitmap {
	if err != nil || len(img) == 0 {
		return nil
	}
	bmp, derr := ui.DecodeBitmap(img)
	if derr != nil {
		return nil
	}
	return bmp
}

func (a *app) hgApplyQRPoll(res hg.QRPollResult, perr error, refreshed *ui.Bitmap, acc hg.Account, cerr error) {
	au := &a.hg.auth
	if perr != nil {
		if errors.Is(perr, hg.ErrQRAttemptGone) {
			au.qrStatus, au.qrMsg, au.qrErr = hg.QRExpired, "二维码已失效，请刷新二维码", ""
		} else {
			au.qrStatus, au.qrMsg, au.qrErr = hg.QRExpired, "", perr.Error()
		}
		return
	}
	au.qrStatus = res.Status
	switch res.Status {
	case hg.QRWaiting:
		au.qrMsg = "请使用红果短剧 App 扫码登录"
	case hg.QRScanned:
		au.qrMsg = "已扫码，请在手机确认"
	case hg.QRRefreshed:
		if refreshed != nil {
			au.qrBmp = refreshed
		}
		au.qrStatus, au.qrMsg = hg.QRWaiting, "二维码已更新，请重新扫码"
	case hg.QRExpired:
		au.qrMsg = "二维码已过期"
	case hg.QRCancelled:
		au.qrStatus, au.qrMsg = hg.QRExpired, "已在手机上取消，请刷新二维码"
	case hg.QRConfirmed:
		if cerr != nil {
			au.qrStatus, au.qrMsg, au.qrErr = hg.QRExpired, "", cerr.Error()
			return
		}
		a.hgOnLoginSuccess(acc)
	}
}

func (a *app) hgOnLoginSuccess(acc hg.Account) {
	h := a.hg
	a.hgStopQR()
	a.hgStopWebLogin()
	api := h.auth.api
	if h.auth.histCancel != nil {
		h.auth.histCancel() // another account's
	}
	h.auth = hgAuth{api: api, checked: true, gen: h.auth.gen + 1, signedIn: true, account: acc}
	a.hgResetDiscover()
	a.toast = "已登录红果账号：" + hgFirstNonEmpty(acc.Name, "红果用户")
	a.hgRefreshCloud()
	a.hubHongguoAccountChanged()
}

func (a *app) hgOpenLogin() {
	h := a.ensureHG()
	if a.hgAccount() == nil {
		a.toast = "红果账号不可用：" + hgFirstNonEmpty(h.err, "没有可写的配置目录")
		return
	}
	h.auth.accountOpen = false
	h.auth.loginOpen = true
	a.hgStartQR()
}

// hgOpenWebLogin opens the embedded official Hongguo login page directly (SMS
// verification code, QR scan, and Douyin OAuth).
func (a *app) hgOpenWebLogin() {
	h := a.ensureHG()
	if a.hgAccount() == nil {
		a.toast = "红果账号不可用：" + hgFirstNonEmpty(h.err, "没有可写的配置目录")
		return
	}
	h.auth.accountOpen = false
	h.auth.loginOpen = true
	a.hgStartWebLogin()
}

const hgWebAutoOpenLoginJS = `
if (!location.hostname.endsWith("hongguoduanju.com") || document.readyState !== "complete") return "loading";
if (document.querySelector('[role="dialog"][aria-label*="登录"], .web-login-mobile-code__mobile-input-wrapper, .web-login-scan-code')) return "dialog";
if (document.querySelector('.login-user, [aria-label^="已登录"]')) return "signed_in";
if (!window.__jvHGLoginClicked) {
	const btns = Array.from(document.querySelectorAll('button, [role="button"]'));
	const btn = btns.find((b) => {
		const t = (b.textContent || "").trim();
		return t === "登录" || t === "登录/注册" || t === "立即登录";
	});
	if (btn) {
		window.__jvHGLoginClicked = true;
		btn.click();
		return "clicked";
	}
}
return "ready";
`

func readHGWebCookies() (map[string]string, error) {
	list, err := siteCookies(hgWebCookieDomain)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, ck := range list {
		if ck.Name != "" && ck.Value != "" {
			if _, dup := out[ck.Name]; !dup {
				out[ck.Name] = ck.Value
			}
		}
	}
	return out, nil
}

func clearHGWebCookies() {
	if list, err := siteCookies(hgWebCookieDomain); err == nil {
		for _, ck := range list {
			_ = mygo.Cookies.Delete(ck)
		}
	}
}

func hgCookieSignature(cookies map[string]string) string {
	names := make([]string, 0, len(cookies))
	for name, val := range cookies {
		if val != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = name + "=" + cookies[name]
	}
	return strings.Join(parts, ";")
}

// hgStartWebLogin loads the official Hongguo website in an embedded WebView so
// users can sign in with SMS verification code (plus ByteDance captcha), QR
// scan, or Douyin OAuth, then verifies the resulting session cookies against
// the app account API.
func (a *app) hgStartWebLogin() {
	h := a.hg
	api := a.hgAccount()
	if h == nil || api == nil {
		return
	}
	au := &h.auth
	a.hgStopQR()
	a.hgStopWebLogin()
	au.webMode = true
	au.webErr = ""
	au.webVerifying = false
	au.webStatus = "正在载入红果官网登录页…"
	au.webGen++
	gen := au.webGen
	ctx, cancel := context.WithCancel(context.Background())
	au.webCancel = cancel

	readCookies := au.webCookies
	if readCookies == nil {
		readCookies = readHGWebCookies
	}
	clearCookies := au.clearWebState
	if clearCookies == nil && a.win != nil {
		clearCookies = clearHGWebCookies
	}
	hasCustomCookies := au.webCookies != nil
	if a.win == nil && !hasCustomCookies {
		au.webErr = "窗口尚未就绪，暂时无法打开短信/网页登录"
		au.webStatus = ""
		return
	}

	live := func() bool { return a.hg == h && au.webGen == gen && au.loginOpen && au.webMode }
	signedIn := au.signedIn
	go func() {
		if clearCookies != nil && !signedIn {
			clearCookies()
		}
		var prevSig string
		if cs, err := readCookies(); err == nil && hg.HasAuthSession(cs) {
			prevSig = hgCookieSignature(cs)
		}
		var openErr error
		if a.win != nil {
			a.call(func() {
				if !live() {
					return
				}
				v, err := newWebView(a.win, mygo.WebViewOptions{
					URL:  hgWebLoginURL,
					Page: mygo.PageOptions{UserAgentSuffix: safariUA, PreloadScript: hgWebLoginScrollableDialog},
				})
				if err != nil {
					openErr = err
					return
				}
				v.Page().SetAudioMuted(true)
				a.attachWebContextMenu(v.Page())
				au.webView = v
				au.webStatus = "支持手机号短信验证码、红果 App 或抖音扫码登录"
			})
		} else {
			a.post(func() {
				if live() {
					au.webStatus = "支持手机号短信验证码、红果 App 或抖音扫码登录"
				}
			})
		}
		if openErr != nil {
			a.post(func() {
				if live() {
					au.webErr = "登录页打不开：" + openErr.Error()
					au.webStatus = ""
				}
			})
			return
		}

		tk := time.NewTicker(hgWebPollInterval)
		defer tk.Stop()
		failedSig := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			var page *mygo.Page
			if a.win != nil {
				a.call(func() {
					if live() && au.webView != nil && !au.webVerifying {
						page = au.webView.Page()
					}
				})
			}
			if page != nil {
				ectx, ecancel := context.WithTimeout(ctx, 2*time.Second)
				_, _ = page.EvalContext(ectx, "return JSON.stringify(await (async () => {\n"+hgWebAutoOpenLoginJS+"\n})())")
				ecancel()
			}
			if ctx.Err() != nil {
				return
			}
			cs, err := readCookies()
			if err != nil || !hg.HasAuthSession(cs) {
				continue
			}
			sig := hgCookieSignature(cs)
			if sig == prevSig || sig == failedSig {
				continue
			}
			a.post(func() {
				if live() {
					au.webVerifying = true
					au.webErr = ""
					au.webStatus = "检测到登录态，正在校验红果账号数据…"
				}
			})
			vctx, vcancel := context.WithTimeout(ctx, hgRequestTimeout)
			acc, cerr := api.LoginWithCookies(vctx, cs, "")
			vcancel()
			if ctx.Err() != nil {
				return
			}
			if cerr != nil {
				failedSig = sig
				a.post(func() {
					if live() {
						au.webVerifying = false
						au.webErr = cerr.Error()
						au.webStatus = "可在下方重新完成登录后重试"
					}
				})
				continue
			}
			a.post(func() {
				if !live() {
					return
				}
				a.hgOnLoginSuccess(acc)
			})
			return
		}
	}()
}

func (a *app) hgStopWebLogin() {
	if a.hg == nil {
		return
	}
	au := &a.hg.auth
	au.webGen++
	if au.webCancel != nil {
		au.webCancel()
		au.webCancel = nil
	}
	if au.webView != nil {
		au.webView.Destroy()
		au.webView = nil
	}
	au.webMode = false
	au.webVerifying = false
	au.webStatus = ""
	au.webErr = ""
}

func (a *app) hgStopQR() {
	au := &a.hg.auth
	au.qrGen++
	if au.qrCancel != nil {
		au.qrCancel()
		au.qrCancel = nil
	}
	au.qrID = ""
	au.qrLoading = false
}

func (a *app) hgCloseLogin() {
	if a.hg == nil {
		return
	}
	a.hg.auth.loginOpen = false
	a.hgStopQR()
	a.hgStopWebLogin()
}

// hgCloseAuthDialogs dismisses the active Hongguo dialog on Back.
func (a *app) hgCloseAuthDialogs() bool {
	if a.hg == nil {
		return false
	}
	switch {
	case a.hg.player != nil && a.hg.player.reservation != nil:
		a.hg.player.reservation = nil
	case a.hg.share != nil:
		a.hg.share = nil
	case a.hg.auth.loginOpen:
		a.hgCloseLogin()
	case a.hg.auth.accountOpen:
		a.hg.auth.accountOpen = false
	default:
		return false
	}
	return true
}

func (a *app) hgModalOpen() bool {
	h := a.hg
	return a.mode == modeHongguo && h != nil && (h.share != nil || h.auth.loginOpen || h.auth.accountOpen ||
		h.player != nil && h.player.reservation != nil)
}
