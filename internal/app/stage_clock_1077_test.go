package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// clockStage is 推荐 playing in a window, the clock set to mode, full whether
// the window fills the screen.
func clockStage(t *testing.T, mode stageClock, left, full bool) (*app, *ui.Tester) {
	t.Helper()
	// Full screen is 网页全屏 on a window filling the screen, as toggleFullScreen has it.
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}, stageClock: mode, stageClockLeft: left, winFS: full, theater: full, autoHideHUD: true})
	tt := newTester(a)
	for range 10 { // past the controls showing at first
		tt.Frame()
		tt.Advance(time.Second)
	}
	tt.Frame()
	return a, tt
}

// clockShown is the clock over the picture, if it shows.
func clockShown(tt *ui.Tester) (ui.Rect, bool) {
	return tt.Find(tt.Now().Local().Format("15:04"))
}

// #1077: 关闭, the default, shows no time, in full screen or out of it.
func TestStageClockOffShowsNothing(t *testing.T) {
	for _, full := range []bool{false, true} {
		if _, tt := clockStage(t, stageClockOff, false, full); func() bool { _, ok := clockShown(tt); return ok }() {
			t.Fatalf("full %v: the clock shows while off: %q", full, tt.Texts())
		}
	}
}

// #1077: 仅全屏显示 shows the time in full screen alone; 始终显示 in a window
// too.
func TestStageClockFullScreenTimeModes(t *testing.T) {
	for _, c := range []struct {
		mode       stageClock
		full, want bool
	}{
		{stageClockFull, false, false},
		{stageClockFull, true, true},
		{stageClockAlways, false, true},
		{stageClockAlways, true, true},
	} {
		_, tt := clockStage(t, c.mode, false, c.full)
		if _, ok := clockShown(tt); ok != c.want {
			t.Fatalf("%q, full screen %v: shows %v, want %v: %q", c.mode, c.full, ok, c.want, tt.Texts())
		}
	}
}

// #1077: The clock sits in the corner picked, inside the picture, moves down
// out of the way while the controls show, and back up as they go.
func TestStageClockCornersAndControls(t *testing.T) {
	for _, left := range []bool{false, true} {
		a, tt := clockStage(t, stageClockAlways, left, true)
		shot(t, tt, map[bool]string{false: "clock-right.png", true: "clock-left.png"}[left])
		pic := a.pictureBounds
		r, ok := clockShown(tt)
		if !ok {
			t.Fatalf("left %v: no clock: %q", left, tt.Texts())
		}
		if r.X < pic.X || r.X+r.W > pic.X+pic.W || r.Y < pic.Y {
			t.Fatalf("left %v: clock %+v outside the picture %+v", left, r, pic)
		}
		mid := r.X + r.W/2
		if left && mid > pic.X+pic.W/4 || !left && mid < pic.X+pic.W*3/4 {
			t.Fatalf("left %v: clock %+v not in its corner of %+v", left, r, pic)
		}
		idle := r.Y
		if idle > pic.Y+stageClockTop+8 {
			t.Fatalf("left %v: idle, the clock is at %v, want %v", left, idle, pic.Y+stageClockTop)
		}

		tt.Move(pic.X+pic.W/2, pic.Y+pic.H/2)
		for range 3 {
			tt.Advance(150 * time.Millisecond)
			tt.Frame()
		}
		shown, _ := clockShown(tt)
		if shown.Y < idle+stageClockTopUnder-stageClockTop-4 {
			t.Fatalf("left %v: with the controls up the clock is at %v, idle at %v: not moved clear", left, shown.Y, idle)
		}
		if back, ok := tt.Access("退出网页全屏"); ok && back.Bounds.W > 0 && shown.Y < back.Bounds.Y+back.Bounds.H {
			t.Fatalf("left %v: the clock %+v overlaps the back button %+v", left, shown, back.Bounds)
		}

		for range 8 {
			tt.Advance(time.Second)
			tt.Frame()
		}
		if back, _ := clockShown(tt); back.Y != idle {
			t.Fatalf("left %v: the controls gone, the clock is at %v, want %v", left, back.Y, idle)
		}
	}
}

// #1077: A press on the clock does what it does there with the clock off,
// and the time moves on with the minute.
