package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hg"
	"douyin/internal/netease"
)

// fakeNowPlaying stands for the system's media controls (mygo.NowPlaying).
type fakeNowPlaying struct {
	sets      []mygo.NowPlayingInfo
	playbacks []mygo.PlaybackState
	clears    int
	handlers  map[int]func(mygo.MediaCommand, time.Duration)
	nextID    int
}

func newFakeNowPlaying() *fakeNowPlaying {
	return &fakeNowPlaying{handlers: map[int]func(mygo.MediaCommand, time.Duration){}}
}

func (f *fakeNowPlaying) Set(info mygo.NowPlayingInfo) { f.sets = append(f.sets, info) }
func (f *fakeNowPlaying) SetPlayback(s mygo.PlaybackState, _ time.Duration) {
	f.playbacks = append(f.playbacks, s)
}
func (f *fakeNowPlaying) Clear() { f.clears++ }
func (f *fakeNowPlaying) OnCommand(fn func(mygo.MediaCommand, time.Duration)) func() {
	id := f.nextID
	f.nextID++
	f.handlers[id] = fn
	return func() { delete(f.handlers, id) }
}

// press sends a media key, as the system does to each handler.
func (f *fakeNowPlaying) press(t *testing.T, cmd mygo.MediaCommand, pos time.Duration) {
	t.Helper()
	if len(f.handlers) != 1 {
		t.Fatalf("media key %v with %d command handlers, want 1", cmd, len(f.handlers))
	}
	for _, fn := range f.handlers {
		fn(cmd, pos)
	}
}

func (f *fakeNowPlaying) last(t *testing.T) mygo.NowPlayingInfo {
	t.Helper()
	if len(f.sets) == 0 {
		t.Fatal("nothing shown in the system's media controls")
	}
	return f.sets[len(f.sets)-1]
}

func hasCommands(c, want mygo.MediaCommand) bool { return c&want == want }

func TestNowPlayingDouyinFeed(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v.Desc, p.list[0].v.Duration = "第一条 #话题\n换行", time.Minute
	p.list[1].v.Desc, p.list[1].v.Author = "第二条", "另一位"
	ready(t, p.list[0])
	ready(t, p.list[1])
	host := newFakeNowPlaying()
	a := withRoots(&app{pages: []*page{p}})
	a.nowPlaying.host = host
	clock := time.Now()
	a.now = func() time.Time { return clock }
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	tt.Frame()

	info := host.last(t)
	if len(host.sets) != 1 || len(host.playbacks) != 0 {
		t.Fatalf("frames with nothing changed told the system again: sets=%d playbacks=%d", len(host.sets), len(host.playbacks))
	}
	if info.Title != "第一条 #话题 换行" || info.Artist != "作者" || info.Album != modeTitle(modeDouyin) || info.State != mygo.PlaybackPlaying || info.Duration != time.Minute {
		t.Fatalf("shown %+v", info)
	}
	if !hasCommands(info.Commands, mygo.MediaPlay|mygo.MediaPause|mygo.MediaNext|mygo.MediaPrevious|mygo.MediaSeek) || info.Commands&mygo.MediaStop != 0 {
		t.Fatalf("commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPause, 0)
	if !a.paused || host.playbacks[len(host.playbacks)-1] != mygo.PlaybackPaused {
		t.Fatalf("pause key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}
	host.press(t, mygo.MediaPause, 0) // paused already: nothing to do
	if !a.paused || len(host.playbacks) != 1 {
		t.Fatalf("second pause key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}
	host.press(t, mygo.MediaPlay, 0)
	if a.paused || host.playbacks[len(host.playbacks)-1] != mygo.PlaybackPlaying {
		t.Fatalf("play key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}

	host.press(t, mygo.MediaNext, 0)
	if a.cur().idx != 1 {
		t.Fatalf("next key: idx = %d, want 1", a.cur().idx)
	}
	clock = clock.Add(nowPlayingSettle)
	a.syncNowPlaying()
	if info := host.last(t); info.Title != "第二条" || info.Artist != "另一位" {
		t.Fatalf("after next: %+v", info)
	}

	// 老板键 hides the app from the system's controls, and gives the keys back.
	a.bossHidden = true
	a.syncNowPlaying()
	if host.clears != 1 || len(host.handlers) != 0 {
		t.Fatalf("boss key: clears=%d handlers=%d", host.clears, len(host.handlers))
	}
	a.bossHidden = false
	tt.Frame()
	if len(host.handlers) != 1 || host.last(t).Title != "第二条" {
		t.Fatalf("back from boss key: handlers=%d shown=%+v", len(host.handlers), host.last(t))
	}
}

// Videos swiped past are not told to the system, which passes each on to a
// Bluetooth speaker; the one the user stays on is, once (#1613).
func TestNowPlayingTellsOnlyTheVideoStayedOn(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 5)
	for i, s := range p.list {
		s.v.Desc = "视频" + string(rune('A'+i))
		ready(t, s)
	}
	host := newFakeNowPlaying()
	a := withRoots(&app{pages: []*page{p}})
	a.nowPlaying.host = host
	clock := time.Now()
	a.now = func() time.Time { return clock }
	tt := newTester(a)
	tt.Frame()
	for range 4 {
		a.lastNav = time.Time{} // step takes one in 0.4 s
		a.step(1)
		tt.Frame()
		clock = clock.Add(nowPlayingSettle / 2)
		tt.Frame()
	}
	if len(host.sets) != 1 || host.last(t).Title != "视频A" {
		t.Fatalf("while swiping: %d told, last %q", len(host.sets), host.last(t).Title)
	}
	clock = clock.Add(nowPlayingSettle / 2)
	tt.Frame()
	tt.Frame()
	if len(host.sets) != 2 || host.last(t).Title != "视频E" {
		t.Fatalf("after staying: %d told, last %q", len(host.sets), host.last(t).Title)
	}
}

func TestNowPlayingText(t *testing.T) {
	t.Parallel()
	if got := nowPlayingText(" 一\x00二\r\n三\u0085四\xff 😀 ", 240); got != "一 二 三 四 😀" {
		t.Errorf("control characters: %q", got)
	}
	for _, s := range []string{strings.Repeat("长", 3000), strings.Repeat("a😀", 500), strings.Repeat("👨‍👩‍👧", 100)} {
		got := nowPlayingText(s, nowPlayingTitleMax)
		if len(got) > nowPlayingTitleMax || len(got) < nowPlayingTitleMax-30 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
			t.Errorf("cut to %d bytes: %q", len(got), got)
		}
	}
}

func TestNowPlayingJumped(t *testing.T) {
	t.Parallel()
	start := time.Now()
	n := nowPlayingShown{meta: nowPlayingMeta{dur: 10 * time.Second, rate: 1}, state: mygo.PlaybackPlaying, since: start}
	at := start.Add(23 * time.Second) // twice round, and 3 s in
	for _, tc := range []struct {
		pos         time.Duration
		loops, want bool
	}{
		{3 * time.Second, true, false},
		{3 * time.Second, false, true},
		{8 * time.Second, true, true}, // sought
	} {
		if got := n.jumped(tc.pos, at, tc.loops); got != tc.want {
			t.Errorf("at %v, loops %v: jumped = %v", tc.pos, tc.loops, got)
		}
	}
}

func TestNowPlayingHongguoEpisodes(t *testing.T) {
	const duration = 2 * time.Minute
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Duration: duration,
				Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}},
			}, nil
		},
	}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, duration)
	host := newFakeNowPlaying()
	a.nowPlaying.host = host
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "np-series", Title: "总裁的短剧", EpisodeCount: 2}, []hg.Episode{
		{ID: "np-1", Index: 1, Duration: duration},
		{ID: "np-2", Index: 2, Duration: duration},
	}, 0)
	hp := a.hg.player
	waitUntil(t, a, tt, "episode 1 playing", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 0 })
	tt.Frame()

	info := host.last(t)
	if info.Title != "总裁的短剧 · 第1集" || info.Album != modeTitle(modeHongguo) || info.Duration != duration || info.State != mygo.PlaybackPlaying {
		t.Fatalf("shown %+v", info)
	}
	if !hasCommands(info.Commands, mygo.MediaNext|mygo.MediaSeek) || info.Commands&mygo.MediaPrevious != 0 {
		t.Fatalf("first episode commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPrevious, 0) // no episode before the first
	if hp.epIdx != 0 || hp.loading {
		t.Fatalf("previous at the first episode moved: epIdx=%d loading=%v", hp.epIdx, hp.loading)
	}
	host.press(t, mygo.MediaSeek, 30*time.Second)
	mu.Lock()
	seeks := slices.Clone((*opened)[0].player.seeks)
	mu.Unlock()
	if !slices.Contains(seeks, 30*time.Second) {
		t.Fatalf("seek from the system's scrubber: seeks=%v", seeks)
	}
	host.press(t, mygo.MediaPause, 0)
	if !hp.paused {
		t.Fatal("pause key did not pause the episode")
	}

	host.press(t, mygo.MediaNext, 0)
	waitUntil(t, a, tt, "episode 2 open", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 1 })
	tt.Frame()
	info = host.last(t)
	if info.Title != "总裁的短剧 · 第2集" || !hasCommands(info.Commands, mygo.MediaPrevious) || info.Commands&mygo.MediaNext != 0 {
		t.Fatalf("after next: %+v", info)
	}
	host.press(t, mygo.MediaNext, 0) // no episode after the last
	if hp.epIdx != 1 {
		t.Fatalf("next at the last episode moved to %d", hp.epIdx)
	}
}

// A Bili live room takes the media keys from background NetEase playback,
// gives them back once paused, and leaving it gives them to nobody: one
// command handler throughout, none once nothing shows.
func TestNowPlayingBiliLiveHandsOffWithNetease(t *testing.T) {
	svc := &stubNeteaseService{
		songURLs: map[int64]netease.SongURL{
			90200: {ID: 90200, URL: "https://music.example/track.mp3", Duration: 3 * time.Minute},
		},
	}
	a, tt, opened := newNeteaseTestApp(t, svc)
	a.newBiliService = func(bili.Config) bili.Service { return &stubBiliService{} }
	host := newFakeNowPlaying()
	a.nowPlaying.host = host

	a.switchMode(modeNetease)
	a.neteasePlaySong(netease.Song{
		ID:       90200,
		Name:     "宇宙闪烁",
		Artists:  []string{"海龟先生"},
		Album:    "男孩别哭",
		Duration: 3 * time.Minute,
	})
	waitUntil(t, a, tt, "netease playing", func() bool {
		return a.neteasePlaying() && len(*opened) > 0
	})
	lastAudio := (*opened)[len(*opened)-1]
	tt.Frame()
	if info := host.last(t); info.Title != "宇宙闪烁" || info.Artist != "海龟先生" || !hasCommands(info.Commands, mygo.MediaStop|mygo.MediaSeek) {
		t.Fatalf("NetEase shown %+v", info)
	}

	// Keep background audio playing while browsing Bili (simulating background music).
	a.mode = modeBili
	a.ensureBili()
	a.syncNowPlaying()
	if !a.neteasePlaying() || host.last(t).Title != "宇宙闪烁" {
		t.Fatalf("browsing Bili: netease playing=%v shown=%+v", a.neteasePlaying(), host.last(t))
	}
	clears := host.clears

	vp, err := ui.NewVideoPlayer(still{})
	if err != nil {
		t.Fatal(err)
	}
	a.bili.stack = []*biliPage{{kind: biliPageLive}}
	a.bili.live = &biliLivePlayer{room: bili.LiveRoom{Title: "深夜电台", UName: "主播小王"}, pl: players{vp: vp}}
	a.syncNowPlaying()
	info := host.last(t)
	if info.Title != "深夜电台" || info.Artist != "主播小王" || info.Duration != 0 || info.State != mygo.PlaybackPlaying {
		t.Fatalf("live room shown %+v", info)
	}
	if info.Commands&(mygo.MediaSeek|mygo.MediaNext|mygo.MediaPrevious|mygo.MediaStop) != 0 {
		t.Fatalf("live room commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPause, 0)
	if !a.bili.live.paused {
		t.Fatal("pause key did not pause the live room")
	}
	if host.last(t).Title != "宇宙闪烁" {
		t.Fatalf("paused room kept the keys from NetEase: %+v", host.last(t))
	}

	host.press(t, mygo.MediaStop, 0)
	if a.neteaseHasTrack() || lastAudio.Playing() {
		t.Fatal("stop key did not stop NetEase")
	}
	if info := host.last(t); info.Title != "深夜电台" || info.State != mygo.PlaybackPaused {
		t.Fatalf("after NetEase stopped: %+v", info)
	}

	a.bili.stack, a.bili.live = nil, nil
	tt.Frame()
	if host.clears != clears+1 || len(host.handlers) != 0 {
		t.Fatalf("leaving the room: clears=%d (from %d) handlers=%d", host.clears, clears, len(host.handlers))
	}
}

func TestNowPlayingTrayHibernateStealthAndNeteaseBackgroundAdvance(t *testing.T) {
	svc := &stubNeteaseService{
		songURLs: map[int64]netease.SongURL{
			91001: {ID: 91001, URL: "https://music.example/1.mp3", Duration: 3 * time.Minute},
			91002: {ID: 91002, URL: "https://music.example/2.mp3", Duration: 4 * time.Minute},
		},
	}
	factory, _ := fakeTrayFactory()
	a, tt, opened := newNeteaseTestApp(t, svc)
	a.newTray = factory
	host := newFakeNowPlaying()
	a.nowPlaying = nowPlayingShown{host: host}

	// 1. Douyin close-to-tray hibernation clears NowPlaying without needing another frame.
	p := stub("推荐", 1)
	p.list[0].v.Desc, p.list[0].v.Author = "休眠前视频", "测试作者"
	ready(t, p.list[0])
	a.pages = []*page{p}
	tt.Frame()
	if host.last(t).Title != "休眠前视频" || len(host.handlers) != 1 {
		t.Fatalf("before hibernate: %+v handlers=%d", host.last(t), len(host.handlers))
	}
	clears := host.clears
	if !a.hideToTray() {
		t.Fatal("hideToTray failed")
	}
	if host.clears != clears+1 || len(host.handlers) != 0 {
		t.Fatalf("hibernated tray left NowPlaying active: clears=%d (want %d) handlers=%d", host.clears, clears+1, len(host.handlers))
	}
	a.showFromTray()
	if len(host.handlers) != 1 || host.last(t).State != mygo.PlaybackPaused {
		t.Fatalf("showFromTray should restore paused session: handlers=%d last=%+v", len(host.handlers), host.last(t))
	}

	// 2. macOS stealth (hid != nil, hidMain == false) clears NowPlaying immediately.
	win := &fakeStealthWin{bounds: mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 600}, opacity: 1, shadow: true}
	a.stealth.on = true
	now := time.Now()
	clears = host.clears
	a.stealthApply(win, nil, mygo.Point{X: 10, Y: 10}, false, now)
	a.stealthApply(win, nil, mygo.Point{X: 10, Y: 10}, false, now.Add(stealthDelay+10*time.Millisecond))
	if host.clears != clears+1 || len(host.handlers) != 0 {
		t.Fatalf("macOS stealth did not clear NowPlaying: clears=%d (want %d) handlers=%d", host.clears, clears+1, len(host.handlers))
	}
	a.stealthApply(win, nil, mygo.Point{X: 200, Y: 200}, false, now.Add(stealthDelay+50*time.Millisecond))
	a.stealth.on = false
	if len(host.handlers) != 1 {
		t.Fatalf("stealth reveal did not restore NowPlaying: handlers=%d", len(host.handlers))
	}

	// 3. NetEase background track auto-advance in tray (trayKeepsPlaying) updates NowPlaying without UI frames.
	a.switchMode(modeNetease)
	a.neteasePlayQueue([]netease.Song{
		{ID: 91001, Name: "第一首歌", Artists: []string{"歌手甲"}, Album: "专辑一", Duration: 3 * time.Minute},
		{ID: 91002, Name: "第二首歌", Artists: []string{"歌手乙"}, Album: "专辑二", Duration: 4 * time.Minute},
	}, 0)
	waitUntil(t, a, tt, "first track playing", func() bool {
		return a.neteasePlaying() && len(*opened) == 1
	})
	a.trayKeepsPlaying = true
	if !a.hideToTray() {
		t.Fatal("hideToTray with trayKeepsPlaying failed")
	}
	if host.last(t).Title != "第一首歌" || host.last(t).State != mygo.PlaybackPlaying {
		t.Fatalf("keep-playing tray session = %+v", host.last(t))
	}
	(*opened)[0].triggerEnd()
	deadline := time.Now().Add(2 * time.Second)
	for len(*opened) < 2 && time.Now().Before(deadline) {
		for len(a.posted) > 0 {
			(<-a.posted)()
		}
		time.Sleep(5 * time.Millisecond)
	}
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	if len(*opened) != 2 || host.last(t).Title != "第二首歌" || host.last(t).Artist != "歌手乙" || host.last(t).State != mygo.PlaybackPlaying {
		t.Fatalf("background track advance without UI frame did not update NowPlaying: opened=%d last=%+v", len(*opened), host.last(t))
	}
}
