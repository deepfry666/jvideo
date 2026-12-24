package app

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/bili"
)

// trackTranslation is 翻译当前字幕 (#154): one subtitle track a video brings,
// a local .srt or Bilibili's, translated by 自定义 AI 翻译, which needs no
// speech recognition. It holds for the track asked for only, so that nothing
// of the next video is sent unasked.
type trackTranslation struct {
	key  string // the track, "" for none
	busy bool
	cues []bili.SubtitleCue
	stop context.CancelFunc
}

func dyTrackKey(s *slot) string { return "dy:" + s.v.ID + ":" + s.subLoadedURL }

func biliTrackKey(bp *biliPlayer) string {
	return fmt.Sprintf("%s:%d", bp.aiSubKey(), bp.activeSubIdx)
}

// shownCues is the track's cues as they show: translated once they are.
func (a *app) shownCues(key string, cues []bili.SubtitleCue) []bili.SubtitleCue {
	if t := &a.trackTrans; t.key == key && t.cues != nil && len(t.cues) == len(cues) {
		return t.cues
	}
	return cues
}

// trackTranslateItem is the subtitle menus' 翻译当前字幕, there once
// 自定义 AI 翻译 is set up.
func (a *app) trackTranslateItem(c *ui.Context, prefix, key string, cues []bili.SubtitleCue, closeMenu func()) {
	if len(cues) == 0 || !a.aiSub.cfg.TranslateReady() {
		return
	}
	on := a.trackTrans.key == key
	if !choice(c.Key(prefix+"-translate"), onOff(on && a.trackTrans.busy, "正在翻译字幕…", "AI 翻译当前字幕"), on).Clicked() {
		return
	}
	closeMenu()
	a.stopTrackTranslation()
	if !on {
		a.translateTrack(key, cues)
	}
}

func (a *app) stopTrackTranslation() {
	if a.trackTrans.stop != nil {
		a.trackTrans.stop()
	}
	a.trackTrans = trackTranslation{}
}

// translateTrack sends the track's text to the translator set up.
func (a *app) translateTrack(key string, cues []bili.SubtitleCue) {
	cfg := aisub.Config(a.aiSub.cfg)
	lines := make([]string, len(cues))
	for i, cue := range cues {
		lines[i] = cue.Text
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	a.trackTrans = trackTranslation{key: key, busy: true, stop: cancel}
	a.toast = "正在翻译字幕…"
	go func() {
		values, err := aisub.TranslateLines(ctx, cfg, "", lines)
		stopped := ctx.Err() == context.Canceled
		cancel()
		out := slices.Clone(cues)
		done := 0
		for i, v := range values {
			if v == "" {
				continue
			}
			done++
			out[i].Text = v
			if cfg.Bilingual {
				out[i].Text += "\n" + lines[i]
			}
		}
		a.post(func() {
			if stopped || a.trackTrans.key != key {
				return
			}
			if err != nil {
				log.Printf("translate subtitle track: %v", err)
			}
			switch {
			case done == 0 && err != nil:
				a.trackTrans = trackTranslation{}
				a.toast = "字幕翻译失败：" + err.Error()
			case done == 0:
				a.trackTrans = trackTranslation{}
				a.toast = "这条字幕已经是目标语言"
			default:
				a.trackTrans = trackTranslation{key: key, cues: out}
				a.toast = onOff(err != nil, "部分字幕没有翻译成功，未翻译的显示原文", "字幕已翻译")
			}
		})
	}()
}
