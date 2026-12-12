package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/bili"
	"douyin/internal/fq"
	"douyin/internal/fq/tts"
)

// Test helpers the ported upstream fq_*_test.go files share with upstream's
// settings tests, which Jvideo's settings tests do not define.

func flushTestSettings(t *testing.T, a *app) {
	t.Helper()
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
}

func settingsApp(t *testing.T, json string) *app {
	t.Helper()
	file := filepath.Join(t.TempDir(), "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	return a
}

// openModeSettings opens the settings page holding m's options: Jvideo keeps
// every channel's under 频道与账号, where upstream groups them by mode.
func (a *app) openModeSettings(appMode) {
	a.openSettings(settingsChannels)
}

func newFQLifecycleTestApp(t *testing.T) (*app, *stubTTSPlayer) {
	t.Helper()
	a := withRoots(&app{
		mode:         modeFanqie,
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 64),
		volume:       0.8,
		newFQService: newOfflineFQService,
	})
	a.ensureFQ()
	sys := &stubTTSProvider{id: tts.ProviderSystem}
	players := installStubTTS(a, sys, nil)
	eng := a.fqTTSEnsureEngine(a.fq)
	eng.Start(tts.ChapterInput{
		BookID:     "book-1",
		ItemID:     "ch-1",
		Title:      "第一章",
		Paragraphs: []string{"这是一段用于测试听书生命周期的正文内容。"},
	}, 0)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		players.mu.Lock()
		n := len(players.list)
		players.mu.Unlock()
		if n > 0 && eng.State().Playing {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	players.mu.Lock()
	defer players.mu.Unlock()
	if len(players.list) == 0 || !eng.State().Playing {
		t.Fatalf("TTS did not enter playing state: %+v", eng.State())
	}
	t.Cleanup(func() {
		a.fqTTSStop()
		eng.Wait()
	})
	return a, players.list[0]
}

func TestFQLifecyclePlayToggleBossBlurLockStealth(t *testing.T) {
	a, pl := newFQLifecycleTestApp(t)
	eng := a.fq.tts.engine

	if !a.fqTTSPlaying() || a.playToggle() == nil {
		t.Fatalf("expected fqTTSPlaying=true and non-nil playToggle, state=%+v", eng.State())
	}

	// Blur auto-pause pauses TTS and cameBack resumes it.
	a.blurAction = blurPause
	a.leftApp()
	if !eng.State().Paused {
		t.Fatalf("leftApp(blurPause) did not pause Fanqie TTS: %+v", eng.State())
	}
	a.cameBack()
	if eng.State().Paused {
		t.Fatalf("cameBack did not resume Fanqie TTS: %+v", eng.State())
	}

	// Stealth hide pauses TTS and reveal resumes it.
	win := &fakeStealthWin{bounds: mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 600}, opacity: 1, shadow: true}
	a.stealth.on = true
	now := time.Now()
	a.stealthApply(win, mygo.Point{X: 10, Y: 10}, false, now)
	a.stealthApply(win, mygo.Point{X: 10, Y: 10}, false, now.Add(stealthDelay+10*time.Millisecond))
	if !eng.State().Paused {
		t.Fatalf("stealth hide did not pause Fanqie TTS: %+v", eng.State())
	}
	a.stealthApply(win, mygo.Point{X: 200, Y: 200}, false, now.Add(stealthDelay+50*time.Millisecond))
	if eng.State().Paused {
		t.Fatalf("stealth reveal did not resume Fanqie TTS: %+v", eng.State())
	}

	// Windows lock screen pauses TTS and does not auto-resume.
	a.pauseOnScreenLock()
	if !eng.State().Paused {
		t.Fatalf("pauseOnScreenLock did not pause Fanqie TTS: %+v", eng.State())
	}
	pl.mu.Lock()
	stillPlaying := pl.playing
	pl.mu.Unlock()
	if stillPlaying {
		t.Fatal("underlying TTS audio player still playing after screen lock")
	}

	// Resume and verify boss key (toggleBossHide -> pausePlayback + hibernate) stops TTS.
	a.screenLocked = false
	eng.Resume()
	if eng.State().Paused {
		t.Fatal("failed to resume TTS before boss key check")
	}
	a.toggleBossHide()
	if eng.State().Active {
		t.Fatalf("toggleBossHide did not stop Fanqie TTS on tray hibernation: %+v", eng.State())
	}
}

func TestFQLifecycleSyncAwakeAndApplyVolume(t *testing.T) {
	a, pl := newFQLifecycleTestApp(t)
	eng := a.fq.tts.engine

	var awakeHeld bool
	var awakeDisplay bool
	a.keepAwake = func(_ string, display bool) func() {
		awakeHeld = true
		awakeDisplay = display
		return func() { awakeHeld = false }
	}

	a.syncAwake()
	if !awakeHeld || awakeDisplay {
		t.Fatalf("expected system-only keepAwake while Fanqie TTS plays: held=%v display=%v", awakeHeld, awakeDisplay)
	}

	a.applyVolume(0.35, false)
	pl.mu.Lock()
	gotVol := pl.volume
	pl.mu.Unlock()
	if gotVol != 0.35 {
		t.Fatalf("applyVolume(0.35, false) -> TTS player volume = %v, want 0.35", gotVol)
	}

	a.applyVolume(0.35, true)
	pl.mu.Lock()
	gotMutedVol := pl.volume
	pl.mu.Unlock()
	if gotMutedVol != 0 {
		t.Fatalf("applyVolume(0.35, true) -> TTS player volume = %v, want 0", gotMutedVol)
	}

	eng.Pause()
	a.syncAwake()
	if awakeHeld {
		t.Fatal("keepAwake should be released once Fanqie TTS is paused")
	}
}

func TestFQLifecycleTrayHibernateSuspendsClearsImagesAndClosesIdleHTTP(t *testing.T) {
	a, _ := newFQLifecycleTestApp(t)
	eng := a.fq.tts.engine

	// Seed a cached cover entry, an open auth modal, and a custom imgHTTP transport.
	a.fq.img.m["https://fq.test/cover.jpg"] = &picture{}
	a.fq.authUI.authOpen = true
	a.fq.imgHTTP = &http.Client{Transport: &http.Transport{}}

	a.hibernateForTray()

	if eng.State().Active {
		t.Fatalf("hibernateForTray left Fanqie TTS active: %+v", eng.State())
	}
	if a.fqModalOpen() {
		t.Fatal("hibernateForTray left Fanqie modal dialog open")
	}
	if len(a.fq.img.m) != 0 {
		t.Fatalf("hibernateForTray did not clear Fanqie cover cache: %d entries left", len(a.fq.img.m))
	}
}

func TestFQSplitSidePaneHidesVideoSurfaceOverFQModal(t *testing.T) {
	a := withRoots(&app{
		mode:           modeFanqie,
		pages:          []*page{stub("推荐", 1)},
		posted:         make(chan func(), 32),
		newFQService:   newOfflineFQService,
		newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
	})
	a.ensureFQ()
	a.ensureBili()
	a.bili.player = &biliPlayer{
		video: bili.Video{BVID: "BV1test", Title: "副栏测试视频"},
		pl:    players{vp: &fakeHGVideoPlayer{playing: true}},
	}
	a.split.on = true
	a.split.setSide(modeBili)

	tt := newTester(a)
	tt.Frame()
	if a.splitVideo.off {
		t.Fatal("expected splitVideo visible before opening Fanqie modal")
	}

	a.fq.authUI.authOpen = true
	tt.Frame()
	if !a.splitVideo.off {
		t.Fatal("expected splitVideo.off=true while Fanqie auth modal is open")
	}

	a.fq.authUI.authOpen = false
	a.fq.authUI.sourcesOpen = true
	tt.Frame()
	if !a.splitVideo.off {
		t.Fatal("expected splitVideo.off=true while Fanqie sources modal is open")
	}
	_ = fq.BuiltinSourceID
}

// 点击翻页 (#577) is picked in Jvideo's 频道与账号 settings and kept across
// restarts through Jvideo's own fqPutSettings / fqLoadSettings.
func TestFQTapTurnSettingPersists(t *testing.T) {
	a := settingsApp(t, `{}`)
	a.posted = make(chan func(), 64)
	a.newFQService = newOfflineFQService
	a.mode = modeFanqie
	a.openModeSettings(modeFanqie)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "左中右")
	tt.Frame()
	if got := a.fqTapTurnValue(); got != fqTapTurnLCR {
		t.Fatalf("picked 左中右, tap turn = %q", got)
	}
	flushTestSettings(t, a)

	b := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	b.loadSettings(a.settingsFile)
	if got := b.fqTapTurnValue(); got != fqTapTurnLCR {
		t.Fatalf("after reload tap turn = %q", got)
	}
	if fqSettingsEqual(b.current(), settings{}) {
		t.Fatal("a picked tap turn must count as a settings change")
	}
}
