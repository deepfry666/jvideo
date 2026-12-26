//go:build windows

package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"
)

// soundClip is a fast-start H.264 and AAC MP4 of about 9 MB, 10 s long.
func soundClip(t *testing.T) []byte {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required to generate a fast-start MP4")
	}
	clip := filepath.Join(t.TempDir(), "clip.mp4")
	if out, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30,noise=alls=60:allf=t",
		"-f", "lavfi", "-i", "sine=f=440:r=48000", "-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "7M",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "-ac", "2", "-movflags", "+faststart", clip).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// pacedCDN serves data by range, at 1.2 MB/s past the preflight's head. Once
// stop closes it sends nothing more.
func pacedCDN(t *testing.T, data []byte, stop <-chan struct{}) *httptest.Server {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, to, _, _ := parseSingleByteRange(r.Header.Get("Range"), int64(len(data)))
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.FormatInt(to-from+1, 10))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		const chunk = 32 << 10
		for ; from <= to; from += chunk {
			if from >= vodHeadCacheSize {
				select {
				case <-r.Context().Done():
					return
				case <-stop:
					<-r.Context().Done()
					return
				case <-time.After(chunk * time.Second / 1_200_000):
				}
			}
			if _, err := w.Write(data[from:min(from+chunk, to+1)]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(cdn.Close)
	return cdn
}

// The IStream answers through its vtable as COM calls it. Unlike the tests
// below, this one needs no ffmpeg (Jvideo).
func TestMP4StreamCOMContract(t *testing.T) {
	if size, clsid := unsafe.Sizeof(statStg{}), unsafe.Offsetof(statStg{}.clsid); size != 80 || clsid != 56 {
		t.Fatalf("STATSTG is %d bytes with its clsid at %d, want 80 and 56", size, clsid)
	}
	data, _ := mp4SplitFixture("mp4a", false, 2*vodHeadCacheSize)
	_, cdn := newCountingCDN(t, data)
	_, route := openMP4SplitTestRoute(t, cdn)
	stream := newMP4Stream(route.mp4)
	obj := mp4StreamAt(stream)

	for _, iid := range []*mfGUID{&iidIUnknown, &iidISequentialStream, &iidIStream} {
		var got uintptr
		if hr := mfCall(stream, vtQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&got))); hr != 0 || got != stream {
			t.Fatalf("QueryInterface(%v) = %#x, %#x", *iid, hr, got)
		}
		if n := obj.refs.Load(); n != 2 {
			t.Fatalf("%d references after QueryInterface, want 2", n)
		}
		mfRelease(&got)
	}
	other := uintptr(1)
	if hr := mfCall(stream, vtQueryInterface, uintptr(unsafe.Pointer(&iidIMFAttributes)), uintptr(unsafe.Pointer(&other))); uint32(hr) != comNoInterface || other != 0 {
		t.Fatalf("QueryInterface for another interface = %#x, %#x", hr, other)
	}
	if hr := mfCall(stream, vtQueryInterface, uintptr(unsafe.Pointer(&iidIStream)), 0); uint32(hr) != comPointer {
		t.Fatalf("QueryInterface into nothing = %#x", hr)
	}

	var stat statStg
	if hr := mfCall(stream, mp4StreamSlotStat, uintptr(unsafe.Pointer(&stat)), 1); hr != 0 || stat.typ != stgTypeStream || stat.size != uint64(len(data)) {
		t.Fatalf("Stat = %#x, %+v", hr, stat)
	}
	seek := func(offset int64, whence uintptr) int64 {
		t.Helper()
		at := int64(-1)
		if hr := mfCall(stream, 5, uintptr(offset), whence, uintptr(unsafe.Pointer(&at))); hr != 0 {
			t.Fatalf("Seek(%d, %d) = %#x", offset, whence, hr)
		}
		return at
	}
	read := func(want int, wantHR uintptr) []byte {
		t.Helper()
		buf, n := make([]byte, 4096), uint32(0)
		// The size is a ULONG: the register's upper half is not COM's to clear.
		hr := mfCall(stream, 3, uintptr(unsafe.Pointer(&buf[0])), 1<<32|uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
		if hr != wantHR || int(n) != want {
			t.Fatalf("Read = %#x, %d bytes, want %#x, %d", hr, n, wantHR, want)
		}
		return buf[:n]
	}
	at := vodHeadCacheSize - 1000 // across the head's end
	if got := seek(int64(at), 0); got != int64(at) {
		t.Fatalf("Seek to %d went to %d", at, got)
	}
	if got := read(4096, 0); !bytes.Equal(got, data[at:at+4096]) {
		t.Fatal("wrong bytes")
	}
	if got := seek(-96, 1); got != int64(at+4000) {
		t.Fatalf("Seek back went to %d", got)
	}
	if got := seek(-100, 2); got != int64(len(data)-100) {
		t.Fatalf("Seek from the end went to %d", got)
	}
	if got := read(100, comFalse); !bytes.Equal(got, data[len(data)-100:]) {
		t.Fatal("wrong bytes at the end")
	}
	read(0, comFalse)

	route.mp4.stop()
	seek(int64(vodHeadCacheSize), 0)
	read(0, stgReadFault)

	ctx := obj.r.ctx
	if n := mfCall(stream, vtRelease); n != 0 {
		t.Fatalf("%d references left", n)
	}
	if _, held := mp4Streams.Load(obj); held || ctx.Err() == nil {
		t.Fatal("the released stream is still held")
	}
}

// The first of the sound comes with its own bytes, not after the megabytes
// Media Foundation reads of a URL first (#1501), and is the same sound.
func TestMP4SplitSoundStartsInProcess(t *testing.T) {
	data := soundClip(t)
	open := func(inProcess bool) (time.Duration, []float32) {
		_, route := openMP4SplitTestRoute(t, pacedCDN(t, data, nil))
		route.mp4.active.Store(true)
		source := route.playerURL
		source = source[:len(source)-len("stream.mp4")] + mp4SplitAudio
		ensureMTAAnchor()
		began := time.Now()
		var dec *AudioDecoder
		var err error
		if inProcess {
			dec, err = openAudioReader(source, func() (uintptr, error) { return createMP4SplitReader(route.mp4) })
		} else {
			dec, err = openAudioDecoder(source)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer dec.Close()
		pcm := make([]float32, 2*sampleRate)
		var took time.Duration
		for n := 0; n < len(pcm); {
			got, err := dec.Read(pcm[n:])
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				took = time.Since(began)
			}
			n += got
		}
		return took, pcm
	}
	overHTTP, http := open(false)
	inProcess, own := open(true)
	t.Logf("first sound after %v over HTTP, %v in process", overHTTP, inProcess)
	if inProcess >= overHTTP {
		t.Error("no sooner in process")
	}
	for i := range http {
		if d := http[i] - own[i]; d > 1e-4 || d < -1e-4 {
			t.Fatalf("sample %d: %v over HTTP, %v in process", i, http[i], own[i])
		}
	}
}

// A sound that waits for the CDN holds up no other one's reads, which come on
// the same Media Foundation threads, and ends as the split does.
func TestMP4SplitSoundWaitsAlone(t *testing.T) {
	data := soundClip(t)
	stop := make(chan struct{})
	close(stop)
	_, stuck := openMP4SplitTestRoute(t, pacedCDN(t, data, stop))
	_, fine := openMP4SplitTestRoute(t, pacedCDN(t, data, nil))
	ensureMTAAnchor()
	read := func(s *mp4Split) error {
		dec, err := openAudioReader("", func() (uintptr, error) { return createMP4SplitReader(s) })
		if err != nil {
			return err
		}
		defer dec.Close()
		_, err = dec.Read(make([]float32, 2*sampleRate))
		return err
	}
	const n = 8
	waiting := make(chan error, n)
	for range n {
		go func() { waiting <- read(stuck.mp4) }()
	}
	time.Sleep(300 * time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- read(fine.mp4) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waited for another sound's CDN")
	}
	stuck.mp4.stop()
	for range n {
		select {
		case err := <-waiting:
			if err == nil {
				t.Fatal("decoded sound the CDN never sent")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a read outlived the split")
		}
	}
	left := 0
	mp4Streams.Range(func(k, _ any) bool {
		if k.(*mp4Stream).r.split == stuck.mp4 {
			left++
		}
		return true
	})
	if left > 0 {
		t.Fatalf("%d streams never released", left)
	}
}

// A decoder that hangs gives way to the native player, and is closed when it
// answers after all.
func TestMP4SplitOpenLeavesAHungDecoder(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 2*vodHeadCacheSize)
	_, cdn := newCountingCDN(t, data)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	oldTimeout, oldOpen := mp4SplitOpenTimeout, openMP4SplitSound
	t.Cleanup(func() { mp4SplitOpenTimeout, openMP4SplitSound = oldTimeout, oldOpen })
	mp4SplitOpenTimeout = 50 * time.Millisecond
	answer, closed := make(chan struct{}), make(chan struct{})
	openMP4SplitSound = func(string, *mp4Split) *mp4Sound {
		<-answer
		return &mp4Sound{AudioDecoder: &AudioDecoder{closed: true}, onClose: func() { close(closed) }}
	}
	base := proxyURL[:len(proxyURL)-len("stream.mp4")]
	if l := openMP4Split(context.Background(), proxyURL, base, func() {}, StreamOptions{}, route.mp4); l != nil {
		t.Fatal("opened without its sound")
	}
	if route.mp4.playCtx.Err() == nil {
		t.Fatal("the split still answers for stream.mp4")
	}
	close(answer)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the late decoder was not closed")
	}
}

type slowWriter struct{ http.ResponseWriter }

func (w slowWriter) Write(p []byte) (int, error) {
	time.Sleep(50 * time.Millisecond)
	return w.ResponseWriter.Write(p)
}

// Reading the rest of a preloaded video's index leaves its connection for the
// video (#1501).
func TestFinishPreloadedMP4KeepsItsConnection(t *testing.T) {
	old := splitAudioSupported
	splitAudioSupported = true
	t.Cleanup(func() { splitAudioSupported = old })
	data, _ := longMoovMP4(3 << 20)
	cdn, srv := newCountingCDN(t, data)
	// The preload's head comes at a pace that leaves the index for later.
	fast, slow := srv.Config.Handler, true
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow {
			slow, w = false, slowWriter{w}
		}
		fast.ServeHTTP(w, r)
	})
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: srv.Client()}
	proxyURL, release, err := proxy.registerOptions(t.Context(), srv.URL+"/video.mp4", StreamOptions{SplitMP4Audio: true}.forPreload(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	route := proxy.routeOf(proxyURL)
	if route.mp4 != nil {
		t.Fatal("the preload read the whole index")
	}
	ctx, cancel := context.WithCancel(t.Context())
	route.finishPreloadedMP4(ctx)
	cancel()
	if route.mp4 == nil {
		t.Fatal("not split")
	}
	cdn.take()
	route.mp4.active.Store(true)
	r := &mp4SplitReader{split: route.mp4, ctx: t.Context()}
	at := len(route.mp4.head)
	got := make([]byte, 5000)
	if _, err := r.Seek(int64(at), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(got); err != nil && !errors.Is(err, context.Canceled) || !bytes.Equal(got, data[at:at+len(got)]) {
		t.Fatalf("wrong bytes after the index: %v", err)
	}
	if ranges, _ := cdn.take(); len(ranges) != 0 {
		t.Fatalf("asked the CDN again: %q", ranges)
	}
}
