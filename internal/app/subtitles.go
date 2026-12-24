package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/media"
)

// subSizes are 字幕大小's choices, each scaling the size the stage gives
// subtitles; every player's take it.
var subSizes = []struct {
	label string
	scale float32
}{{"小", 0.8}, {"标准", 1}, {"大", 1.25}, {"特大", 1.5}}

func (a *app) subtitleScale() float32 {
	for _, s := range subSizes {
		if s.scale == a.subSize {
			return s.scale
		}
	}
	return 1
}

// subtitleFont is the size of subtitles on a stage h high: 3.2% of it, as
// players grow captions with the picture, 15 at least, times 字幕大小.
func (a *app) subtitleFont(h float32) float32 {
	return max(15, h*0.032) * a.subtitleScale()
}

// subtitleSizeRow picks 字幕大小 at the foot of a subtitle menu.
func (a *app) subtitleSizeRow(c *ui.Context, key string) {
	ui.Box(c).FillWidth().Height(1).Margin(3, 0, 3, 0).Background(ui.RGBA(255, 255, 255, 0.12))
	ui.Row(c.Key(key)).Gap(3).Justify(ui.Center).Role(ui.RoleRadioGroup).Label(tl("字幕大小")).Children(func() {
		cur := a.subtitleScale()
		for _, s := range subSizes {
			on := s.scale == cur
			b := ui.ButtonBase(c.Key(key + ":" + s.label)).Role(ui.RoleRadio).Checked(on).Label(tl("字幕大小：" + s.label)).
				Height(26).PaddingX(8).Radius(6).Center().FocusRing(false)
			if on || b.Hovered() || b.FocusVisible() {
				b.Background(vid.press)
			}
			b.Children(func() {
				ui.Text(c, tl(s.label)).FontSize(12).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).SingleLine()
			})
			if b.Clicked() {
				a.subSize = s.scale
			}
		}
	})
}

func (a *app) slotAISubKey(s *slot) string {
	if s == nil || s.v.ID == "" {
		return ""
	}
	return "dy:" + s.v.ID
}

func (a *app) slotAISubSource(s *slot) aisub.StreamSource {
	if s == nil || s.v.ID == "" {
		return aisub.StreamSource{}
	}
	rawURL := s.v.PlayURL
	var opts media.StreamOptions
	if a.aiSub.wantsAI(a.slotAISubKey(s), false) && a.aiSub.cfg.Ready() {
		if s.v.Live != nil {
			opts = a.liveOptions()
		} else {
			opts = a.videoOptions(s.v)
		}
	}
	if s.v.Live != nil {
		if cands := liveCandidates(s.v, a.liveQuality, media.PreferH264); len(cands) > 0 {
			idx := min(max(s.stream, 0), len(cands)-1)
			rawURL = cands[idx]
		}
	}
	return aisub.StreamSource{
		Key:      a.slotAISubKey(s),
		URL:      rawURL,
		Headers:  opts.Headers,
		Client:   opts.Client,
		Live:     s.v.Live != nil,
		Duration: slotDuration(s),
		Media:    s.live,
	}
}

// nativeSubs reports whether s has subtitle tracks of its own (the .srt files
// beside a local video).
func (a *app) nativeSubs(s *slot) bool {
	return s != nil && s.v.Live == nil && len(s.v.Subtitles) > 0 && isLocalVideo(s.v)
}

// pickDefaultSubtitleTrack prefers a Chinese local track when available.
func pickDefaultSubtitleTrack(tracks []dy.SubtitleTrack) int {
	for i, tr := range tracks {
		lang := strings.ToLower(strings.TrimSpace(tr.Lang))
		if strings.HasPrefix(lang, "zh") {
			return i
		}
	}
	return 0
}

// ensureSubtitle loads the selected local .srt sidecar track for s.
func (a *app) ensureSubtitle(s *slot) {
	if s == nil {
		return
	}
	if sc := a.localSidecars(s); sc != nil && s.v.Subtitles == nil {
		s.v.Subtitles = sc.tracks
	}
	if a.subtitlesOff || !a.nativeSubs(s) {
		return
	}
	if s.subTrack < 0 || s.subTrack >= len(s.v.Subtitles) || (s.subLoadedURL == "" && !s.subPicked) {
		s.subTrack = pickDefaultSubtitleTrack(s.v.Subtitles)
	}
	track := s.v.Subtitles[s.subTrack]
	if track.URL == "" || s.subLoadedURL == track.URL {
		return
	}
	if sc := s.sidecars; sc != nil && strings.HasPrefix(track.URL, localSubtitleScheme) {
		s.subLoadedURL = track.URL
		s.subCues = sc.cuesOf(track.URL)
	}
}

// subtitleOverlay renders the active local subtitle cue above the bottom
// caption/controls safe zone.
func (a *app) subtitleOverlay(c *ui.Context, s *slot, at time.Duration, bottomInset, stageH float32) {
	a.ensureSubtitle(s)
	if !a.nativeSubs(s) || a.subtitlesOff || a.clear || a.listen || len(s.subCues) == 0 {
		return
	}
	text := bili.ActiveSubtitle(a.shownCues(dyTrackKey(s), s.subCues), at)
	if strings.TrimSpace(text) == "" {
		return
	}
	fontSize := a.subtitleFont(stageH)
	ui.Row(c.Key("dy-subtitle-overlay")).Absolute().Left(24).Right(24).Bottom(bottomInset).
		Justify(ui.Center).PassThrough().ZIndex(18).Children(func() {
		ui.Box(c).Padding(5, 14).Radius(8).Background(ui.RGBA(0, 0, 0, 0.72)).PassThrough().Children(func() {
			rawText(c, text).FontSize(fontSize).FontWeight(600).LineHeight(1.38).
				TextColor(white).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.65)).MaxLines(3)
		})
	})
}

// subtitleMenu renders the Douyin player-bar local subtitle and AI subtitle controls.
func (a *app) subtitleMenu(c *ui.Context, s *slot) {
	if s == nil || s.v.IsAlbum() {
		return
	}
	hasSubs := a.nativeSubs(s)
	label := "字幕"
	active := false
	switch {
	case a.aiSub.on:
		label, active = "AI 字幕", true
	case hasSubs && a.subtitlesOff:
		label = "字幕关"
	case hasSubs:
		active = true
	}
	b := chip(c.Key("subtitle"), label, active)
	b.Label(tl("字幕：" + label)).Tooltip(tl("字幕：" + label))
	key := a.slotAISubKey(s)
	a.pickerMenu(c, "subtitle-menu", b, &a.subtitleOpen, 184, func() {
		offActive := !a.aiSub.on && (!hasSubs || a.subtitlesOff)
		if choice(c, "关闭字幕", offActive).Clicked() {
			a.subtitleOpen = false
			a.setAISubEnabled(false)
			if hasSubs {
				a.subtitlesOff = true
			}
		}
		if hasSubs {
			for i, tr := range s.v.Subtitles {
				trLabel := tr.Label
				if trLabel == "" {
					trLabel = tr.Lang
				}
				if trLabel == "" {
					trLabel = "字幕"
				}
				if choice(c, trLabel, !a.aiSub.on && !a.subtitlesOff && s.subTrack == i).Clicked() {
					a.subtitleOpen = false
					a.preferNativeSubtitles(key)
					a.subtitlesOff = false
					s.subTrack = i
					s.subPicked = true
					s.subLoadedURL = ""
				}
			}
		}
		if hasSubs && !a.aiSub.on && !a.subtitlesOff {
			a.trackTranslateItem(c, "dy-sub", dyTrackKey(s), s.subCues, func() { a.subtitleOpen = false })
		}
		a.aiSubMenuItems(c, "dy-sub", func() { a.subtitleOpen = false }, nil)
		a.subtitleSizeRow(c, "subtitle-size")
	})
}
