//go:build windows || darwin || (linux && !android)

package media

import (
	"bytes"
	"image"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestHEVCMP4Playback(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg needed to generate the test video")
	}
	path := filepath.Join(t.TempDir(), "hevc.mp4")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=25:duration=2",
		"-c:v", "libx265", "-x265-params", "log-level=error:keyint=10:bframes=2:open-gop=0", "-tag:v", "hvc1", "-movflags", "+faststart", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		if bytes.Contains(out, []byte("Unknown encoder 'libx265'")) {
			t.Skip("ffmpeg lacks the libx265 encoder")
		}
		t.Fatalf("generate HEVC: %v %s", err, out)
	}
	d, err := openHEVCMP4(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.file.Close()
	var frames [][]byte
	for i := range 50 {
		f, err := d.Next()
		if err != nil || f.Duration != 40*time.Millisecond || f.Image.Bounds() != image.Rect(0, 0, 128, 72) {
			t.Fatalf("frame %d: %v, duration %v", i, err, f.Duration)
		}
		frames = append(frames, f.Image.(*image.RGBA).Pix)
	}
	if _, err := d.Next(); err != io.EOF || bytes.Equal(frames[0], frames[49]) {
		t.Fatalf("expected distinct pictures and EOF, got %v", err)
	}
	// A seek interrupts a full queue. The next stream must start at the
	// requested frame and deliver the same pixels in presentation order.
	synctest.Test(t, func(t *testing.T) {
		if _, err := d.Seek(0); err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			d.stream(stop, make(chan sourceFrame, 1))
		}()
		synctest.Wait()
		close(stop)
		<-done

		if _, err := d.Seek(4 * d.step); err != nil {
			t.Fatal(err)
		}
		stop = make(chan struct{})
		defer close(stop)
		out := make(chan sourceFrame, 1)
		go d.stream(stop, out)
		for i := 4; i < len(frames); i++ {
			f := <-out
			if f.err != nil || f.Duration != d.step || !bytes.Equal(f.Image.(*image.RGBA).Pix, frames[i]) {
				t.Fatalf("streamed frame %d after seek: %v", i, f.err)
			}
		}
		if f := <-out; f.err != io.EOF {
			t.Fatalf("expected EOF after last picture, got %v", f.err)
		}
	})
	for _, i := range []int{13, 49, 0} {
		at := time.Duration(i) * 40 * time.Millisecond
		if got, err := d.Seek(at + time.Millisecond); err != nil || got != at {
			t.Fatalf("seek to %d: %v %v", i, got, err)
		}
		if f, err := d.Next(); err != nil || !bytes.Equal(f.Image.(*image.RGBA).Pix, frames[i]) {
			t.Fatalf("different picture after seek to %d: %v", i, err)
		}
	}
}

// At 2x the built-in decoder leaves out the top temporal layer, and the
// pictures left come at the same place in the episode, as decoded at 1x, each
// taking the time of those left out (#1992).
func TestHEVCMP4StreamsHalfAt2x(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg needed to generate the test video")
	}
	path := filepath.Join(t.TempDir(), "hevc.mp4")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=30:duration=4",
		"-c:v", "libx265", "-x265-params", "log-level=error:keyint=24:min-keyint=24:scenecut=0:bframes=3:b-adapt=0:open-gop=0:temporal-layers=2", "-tag:v", "hvc1", "-movflags", "+faststart", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		if bytes.Contains(out, []byte("Unknown encoder 'libx265'")) {
			t.Skip("ffmpeg lacks the libx265 encoder")
		}
		t.Fatalf("generate HEVC: %v %s", err, out)
	}
	d, err := openHEVCMP4(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.file.Close()
	type picture struct {
		end time.Duration
		pix []byte
	}
	play := func(at2x bool) (got []picture) {
		t.Helper()
		if _, err := d.Seek(0); err != nil {
			t.Fatal(err)
		}
		d.fast.Store(at2x)
		frames := make(chan sourceFrame, 1)
		go d.stream(t.Context().Done(), frames)
		var end time.Duration
		for f := range frames {
			if f.err == io.EOF {
				return got
			}
			if f.err != nil {
				t.Fatal(f.err)
			}
			end += f.Duration
			got = append(got, picture{end, f.Image.(*image.RGBA).Pix})
		}
		return got
	}
	all, half := play(false), play(true)
	if len(all) != 120 || all[119].end != 120*d.step {
		t.Fatalf("at 1x %d pictures, want 120 over 4 s", len(all))
	}
	if len(half) < 50 || len(half) > 70 || half[len(half)-1].end < 117*d.step {
		t.Fatalf("at 2x %d pictures up to %v, want about half over the whole", len(half), half[len(half)-1].end)
	}
	for _, p := range half {
		if want := all[p.end/d.step-1]; !bytes.Equal(p.pix, want.pix) {
			t.Fatalf("at 2x the picture ending at %v is not the one there at 1x", p.end)
		}
	}
}

// While the picture keeps up one decoder does, for each more keeps some 100 MB
// of a 1080p episode. Where it does not a second one joins in, and the pictures
// stay the same.
func TestHEVCMP4HelperOnlyWhenBehind(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg needed to generate the test video")
	}
	path := filepath.Join(t.TempDir(), "hevc.mp4")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=30:duration=8",
		"-c:v", "libx265", "-x265-params", "log-level=error:keyint=40:min-keyint=40:scenecut=0:bframes=3:open-gop=0", "-tag:v", "hvc1", "-movflags", "+faststart", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		if bytes.Contains(out, []byte("Unknown encoder 'libx265'")) {
			t.Skip("ffmpeg lacks the libx265 encoder")
		}
		t.Fatalf("generate HEVC: %v %s", err, out)
	}
	d, err := openHEVCMP4(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.file.Close()
	play := func(t *testing.T, each time.Duration) (got [][]byte) {
		t.Helper()
		if _, err := d.Seek(0); err != nil {
			t.Fatal(err)
		}
		frames, done := make(chan sourceFrame, 1), make(chan struct{})
		go func() {
			defer close(done)
			d.stream(t.Context().Done(), frames)
		}()
		for f := range frames {
			if f.err == io.EOF {
				break
			}
			if f.err != nil {
				t.Fatal(f.err)
			}
			if f.Duration != d.step {
				t.Fatalf("picture %d takes %v, want %v", len(got), f.Duration, d.step)
			}
			got = append(got, f.Image.(*image.RGBA).Pix)
			time.Sleep(each)
		}
		<-done
		return got
	}
	var want [][]byte
	synctest.Test(t, func(t *testing.T) { want = play(t, d.step) })
	if len(want) != 240 || d.helper != nil {
		t.Fatalf("keeping up: %d pictures, want 240; helper %v", len(want), d.helper != nil)
	}
	if !hevcMayHelp {
		t.Skip("too few cores for a helper")
	}
	helped := false
	for range 20 { // as fast as it goes, the queue runs short sooner or later
		got := play(t, 0)
		if !slices.EqualFunc(got, want, bytes.Equal) {
			t.Fatal("different pictures at full speed")
		}
		if helped = d.helper != nil; helped {
			break
		}
	}
	if !helped {
		t.Fatal("no helper although the picture fell behind")
	}
}
