package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/bili"
	"douyin/internal/dy"
)

type fakeAISubEngine struct {
	mu       sync.Mutex
	starts   []aisub.StreamSource
	lastCfg  aisub.Config
	testMsg  string
	testErr  error
	sessions []*fakeAISubSession
	cue      aisub.Cue
	hasCue   bool
	status   aisub.Status
}

func (e *fakeAISubEngine) Start(_ context.Context, cfg aisub.Config, src aisub.StreamSource, _ func()) (aisub.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastCfg = cfg
	e.starts = append(e.starts, src)
	s := &fakeAISubSession{
		status: e.status,
		cue:    e.cue,
		hasCue: e.hasCue,
	}
	e.sessions = append(e.sessions, s)
	return s, nil
}

func (e *fakeAISubEngine) TestConfig(_ context.Context, cfg aisub.Config) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastCfg = cfg
	return e.testMsg, e.testErr
}

type fakeAISubSession struct {
	mu        sync.Mutex
	lastAt    time.Duration
	lastPause bool
	closed    bool
	status    aisub.Status
	cue       aisub.Cue
	hasCue    bool
}

func (s *fakeAISubSession) UpdatePlayhead(at time.Duration, paused bool) {
	s.mu.Lock()
	s.lastAt = at
	s.lastPause = paused
	s.mu.Unlock()
}

func (s *fakeAISubSession) Snapshot(time.Duration) (aisub.Status, aisub.Cue, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status, s.cue, s.hasCue
}

func (s *fakeAISubSession) Cues() []aisub.Cue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasCue {
		return nil
	}
	return []aisub.Cue{s.cue}
}

func (s *fakeAISubSession) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func TestAISubSettingsPresetPersistAndTestConnection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	eng := &fakeAISubEngine{testMsg: "Groq 接口正常"}

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.aiSub.engine = eng
	a.loadSettings(file)

	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "AI 实时字幕接口")
	tt.Frame()

	// Clicking a preset fills BaseURL and Model without downloading anything.
	tvClickScrolled(t, a, tt, "填入 Groq 模板")
	tt.Frame()
	if a.aiSub.cfg.BaseURL != "https://api.groq.com/openai/v1" || a.aiSub.cfg.Model != "whisper-large-v3-turbo" {
		t.Fatalf("preset not applied: %+v", a.aiSub.cfg)
	}
	if a.aiSub.cfg.APIKey != "" {
		t.Fatalf("preset must not ship an API key: %q", a.aiSub.cfg.APIKey)
	}

	a.aiSub.cfg.APIKey = "sk-test-key"
	tvClickScrolled(t, a, tt, "AI 字幕双语显示开关")
	tvClickScrolled(t, a, tt, "无字幕时自动开启 AI 字幕")
	tt.Frame()

	// Switch to custom LLM translation and verify conditional LLM fields appear.
	tvClickScrolled(t, a, tt, "字幕翻译方式")
	tt.Frame()
	if err := tt.Click("自定义 AI 翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("翻译接口地址") || !tt.HasText("翻译模型名") {
		t.Fatalf("LLM translation fields did not appear: %q", tt.Texts())
	}
	a.aiSub.cfg.LLMBaseURL = "https://api.openai.com/v1"
	a.aiSub.cfg.LLMModel = "gpt-4o-mini"

	// Scroll back up to 测试连接 inside the AI 实时字幕接口 disclosure.
	tt.Scroll(550, 200, 0, -500)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tvClickScrolled(t, a, tt, "测试连接")
	waitUntil(t, a, tt, "test connection finished", func() bool {
		return !a.aiSub.testBusy && tt.HasText("可用：Groq 接口正常")
	})

	a.saveSettings()
	next := &app{}
	next.loadSettings(file)
	if next.aiSub.cfg.BaseURL != "https://api.groq.com/openai/v1" ||
		next.aiSub.cfg.APIKey != "sk-test-key" ||
		next.aiSub.cfg.Model != "whisper-large-v3-turbo" ||
		next.aiSub.cfg.TranslateMode != aisub.TranslateLLM ||
		next.aiSub.cfg.LLMBaseURL != "https://api.openai.com/v1" ||
		next.aiSub.cfg.LLMModel != "gpt-4o-mini" ||
		!next.aiSub.cfg.Bilingual ||
		!next.aiSub.autoEnable {
		t.Fatalf("AI subtitle settings did not round-trip: cfg=%+v auto=%v", next.aiSub.cfg, next.aiSub.autoEnable)
	}
}

func TestAISubPlayerMenuRedirectAndBilingualOverlay(t *testing.T) {
	p := stub("推荐", 1)
	s := p.list[0]
	s.v = dy.Video{ID: "vid-foreign-1", PlayURL: "https://example.com/movie.mp4", Duration: 2 * time.Minute}
	ready(t, s)

	eng := &fakeAISubEngine{
		status: aisub.Status{Kind: aisub.StatusRunning, CueCount: 1},
		cue: aisub.Cue{
			Start:      0,
			End:        10 * time.Second,
			Text:       "May the force be with you",
			Translated: "愿原力与你同在",
		},
		hasCue: true,
	}
	a := withRoots(&app{pages: []*page{p}})
	a.aiSub.engine = eng
	tt := newTester(a)
	tt.Frame()

	// Unconfigured click on AI 实时字幕 opens 设置 -> AI 字幕 instead of failing silently.
	if err := tt.Click("字幕：字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("AI 实时字幕（未配置）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsWatch || !a.settingsAISubOpen {
		t.Fatalf("expected settings dialog on 观影 with AI 实时字幕 expanded, open=%v page=%v aiSubOpen=%v", a.settingsOpen, a.settingsPage, a.settingsAISubOpen)
	}

	// Configure endpoint + bilingual display, close settings, and enable AI subtitles.
	a.aiSub.cfg = aisub.Config{
		BaseURL:   "http://127.0.0.1:8080/v1",
		Model:     "whisper-1",
		Bilingual: true,
	}
	a.settingsOpen = false
	tt.Advance(4 * time.Second) // let the unconfigured-hint toast clear before clicking the control bar
	tt.Frame()

	if err := tt.Click("字幕：字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("AI 实时字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !a.aiSub.on {
		t.Fatal("AI subtitles should be enabled")
	}
	if !tt.HasText("愿原力与你同在") || !tt.HasText("May the force be with you") {
		t.Fatalf("expected bilingual AI subtitle cue on stage, texts=%q", tt.Texts())
	}
	eng.mu.Lock()
	started := len(eng.starts)
	var sess *fakeAISubSession
	if len(eng.sessions) > 0 {
		sess = eng.sessions[0]
	}
	eng.mu.Unlock()
	if started != 1 || sess == nil {
		t.Fatalf("expected 1 started session, got %d", started)
	}

	// Turning off closes the session and hides the overlay.
	if err := tt.Click("字幕：AI 字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("关闭字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	sess.mu.Lock()
	closed := sess.closed
	sess.mu.Unlock()
	if a.aiSub.on || !closed {
		t.Fatalf("expected AI subtitles off and session closed, on=%v closed=%v", a.aiSub.on, closed)
	}
	if tt.HasText("愿原力与你同在") {
		t.Fatal("AI subtitle cue should disappear after turning off")
	}
}

func TestAISubWarningVisibleWithActiveCueAndVerticalOffset(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	p := stub("推荐", 1)
	s := p.list[0]
	s.v = dy.Video{ID: "vid-hardsub-1", PlayURL: "https://example.com/hardsub.mp4", Duration: 3 * time.Minute}
	ready(t, s)

	const warnText = "字幕翻译暂不可用，请检查翻译服务设置"
	eng := &fakeAISubEngine{
		status: aisub.Status{
			Kind:     aisub.StatusRunning,
			Detail:   warnText,
			CueCount: 1,
		},
		cue: aisub.Cue{
			Start: 0,
			End:   10 * time.Second,
			Text:  "Original foreign subtitle",
		},
		hasCue: true,
	}

	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 16)})
	a.aiSub.engine = eng
	a.loadSettings(file)
	a.aiSub.cfg = aisub.Config{
		BaseURL: "http://127.0.0.1:8080/v1",
		Model:   "whisper-1",
	}
	a.setAISubEnabled(true)

	tt := newTester(a)
	tt.Frame()

	if !tt.HasText("Original foreign subtitle") || !tt.HasText(warnText) {
		t.Fatalf("expected active cue and translation warning both visible, texts=%q", tt.Texts())
	}
	baseRect, ok := tt.Find("Original foreign subtitle")
	if !ok {
		t.Fatal("failed to locate subtitle cue bounds")
	}

	// Open AI subtitle settings and switch subtitle position to avoid burnt-in hard subtitles.
	a.openAISubSettings()
	tt.Frame()
	tvClickScrolled(t, a, tt, "AI 字幕位置")
	tt.Frame()
	if err := tt.Click("上移避让硬字幕"); err != nil {
		t.Fatal(err)
	}
	a.settingsOpen = false
	tt.Frame()

	if a.aiSub.cfg.VerticalOffset != 64 {
		t.Fatalf("expected VerticalOffset=64, got %d", a.aiSub.cfg.VerticalOffset)
	}
	shiftedRect, ok := tt.Find("Original foreign subtitle")
	if !ok {
		t.Fatal("failed to locate shifted subtitle cue bounds")
	}
	if baseRect.Y-shiftedRect.Y < 50 {
		t.Fatalf("expected subtitle to shift upward by ~64px, baseY=%.1f shiftedY=%.1f", baseRect.Y, shiftedRect.Y)
	}

	// Changing vertical position must not tear down or restart the active ASR session.
	eng.mu.Lock()
	starts := len(eng.starts)
	eng.mu.Unlock()
	if starts != 1 {
		t.Fatalf("changing display offset restarted session %d times, want 1", starts)
	}

	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	reloaded := &app{}
	reloaded.loadSettings(file)
	if reloaded.aiSub.cfg.VerticalOffset != 64 {
		t.Fatalf("VerticalOffset did not persist: %+v", reloaded.aiSub.cfg)
	}
}

func TestAISubManualToggleSurvivesFeedNavigation(t *testing.T) {
	p := stub("推荐", 4)
	for i, s := range p.list {
		s.v.ID = fmt.Sprintf("clip-%d", i)
		ready(t, s)
	}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 16)})
	file := filepath.Join(t.TempDir(), "settings.json")
	a.loadSettings(file)
	a.aiSub.cfg = aisub.Config{BaseURL: "http://localhost:8080/v1", Model: "whisper-1"}
	eng := &fakeAISubEngine{hasCue: true, cue: aisub.Cue{Text: "测试字幕"}}
	a.aiSub.engine = eng
	t.Cleanup(a.closeAISubSession)
	tt := newTester(a)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	next := func(want int) {
		t.Helper()
		a.lastNav = time.Time{} // bypass the navigation debounce between synthetic key presses
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if p.idx != want {
			t.Fatalf("clip %d, want %d", p.idx, want)
		}
	}
	tt.Frame()
	if a.aiSub.on || len(eng.starts) != 0 {
		t.Fatal("configuring an API must not start a subtitle session")
	}
	a.setAISubAuto(true)
	tt.Frame()
	if len(eng.starts) != 1 || !tt.HasText("测试字幕") {
		t.Fatal("automatic subtitles did not start")
	}
	click("字幕：AI 字幕")
	click("关闭字幕")
	next(1)
	if len(eng.starts) != 1 || !eng.sessions[0].closed || a.aiSub.on || tt.HasText("测试字幕") {
		t.Fatal("disabled subtitles restarted on the next clip")
	}
	toggleAutoSetting := func() {
		t.Helper()
		a.openAISubSettings()
		tt.Frame()
		tvClickScrolled(t, a, tt, "无字幕时自动开启 AI 字幕")
		tt.Frame()
		a.settingsOpen = false
		tt.Frame()
	}
	hp := &hgPlayer{}
	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "hg", aisub.StreamSource{Key: "hg:other-ep", URL: "https://example.test/ep.mp4"}, 0, false, false, 0, 720)
	}, 960, 720).Frame()
	if a.aiSub.on || len(eng.starts) != 1 {
		t.Fatal("closing subtitles in Douyin restarted the engine in Hongguo")
	}
	_ = hp
	a.saveSettings()
	restarted := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	restarted.loadSettings(file)
	restartedEngine := &fakeAISubEngine{}
	restarted.aiSub.engine = restartedEngine
	restartedSlot := restarted.pages[0].list[0]
	restartedSlot.v.ID = "after-restart"
	ready(t, restartedSlot)
	newTester(restarted).Frame()
	if !restarted.aiSub.cfg.Ready() || restarted.aiSub.autoEnable || len(restartedEngine.starts) != 0 {
		t.Fatal("closing captions should keep automatic AI subtitles off after restarting")
	}
	click("字幕：字幕")
	click("AI 实时字幕")
	next(2)
	if len(eng.starts) != 3 || eng.starts[2].Key != "dy:clip-2" || !tt.HasText("测试字幕") {
		t.Fatalf("manual on did not follow the clip: %+v", eng.starts)
	}
	click("字幕：AI 字幕")
	click("AI 实时字幕")
	next(3)
	if len(eng.starts) != 3 || a.aiSub.on || tt.HasText("测试字幕") {
		t.Fatal("the AI toggle did not keep subtitles off")
	}

	// Re-enabling the global preference overrides the last manual OFF.
	toggleAutoSetting()
	if !a.aiSub.on || len(eng.starts) != 4 || !tt.HasText("测试字幕") {
		t.Fatal("Settings did not restore automatic subtitles")
	}
}

func TestAISubAutomaticYieldsToNativeTrack(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.aiSub.cfg = aisub.Config{BaseURL: "http://localhost:8080/v1", Model: "whisper-1"}
	a.setAISubAuto(true)
	eng := &fakeAISubEngine{hasCue: true, cue: aisub.Cue{Text: "自动字幕"}}
	a.aiSub.engine = eng
	t.Cleanup(a.closeAISubSession)

	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "bili", aisub.StreamSource{Key: "bili:ep-0", URL: "https://example.test/0.mp4"}, 0, false, false, 0, 720)
	}, 960, 720).Frame()
	if !a.aiSub.on || len(eng.starts) != 1 {
		t.Fatalf("missing auto captions: on=%v starts=%d", a.aiSub.on, len(eng.starts))
	}
	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "bili", aisub.StreamSource{Key: "bili:ep-1", URL: "https://example.test/1.mp4"}, 0, false, true, 0, 720)
	}, 960, 720).Frame()
	if a.aiSub.on || !eng.sessions[0].closed {
		t.Fatal("native track did not release automatic AI")
	}
	a.setAISubEnabled(true)
	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "bili", aisub.StreamSource{Key: "bili:ep-1", URL: "https://example.test/1.mp4"}, 0, false, true, 0, 720)
	}, 960, 720).Frame()
	if !a.aiSub.on || len(eng.starts) != 2 {
		t.Fatal("manual AI did not override native track")
	}
	a.preferNativeSubtitles("bili:ep-1")
	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "bili", aisub.StreamSource{Key: "bili:ep-1", URL: "https://example.test/1.mp4"}, 0, false, false, 0, 720)
	}, 960, 720).Frame()
	if a.aiSub.on || !eng.sessions[1].closed {
		t.Fatal("selecting the native track did not release manual AI")
	}
	ui.NewTester(func(c *ui.Context) {
		a.syncAndDrawAISubtitle(c, "bili", aisub.StreamSource{Key: "bili:ep-2", URL: "https://example.test/2.mp4"}, 0, false, false, 0, 720)
	}, 960, 720).Frame()
	if !a.aiSub.on || len(eng.starts) != 3 {
		t.Fatal("automatic subtitles did not resume on the uncaptained clip")
	}
}

// Picking 自定义 AI 翻译 offers a DeepSeek template, and 测试连接 reaches the
// engine with only translation configured, no speech recognition.
func TestAISubDeepSeekTemplateTestsWithoutSpeechRecognition(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	eng := &fakeAISubEngine{testMsg: "AI 翻译接口连接成功"}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.aiSub.engine = eng
	a.loadSettings(file)

	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("观影"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "AI 实时字幕接口")
	tt.Frame()
	tvClickScrolled(t, a, tt, "字幕翻译方式")
	tt.Frame()
	if err := tt.Click("自定义 AI 翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "填入 DeepSeek 模板")
	tt.Frame()
	if a.aiSub.cfg.LLMBaseURL != "https://api.deepseek.com/v1" || a.aiSub.cfg.LLMModel != "deepseek-chat" || a.aiSub.cfg.LLMAPIKey != "" {
		t.Fatalf("DeepSeek template not applied: %+v", a.aiSub.cfg)
	}
	if a.aiSub.cfg.BaseURL != "" || a.aiSub.cfg.Model != "" {
		t.Fatalf("translation template touched speech recognition: %+v", a.aiSub.cfg)
	}
	a.aiSub.cfg.LLMAPIKey = "sk-deepseek"

	tt.Scroll(550, 200, 0, -500)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tvClickScrolled(t, a, tt, "测试连接")
	waitUntil(t, a, tt, "translation-only test finished", func() bool {
		return !a.aiSub.testBusy && tt.HasText("可用：AI 翻译接口连接成功")
	})
	eng.mu.Lock()
	tested := eng.lastCfg
	eng.mu.Unlock()
	if tested.LLMBaseURL != "https://api.deepseek.com/v1" || tested.LLMAPIKey != "sk-deepseek" {
		t.Fatalf("engine tested %+v", tested)
	}
	flushTestSettings(t, a)
}

// echoTranslator is an OpenAI-compatible chat completions endpoint that
// translates each line as "译:<line>", or fails every request.
func echoTranslator(t *testing.T, fail bool) (*httptest.Server, *atomic.Int32) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if fail || r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var req struct{ Messages []struct{ Content string } }
		var in struct{ Lines []string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &in) != nil {
			t.Error("bad chat completions request")
			return
		}
		out := make([]string, len(in.Lines))
		for i, l := range in.Lines {
			out[i] = "译:" + l
		}
		body, _ := json.Marshal(out)
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func customTranslateApp(baseURL string) *app {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.aiSub.cfg = aisub.Config{TranslateMode: aisub.TranslateLLM, LLMBaseURL: baseURL, LLMAPIKey: "sk-test", LLMModel: "deepseek-chat"}
	return a
}

// With 自定义 AI 翻译 set up and no speech recognition, the subtitle menu
// translates the track shown, and only that one.
func TestCustomAITranslatesNativeTrackWithoutSpeechRecognition(t *testing.T) {
	srv, requests := echoTranslator(t, false)
	a := customTranslateApp(srv.URL + "/v1/chat/completions")
	cues := []bili.SubtitleCue{{Text: "first"}, {Text: "已经是中文"}, {Text: "second"}}
	a.translateTrack("k1", cues)
	if got := a.shownCues("k1", cues); got[0].Text != "first" {
		t.Fatalf("while translating: %+v", got)
	}
	drainPostedUntil(t, a, 5*time.Second, func() bool { return !a.trackTrans.busy })
	got := a.shownCues("k1", cues)
	if got[0].Text != "译:first" || got[1].Text != "已经是中文" || got[2].Text != "译:second" || cues[0].Text != "first" {
		t.Fatalf("translated %+v, track %+v (toast %q)", got, cues, a.toast)
	}
	if other := a.shownCues("k2", cues); other[0].Text != "first" {
		t.Fatalf("another track shows %+v", other)
	}
	if requests.Load() != 1 {
		t.Fatalf("%d requests, want 1", requests.Load())
	}
	a.stopTrackTranslation()
	if got := a.shownCues("k1", cues); got[0].Text != "first" {
		t.Fatalf("turned off: %+v", got)
	}
}

// A failing translator leaves the track as it was and says so.
func TestCustomAITranslationFailureKeepsTrack(t *testing.T) {
	srv, _ := echoTranslator(t, true)
	a := customTranslateApp(srv.URL + "/v1")
	cues := []bili.SubtitleCue{{Text: "never seen before"}}
	a.translateTrack("k", cues)
	drainPostedUntil(t, a, 10*time.Second, func() bool { return !a.trackTrans.busy })
	if got := a.shownCues("k", cues); got[0].Text != cues[0].Text || !strings.HasPrefix(a.toast, "字幕翻译失败：") {
		t.Fatalf("%+v, toast %q", got, a.toast)
	}
}
