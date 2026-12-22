package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/netease"
	"github.com/egoist/mygo/ui"
)

func TestDanmakuWindowAndLoop(t *testing.T) {
	a := &app{}
	s := &slot{danmaku: []dy.Danmaku{{At: time.Second, Text: "past"}, {At: 35 * time.Second, Text: "visible"}, {At: 50 * time.Second, Text: "next"}}, dmTo: 64 * time.Second, lastAt: 60 * time.Second}
	a.loadDanmaku(s, 40*time.Second)
	if len(s.danmaku) != 2 || s.danmaku[0].Text != "visible" {
		t.Fatal("old bullet comments retained or visible ones lost")
	}
	a.watch(s, 0)
	if len(s.danmaku) != 0 || s.dmTo != 0 || s.dmGen != 1 {
		t.Fatal("loop did not restart the bounded bullet-comment window")
	}
}

func TestDanmakuReloadKeepsFlyingComments(t *testing.T) {
	a := &app{}
	for _, at := range []time.Duration{0, 7 * time.Second, 32 * time.Second, 33 * time.Second, 64 * time.Second, 65 * time.Second} {
		for _, reload := range []string{"seek", "resume"} {
			s := &slot{v: dy.Video{Duration: time.Minute * 5}, resume: at}
			if reload == "seek" {
				s.dec = &paced{}
				a.seek(s, at)
			} else {
				a.release(s)
			}
			start := max(0, at-flight)
			if s.dmTo > start || s.dmTo+32*time.Second <= start {
				t.Errorf("%s at %v: starts loading at %v, missing flying comments from %v", reload, at, s.dmTo, start)
			}
		}
	}
}

func TestDanmakuSkipsMissedWindows(t *testing.T) {
	a := &app{dmOff: true}
	s := &slot{dmTo: 32 * time.Second, dmLoading: true, v: dy.Video{Duration: time.Hour}}
	a.loadDanmaku(s, 10*time.Minute)
	if s.dmTo != 32*time.Second {
		t.Fatal("moved the window while its request was still in flight")
	}
	s.dmLoading = false
	a.loadDanmaku(s, 10*time.Minute)
	if s.dmTo != 576*time.Second {
		t.Fatalf("after leaving danmaku off: next window starts at %v, want 9m36s", s.dmTo)
	}
}

func TestSeekingDoesNotAutoAdvance(t *testing.T) {
	a := &app{autoNext: true}
	s := &slot{lastAt: 42 * time.Second, seekTarget: 42 * time.Second, seeking: true}
	if a.watch(s, time.Second) || a.watch(s, 42*time.Second) {
		t.Fatal("async seek mistaken for end of video")
	}
	if !a.watch(s, 0) {
		t.Fatal("real loop no longer advances")
	}
}

func TestProfileSelectionBeforeQueuedAutoNext(t *testing.T) {
	p := stub("@作者", 3)
	p.grid, p.playing = true, true
	p.list[0].v.Desc = "第一条作品"
	p.list[1].v.Desc = "第二条作品"
	p.list[2].v.Desc = "第三条作品"
	a := withRoots(&app{pages: []*page{stub("推荐", 1), p}, autoNext: true, posted: make(chan func(), 8)})
	s := p.list[0]
	ready(t, s)
	defer s.vp.Close()
	tt := newTester(a)
	for range 3 {
		tt.Wheel(650, 300, 0, -40)
	}
	if p.idx != 0 {
		t.Fatalf("scrolled past first work to %d", p.idx)
	}
	// The old video's clock wrapped, but navigation wins before its queued update runs.
	s.lastAt = 30 * time.Second
	tt.Frame()
	var advance func()
	select {
	case advance = <-a.posted:
	default:
		t.Fatal("loop did not schedule auto-next")
	}
	a.back()
	tt.Frame()
	if err := tt.Click("第二条作品"); err != nil {
		t.Fatal(err)
	}
	advance()
	tt.Frame()
	if p.idx != 1 || !p.playing {
		t.Fatalf("queued auto-next overrode clicked work: index %d", p.idx)
	}
	tt.Wheel(650, 300, 0, -40)
	if p.idx != 0 {
		t.Fatalf("cannot scroll back from selected work: index %d", p.idx)
	}
}

func TestPlaybackShowsCoverUntilFirstPicture(t *testing.T) {
	p := stub("推荐", 1)
	s := p.list[0]
	s.v.Poster = "cover"
	cover := image.NewRGBA(image.Rect(0, 0, 160, 90))
	draw.Draw(cover, cover.Bounds(), image.NewUniform(color.RGBA{R: 230, B: 180, A: 255}), image.Point{}, draw.Src)
	a := withRoots(&app{pages: []*page{p}, img: newImages(nil, nil)})
	a.img.m[s.v.Poster] = &picture{bmp: ui.NewBitmap(cover)}
	tt := newTester(a)
	tt.Frame()
	coverVisible := func() bool {
		pixel := tt.Image().RGBAAt(650, 380)
		return pixel.R > 200 && pixel.B > 150 && pixel.G < 20
	}
	if !coverVisible() || tt.HasText("视频载入中") {
		t.Fatal("loading stage should show the cover without a loading label")
	}
	tt.ClickAt(650, 380)
	tt.Advance(pictureDoubleClickDelay)
	if !a.paused {
		t.Fatal("cover intercepted the playback click")
	}
	ready(t, s)
	defer s.vp.Close()
	tt.Frame()
	if coverVisible() {
		t.Fatal("cover remained over the first picture")
	}
}

func TestPlaybackErrorCanRetry(t *testing.T) {
	p := stub("推荐", 1)
	s := p.list[0]
	s.loading = false
	s.err = errors.New("network error")
	a := &app{pages: []*page{p}, posted: make(chan func(), 1)}
	tt := newTester(a)
	if !tt.HasText("视频暂时无法播放") {
		t.Fatal("playback error invisible")
	}
	if err := tt.Click("重新加载"); err != nil {
		t.Fatal(err)
	}
	if !s.loading || s.err != nil {
		t.Fatal("retry did not clear failed state")
	}
	a.release(s)
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("canceled retry did not return")
	}
}

func TestNavigationKeepsPlayer(t *testing.T) {
	p := stub("推荐", 1)
	a := &app{pages: []*page{p}, paused: true}
	s := p.list[0]
	ready(t, s)
	s.dec = &paced{}
	s.dec.done.Store(int64(42 * time.Second))
	// The still decoder is closed by VideoPlayer; dec supplies only the clock.
	before := s.vp
	a.open(&page{title: "合集", grid: true, done: true})
	if s.vp != before || s.vp.Playing() || s.at() != 42*time.Second {
		t.Fatal("opening a collection lost the player or position")
	}
	a.open(&page{title: "作者", grid: true, done: true})
	a.back()
	a.back()
	if s.vp != before || s.loading || !a.paused || s.at() != 42*time.Second {
		t.Fatal("return did not preserve player, pause, and progress")
	}
	a.release(s)
	if s.resume != 42*time.Second {
		t.Fatalf("released progress = %v", s.resume)
	}
}

func TestOnlyOneHeldPlayer(t *testing.T) {
	p := stub("推荐", 3)
	a := &app{pages: []*page{p}}
	for _, s := range p.list {
		ready(t, s)
	}
	a.hold(p.list[0])
	a.hold(p.list[1])
	if p.list[0].vp != nil || a.held != p.list[1] {
		t.Fatal("more than one held player")
	}
	p.idx = 2
	a.fill()
	if p.list[0].vp != nil || p.list[1].vp == nil || p.list[2].vp == nil {
		t.Fatal("wrong playback budget")
	}
	for _, s := range p.list {
		a.release(s)
	}
}

func TestReleaseCancelsLoadingAndAllowsRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &slot{loading: true, cancel: cancel, err: errors.New("failed"), loadGen: 4, dmLoading: true, danmaku: nil}
	a := &app{}
	a.release(s)
	if ctx.Err() == nil || s.loading || s.err != nil || s.loadGen != 5 || s.dmLoading {
		t.Fatal("release left stale loading/error state")
	}
	if _, err := a.build(ctx, s.v, a.vodOptionsFunc(), "", 0, 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled build: %v", err)
	}
}

func TestPicturesBoundDecodedSizeAndMemory(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1920, 1080))); err != nil {
		t.Fatal(err)
	}
	bmp, err := decodePicture(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w != 720 || h != 405 {
		t.Fatalf("cover size %dx%d", w, h)
	}
	im := newImages(nil, nil)
	im.frame = 1
	im.m["old"] = &picture{bmp: bmp, bytes: pictureBudget, used: 0}
	im.m["shown"] = &picture{bmp: bmp, bytes: 720 * 405 * 4, used: 1}
	im.bytes = pictureBudget + 720*405*4
	im.sweep()
	if im.m["old"] != nil || im.m["shown"] == nil || im.bytes != 720*405*4 {
		t.Fatal("byte budget did not evict offscreen pictures")
	}
}

func TestPicturesDoNotQueueOffscreenDownloads(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	done := make(chan func(), 16)
	im := newImages(func(string) ([]byte, error) { calls.Add(1); <-gate; return nil, errors.New("test") }, func(fn func()) { done <- fn })
	limit := cap(im.slots)
	for i := 0; i < 100; i++ {
		im.get(string(rune(i + 1)))
	}
	if len(im.slots) != limit {
		t.Fatalf("active downloads %d, want %d", len(im.slots), limit)
	}
	close(gate)
	for range limit {
		select {
		case fn := <-done:
			fn()
		case <-time.After(time.Second):
			t.Fatal("image load did not finish")
		}
	}
	if int(calls.Load()) != limit {
		t.Fatalf("downloads queued for hidden images: %d, want %d", calls.Load(), limit)
	}
}

// Measure real decoder allocation using the same 1080p frame repeatedly.
func BenchmarkPictureDecode(b *testing.B) {
	var data bytes.Buffer
	png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
	for _, tc := range []struct {
		name   string
		decode func([]byte) (*ui.Bitmap, error)
	}{{"original", ui.DecodeBitmap}, {"bounded", decodePicture}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				bmp, err := tc.decode(data.Bytes())
				if err != nil {
					b.Fatal(err)
				}
				w, h := bmp.Size()
				b.ReportMetric(float64(w*h*4), "retained-pixel-bytes")
			}
		})
	}
}

// #153: a minimized window builds no frame, yet 连播 moves on as the video
// loops, not once the window shows again.
func TestMinimizedFeedMovesOnAsVideoLoops(t *testing.T) {
	p := stub("推荐", 2)
	a := withRoots(&app{pages: []*page{p}, autoNext: true, posted: make(chan func(), 8)})
	s := p.list[0]
	ready(t, s)
	defer s.vp.Close()
	s.resume = 9 * time.Second // where it plays, with no sound or stream to tell
	a.followVideo()
	s.resume = 200 * time.Millisecond
	a.followVideo()
	select {
	case advance := <-a.posted:
		advance()
	default:
		t.Fatal("the video looped while minimized and 连播 did not move on")
	}
	if p.idx != 1 {
		t.Fatalf("playing video %d, want the next one", p.idx)
	}
}

// #229: 倒序连播 goes up an author's works or a 合集 as each video ends, stops
// at the first, and leaves a feed going down; its chip shows by 连播 in an
// ordered page alone and is kept.
func TestReverseAutoNextInAuthorWorks(t *testing.T) {
	works := stub("@作者", 3)
	works.authorID, works.idx = "au", 1
	a := withRoots(&app{pages: []*page{works}, autoNext: true, reverseNext: true, posted: make(chan func(), 8), settingsFile: t.TempDir() + "/settings.json"})
	ends := func(p *page) {
		t.Helper()
		s := p.list[p.idx]
		if s.vp == nil {
			ready(t, s)
			vp := s.vp
			t.Cleanup(func() { vp.Close() })
		}
		s.resume = 9 * time.Second
		a.followVideo()
		s.resume = 200 * time.Millisecond
		a.followVideo()
		select {
		case advance := <-a.posted:
			advance()
		default:
			t.Fatal("the video looped and 连播 did not move")
		}
	}
	ends(works)
	if works.idx != 0 {
		t.Fatalf("倒序连播 from work 1 went to %d, want 0", works.idx)
	}
	ends(works)
	if works.idx != 0 || a.toast == "" {
		t.Fatalf("at the first work: playing %d, toast %q", works.idx, a.toast)
	}
	a.toast = ""

	tt := newTester(a)
	tt.Frame()
	openBarMore(t, tt)
	if err := tt.Click("倒序"); err != nil {
		t.Fatalf("no 倒序 chip in the author's works: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if a.reverseNext {
		t.Fatal("the 倒序 chip did not turn it off")
	}
	if err := tt.Click("倒序"); err != nil {
		t.Fatalf("re-enabling 倒序 chip failed: %v", err)
	}
	tt.Frame()
	a.saveSettings()
	next := &app{}
	next.loadSettings(a.settingsFile)
	if !next.reverseNext {
		t.Fatal("倒序连播 not kept")
	}

	// A 合集 page is also ordered and reverses auto-next, showing the 倒序 chip.
	mix := stub(mixTitle+"精选合集", 3)
	mix.idx = 2
	a.pages = []*page{mix}
	tt.Frame()
	if _, ok := tt.Access("倒序"); !ok {
		t.Fatal("a 合集 page did not show the 倒序 chip")
	}
	ends(mix)
	if mix.idx != 1 {
		t.Fatalf("倒序连播 in 合集 from 2 went to %d, want 1", mix.idx)
	}

	// A feed is not ordered: no 倒序 chip, and auto-next still goes down.
	feed := stub("推荐", 2)
	a.pages = []*page{feed}
	tt.Frame()
	if _, ok := tt.Access("倒序"); ok {
		t.Fatal("a feed shows the 倒序 chip")
	}
	ends(feed)
	if feed.idx != 1 {
		t.Fatalf("倒序连播 turned a feed around: playing %d, want 1", feed.idx)
	}
}

// #220: 切走窗口时, chosen in 设置 and kept, pauses what plays as the app is
// left and plays it on as it comes back, leaving what the user paused
// paused; 自动小窗播放 plays it on in 小窗 (抖音/红果/B站), which coming back
// closes, leaves 小窗/小竖屏/托盘 alone, and never pops 小窗 for 网易云音乐.
func TestLeavingTheAppPausesOrOpensPip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	p := stub("推荐", 2)
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	tt := newTester(a)
	a.openSettings(settingsLook)
	tt.Frame()
	tvClickScrolled(t, a, tt, "自动暂停")
	tt.Frame()
	a.saveSettings()
	next := &app{}
	next.loadSettings(file)
	if a.blurAction != blurPause || next.blurAction != blurPause {
		t.Fatalf("自动暂停 chosen %q, read back %q", a.blurAction, next.blurAction)
	}
	// Close 设置 before testing normal blurPip; first verify open modals block blurPip.
	a.blurAction = blurPip
	a.leftApp()
	if a.pipOn || a.blurPip {
		t.Fatalf("open 设置 modal should block blurPip: pipOn=%v blurPip=%v", a.pipOn, a.blurPip)
	}
	a.settingsOpen = false
	a.blurAction = blurPause

	// Douyin: pause on blur, resume on focus; manual pause stays paused.
	a.leftApp()
	if !a.paused {
		t.Fatal("left the app, the video plays on")
	}
	a.cameBack()
	if a.paused {
		t.Fatal("came back, the video stays paused")
	}
	a.toggle() // the user pauses it
	a.leftApp()
	a.cameBack()
	if !a.paused {
		t.Fatal("came back, the video the user paused plays")
	}

	// Douyin grid page (not playing): blurPause does not flip paused.
	a.toggle() // unpause
	grid := &page{title: "精选", grid: true}
	a.pages = []*page{grid}
	a.leftApp()
	if a.paused || a.blurResume != nil {
		t.Fatalf("blur on grid page should not pause: paused=%v blurResume=%v", a.paused, a.blurResume != nil)
	}
	a.pages = []*page{p}

	// Douyin: blurPip opens 小窗 and cameBack closes it; existing 小窗 blocks further action.
	a.blurAction = blurPip
	a.leftApp()
	if !a.pipOn || !a.blurPip {
		t.Fatalf("left the app, 小窗 did not open: pipOn=%v blurPip=%v", a.pipOn, a.blurPip)
	}
	a.blurAction = blurPause
	a.leftApp() // 小窗's own going: nothing more
	if a.paused {
		t.Fatal("with 小窗 open, leaving paused it")
	}
	a.cameBack()
	if a.pipOn || a.paused || a.blurPip {
		t.Fatalf("came back: 小窗 %v, paused %v, blurPip %v", a.pipOn, a.paused, a.blurPip)
	}

	// Active login/verifyPassport, folder picker, or download modals must not let blurPip minimize the window.
	a.blurAction = blurPip
	for _, tc := range []struct {
		name  string
		set   func()
		clear func()
	}{
		{"loginOpen", func() { a.loginOpen = true }, func() { a.loginOpen = false }},
		{"pickingDownloadDir", func() { a.pickingDownloadDir = true }, func() { a.pickingDownloadDir = false }},
		{"dlConfirm", func() { a.dlConfirm = &downloadConfirm{} }, func() { a.dlConfirm = nil }},
		{"dl.open", func() { a.dl.open = true }, func() { a.dl.open = false }},
	} {
		tc.set()
		a.leftApp()
		if a.pipOn || a.blurPip {
			t.Fatalf("%s should block blurPip: pipOn=%v blurPip=%v", tc.name, a.pipOn, a.blurPip)
		}
		tc.clear()
	}

	// Screen lock clears pending blurResume and blurPip and ignores blur while locked (#212).
	a.blurAction = blurPause
	a.leftApp()
	if !a.paused || a.blurResume == nil {
		t.Fatalf("expected blur pause before screen lock: paused=%v blurResume=%v", a.paused, a.blurResume != nil)
	}
	a.pauseOnScreenLock()
	a.screenLocked = false
	a.cameBack()
	if !a.paused || a.blurResume != nil {
		t.Fatalf("unlock + cameBack after pauseOnScreenLock must not auto-resume: paused=%v blurResume=%v", a.paused, a.blurResume != nil)
	}
	a.toggle() // unpause
	a.blurAction = blurPip
	a.leftApp()
	if !a.pipOn || !a.blurPip {
		t.Fatalf("expected blurPip before screen lock: pipOn=%v blurPip=%v", a.pipOn, a.blurPip)
	}
	a.pauseOnScreenLock()
	if a.pipOn || a.blurPip || !a.paused {
		t.Fatalf("pauseOnScreenLock should close blurPip and pause: pipOn=%v blurPip=%v paused=%v", a.pipOn, a.blurPip, a.paused)
	}
	a.toggle() // unpause while screenLocked is still true
	a.leftApp()
	if a.pipOn || a.blurPip {
		t.Fatalf("leftApp while screenLocked must be a no-op: pipOn=%v blurPip=%v", a.pipOn, a.blurPip)
	}
	a.screenLocked = false

	// Portrait companion mode must not open 小窗 on blurPip.
	a.portrait = true
	a.blurAction = blurPip
	a.leftApp()
	if a.pipOn || a.blurPip {
		t.Fatalf("portrait mode should not open 小窗 on blur: pipOn=%v blurPip=%v", a.pipOn, a.blurPip)
	}
	a.portrait = false

	// Tray hibernation clears pending blurResume so waking from tray never blasts audio.
	a.blurAction = blurPause
	a.leftApp()
	if !a.paused || a.blurResume == nil {
		t.Fatalf("expected blur pause before tray: paused=%v blurResume=%v", a.paused, a.blurResume != nil)
	}
	a.hibernateForTray()
	a.cameBack()
	if !a.paused {
		t.Fatal("cameBack after hibernateForTray must not auto-resume audio")
	}

	// Hongguo mode: blurPip opens 小窗 and cameBack closes it; blurPause pauses & resumes.
	hgVP := &fakeHGVideoPlayer{playing: true, dur: 90 * time.Second}
	ah := &app{
		mode: modeHongguo,
		hg: &hgApp{
			stack:  []*hgPage{{kind: hgPagePlayer}},
			player: &hgPlayer{pl: players{vp: hgVP}},
		},
		blurAction: blurPip,
	}
	ah.hg.auth.loginOpen = true
	ah.leftApp()
	if ah.pipOn || ah.blurPip {
		t.Fatalf("hg modal should block blurPip: pipOn=%v blurPip=%v", ah.pipOn, ah.blurPip)
	}
	ah.hg.auth.loginOpen = false
	ah.leftApp()
	if !ah.pipOn || !ah.blurPip {
		t.Fatalf("hg blurPip did not open 小窗: pipOn=%v blurPip=%v", ah.pipOn, ah.blurPip)
	}
	ah.cameBack()
	if ah.pipOn || ah.blurPip {
		t.Fatalf("hg cameBack did not close 小窗: pipOn=%v blurPip=%v", ah.pipOn, ah.blurPip)
	}
	ah.blurAction = blurPause
	ah.leftApp()
	if !ah.hg.player.paused {
		t.Fatal("hg blurPause did not pause episode")
	}
	ah.cameBack()
	if ah.hg.player.paused {
		t.Fatal("hg cameBack did not resume episode")
	}

	// Bilibili video mode: unloaded player (vp==nil) is ignored; playing video opens 小窗 / pauses & resumes.
	biliApp := &biliApp{
		stack:  []*biliPage{{kind: biliPagePlayer}},
		player: &biliPlayer{},
	}
	ab := &app{mode: modeBili, bili: biliApp, blurAction: blurPip}
	ab.leftApp()
	if ab.pipOn || ab.blurPip {
		t.Fatalf("bili blurPip with nil vp should not open 小窗: pipOn=%v blurPip=%v", ab.pipOn, ab.blurPip)
	}
	biliApp.player.pl.vp = &fakeHGVideoPlayer{playing: true, dur: 2 * time.Minute}
	biliApp.loginOpen = true
	ab.leftApp()
	if ab.pipOn || ab.blurPip {
		t.Fatalf("bili modal should block blurPip: pipOn=%v blurPip=%v", ab.pipOn, ab.blurPip)
	}
	biliApp.loginOpen = false
	ab.leftApp()
	if !ab.pipOn || !ab.blurPip {
		t.Fatalf("bili blurPip did not open 小窗: pipOn=%v blurPip=%v", ab.pipOn, ab.blurPip)
	}
	ab.cameBack()
	if ab.pipOn || ab.blurPip {
		t.Fatalf("bili cameBack did not close 小窗: pipOn=%v blurPip=%v", ab.pipOn, ab.blurPip)
	}
	ab.blurAction = blurPause
	ab.leftApp()
	if !ab.bili.player.paused {
		t.Fatal("bili blurPause did not pause video")
	}
	ab.cameBack()
	if ab.bili.player.paused {
		t.Fatal("bili cameBack did not resume video")
	}

	// NetEase Music mode: blurPip must NOT open 小窗 or interrupt music; blurPause pauses & resumes cleanly.
	song := netease.Song{ID: 42, Name: "夜曲"}
	audio := &fakeNeteaseAudio{playing: true, dur: 3 * time.Minute}
	np := newNeteasePlayer(netease.QualityExHigh)
	np.current = &song
	np.audio = audio
	an := &app{
		mode:       modeNetease,
		netease:    &neteaseApp{player: np},
		blurAction: blurPip,
	}
	an.leftApp()
	if an.pipOn || an.blurPip || !an.neteasePlaying() {
		t.Fatalf("netease blurPip should leave music playing without 小窗: pipOn=%v blurPip=%v playing=%v", an.pipOn, an.blurPip, an.neteasePlaying())
	}
	an.blurAction = blurPause
	an.leftApp()
	if an.neteasePlaying() || !np.paused {
		t.Fatalf("netease blurPause did not pause music: playing=%v paused=%v", an.neteasePlaying(), np.paused)
	}
	an.cameBack()
	if !an.neteasePlaying() || np.paused {
		t.Fatalf("netease cameBack did not resume music: playing=%v paused=%v", an.neteasePlaying(), np.paused)
	}
	// User manually pauses music: blurPause + cameBack leaves it paused.
	an.neteaseTogglePlay()
	an.leftApp()
	an.cameBack()
	if an.neteasePlaying() || !np.paused {
		t.Fatalf("netease user-paused track should stay paused: playing=%v paused=%v", an.neteasePlaying(), np.paused)
	}
}
