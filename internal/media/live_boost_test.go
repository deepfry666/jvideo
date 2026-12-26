//go:build (darwin && !ios) || windows

package media

import (
	"bytes"
	"errors"
	"math"
	"os/exec"
	"strings"
	"testing"
)

// cutterLog is the cutter after the boost: it keeps what it is given.
type cutterLog struct {
	frames []flvFrame
	broken int
}

func (c *cutterLog) add(f flvFrame, _ frameReader) (bool, error) {
	c.frames = append(c.frames, f)
	return false, nil
}

func (c *cutterLog) broke() { c.broken++ }

type audioTracks struct{ a *InitTrackMeta }

func (t audioTracks) next() (flvFrame, error)               { panic("not read") }
func (t audioTracks) tracks() (video, audio *InitTrackMeta) { return nil, t.a }

// boostFixture is ffmpeg's AAC-LC of 3 s, 48 kHz stereo: silence, then from
// 1.000 s a 997 Hz tone at amp, as a live stream's frames, 1024 samples apart.
func boostFixture(t *testing.T, amp string, encoder ...string) (*InitTrackMeta, []flvFrame) {
	t.Helper()
	if encoder == nil {
		encoder = []string{"-c:a", "aac", "-b:a", "192k"}
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	tone := "if(gte(t\\,1)\\," + amp + "*sin(2*PI*997*t)\\,0)"
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", "aevalsrc=" + tone + "|" + tone + ":s=48000:d=3"}, encoder...)
	flv, err := exec.Command("ffmpeg", append(args, "-f", "flv", "pipe:1")...).Output()
	if err != nil {
		t.Fatalf("ffmpeg: %v", err)
	}
	d, err := openFLVReader(bytes.NewReader(flv))
	if err != nil {
		t.Fatal(err)
	}
	var frames []flvFrame
	for {
		f, err := d.next()
		if err != nil {
			break
		}
		frames = append(frames, f)
	}
	_, meta := d.tracks()
	if meta == nil || len(frames) < 50 {
		t.Fatalf("%d frames of AAC", len(frames))
	}
	return meta, frames
}

// onsetMS decodes frames as one stream and returns when the tone starts, on
// the frames' own clock, and the tone's RMS and peak after it.
func onsetMS(t *testing.T, meta *InitTrackMeta, frames []flvFrame) (at, rms, peak float64) {
	t.Helper()
	asc := [2]byte{mpeg4ObjectAACLC<<3 | meta.SampleRateIndex>>1, meta.SampleRateIndex<<7 | meta.ChannelConfig<<3}
	codec, _, err := newAACCodec(asc, 48000, 2, hasSBR(meta))
	if err != nil {
		t.Fatal(err)
	}
	defer codec.dispose()
	var pcm []float32
	for _, f := range frames {
		got, err := codec.decode(f.data)
		if err != nil {
			t.Fatal(err)
		}
		pcm = append(pcm, got...)
	}
	onset := -1
	for i := 0; i < len(pcm); i += 2 {
		if math.Abs(float64(pcm[i])) > 0.02 {
			onset = i / 2
			break
		}
	}
	if onset < 0 {
		t.Fatal("no tone decoded")
	}
	var sum float64
	n := 0
	for i := 2 * (onset + 4800); i < len(pcm)-2*4800; i += 2 { // its steady middle
		v := float64(pcm[i])
		sum += v * v
		peak = max(peak, math.Abs(v))
		n++
	}
	return float64(frames[0].dts) + float64(onset)*1000/48000, math.Sqrt(sum / float64(n)), peak
}

// #778: the boost raises the sound by its gain, keeps each packet at the time
// of the sound it holds, so the tone starts when it did, and passes the
// sound untouched until a boost is asked for.
func TestLiveBoostRaisesAACInStep(t *testing.T) {
	t.Parallel()
	meta, frames := boostFixture(t, "0.1")
	inAt, inRMS, _ := onsetMS(t, meta, frames)
	tracks := audioTracks{meta}

	for _, tc := range []struct {
		name   string
		from   int // the frame the boost is asked for at
		boost  float64
		gainDB float64
	}{
		{"untouched", 0, 1, 0},
		{"from the start", 0, 2, 6.02},
		{"asked for mid-stream", 30, 2, 6.02},
		{"300%", 0, 3, 9.54},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &flvPlan{live: true}
			log := &cutterLog{}
			cut, done := boostLive(p, log)
			defer done()
			for i, f := range frames {
				if i == tc.from {
					p.level.Store(math.Float64bits(tc.boost))
				}
				if _, err := cut.add(f, tracks); err != nil {
					t.Fatal(err)
				}
			}
			out := log.frames
			if tc.boost <= 1 {
				if len(out) != len(frames) || &out[10].data[0] != &frames[10].data[0] {
					t.Fatalf("passed %d of %d frames, or not as they were", len(out), len(frames))
				}
				return
			}
			for i := 1; i < len(out); i++ {
				if d := out[i].dts - out[i-1].dts; d <= 0 || d > 23 {
					t.Fatalf("frame %d at %d ms after %d ms: the sound's times break", i, out[i].dts, out[i-1].dts)
				}
			}
			at, rms, peak := onsetMS(t, meta, out)
			gain := 20 * math.Log10(rms/inRMS)
			t.Logf("%d frames in, %d out; tone at %.2f ms (was %.2f), %+.2f dB, peak %.3f", len(frames), len(out), at, inAt, gain, peak)
			if math.Abs(at-inAt) > 2 {
				t.Errorf("tone starts at %.2f ms, was %.2f: the sound left the picture", at, inAt)
			}
			if math.Abs(gain-tc.gainDB) > 0.5 {
				t.Errorf("gain %+.2f dB, want %+.2f", gain, tc.gainDB)
			}
			if peak > loudnessLimiterMax {
				t.Errorf("peak %.3f past the limiter", peak)
			}
		})
	}
}

// #778: a loud stream at 300% is held under full scale, re-encoded and all,
// so turning it up never clips.
func TestLiveBoostLimitsLoudAAC(t *testing.T) {
	t.Parallel()
	meta, frames := boostFixture(t, "0.8")
	p := &flvPlan{live: true}
	p.level.Store(math.Float64bits(3))
	log := &cutterLog{}
	cut, done := boostLive(p, log)
	defer done()
	for _, f := range frames {
		if _, err := cut.add(f, audioTracks{meta}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, peak := onsetMS(t, meta, log.frames)
	t.Logf("0.8 at 300%%: peak %.3f", peak)
	if peak >= 1 {
		t.Fatalf("peak %.3f: clipped", peak)
	}
}

// #778: a room that reconnects while boosted starts its new connection's
// sound afresh, boosted as before.
func TestLiveBoostAcrossReconnect(t *testing.T) {
	t.Parallel()
	meta, frames := boostFixture(t, "0.1")
	_, inRMS, _ := onsetMS(t, meta, frames)
	p := &flvPlan{live: true}
	p.level.Store(math.Float64bits(2))
	log := &cutterLog{}
	cut, done := boostLive(p, log)
	defer done()
	for i, f := range frames {
		if i == 40 {
			cut.broke()
		}
		if _, err := cut.add(f, audioTracks{meta}); err != nil {
			t.Fatal(err)
		}
	}
	if log.broken != 1 {
		t.Fatalf("the cutter saw %d breaks, want 1", log.broken)
	}
	var after []flvFrame
	for _, f := range log.frames {
		if f.dts >= frames[40].dts {
			after = append(after, f)
		}
	}
	_, rms, _ := onsetMS(t, meta, after)
	if g := 20 * math.Log10(rms/inRMS); math.Abs(g-6.02) > 0.5 {
		t.Fatalf("after the reconnect %+.2f dB, want +6.02", g)
	}
}

// #1289: a room whose SEI tells it is quiet plays as loud as on the web, in
// step with its picture, and one 2 dB off passes untouched.
func TestLiveBoostRaisesAQuietRoom(t *testing.T) {
	t.Parallel()
	meta, frames := boostFixture(t, "0.02")
	inAt, inRMS, _ := onsetMS(t, meta, frames)
	video := &InitTrackMeta{Codec: "avc", NALLengthSize: 4}
	for _, tc := range []struct {
		lufs   string
		gainDB float64
	}{{"-35.3", 20}, {"-17.3", 0}} {
		p := &flvPlan{live: true}
		log := &cutterLog{}
		cut, done := boostLive(p, log)
		defer done()
		p.hearLevel(flvFrame{video: true, data: levelSEI("avc", `{"loudness":{"windowLoudness":`+tc.lufs+`}}`)}, liveTracks{video, meta})
		for _, f := range frames {
			if _, err := cut.add(f, liveTracks{video, meta}); err != nil {
				t.Fatal(err)
			}
		}
		if tc.gainDB == 0 {
			if len(log.frames) != len(frames) || &log.frames[10].data[0] != &frames[10].data[0] {
				t.Errorf("%s LUFS: the sound was encoded again", tc.lufs)
			}
			continue
		}
		at, rms, peak := onsetMS(t, meta, log.frames)
		gain := 20 * math.Log10(rms/inRMS)
		t.Logf("%s LUFS: %+.2f dB, peak %.3f, tone at %.2f ms (was %.2f)", tc.lufs, gain, peak, at, inAt)
		if math.Abs(gain-tc.gainDB) > 0.5 || math.Abs(at-inAt) > 25 {
			t.Errorf("want %+.2f dB, in step", tc.gainDB)
		}
	}
}

// brokenCodec is one whose sound stops: with an error, or without a word.
type brokenCodec struct {
	err      error
	disposed bool
}

func (c *brokenCodec) decode([]byte) ([]float32, error)   { return nil, c.err }
func (c *brokenCodec) encode([]float32) ([][]byte, error) { return nil, nil }
func (c *brokenCodec) dispose()                           { c.disposed = true }

// A codec that fails, or only falls silent, gives way to the sound as sent:
// the room is never left without any (Jvideo).
func TestLiveBoostFailsToTheSoundAsSent(t *testing.T) {
	t.Parallel()
	meta := &InitTrackMeta{Codec: "aac", AudioObjectType: 2, SampleRateIndex: 3, ChannelConfig: 2}
	for name, tc := range map[string]struct {
		err  error
		lost int
	}{"error": {errors.New("broken"), 0}, "silent": {nil, boostDryMax}} {
		t.Run(name, func(t *testing.T) {
			p := &flvPlan{live: true}
			p.level.Store(math.Float64bits(5))
			codec, log := &brokenCodec{err: tc.err}, &cutterLog{}
			b := &liveBoost{next: log, p: p, codec: &boostCodec{aacCodec: codec, meta: meta, channels: 2}}
			const n = 40
			for i := range n {
				if _, err := b.add(flvFrame{dts: int64(i), data: []byte{byte(i)}}, audioTracks{meta}); err != nil {
					t.Fatal(err)
				}
			}
			if len(log.frames) != n-tc.lost || log.frames[0].data[0] != byte(tc.lost) {
				t.Errorf("%d of %d frames went on as sent, want all but %d", len(log.frames), n, tc.lost)
			}
			if !codec.disposed || b.codec != nil {
				t.Error("the codec was not let go of")
			}
		})
	}
	// One the codecs do not take passes from the start.
	p, log := &flvPlan{live: true}, &cutterLog{}
	p.level.Store(math.Float64bits(5))
	cut, done := boostLive(p, log)
	defer done()
	surround := *meta
	surround.ChannelConfig = 6
	if _, err := cut.add(flvFrame{data: []byte{1}}, audioTracks{&surround}); err != nil || len(log.frames) != 1 {
		t.Errorf("5.1 sound: %d frames, %v", len(log.frames), err)
	}
}

// A reference level is out before the decoder has the frame, and still in the
// one that plays if the boost fails (#284).
func TestReferenceLevelDropsFromEachFrame(t *testing.T) {
	t.Parallel()
	frame := func() []byte { // ID_FIL of 2 bytes: a dynamic range of level 64, then ID_END
		var bits []byte
		put := func(v, n int) {
			for i := n - 1; i >= 0; i-- {
				bits = append(bits, byte(v>>i&1))
			}
		}
		put(6, 3)
		put(3, 4)
		put(aacDynamicRange, 4)
		put(0b0001, 4) // no PCE, no exclusions, no bands, a level
		put(64, 7)
		put(0, 1)
		put(0, 8) // the one band's gain
		put(7, 3)
		out := make([]byte, (len(bits)+7)/8)
		for i, b := range bits {
			out[i/8] |= b << (7 - i%8)
		}
		return out
	}
	if _, level := aacLevelAt(frame()); level != 64 {
		t.Fatalf("the fixture tells %d", level)
	}
	var r referenceLevel
	for i := range 10 {
		data := frame()
		_, level := aacLevelAt(r.drop(data))
		if want := i == 0; (level >= 0) != want {
			t.Errorf("frame %d reaches the decoder with level %d", i, level)
		}
		if _, level := aacLevelAt(data); level != 64 {
			t.Errorf("frame %d was changed in place", i)
		}
	}
}

// The system's encoder and decoder through the whole stage, on sound the
// encoder made, so that it needs no ffmpeg, which Windows' CI has not (Jvideo).
func TestLiveBoostOnTheSystemsCodecs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		rate   uint8
		hz, ch uint32
	}{{"48 kHz stereo", 3, 48000, 2}, {"44.1 kHz stereo", 4, 44100, 2}, {"48 kHz mono", 3, 48000, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			meta := &InitTrackMeta{Codec: "aac", AudioObjectType: 2, SampleRateIndex: tc.rate, ChannelConfig: uint8(tc.ch), Timescale: 1000}
			asc := [2]byte{mpeg4ObjectAACLC<<3 | tc.rate>>1, tc.rate<<7 | uint8(tc.ch)<<3}
			open := func() aacCodec {
				c, _, err := newAACCodec(asc, tc.hz, tc.ch, false)
				if err != nil && strings.Contains(err.Error(), "encoder's type") {
					t.Fatal(err) // it is there, and turned our settings down
				} else if err != nil {
					t.Skipf("no AAC of the system's: %v", err)
				}
				return c
			}
			enc := open()
			defer enc.dispose()
			var frames []flvFrame
			for i := range 100 {
				pcm := make([]float32, 0, aacFrameSamples*tc.ch)
				for k := range aacFrameSamples {
					v := float32(0.02 * math.Sin(2*math.Pi*997*float64(i*aacFrameSamples+k)/float64(tc.hz)))
					for range tc.ch {
						pcm = append(pcm, v)
					}
				}
				packets, err := enc.encode(pcm)
				if err != nil {
					t.Fatal(err)
				}
				for _, data := range packets {
					ts := int64(math.Round(float64(len(frames)) * aacFrameSamples * 1000 / float64(tc.hz)))
					frames = append(frames, flvFrame{dts: ts, pts: ts, data: data})
				}
			}
			rms := func(frames []flvFrame) float64 {
				dec := open()
				defer dec.dispose()
				var sum float64
				n := 0
				for i, f := range frames {
					pcm, err := dec.decode(f.data)
					if err != nil {
						t.Fatal(err)
					}
					if i < 20 || i >= 70 { // its steady middle
						continue
					}
					for _, v := range pcm {
						sum += float64(v) * float64(v)
						n++
					}
				}
				return math.Sqrt(sum / float64(max(n, 1)))
			}
			p, log := &flvPlan{live: true}, &cutterLog{}
			p.level.Store(math.Float64bits(5))
			cut, done := boostLive(p, log)
			defer done()
			for _, f := range frames {
				if _, err := cut.add(f, audioTracks{meta}); err != nil {
					t.Fatal(err)
				}
			}
			if cut.(*liveBoost).codec == nil {
				t.Fatal("the boost gave up")
			}
			if len(frames) < 90 || len(log.frames) < len(frames)-5 {
				t.Fatalf("%d frames in, %d out", len(frames), len(log.frames))
			}
			in, out := rms(frames), rms(log.frames)
			if gain := 20 * math.Log10(out/in); math.Abs(gain-13.98) > 0.5 || math.Abs(in-0.02/math.Sqrt2) > 0.001 {
				t.Errorf("RMS %.4f to %.4f, %+.2f dB; want %.4f and +13.98 dB", in, out, gain, 0.02/math.Sqrt2)
			}
		})
	}
}
