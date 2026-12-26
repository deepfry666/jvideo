package app

import (
	"context"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/media"
)

// gatedEngine shows its first picture once ready is set.
type gatedEngine struct {
	*ui.VideoPlayer
	ready *atomic.Bool
}

func (e gatedEngine) Ready() bool { return e.ready.Load() }

// #312: 换一部 shows the next drama's poster, already loaded, until the first
// episode's first picture, although the episode list comes back meanwhile with
// a cover not loaded yet; then the picture shows at once. The episodes after
// it never show the poster again.
func TestHGNextDramaHoldsPosterUntilFirstPicture(t *testing.T) {
	for _, pip := range []bool{false, true} {
		t.Run(onOff(pip, "小窗", "主窗口"), func(t *testing.T) {
			list, stream := make(chan struct{}), make(chan struct{})
			svc := &playerStubHGService{resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
				if epID == "b-1" {
					<-stream
				}
				return hg.Playback{EpisodeID: epID, Duration: time.Minute, ExpiresAt: time.Now().Add(time.Hour),
					Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}}}, nil
			}}
			svc.episodesFn = func(_ context.Context, id string) ([]hg.Episode, error) {
				if id == "b" {
					<-list
				}
				return []hg.Episode{{ID: id + "-1", Index: 1, CoverURL: id + "-1-cover"}, {ID: id + "-2", Index: 2, CoverURL: id + "-2-cover"}}, nil
			}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			var ready atomic.Bool
			ready.Store(true)
			a.openHGStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
				vp, err := ui.NewVideoPlayer(still{})
				if err != nil {
					return players{}, err
				}
				return players{vp: &streamPlayer{engine: gatedEngine{vp, &ready}}}, nil
			}
			a.switchMode(modeHongguo)
			tt.Frame()
			img := a.hg.img
			img.fetch = func(string) ([]byte, error) { select {} } // no other cover ever loads
			img.m["poster-a"], img.m["poster-b"] = solidCover(red), solidCover(blue)
			dramas := []hg.Series{{ID: "a", Title: "上一部", CoverURL: "poster-a"}, {ID: "b", Title: "下一部", CoverURL: "poster-b"}}
			a.hg.discPages = map[string]*hgSeriesList{a.hg.discChannel: {items: dramas}}
			a.hgOpenPlayer(dramas[0], nil, 0)
			waitUntil(t, a, tt, "the first drama playing", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil })

			ready.Store(false)
			a.hgNextDrama()
			hp := a.hg.player
			view, at := tt, func() color.RGBA { return tt.Image().RGBAAt(450, 250) }
			if pip {
				a.pipOn = true
				view = ui.NewTester(a.pipView, 270, 480)
				at = func() color.RGBA { return view.Image().RGBAAt(135, 200) }
			}
			poster := func(when string) {
				t.Helper()
				view.Frame()
				if c := at(); !isBlue(c) {
					t.Fatalf("%s: the stage shows %v, want the drama's poster", when, c)
				}
			}
			poster("before the list")
			close(list)
			waitUntil(t, a, tt, "the list", func() bool { return len(hp.episodes) == 2 })
			poster("the list back, the stream resolving")
			close(stream)
			waitUntil(t, a, tt, "the stream open", func() bool { return hp.pl.vp != nil })
			poster("the stream open, no picture yet")

			ready.Store(true)
			view.Frame()
			if c := at(); isBlue(c) {
				t.Fatalf("the first picture is ready and the poster still covers it: %v", c)
			}

			ready.Store(false)
			a.hgPlayEpisodeSeamless(1)
			waitUntil(t, a, tt, "episode 2 open", func() bool { return hp.epIdx == 1 && hp.pl.vp != nil })
			view.Frame()
			if c := at(); isBlue(c) {
				t.Fatalf("episode 2: the drama's poster flashed: %v", c)
			}
			a.hgStopPlayer()
		})
	}
}

// Going on to another episode before the first one ever showed leaves the
// poster behind: that episode has a cover of its own.
func TestHGPosterEndsWithTheFirstEpisode(t *testing.T) {
	svc := &playerStubHGService{resolveFn: func(ctx context.Context, _ string) (hg.Playback, error) {
		<-ctx.Done()
		return hg.Playback{}, ctx.Err()
	}}
	svc.episodesFn = func(context.Context, string) ([]hg.Episode, error) {
		return []hg.Episode{{ID: "e1", Index: 1, CoverURL: "one"}, {ID: "e2", Index: 2, CoverURL: "red"}}, nil
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hg.img.fetch = func(string) ([]byte, error) { select {} }
	a.hg.img.m["poster"], a.hg.img.m["red"] = solidCover(blue), solidCover(red)
	a.hgOpenPlayer(hg.Series{ID: "a", Title: "剧", CoverURL: "poster"}, nil, 0)
	waitUntil(t, a, tt, "the list", func() bool { return len(a.hg.player.episodes) == 2 })
	a.hgStepEpisode(1)
	tt.Frame()
	tt.Advance(slideTime / 3)
	if top, bottom := tt.Image().RGBAAt(450, 150), tt.Image().RGBAAt(450, 500); !isBlue(top) || !isRed(bottom) {
		t.Fatalf("mid slide: top %v, bottom %v; want the poster leaving above episode 2's cover", top, bottom)
	}
	tt.Advance(slideTime)
	tt.Frame()
	if c := tt.Image().RGBAAt(450, 250); !isRed(c) {
		t.Fatalf("episode 2 loading shows %v, want its cover", c)
	}
	a.hgStopPlayer()
}
