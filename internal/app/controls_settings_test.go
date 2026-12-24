package app

import (
	"path/filepath"
	"testing"
)

// What 设置 has the mouse, the keys and the clock do reads back (#151, #155,
// #157, #225).
func TestControlSettingsPersist(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.wheelZoom || a.stageClock != stageClockOff || a.stageWheel != stageWheelVideo || a.rightClick != pictureNone || a.stageClockTZ != stageClockTZDefault {
		t.Fatal("something is on at a first launch")
	}
	a.stageWheel, a.rightClick, a.middleClick, a.biliWheelVolumeOff = stageWheelLeftVolume, pictureTheater, pictureFullScreen, true
	a.wheelZoom, a.wheelZoomStep, a.wheelZoomMax, a.uiScale = true, 5, 125, 1.05
	a.keyHintTrigger = keyHintSlash
	a.stageClock, a.stageClockLeft, a.stageClockSeconds, a.stageClockTZ = stageClockAlways, true, true, "Asia/Tokyo"
	flushTestSettings(t, a)
	b := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	b.loadSettings(file)
	if b.stageWheel != stageWheelLeftVolume || b.rightClick != pictureTheater || b.middleClick != pictureFullScreen || !b.biliWheelVolumeOff ||
		!b.wheelZoom || b.wheelZoomStepPct() != 5 || b.wheelZoomMax != 125 || b.uiScale != 1.05 || b.keyHintTrigger != keyHintSlash ||
		b.stageClock != stageClockAlways || !b.stageClockLeft || !b.stageClockSeconds || b.stageClockTZ != "Asia/Tokyo" {
		t.Fatalf("read back %+v", b.current())
	}
}
