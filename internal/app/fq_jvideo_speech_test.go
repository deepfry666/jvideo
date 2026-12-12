package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/fq/tts"
)

func TestJvideoSpeechUpgrade(t *testing.T) {
	for _, tc := range []struct{ name, profile, want string }{
		{"default", `{}`, tts.ProviderSystem},
		{"legacy-default", `{"fqTTS":{"fanqieTone":"51","speed":1.25,"openAIBaseURL":"https://unused.invalid"}}`, tts.ProviderSystem},
		{"legacy-explicit", `{"fqTTS":{"provider":"fanqie","fanqieTone":"80","systemVoice":"Local"}}`, tts.ProviderSystem},
		{"system", `{"fqTTS":{"provider":"system","systemVoice":"Local"}}`, tts.ProviderSystem},
		{"custom", `{"fqTTS":{"provider":"openai","openAIBaseURL":"http://127.0.0.1:8880/v1","openAIModel":"chosen","openAIVoice":"reader","fallbackSystem":false}}`, tts.ProviderOpenAI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "settings.json")
			if err := os.WriteFile(path, []byte(tc.profile), 0600); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				a := &app{cacheDir: dir}
				a.loadSettings(path)
				if got := a.fqTTSProviderValue(); got != tc.want {
					t.Fatalf("launch %d: provider %q, want %q", i, got, tc.want)
				}
				a.fqTTS.cacheDir = filepath.Join(dir, "cache")
				opts := a.fqTTSEngineOptions(&fqApp{})
				if got := opts.Primary.ID(); got != tc.want {
					t.Fatalf("engine uses %q", got)
				}
				switch tc.name {
				case "custom":
					if a.fqTTS.openAIBaseURL != "http://127.0.0.1:8880/v1" || a.fqTTS.openAIModel != "chosen" || opts.Voice != "reader" || opts.FallbackSystem {
						t.Fatal("custom configuration changed")
					}
				case "legacy-default":
					if opts.Speed != 1.25 {
						t.Fatal("lost speed")
					}
				case "system", "legacy-explicit":
					if opts.Voice != "Local" {
						t.Fatal("lost system voice")
					}
				}
				if i == 0 {
					a.setVolume(0.35, false)
					if err := a.flushSettings(); err != nil {
						t.Fatal(err)
					}
					b, err := a.settingsBackupJSON(time.Now())
					if err != nil {
						t.Fatal(err)
					}
					if bytes.Contains(b, []byte("fanqieTone")) || bytes.Contains(b, []byte(`"provider": "fanqie"`)) {
						t.Fatal("obsolete provider exported")
					}
				}
			}
		})
	}
}

func TestJvideoSpeechSources(t *testing.T) {
	if len(fqTTSProviderChoices) != 2 || fqTTSProviderChoices[0].value != tts.ProviderSystem || fqTTSProviderChoices[1].value != tts.ProviderOpenAI {
		t.Fatalf("unexpected speech sources: %v", fqTTSProviderChoices)
	}
}

func TestJvideoSpeechInitialVolume(t *testing.T) {
	for _, tc := range []struct {
		name   string
		volume float64
		muted  bool
		want   float64
	}{
		{"muted", 0.5, true, 0}, {"silent", 0, false, 0}, {"audible", 0.35, false, 0.35},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{volume: tc.volume, muted: tc.muted}
			a.fqTTS.cacheDir = t.TempDir()
			eng := a.fqTTSEnsureEngine(&fqApp{})
			if got := eng.State().Volume; got != tc.want {
				t.Fatalf("initial volume=%g, want %g", got, tc.want)
			}
		})
	}
}

func TestJvideoSpeechRestoreCancelsOldProvider(t *testing.T) {
	a := settingsApp(t, `{"fqTTS":{"provider":"openai","openAIBaseURL":"https://unused.invalid"}}`)
	a.posted = make(chan func(), 64)
	a.fq = &fqApp{}
	a.fqTTS.cacheDir = t.TempDir()
	sys, custom := &stubTTSProvider{id: tts.ProviderSystem}, &stubTTSProvider{id: tts.ProviderOpenAI}
	players := installStubTTS(a, sys, custom)
	eng := a.fqTTSEnsureEngine(a.fq)
	defer eng.Stop()
	ch := tts.ChapterInput{BookID: "book", ItemID: "chapter", Paragraphs: []string{"first", "second", "third", "fourth"}}
	eng.Start(ch, 0)
	eng.Wait()
	if len(custom.calls) == 0 || len(players.list) == 0 {
		t.Fatal("custom speech did not start")
	}
	end := players.list[0].onEnd
	n := len(custom.calls)
	a.fq.tts.autoStartBook = "book"
	if _, err := a.restoreSettings([]byte(`{}`)); err == nil || !eng.State().Active {
		t.Fatal("invalid backup interrupted playback")
	}
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	a.fqTTSEngineOptions(a.fq).OnState(tts.State{ChapterDone: true, BookID: "book", ItemID: "chapter"})
	chapterDone := <-a.posted
	if _, err := a.restoreSettings([]byte(`{"format":"jvideo-settings","version":1,"appVersion":"0.7.0","settings":{"muted":true,"fqTTS":{"provider":"fanqie","fanqieTone":"51"}}}`)); err != nil {
		t.Fatal(err)
	}
	// Even a delayed completion from the previous player must not prefetch.
	end()
	eng.Wait()
	chapterDone()
	if a.fq.tts.state.ChapterDone {
		t.Fatal("queued chapter completion survived restore")
	}
	if eng.State().Active || len(custom.calls) != n || a.fq.tts.autoStartBook != "" {
		t.Fatalf("old provider still active after restore: %v", custom.calls)
	}
	a.fqTTS.cacheDir = t.TempDir()
	next := a.fqTTSEnsureEngine(a.fq)
	defer next.Stop()
	next.Start(ch, 2)
	next.Wait()
	if len(sys.calls) == 0 || len(custom.calls) != n || next.State().Volume != 0 {
		t.Fatalf("after restore: system=%v custom=%v volume=%v", sys.calls, custom.calls, next.State().Volume)
	}
}
