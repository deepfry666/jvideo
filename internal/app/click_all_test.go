package app

import "testing"

// clickAll clicks labels in turn, a frame after each.
func clickAll(t *testing.T, tt interface {
	Click(string) error
	Frame()
	Texts() []string
}, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %q: %v; texts=%q", l, err, tt.Texts())
		}
		tt.Frame()
	}
}
