//go:build windows

package media

import (
	"context"
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type stubVideoDecoder struct {
	dur    time.Duration
	closed atomic.Bool
}

func (d *stubVideoDecoder) Next() (ui.VideoFrame, error) {
	return ui.VideoFrame{
		Image:    image.NewRGBA(image.Rect(0, 0, 2, 2)),
		Duration: 33 * time.Millisecond,
	}, nil
}

func (d *stubVideoDecoder) Rewind() error           { return nil }
func (d *stubVideoDecoder) Duration() time.Duration { return d.dur }
func (d *stubVideoDecoder) Close() error            { d.closed.Store(true); return nil }

func newTestLiveWithSplit(t *testing.T) (*Live, *stubVideoDecoder, *mp4Split) {
	t.Helper()
	dec := &stubVideoDecoder{dur: 2 * time.Minute}
	vp, err := ui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &mp4Split{
		playCtx:   ctx,
		stopSplit: cancel,
		blocks:    map[int64]*mp4Block{},
	}
	l := newLive(vp, nil, true, StreamOptions{})
	l.paused = false
	l.split = &splitAudio{
		mp4: &mp4Sound{
			proxy: s,
		},
		native: "http://127.0.0.1:1/s/tok/stream.mp4",
	}
	return l, dec, s
}

func newTestLiveWithDASHSplit(t *testing.T) (*Live, *stubVideoDecoder, *splitDecoder) {
	t.Helper()
	dec := &stubVideoDecoder{dur: 2 * time.Minute}
	vp, err := ui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatal(err)
	}
	sdec := &splitDecoder{}
	l := newLive(vp, nil, true, StreamOptions{})
	l.paused = false
	l.split = &splitAudio{
		split:  &dashPlan{},
		dec:    sdec,
		native: "http://127.0.0.1:1/s/tok/stream.m3u8",
	}
	return l, dec, sdec
}

func TestMP4SplitRestoreFailureSurfacesError(t *testing.T) {
	oldOpen := openRestoreVideoURL
	t.Cleanup(func() { openRestoreVideoURL = oldOpen })

	var calls atomic.Int32
	wantErr := errors.New("mf: open failed")
	opened := make(chan struct{})
	openRestoreVideoURL = func(string) (*ui.VideoPlayer, error) {
		if calls.Add(1) == 1 {
			defer close(opened)
		}
		return nil, wantErr
	}

	l, _, s := newTestLiveWithSplit(t)
	t.Cleanup(func() { _ = l.Close() })

	s.failed.Store(true)
	l.Sync()
	if !l.Restoring() {
		t.Fatal("expected Restoring() == true while background open is in flight")
	}

	<-opened
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.Sync()
		if !l.Restoring() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if l.Restoring() {
		t.Fatal("expected Restoring() == false after open error")
	}
	if !errors.Is(l.RestoreErr(), wantErr) {
		t.Fatalf("RestoreErr() = %v, want %v", l.RestoreErr(), wantErr)
	}
	if _, err := l.Frame(); !errors.Is(err, wantErr) {
		t.Fatalf("Frame() = %v, want %v", err, wantErr)
	}
	// Subsequent Sync calls must not storm openRestoreVideoURL.
	l.Sync()
	l.Sync()
	if got := calls.Load(); got != 1 {
		t.Fatalf("openRestoreVideoURL called %d times, want 1", got)
	}
}

func TestMP4SplitRestoreHandoffSwapsWhenReady(t *testing.T) {
	oldOpen := openRestoreVideoURL
	t.Cleanup(func() { openRestoreVideoURL = oldOpen })

	gate := make(chan struct{})
	standbyDec := &stubVideoDecoder{dur: 2 * time.Minute}
	standbyVP, err := ui.NewVideoPlayer(standbyDec)
	if err != nil {
		t.Fatal(err)
	}
	openRestoreVideoURL = func(string) (*ui.VideoPlayer, error) {
		<-gate
		return standbyVP, nil
	}

	l, oldDec, s := newTestLiveWithSplit(t)
	oldVP := l.Player()
	t.Cleanup(func() { _ = l.Close() })

	s.failed.Store(true)
	l.Sync()
	if l.Player() != oldVP {
		t.Fatal("old player should remain active while standby opens")
	}
	if !l.Restoring() || l.StandbyPlayer() != nil {
		t.Fatalf("unexpected state before gate: restoring=%v standby=%v", l.Restoring(), l.StandbyPlayer())
	}

	close(gate)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.Sync()
		if l.Player() == standbyVP {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if l.Player() != standbyVP {
		t.Fatal("expected Live.Player() to swap to standbyVP once ready")
	}
	if l.Restoring() || l.StandbyPlayer() != nil || l.RestoreErr() != nil {
		t.Fatalf("unexpected post-handoff state: restoring=%v standby=%v err=%v", l.Restoring(), l.StandbyPlayer(), l.RestoreErr())
	}
	// Old decoder closes asynchronously in ui.VideoPlayer.Close.
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !oldDec.closed.Load() {
		time.Sleep(5 * time.Millisecond)
	}
	if !oldDec.closed.Load() {
		t.Fatal("old video player was not closed after handoff")
	}
}

func TestMP4SplitRestoreCloseWhileOpeningClosesLatePlayer(t *testing.T) {
	oldOpen := openRestoreVideoURL
	t.Cleanup(func() { openRestoreVideoURL = oldOpen })

	gate := make(chan struct{})
	lateDec := &stubVideoDecoder{dur: 2 * time.Minute}
	lateVP, err := ui.NewVideoPlayer(lateDec)
	if err != nil {
		t.Fatal(err)
	}
	openRestoreVideoURL = func(string) (*ui.VideoPlayer, error) {
		<-gate
		return lateVP, nil
	}

	l, _, s := newTestLiveWithSplit(t)
	s.failed.Store(true)
	l.Sync()
	if !l.Restoring() {
		t.Fatal("expected Restoring() == true")
	}

	_ = l.Close()
	close(gate)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !lateDec.closed.Load() {
		time.Sleep(5 * time.Millisecond)
	}
	if !lateDec.closed.Load() {
		t.Fatal("late standby player was leaked after Live.Close()")
	}
}

func TestDASHSplitRestoreHandoffSwapsWhenReady(t *testing.T) {
	oldOpen := openRestoreVideoURL
	t.Cleanup(func() { openRestoreVideoURL = oldOpen })

	gate := make(chan struct{})
	standbyDec := &stubVideoDecoder{dur: 2 * time.Minute}
	standbyVP, err := ui.NewVideoPlayer(standbyDec)
	if err != nil {
		t.Fatal(err)
	}
	var gotURL atomic.Value
	openRestoreVideoURL = func(u string) (*ui.VideoPlayer, error) {
		gotURL.Store(u)
		<-gate
		return standbyVP, nil
	}

	l, oldDec, sdec := newTestLiveWithDASHSplit(t)
	oldVP := l.Player()
	t.Cleanup(func() { _ = l.Close() })

	sdec.failed.Store(true)
	l.Sync()
	if l.Player() != oldVP {
		t.Fatal("old player should remain active while DASH standby opens")
	}
	if !l.Restoring() {
		t.Fatal("expected Restoring() == true for DASH split failure")
	}

	close(gate)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.Sync()
		if l.Player() == standbyVP {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if l.Player() != standbyVP {
		t.Fatal("expected Live.Player() to swap to standbyVP once ready")
	}
	if u, _ := gotURL.Load().(string); u != "http://127.0.0.1:1/s/tok/stream.m3u8" {
		t.Fatalf("openRestoreVideoURL url = %q, want native stream.m3u8", u)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !oldDec.closed.Load() {
		time.Sleep(5 * time.Millisecond)
	}
	if !oldDec.closed.Load() {
		t.Fatal("old video player was not closed after DASH restore handoff")
	}
}

func TestDASHSplitRestoreFailureTriesOnce(t *testing.T) {
	oldOpen := openRestoreVideoURL
	t.Cleanup(func() { openRestoreVideoURL = oldOpen })

	var calls atomic.Int32
	wantErr := errors.New("mf: dash native open failed")
	opened := make(chan struct{})
	openRestoreVideoURL = func(string) (*ui.VideoPlayer, error) {
		if calls.Add(1) == 1 {
			defer close(opened)
		}
		return nil, wantErr
	}

	l, _, sdec := newTestLiveWithDASHSplit(t)
	t.Cleanup(func() { _ = l.Close() })

	sdec.failed.Store(true)
	l.Sync()
	<-opened
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.Sync()
		if !l.Restoring() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !errors.Is(l.RestoreErr(), wantErr) {
		t.Fatalf("RestoreErr() = %v, want %v", l.RestoreErr(), wantErr)
	}
	if _, err := l.Frame(); !errors.Is(err, wantErr) {
		t.Fatalf("Frame() = %v, want %v", err, wantErr)
	}
	l.Sync()
	l.Sync()
	if got := calls.Load(); got != 1 {
		t.Fatalf("openRestoreVideoURL called %d times, want 1", got)
	}
}
