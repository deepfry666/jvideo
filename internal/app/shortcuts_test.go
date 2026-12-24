package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/media"
	"douyin/internal/netease"
)

// The player's keys are Douyin's web player's: → or D tapped goes on 5 s;
// held past the keyboard's repeat, it plays at 2x until let go of, and the
// speed chosen stays as it was; Z likes.
func TestPlayerKeys(t *testing.T) {
	a, tt, s := newPlayingShortVideo(t)
	a.setLiked = func(string, bool) error { return nil }

	for _, key := range []ui.Key{ui.KeyRight, ui.KeyD} {
		s.seeking, s.seekTarget = false, 0
		tt.Key(0, key)
		tt.Frame()
		tt.Frame()
		if !s.seeking || s.seekTarget != 5*time.Second || a.rate() != 1.5 {
			t.Fatalf("%v tapped: seeking %v to %v at %gx; want to 5s at 1.5x", key, s.seeking, s.seekTarget, a.rate())
		}

		s.seeking, s.seekTarget = false, 0
		tt.KeyDown(key)
		tt.Frame()
		tt.Advance(boostHoldDelay)
		tt.Frame()
		if a.rate() != 2 || math.Float64frombits(a.speedBits.Load()) != 2 || a.playSpeed() != 1.5 {
			t.Fatalf("%v held: playing at %gx (decoders %g), speed chosen %g; want 2x over 1.5", key, a.rate(), math.Float64frombits(a.speedBits.Load()), a.playSpeed())
		}
		tt.KeyUp(key)
		tt.Frame()
		if a.rate() != 1.5 || math.Float64frombits(a.speedBits.Load()) != 1.5 || s.seeking {
			t.Fatalf("%v let go of: playing at %gx, seeking %v; want 1.5x where it was", key, a.rate(), s.seeking)
		}
	}

	tt.Key(0, ui.KeyZ)
	tt.Frame()
	if !s.v.Liked {
		t.Fatal("Z did not like the video")
	}
}

// newPlayingShortVideo is 推荐 playing a short video at 1.5x.
func newPlayingShortVideo(t *testing.T) (*app, *ui.Tester, *slot) {
	t.Helper()
	f, err := media.Open("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	vd, err := f.Video()
	if err != nil {
		t.Fatal(err)
	}
	var speed atomic.Uint64
	s := &slot{v: dy.Video{ID: "a", Duration: time.Minute}, players: players{dec: &paced{VideoDecoder: vd, speed: &speed}}}
	t.Cleanup(func() { s.dec.Close() })
	ready(t, s)
	p := &page{title: "推荐", done: true, list: []*slot{s}}
	a := withRoots(&app{pages: []*page{p}, speeds: speedsAll(1.5)})
	tt := newTester(a)
	tt.Frame()
	return a, tt, s
}

// Keys bound in 快捷键 replace the defaults: 播放/暂停 on P, and 前进 on .,
// which keeps 前进's hold to play at 2x.
func TestReboundPlayerKeys(t *testing.T) {
	a, tt, s := newPlayingShortVideo(t)
	a.bindKey(actPlayPause, keyCombo{0, ui.KeyP})
	a.bindKey(actSeekForward, keyCombo{0, ui.KeyPeriod})

	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.paused {
		t.Fatal("Space still pauses")
	}
	tt.Key(0, ui.KeyP)
	tt.Frame()
	if !a.paused {
		t.Fatal("P did not pause")
	}
	tt.Key(0, ui.KeyP)
	tt.Frame()

	tt.Key(0, ui.KeyRight)
	tt.Frame()
	tt.Frame()
	if s.seeking {
		t.Fatal("→ still seeks")
	}
	tt.Key(0, ui.KeyPeriod)
	tt.Frame()
	tt.Frame()
	if !s.seeking || s.seekTarget != 5*time.Second {
		t.Fatalf(". tapped: seeking %v to %v", s.seeking, s.seekTarget)
	}
	s.seeking, s.seekTarget = false, 0
	tt.KeyDown(ui.KeyPeriod)
	tt.Frame()
	tt.Advance(boostHoldDelay)
	tt.Frame()
	if a.rate() != 2 {
		t.Fatalf(". held: %gx", a.rate())
	}
	tt.KeyUp(ui.KeyPeriod)
	tt.Frame()
	if a.rate() != 1.5 || s.seeking {
		t.Fatalf(". let go of: %gx, seeking %v", a.rate(), s.seeking)
	}
}

func TestRecommendDefaultPreservesCustomP(t *testing.T) {
	b := resolveKeys(map[string]string{"playPause": "P"})
	if b[actPlayPause].name != "P" || len(b[actRecommend].combos) != 0 {
		t.Fatalf("custom P = %q, recommend = %q", b[actPlayPause].name, b[actRecommend].name)
	}
}

// 哔哩哔哩's player seeks with 前进's keys too, and holding one plays at 2x.
func TestReboundSeekBili(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.bindKey(actSeekForward, keyCombo{0, ui.KeyPeriod})
	tt.KeyDown(ui.KeyPeriod)
	tt.Frame()
	tt.Advance(boostHoldDelay)
	tt.Frame()
	if a.rate() != 2 {
		t.Fatalf(". held in 哔哩哔哩: %gx", a.rate())
	}
	if !tt.HasText("2 倍速播放中 ▸▸") {
		t.Fatalf(". held in 哔哩哔哩: missing boost capsule in texts %q", tt.Texts())
	}
	tt.KeyUp(ui.KeyPeriod)
	tt.Frame()
	if a.rate() != 1 {
		t.Fatalf(". let go of: %gx", a.rate())
	}
}

// ] and [ change the speed by 调速步进 within 0.25x to 4x and \ goes back to
// 1x, each saying so; a live room keeps to 1x; ⌘⇧[ stays 透明度's.
func TestSpeedKeys(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}, speeds: speedsAll(1)})
	a.speedStep = 0.1
	tt := newTester(a)
	a.now = tt.Now
	tt.Frame()
	// The stage's indicator: its label alone, the speed button's being "倍速：…".
	says := func(value string) bool { return tt.HasText("倍速") && tt.HasText(value) }

	before := a.speedBits.Load()
	for range 3 {
		tt.Key(0, ui.KeyBracketRight)
		tt.Frame()
	}
	// The indicator says each press at once; the players wait for the last.
	if a.playSpeed() != 1.3 || a.speedBits.Load() != before || !says("1.3x") {
		t.Fatalf("] ×3 by 0.1, pressing: %gx, players at %gx", a.playSpeed(), math.Float64frombits(a.speedBits.Load()))
	}
	tt.Advance(speedSettle - time.Millisecond)
	tt.Frame()
	if a.speedBits.Load() != before {
		t.Fatalf("] ×3 settled early: players at %gx", math.Float64frombits(a.speedBits.Load()))
	}
	tt.Advance(time.Millisecond)
	tt.Frame()
	if a.playSpeed() != 1.3 || math.Float64frombits(a.speedBits.Load()) != 1.3 || !says("1.3x") {
		t.Fatalf("] ×3 by 0.1: %gx, texts %q", a.playSpeed(), tt.Texts())
	}
	tt.Key(0, ui.KeyBackslash)
	tt.Frame()
	if a.playSpeed() != 1 || !says("1x") {
		t.Fatalf("\\: %gx, texts %q", a.playSpeed(), tt.Texts())
	}
	tt.Key(0, ui.KeyBackslash)
	tt.Frame()
	if a.playSpeed() != 1.3 || !says("1.3x") {
		t.Fatalf("second backslash: %gx, texts %q", a.playSpeed(), tt.Texts())
	}
	a.speedStep = 0.5
	for range 10 {
		tt.Key(0, ui.KeyBracketLeft)
		tt.Frame()
	}
	if a.playSpeed() != minSpeed {
		t.Fatalf("[ ×10 by 0.5: %gx, want %g", a.playSpeed(), minSpeed)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if a.playSpeed() != minSpeed || a.seeThrough == 0 {
		t.Fatalf("⌘⇧]: speed %g, 透明度 %g", a.playSpeed(), a.seeThrough)
	}

	a.cur().list[0].v.Live = &dy.Live{}
	tt.Key(0, ui.KeyBracketRight)
	tt.Frame()
	if a.playSpeed() != minSpeed || !tt.HasText("直播不能调倍速") {
		t.Fatalf("] on a live room: %gx, texts %q", a.playSpeed(), tt.Texts())
	}
}

// S and W go to the next and previous video as ↓ and ↑ do, and type in the
// search box rather than switching under it.
func TestWASDSteps(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	tt := newTester(a)
	tt.Frame()
	p := a.cur()

	tt.Key(0, ui.KeyS)
	tt.Frame()
	if p.idx != 1 {
		t.Fatalf("S: at video %d; want 1", p.idx)
	}
	a.lastNav = time.Time{}
	tt.Key(0, ui.KeyW)
	tt.Frame()
	if p.idx != 0 {
		t.Fatalf("W: at video %d; want 0", p.idx)
	}

	a.lastNav = time.Time{}
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("ws")
	tt.Frame()
	if p.idx != 0 || a.query != "ws" {
		t.Fatalf("typing ws in the search box: at video %d, query %q; want 0 and ws", p.idx, a.query)
	}
}

func TestBossKeyConfigRecordingAndToggle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	registered := map[string]func(){}
	var conflictAcc string
	a := withRoots(&app{
		pages: []*page{stub("推荐", 2)},
		registerGlobalKey: func(acc string, fn func()) error {
			if acc == conflictAcc {
				return fmt.Errorf("conflict: %s", acc)
			}
			registered[acc] = fn
			return nil
		},
		unregisterGlobalKey: func(acc string) {
			delete(registered, acc)
		},
	})
	a.loadSettings(file)
	if a.currentBossKey().key != 0 {
		t.Fatalf("default boss key = %v, want unset", a.currentBossKey())
	}
	if err := a.syncBossKey(); err != nil {
		t.Fatalf("syncBossKey default: %v", err)
	}
	if len(registered) != 0 {
		t.Fatalf("unset boss key should not register any global shortcut: %v", registered)
	}

	// Open Settings -> 快捷键: mode shortcuts are absent, boss key defaults to 未设置.
	a.openSettings(settingsKeys)
	tt := newTester(a)
	tt.Frame()
	if tt.HasText("切换抖音 / 红果短剧 / 哔哩哔哩") {
		t.Fatalf("removed mode shortcuts still listed: %q", tt.Texts())
	}

	// Record a custom valid combo (Alt+Backquote).
	tvClickScrolled(t, a, tt, "修改老板键")
	tt.Frame()
	if a.bossKeyRec == nil {
		t.Fatal("boss key recording did not start")
	}

	// Reject bare letter without modifier.
	tt.Key(0, ui.KeyB)
	tt.Frame()
	if a.bossKeyRec == nil || !strings.Contains(a.bossKeyRec.note, "修饰键") {
		t.Fatalf("bare key should be rejected: rec=%+v", a.bossKeyRec)
	}

	// Reject OS-occupied hotkey while staying in recording mode.
	conflictAcc = "Alt+Q"
	tt.Key(ui.Alt, ui.KeyQ)
	tt.Frame()
	if a.bossKeyRec == nil || !strings.Contains(a.bossKeyRec.note, "已被系统或其他程序占用") {
		t.Fatalf("conflicting key should stay recording with note: rec=%+v", a.bossKeyRec)
	}

	// Bind Alt+Backquote.
	tt.Key(ui.Alt, ui.KeyBackquote)
	tt.Frame()
	wantCustom := keyCombo{ui.Alt, ui.KeyBackquote}
	if a.bossKeyRec != nil || a.currentBossKey() != wantCustom || registered["Alt+`"] == nil {
		t.Fatalf("after custom bind: rec=%v key=%v reg=%v", a.bossKeyRec, a.currentBossKey(), registered)
	}

	// Triggering the registered global boss key pauses playback and hides; triggering again restores.
	if a.paused || a.inTray {
		t.Fatalf("initial state: paused=%v inTray=%v", a.paused, a.inTray)
	}
	registered["Alt+`"]()
	if !a.paused || !a.inTray {
		t.Fatalf("after first boss key: paused=%v inTray=%v", a.paused, a.inTray)
	}
	registered["Alt+`"]()
	if !a.paused || a.inTray {
		t.Fatalf("after second boss key: paused=%v inTray=%v (must stay paused on restore)", a.paused, a.inTray)
	}

	// Starting recording pauses active global registration; Escape restores it.
	tvClickScrolled(t, a, tt, "修改老板键")
	tt.Frame()
	if a.bossKeyRec == nil || len(registered) != 0 {
		t.Fatalf("starting boss key recording should pause global registration: rec=%v reg=%v", a.bossKeyRec, registered)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.bossKeyRec != nil || !a.settingsOpen || registered["Alt+`"] == nil {
		t.Fatalf("Esc cancel: rec=%v settingsOpen=%v reg=%v", a.bossKeyRec, a.settingsOpen, registered)
	}

	// Persists custom boss key across restart.
	next := &app{}
	next.loadSettings(file)
	if next.currentBossKey() != wantCustom {
		t.Fatalf("reloaded custom boss key = %v, want %v", next.currentBossKey(), wantCustom)
	}

	// Clear disables boss key and persists empty/unset state.
	tvClickScrolled(t, a, tt, "清除老板键")
	tt.Frame()
	if a.currentBossKey().key != 0 || len(registered) != 0 {
		t.Fatalf("after clear: key=%v reg=%v", a.currentBossKey(), registered)
	}
	reloadedDisabled := &app{}
	reloadedDisabled.loadSettings(file)
	if reloadedDisabled.currentBossKey().key != 0 {
		t.Fatalf("reloaded disabled boss key = %v, want zero", reloadedDisabled.currentBossKey())
	}

	// Function key without modifiers (F9) is allowed.
	tvClickScrolled(t, a, tt, "修改老板键")
	tt.Frame()
	tt.Key(0, ui.KeyF9)
	tt.Frame()
	if a.currentBossKey() != (keyCombo{0, ui.KeyF9}) || registered["F9"] == nil {
		t.Fatalf("after F9 bind: key=%v reg=%v", a.currentBossKey(), registered)
	}

	// Reset keys restores boss key back to unset.
	tvClickScrolled(t, a, tt, "恢复默认")
	tt.Frame()
	if a.currentBossKey().key != 0 || len(registered) != 0 {
		t.Fatalf("after reset: key=%v reg=%v", a.currentBossKey(), registered)
	}
}

func TestSplitDefaultKeyYieldsToCustomBinding(t *testing.T) {
	if d := resolveKeys(nil); d[actSplit].name != "T" {
		t.Fatalf("default actSplit = %q, want T", d[actSplit].name)
	}
	if b := resolveKeys(map[string]string{"like": "T"}); b[actLike].name != "T" || len(b[actSplit].combos) != 0 {
		t.Fatalf("T bound to 点赞 before 分屏 had it: 点赞 %q 分屏 %q", b[actLike].name, b[actSplit].name)
	}
}

func TestBossKeyAcceleratorsForAllKeyNames(t *testing.T) {
	for _, kn := range keyNames {
		k := keyCombo{ui.Ctrl | ui.Alt, kn.key}
		acc, ok := k.accelerator()
		if kn.key == ui.KeyBack || kn.key == ui.KeyForward {
			if ok {
				t.Fatalf("mouse button %s should not convert to a global boss-key accelerator: %q", kn.id, acc)
			}
			continue
		}
		if !ok || acc == "" {
			t.Fatalf("key %s failed accelerator conversion", kn.id)
		}
	}
}

func TestShortVideoShortcutsBlockedByModals(t *testing.T) {
	cases := []struct {
		name string
		open func(a *app)
	}{
		{"settings", func(a *app) { a.settingsOpen = true }},
		{"hub", func(a *app) { a.hubUI.open = true }},
		{"login", func(a *app) { a.loginOpen = true }},
		{"group", func(a *app) { a.group = groupPreview{open: true, data: &groupDetails{loading: true}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
			tt := newTester(a)
			tt.Frame()
			tc.open(a)
			tt.Frame()

			p := a.cur()
			a.lastNav = time.Time{}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if p.idx != 1-1 {
				t.Fatalf("%s open: Down stepped to idx %d, want 0", tc.name, p.idx)
			}

			a.lastNav = time.Time{}
			tt.Key(0, ui.KeyUp)
			tt.Frame()
			if p.idx != 0 {
				t.Fatalf("%s open: Up stepped to idx %d, want 0", tc.name, p.idx)
			}

			wasPaused := a.paused
			tt.Key(0, ui.KeySpace)
			tt.Frame()
			if a.paused != wasPaused {
				t.Fatalf("%s open: Space toggled paused %v -> %v", tc.name, wasPaused, a.paused)
			}
		})
	}
}

// #194: newly added defaults yield to a user's existing custom binding for the same key.
func TestNewDefaultsYieldToCustomKeys(t *testing.T) {
	t.Parallel()
	b := resolveKeys(map[string]string{"like": "M", "speedUp": "N"})
	if b[actLike].name != "M" || b[actSpeedUp].name != "N" {
		t.Fatalf("custom keys lost: like=%q speedUp=%q", b[actLike].name, b[actSpeedUp].name)
	}
	if b[actCycleMode].name != "未设置" || b[actHGNextDrama].name != "未设置" {
		t.Fatalf("new defaults did not yield: cycleMode=%q hgNextDrama=%q", b[actCycleMode].name, b[actHGNextDrama].name)
	}
}

// #331: a mouse's side button binds in 快捷键 as a key does, and then runs its
// bound action rather than navigating back; settings persist it across reload.
func TestMouseSideButtonBinds(t *testing.T) {
	a, tt, _ := newPlayingShortVideo(t)
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.pages = append(a.pages, stub("@作者", 1))
	a.pages[1].list = a.pages[0].list
	a.openSettings(settingsKeys)
	tt.Frame()
	tvClickScrolled(t, a, tt, "修改打开/关闭评论的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actComments).name != "鼠标侧键（后退）" {
		t.Fatalf("side button while recording: recording %v, 设置 open %v, 评论 %q", a.keyRec, a.settingsOpen, a.bound(actComments).name)
	}
	a.settingsOpen = false
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.sheet == nil || len(a.pages) != 2 {
		t.Fatalf("side button bound to 评论: comments open %v, %d pages; want open and not navigated back", a.sheet != nil, len(a.pages))
	}
	a.saveSettings()
	next := &app{}
	next.loadSettings(a.settingsFile)
	if next.bound(actComments).name != "鼠标侧键（后退）" {
		t.Fatalf("read back: %v", next.keyOverrides)
	}
}

func TestForwardDoesNotRestartFinishedOrUnloadedPlayer(t *testing.T) {
	t.Parallel()
	bp := &biliPlayer{paused: true}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, bili: &biliApp{player: bp, stack: []*biliPage{{kind: biliPagePlayer}}}})
	a.mode = modeBili
	tt := ui.NewTester(func(c *ui.Context) { a.playerKeys(c, false, false) }, 800, 450)
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !bp.paused || a.fwd.held {
		t.Fatal("tap before load changed playback")
	}
	vp := &fakeHGVideoPlayer{dur: time.Minute, pos: time.Minute}
	bp.pl.vp, bp.finished = vp, true
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !bp.paused || !bp.finished || vp.Playing() || vp.Position() != time.Minute {
		t.Fatalf("tap after completion: paused=%v finished=%v position=%v", bp.paused, bp.finished, vp.Position())
	}
}

func TestShortVideoPausedForward(t *testing.T) {
	t.Parallel()
	a, tt, s := newPlayingShortVideo(t)
	a.toggle()
	tt.KeyDown(ui.KeyRight)
	tt.Advance(boostHoldDelay)
	if a.paused || a.rate() != 2 || s.seeking {
		t.Fatalf("hold: paused=%v rate=%g seeking=%v", a.paused, a.rate(), s.seeking)
	}
	tt.KeyUp(ui.KeyRight)
	tt.Frame()
	if a.paused || a.rate() != 1.5 || s.seeking {
		t.Fatalf("release: paused=%v rate=%g seeking=%v", a.paused, a.rate(), s.seeking)
	}
	a.toggle()
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !a.paused || s.seekTarget != 0 || a.indicator.label != "快退" {
		t.Fatalf("←: paused=%v target=%v indicator=%v", a.paused, s.seekTarget, a.indicator.label)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.paused || s.seekTarget != 5*time.Second {
		t.Fatalf("tap: paused=%v target=%v", a.paused, s.seekTarget)
	}
}

// #391: Space single tap waits pictureDoubleClickDelay before toggling
// play/pause; double tap within pictureDoubleClickDelay likes without unliking,
// bursts a centered heart without ever pausing playback, and a third quick tap
// repeats the heart without pausing.
func TestSpaceDoubleTapLikesShortVideo(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v = dy.Video{ID: "v1", Author: "作者", Likes: 10}
	p.list[1].v = dy.Video{ID: "live1", Author: "主播", Live: &dy.Live{RoomID: "r1"}}
	ready(t, p.list[0])
	ready(t, p.list[1])

	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 8)})
	sent := make(chan bool, 4)
	a.setLiked = func(id string, on bool) error {
		if id != "v1" {
			t.Errorf("unexpected setLiked id %q", id)
		}
		sent <- on
		return nil
	}
	tt := newTester(a)
	tt.Frame()
	s := p.list[0]

	// 1. Single tap defers pause until pictureDoubleClickDelay elapses; a later
	// single tap resumes after the same delay without liking.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.paused {
		t.Fatal("single tap Space paused immediately instead of waiting for double tap")
	}
	tt.Advance(pictureDoubleClickDelay)
	if !a.paused || s.v.Liked || len(sent) != 0 {
		t.Fatalf("single tap pause: paused=%v liked=%v sent=%d", a.paused, s.v.Liked, len(sent))
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.paused {
		t.Fatal("single tap Space resumed immediately instead of waiting for double tap")
	}
	tt.Advance(pictureDoubleClickDelay)
	if a.paused || s.v.Liked || len(sent) != 0 {
		t.Fatalf("single tap resume: paused=%v liked=%v sent=%d", a.paused, s.v.Liked, len(sent))
	}

	// 2. Double tap while playing: likes v1, bursts centered heart, and never
	// pauses even briefly between tap 1 and tap 2.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.paused {
		t.Fatal("tap 1 of double-tap Space briefly paused playback")
	}
	tt.Advance(260 * time.Millisecond)
	if a.paused {
		t.Fatal("playback paused before tap 2 of relaxed double-tap Space")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	waitFor(t, a, tt, func() bool { return len(sent) > 0 && !s.liking })
	if a.paused || !s.v.Liked || s.v.Likes != 11 || len(sent) != 1 || !<-sent {
		t.Fatalf("double tap while playing: paused=%v liked=%v likes=%d sent=%d", a.paused, s.v.Liked, s.v.Likes, len(sent))
	}
	if len(a.likeHearts) == 0 {
		t.Fatalf("expected centered likeHeart, got none (bounds=%+v)", a.pictureBounds)
	}
	lastHeart := a.likeHearts[len(a.likeHearts)-1]
	if lastHeart.slot != s || a.pictureBounds.W <= 0 || lastHeart.x != a.pictureBounds.W/2 || lastHeart.y != a.pictureBounds.H/2 {
		t.Fatalf("centered likeHeart = %+v bounds = %+v", lastHeart, a.pictureBounds)
	}
	heartID := lastHeart.id

	// 3. Third quick tap keeps playing, does not unlike, and bursts another heart.
	tt.Advance(100 * time.Millisecond)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.paused || !s.v.Liked || s.v.Likes != 11 || len(sent) != 0 || len(a.likeHearts) == 0 || a.likeHearts[len(a.likeHearts)-1].id <= heartID {
		t.Fatalf("third quick tap: paused=%v liked=%v likes=%d sent=%d hearts=%+v", a.paused, s.v.Liked, s.v.Likes, len(sent), a.likeHearts)
	}
	tt.Advance(pictureLikeBurstWindow + pictureDoubleClickDelay)
	if a.paused {
		t.Fatal("pending Space toggle fired after double-tap burst")
	}

	// 4. Double tap on an already-liked video while paused keeps it paused (never
	// briefly resuming on tap 1) and does not unlike.
	tt.Key(0, ui.KeySpace) // single tap -> pause
	tt.Advance(pictureDoubleClickDelay)
	if !a.paused {
		t.Fatal("expected single tap to pause before paused double-tap check")
	}
	heartID = a.likeHeartSeq
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.paused {
		t.Fatal("tap 1 of double-tap Space briefly resumed paused video")
	}
	tt.Advance(80 * time.Millisecond)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Advance(pictureDoubleClickDelay + 20*time.Millisecond)
	if !a.paused || !s.v.Liked || s.v.Likes != 11 || len(sent) != 0 || a.likeHeartSeq <= heartID {
		t.Fatalf("double tap while paused: paused=%v liked=%v likes=%d sent=%d seq=%d->%d", a.paused, s.v.Liked, s.v.Likes, len(sent), heartID, a.likeHeartSeq)
	}

	// 5. Live room in short-video feed: Space toggles immediately with no like.
	a.play(p, 1)
	a.paused = false
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.paused || len(sent) != 0 {
		t.Fatalf("live room Space: paused=%v sent=%d", a.paused, len(sent))
	}
}

// #391: Holding Space produces auto-repeat events and must never trigger a
// false double-tap like; only two real press-release-press taps count.
func TestSpaceHoldRepeatDoesNotFalseDoubleTapLike(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 1)
	p.list[0].v = dy.Video{ID: "v1", Author: "作者", Likes: 5}
	ready(t, p.list[0])

	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 8)})
	var likedCalls atomic.Int32
	a.setLiked = func(string, bool) error {
		likedCalls.Add(1)
		return nil
	}
	tt := newTester(a)
	tt.Frame()
	s := p.list[0]

	// Hold Space down and emit multiple auto-repeat frames within pictureDoubleClickDelay.
	tt.KeyDown(ui.KeySpace)
	tt.Frame()
	for range 4 {
		tt.Advance(30 * time.Millisecond)
		tt.KeyRepeat(0, ui.KeySpace)
		tt.Frame()
	}
	if a.paused || s.v.Liked || likedCalls.Load() != 0 || len(a.likeHearts) != 0 {
		t.Fatalf("held Space within delay mutated state: paused=%v liked=%v calls=%d hearts=%+v", a.paused, s.v.Liked, likedCalls.Load(), a.likeHearts)
	}

	// Release Space and perform a genuine second press within pictureDoubleClickDelay -> likes without ever pausing.
	tt.KeyUp(ui.KeySpace)
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.KeyDown(ui.KeySpace)
	tt.Frame()
	tt.KeyUp(ui.KeySpace)
	tt.Frame()
	waitFor(t, a, tt, func() bool { return likedCalls.Load() == 1 && !s.liking })
	tt.Advance(pictureDoubleClickDelay + 20*time.Millisecond)
	if a.paused || !s.v.Liked || likedCalls.Load() != 1 || len(a.likeHearts) == 0 || a.likeHearts[len(a.likeHearts)-1].slot != s {
		t.Fatalf("real second tap after release failed: paused=%v liked=%v calls=%d hearts=%+v", a.paused, s.v.Liked, likedCalls.Load(), a.likeHearts)
	}

	// Holding Space past pictureDoubleClickDelay settles into a single pause, and
	// continued auto-repeat while still held does not unpause or spawn hearts.
	tt.Advance(pictureLikeBurstWindow + 20*time.Millisecond)
	heartID := a.likeHeartSeq
	tt.KeyDown(ui.KeySpace)
	tt.Frame()
	tt.Advance(pictureDoubleClickDelay)
	if !a.paused {
		t.Fatal("holding Space past pictureDoubleClickDelay did not pause")
	}
	for range 3 {
		tt.Advance(30 * time.Millisecond)
		tt.KeyRepeat(0, ui.KeySpace)
		tt.Frame()
	}
	if !a.paused || a.likeHeartSeq != heartID {
		t.Fatalf("auto-repeat after settled hold changed state: paused=%v seq=%d->%d", a.paused, heartID, a.likeHeartSeq)
	}
	tt.KeyUp(ui.KeySpace)
	tt.Frame()
}

// #391: Non-short-video modes keep instant Space play/pause with no delay.
func TestSpaceNonShortVideoInstantToggle(t *testing.T) {
	t.Parallel()
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID,
				Duration:  60 * time.Second,
				ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams:   []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}},
			}, nil
		},
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, 60*time.Second)
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hgOpenPlayer(hg.Series{ID: "ser-space", Title: "短剧测试", EpisodeCount: 1},
		[]hg.Episode{{ID: "ep-1", Index: 1, Duration: 60 * time.Second}}, 0)
	waitUntil(t, a, tt, "hg playing", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	if a.hg.player.paused {
		t.Fatal("expected Hongguo player to start playing")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.hg.player.paused {
		t.Fatal("Hongguo Space did not pause immediately")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.hg.player.paused || len(a.likeHearts) != 0 {
		t.Fatalf("Hongguo second Space: paused=%v likeHearts=%+v", a.hg.player.paused, a.likeHearts)
	}
}

func TestShortcutSeekStartBindings(t *testing.T) {
	t.Parallel()
	if got := english("回到开头 00:00"); hasHan(got) || !strings.Contains(got, "00:00") {
		t.Fatalf("English indicator = %q", got)
	}
	defaults := resolveKeys(nil)
	for id := range actCount {
		for _, k := range keyActions[id].keys {
			if owners := keyOwners(&defaults, id, actNone, k); len(owners) != 0 {
				t.Errorf("%s default %v also bound to %v", keyActions[id].id, k, owners)
			}
		}
	}
	if b := resolveKeys(map[string]string{"clear": "0"}); len(b[actSeekStart].combos) != 0 || b[actClear].name != "0" {
		t.Fatal("new default stole a custom 0 binding")
	}

	a, tt, s := newPlayingShortVideo(t)
	s.dec.done.Store(int64(42 * time.Second))
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if s.seeking || tt.HasText("回到开头") {
		t.Fatal("window zoom reset triggered seek")
	}
	tt.Key(0, ui.Key0)
	tt.Frame()
	if !s.seeking || s.seekTarget != 0 || !tt.HasText("回到开头") || !tt.HasText("00:00") {
		t.Fatalf("0: seeking=%v target=%v texts=%q", s.seeking, s.seekTarget, tt.Texts())
	}
	s.seeking = false
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.Key0)
	tt.Type("0")
	tt.Frame()
	if s.seeking || a.query != "0" {
		t.Fatalf("typing 0: seeking=%v query=%q", s.seeking, a.query)
	}
}

func TestShortcutSeekStartShortVideos(t *testing.T) {
	t.Parallel()
	a, _, s := newPlayingShortVideo(t)
	tt := ui.NewTester(func(c *ui.Context) { a.playerKeys(c, false, false) }, 800, 450)
	for _, tc := range []struct {
		video dy.Video
		want  bool
	}{
		{dy.Video{ID: "clip"}, true},
		{dy.Video{ID: localIDPrefix + "clip"}, true},
		{dy.Video{Live: &dy.Live{}}, false},
		{dy.Video{Album: &dy.PhotoAlbum{Photos: []dy.Photo{{}, {}}}}, false},
	} {
		a.mode, s.v, a.indicator = modeDouyin, tc.video, indicator{}
		s.seeking, s.seekTarget = false, 42*time.Second
		tt.Frame()
		tt.Key(0, ui.Key0)
		tt.Frame()
		if s.seeking != tc.want || (s.seekTarget == 0) != tc.want || (a.indicator.label == "回到开头") != tc.want {
			t.Errorf("id=%q: target=%v indicator=%+v", tc.video.ID, s.seekTarget, a.indicator)
		}
	}
}

func TestShortcutSeekStartPip(t *testing.T) {
	t.Parallel()
	a, _, s := newPlayingShortVideo(t)
	a.setPip(true)
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Frame()
	a.seek(s, 42*time.Second)
	pt.Key(0, ui.Key0)
	pt.Frame()
	if s.seekTarget != 0 || !pt.HasText("回到开头 00:00") {
		t.Fatalf("pip 0: target=%v texts=%q", s.seekTarget, pt.Texts())
	}
}

func TestShortcutSeekStartPlayers(t *testing.T) {
	t.Parallel()
	const mid = 42 * time.Second
	video := map[appMode]*fakeHGVideoPlayer{}
	player := func(mode appMode) players {
		video[mode] = &fakeHGVideoPlayer{dur: time.Minute, pos: mid}
		return players{vp: video[mode]}
	}
	audio := &fakeNeteaseAudio{dur: time.Minute}
	audio.Seek(mid)
	a := withRoots(&app{
		pages:   []*page{stub("推荐", 1)},
		hg:      &hgApp{player: &hgPlayer{pl: player(modeHongguo)}, stack: []*hgPage{{kind: hgPagePlayer}}},
		bili:    &biliApp{player: &biliPlayer{pl: player(modeBili)}, stack: []*biliPage{{kind: biliPagePlayer}}},
		netease: &neteaseApp{player: &neteasePlayer{current: &netease.Song{ID: 1, Name: "测试歌曲"}, audio: audio}},
	})
	tt := ui.NewTester(func(c *ui.Context) { a.playerKeys(c, false, false) }, 800, 450)
	for _, mode := range []appMode{modeHongguo, modeBili, modeNetease} {
		a.mode, a.indicator = mode, indicator{}
		tt.Frame()
		tt.Key(0, ui.Key0)
		tt.Frame()
		pos := audio.Position()
		if mode != modeNetease {
			pos = video[mode].Position()
		}
		if pos != 0 || a.indicator.label != "回到开头" || a.indicator.value != "00:00" {
			t.Errorf("mode %v: pos=%v indicator=%+v", mode, pos, a.indicator)
		}
	}

	a.mode = modeBili
	vp := video[modeBili]
	a.bindKey(actSeekStart, keyCombo{0, ui.KeyHome})
	vp.setPos(mid)
	tt.Frame()
	tt.Key(0, ui.Key0)
	tt.KeyRepeat(0, ui.KeyHome)
	tt.Frame()
	if vp.Position() != mid {
		t.Fatal("old binding or auto-repeat triggered seek")
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if vp.Position() != 0 {
		t.Fatal("Home did not seek after rebinding")
	}

	a.keys = defaultBindings
	a.bili.top().kind = biliPageLive
	a.mode, a.indicator = modeBili, indicator{}
	video[modeBili].setPos(mid)
	tt.Frame()
	tt.Key(0, ui.Key0)
	tt.Frame()
	if a.indicator.label != "" || video[modeBili].Position() != mid {
		t.Errorf("bili live: unexpected seek or indicator %+v", a.indicator)
	}
}

// The key for 1x goes back to the speed before it, each mode and window its own (#247).
func TestSpeedToggleRemembersLatestChoicePerModeAndWindow(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTesterSized(a, 400, 300)
	tt.Frame()
	a.setSpeed(modeDouyin, 1.75)
	toggle := func(want float64) {
		t.Helper()
		tt.Key(0, ui.KeyBackslash)
		tt.Frame()
		if a.playSpeed() != want {
			t.Fatalf("speed key: got %gx, want %gx", a.playSpeed(), want)
		}
	}
	toggle(1)
	toggle(1.75)
	a.setSpeed(modeDouyin, 1)
	a.mode = modeBili
	a.setSpeed(modeBili, 0.75)
	a.resetSpeed()
	a.mode = modeDouyin
	toggle(1.75)
	bw := &biliWindow{app: a, speed: 2}
	bw.resetSpeed()
	a.mode = modeBili
	a.resetSpeed()
	bw.resetSpeed()
	if a.playSpeed() != 0.75 || bw.speed != 2 {
		t.Fatalf("main Bili %gx, child window %gx", a.playSpeed(), bw.speed)
	}
}
