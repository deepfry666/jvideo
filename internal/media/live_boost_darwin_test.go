//go:build darwin && !ios

package media

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// End to end: a live FLV room through the proxy into AVPlayer, whose loudness
// calls for 2.5 times the sound. The fragments AVPlayer fetches come that much
// louder, its volume stays the user's, and the picture keeps coming.
func TestLiveRoomPlaysAsLoudAsItsLevel(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow integration test in short mode")
	}
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	file := filepath.Join(t.TempDir(), "room.flv")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=128x72:rate=25",
		"-f", "lavfi", "-i", "aevalsrc=0.1*sin(2*PI*997*t)|0.1*sin(2*PI*997*t):s=48000",
		"-t", "30", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "25",
		"-c:a", "aac", "-b:a", "128k", "-f", "flv", file)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// On air: the first second at once, as a CDN's GOP cache, the rest as it is made.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		per := len(data) / 300 // 30 s in 0.1 s steps
		w.Write(data[:10*per])
		w.(http.Flusher).Flush()
		for off := 10 * per; off < len(data); off += per {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			w.Write(data[off:min(off+per, len(data))])
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	l, err := OpenLiveWithOptions(t.Context(), srv.URL+"/live/room.flv", StreamOptions{Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.SetVolume(1)
	l.SetMuted(false)
	l.Play()
	p := l.route.flv
	if p == nil || !p.live {
		t.Fatal("the room is not a live FLV plan")
	}
	audio := &InitTrackMeta{TrackID: 2, Timescale: 48000}
	// latestRMS decodes the sound of the newest fragment.
	latestRMS := func() float64 {
		t.Helper()
		p.mu.Lock()
		seg := p.segs[len(p.segs)-1].data
		p.mu.Unlock()
		samples, err := ParseMoofSegment(seg, audio)
		if err != nil || len(samples) < 8 {
			t.Fatalf("fragment's sound: %d samples, %v", len(samples), err)
		}
		raw := make([][]byte, len(samples))
		for i, s := range samples {
			raw[i] = s.Data
		}
		pcm, err := decodeAAC(aacConfigInfo{sampleRate: 48000, channels: 2, asc: [2]byte{0x11, 0x90}}, raw)
		if err != nil {
			t.Fatal(err)
		}
		var sum float64
		for _, v := range pcm[len(pcm)/4:] { // past the decoder's start
			sum += float64(v) * float64(v)
		}
		return math.Sqrt(sum / float64(len(pcm)-len(pcm)/4))
	}
	play := func(d time.Duration) {
		t.Helper()
		for end := time.Now().Add(d); time.Now().Before(end); {
			if _, err := l.Next(); err != nil {
				t.Fatal(err)
			}
		}
	}
	play(3 * time.Second)
	before := latestRMS()
	p.level.Store(math.Float64bits(2.5))
	play(4 * time.Second)
	after := latestRMS()
	gain := 20 * math.Log10(after/before)
	t.Logf("fragment RMS %.4f as sent, %.4f raised: %+.2f dB", before, after, gain)
	if math.Abs(gain-7.96) > 1 {
		t.Fatalf("%+.2f dB louder, want +7.96", gain)
	}
	// 音量均衡 does not raise it once more, nor does a volume over 100%.
	l.SetLoudnessNorm(true)
	l.SetVolume(0.4)
	if v := settledVolume(l, 0.4); math.Abs(v-0.4) > 1e-6 {
		t.Fatalf("at 40%% AVPlayer is at %.2f", v)
	}
	// AVPlayer now and then drops a volume set on the heels of another, about 1
	// in 1500 with no time between them and none 16 ms apart, as a drag is.
	time.Sleep(50 * time.Millisecond)
	l.SetVolume(2.5)
	if v := settledVolume(l, 1); v != 1 || p.levelGain() != 2.5 {
		t.Fatalf("at 250%% AVPlayer is at %.2f and the room raised %.2f, want 1 and 2.5", v, p.levelGain())
	}
}

// settledVolume is AVPlayer's volume once it reads want, or after 2 s what it
// reads instead: right after a change it may still give the one before.
func settledVolume(l *Live, want float64) float64 {
	v := playerVolume(l)
	for end := time.Now().Add(2 * time.Second); math.Abs(v-want) > 1e-6 && time.Now().Before(end); v = playerVolume(l) {
		time.Sleep(10 * time.Millisecond)
	}
	return v
}

func playerVolume(l *Live) float64 {
	defer autorelease()()
	l.mu.Lock()
	defer l.mu.Unlock()
	return float64(objc.Send[float32](l.player, sel("volume")))
}

// #1289: some rooms send HE-AAC, which goes on as AAC-LC at the sound's own
// rate, from a keyframe on, as loud and in step as the rest.
func TestLiveBoostRaisesHEAAC(t *testing.T) {
	t.Parallel()
	if out, _ := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output(); !bytes.Contains(out, []byte("aac_at")) {
		t.Skip("ffmpeg has no HE-AAC encoder")
	}
	meta, frames := boostFixture(t, "0.05", "-c:a", "aac_at", "-profile:a", "4", "-b:a", "64k")
	if !hasSBR(meta) {
		t.Fatalf("fixture is AAC of rate %d", meta.SampleRateIndex)
	}
	inAt, inRMS, _ := onsetMS(t, meta, frames)
	video := &InitTrackMeta{Codec: "avc", NALLengthSize: 4}
	p := &flvPlan{live: true}
	log := &trackLog{}
	cut, done := boostLive(p, log)
	defer done()
	p.level.Store(math.Float64bits(5))
	for i, f := range frames {
		if i == 5 {
			if _, err := cut.add(flvFrame{video: true, key: true, dts: f.dts}, liveTracks{video, meta}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := cut.add(f, liveTracks{video, meta}); err != nil {
			t.Fatal(err)
		}
	}
	if len(log.metas) != 2 || log.metas[0] != meta || log.metas[1].AudioObjectType != 2 || aacSampleRates[log.metas[1].SampleRateIndex] != 48000 {
		t.Fatalf("the cutter was told of %d configs: %+v", len(log.metas), log.metas)
	}
	at, rms, _ := onsetMS(t, log.metas[1], log.frames[5:])
	gain := 20 * math.Log10(rms/inRMS)
	t.Logf("%+.2f dB, tone at %.2f ms (was %.2f)", gain, at, inAt)
	if math.Abs(gain-13.98) > 0.5 || math.Abs(at-inAt) > 25 {
		t.Error("want +13.98 dB, in step")
	}
}

// trackLog keeps the audio's frames and the configs they came with.
type trackLog struct {
	cutterLog
	metas []*InitTrackMeta
}

func (c *trackLog) add(f flvFrame, d frameReader) (bool, error) {
	if f.video {
		return false, nil
	}
	if _, a := d.tracks(); len(c.metas) == 0 || c.metas[len(c.metas)-1] != a {
		c.metas = append(c.metas, a)
	}
	return c.cutterLog.add(f, d)
}
