package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/hg"
)

func TestHGOldVega(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]bool{
		`PCI\VEN_1002&DEV_15DD&REV_CB`:          true,  // Ryzen 3 2200GE, Vega 8
		`pci\ven_1002&dev_1636&subsys_12345678`: true,  // Renoir, as Windows may spell it
		`PCI\VEN_1002&DEV_164E`:                 false, // Raphael, RDNA 2, "AMD Radeon(TM) Graphics" too
		`PCI\VEN_1002&DEV_687F`:                 false, // Radeon RX Vega 64, a card
		`PCI\VEN_1002&DEV_744C`:                 false, // Radeon RX 7900 XTX
		`PCI\VEN_10DE&DEV_15DD`:                 false, // another maker's
		`pci\ven_10de&dev_2820&subsys_14161462`: false,
		`Root\GameViewerIddDriver`:              false,
		``:                                      false,
	} {
		if got := hgOldVega([]string{`Root\MuMuIddDriver`, id}); got != want {
			t.Errorf("%q: %v, want %v", id, got, want)
		}
	}
}

// 单解码引擎 turned on in 设置 closes the episode open ahead and opens none
// beside the one playing; the next still plays at the switch. It is kept, and
// turned off it overrules what the GPU needs.
func TestHGOneEngineSetting(t *testing.T) {
	const dur = 100 * time.Second
	svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: id, Duration: dur, ExpiresAt: time.Now().Add(time.Hour), Streams: []hg.Stream{
			{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + id, Height: 720},
		}}, nil
	}}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, dur)
	a.loadSettings(a.settingsFile)
	a.hgOpenAhead = true
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "one-engine", EpisodeCount: 2}, []hg.Episode{{ID: "one", Index: 1}, {ID: "two", Index: 2}}, 0)
	waitUntil(t, a, tt, "episode 1 playing", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil })
	mu.Lock()
	first := (*opened)[0].player
	mu.Unlock()
	first.setPos(95 * time.Second)
	tt.Frame()
	waitUntil(t, a, tt, "episode 2 open ahead", func() bool {
		ahead := a.hg.player.prefetchAhead
		return ahead != nil && ahead.isDone()
	})
	mu.Lock()
	ahead := (*opened)[1].player
	mu.Unlock()

	toggle := func() {
		t.Helper()
		a.openModeSettings(modeHongguo)
		tt.Frame()
		clickScrolled(t, tt, "红果单解码引擎开关")
		a.settingsOpen = false
		tt.Frame()
	}
	toggle()
	if !a.oneEngine() || a.hg.player.prefetchAhead != nil || !ahead.closed {
		t.Fatalf("on: one engine %v, still open ahead %v", a.oneEngine(), a.hg.player.prefetchAhead != nil)
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(a.settingsFile)
	if !next.oneEngine() {
		t.Fatal("the choice is not kept")
	}
	a.hgFinish(a.hg.player, dur, dur)
	waitUntil(t, a, tt, "episode 2 playing", func() bool {
		hp := a.hg.player
		return hp.pl.vp != nil && hp.pb.EpisodeID == "two" && !hp.loading
	})

	a.hgOneEngine = true // an old GPU
	toggle()
	if a.oneEngine() || !a.hgOpensAhead() {
		t.Fatal("off does not overrule the GPU")
	}
}

// The choice belongs to this computer's GPU: a backup has none of it, and a
// restored one leaves it.
func TestHGOneEngineNotInBackup(t *testing.T) {
	t.Parallel()
	on := true
	s := settings{HGOneEngine: &on}
	if s.equal(settings{}) {
		t.Fatal("a changed choice is not saved")
	}
	s.keepLocal(settings{})
	if b, err := json.Marshal(s); err != nil || s.HGOneEngine != nil {
		t.Fatalf("the backup has it: %s, %v", b, err)
	}
	s.keepLocal(settings{HGOneEngine: &on})
	if s.HGOneEngine == nil || !*s.HGOneEngine {
		t.Fatal("restoring a backup changed it")
	}
}

// Cover previews are a second engine beside a 小窗 or a B站 window.
func TestOneEngineStopsCoverPreviews(t *testing.T) {
	svc := &stubBiliService{recommendFn: func(context.Context, int) ([]bili.Video, error) {
		return makeBiliTestVideos("hm", 1), nil
	}, playURLFn: func(context.Context, string, int64, int) (bili.Playback, error) {
		return bili.Playback{URL: "https://cdn.example/preview.mp4"}, nil
	}}
	a, tt, opened := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "home", func() bool { return tt.HasText("测试视频 1") })
	hoverBiliCover(t, tt, "测试视频 1", pickHoverDelay)
	waitUntil(t, a, tt, "preview", func() bool { return tt.HasText("暂停预览") })
	a.setOneEngine(true)
	if !opened.at(0).closed || a.bili.preview != nil {
		t.Fatal("the preview playing stays open")
	}
	hoverBiliCover(t, tt, "测试视频 1", time.Second)
	if opened.len() != 1 || a.bili.preview != nil {
		t.Fatal("a cover still plays")
	}

	d := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	d.picks = stub("精选", 2)
	d.picks.grid = true
	d.root(d.picks)
	ready(t, d.picks.list[0])
	d.setOneEngine(true)
	if d.picks.list[0].opened() {
		t.Fatal("精选's preview stays open")
	}
}
