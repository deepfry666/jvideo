package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/media"
)

func TestParseEpisodeRanges(t *testing.T) {
	for in, want := range map[string][][2]int{
		"1-10":                 {{1, 10}},
		"第3集":                  {{3, 3}},
		" 1 - 3、15，20~22 ":     {{1, 3}, {15, 15}, {20, 22}},
		"10到8":                 {{8, 10}},
		"5,,":                  {{5, 5}},
		"":                     nil,
		"0":                    nil,
		"1-":                   nil,
		"-3":                   nil,
		"1-2-3":                nil,
		"前十集":                  nil,
		"99999999999999999999": nil,
	} {
		if got, ok := parseEpisodeRanges(in); !slices.Equal(got, want) || ok != (want != nil) {
			t.Errorf("parseEpisodeRanges(%q) = %v, %v, want %v", in, got, ok, want)
		}
	}
}

// pickClicker clicks what tt shows by its label, a frame on.
func pickClicker(t *testing.T, tt *ui.Tester) func(string) {
	return func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v; texts %q", label, err, tt.Texts())
		}
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
}

// #1430: 红果's drawer has 选集下载, and a second pick counts only its own.
func TestHGPickEpisodesToDownload(t *testing.T) {
	downloads := t.TempDir()
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "ep.mp4", time.Time{}, strings.NewReader("episode "+r.URL.Path))
	}))
	defer cdn.Close()
	svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: id, Duration: time.Minute, Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: cdn.URL + "/" + id + ".mp4"}}}, nil
	}}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.dl.gap = time.Millisecond
	a.downloadDir = downloads
	a.exposeStream = func(_ context.Context, src string, _ media.StreamOptions, _ bool) (string, func(), error) {
		return src, func() {}, nil
	}
	a.switchMode(modeHongguo)
	var eps []hg.Episode
	for i := range 40 {
		eps = append(eps, hg.Episode{ID: fmt.Sprintf("s%d", i+1), Index: i + 1, Duration: time.Minute})
	}
	a.hgOpenPlayer(hg.Series{ID: "s", Title: "短剧", EpisodeCount: 40}, eps, 0)
	hp := a.hg.player
	hp.showEpisodes()
	waitUntil(t, a, tt, "playing", func() bool { return hp.pl.vp != nil && !hp.loading })
	click := pickClicker(t, tt)
	shot(t, tt, "1430-hg-drawer.png")

	saved := func() (out []string) {
		files, _ := filepath.Glob(filepath.Join(downloads, "短剧", "*.mp4"))
		for _, f := range files {
			out = append(out, filepath.Base(f))
		}
		return out
	}
	pick := func(numbers, button string) {
		t.Helper()
		click("选集下载")
		a.epPick.text = numbers
		tt.Frame()
		click("选中")
		shot(t, tt, "1430-hg.png")
		click(button)
		drainUntil(t, a, numbers, func() bool { return !a.hasActiveDownloads() })
	}
	pick("2-3", "下载所选 (2)")
	if got := saved(); !slices.Equal(got, []string{"第002集.mp4", "第003集.mp4"}) {
		t.Fatalf("saved %v", got)
	}
	pick("3-4", "下载所选 (1)")
	if got := saved(); !slices.Equal(got, []string{"第002集.mp4", "第003集.mp4", "第004集.mp4"}) || a.toast != "「短剧」下载完成：1 集，失败 0 集" {
		t.Fatalf("saved %v, toast %q", got, a.toast)
	}
}
