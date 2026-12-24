package app

import (
	"github.com/egoist/mygo/ui"
)

// pictureAction is what 设置 has a click of the right or the middle button
// do over a playing video's picture (#151).
type pictureAction string

const (
	pictureNone       pictureAction = ""
	pictureFullScreen pictureAction = "fullscreen"
	pictureTheater    pictureAction = "theater"
)

var pictureActions = []struct {
	action pictureAction
	label  string
}{{pictureNone, "无"}, {pictureFullScreen, "切换全屏"}, {pictureTheater, "切换网页全屏"}}

// parsePictureAction reads a saved action; anything else is none.
func parsePictureAction(s string) pictureAction {
	for _, p := range pictureActions {
		if string(p.action) == s {
			return p.action
		}
	}
	return pictureNone
}

func pictureActionLabel(act pictureAction) string {
	for _, p := range pictureActions {
		if p.action == act {
			return p.label
		}
	}
	return pictureActions[0].label
}

// pictureClickInput is 设置's right and middle click over a video's picture
// (#151): a click of a button set to 切换全屏 calls fullScreen, one set to
// 切换网页全屏 calls theater, and the press is the picture's, not its menu's.
// It reports whether it took ev.
func (a *app) pictureClickInput(ev ui.InputEvent, fullScreen, theater func()) bool {
	if ev.Kind != ui.InputPointerDown && ev.Kind != ui.InputPointerUp {
		return false
	}
	var act func()
	switch map[int]pictureAction{1: a.rightClick, 2: a.middleClick}[int(ev.Button)] {
	case pictureFullScreen:
		act = fullScreen
	case pictureTheater:
		act = theater
	}
	if act == nil {
		return false
	}
	if ev.Kind == ui.InputPointerUp && !ev.Canceled {
		act()
	}
	return true
}

// biliScrollBy scrolls s by dy, and reports whether it moved.
func biliScrollBy(s *ui.ScrollState, dy float32) bool {
	before := s.Y
	s.Y = max(0, min(s.Y+dy, s.MaxY))
	return s.Y != before
}

// biliPictureWheel scrolls what is beside or under bp's picture with a wheel
// turned over it, where 设置 has it not turn the volume (#151): 简介 first,
// then the comments. It reports whether it took ev.
func (a *app) biliPictureWheel(bp *biliPlayer, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || !a.biliWheelVolumeOff {
		return false
	}
	switch {
	case bp.drawerOpen && bp.drawerTab == biliDrawerTabComments && bp.comments != nil:
		biliScrollBy(&bp.comments.scroll, ev.DY)
	default:
		biliScrollBy(&bp.footScroll, ev.DY)
	}
	return true
}

// pictureRows are what 设置 has the mouse do over a playing picture (#151),
// and the clock on it (#225).
func (a *app) pictureRows(c *ui.Context, row settingsRow, seg settingsSeg) {
	row("抖音播放画面滚轮", "左右分控以画面中线为界；按住 Alt 滚动临时改为另一种操作，评论区照常滚动", func() {
		labels := make([]string, len(stageWheels))
		for i, w := range stageWheels {
			labels[i] = w.label
		}
		cur := a.stageWheel.label()
		if trSelect(c.Key("stageWheel"), &cur, labels).Width(190).Label(tl("抖音播放画面滚轮选择")).Changed() {
			for _, w := range stageWheels {
				if w.label == cur {
					a.stageWheel = w.wheel
				}
			}
		}
	})
	row("B 站播放画面滚轮调音量", "关闭后，在 B 站画面上滚动可查看简介或评论，喇叭上的滚轮仍能调音量", func() {
		on := !a.biliWheelVolumeOff
		if ui.Switch(c.Key("biliWheelVolume"), &on).Label(tl("B 站播放画面滚轮调音量开关")).Changed() {
			a.biliWheelVolumeOff = !on
		}
	})
	action := func(key, label string, act *pictureAction) {
		opts := make([]string, len(pictureActions))
		for i, p := range pictureActions {
			opts[i] = p.label
		}
		seg(key, label, pictureActionLabel(*act), opts, func(v string) {
			for _, p := range pictureActions {
				if p.label == v {
					*act = p.action
				}
			}
		})
	}
	row("播放画面右键单击", "选择全屏后，画面上的右键菜单不再弹出；B 站另设了右键动作时以 B 站设置为准", func() {
		action("rightClickAction", "右键单击动作选择", &a.rightClick)
	})
	row("播放画面中键单击", "在播放画面上按一下滚轮键", func() {
		action("middleClickAction", "中键单击动作选择", &a.middleClick)
	})
	a.stageClockRows(c, row, seg)
}
