package app

import (
	"testing"
	"time"
)

// The Dock icon goes with the window only while the tray icon can bring it
// back (#200).
func TestDockStaysWhenTrayIsOutOfReach(t *testing.T) {
	for _, tc := range []struct {
		name string
		tray fakeTray
		boss bool
		dock bool
	}{
		{name: "reachable"},
		{name: "left hidden, brought back", tray: fakeTray{hidden: true}},
		{name: "suppressed by macOS", tray: fakeTray{hidden: true, blocked: true}, dock: true},
		{name: "behind the notch", tray: fakeTray{covered: true}, dock: true},
		{name: "老板键 has its own way back", tray: fakeTray{covered: true}, boss: true},
	} {
		for _, keep := range []bool{false, true} {
			tr, dock := tc.tray, true
			a := withRoots(&app{
				pages:        []*page{stub("推荐", 1)},
				newTray:      func() (trayHandle, error) { return &tr, nil },
				setDockVisFn: func(v bool) { dock = v },
			})
			a.bossHidden = tc.boss
			if !a.hideToTrayWithMode(keep, false) {
				t.Fatalf("%s: not in the tray", tc.name)
			}
			if dock != tc.dock {
				t.Errorf("%s, keep playing %v: dock shown %v, want %v", tc.name, keep, dock, tc.dock)
			}
			if a.showFromTray(); !dock {
				t.Errorf("%s: the window is back without its Dock icon", tc.name)
			}
			a.destroyTray()
		}
	}
}

func TestDockReturnsWhenTrayIsLost(t *testing.T) {
	for _, late := range []bool{false, true} { // told by macOS, or seen once laid out
		tr, dock := &fakeTray{}, true
		a := withRoots(&app{
			pages:        []*page{stub("推荐", 1)},
			posted:       make(chan func(), 8),
			newTray:      func() (trayHandle, error) { return tr, nil },
			setDockVisFn: func(v bool) { dock = v },
		})
		if late {
			a.trayCheckWait = 10 * time.Millisecond
		}
		a.hideToTrayWithMode(true, false)
		if dock {
			t.Fatal("dock icon stayed beside a reachable tray icon")
		}
		tr.covered = true
		if !late {
			tr.onVisible(false)
		}
		for !dock {
			select {
			case fn := <-a.posted:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatalf("late %v: the Dock icon did not come back", late)
			}
		}
		a.destroyTray()
	}
}

func TestAlwaysShowTraySaysWhenSuppressed(t *testing.T) {
	a := withRoots(&app{
		pages:   []*page{stub("推荐", 1)},
		newTray: func() (trayHandle, error) { return &fakeTray{hidden: true, blocked: true}, nil },
	})
	if a.setAlwaysShowTray(true); a.toast == "" {
		t.Error("said nothing")
	}
}
