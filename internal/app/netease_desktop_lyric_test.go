package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/netease"
)

type fakeDeskLyric struct {
	shown, through, gone bool
	height               int
}

func (w *fakeDeskLyric) ShowInactive()                { w.shown = true }
func (w *fakeDeskLyric) Hide()                        { w.shown = false }
func (w *fakeDeskLyric) Destroy()                     { w.gone = true }
func (w *fakeDeskLyric) Invalidate()                  {}
func (w *fakeDeskLyric) SetSize(_, h int)             { w.height = h }
func (w *fakeDeskLyric) SetIgnoreMouseEvents(on bool) { w.through = on }

// The desktop shows the line being sung with its translation, or the one that
// comes next; locked, the player bar unlocks it; it hides with the app (#292).
func TestNeteaseDesktopLyric292(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	win := &fakeDeskLyric{shown: true}
	a.newDeskLyricWindow = func(_, h int) deskLyricWindow { win.height = h; return win }
	audio := &fakeNeteaseAudio{dur: 3 * time.Minute}
	n := &neteaseApp{player: newNeteasePlayer("")}
	a.netease = n
	n.player.current = &netease.Song{ID: 7, Name: "晚风", Artists: []string{"阿木"}}
	n.player.lyricsSongID, n.player.audio = 7, audio
	n.player.lyrics = []netease.LyricLine{
		{Time: 10 * time.Second, Text: "first line", Trans: "第一句"}, {Time: 20 * time.Second, Text: "second line"}, {Time: 30 * time.Second, Text: "third line"}}
	want := func(at time.Duration, line, under string) {
		t.Helper()
		audio.Seek(at)
		if l, u := a.deskLyricLines(); l != line || u != under {
			t.Fatalf("at %v: %q / %q, want %q / %q", at, l, u, line, under)
		}
	}
	want(0, "晚风", "first line")
	want(12*time.Second, "first line", "第一句")
	want(22*time.Second, "second line", "third line")
	want(40*time.Second, "third line", "")
	a.neteaseShowTransOff = true
	want(12*time.Second, "first line", "second line")

	a.pressDeskLyric()
	view := ui.NewTester(a.deskLyricView, deskLyricWidth, win.height)
	view.Frame()
	if !view.HasText("first line") || view.Click("锁定桌面歌词") == nil {
		t.Fatalf("before the pointer comes: %q", view.Texts())
	}
	view.Move(400, 60)
	view.Frame()
	was := win.height
	if err := view.Click("放大歌词"); err != nil || win.height <= was || a.current().NeteaseDeskLyricSize != deskLyricDefault+deskLyricStep {
		t.Fatalf("larger: %v, height %d from %d", err, win.height, was)
	}
	view.Move(400, 60)
	view.Frame()
	if err := view.Click("锁定桌面歌词"); err != nil || !win.through {
		t.Fatalf("lock: %v, clicks pass %v", err, win.through)
	}
	if !strings.Contains(a.toast, "解锁") || a.deskLyricLabel() != "解锁桌面歌词" {
		t.Fatalf("nothing says how to unlock: %q", a.toast)
	}
	a.pressDeskLyric()
	if win.through || win.gone {
		t.Fatal("the button did not unlock the lyrics")
	}

	a.bossHidden = true
	a.syncNowPlaying()
	if win.shown {
		t.Fatal("the lyrics stay as 老板键 hides the app")
	}
	a.bossHidden = false
	a.syncNowPlaying()
	if !win.shown {
		t.Fatal("the lyrics did not come back with the app")
	}
	a.pressDeskLyric()
	if !win.gone || a.deskLyric.win != nil {
		t.Fatal("the lyrics did not close")
	}
}
