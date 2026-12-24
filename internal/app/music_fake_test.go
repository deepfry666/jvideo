package app

import (
	"context"
	"sync"
	"time"

	"douyin/internal/media"
)

type fakeMusicAudioPlayer struct {
	mu       sync.Mutex
	url      string
	playing  bool
	ended    bool
	closed   bool
	muted    bool
	norm     bool
	volume   float64
	speed    float64
	position time.Duration
	duration time.Duration
	err      error
}

func newFakeMusicAudioPlayer(url string, dur time.Duration) *fakeMusicAudioPlayer {
	if dur <= 0 {
		dur = 10 * time.Minute
	}
	return &fakeMusicAudioPlayer{
		url:      url,
		volume:   1,
		speed:    1,
		duration: dur,
	}
}

func (p *fakeMusicAudioPlayer) Play() {
	p.mu.Lock()
	if !p.closed {
		p.playing = true
	}
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) Pause() {
	p.mu.Lock()
	p.playing = false
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) Seek(at time.Duration) {
	p.mu.Lock()
	p.position = max(0, at)
	p.ended = false
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) SetSpeed(rate float64) {
	p.mu.Lock()
	p.speed = rate
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) Ended() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}

func (p *fakeMusicAudioPlayer) Playing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.closed && p.playing
}

func (p *fakeMusicAudioPlayer) Position() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.position
}

func (p *fakeMusicAudioPlayer) Duration() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.duration
}

func (p *fakeMusicAudioPlayer) SetMuted(m bool) {
	p.mu.Lock()
	p.muted = m
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) SetVolume(v float64) {
	p.mu.Lock()
	p.volume = v
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) SetLoudnessNorm(on bool) {
	p.mu.Lock()
	p.norm = on
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *fakeMusicAudioPlayer) Close() {
	p.mu.Lock()
	p.closed = true
	p.playing = false
	p.mu.Unlock()
}

func (p *fakeMusicAudioPlayer) setEnded(v bool) {
	p.mu.Lock()
	p.ended = v
	if v {
		p.playing = false
	}
	p.mu.Unlock()
}

type fakeMusicAudioTracker struct {
	mu      sync.Mutex
	players []*fakeMusicAudioPlayer
}

func (tr *fakeMusicAudioTracker) open(_ context.Context, rawURL string, _ media.StreamOptions) (neteaseAudioPlayer, error) {
	p := newFakeMusicAudioPlayer(rawURL, 600*time.Second)
	tr.mu.Lock()
	tr.players = append(tr.players, p)
	tr.mu.Unlock()
	return p, nil
}

func (tr *fakeMusicAudioTracker) last() *fakeMusicAudioPlayer {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.players) == 0 {
		return nil
	}
	return tr.players[len(tr.players)-1]
}

func (*fakeMusicAudioPlayer) SetLoop(bool) {}
func (*fakeMusicAudioPlayer) OnEnd(func()) {}
