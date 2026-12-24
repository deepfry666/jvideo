package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/media"
)

func TestSplitArgsAndBuildExternalPlayerArgs(t *testing.T) {
	t.Parallel()
	got := splitArgs(`--vo=gpu-next --glsl-shaders="a b.glsl" --vf=scale`)
	want := []string{"--vo=gpu-next", "--glsl-shaders=a b.glsl", "--vf=scale"}
	if !slices.Equal(got, want) {
		t.Fatalf("splitArgs = %#v, want %#v", got, want)
	}

	mpv := externalPlayer{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv", Args: []string{"--start=65", "--audio-file=http://127.0.0.1:9999/a"}}
	bin, args, err := buildExternalPlayerArgs(mpv, "http://127.0.0.1:9999/v", "我的短剧 第 1 集", nil)
	if err != nil || bin != "/usr/bin/mpv" || !slices.Contains(args, "--force-media-title=我的短剧 第 1 集") || !slices.Contains(args, "--start=65") || args[len(args)-1] != "http://127.0.0.1:9999/v" {
		t.Fatalf("mpv = (%q, %#v, %v)", bin, args, err)
	}

	pot := externalPlayer{ID: "potplayer", Name: "PotPlayer", Path: `C:\PotPlayer.exe`, Args: []string{"/seek=00:01:05"}}
	_, potArgs, err := buildExternalPlayerArgs(pot, "http://127.0.0.1:9999/v", "标题", nil)
	if err != nil || !slices.Equal(potArgs, []string{"http://127.0.0.1:9999/v", "/seek=00:01:05"}) {
		t.Fatalf("potplayer = (%#v, %v)", potArgs, err)
	}

	vlc := externalPlayer{ID: "vlc", Name: "VLC", Path: "/usr/bin/vlc", Args: []string{"--start-time=65"}}
	_, vlcArgs, err := buildExternalPlayerArgs(vlc, "http://127.0.0.1:9999/v", "标题", nil)
	if err != nil || !slices.Contains(vlcArgs, "--meta-title=标题") || !slices.Contains(vlcArgs, "--start-time=65") {
		t.Fatalf("vlc = (%#v, %v)", vlcArgs, err)
	}
}

// #185: 红果's 外部播放 opens the episode in mpv at the current position with
// configured launch args (including the preset from 设置 → 通用), pauses the
// built-in player, and serves decrypted bytes over localhost.
func TestHGHandoffOpensTheEpisodeInMpv(t *testing.T) {
	const payload = "fake-mp4-bytes-for-mpv"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, payload)
	}))
	defer srv.Close()

	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID,
				Duration:  180 * time.Second,
				ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams:   []hg.Stream{{Definition: "1080p", Codec: "h264", URL: srv.URL + "/ep1.mp4", Height: 1080}},
			}, nil
		},
	}

	var mu sync.Mutex
	var launched externalPlayer
	var launchedURL, launchedTitle string

	a, tt, _, _ := newHGPlayerTestEnv(t, svc, 180*time.Second)
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.ext.players = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/fake/mpv"}}
	a.ext.scanned = true
	a.launchExternalPlayer = func(p externalPlayer, url, title string, _ map[string]string) error {
		mu.Lock()
		launched, launchedURL, launchedTitle = p, url, title
		launched.Args = slices.Clone(p.Args)
		mu.Unlock()
		return nil
	}
	defer func() {
		if a.ext.release != nil {
			a.ext.release()
		}
	}()

	a.switchMode(modeHongguo)
	tt.Frame()
	a.hgOpenPlayer(hg.Series{ID: "ser-ext", Title: "超分短剧"}, []hg.Episode{{ID: "ep-1", Index: 1, Duration: 180 * time.Second}}, 0)
	waitUntil(t, a, tt, "hg episode playing", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	hp := a.hg.player
	hp.pl.vp.(*fakeHGVideoPlayer).setPos(65 * time.Second)

	// Configure preset via 设置 → 通用 → 外部播放器高级选项（4K 超分 / 插帧）.
	a.openSettings(settingsGeneral)
	tt.Frame()
	if !tt.HasText("外部播放器") {
		t.Fatalf("设置 → 通用 missing 外部播放器: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "外部播放器高级选项（4K 超分 / 插帧）")
	tt.Frame()
	preset := extPresets(runtime.GOOS)[0]
	tvClickScrolled(t, a, tt, "填入")
	tt.Frame()
	if strings.TrimSpace(a.ext.args) != preset.args {
		t.Fatalf("ext.args = %q, want %q", a.ext.args, preset.args)
	}
	a.saveSettings()
	reloaded := &app{}
	reloaded.loadSettings(a.settingsFile)
	if reloaded.ext.args != preset.args {
		t.Fatalf("reloaded ext.args = %q, want %q", reloaded.ext.args, preset.args)
	}

	a.settingsOpen = false
	tt.Frame()

	// Click 外部播放 in the Hongguo player bar.
	if err := tt.Click("用 mpv 打开"); err != nil {
		t.Fatalf("click ext button: %v; texts=%q", err, tt.Texts())
	}
	waitUntil(t, a, tt, "mpv launched", func() bool {
		mu.Lock()
		done := launchedURL != ""
		mu.Unlock()
		return done && !a.ext.handing
	})

	mu.Lock()
	gotPlayer, gotURL, gotTitle := launched, launchedURL, launchedTitle
	mu.Unlock()
	if gotPlayer.ID != "mpv" || gotTitle != "超分短剧 第1集" {
		t.Fatalf("launched player=%+v title=%q", gotPlayer, gotTitle)
	}
	if !slices.Contains(gotPlayer.Args, "--start=65") {
		t.Fatalf("expected --start=65 in %v", gotPlayer.Args)
	}
	for _, wantArg := range splitArgs(preset.args) {
		if !slices.Contains(gotPlayer.Args, wantArg) {
			t.Fatalf("expected preset arg %q in %v", wantArg, gotPlayer.Args)
		}
	}
	if !hp.paused {
		t.Fatal("built-in Hongguo player was not paused on external handoff")
	}
	resp, err := http.Get(gotURL)
	if err != nil {
		t.Fatalf("GET exposed stream %s: %v", gotURL, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != payload {
		t.Fatalf("proxy body = %q, want %q", string(body), payload)
	}
}

// #201: B 站's 外部播放 hands DASH video+audio separately to mpv (--audio-file=)
// and via ExposeProxy to players like VLC that take a single stream.
func TestBiliHandoffHandsTheDASHTracksFromWhereItPlays(t *testing.T) {
	var mu sync.Mutex
	var launched []struct {
		id    string
		url   string
		title string
		args  []string
	}
	var exposedOpts []media.StreamOptions

	svc := &stubBiliService{
		playURLFn: func(_ context.Context, _ string, _ int64, _ int) (bili.Playback, error) {
			return bili.Playback{
				BVID:     "BV1ext000001",
				CID:      101,
				Quality:  80,
				Duration: 300 * time.Second,
				DASH: &bili.DASHStream{
					Video: bili.DASHMedia{ID: 80, URLs: []string{"https://cdn.example/v.m4s"}, Codecs: "avc1"},
					Audio: &bili.DASHMedia{ID: 30280, URLs: []string{"https://cdn.example/a.m4s"}, Codecs: "mp4a"},
				},
			}, nil
		},
	}
	a, tt := newBiliPlayingApp(t, svc)
	a.ext.players = []externalPlayer{
		{ID: "mpv", Name: "mpv", Path: "/fake/mpv"},
		{ID: "vlc", Name: "VLC", Path: "/fake/vlc"},
	}
	a.ext.scanned = true
	a.exposeStream = func(_ context.Context, u string, opts media.StreamOptions, _ bool) (string, func(), error) {
		mu.Lock()
		exposedOpts = append(exposedOpts, opts)
		mu.Unlock()
		return "http://127.0.0.1:43210/stream?u=" + u, func() {}, nil
	}
	a.launchExternalPlayer = func(p externalPlayer, url, title string, _ map[string]string) error {
		mu.Lock()
		launched = append(launched, struct {
			id    string
			url   string
			title string
			args  []string
		}{p.ID, url, title, slices.Clone(p.Args)})
		mu.Unlock()
		return nil
	}
	defer func() {
		if a.ext.release != nil {
			a.ext.release()
		}
	}()

	waitUntil(t, a, tt, "bili player ready", func() bool {
		return a.bili != nil && a.bili.player != nil && a.bili.player.pl.vp != nil
	})
	bp := a.bili.player
	bp.pl.vp.(*fakeHGVideoPlayer).setPos(42 * time.Second)
	tt.Frame()

	// mpv gets DASH tracks via ExposeProxy and --start=42.
	a.ext.id = "mpv"
	a.biliHandoff()
	waitUntil(t, a, tt, "mpv bili handoff", func() bool {
		mu.Lock()
		done := len(launched) == 1
		mu.Unlock()
		return done && !a.ext.handing
	})
	mu.Lock()
	mpvCall := launched[0]
	mpvExposed := exposedOpts[0]
	mu.Unlock()
	if !slices.Contains(mpvCall.args, "--start=42") {
		t.Fatalf("mpv missing --start=42: %v", mpvCall.args)
	}
	if mpvExposed.DASH == nil || mpvExposed.DASH.Audio == nil || mpvExposed.DASH.Video.URLs[0] != "https://cdn.example/v.m4s" {
		t.Fatalf("mpv expected DASH ExposeProxy opts, got %+v", mpvExposed)
	}

	// VLC gets a single muxed ExposeProxy URL with opts.DASH set and --start-time=42.
	a.ext.id = "vlc"
	a.biliHandoff()
	waitUntil(t, a, tt, "vlc bili handoff", func() bool {
		mu.Lock()
		done := len(launched) == 2
		mu.Unlock()
		return done && !a.ext.handing
	})
	mu.Lock()
	vlcCall := launched[1]
	lastExposed := exposedOpts[len(exposedOpts)-1]
	mu.Unlock()
	if !slices.Contains(vlcCall.args, "--start-time=42") {
		t.Fatalf("vlc missing --start-time=42: %v", vlcCall.args)
	}
	if lastExposed.DASH == nil || lastExposed.DASH.Audio == nil {
		t.Fatalf("vlc expected muxed DASH ExposeProxy opts, got %+v", lastExposed)
	}
}

// sdrOnlyBili simulates B 站 on Windows where built-in playback is SDR-only
// and HDRPlayURL upgrades 大会员 自动/4K external handoff to 真彩 HDR (#334).
type sdrOnlyBili struct {
	*stubBiliService
	mu       sync.Mutex
	hdrFn    func(ctx context.Context) (bili.Playback, error)
	hdrCalls []string
}

func (s *sdrOnlyBili) SDROnly() bool { return true }

func (s *sdrOnlyBili) HDRPlayURL(ctx context.Context, bvid string, epID, cid int64) (bili.Playback, error) {
	s.mu.Lock()
	s.hdrCalls = append(s.hdrCalls, fmt.Sprintf("%s/%d/%d", bvid, epID, cid))
	s.mu.Unlock()
	return s.hdrFn(ctx)
}

// #334: where built-in playback is SDR-only, 外部播放 upgrades 大会员 on 自动/4K
// to 真彩 HDR and falls back cleanly when HDRPlayURL returns an error or when
// the user explicitly chose a lower quality (e.g. 720P).
func TestBiliHandoffUpgradesToHDRWhereBuiltInIsSDROnly(t *testing.T) {
	base := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{Name: "大会员", VIPType: 2},
		playURLFn: func(_ context.Context, _ string, _ int64, _ int) (bili.Playback, error) {
			return bili.Playback{
				BVID:     "BV1hdr000001",
				CID:      202,
				Quality:  120,
				Duration: 200 * time.Second,
				DASH: &bili.DASHStream{
					Video: bili.DASHMedia{ID: 120, URLs: []string{"https://cdn.example/4k-sdr.m4s"}, Codecs: "hev1"},
					Audio: &bili.DASHMedia{ID: 30280, URLs: []string{"https://cdn.example/audio.m4s"}, Codecs: "mp4a"},
				},
			}, nil
		},
	}
	hdrSvc := &sdrOnlyBili{
		stubBiliService: base,
		hdrFn: func(context.Context) (bili.Playback, error) {
			return bili.Playback{
				BVID:     "BV1hdr000001",
				CID:      202,
				Quality:  125,
				Duration: 200 * time.Second,
				DASH: &bili.DASHStream{
					Video: bili.DASHMedia{ID: 125, URLs: []string{"https://cdn.example/4k-hdr.m4s"}, Codecs: "hev1.2.4.L153"},
					Audio: &bili.DASHMedia{ID: 30280, URLs: []string{"https://cdn.example/audio.m4s"}, Codecs: "mp4a"},
				},
			}, nil
		},
	}

	var mu sync.Mutex
	var gotURLs []string
	a, tt := newBiliPlayingApp(t, base)
	a.bili.svc = hdrSvc
	a.ext.players = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/fake/mpv"}}
	a.ext.scanned = true
	a.exposeStream = func(_ context.Context, u string, _ media.StreamOptions, _ bool) (string, func(), error) {
		return "http://127.0.0.1:43211/" + filepath.Base(u), func() {}, nil
	}
	a.launchExternalPlayer = func(_ externalPlayer, url, _ string, _ map[string]string) error {
		mu.Lock()
		gotURLs = append(gotURLs, url)
		mu.Unlock()
		return nil
	}
	defer func() {
		if a.ext.release != nil {
			a.ext.release()
		}
	}()

	// 1. VIP on auto (wantQN == 0) upgrades to HDR.
	waitUntil(t, a, tt, "bili player ready", func() bool {
		return a.bili != nil && a.bili.player != nil && a.bili.player.pl.vp != nil
	})
	a.biliHandoff()
	waitUntil(t, a, tt, "hdr handoff", func() bool {
		mu.Lock()
		done := len(gotURLs) == 1
		mu.Unlock()
		return done && !a.ext.handing
	})
	mu.Lock()
	first := gotURLs[0]
	mu.Unlock()
	if !strings.HasSuffix(first, "/4k-hdr.m4s") {
		t.Fatalf("expected HDR stream, got %q", first)
	}

	// 2. When HDRPlayURL returns an error (e.g. ErrNoHDR), falls back to 4K SDR.
	hdrSvc.hdrFn = func(context.Context) (bili.Playback, error) {
		return bili.Playback{}, errors.New("no hdr")
	}
	a.biliHandoff()
	waitUntil(t, a, tt, "sdr fallback handoff", func() bool {
		mu.Lock()
		done := len(gotURLs) == 2
		mu.Unlock()
		return done && !a.ext.handing
	})
	mu.Lock()
	second := gotURLs[1]
	mu.Unlock()
	if !strings.HasSuffix(second, "/4k-sdr.m4s") {
		t.Fatalf("expected SDR fallback stream, got %q", second)
	}

	// 3. Explicit lower quality (720P = 64) skips HDRPlayURL altogether.
	callsBefore := len(hdrSvc.hdrCalls)
	a.bili.player.wantQN = 64
	a.biliHandoff()
	waitUntil(t, a, tt, "720p handoff", func() bool {
		mu.Lock()
		done := len(gotURLs) == 3
		mu.Unlock()
		return done && !a.ext.handing
	})
	if len(hdrSvc.hdrCalls) != callsBefore {
		t.Fatalf("720P should not query HDRPlayURL: calls=%v", hdrSvc.hdrCalls)
	}
}

// #201: B 站 live external handoff passes the live stream without a --start seek.
func TestBiliLiveHandoffJoinsAtTheHead(t *testing.T) {
	var mu sync.Mutex
	var gotURL, gotTitle string
	var gotArgs []string

	room := bili.LiveRoom{RoomID: 777, UID: 88, UName: "主播", Title: "直播间测试", AreaName: "科技", LiveStatus: 1}
	svc := &stubBiliService{
		liveRoomInfoFn: func(context.Context, int64) (bili.LiveRoom, error) {
			return room, nil
		},
		livePlayURLFn: func(context.Context, int64, int) (bili.LivePlayback, error) {
			return bili.LivePlayback{
				RoomID:       777,
				LiveStatus:   1,
				URLs:         []string{"https://live.example/777.flv"},
				Quality:      10000,
				QualityLabel: "原画",
			}, nil
		},
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.ext.players = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/fake/mpv"}}
	a.ext.scanned = true
	a.exposeStream = func(_ context.Context, u string, _ media.StreamOptions, _ bool) (string, func(), error) {
		return "http://127.0.0.1:43212/live", func() {}, nil
	}
	a.launchExternalPlayer = func(p externalPlayer, url, title string, _ map[string]string) error {
		mu.Lock()
		gotURL, gotTitle, gotArgs = url, title, slices.Clone(p.Args)
		mu.Unlock()
		return nil
	}
	defer func() {
		if a.ext.release != nil {
			a.ext.release()
		}
	}()

	a.switchMode(modeBili)
	tt.Frame()
	a.biliOpenLive(room)
	waitUntil(t, a, tt, "bili live ready", func() bool {
		return a.bili != nil && a.bili.live != nil && len(a.bili.live.pb.URLs) > 0 && a.bili.live.pl.vp != nil
	})

	a.biliLiveHandoff()
	waitUntil(t, a, tt, "live mpv launched", func() bool {
		mu.Lock()
		done := gotURL != ""
		mu.Unlock()
		return done && !a.ext.handing
	})
	mu.Lock()
	defer mu.Unlock()
	if gotTitle != "直播间测试 - 主播" {
		t.Fatalf("live title = %q, want 直播间测试 - 主播", gotTitle)
	}
	for _, arg := range gotArgs {
		if strings.HasPrefix(arg, "--start=") {
			t.Fatalf("live handoff should not pass --start: %v", gotArgs)
		}
	}
	if !a.bili.live.paused {
		t.Fatal("built-in Bili live player was not paused on external handoff")
	}
}

// #546: composable TV picture enhancement flags (super resolution, picture
// enhancement, 60/90/120fps and SVP 4 interpolation) merge cleanly without
// conflicting flags, respect OS capabilities, and only attach to mpv.
func TestComposeExtEnhanceArgs(t *testing.T) {
	t.Parallel()
	if got := composeExtEnhanceArgs("windows", extEnhance{}); len(got) != 0 {
		t.Fatalf("zero enhance = %q, want empty", got)
	}
	if got := composeExtEnhanceArgs("darwin", extEnhance{Upscale: "bogus", Picture: "bad", Interp: "240"}); len(got) != 0 {
		t.Fatalf("invalid enhance = %q, want empty", got)
	}

	for _, fps := range []string{"60", "90", "120"} {
		got := composeExtEnhanceArgs("darwin", extEnhance{Upscale: "hq", Picture: "vivid", Interp: fps})
		want := []string{
			"--vo=gpu-next",
			"--scale=ewa_lanczossharp", "--cscale=ewa_lanczossharp", "--dscale=mitchell",
			"--sharpen=0.25", "--contrast=4", "--saturation=8", "--deband=yes",
			"--video-sync=display-resample", "--interpolation", "--tscale=oversample", "--display-fps-override=" + fps,
		}
		if !slices.Equal(got, want) {
			t.Fatalf("darwin hq+vivid+%sfps:\ngot  %q\nwant %q", fps, got, want)
		}
	}

	winMerged := composeExtEnhanceArgs("windows", extEnhance{Upscale: "rtx", Picture: "rtx_hdr", Interp: "120"})
	wantWinMerged := []string{
		"--vo=gpu-next",
		"--hwdec=d3d11va", "--gpu-api=d3d11",
		"--vf=d3d11vpp=scale=2:scaling-mode=nvidia:nvidia-true-hdr",
		"--video-sync=display-resample", "--interpolation", "--tscale=oversample", "--display-fps-override=120",
	}
	if !slices.Equal(winMerged, wantWinMerged) {
		t.Fatalf("windows rtx+rtx_hdr+120:\ngot  %q\nwant %q", winMerged, wantWinMerged)
	}

	winSVP := composeExtEnhanceArgs("windows", extEnhance{Upscale: "rtx", Interp: "svp"})
	if !slices.Contains(winSVP, "--hwdec=d3d11va-copy") || slices.Contains(winSVP, "--hwdec=auto-copy") || !slices.Contains(winSVP, "--input-ipc-server=mpvpipe") {
		t.Fatalf("windows rtx+svp should use d3d11va-copy and mpvpipe, got %q", winSVP)
	}

	macRTX := composeExtEnhanceArgs("darwin", extEnhance{Upscale: "rtx", Picture: "rtx_hdr", Interp: "svp"})
	for _, flag := range macRTX {
		if strings.Contains(flag, "d3d11") {
			t.Fatalf("macOS must omit d3d11 flags: %q", macRTX)
		}
	}
	if !slices.Contains(macRTX, "--input-ipc-server=/tmp/mpvsocket") {
		t.Fatalf("macOS svp missing /tmp/mpvsocket: %q", macRTX)
	}

	// Non-mpv players keep only manual args, never mpv-specific enhancement flags.
	a := &app{}
	a.ext.players, a.ext.scanned = []externalPlayer{
		{ID: "vlc", Name: "VLC", Path: "/usr/bin/vlc"},
		{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"},
	}, true
	a.ext.id = "vlc"
	a.ext.args = "--fullscreen"
	a.ext.enhance = extEnhance{Upscale: "hq", Picture: "cinema", Interp: "90"}
	p, ok := a.extPlayer()
	if !ok || !slices.Equal(p.Args, []string{"--fullscreen"}) {
		t.Fatalf("vlc player args = %q (ok=%v), want [--fullscreen]", p.Args, ok)
	}
	a.ext.id = "mpv"
	p, ok = a.extPlayer()
	if !ok || !slices.Contains(p.Args, "--display-fps-override=90") || p.Args[len(p.Args)-1] != "--fullscreen" {
		t.Fatalf("mpv player args = %q (ok=%v), want enhance args before --fullscreen", p.Args, ok)
	}
}

// #546: TV enhancement choices in Settings persist to settings.json and
// compose into mpv launch arguments without breaking manual 启动参数.
func TestExtEnhanceSettingsPersistenceAndMpvArgs(t *testing.T) {
	t.Parallel()
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.loadSettings(cfgPath)
	a.ext.players, a.ext.scanned = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"}}, true
	tt := newTester(a)

	// Jvideo keeps 外部播放器 under 设置 → 通用.
	a.openSettings(settingsGeneral)
	tt.Frame()
	tvClickScrolled(t, a, tt, "外部播放器高级选项（4K 超分 / 插帧）")
	tt.Frame()
	for _, label := range []string{"画质超分", "清晰增强", "120 帧"} {
		tvClickScrolled(t, a, tt, label)
		tt.Frame()
	}
	want := extEnhance{Upscale: "hq", Picture: "vivid", Interp: "120"}
	if a.ext.enhance != want {
		t.Fatalf("a.ext.enhance = %+v, want %+v", a.ext.enhance, want)
	}
	if a.saved.ExtEnhance != want {
		t.Fatalf("saved.ExtEnhance = %+v, want %+v", a.saved.ExtEnhance, want)
	}
	flushTestSettings(t, a)

	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	reloaded.loadSettings(cfgPath)
	if reloaded.ext.enhance != want {
		t.Fatalf("reloaded.ext.enhance = %+v, want %+v", reloaded.ext.enhance, want)
	}
}

// #546: Douyin short videos (VOD, local file, live room) expose 外部播放 on the
// player control bar, hand off with composed mpv enhancement flags, pause the
// built-in player, and hide the button on image albums.
func TestDouyinHandoffVODLocalLiveAndAlbum(t *testing.T) {
	t.Parallel()
	t.Run("vod_with_enhance_and_fit", func(t *testing.T) {
		p := stub("推荐", 1)
		p.list[0].v.Desc = "航拍延时测试\n第二行简介"
		p.list[0].v.Author = "航拍君"
		p.list[0].v.PlayURL = "https://cdn.douyin.example/v1080.mp4"
		p.list[0].v.Qualities = []dy.Quality{{Name: "1080P", URL: "https://cdn.douyin.example/v1080.mp4", BackupURLs: []string{"https://bak.douyin.example/v1080.mp4"}}}
		p.list[0].vp = &fakeHGVideoPlayer{playing: true}
		p.list[0].resume = 42 * time.Second
		p.list[0].v.Duration = 90 * time.Second

		a := withRoots(&app{pages: []*page{p}, quality: "1080P", posted: make(chan func(), 16)})
		a.ext.enhance = extEnhance{Upscale: "hq", Picture: "vivid", Interp: "60"}
		h := recordHandoffs(a)
		tt := newTester(a)
		tt.SetSize(1400, 760)
		tt.Move(700, 400)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.Frame()
		extFits(t, tt, true)
		openBarMore(t, tt)

		got := h.click(t, a, tt, 1)
		if got.src != "https://cdn.douyin.example/v1080.mp4" || !got.vod {
			t.Fatalf("handoff src=%q vod=%v", got.src, got.vod)
		}
		if !slices.Equal(got.opts.FallbackSources, []string{"https://bak.douyin.example/v1080.mp4"}) {
			t.Fatalf("fallback sources = %q", got.opts.FallbackSources)
		}
		if got.opts.Headers["Referer"] != videoHeaders["Referer"] {
			t.Fatalf("headers = %v", got.opts.Headers)
		}
		wantPrefix := append([]string{"--start=42"}, composeExtEnhanceArgs(runtime.GOOS, a.ext.enhance)...)
		wantArgs := append(wantPrefix, "--force-media-title=航拍延时测试", "--", "http://127.0.0.1:5000/s/tok0/stream.m3u8")
		if !slices.Equal(got.args, wantArgs) {
			t.Fatalf("mpv args:\ngot  %q\nwant %q", got.args, wantArgs)
		}
		if !a.paused {
			t.Fatal("built-in Douyin player did not pause on external handoff")
		}
	})

	t.Run("local_file_direct_without_proxy", func(t *testing.T) {
		localFile := filepath.Join(t.TempDir(), "clip.mp4")
		localHTTP := "http://127.0.0.1:41234/local/clip.mp4"
		p := stub("本地", 1)
		p.list[0].v = dy.Video{ID: localIDPrefix + localFile, PlayURL: localHTTP, Duration: 60 * time.Second}
		p.list[0].vp = &fakeHGVideoPlayer{playing: true}
		p.list[0].resume = 15 * time.Second

		a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 16)})
		a.ext.players, a.ext.scanned = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"}}, true
		var (
			mu          sync.Mutex
			proxyCalled bool
			launchedURL string
			launchedArg []string
		)
		a.exposeStream = func(context.Context, string, media.StreamOptions, bool) (string, func(), error) {
			mu.Lock()
			proxyCalled = true
			mu.Unlock()
			return "", nil, errors.New("unexpected proxy")
		}
		a.launchExternalPlayer = func(pl externalPlayer, u, title string, _ map[string]string) error {
			_, args, err := buildExternalPlayerArgs(pl, u, title, nil)
			mu.Lock()
			launchedURL, launchedArg = u, args
			mu.Unlock()
			return err
		}
		tt := newTester(a)
		a.dyHandoff()
		waitUntil(t, a, tt, "local mpv launched", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return launchedURL != ""
		})
		mu.Lock()
		defer mu.Unlock()
		if proxyCalled {
			t.Fatal("local file should bypass loopback HTTP proxy")
		}
		if launchedURL != localHTTP {
			t.Fatalf("launchedURL = %q, want %q", launchedURL, localHTTP)
		}
		if !slices.Contains(launchedArg, "--start=15") || !slices.Contains(launchedArg, "--force-media-title=clip.mp4") {
			t.Fatalf("unexpected local args: %q", launchedArg)
		}
	})

	t.Run("live_room_and_album_hidden", func(t *testing.T) {
		p := stub("直播", 2)
		p.list[0].v = dy.Video{
			ID: "live1", Author: "测试主播",
			Live: &dy.Live{
				RoomID: "1001", Viewers: "1.2万",
				HLS: "https://pull.douyin.example/room1001.m3u8",
			},
		}
		p.list[0].vp = &fakeHGVideoPlayer{playing: true}
		p.list[1].v = dy.Video{ID: "alb1", Author: "图文作者", Album: &dy.PhotoAlbum{Photos: []dy.Photo{{URL: "https://img.example/1.jpg"}}}}

		a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 16)})
		h := recordHandoffs(a)
		tt := newTester(a)
		tt.SetSize(1400, 760)
		got := h.click(t, a, tt, 1)
		if got.src != "https://pull.douyin.example/room1001.m3u8" || got.vod {
			t.Fatalf("live handoff src=%q vod=%v", got.src, got.vod)
		}
		if got.opts.Headers["Referer"] != liveHeaders["Referer"] {
			t.Fatalf("live headers = %v", got.opts.Headers)
		}
		wantMpv(t, got.args, "", "测试主播 直播", "http://127.0.0.1:5000/s/tok0/stream.m3u8")

		// Switch to image album: external video handoff button must not appear.
		p.idx = 1
		a.paused = false
		tt.Move(700, 400)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Access("用 mpv 打开"); ok {
			t.Fatal("image album should not show 外部播放 button")
		}
		a.dyHandoff()
		if len(h.calls) != 1 {
			t.Fatalf("dyHandoff on album triggered handoff: %d calls", len(h.calls))
		}
	})
}

type handoffs struct {
	mu    sync.Mutex
	calls []handoffCall
}
type handoffCall struct {
	src      string
	opts     media.StreamOptions
	vod      bool
	args     []string
	released bool
}

func recordHandoffs(a *app) *handoffs {
	h := &handoffs{}
	a.exposeStream = func(_ context.Context, src string, opts media.StreamOptions, vod bool) (string, func(), error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		i := len(h.calls)
		h.calls = append(h.calls, handoffCall{src: src, opts: opts, vod: vod})
		return fmt.Sprintf("http://127.0.0.1:5000/s/tok%d/stream.m3u8", i), func() {
			h.mu.Lock()
			h.calls[i].released = true
			h.mu.Unlock()
		}, nil
	}
	a.launchExternalPlayer = func(p externalPlayer, u, title string, _ map[string]string) error {
		_, args, err := buildExternalPlayerArgs(p, u, title, nil)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.calls[len(h.calls)-1].args = args
		return err
	}
	a.ext.players, a.ext.scanned = []externalPlayer{{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"}}, true
	return h
}

func (h *handoffs) click(t *testing.T, a *app, tt *ui.Tester, n int) handoffCall {
	t.Helper()
	tt.Move(500, 400)
	tt.Advance(300 * time.Millisecond) // the controls fade in
	tt.Frame()
	tt.Frame()
	if err := tt.Click("用 mpv 打开"); err != nil {
		t.Fatalf("外部播放: %v; %q", err, tt.Texts())
	}
	waitUntil(t, a, tt, "mpv launched and its route kept, the one before let go", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.calls) == n && h.calls[n-1].args != nil && a.ext.release != nil && (n == 1 || h.calls[n-2].released)
	})
	return h.call(n - 1)
}
func extFits(t *testing.T, tt *ui.Tester, timed bool) {
	t.Helper()
	defer tt.SetSize(1100, 760)
	clock := func() ui.Rect {
		for _, s := range tt.Texts() {
			if strings.Contains(s, " / ") && strings.Count(s, ":") >= 2 {
				r, _ := tt.Find(s)
				return r
			}
		}
		if timed {
			t.Fatalf("no time on the bar: %q", tt.Texts())
		}
		return ui.Rect{}
	}
	overlap := func(p, q ui.Rect) bool {
		return p.W > 0 && q.W > 0 && p.X < q.X+q.W && q.X < p.X+p.W && p.Y < q.Y+q.H && q.Y < p.Y+p.H
	}
	var clockW float32
	for i, w := range []int{1400, 1100, 900, 760, 640, 560} {
		tt.SetSize(w, 760)
		tt.Move(float32(w)/2, 400)
		tt.Advance(300 * time.Millisecond) // the controls fade in
		tt.Frame()
		tt.Frame() // YouTube's bar fits 外部播放 to the room it measured
		shot(t, tt, fmt.Sprintf("ext-bar-%s-%d.png", strings.ReplaceAll(t.Name(), "/", "-"), w))
		c := clock()
		if i == 0 {
			clockW = c.W
		}
		ext, ok := tt.Access("用 mpv 打开")
		shown := ok && ext.Bounds.W > 0
		if _, more := tt.Find("更多播放选项"); more && !shown {
			openBarMore(t, tt)
			ext, ok = tt.Access("用 mpv 打开")
			shown = ok && ext.Bounds.W > 0
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
		if i == 0 && !shown {
			t.Fatalf("外部播放 is not on the bar at %d wide: %q", w, tt.Texts())
		}
		if !shown {
			continue // the bar as it was before 外部播放
		}
		if c.W < clockW-0.5 {
			t.Fatalf("at %d wide, beside 外部播放, the time is %.1f wide, %.1f at 1400", w, c.W, clockW)
		}
		if overlap(ext.Bounds, c) || ext.Bounds.X+ext.Bounds.W > float32(w) {
			t.Fatalf("at %d wide 外部播放 %+v runs into the time %+v or past the window", w, ext.Bounds, c)
		}
		for _, name := range []string{"音量", "分屏", "全屏"} {
			if other, ok := tt.Access(name); ok && overlap(ext.Bounds, other.Bounds) {
				t.Fatalf("at %d wide 外部播放 %+v runs into %s %+v", w, ext.Bounds, name, other.Bounds)
			}
		}
	}
}

func wantMpv(t *testing.T, got []string, start, title, u string) {
	t.Helper()
	var want []string
	if start != "" {
		want = append(want, "--start="+start)
	}
	want = append(want, "--force-media-title="+title, "--", u)
	if !slices.Equal(got, want) {
		t.Fatalf("mpv started with %q\nwant %q", got, want)
	}
}

func (h *handoffs) call(i int) handoffCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls[i]
}

func TestHGHandoffSeries(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.URL.Path)
	}))
	defer origin.Close()
	svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: id, Duration: time.Minute, Streams: []hg.Stream{{URL: origin.URL + "/" + id + ".mp4", Codec: "h264"}}}, nil
	}}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	eps := make([]hg.Episode, 100)
	for i := range eps {
		eps[i] = hg.Episode{ID: fmt.Sprint(i + 1), Index: i + 1, Duration: time.Minute}
	}
	a.hgOpenPlayer(hg.Series{ID: "series", Title: "漫剧", EpisodeCount: len(eps)}, eps, 41)
	waitUntil(t, a, tt, "episode 42", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading })
	mu.Lock()
	(*opened)[0].player.setPos(12 * time.Second)
	mu.Unlock()
	a.exposeStream = func(_ context.Context, src string, _ media.StreamOptions, _ bool) (string, func(), error) {
		return src, func() {}, nil
	}
	var args []string
	a.launchExternalPlayer = func(p externalPlayer, u, title string, _ map[string]string) error {
		var err error
		_, args, err = buildExternalPlayerArgs(p, u, title, nil)
		return err
	}
	launch := func(kind string) {
		a.ext.players, a.ext.scanned = []externalPlayer{{ID: kind, Name: kind, Path: kind}}, true
		a.hgHandoff()
		waitUntil(t, a, tt, "series opened", func() bool { return !a.ext.handing })
	}
	defer func() {
		if a.ext.release != nil {
			a.ext.release()
		}
	}()
	get := func(u string, code int) string {
		t.Helper()
		res, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != code {
			t.Fatalf("status %d, want %d, err %v", res.StatusCode, code, err)
		}
		return string(b)
	}
	launch("mpv")
	var urls []string
	for _, arg := range args {
		if u, ok := strings.CutPrefix(arg, "--playlist="); ok {
			for line := range strings.Lines(get(u, 200)) {
				if strings.HasPrefix(line, "http://") {
					urls = append(urls, strings.TrimSpace(line))
				}
			}
		} else if strings.HasPrefix(arg, "http://") {
			urls = append(urls, arg)
		}
	}
	if len(urls) != 100 || !slices.Contains(args, "--playlist-start=41") || !slices.Contains(args, "--start=12") {
		t.Fatalf("mpv got %d entries, expected 100 starting at episode 42, 12s", len(urls))
	}
	if svc.resolveCount("100") != 0 || svc.totalResolves() > 2 {
		t.Fatal("resolved future episodes before playback")
	}
	if get(urls[41], 200) != "/42.mp4" || get(urls[42], 200) != "/43.mp4" || get(urls[99], 200) != "/100.mp4" {
		t.Fatal("wrong episode in external queue")
	}
	if get(urls[99], 200) != "/100.mp4" || svc.resolveCount("100") != 1 {
		t.Fatal("a repeated request should reuse the episode stream")
	}
	launch("vlc")
	get(urls[42], 404)
	list := get(args[len(args)-1], 200)
	if !strings.HasPrefix(list, "#EXTM3U") || strings.Count(list, "#EXTINF:") != 59 || !strings.Contains(list, "漫剧 第42集") || strings.Count(list, "#EXTVLCOPT:start-time=12") != 1 {
		t.Fatal("expected VLC playlist from episode 42 to 100 with one resume point")
	}
	// PotPlayer drops /seek for a playlist, and plays nothing when it cannot
	// read one: it gets the episode itself, then the ones after it (#1401).
	launch("potplayer")
	if len(args) != 3 || args[2] != "/seek=00:00:12" {
		t.Fatalf("PotPlayer started with %q, want the episode, the rest and where to resume", args)
	}
	if got := get(args[0], 200); got != "/42.mp4" {
		t.Fatalf("PotPlayer opens %q first, want episode 42", got)
	}
	rest := get(args[1], 200)
	if strings.Count(rest, "#EXTINF:") != 58 || strings.Contains(rest, "第42集") || !strings.Contains(rest, "漫剧 第43集") {
		t.Fatal("expected PotPlayer's playlist from episode 43 to 100")
	}
}

func TestExternalPlayerPlaysPlaylist(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		p    externalPlayer
		want bool
	}{
		{externalPlayer{ID: "mpv", Path: "/opt/homebrew/bin/mpv"}, true},
		{externalPlayer{ID: "iina", Path: "/Applications/IINA.app"}, true},
		{externalPlayer{ID: customExtPlayerID, Path: `D:\PotPlayer\PotPlayerMini64.exe`}, true},
		{externalPlayer{ID: "mpvnet", Path: `C:\Program Files\mpv.net\mpvnet.exe`}, false},
		{externalPlayer{ID: "infuse", Path: "/Applications/Infuse.app"}, false},
	} {
		if got := tc.p.playsPlaylist(); got != tc.want {
			t.Errorf("%s plays a playlist: %v, want %v", tc.p.Path, got, tc.want)
		}
	}
}
