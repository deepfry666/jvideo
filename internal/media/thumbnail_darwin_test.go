//go:build darwin && !ios

package media

import (
	"bytes"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// The system gives a picture of a video within the size asked, and an error
// for a file that is not one.
func TestFileThumbnail(t *testing.T) {
	path, err := filepath.Abs("../../cmd/drama-preview/clips/1.mp4")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := FileThumbnail(path, 640)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 144 || cfg.Height != 256 {
		t.Fatalf("a %dx%d picture, %v; want 144x256", cfg.Width, cfg.Height, err)
	}

	bad := filepath.Join(t.TempDir(), "bad.mp4")
	if err := os.WriteFile(bad, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if raw, err := FileThumbnail(bad, 640); err == nil {
		t.Fatalf("a %d byte picture of what is not a video", len(raw))
	}
}
