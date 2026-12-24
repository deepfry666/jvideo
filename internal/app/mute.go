package app

import (
	"log"
	"slices"

	"github.com/egoist/mygo/ui"
)

// globalMuteKeyNote is what 快捷键 says of 全局静音 / 取消静音's key.
const globalMuteKeyNote = "静音或恢复全部模式与窗口的声音；在别的程序里也能按"

// appMuteKeyNote is what 快捷键 says of 应用静音 / 取消静音's key.
const appMuteKeyNote = "静音全部模式、小窗和独立播放窗口，切视频、切模式仍静音；再按恢复各自原来的音量"

// setGlobalMute silences every player the app has, in every mode, 小窗, 分屏
// and detached window, or gives each back its sound (#150). loudness, sound
// and the detached windows' gains read globalMute, so each player's own
// volume and mute stay as they were, and what opens meanwhile opens silent.
func (a *app) setGlobalMute(on bool) {
	a.globalMute = on
	a.setVolume(a.volume, a.muted) // the main window's players, 分屏's and B 站's windows
	if a.bili != nil {
		for _, bw := range slices.Clone(a.bili.windows) {
			bw.setVolume(bw.volume, bw.muted)
		}
	}
	a.toast = onOff(on, "已全局静音", "已取消全局静音")
	a.redraw()
}

func (a *app) toggleGlobalMute() { a.setGlobalMute(!a.globalMute) }

// maxVideoMutes is how many videos 单视频静音 remembers (#150), the one
// muted longest ago forgotten first, so that settings.json stays small.
const maxVideoMutes = 500

// videoMutes are the short videos muted for themselves, by ID, oldest
// first as settings.json keeps them.
type videoMutes struct {
	ids []string
	set map[string]bool
}

func (m *videoMutes) has(id string) bool { return m.set[id] }

func (m *videoMutes) add(id string) {
	if id == "" || m.set[id] {
		return
	}
	if m.set == nil {
		m.set = map[string]bool{}
	}
	if len(m.ids) >= maxVideoMutes {
		delete(m.set, m.ids[0])
		m.ids = slices.Delete(m.ids, 0, 1)
	}
	m.ids = append(m.ids, id)
	m.set[id] = true
}

// remove forgets id, and reports whether it was muted.
func (m *videoMutes) remove(id string) bool {
	if !m.set[id] {
		return false
	}
	delete(m.set, id)
	m.ids = slices.DeleteFunc(m.ids, func(x string) bool { return x == id })
	return true
}

// load puts back the IDs settings.json kept, the newest maxVideoMutes.
func (m *videoMutes) load(ids []string) {
	*m = videoMutes{}
	for _, id := range ids[max(0, len(ids)-maxVideoMutes):] {
		m.add(id)
	}
}

// shownVideoMuted reports whether the short video showing is one muted for
// itself (#150).
func (a *app) shownVideoMuted() bool {
	s := a.shownVideo()
	return s != nil && a.videoMutes.has(s.v.ID)
}

// toggleVideoMute mutes s alone, remembered by its ID for when it shows
// again, or gives it its sound back (#150).
func (a *app) toggleVideoMute(s *slot) {
	if s == nil || s.v.ID == "" {
		return
	}
	on := !a.videoMutes.remove(s.v.ID)
	if on {
		a.videoMutes.add(s.v.ID)
	}
	a.setVolume(a.volume, a.muted)
	switch {
	case on:
		a.indicate("当前视频已静音", "")
	case a.globalMute:
		a.indicate("当前视频已取消静音，全局静音仍开着", "")
	default:
		a.indicate("当前视频已恢复声音", "")
	}
}

// unmuteShownVideo forgets that the video showing was muted for itself, as
// its sound is turned up or down or unmuted (#150).
func (a *app) unmuteShownVideo() {
	if s := a.shownVideo(); s != nil {
		a.videoMutes.remove(s.v.ID)
	}
}

// syncVideoMute gives the players the sound of the video showing once that
// changes between one muted for itself and one not, however it came to
// show: a key, the wheel, a click, 连播 or the way back (#150).
func (a *app) syncVideoMute() {
	if a.shownVideoMuted() != a.videoMuteOn {
		a.setVolume(a.volume, a.muted)
	}
}

// appMuteKeys registers 应用静音 / 取消静音's keys on the window c draws: the
// main window, 小窗 or a detached player's, after that window's own keys.
func (a *app) appMuteKeys(c *ui.Context) {
	for _, k := range a.bound(actAppMute).combos {
		c.OnShortcut(k.mods, k.key, func() {
			if !c.ShortcutRepeated() {
				a.toggleGlobalMute()
			}
		})
	}
}

// keyNote is what 快捷键 says under action id: what a key taken system wide
// does, or why it could not be taken.
func (a *app) keyNote(id keyActionID) string {
	switch id {
	case actStealth:
		return onOff(a.stealth.keyErr != "", a.stealth.keyErr, stealthKeyNote)
	case actGlobalPlay:
		return onOff(a.globalPlayErr != "", a.globalPlayErr, globalPlayKeyNote)
	case actGlobalMute:
		return onOff(a.globalMuteErr != "", a.globalMuteErr, globalMuteKeyNote)
	case actAppMute:
		return appMuteKeyNote
	case actSpeedReset:
		return "按一次恢复 1 倍速，再按一次回到当前模式上次使用的倍速"
	}
	return ""
}

func (a *app) applyGlobalMuteKey() {
	if a.win == nil && a.registerGlobalKey == nil {
		return
	}
	want := a.boundGlobalAccelerator(actGlobalMute)
	if want == a.globalMuteAcc && a.globalMuteErr == "" {
		return
	}
	if a.globalMuteAcc != "" {
		a.unregisterGlobal(a.globalMuteAcc)
	}
	a.globalMuteAcc, a.globalMuteErr = "", ""
	if want == "" {
		return
	}
	if err := a.registerGlobal(want, a.toggleGlobalMute); err != nil {
		log.Printf("jvideo: 全局静音 %s: %v", want, err)
		a.globalMuteErr = "这个键被别的程序占用了，换一个"
		return
	}
	a.globalMuteAcc = want
}

func init() {
	for zh, en := range map[string]string{
		"静音或恢复全部模式与窗口的声音；在别的程序里也能按":               "Mutes or restores every mode and window, from other programs too",
		"静音全部模式、小窗和独立播放窗口，切视频、切模式仍静音；再按恢复各自原来的音量": "Mutes every mode, mini player and separate window, and stays so across videos and modes. Press again for each one's own volume",
		"已全局静音": "Everything muted", "已取消全局静音": "Sound restored",
		"当前视频已静音": "This video is muted", "当前视频已恢复声音": "This video's sound is back",
		"当前视频已取消静音，全局静音仍开着":            "This video is unmuted, but everything is still muted",
		"音量（已全局静音）":                    "Volume (everything muted)",
		"切换 1 倍速与上次倍速":                 "Toggle 1x and the last speed",
		"按一次恢复 1 倍速，再按一次回到当前模式上次使用的倍速": "Press for 1x, again for this mode's last speed",
		"全局静音 / 取消静音":                  "Mute / unmute everywhere", "应用静音 / 取消静音": "Mute / unmute the app", "单视频静音 / 取消静音": "Mute / unmute this video",
	} {
		enText[zh] = en
	}
}
