//go:build (darwin && !ios) || windows

package media

import (
	"bytes"
	"fmt"
	"math"
	"math/bits"
)

// A live stream's sound over full volume on macOS and Windows, as its room is
// quiet (live_level.go, #309). AVPlayer's volume and Media Foundation's stop at
// 1, and AVPlayer runs no audio tap on HLS, which every proxied live stream is.
// Once a gain is called for, the stream's AAC goes through the system's codecs
// on its way to the segments: decoded, boosted under the levelling's peak
// limiter, encoded again, each packet at the time of the sound it holds, so the
// picture stays in step. Until then, and once any step of it fails, the sound
// passes untouched. The player's own volume still does 0–1, at once.
//
// Upstream also boosts here by a volume over 100% (its #778), which Jvideo's
// live streams do not take.

const (
	mpeg4ObjectAACLC = 2

	// boostPreroll is the frames the decoder starts on before the first it
	// boosts, for the overlap that frame's sound is made with.
	boostPreroll = 2

	// liveLevelStart is the least gain a room's own loudness has its sound
	// encoded again for: 3 dB.
	liveLevelStart = 1.41

	// boostDryMax is the frames in a row that may give no packet, for the
	// codecs' delay, before the sound goes on untouched: under half a second.
	boostDryMax = 16
)

// aacCodec is the system's AAC decoder and AAC-LC encoder, on interleaved PCM.
type aacCodec interface {
	// decode returns data's sound, which the decoder may hold back for frames
	// it has yet to see.
	decode(data []byte) ([]float32, error)
	// encode takes pcm and returns the packets it completed.
	encode(pcm []float32) ([][]byte, error)
	dispose()
}

// liveBoost is the stage between a live stream's frames and its cutter.
type liveBoost struct {
	next   liveCutter
	p      *flvPlan
	codec  *boostCodec // nil while the sound passes untouched
	recent []flvFrame  // the latest frames passed, for the decoder to start on
	failed bool        // the codec would not start on this connection's sound
}

func boostLive(p *flvPlan, cut liveCutter) (liveCutter, func()) {
	b := &liveBoost{next: cut, p: p}
	return b, b.close
}

func (b *liveBoost) add(f flvFrame, d frameReader) (bool, error) {
	// HE-AAC goes on as AAC-LC, of a config of its own, which the cutter takes
	// up at a keyframe only.
	if _, a := d.tracks(); b.codec == nil && !b.failed && a != nil && (f.video && f.key || !f.video && !hasSBR(a)) {
		b.start(a)
	}
	if b.codec != nil {
		d = boostedTracks{d, b.codec.meta}
	}
	if f.video {
		return b.next.add(f, d)
	}
	if b.codec == nil {
		b.recent = append(b.recent, f)
		if len(b.recent) > boostPreroll {
			b.recent = b.recent[1:]
		}
		return b.next.add(f, d)
	}
	out, err := b.codec.process(f, b.p.levelGain())
	if err != nil {
		VideoDiagf("live boost: %v; the sound goes on untouched", err)
		b.close()
		b.failed = true
		return b.next.add(f, d)
	}
	var ended bool
	for _, g := range out {
		e, err := b.next.add(g, d)
		ended = ended || e
		if err != nil {
			return ended, err
		}
	}
	return ended, nil
}

// start readies the codec for a's sound, once it is to be louder.
func (b *liveBoost) start(a *InitTrackMeta) {
	if b.p.levelGain() < liveLevelStart {
		return
	}
	c, err := newBoostCodec(a)
	if err != nil {
		VideoDiagf("live boost: %v; the sound stays as sent", err)
		b.failed = true
		return
	}
	for _, r := range b.recent {
		_, _ = c.decode(c.ref.drop(r.data)) // process meets the same error
	}
	b.codec = c
}

// boostedTracks is a stream whose sound is in audio's config.
type boostedTracks struct {
	frameReader
	audio *InitTrackMeta
}

func (t boostedTracks) tracks() (video, audio *InitTrackMeta) {
	video, _ = t.frameReader.tracks()
	return video, t.audio
}

// hasSBR tells HE-AAC, whose config is of the AAC-LC under it, at half the
// rate of the sound. AAC-LC of so low a rate is taken for it too, and comes out
// the same but for the rate.
func hasSBR(a *InitTrackMeta) bool {
	return int(a.SampleRateIndex) < len(aacSampleRates) && aacSampleRates[a.SampleRateIndex] <= 24000
}

// broke starts the next connection passing its sound, as a new stream:
// its times start over, and its config may differ.
func (b *liveBoost) broke() {
	b.close()
	b.recent, b.failed = b.recent[:0], false
	b.next.broke()
}

func (b *liveBoost) close() {
	if b.codec != nil {
		b.codec.dispose()
		b.codec = nil
	}
}

// boostCodec decodes, boosts and encodes one connection's AAC.
type boostCodec struct {
	aacCodec
	meta      *InitTrackMeta // what it encodes: the stream's own for AAC-LC
	channels  int
	frame     int64 // the sound of a packet decoded, at rate
	rate      float64
	prime     int64 // the encoder's leading frames: packet k holds input from k*1024-prime
	proc      LoudnessProcessor
	times     []int64 // ms of the frames whose sound the encoder took, from frame first on
	first     int64
	packets   int64 // the encoder's packets so far
	frameMS   float64
	lastStamp int64
	ref       referenceLevel
	dry       int // frames in a row that gave no packet
}

// referenceLevel takes the program reference level out of frames on their way
// to the decoder, as the cutter does too late for it (dropAACReferenceLevel):
// Windows' decoder turns the sound down by it (#284).
type referenceLevel struct{ had uint8 } // whether each of the last frames told one, a bit each

// drop returns data without its level, in a copy: data is what plays if the
// boost fails. One that the frames before have none of is a spectrum that looks
// like it (aacLevelAt), and stays.
func (r *referenceLevel) drop(data []byte) []byte {
	at, level := aacLevelAt(data)
	r.had <<= 1
	if level < 0 {
		return data
	}
	r.had |= 1
	if bits.OnesCount8(r.had&7) < 2 {
		return data
	}
	out := bytes.Clone(data)
	for bit := at; bit < at+4; bit++ { // EXT_FILL
		out[bit/8] &^= 0x80 >> (bit % 8)
	}
	return out
}

func newBoostCodec(a *InitTrackMeta) (*boostCodec, error) {
	if a == nil || a.Codec != "aac" || a.ChannelConfig < 1 || a.ChannelConfig > 2 || a.SampleRateIndex > 11 {
		return nil, fmt.Errorf("not AAC mono or stereo")
	}
	rate, frame, sbr := aacSampleRates[a.SampleRateIndex], int64(aacFrameSamples), hasSBR(a)
	if !sbr && (a.AudioObjectType == 5 || a.AudioObjectType == 29) {
		return nil, fmt.Errorf("HE-AAC over %d Hz", rate)
	}
	asc := [2]byte{mpeg4ObjectAACLC<<3 | a.SampleRateIndex>>1, a.SampleRateIndex<<7 | a.ChannelConfig<<3}
	if sbr {
		twice := *a
		twice.AudioObjectType = mpeg4ObjectAACLC
		twice.SampleRateIndex -= 3 // the table's rates double every three
		a, rate, frame = &twice, 2*rate, 2*frame
	}
	codec, prime, err := newAACCodec(asc, rate, uint32(a.ChannelConfig), sbr)
	if err != nil {
		return nil, err
	}
	c := &boostCodec{aacCodec: codec, meta: a, channels: int(a.ChannelConfig), frame: frame, rate: float64(rate), prime: prime,
		frameMS: float64(frame) * 1000 / float64(rate), lastStamp: math.MinInt64}
	c.proc.Reset(c.rate, c.channels, LoudnessMeta{})
	return c, nil
}

// process takes f's sound at boost and returns the packets the encoder gave,
// each at the time of the sound it holds. It fails once they stop coming, so
// that a codec that says nothing of its trouble leaves no room without sound.
func (c *boostCodec) process(f flvFrame, boost float64) ([]flvFrame, error) {
	out, err := c.recode(f, boost)
	if len(out) > 0 {
		c.dry = 0
	} else if c.dry++; err == nil && c.dry > boostDryMax {
		err = fmt.Errorf("no sound out of %d frames", c.dry)
	}
	return out, err
}

func (c *boostCodec) recode(f flvFrame, boost float64) ([]flvFrame, error) {
	pcm, err := c.decode(c.ref.drop(f.data))
	frames := len(pcm) / c.channels
	if err != nil || frames == 0 {
		return nil, err
	}
	c.times = append(c.times, f.dts)
	c.proc.BoostInterleaved(pcm, frames, c.channels, boost)
	packets, err := c.encode(pcm)
	if err != nil {
		return nil, err
	}
	var out []flvFrame
	for _, data := range packets {
		k := c.packets
		c.packets++
		if ts, ok := c.stamp(k); ok {
			out = append(out, flvFrame{dts: ts, pts: ts, data: data})
		}
	}
	return out, nil
}

// stamp is the time, in ms, of encoder packet k: that of the input frame its
// first sample came from, and how far into it. Priming that holds no input
// gets none.
func (c *boostCodec) stamp(k int64) (int64, bool) {
	s := k*aacFrameSamples - c.prime
	j := s / c.frame
	if s < 0 && s%c.frame != 0 {
		j--
	}
	off := float64(s - j*c.frame)
	var at float64
	switch {
	case j < -1:
		return 0, false
	case j == -1:
		at = float64(c.times[0]) - c.frameMS
	default:
		i := j - c.first
		if i < 0 || i >= int64(len(c.times)) {
			return 0, false
		}
		at = float64(c.times[i])
		if i > 0 { // the times before this packet's frame are done with
			c.times, c.first = c.times[i:], j
		}
	}
	ts := int64(math.Round(at + off*1000/c.rate))
	if ts <= c.lastStamp {
		ts = c.lastStamp + 1
	}
	c.lastStamp = ts
	return ts, true
}
