package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/media"

	"github.com/egoist/mygo/ui"
)

// biliSeasonApp plays episode at of a 60-video 合集 whose videos have pages 分P.
func biliSeasonApp(t *testing.T, at, pages int) (*app, *ui.Tester, *bili.Season) {
	t.Helper()
	season := &bili.Season{ID: 7, Title: "直播录像"}
	for i := range 60 {
		season.Episodes = append(season.Episodes, bili.SeasonEpisode{
			AID: int64(1000 + i), BVID: fmt.Sprintf("BV1season%04d", i+1), CID: int64(5000 + 10*i), Title: fmt.Sprintf("录像第%d场", i+1), Duration: time.Hour,
		})
	}
	svc := &stubBiliService{}
	a, tt := newBiliPlayingApp(t, svc)
	svc.detailFn = func(_ context.Context, bvid string) (bili.VideoDetail, error) {
		for _, ep := range season.Episodes {
			if ep.BVID == bvid {
				d := bili.VideoDetail{Video: bili.Video{AID: ep.AID, BVID: bvid, CID: ep.CID, Title: ep.Title, Duration: time.Hour}, Season: season}
				for p := range pages {
					d.Pages = append(d.Pages, bili.Page{CID: ep.CID + int64(p), Index: p + 1, Part: fmt.Sprintf("上半场弹幕版 %d", p+1), Duration: time.Hour})
				}
				return d, nil
			}
		}
		return bili.VideoDetail{}, fmt.Errorf("no video %s", bvid)
	}
	a.biliOpenVideoInMain(bili.Video{BVID: season.Episodes[at].BVID, Title: season.Episodes[at].Title}, 0, nil, true)
	biliWaitPlaying(t, a, tt, season.Episodes[at].BVID)
	return a, tt, season
}

func biliWaitPlaying(t *testing.T, a *app, tt *ui.Tester, bvid string) *biliPlayer {
	t.Helper()
	waitUntil(t, a, tt, "playing "+bvid, func() bool {
		bp := a.bili.player
		return bp != nil && bp.video.BVID == bvid && bp.detailLoaded
	})
	return a.bili.player
}

// The 分P of a video far down a 合集 stay in view above its list, are pressed
// there, and fold away for the videos after it too (#392).
func TestBiliPagesStayAboveTheSeason(t *testing.T) {
	t.Parallel()
	a, tt, season := biliSeasonApp(t, 35, 8)
	bp := a.bili.player
	click(t, tt, "选集 60")
	tt.Frame()
	tt.Frame()
	shot(t, tt, "392-pages.png")
	if first, last := bp.partsList.Visible(); first == 0 || 36 < first || 36 > last {
		t.Fatalf("the 合集 shows rows %d to %d, want the one playing, 36", first, last)
	}
	click(t, tt, "P3  上半场弹幕版 3")
	if a.bili.player != bp || bp.partIdx != 2 {
		t.Fatalf("pressed P3, plays part %d", bp.partIdx+1)
	}
	click(t, tt, "收起分 P")
	tt.Frame()
	if tt.HasText("P3  上半场弹幕版 3") || !tt.HasText("视频选集（3/8）") {
		t.Fatalf("folded: %q", tt.Texts())
	}
	shot(t, tt, "392-folded.png")
	a.biliPlaySeasonEpisodeFor(bp, season.Episodes[45])
	bp = biliWaitPlaying(t, a, tt, season.Episodes[45].BVID)
	click(t, tt, "选集 60")
	tt.Frame()
	tt.Frame()
	if tt.HasText("P3  上半场弹幕版 3") {
		t.Fatal("the next video's 分P are not folded")
	}
	if first, last := bp.partsList.Visible(); 46 < first || 46 > last {
		t.Fatalf("the next video's 合集 shows rows %d to %d, want 46", first, last)
	}
	click(t, tt, "展开分 P")
	tt.Frame()
	if !tt.HasText("P3  上半场弹幕版 3") {
		t.Fatal("the 分P did not come back")
	}
}

// 选集 opens at the video playing, and stays where it is scrolled meanwhile.
func TestBiliSeasonOpensAtThePlayingVideo(t *testing.T) {
	t.Parallel()
	a, tt, _ := biliSeasonApp(t, 35, 1)
	bp := a.bili.player
	shows := func(what string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		if first, last := bp.partsList.Visible(); first == 0 || 36 <= first || 36 >= last {
			t.Fatalf("%s shows rows %d to %d, want 36 in the middle", what, first, last)
		}
	}
	click(t, tt, "选集")
	shows("选集")
	if tt.HasText("收起分 P") {
		t.Fatal("a video of one part has the 分P list")
	}
	bp.partsList.ScrollTo(0, ui.Start)
	tt.Frame()
	tt.Frame()
	if first, _ := bp.partsList.Visible(); first != 0 {
		t.Fatalf("选集 went back to row %d by itself", first)
	}
	bp.drawerTab = biliDrawerTabComments
	tt.Frame()
	bp.drawerTab = biliDrawerTabParts
	shows("选集 opened again")
}

// Every route timed out: the main window and 小窗 say so in words and retry
// (#402).
func TestBiliTimeoutIsSaidInWords(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	bp := a.bili.player
	open := a.openBiliStream
	a.openBiliStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		return players{}, fmt.Errorf("media: load DASH video index: %w", context.DeadlineExceeded)
	}
	bp.releasePlayer()
	a.biliLoadStream(bp, bp.currentCID(), 0)
	waitUntil(t, a, tt, "time out", func() bool { return bp.errMsg != "" })
	const want = "播放超时，换过线路和清晰度仍没有画面，请重试"
	tt.Frame()
	if !tt.HasText(want) {
		t.Fatalf("main window after a timeout: %q", tt.Texts())
	}
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Frame()
	if !pt.HasText(want) {
		t.Fatalf("小窗 after a timeout: %q", pt.Texts())
	}
	a.openBiliStream = open
	click(t, pt, "重试")
	waitUntil(t, a, tt, "streams again", func() bool { return bp.pl.vp != nil && !bp.loading && bp.errMsg == "" })
}

func TestBiliOpenErrText(t *testing.T) {
	t.Parallel()
	timeout := fmt.Errorf("read: %w", context.DeadlineExceeded)
	if got := biliOpenErrText(timeout, false); got != "获取播放地址超时，请检查网络后重试" {
		t.Errorf("no address in time: %q", got)
	}
	if got := biliOpenErrText(errors.New("地区限制"), true); got != "地区限制" {
		t.Errorf("another error: %q", got)
	}
	none, some := openTimeoutLine(0, "upstream_bytes=0"), openTimeoutLine(9, "upstream_bytes=9")
	if !strings.Contains(none, "no media data arrived") || !strings.Contains(some, "no picture came of it") || !strings.HasSuffix(some, "upstream_bytes=9") {
		t.Errorf("logged %q and %q", none, some)
	}
}
