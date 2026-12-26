package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// A phone's 24-megapixel photo was refused. Copy and save take the file as
// it is, so only what shows is scaled down (#316).
func TestDecodePictureScalesPhonePhoto(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4284, 5712)), nil); err != nil {
		t.Fatal(err)
	}
	bmp, encoded, err := decodePictureBytes(buf.Bytes(), pictureEdge, false)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w != 540 || h != 720 || len(encoded) == 0 {
		t.Fatalf("got %dx%d with %d bytes for the cache, want 540x720", w, h, len(encoded))
	}
	// Read across, it keeps the width it is read at.
	bmp, _, err = decodePictureBytes(buf.Bytes(), photoEdge, true)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w != photoEdge || h != 3200 {
		t.Fatalf("read across: got %dx%d, want %dx3200", w, h, photoEdge)
	}
	// The PNG for the clipboard is the original's size.
	full, err := picturePNG(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(full)); err != nil || cfg.Width != 4284 || cfg.Height != 5712 {
		t.Fatalf("copied %dx%d, %v; want the original 4284x5712", cfg.Width, cfg.Height, err)
	}
}

// A long screenshot read across is past the limit even at its reading width.
func TestDecodePictureBoundsLongScreenshot(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 1440, 16000), color.Palette{color.White, color.Black})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	bmp, _, err := decodePictureBytes(buf.Bytes(), photoEdge, true)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w*h > maxPicturePixels+h || w < 1200 || h < 13000 {
		t.Fatalf("got %dx%d, want it to about %d pixels", w, h, maxPicturePixels)
	}
}

// A picture past maxLargePixels is refused from its header, not decoded.
func TestDecodePictureRefusesHugePicture(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 9000, 9000), color.Palette{color.White, color.Black})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if bmp, _, err := decodePictureBytes(buf.Bytes(), pictureEdge, false); err == nil || bmp != nil {
		t.Fatalf("an 81-megapixel picture decoded: %v, %v", bmp, err)
	}
}
