package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// logo.png is the Douyin rounded-square badge at 128 pixels, drawn from
// resources/douyin-icon.svg.
//
//go:embed logo.png
var logoPNG []byte

// logo is the Douyin mode icon, at the top left beside its name.
var logo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(logoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// hongguo_logo.png is the Hongguo rounded-square badge at 128 pixels, drawn
// from resources/hongguo-icon.svg.
//
//go:embed hongguo_logo.png
var hongguoLogoPNG []byte

// hongguoLogo is the Hongguo mode icon, shown in the top-left brand switcher
// and Hongguo views.
var hongguoLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(hongguoLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// bili_logo.png is the Bilibili rounded-square badge at 128 pixels, drawn from
// resources/bilibili-icon.svg.
//
//go:embed bili_logo.png
var biliLogoPNG []byte

// biliLogo is the Bilibili mode icon, shown in the top-left brand switcher and
// brand menu.
var biliLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(biliLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// netease_logo.png is the NetEase Cloud Music rounded-square badge at 128 pixels,
// drawn from resources/netease-icon.svg.
//
//go:embed netease_logo.png
var neteaseLogoPNG []byte

// neteaseLogo is the NetEase Cloud Music mode icon, shown in the top-left brand
// switcher and brand menu.
var neteaseLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(neteaseLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// fanqie_logo.png is the MyFanqie rounded-square badge at 128 pixels.
//
//go:embed fanqie_logo.png
var fanqieLogoPNG []byte

// fanqieLogo is the Fanqie novel mode icon, shown in the top-left brand
// switcher and brand menu.
var fanqieLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(fanqieLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// weread_logo.png is the 微信读书 mode's badge at 128 pixels, upstream's.
//
//go:embed weread_logo.png
var wereadLogoPNG []byte

// wereadLogo is the 微信读书 mode icon, shown in the brand switcher and menu.
var wereadLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(wereadLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()
