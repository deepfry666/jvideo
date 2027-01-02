//go:build windows

package media

import (
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// splitSource is the timeline of a split stream's audio.ts: a VOD HLS
// stream's segments (hlsSplit) or a DASH stream's audio subsegments
// (dashPlan).
type splitSource interface {
	current() splitState
	locate(t time.Duration) (int, time.Duration)
	length() time.Duration
	leadOf(i int) time.Duration
	setPlayhead(t time.Duration)
}

// splitAudio is the sound of a split stream (StreamOptions.SplitAudio):
// mygo/audio plays it, time-stretched at any speed but 1x, while Media
// Foundation plays the picture without sound, which then changes speed
// without a stall (#26). The picture keeps the time: the sound follows it, a
// little faster or slower while it is near, from where the picture is when it
// is not.
type splitAudio struct {
	split splitSource
	base  string // the route's audio.ts
	p     *audio.Player
	dec   *splitDecoder // what p decodes from audio.ts
	mp4   *mp4Sound
	// native is the stream with its sound, which Media Foundation plays
	// once the split one fails (restoreNative); "" for none.
	native string
	// whole: Play has the rest of mp4's file downloaded.
	whole bool

	// Clock sync state for following the video playhead without rewinding
	// over already-played dialogue during continuous forward playback (#507).
	splitSync
	lastA   time.Duration
	lastAAt time.Time
	speed   float64 // what p plays at
	// resampled: p was nudged at 1x since its last seek, which leaves it
	// between two samples (splitSettledSpeed).
	resampled bool
	seekAt    time.Time // when p was last sent where the picture is
	// pacedDiag records whether we already logged an adaptive-pace slowdown
	// for the current slow stretch, to keep diag logs concise.
	pacedDiag bool
	// playAt starts a stretch of playback. A user pause ends it.
	// stalled tells the sound stood for splitMute during playback (#259).
	playAt       time.Time
	stalled      bool
	waitingAudio bool
	// parked is true while the video-only MF engine is dormant/paused for
	// unseen power-saving (#372): s.p drives the clock, looping, and end
	// detection until the window shows again and vp seeks to s.p's position.
	parked      bool
	parkedEnded bool
	audioEnded  bool      // s.p fired OnEnd for a non-looping stream (#398)
	tailSince   time.Time // when video reached its end while waiting for s.p to finish (#398)
	wakeUntil   time.Time
	endOff      func()
	// resumed watches the sound come back after a long pause (#347).
	resumed resumeWatch
}

// splitOutputErr tells why the split sound has no output to play through:
// restoreNative then hands it back to Media Foundation. Tests replace it, as
// a CI runner has no audio output.
var splitOutputErr = audio.Err

func (s *splitAudio) state() splitState {
	if s.mp4 != nil {
		return splitOn
	}
	return s.split.current()
}

func (s *splitAudio) attachEnd(l *Live) {
	if s.p == nil || s.endOff != nil {
		return
	}
	s.endOff = s.p.OnEnd(func() { l.onSplitAudioEnd(s) })
}

func (l *Live) onSplitAudioEnd(s *splitAudio) {
	l.mu.Lock()
	if l.closed || l.split != s || l.paused {
		l.mu.Unlock()
		return
	}
	if s.parked {
		if l.loop {
			s.seek(0, time.Now())
			s.p.Play()
			l.mu.Unlock()
			return
		}
		s.parkedEnded = true
		s.audioEnded = true
		l.mu.Unlock()
		return
	}
	if !l.loop {
		s.audioEnded = true
	}
	l.mu.Unlock()
}

func (l *Live) onVideoUnseen(vp *ui.VideoPlayer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp != vp || l.split == nil || l.restore != nil || l.paused || l.seeking || l.hasPending {
		return
	}
	if l.split.state() != splitOn || l.split.p == nil {
		return
	}
	l.split.enterParkedLocked(l, time.Now())
}

// enterParkedLocked switches a split-audio stream to audio-master mode while
// the video-only MF engine is dormant/paused (#372).
func (s *splitAudio) enterParkedLocked(l *Live, now time.Time) {
	s.parked = true
	s.wakeUntil = time.Time{}
	s.attachEnd(l)
	s.setSpeed(l.speed, l.speed)
	if !s.p.Playing() && !s.parkedEnded {
		atEnd := s.audioEnded || (s.mp4 != nil && s.mp4.ended.Load()) || (s.p.Duration() > 0 && s.p.Position() >= s.p.Duration()-splitResync)
		switch {
		case atEnd && l.loop:
			s.seek(0, now)
			s.p.Play()
		case atEnd:
			s.parkedEnded = true
		default:
			s.p.Play()
		}
	}
	s.checkSound(now, s.parkedEnded)
	if s.split != nil {
		s.split.setPlayhead(s.lastA)
	}
}

// exitParkedLocked hands clock leadership back to the restored video engine
// and returns the audio position the video should seek to immediately (#372).
func (s *splitAudio) exitParkedLocked(l *Live, now time.Time, dur time.Duration) time.Duration {
	s.parked = false
	s.waitingAudio = false
	wasEnded := s.parkedEnded
	s.parkedEnded = false
	target := s.p.Position()
	if wasEnded && !l.loop && dur > 0 {
		target = max(target, dur-time.Millisecond)
	}
	s.resetAfterWake(target, now)
	s.pacedDiag = false
	s.wakeUntil = now.Add(1500 * time.Millisecond)
	return target
}

// drainingTailLocked reports whether split audio is still playing trailing
// dialogue after the muted video track reached its end (#398).
func (s *splitAudio) drainingTailLocked(l *Live, now time.Time) bool {
	if s == nil || s.p == nil || s.parked || l.paused || l.loop {
		return false
	}
	if s.audioEnded || !s.p.Playing() || s.failed() {
		return false
	}
	if s.tailSince.IsZero() {
		s.tailSince = now
	}
	return now.Sub(s.tailSince) < splitTailMax
}

// syncLocked, from Live.Sync, starts the sound once the proxy split the
// stream, and keeps it with the picture, which is at v.
func (s *splitAudio) syncLocked(l *Live, v time.Duration) {
	s.syncVideoLocked(l, v, 0, false, false, time.Now())
}

func (s *splitAudio) syncVideoLocked(l *Live, v, vDur time.Duration, vEnded, vBuffering bool, now time.Time) {
	if s.p == nil {
		s.dec = &splitDecoder{split: s.split, base: s.base}
		s.p = newAudioPlayer(s.dec, &l.boost)
		s.setSpeed(l.speed, l.speed)
		s.p.SetVolume(l.splitVolumeLocked())
	}
	s.attachEnd(l)
	if s.split != nil {
		s.split.setPlayhead(v)
	}
	if !s.wakeUntil.IsZero() {
		if l.paused || l.seeking || l.hasPending {
			s.wakeUntil = time.Time{}
		} else if now.Before(s.wakeUntil) {
			if v != s.lastV {
				s.lastV, s.lastVAt = v, now
			}
			if d := v - s.p.Position(); d >= -splitResync && d <= splitResync {
				s.wakeUntil = time.Time{}
			} else {
				s.setSpeed(l.speed, l.speed)
				return
			}
		} else {
			s.wakeUntil = time.Time{}
		}
	}
	if l.paused || l.seeking || l.hasPending {
		s.waitingAudio = false
		s.tailSince = time.Time{}
		if l.seeking || l.hasPending {
			s.onSeek()
			s.pacedDiag = false
		} else {
			s.resetPace()
		}
		if s.p.Playing() {
			s.p.Pause()
		}
		return
	}
	if s.mp4 != nil && !l.vpReady && v <= time.Millisecond && !s.p.Playing() {
		// The sound can be ready long before the first picture is: started
		// now it would run ahead, and stop again for the picture (#294).
		return
	}
	nearVideoEnd := l.vod && !l.loop && !vBuffering &&
		(vEnded || (vDur > splitEndMargin && v >= vDur-splitEndMargin))
	if s.waitForSound(v, now, nearVideoEnd, l.speed) {
		return
	}
	if vEnded && l.vod && !l.loop {
		if v != s.lastV {
			s.lastV, s.lastVAt = v, now
		}
		if s.tailSince.IsZero() {
			s.tailSince = now
		}
		if s.audioEnded || !s.p.Playing() {
			return
		}
		// Let split audio finish trailing dialogue at the user's speed instead
		// of pausing on the still last frame or seeking back to v (#398).
		if a := s.p.Position(); a != s.lastA {
			s.lastA, s.lastAAt = a, now
		}
		s.setSpeed(l.speed, l.speed)
		return
	}
	s.tailSince = time.Time{}
	s.observe(v, l.speed, now)
	if rate, slower := s.effectiveRate(l.speed); slower {
		if !s.pacedDiag {
			s.pacedDiag = true
			VideoDiagf("split sound pace %.2fx (target %.2fx) at v=%v", rate, l.speed, v)
		}
	} else {
		s.pacedDiag = false
	}
	if now.Sub(s.lastVAt) > splitStall {
		if nearVideoEnd {
			if s.p.Playing() {
				if a := s.p.Position(); a != s.lastA {
					s.lastA, s.lastAAt = a, now
				}
				s.setSpeed(l.speed, l.speed)
			}
			return
		}
		s.resetPace()
		if s.p.Playing() {
			s.p.Pause()
		}
		return
	}
	if !s.p.Playing() {
		// MF reports the seek target while still fetching it. Starting sound
		// there would play a burst of dialogue over a frozen picture (#475).
		if s.needResync && !l.seekSince.IsZero() && v == l.seekTarget && !vEnded {
			return
		}
		if s.audioEnded && l.vod && !l.loop {
			return
		}
		if s.mp4 != nil && s.mp4.ended.Load() && v >= s.p.Duration()-splitResync {
			return // the sound finished before the video looped
		}
		dec := s.decide(v, s.p.Position(), l.speed, false, false, nearVideoEnd)
		if dec.action == splitActionPause {
			return
		}
		sought := dec.action == splitActionSeek
		if sought {
			s.seek(v, now)
		}
		s.setSpeed(dec.speed, l.speed)
		s.p.Play()
		s.playAt = now
		s.resumed.resume(now, v, s.p.Position(), l.speed, sought)
		return
	}
	if line := s.resumed.report(now, v, s.lastA); line != "" {
		log.Print(line)
	}
	sounds := now.Sub(s.lastAAt) < 100*time.Millisecond
	dec := s.decide(v, s.lastA, l.speed, true, sounds, nearVideoEnd)
	switch dec.action {
	case splitActionPause:
		VideoDiagf("split sound hold at %v waiting for video %v", s.p.Position(), v)
		s.p.Pause()
		return
	case splitActionSeek:
		s.seek(v, now)
	}
	s.setSpeed(dec.speed, l.speed)
}

// checkSound also runs while the picture is parked and audio drives the clock.
func (s *splitAudio) checkSound(now time.Time, nearEnd bool) (stood time.Duration, active bool) {
	if a := s.p.Position(); a != s.lastA {
		s.lastA, s.lastAAt = a, now
	}
	end := s.p.Duration()
	if s.native == "" || nearEnd || !s.p.Playing() || end > 0 && s.lastA >= end-time.Second {
		return 0, false
	}
	if s.playAt.IsZero() {
		s.playAt = now
	}
	stood = min(now.Sub(s.lastAAt), now.Sub(s.playAt), now.Sub(s.seekAt))
	if stood > splitMute {
		s.stalled = true
		log.Printf("split: the sound stood %v at %v: Media Foundation plays the stream's own", splitMute, s.lastA.Round(time.Second))
	}
	return stood, true
}

// When both clocks stop together, keep reading sound. Pausing it for the
// still picture would seek it forward on each video burst, moving Position
// and restarting the timeout even when no samples arrived (#522, #849).
func (s *splitAudio) waitForSound(v time.Duration, now time.Time, nearEnd bool, speed float64) bool {
	stood, active := s.checkSound(now, nearEnd)
	if s.stalled {
		return true
	}
	gap := v - s.lastA
	// Once sound moves again, let it catch up before resuming the picture.
	if s.waitingAudio && active && gap > splitLeadResume {
		return true
	}
	wait := active && stood > splitStall && gap >= -splitLeadResume
	if wait && !s.waitingAudio {
		s.resetPace()
		s.setSpeed(speed, speed)
	} else if !wait && s.waitingAudio {
		s.lastV, s.lastVAt = v, now
	}
	s.waitingAudio = wait
	return wait
}

func (s *splitAudio) seek(v time.Duration, now time.Time) {
	VideoDiagf("split sound to %v from %v", v, s.p.Position())
	s.audioEnded = false
	s.tailSince = time.Time{}
	s.resumed.sought()
	s.p.Seek(v)
	s.resampled = false
	s.seekAt = now
	s.lastA, s.lastAAt = s.p.Position(), time.Time{}
}

// splitSettledSpeed is 1x for sound a nudge left between two samples. mygo/audio
// interpolates with a spline up to 1x, which there takes up to 3 dB off the
// treble (16 kHz) until the next seek, and over 1x with a sinc, which does
// not. It gains a millisecond in eleven days.
const splitSettledSpeed = 1 + 1e-9

// setSpeed plays the sound at requested, on its way to target, the user's
// speed.
func (s *splitAudio) setSpeed(requested, target float64) {
	before := s.speed
	if speed := splitPlaybackSpeed(s.speed, requested, target); speed != s.speed {
		s.speed = s.p.SetSpeed(speed).Speed()
	}
	pitch := splitPreservesPitch(target, s.speed)
	if s.p.PreservesPitch() != pitch {
		s.p.SetPreservesPitch(pitch)
	}
	if s.speed != 1 {
		s.resampled = s.resampled || !pitch
	} else if s.resampled && before != 1 {
		s.p.SetSpeed(splitSettledSpeed)
	}
}

func (s *splitAudio) close() {
	if s.endOff != nil {
		s.endOff()
		s.endOff = nil
	}
	if s.p != nil {
		s.p.Close()
	} else if s.dec != nil {
		_ = s.dec.Close()
	}
}

// failed tells the split sound stopped early or stalled during playback.
func (s *splitAudio) failed() bool {
	if s.stalled {
		return true
	}
	if s.mp4 != nil {
		return s.mp4.failed.Load() || s.mp4.proxy != nil && s.mp4.proxy.failed.Load()
	}
	return s.dec != nil && s.dec.failed.Load()
}

// openDASHSplit plays the picture of the DASH stream at base without its
// sound, and the sound, from audio.ts, through mygo/audio, which keeps its
// pitch at any speed (#223). It returns nil, closing what it opened, when
// either does not start: the muxed stream plays as before.
func openDASHSplit(original, base string, release func(), opts StreamOptions, p *dashPlan) *Live {
	dec := &splitDecoder{split: p, base: base + "audio.ts"}
	sound := make(chan error, 1)
	go func() { sound <- dec.prime() }()
	vp, err := openVideoURL(base + dashSplitVideo)
	if err != nil {
		VideoDiagf("DASH split video open: %v", err)
	}
	if serr := <-sound; serr != nil || err != nil {
		if serr != nil {
			VideoDiagf("DASH split audio: %v", serr)
		}
		dec.Close()
		if vp != nil {
			closeWindowsPlayer(vp)
		}
		return nil
	}
	l := newLive(vp, release, true, opts)
	l.split = &splitAudio{split: p, dec: dec, p: newAudioPlayer(dec, &l.boost), native: original}
	l.split.setSpeed(l.speed, l.speed)
	l.split.attachEnd(l)
	video.OnUnseen(vp, func() { l.onVideoUnseen(vp) })
	vp.SetVolume(l.volumeLocked()) // l is not shared yet
	return l
}

const (
	mp4RestoreTimeout      = 15 * time.Second
	mp4RestoreSeekTimeout  = 5 * time.Second
	mp4RestorePosTolerance = 3 * time.Second
)

// nativeRestore stages a native single-stream VideoPlayer while the old split
// player stays frozen on its last decoded frame, avoiding a multi-second black
// screen during fallback. Only openVideoURL runs off the UI thread; every method
// on vp runs on the UI thread inside Live.Sync / Live.Close / control methods.
type nativeRestore struct {
	vp        windowsPlayer
	err       error
	target    time.Duration
	since     time.Time
	inited    bool
	sought    bool
	soughtAt  time.Time
	picAtSeek uint64
}

// openRestoreVideoURL is overridden in tests to drive the standby restore
// state machine without a real Media Foundation engine.
var openRestoreVideoURL = openVideoURL

// restorePlayerReady reports whether a staged native restore player can accept
// a seek without Media Foundation dropping it on the opening picture (#849).
func restorePlayerReady(vp windowsPlayer) bool {
	if vp == nil {
		return false
	}
	if vp.Ready() {
		return true
	}
	if native, ok := vp.(*ui.VideoPlayer); ok {
		return video.Unseen(native)
	}
	return false
}

// restoreNative, from Sync, stages or completes Media Foundation native
// playback once the split stream fails, and reports whether restore is active
// or just handed off (so the caller skips regular sync on old).
func (l *Live) restoreNative(old *ui.VideoPlayer, oldErr error) bool {
	l.mu.Lock()
	if r := l.restore; r != nil {
		if r.err != nil {
			VideoDiagf("native playback: %v", r.err)
			l.restore = nil
			l.restoreFailed = true
			l.restoreErr = r.err
			split := l.split
			l.split = nil
			l.mu.Unlock()
			if split != nil {
				split.close()
			}
			return true
		}
		if r.vp == nil {
			if time.Since(r.since) > mp4RestoreTimeout {
				VideoDiagf("native playback open timed out")
				l.restore = nil
				l.restoreFailed = true
				l.restoreErr = errors.New("media: native playback restore timed out")
				split := l.split
				l.split = nil
				l.mu.Unlock()
				if split != nil {
					split.close()
				}
				return true
			}
			l.mu.Unlock()
			return true
		}
		rvp := r.vp
		inited, sought, target := r.inited, r.sought, r.target
		since, soughtAt, picAtSeek := r.since, r.soughtAt, r.picAtSeek
		loop, paused, speed := l.loop, l.paused, l.speed
		l.mu.Unlock()

		if !inited {
			rvp.SetLoop(loop)
			rvp.SetMuted(true)
			l.mu.Lock()
			if l.closed || l.restore != r {
				l.mu.Unlock()
				return true
			}
			r.inited = true
			l.mu.Unlock()
		}
		if !sought {
			if target <= 0 {
				pic := rvp.PictureCount()
				now := time.Now()
				l.mu.Lock()
				if l.closed || l.restore != r {
					l.mu.Unlock()
					return true
				}
				r.sought = true
				r.soughtAt = now
				r.picAtSeek = pic
				paused, speed = l.paused, l.speed
				l.mu.Unlock()
				if !paused {
					rvp.SetRate(speed)
					rvp.Play()
				}
				sought, soughtAt, picAtSeek = true, now, pic
			} else if restorePlayerReady(rvp) {
				at := target
				if dur := rvp.Duration(); dur > 0 {
					at = min(at, max(0, dur-time.Millisecond))
				}
				pic := rvp.PictureCount()
				now := time.Now()
				l.mu.Lock()
				if l.closed || l.restore != r {
					l.mu.Unlock()
					return true
				}
				r.target = at
				r.sought = true
				r.soughtAt = now
				r.picAtSeek = pic
				paused, speed = l.paused, l.speed
				l.mu.Unlock()
				rvp.Seek(at)
				if !paused {
					rvp.SetRate(speed)
					rvp.Play()
				}
				target, sought, soughtAt, picAtSeek = at, true, now, pic
			}
		}
		err := rvp.Err()
		timedOut := time.Since(since) > mp4RestoreTimeout
		unseen := false
		if native, ok := rvp.(*ui.VideoPlayer); ok {
			unseen = video.Unseen(native)
		}
		readyAtTarget := false
		if sought && (rvp.Ready() || unseen) {
			if target <= 0 || unseen {
				readyAtTarget = true
			} else {
				diff := rvp.Position() - target
				if diff < 0 {
					diff = -diff
				}
				newFrame := rvp.PictureCount() > picAtSeek
				readyAtTarget = (newFrame && diff <= mp4RestorePosTolerance) || time.Since(soughtAt) > mp4RestoreSeekTimeout
			}
		}
		if err != nil || timedOut || readyAtTarget {
			l.mu.Lock()
			if l.closed || l.restore != r {
				l.mu.Unlock()
				return true
			}
			oldVP := l.vp
			split := l.split
			l.vp = rvp
			l.split = nil
			l.restored = true
			l.restore = nil
			l.vpReady = false
			l.ratePending = !l.paused && l.speed != 1
			if !r.sought && r.target > 0 {
				l.pendingSeek = r.target
				l.hasPending = true
				l.seeking = true
				l.seekTarget = r.target
				l.seekSince = time.Now()
			} else {
				l.hasPending = false
				l.seeking = false
			}
			l.afterPins = append(l.afterPins, func() {
				if split != nil {
					split.close()
				}
				if oldVP != nil {
					closeWindowsPlayerAsync(oldVP)
				}
			})
			loop, paused, speed := l.loop, l.paused, l.speed
			vol := l.volumeLocked()
			l.mu.Unlock()

			rvp.SetLoop(loop)
			rvp.SetMuted(false) // volumeLocked silences it (#1381)
			rvp.SetVolume(vol)
			if paused {
				rvp.Pause()
			} else {
				rvp.SetRate(speed)
				rvp.Play()
			}
			VideoDiagf("split restored native playback ready=%v err=%v", readyAtTarget, err)
		}
		return true
	}

	s := l.split
	if l.vp != old || s == nil || s.native == "" || l.restoreFailed ||
		!s.failed() && splitOutputErr() == nil && oldErr == nil {
		l.mu.Unlock()
		return false
	}
	hasPending, pendingSeek, seeking, seekTarget := l.hasPending, l.pendingSeek, l.seeking, l.seekTarget
	lastV := s.lastV
	parkedPos := time.Duration(-1)
	if s.parked && s.p != nil {
		parkedPos = s.p.Position()
	}
	route := l.diagRoute
	l.mu.Unlock()

	VideoDiagf("split sound failed, restoring native playback")
	target := parkedPos
	if target < 0 {
		target = old.Position()
		if target <= 0 && oldErr != nil && lastV > 0 {
			target = lastV
		}
	}
	if hasPending {
		target = pendingSeek
	} else if seeking {
		target = seekTarget
	}
	old.Pause()

	l.mu.Lock()
	if l.closed || l.vp != old || l.split != s || l.restore != nil {
		l.mu.Unlock()
		return true
	}
	if s.mp4 != nil && s.mp4.proxy != nil {
		s.mp4.proxy.stop()
		if s.mp4.proxy.route != nil {
			route = s.mp4.proxy.route
		}
	}
	if s.p != nil {
		s.p.Pause()
	}
	r := &nativeRestore{target: target, since: time.Now()}
	l.restore = r
	original := s.native
	l.mu.Unlock()
	if route != nil {
		route.setPlayerURL(original)
	}
	playback.jobs.Go(func() {
		vp, err := openRestoreVideoURL(original)
		l.mu.Lock()
		if l.closed || l.restore != r {
			l.mu.Unlock()
			if vp != nil {
				closeWindowsPlayer(vp)
			}
			return
		}
		if err != nil {
			r.err = err
			l.mu.Unlock()
			return
		}
		r.vp = vp
		l.mu.Unlock()
	})
	return true
}

// splitDecoder decodes audio.ts with Media Foundation, from the segment a
// position is in. It keeps what it decoded last, as the player decodes about
// a second ahead of what it plays: catching up with the picture, a seek
// lands in that, or a little ahead, without opening the stream again.
type splitDecoder struct {
	split splitSource
	base  string
	// failed: the sound stopped short of its end, which, for a stream
	// with a native one to go back to, ends the split (restoreNative).
	failed atomic.Bool

	mu      sync.Mutex
	dec     *AudioDecoder
	pos     int64     // the frame Read gives next, counted from the start
	decNext int64     // the frame dec decodes next
	hist    []float32 // the frames up to decNext, from histAt
	histAt  int64
	pending []float32 // of hist, the frames from pos, given before dec's
	buf     []float32
}

const (
	splitSkipMax = 15 * sampleRate // ahead of what is decoded, a seek decodes to it
	splitHistMax = 3 * sampleRate  // frames kept
)

func (d *splitDecoder) SampleRate() int { return sampleRate }
func (d *splitDecoder) Channels() int   { return 2 }
func (d *splitDecoder) Len() int64 {
	return int64(d.split.length().Seconds() * sampleRate)
}

// canSeekBuffered reports whether SetPosition(at) can reposition purely in
// memory without opening a new audio.ts HTTP stream. It uses TryLock so a
// caller on the UI thread (Live.Seek) never blocks behind an active Read (#475).
func (d *splitDecoder) canSeekBuffered(at time.Duration) bool {
	if d == nil || at < 0 || !d.mu.TryLock() {
		return false
	}
	defer d.mu.Unlock()
	if d.dec == nil {
		return false
	}
	frame := int64(at.Seconds() * sampleRate)
	// Leave a small margin below splitSkipMax so minor duration-to-frame
	// rounding differences in audio.Player.Seek never cross into openLocked.
	return frame >= d.histAt && frame <= d.decNext+splitSkipMax-sampleRate/10
}

func (d *splitDecoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dec != nil && frame >= d.histAt && frame <= d.decNext+splitSkipMax {
		d.pos = frame
		d.pending = nil
		if frame < d.decNext {
			d.pending = append([]float32(nil), d.hist[2*(frame-d.histAt):]...)
		}
		return nil
	}
	return d.openLocked(frame)
}

func (d *splitDecoder) openLocked(frame int64) error {
	if d.dec != nil {
		d.dec.Close()
		d.dec = nil
	}
	ensureMTAAnchor()
	at := time.Duration(frame) * time.Second / sampleRate
	i, start := d.split.locate(at)
	dec, err := openAudioDecoder(fmt.Sprintf("%s?from=%d", d.base, i))
	if err != nil {
		VideoDiagf("split audio open %d: %v", i, err)
		d.failed.Store(true)
		return err
	}
	d.dec = dec
	d.pos = frame
	// The sound may begin before the picture in the segment: what the
	// picture begins with is at at-start past where the sound does.
	d.decNext = frame - max(0, int64((at-start+d.split.leadOf(i)).Seconds()*sampleRate))
	d.hist, d.histAt, d.pending = d.hist[:0], d.decNext, nil
	return nil
}

// decode reads dec into dst, keeping what it read.
func (d *splitDecoder) decode(dst []float32) (int, error) {
	n, err := d.dec.Read(dst)
	d.hist = append(d.hist, dst[:n]...)
	d.decNext += int64(n / 2)
	if over := len(d.hist)/2 - splitHistMax; over > 0 {
		d.hist = append(d.hist[:0], d.hist[2*over:]...)
		d.histAt += int64(over)
	}
	if err != nil && (!errors.Is(err, io.EOF) || splitShortEOF(d.decNext, d.Len())) {
		d.failed.Store(true)
	}
	return n, err
}

// splitShortEOF reports whether an audio EOF arrived far enough before the
// container's declared length to indicate a truncated stream rather than a
// shorter audio track (e.g. a trailing video hold frame) (#398).
func splitShortEOF(got, total int64) bool {
	if total <= 0 {
		return false
	}
	tol := max(int64(sampleRate/4), min(int64(2*sampleRate), total/4))
	return got < total-tol
}

// prime decodes the sound's first frames, which tells it plays, and goes
// back to its start.
func (d *splitDecoder) prime() error {
	first := make([]float32, 2*1024)
	if n, err := d.Read(first); n == 0 {
		return fmt.Errorf("no first frames: %v", err)
	}
	return d.SetPosition(0)
}

func (d *splitDecoder) Read(samples []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dec == nil {
		if err := d.openLocked(d.pos); err != nil {
			return 0, err
		}
	}
	if len(d.pending) > 0 {
		n := copy(samples, d.pending)
		n -= n % 2
		d.pending = d.pending[n:]
		d.pos += int64(n / 2)
		return n, nil
	}
	for d.decNext < d.pos {
		if len(d.buf) < 4096 {
			d.buf = make([]float32, 4096)
		}
		if _, err := d.decode(d.buf[:min(int64(len(d.buf)), 2*(d.pos-d.decNext))]); err != nil {
			return 0, err
		}
	}
	n, err := d.decode(samples)
	d.pos += int64(n / 2)
	return n, err
}

func (d *splitDecoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dec != nil {
		d.dec.Close()
		d.dec = nil
	}
	return nil
}
