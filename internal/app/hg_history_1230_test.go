package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// recentHGAccount tells its latest progress before its history.
type recentHGAccount struct {
	*fakeHGAccount
	recent    []hg.CloudProgress
	recentErr error
	historyGo chan struct{}
	failAfter int // history offset from which pages fail, 0 for none
}

func (f *recentHGAccount) CloudReadProgress(context.Context, []int, int, map[int]int64) (hg.CloudHistoryPage, error) {
	return hg.CloudHistoryPage{Items: f.recent}, f.recentErr
}

func (f *recentHGAccount) CloudHistory(ctx context.Context, bookType, offset, limit int) (hg.CloudHistoryPage, error) {
	if f.historyGo != nil && bookType == hg.BookTypeSeries && offset == 0 {
		<-f.historyGo
	}
	if f.failAfter > 0 && offset >= f.failAfter {
		return hg.CloudHistoryPage{}, errors.New("offline")
	}
	return f.fakeHGAccount.CloudHistory(ctx, bookType, offset, limit)
}

func cloudAt(id string, ep int, at time.Time) hg.CloudProgress {
	return hg.CloudProgress{Series: hg.Series{ID: id, Title: "剧" + id}, EpisodeID: fmt.Sprint(id, "-", ep), EpisodeIndex: ep, Position: time.Minute, UpdatedAt: at}
}

// What was watched on another device just now is here before the history is,
// each series once; failing or empty, the history is read all the same (#409).
func TestHGRecentProgressComesFirst(t *testing.T) {
	now := time.Now()
	acct := &recentHGAccount{
		fakeHGAccount: &fakeHGAccount{loggedIn: true, account: hg.Account{BizUserID: "7"}, hist: []hg.CloudProgress{cloudAt("1", 9, now), cloudAt("2", 3, now.Add(-time.Hour))}},
		recent:        []hg.CloudProgress{cloudAt("1", 9, now)},
		historyGo:     make(chan struct{}),
	}
	a, tt := newHGTestApp(t, &stubHGService{})
	a.newHGAccount = func(hg.Service) hgAccountAPI { return acct }
	a.switchMode(modeHongguo)
	h := a.hg
	a.hgCheckAuth()
	waitUntil(t, a, tt, "the latest", func() bool { return h.auth.histBy["1"].EpisodeIndex == 9 })
	if e, ok := hgMergedProgress(h, "1"); !ok || e.EpisodeIndex != 9 || !h.auth.histLoading || len(h.auth.hist) != 1 {
		t.Fatalf("before the history: %+v %v, loading %v", e, ok, h.auth.histLoading)
	}
	close(acct.historyGo)
	waitUntil(t, a, tt, "the history", func() bool { return !h.auth.histLoading })
	if len(h.auth.hist) != 2 || h.auth.histWholeAt.IsZero() {
		t.Fatalf("history %+v", h.auth.hist)
	}

	for _, err := range []error{errors.New("PARAM_INVALID"), nil} {
		acct.recent, acct.recentErr = nil, err
		h.auth.setCloudHistory(nil)
		a.hgRefreshHistory()
		waitUntil(t, a, tt, "the history alone", func() bool { return !h.auth.histLoading })
		if len(h.auth.hist) != 2 || h.auth.histErr != "" {
			t.Fatalf("with the latest failing as %v: %+v, %q", err, h.auth.hist, h.auth.histErr)
		}
	}

	// The history cut short keeps what was known past the cut.
	acct.hist = nil
	for i := range 150 {
		acct.hist = append(acct.hist, cloudAt(fmt.Sprint(1000+i), 2, now.Add(-time.Duration(i)*time.Minute)))
	}
	a.hgRefreshHistory()
	waitUntil(t, a, tt, "150 series", func() bool { return !h.auth.histLoading })
	total := len(h.auth.hist)
	acct.failAfter = 1
	a.hgRefreshHistory()
	waitUntil(t, a, tt, "the history cut short", func() bool { return !h.auth.histLoading })
	if total != 150 || len(h.auth.hist) != total {
		t.Fatalf("%d series, %d once cut short", total, len(h.auth.hist))
	}

	// Another account sees none of it.
	a.hgLogout()
	if len(h.auth.hist) != 0 || len(h.auth.histBy) != 0 {
		t.Fatal("the history outlived its account")
	}
}

// A 合集 or a single video goes to the account's shelf as what it is, known
// here from the shelf or the history after a restart (#405).
func TestHGFavoriteTellsContentType(t *testing.T) {
	for _, tc := range []struct {
		name   string
		series hg.Series
		hist   int
		shelf  int
		want   int
	}{
		{"series", hg.Series{ID: "7100000000000001", ContentType: 1}, 0, 0, 1},
		{"album", hg.Series{ID: "7100000000000002", ContentType: hg.ContentTypeAlbum}, 0, 0, hg.ContentTypeAlbum},
		{"album by history", hg.Series{ID: "7100000000000003"}, hg.BookTypeAlbum, 0, hg.ContentTypeAlbum},
		{"single by history", hg.Series{ID: "7100000000000004"}, hg.BookTypeSingle, 0, hg.ContentTypePUGC},
		{"single by shelf", hg.Series{ID: "7100000000000005"}, 0, hg.ContentTypePUGC, hg.ContentTypePUGC},
		{"unknown", hg.Series{ID: "7100000000000006"}, 0, 0, 0},
	} {
		svc := &typedHGService{stubHGService: &stubHGService{}, types: map[string]int{}}
		h := &hgApp{svc: svc}
		h.auth.histBy = map[string]hg.CloudProgress{tc.series.ID: {BookType: tc.hist}}
		h.auth.favs = []hg.CloudFavorite{{Series: hg.Series{ID: tc.series.ID, ContentType: tc.shelf}}}
		hgNoteContentType(h, tc.series)
		if got := svc.types[tc.series.ID]; got != tc.want {
			t.Errorf("%s: told %d, want %d", tc.name, got, tc.want)
		}
	}
}

type typedHGService struct {
	*stubHGService
	types map[string]int
}

func (s *typedHGService) NoteContentType(id string, contentType int) { s.types[id] = contentType }
