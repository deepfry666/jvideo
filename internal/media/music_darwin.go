package media

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"
)

// Music plays a 图文 post's music: sound alone, looped over its part. On
// macOS AVPlayer plays it, as it plays a video's sound, with no picture
// output and no layer; the loudness tap and the volume are Live's.
type Music struct {
	l          *Live
	start, end time.Duration // the part looped; end 0 for to the end
	stop       chan struct{}
	wake       chan struct{}
	done       chan struct{}
	closeOnce  sync.Once

	mu    sync.Mutex
	loop  bool
	ended bool
	onEnd func()
	err   error
}

// musicReadyWait bounds how long OpenMusic waits for AVPlayer to read the
// music's head, under ctx.
const musicReadyWait = 15 * time.Second

// OpenMusic opens the music at url paused at start, once AVPlayer can play
// it, as long as ctx lets it wait. It loops over [start, end), end 0 or
// before start meaning to its end. Play starts it.
func OpenMusic(ctx context.Context, url string, opts StreamOptions, start, end time.Duration) (*Music, error) {
	return openMusic(ctx, url, opts, start, end, true, true)
}

func OpenAudio(ctx context.Context, url string, opts StreamOptions) (*Music, error) {
	return openMusic(ctx, url, opts, 0, 0, false, true)
}

// OpenLiveAudio opens a live audio stream paused once ready, using vod=false so
// the proxy skips VOD head preflight and AVPlayer treats playlists as live broadcasts.
func OpenLiveAudio(ctx context.Context, url string, opts StreamOptions) (*Music, error) {
	return openMusic(ctx, url, opts, 0, 0, false, false)
}

func openMusic(ctx context.Context, url string, opts StreamOptions, start, end time.Duration, loop, vod bool) (*Music, error) {
	l, err := openStreamOptions(ctx, url, opts, vod, false)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.audioOnly = true
	if !vod && l.player != 0 && l.item != 0 {
		l.player.Send(sel("setAutomaticallyWaitsToMinimizeStalling:"), false)
		l.item.Send(sel("setPreferredForwardBufferDuration:"), float64(1.0))
	}
	l.mu.Unlock()
	if vod {
		l.Pause()
	}
	if !loop {
		start, end = 0, 0
	} else if end <= start {
		end = 0
	}
	m := &Music{l: l, start: max(0, start), end: end, loop: loop, stop: make(chan struct{}), wake: make(chan struct{}, 1), done: make(chan struct{})}
	wait, cancel := context.WithTimeout(ctx, musicReadyWait)
	defer cancel()
	if err := l.waitAudio(wait); err != nil {
		l.Close()
		return nil, err
	}
	if !vod {
		// Pause after AVPlayerItem reaches ReadyToPlay (it stayed muted during load).
		l.Pause()
	}
	// openAsset muted the load; paused now, the music sounds once played, as
	// on Linux and Windows.
	l.SetMuted(false)
	if loop {
		if dur := l.Duration(); dur > 0 {
			if m.start >= dur {
				m.start, m.end = 0, 0
			} else if m.end >= dur {
				m.end = 0
			}
		}
		if m.start > 0 {
			l.Seek(m.start)
		}
	}
	go m.run()
	return m, nil
}

// waitAudio waits for the item to be ready to play, which a stream of sound
// alone is without ever having a picture size (WaitReady's).
func (l *Live) waitAudio(ctx context.Context) error {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for {
		ok, err := l.audioReady()
		if err != nil || ok {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.New("media: the music did not load: " + ctx.Err().Error())
		case <-t.C:
		}
	}
}

func (l *Live) audioReady() (bool, error) {
	defer autorelease()()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false, io.EOF
	}
	l.levelLocked()
	switch objc.Send[int](l.item, sel("status")) {
	case 2:
		return false, itemError(l.item)
	case 1:
		return true, nil
	}
	return false, nil
}

func (m *Music) signalWake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Music) needsPoll() bool {
	m.mu.Lock()
	ended := m.ended
	m.mu.Unlock()
	if ended {
		return false
	}
	return m.Playing() || m.l.Seeking()
}

// run services the player as Next does a video's, which nothing calls for
// sound alone: seeks finishing, stalls, the tap, and the loop. While paused
// or ended with no pending seek, it sleeps with zero periodic wakeups.
func (m *Music) run() {
	defer close(m.done)
	t := time.NewTimer(time.Hour)
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	defer t.Stop()
	for {
		if !m.needsPoll() {
			select {
			case <-m.stop:
				return
			case <-m.wake:
				continue
			}
		}
		t.Reset(100 * time.Millisecond)
		select {
		case <-m.stop:
			return
		case <-m.wake:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
			continue
		case <-t.C:
		}
		deadline := time.Now().Add(time.Minute)
		_, err, _ := m.l.poll(&deadline)
		switch {
		case err == io.EOF: // played to its end, or closed
			select {
			case <-m.stop:
				return
			default:
			}
			m.mu.Lock()
			loop := m.loop
			cb := m.onEnd
			wasEnded := m.ended
			if !loop {
				m.ended = true
			}
			m.mu.Unlock()
			if loop {
				m.l.Seek(m.start)
			} else {
				m.l.Pause()
				if !wasEnded && cb != nil {
					go cb()
				}
			}
		case err != nil:
			m.mu.Lock()
			m.err = err
			m.mu.Unlock()
			return
		case m.end > 0 && m.Playing() && !m.l.Seeking() && m.l.Position() >= m.end:
			m.mu.Lock()
			loop := m.loop
			cb := m.onEnd
			wasEnded := m.ended
			if !loop {
				m.ended = true
			}
			m.mu.Unlock()
			if loop {
				m.l.Seek(m.start)
			} else {
				m.l.Pause()
				if !wasEnded && cb != nil {
					go cb()
				}
			}
		}
	}
}

func (m *Music) Play() {
	m.mu.Lock()
	m.ended = false
	m.mu.Unlock()
	m.l.Play()
	m.signalWake()
}
func (m *Music) Pause() {
	m.l.Pause()
	m.signalWake()
}
func (m *Music) SetMuted(muted bool)     { m.l.SetMuted(muted) }
func (m *Music) SetVolume(v float64)     { m.l.SetVolume(v) }
func (m *Music) SetLoudnessNorm(on bool) { m.l.SetLoudnessNorm(on) }
func (m *Music) Position() time.Duration { return m.l.Position() }
func (m *Music) Duration() time.Duration { return m.l.Duration() }

// SetSpeed sets the playback rate while preserving pitch.
func (m *Music) SetSpeed(speed float64) {
	if speed <= 0 {
		speed = 1
	}
	m.l.SetSpeed(speed)
}

// Seek moves playback to at, clamping to [0, Duration].
func (m *Music) Seek(at time.Duration) {
	if at < 0 {
		at = 0
	}
	if dur := m.l.Duration(); dur > 0 && at > dur {
		at = dur
	}
	m.mu.Lock()
	m.ended = false
	m.mu.Unlock()
	m.l.Seek(at)
	m.signalWake()
}

// SetLoop controls whether the track repeats automatically at its end.
func (m *Music) SetLoop(loop bool) {
	m.mu.Lock()
	m.loop = loop
	m.mu.Unlock()
	m.signalWake()
}

// OnEnd registers a callback invoked on a separate goroutine when non-looping
// playback reaches the end of the track.
func (m *Music) OnEnd(fn func()) {
	m.mu.Lock()
	m.onEnd = fn
	m.mu.Unlock()
}

// Ended reports whether a non-looping track has played to its end.
func (m *Music) Ended() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ended
}

// Playing reports whether the music plays, not paused or closed.
func (m *Music) Playing() bool {
	m.l.mu.Lock()
	defer m.l.mu.Unlock()
	return !m.l.closed && !m.l.paused
}

// Err is why the music stopped, nil while it plays or after Close.
func (m *Music) Err() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}

// Close stops the music and lets AVPlayer go. A nil Music has nothing to
// close.
func (m *Music) Close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		close(m.stop)
		<-m.done
		m.l.Close()
	})
}
