package app

import (
	_ "embed"
	"image"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Go Regular's 0-9, : and /, with a tnum that substitutes .notdef for every
// digit, as some converted fonts have (#319).
//
//go:embed testdata/tnum_notdef_319.ttf
var tnumNotdefFont []byte

// #319: mygo draws such a font's digits without tnum, so the texts that ask
// for tabular digits need nothing of their own. This fails if mygo loses it.
func TestPlayerClockDrawsDigitsWithBrokenTnum319(t *testing.T) {
	const family = "Tnum Notdef Test"
	if err := ui.RegisterFont(tnumNotdefFont, family); err != nil {
		t.Fatal(err)
	}
	draw := func(font, features string) image.Image {
		return ui.NewTester(func(c *ui.Context) {
			th := *ui.DarkTheme()
			th.Font = font
			c.SetTheme(&th)
			clock := playerClock(c, "01:23", "45:67") // asks for tnum
			if features != "tnum" {
				clock.FontFeatures(features)
			}
		}, 200, 40).Image()
	}
	plain := draw(family, "")
	if reflect.DeepEqual(plain, draw(systemUIFont, "")) {
		t.Fatal("the test font did not take")
	}
	if !reflect.DeepEqual(draw(family, "tnum"), plain) {
		t.Error("the clock's digits draw as missing glyphs")
	}
}
