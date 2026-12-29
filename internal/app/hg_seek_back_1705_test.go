package app

import (
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/hub"
)

// #1705: 继续观看 opened 凡人百世书第八季 at 1:06 of episode 21, which the account
// has too. The bar dragged back and the player left at once,
// 继续观看 goes on from where it was dragged to, and the account takes that place.
func TestHGDraggedBackIsWhereItGoesOn1705(t *testing.T) {
	t.Parallel()
	const left = 66 * time.Second
	earlier := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name string
		to   float32
	}{
		{"back a while", 0.25},
		{"to the start", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, resume, tt := hgResumeEnv(t, nil)
			acct := &fakeHGAccount{loggedIn: true, hist: []hg.CloudProgress{{Series: hg.Series{ID: "s8"}, EpisodeID: hgEpisodes1473()[20].ID,
				EpisodeIndex: 21, Position: left, Duration: hgDur1473, EpisodeCount: 112, UpdatedAt: earlier}}}
			a.hub, _ = hub.OpenLog("")
			a.hg.auth.api, a.hg.auth.signedIn = acct, true
			a.hg.auth.setCloudHistory(acct.hist)

			if at := resume().Position(); at != left {
				t.Fatalf("goes on from %v, want %v", at, left)
			}
			tt.Frame()
			bar, ok := tt.Find("进度")
			if !ok {
				t.Fatalf("no progress bar: %q", tt.Texts())
			}
			y := bar.Y + bar.H/2
			tt.Press(bar.X+bar.W*0.8, y)
			tt.Move(bar.X+bar.W*0.5, y)
			tt.Release(bar.X+bar.W*tc.to, y)
			a.hgStopPlayer()

			near := func(got time.Duration) bool {
				return (got - time.Duration(float64(hgDur1473)*float64(tc.to))).Abs() < 200*time.Millisecond
			}
			if at := resume().Position(); !near(at) {
				t.Errorf("goes on from %v", at)
			}
			waitUntil(t, a, tt, "the account taking the place dragged to", func() bool {
				ups, _, _ := acct.snapshot()
				return len(ups) > 0 && near(ups[len(ups)-1].Position)
			})
		})
	}
}

// A few seconds back in an episode the account is past is no going back to
// it: the series stays where the other device got to (#1026).
func TestHGSeekInAnEarlierEpisodeKeepsTheSeries1705(t *testing.T) {
	t.Parallel()
	a, resume, _ := hgResumeEnv(t, nil)
	resume()
	a.hg.auth.signedIn = true
	a.hg.auth.setCloudHistory([]hg.CloudProgress{{Series: hg.Series{ID: "s8"}, EpisodeID: hgEpisodes1473()[89].ID, EpisodeIndex: 90,
		Position: 70 * time.Second, Duration: hgDur1473, EpisodeCount: 112, UpdatedAt: time.Now().Add(-time.Hour)}})
	a.hgSeek(a.hg.player, 61*time.Second)
	if e, _ := hgMergedProgress(a.hg, "s8"); e.EpisodeIndex != 90 {
		t.Fatalf("继续观看 goes on from episode %d, want 90", e.EpisodeIndex)
	}
}
