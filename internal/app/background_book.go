package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// 番茄听书 plays on as another mode shows (#288). By default it pauses once
// that mode has sound of its own; with a.bookOverlap both play. 微信读书 reads
// in the same reader, so going there stops it, as leaving 微信读书 does.

func init() {
	for zh, en := range map[string]string{
		"听书时允许其他平台同时出声":   "Play audiobooks alongside other platforms",
		"听书时允许其他平台同时出声开关": "Play audiobooks alongside other platforms switch",
		"切到其他平台会接着听书。关闭时，其他平台一出声听书就暂停；打开后两边一起播放": "Audiobooks play on as you switch platforms. Off, they pause once another platform has sound; on, both play together",
		"后台听书":      "Background audiobook",
		"暂停听书":      "Pause audiobook",
		"继续听书":      "Resume audiobook",
		"关闭后台听书":    "Stop background audiobook",
		"回到番茄小说：%s": "Back to Fanqie: %s",
	} {
		enText[zh] = en
	}
}

// fqTTSBehind is whether MyFanqie is out of sight, so what it reads aloud
// plays behind another mode.
func (a *app) fqTTSBehind() bool {
	return a.fq != nil && a.mode != modeFanqie && a.mode != modeWeread
}

// fqTTSGoing is whether 番茄听书 reads aloud, or goes on to the next chapter.
func (a *app) fqTTSGoing() bool {
	if a.fq == nil {
		return false
	}
	t := &a.fq.tts
	return t.state.Active && !t.state.Paused && !t.state.ChapterDone || t.autoStartItem != ""
}

// otherModeAudioPlaying is whether a player other than 番茄听书 has sound.
func (a *app) otherModeAudioPlaying() bool {
	if sp, ok := a.sidePlayback(); ok && sp.vp != nil && !sp.paused {
		return true
	}
	if a.neteasePlaying() {
		return true
	}
	switch {
	case a.isShortVideo():
		return !a.paused && a.shortPlays()
	case a.hgPlaying():
		hp := a.hg.player
		return hp != nil && !hp.paused && !hp.finished
	case a.biliPlaying():
		bp := a.bili.player
		return bp != nil && !bp.paused && !bp.finished
	case a.biliLivePlaying():
		return a.bili.live != nil && !a.bili.live.paused
	}
	return false
}

// bookYields is whether 番茄听书, behind the mode shown, has to pause for what
// plays there, or is about to: 抖音 plays as it opens.
func (a *app) bookYields() bool {
	return !a.bookOverlap && (a.mode == modeDouyin || a.otherModeAudioPlaying())
}

// yieldFQTTS pauses 番茄听书 behind a mode that has sound of its own.
func (a *app) yieldFQTTS() {
	if a.fqTTSBehind() && a.fqTTSGoing() && !a.bookOverlap && a.otherModeAudioPlaying() {
		a.fqTTSPause()
	}
}

// backgroundBookBadge is the audiobook playing on behind this mode, beside
// the mode switcher: back to it, pause or resume, and stop.
func (a *app) backgroundBookBadge(c *ui.Context) {
	if !a.fqTTSBehind() {
		return
	}
	s, ok := a.fqTTSMediaSession()
	if !ok {
		return
	}
	button := func(key, label string, draw func(color ui.Color)) bool {
		b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(7).Center().FocusRing(false).Label(tl(label)).Tooltip(tl(label))
		if b.Hovered() || b.FocusVisible() {
			b.Background(pal.press)
		}
		b.Children(func() { draw(onOff(b.Hovered(), pal.strong, pal.text)) })
		return b.Clicked()
	}
	ui.Row(c.Key("bg-book")).Height(30).Padding(0, 2).Radius(8).AlignItems(ui.Center).Shrink(0).
		Background(pal.hover).Border(1, pal.hairline).Label(tl("后台听书")).Children(func() {
		if button("bg-book-open", fmt.Sprintf("回到番茄小说：%s", s.title), func(ui.Color) { ui.Image(c, modeLogo(modeFanqie)).Size(18, 18) }) {
			a.switchMode(modeFanqie)
		}
		if button("bg-book-play", onOff(s.playing, "暂停听书", "继续听书"), func(color ui.Color) {
			ui.Icon(c, onOff(s.playing, iconPause, iconPlay)).Size(12, 12).TextColor(color)
		}) {
			s.toggle()
		}
		if button("bg-book-stop", "关闭后台听书", func(color ui.Color) {
			ui.Icon(c, iconClose).Size(12, 12).TextColor(color)
		}) {
			s.stop()
		}
	})
}

func (a *app) bookOverlapRow(c *ui.Context, row func(string, string, func())) {
	row("听书时允许其他平台同时出声", "切到其他平台会接着听书。关闭时，其他平台一出声听书就暂停；打开后两边一起播放", func() {
		ui.Switch(c.Key("bookOverlap"), &a.bookOverlap).Label(tl("听书时允许其他平台同时出声开关"))
	})
}
