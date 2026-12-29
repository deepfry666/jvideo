package app

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
)

func TestWatchedFrac1724(t *testing.T) {
	t.Parallel()
	const m = time.Minute
	for _, tc := range []struct {
		name  string
		it    hub.Item
		total int
		want  float32
	}{
		{"part way", hub.Item{Progress: 3 * m, Duration: 10 * m}, 0, 0.3},
		{"to its last seconds", hub.Item{Progress: 10*m - time.Second, Duration: 10 * m}, 0, 1},
		{"past its length", hub.Item{Progress: 11 * m, Duration: 10 * m}, 0, 1},
		{"watched, the place unknown", hub.Item{Duration: 10 * m}, 0, 1},
		{"watched, the length unknown", hub.Item{Progress: 3 * m}, 0, 1},
		{"a live room", hub.Item{Live: true, Progress: 3 * m}, 0, 0},
		{"an episode of unknown many", hub.Item{Episode: 3, Progress: 5 * m, Duration: 10 * m}, 0, 0.5},
		{"the 3rd of 10 episodes, half", hub.Item{Episode: 3, Progress: 5 * m, Duration: 10 * m}, 10, 0.25},
		{"the last of 10 episodes, through", hub.Item{Episode: 10, Progress: 10 * m, Duration: 10 * m}, 10, 1},
		{"past the episodes listed", hub.Item{Episode: 12, Progress: 5 * m, Duration: 10 * m}, 10, 0.95},
	} {
		if got := watchedFrac(tc.it, tc.total); math.Abs(float64(got-tc.want)) > 1e-4 {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		e    hg.WatchEntry
		want float32
	}{
		{"followed, never opened", hg.WatchEntry{EpisodeCount: 80}, 0},
		{"at episode 41 of 80", hg.WatchEntry{EpisodeCount: 80, EpisodeIndex: 41, Duration: 2 * m}, 41.0 / 80},
		{"watched through, now again from episode 2", hg.WatchEntry{EpisodeCount: 80, FinishedEpisodes: 80, EpisodeIndex: 2, Position: m, Duration: 2 * m}, 1},
	} {
		if got := hgWatchedFrac(tc.e, 0); math.Abs(float64(got-tc.want)) > 1e-4 {
			t.Errorf("红果 %s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Every mode's cards show the bar at their cover's foot, over the share of its
// width that was watched, however wide the card is; a video not watched has
// none (#1724).
func TestCardsShowHowFarWatched1724(t *testing.T) {
	old := pal
	t.Cleanup(func() { pal = old })
	const m = time.Minute
	img := newImages(func(string) ([]byte, error) { return nil, os.ErrNotExist }, func(func()) {})
	spec := biliGridSpecs[0]
	feed := &page{title: "精选", grid: true, done: true, covers: portraitCovers, list: []*slot{
		{v: dy.Video{ID: "seen", Desc: "看过", Duration: m}}, {v: dy.Video{ID: "new", Desc: "没看过", Duration: m}}, {v: dy.Video{ID: "phone", Desc: "手机看到一半", Duration: m}},
	}}
	past := &page{title: "观看历史", grid: true, done: true, watchHistory: true, covers: portraitCovers, list: feed.list}

	inRow := func(draw func(a *app, c *ui.Context)) func(a *app, c *ui.Context) { // as the grid has a card that grows
		return func(a *app, c *ui.Context) { ui.Row(c).Children(func() { draw(a, c) }) }
	}

	for _, tc := range []struct {
		name  string
		mode  appMode
		ratio float32 // the cover's width over its height
		want  float32
		draw  func(a *app, c *ui.Context)
	}{
		{"抖音 看过", modeDouyin, feed.covers.ratio(), 1, func(a *app, c *ui.Context) { a.card(c, feed, 0, feed.list[0], ui.Element{}) }},
		{"抖音 没看过", modeDouyin, feed.covers.ratio(), 0, func(a *app, c *ui.Context) { a.card(c, feed, 1, feed.list[1], ui.Element{}) }},
		{"抖音 手机同步来的位置", modeDouyin, feed.covers.ratio(), 0.5, func(a *app, c *ui.Context) { a.card(c, feed, 2, feed.list[2], ui.Element{}) }},
		{"抖音 观看历史，位置未知", modeDouyin, feed.covers.ratio(), 0, func(a *app, c *ui.Context) { a.card(c, past, 0, past.list[0], ui.Element{}) }},
		{"抖音 观看历史，位置已知", modeDouyin, feed.covers.ratio(), 0.5, func(a *app, c *ui.Context) { a.card(c, past, 2, past.list[2], ui.Element{}) }},
		{"B站 推荐", modeBili, 16.0 / 9, 0.3, func(a *app, c *ui.Context) {
			a.biliVideoCard(c, a.bili, bili.Video{BVID: "BVpart", Title: "一"}, spec)
		}},
		{"B站 没看过", modeBili, 16.0 / 9, 0, func(a *app, c *ui.Context) {
			a.biliVideoCard(c, a.bili, bili.Video{BVID: "BVnew", Title: "一"}, spec)
		}},
		{"B站 排行榜", modeBili, 16.0 / 9, 0.3, inRow(func(a *app, c *ui.Context) {
			a.biliRankCard(c, a.bili, 0, bili.Video{BVID: "BVpart", Title: "一"}, spec)
		})},
		{"B站 观看历史", modeBili, 16.0 / 9, 0.75, inRow(func(a *app, c *ui.Context) {
			a.biliHistoryCard(c, a.bili, 0, bili.HistoryItem{Video: bili.Video{BVID: "BVx", Title: "一", Duration: 4 * m}, Progress: 3 * m}, spec)
		})},
		{"B站 观看历史，已看完", modeBili, 16.0 / 9, 1, inRow(func(a *app, c *ui.Context) {
			a.biliHistoryCard(c, a.bili, 0, bili.HistoryItem{Video: bili.Video{BVID: "BVx", Title: "一", Duration: 4 * m}, Progress: -1}, spec)
		})},
		{"B站 番剧", modeBili, 3.0 / 4, 0.5, func(a *app, c *ui.Context) {
			a.biliPGCCard(c, a.bili, bili.PGCSeason{SeasonID: 9, Title: "番"})
		}},
		{"红果 账号看到第 41 集，共 80 集", modeHongguo, 3.0 / 4, 40.5 / 80, func(a *app, c *ui.Context) {
			a.hgSeriesCard(c, a.hg, hg.Series{ID: "h1", Title: "短剧", EpisodeCount: 80})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{feed}, mode: tc.mode, img: img, bili: &biliApp{img: img}, hg: &hgApp{img: img}})
			a.hg.auth.histBy = map[string]hg.CloudProgress{"h1": {Series: hg.Series{ID: "h1"}, EpisodeIndex: 41, Position: m, Duration: 2 * m}}
			a.hub, _ = hub.OpenLog("")
			for _, it := range []hub.Item{
				{Source: hub.Douyin, ID: "seen", Duration: m},
				{Source: hub.Douyin, ID: "phone", Progress: m / 2, Duration: m},
				{Source: hub.Bili, ID: "BVpart", Progress: 3 * m, Duration: 10 * m},
				{Source: hub.Bili, ID: biliSeasonID(9), Episode: 4, Progress: 5 * m, Duration: 10 * m},
			} {
				a.hub.Record(it)
			}
			const w = 300
			var accent ui.Color
			tt := ui.NewTester(func(c *ui.Context) {
				pal = paletteFor(false, tc.mode)
				accent = pal.accent
				ui.Column(c).Width(w).Children(func() { tc.draw(a, c) })
			}, w, 560)
			tt.Move(w-1, 559) // off the card
			tt.Frame()
			if got := barWidth1724(tt, accent, int(w/tc.ratio)-2, w); math.Abs(float64(got-tc.want)) > 0.03 {
				saveWatchBarShot(t, tt)
				t.Fatalf("bar over %.3f of the cover, want %.3f", got, tc.want)
			}
			saveWatchBarShot(t, tt)
		})
	}
}

// barWidth1724 is the share of row y, between the cover's round corners, in
// the accent from its left on.
func barWidth1724(tt *ui.Tester, accent ui.Color, y, w int) float32 {
	const corner = 12
	img := tt.Image()
	near := func(x int) bool {
		p := img.RGBAAt(x, y)
		return math.Abs(float64(p.R)-float64(accent.R)) < 12 && math.Abs(float64(p.G)-float64(accent.G)) < 12 && math.Abs(float64(p.B)-float64(accent.B)) < 12
	}
	x := corner
	for x < w-corner && near(x) {
		x++
	}
	switch x {
	case corner:
		return 0
	case w - corner:
		return 1
	}
	return float32(x) / float32(w)
}

func saveWatchBarShot(t *testing.T, tt *ui.Tester) {
	dir := os.Getenv("MYDOUYIN_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, "1724-"+filepath.Base(t.Name())+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
