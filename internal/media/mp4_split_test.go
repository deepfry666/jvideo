package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The player needs bytes just past the probe while the rest of the first
// 2 MiB block is still in flight. Both tracks must see those bytes.
func TestMP4SplitStartsOnPreflightConnection(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 3<<20)
	var hits atomic.Int32
	gate := make(chan struct{})
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		from, to := 0, len(data)-1
		if r.Header.Get("Range") != "bytes=0-" {
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
		w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
		w.WriteHeader(http.StatusPartialContent)
		cut := min(to+1, vodHeadCacheSize+(64<<10))
		w.Write(data[from:cut])
		w.(http.Flusher).Flush()
		select {
		case <-gate:
			w.Write(data[cut : to+1])
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")
	// Bound the old implementation's wait so the failing run also finishes.
	timer := time.AfterFunc(500*time.Millisecond, func() { close(gate) })
	defer func() {
		if timer.Stop() {
			close(gate)
		}
	}()
	start := time.Now()
	for _, leaf := range []string{mp4SplitVideo, mp4SplitAudio} {
		if got := readMP4ProxyRange(t, base+leaf, vodHeadCacheSize, vodHeadCacheSize+4095); !bytes.Equal(got, data[vodHeadCacheSize:vodHeadCacheSize+4096]) {
			t.Fatal("wrong startup bytes")
		}
	}
	t.Logf("both track reads in %v, upstream requests %d", time.Since(start), hits.Load())
	select {
	case <-gate:
		t.Error("first samples waited for the entire block")
	default:
	}
	if hits.Load() != 1 {
		t.Error("did not continue the preflight response")
	}
}

func TestSlowMP4PlaysMuxedOverOneContinuousResponse(t *testing.T) {
	t.Run("cold", func(t *testing.T) { testSlowMP4(t, false) })
	t.Run("preloaded fallback", func(t *testing.T) { testSlowMP4(t, true) })
}

func testSlowMP4(t *testing.T, warm bool) {
	old := splitAudioSupported
	splitAudioSupported = true
	t.Cleanup(func() { splitAudioSupported = old })
	data, _ := mp4SplitFixture("mp4a", false, 3<<20)
	var hits, sent atomic.Int64
	closed := make(chan struct{})
	const chunk = 16 << 10
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/expired" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		hit := hits.Add(1)
		if warm && hit == 1 && r.Header.Get("Range") != fmt.Sprintf("bytes=0-%d", vodHeadCacheSize-1) {
			t.Errorf("unbounded preload %q", r.Header.Get("Range"))
		}
		if (!warm && hit == 1) || (warm && hit == 2) {
			defer close(closed)
		}
		start, end, _, _ := parseSingleByteRange(r.Header.Get("Range"), int64(len(data)))
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", fmt.Sprint(end-start+1))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		for pos := start; pos <= end; pos += chunk {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(chunk * time.Second / (150 << 10)):
			}
			n, err := w.Write(data[pos:min(pos+chunk, end+1)])
			sent.Add(int64(n))
			if err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	defer cdn.Close()
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: cdn.Client()}
	source, opts, wantHits := cdn.URL+"/stream.mp4", StreamOptions{SplitMP4Audio: true}, int64(1)
	if warm {
		opts.FallbackSources = []string{source}
		source, opts, wantHits = cdn.URL+"/expired", opts.forPreload(), 2
	}
	pu, release, err := proxy.registerOptions(t.Context(), source, opts, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	route := proxy.routeOf(pu)
	if route.mp4 != nil {
		t.Error("started separate audio despite a block taking longer than the audio stall budget")
	}
	live := &Live{route: route}
	if live.CanPreload(time.Second, 100*time.Second) {
		t.Error("next video started with less than a head buffered")
	}
	if got := readMP4ProxyRange(t, pu, 0, chunk-1); !bytes.Equal(got, data[:chunk]) || hits.Load() != 1 {
		t.Fatal("cached prefix was not reused")
	}
	for i := 0; i < 3; i++ {
		pos := vodHeadCacheSize + i*chunk
		if got := readMP4ProxyRange(t, pu, pos, pos+chunk-1); !bytes.Equal(got, data[pos:pos+chunk]) {
			t.Fatal("wrong media bytes")
		}
	}
	if !live.CanPreload(time.Second, 100*time.Second) {
		t.Error("did not allow preload after buffer filled")
	}
	release()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("old stream still downloading after release")
	}
	n, _ := route.progress()
	t.Logf("CDN requests=%d sent=%d consumed=%d", hits.Load(), sent.Load(), n)
	if hits.Load() != wantHits || n != vodHeadCacheSize+3*chunk {
		t.Error("sequential reads reopened the CDN response or miscounted progress")
	}
}

func TestMP4SplitSharesRanges(t *testing.T) {
	data, soundType := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	var chunks atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-" {
			chunks.Add(1)
		}
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	// Both native readers ask for overlapping bytes. The audio range lands
	// near the end, and the video range includes the patched trak type.
	seek := len(data) - 100
	for _, leaf := range []string{mp4SplitAudio, mp4SplitVideo} {
		t.Run(leaf, func(t *testing.T) {
			t.Parallel()
			if got := readMP4ProxyRange(t, base+leaf, seek, seek+79); !bytes.Equal(got, data[seek:seek+80]) {
				t.Fatal("wrong bytes after seeking into mdat")
			}
			want := bytes.Clone(data[soundType-3 : soundType+7])
			if leaf == mp4SplitVideo {
				copy(want[3:], "free")
			}
			if got := readMP4ProxyRange(t, base+leaf, soundType-3, soundType+6); !bytes.Equal(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
	t.Cleanup(func() {
		if n := chunks.Load(); n != 1 {
			t.Errorf("overlapping seek made %d upstream requests, want one", n)
		}
	})
}

func TestMP4SplitWithMovieIndexBeyondPreflight(t *testing.T) {
	for _, tc := range []struct {
		name string
		moov int
	}{
		{"past the preflight head", vodHeadCacheSize + 4096},
		// Douyin's index grows about 48 KB a minute: an hour is 3 MB (#943).
		{"an hour-long Douyin video", 3 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, soundType := longMoovMP4(tc.moov)
			cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			}))
			t.Cleanup(cdn.Close)
			proxyURL, route := openMP4SplitTestRoute(t, cdn)
			route.dropHeadRest()
			route.mp4.active.Store(true)
			base := strings.TrimSuffix(proxyURL, "stream.mp4")
			video := get(t, base+mp4SplitVideo)
			wantVideo := bytes.Clone(data)
			copy(wantVideo[soundType:], "free")
			if !bytes.Equal(video, wantVideo) {
				t.Fatal("video response did not remove only the audio track from the extended moov")
			}
			if audio := get(t, base+mp4SplitAudio); !bytes.Equal(audio, data) {
				t.Fatal("audio response changed the original MP4")
			}
		})
	}
}

// Hongguo sends its episodes as single CENC MP4s. Split, they keep their
// pitch at any speed on Windows (#223): both tracks read the bytes the
// proxy decrypts, which is what stream.mp4 gives.
func TestMP4SplitDecryptedCENC(t *testing.T) {
	data, soundType := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	old := splitAudioSupported
	splitAudioSupported = true
	defer func() { splitAudioSupported = old }()
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: cdn.Client()}
	proxyURL, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/stream.mp4", StreamOptions{SplitMP4Audio: true, DecryptKey: []byte("0123456789abcdef")}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	route := proxy.routeOf(proxyURL)
	if route.mp4 == nil {
		t.Fatal("encrypted progressive AAC MP4 was not split")
	}
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")
	wantVideo := bytes.Clone(data)
	copy(wantVideo[soundType:], "free")
	if got := get(t, base+mp4SplitVideo); !bytes.Equal(got, wantVideo) {
		t.Fatal("video response is not the decrypted file without its audio track")
	}
	if got := get(t, base+mp4SplitAudio); !bytes.Equal(got, data) {
		t.Fatal("audio response is not the decrypted file")
	}
}

func TestMP4SplitRevertsToOriginalCDNResponse(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	changed := bytes.Clone(data)
	changed[8] = 'X'
	var updated atomic.Bool
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if updated.Load() {
			w.Header().Set("ETag", `"new"`)
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(changed))
			return
		}
		w.Header().Set("ETag", `"old"`)
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	updated.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")
	resp, err := http.Get(base + mp4SplitVideo)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err == nil {
		t.Fatal("video response accepted a different revision of the source")
	}
	if got := get(t, proxyURL); !bytes.Equal(got, changed) {
		t.Fatal("fallback did not serve the unmodified, current source")
	}
}

func TestMP4SplitRequiresProgressiveAAC(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		codec      string
		fragmented bool
	}{
		{"non-AAC", "Opus", false},
		{"fragmented", "mp4a", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, _ := mp4SplitFixture(test.codec, test.fragmented, 2*(mp4SplitBlock+vodHeadCacheSize))
			if _, _, ok := mp4SplitTracks(data[:vodHeadCacheSize], uint64(len(data))); ok {
				t.Fatal("an unsupported MP4 splits")
			}
		})
	}
}

// A Douyin video over 16 MiB splits too, so it keeps its pitch at 2x (#78):
// the two readers going through it together fetch it about once, and hold
// no more than mp4SplitKeep blocks.
func TestMP4SplitLargeFileHoldsAWindow(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 40<<20)
	var fetched atomic.Int64
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-" {
			var from, to int64
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
			fetched.Add(to - from + 1)
		}
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	const step = 1 << 20
	for at := 0; at < len(data); at += step {
		end := min(at+step, len(data)) - 1
		for _, leaf := range []string{mp4SplitAudio, mp4SplitVideo} {
			got := readMP4ProxyRange(t, base+leaf, at, end)
			if at > vodHeadCacheSize && !bytes.Equal(got, data[at:end+1]) {
				t.Fatalf("%s: wrong bytes at %d", leaf, at)
			}
		}
	}
	if n := fetched.Load(); n > int64(len(data)) {
		t.Errorf("reading %d bytes twice fetched %d upstream, want each block once", len(data), n)
	}
	route.mp4.mu.Lock()
	held := len(route.mp4.blocks)
	route.mp4.mu.Unlock()
	if held > mp4SplitKeep {
		t.Errorf("holding %d blocks, want at most %d", held, mp4SplitKeep)
	}
	// Back at the start, a block let go is fetched again.
	from := vodHeadCacheSize + 100
	if got := readMP4ProxyRange(t, base+mp4SplitAudio, from, from+99); !bytes.Equal(got, data[from:from+100]) {
		t.Fatal("wrong bytes after seeking back to a dropped block")
	}
}

// The sound's reader, 16 blocks behind the picture's as Media Foundation
// reads a 30 Mbps video, finds the blocks still there, and few are held once
// both are done with them (#1059).
func TestMP4SplitKeepsBlocksForTheOtherReader(t *testing.T) {
	const blocks, apart = 30, 16
	data, _ := mp4SplitFixture("mp4a", false, (blocks+1)*mp4SplitBlock)
	var fetched atomic.Int64
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-" {
			var from, to int64
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
			fetched.Add(to - from + 1)
		}
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")
	read := func(leaf string, block int) {
		t.Helper()
		from := vodHeadCacheSize + block*mp4SplitBlock
		if got := readMP4ProxyRange(t, base+leaf, from, from+mp4SplitBlock-1); !bytes.Equal(got, data[from:from+mp4SplitBlock]) {
			t.Fatalf("%s: wrong bytes in block %d", leaf, block)
		}
	}
	held := func() int {
		route.mp4.mu.Lock()
		defer route.mp4.mu.Unlock()
		return len(route.mp4.blocks)
	}
	for b := range blocks {
		read(mp4SplitVideo, b)
		if b >= apart {
			read(mp4SplitAudio, b-apart)
		}
	}
	if n := held(); n > mp4SplitKeepApart {
		t.Errorf("holding %d blocks, want at most %d", n, mp4SplitKeepApart)
	}
	for b := blocks - apart; b < blocks; b++ {
		read(mp4SplitAudio, b)
	}
	if n := fetched.Load(); n > int64(len(data)) {
		t.Errorf("fetched %d bytes of a file of %d", n, len(data))
	}
	if n := held(); n > mp4SplitKeep {
		t.Errorf("holding %d blocks both readers are done with, want at most %d", n, mp4SplitKeep)
	}
}

func TestMP4SplitRetriesTransientRangeErrors(t *testing.T) {
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { mp4SplitRetryBackoff = oldBackoff })

	data, _ := mp4SplitFixture("mp4a", false, mp4SplitBlock+vodHeadCacheSize)
	const partialBytes = 128 << 10
	var attempts atomic.Int32
	var thirdStart, blockEnd atomic.Int64
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		var from, to int64
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
		if end := blockEnd.Load(); end > 0 && from > end { // the read-ahead of the next block
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		switch attempts.Add(1) {
		case 1:
			http.Error(w, "edge busy", http.StatusServiceUnavailable)
		case 2:
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
			w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[from : from+partialBytes])
			w.(http.Flusher).Flush()
			// Abruptly close the connection mid-block to simulate a CDN reset.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
				}
			}
		default:
			thirdStart.Store(from)
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
		}
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	headLen := len(route.headData)
	wantEnd := headLen + mp4SplitBlock - 1
	blockEnd.Store(int64(wantEnd))
	got := readMP4ProxyRange(t, base+mp4SplitVideo, headLen, wantEnd)
	if !bytes.Equal(got, data[headLen:wantEnd+1]) {
		t.Fatal("retried block returned corrupted bytes")
	}
	if route.mp4.failed.Load() || route.mp4.bypassHeadCache.Load() {
		t.Fatalf("unexpected failure flags: failed=%v bypassHeadCache=%v", route.mp4.failed.Load(), route.mp4.bypassHeadCache.Load())
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("got %d upstream range attempts, want 3", got)
	}
	if got := thirdStart.Load(); got <= int64(headLen) || got > int64(headLen+partialBytes) {
		t.Fatalf("third attempt resumed at %d, want in (%d, %d]", got, headLen, headLen+partialBytes)
	}
}

func TestMP4SplitTransientFailureKeepsHeadCacheOnFallback(t *testing.T) {
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { mp4SplitRetryBackoff = oldBackoff })

	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	var tailHits, headHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			headHits.Add(1)
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		tailHits.Add(1)
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	resp, err := http.Get(base + mp4SplitVideo)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	if !route.mp4.failed.Load() {
		t.Fatal("expected mp4Split to fail after exhausting retries")
	}
	if route.mp4.bypassHeadCache.Load() {
		t.Fatal("transient 503 must not set bypassHeadCache")
	}
	if got := tailHits.Load(); got != mp4SplitFetchAttempts {
		t.Fatalf("got %d retry attempts, want %d", got, mp4SplitFetchAttempts)
	}

	// Fallback stream.mp4 should still serve the cached moov head from RAM.
	beforeHeadHits := headHits.Load()
	beforeTailHits := tailHits.Load()
	got := readMP4ProxyRange(t, proxyURL, 0, 1023)
	if !bytes.Equal(got, data[:1024]) {
		t.Fatal("fallback stream.mp4 head bytes mismatch")
	}
	if headHits.Load() != beforeHeadHits || tailHits.Load() != beforeTailHits {
		t.Fatal("fallback stream.mp4 re-fetched cached head from upstream")
	}
}

func TestMP4SplitProtectsAudioWindowFromVideoLookahead(t *testing.T) {
	blocksTotal := mp4SplitKeep + 4
	data, _ := mp4SplitFixture("mp4a", false, blocksTotal*mp4SplitBlock+vodHeadCacheSize)
	var fetches atomic.Int32
	var windowEnd atomic.Int64 // only fetches of the audio window count, not the read-ahead past it
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var from int64
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
		if r.Header.Get("Range") != "bytes=0-" && (windowEnd.Load() == 0 || from <= windowEnd.Load()) {
			fetches.Add(1)
		}
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")
	headLen := len(route.headData)

	// Audio starts at block 0, while video buffers far ahead past mp4SplitKeep.
	_ = readMP4ProxyRange(t, base+mp4SplitAudio, headLen, headLen+63)
	for b := 0; b < blocksTotal; b++ {
		at := headLen + b*mp4SplitBlock
		_ = readMP4ProxyRange(t, base+mp4SplitVideo, at, at+63)
	}

	route.mp4.mu.Lock()
	held := len(route.mp4.blocks)
	_, hasB0 := route.mp4.blocks[0]
	_, hasB1 := route.mp4.blocks[1]
	_, hasB2 := route.mp4.blocks[2]
	route.mp4.mu.Unlock()
	if held > mp4SplitKeepApart {
		t.Fatalf("holding %d blocks, want at most %d", held, mp4SplitKeepApart)
	}
	if !hasB0 || !hasB1 || !hasB2 {
		t.Fatalf("audio window evicted by video lookahead: b0=%v b1=%v b2=%v", hasB0, hasB1, hasB2)
	}

	// Reading audio blocks 1 and 2 should hit RAM without any extra upstream fetch.
	windowEnd.Store(int64(headLen + 3*mp4SplitBlock - 1))
	before := fetches.Load()
	for _, b := range []int{1, 2} {
		at := headLen + b*mp4SplitBlock
		got := readMP4ProxyRange(t, base+mp4SplitAudio, at, at+63)
		if !bytes.Equal(got, data[at:at+64]) {
			t.Fatalf("audio block %d bytes mismatch", b)
		}
	}
	if fetches.Load() != before {
		t.Fatalf("audio window read made %d extra upstream fetches, want 0", fetches.Load()-before)
	}
}

func TestMP4SplitStopReleasesBlocksAndRestoresProxy(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	headLen := len(route.headData)
	_ = readMP4ProxyRange(t, base+mp4SplitVideo, headLen, headLen+63)

	route.mp4.stop()
	route.mp4.mu.Lock()
	held := len(route.mp4.blocks)
	route.mp4.mu.Unlock()
	if held != 0 {
		t.Fatalf("stop left %d blocks cached, want 0", held)
	}

	resp, err := http.Get(base + mp4SplitVideo)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("stopped split video status = %d, want 502", resp.StatusCode)
	}

	if got := get(t, proxyURL); !bytes.Equal(got, data) {
		t.Fatal("stream.mp4 did not fall back to standard proxy after stop")
	}
}

func TestValidMP4BlockRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		cr        string
		wantStart int64
		wantEnd   int64
		wantTotal int64
		ok        bool
	}{
		{"exact", "bytes 100-199/500", 100, 199, 500, true},
		{"superset end", "bytes 100-499/500", 100, 199, 500, true},
		{"wildcard total", "bytes 100-199/*", 100, 199, 500, true},
		{"short end", "bytes 100-150/500", 100, 199, 500, false},
		{"wrong start", "bytes 101-199/500", 100, 199, 500, false},
		{"wrong total", "bytes 100-199/600", 100, 199, 500, false},
		{"malformed", "items 100-199/500", 100, 199, 500, false},
		{"empty", "", 100, 199, 500, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := validMP4BlockRange(tc.cr, tc.wantStart, tc.wantEnd, tc.wantTotal); got != tc.ok {
				t.Fatalf("validMP4BlockRange(%q, %d, %d, %d) = %v, want %v", tc.cr, tc.wantStart, tc.wantEnd, tc.wantTotal, got, tc.ok)
			}
		})
	}
}

func TestMP4SplitErrorClassification(t *testing.T) {
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { mp4SplitRetryBackoff = oldBackoff })

	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))

	cases := []struct {
		name            string
		headETag        string
		respond         func(w http.ResponseWriter, r *http.Request)
		wantFail        bool
		wantBypassCache bool
		wantAttempts    int32
	}{
		{
			name:     "strong ETag mismatch fails without retry",
			headETag: `"v1"`,
			respond: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", `"v2"`)
				http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			},
			wantFail:        true,
			wantBypassCache: true,
			wantAttempts:    1,
		},
		{
			name:     "weak ETag difference is tolerated",
			headETag: `"v1"`,
			respond: func(w http.ResponseWriter, r *http.Request) {
				var from, to int64
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
				w.Header().Set("ETag", `W/"edge-node-2"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
				w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[from : to+1])
			},
			wantFail:        false,
			wantBypassCache: false,
			wantAttempts:    1,
		},
		{
			name: "HTTP 403 fails without retry and bypasses head cache",
			respond: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "expired", http.StatusForbidden)
			},
			wantFail:        true,
			wantBypassCache: true,
			wantAttempts:    1,
		},
		{
			name: "HTTP 416 fails without retry and bypasses head cache",
			respond: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			},
			wantFail:        true,
			wantBypassCache: true,
			wantAttempts:    1,
		},
		{
			name: "Content-Encoding fails without retry and bypasses head cache",
			respond: func(w http.ResponseWriter, r *http.Request) {
				var from, to int64
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[from : to+1])
			},
			wantFail:        true,
			wantBypassCache: true,
			wantAttempts:    1,
		},
		{
			name: "mismatched Content-Range fails without retry and bypasses head cache",
			respond: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-10/%d", len(data)+100))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[:11])
			},
			wantFail:        true,
			wantBypassCache: true,
			wantAttempts:    1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tailAttempts atomic.Int32
			cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") == "bytes=0-" {
					if tc.headETag != "" {
						w.Header().Set("ETag", tc.headETag)
					}
					http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
					return
				}
				tailAttempts.Add(1)
				tc.respond(w, r)
			}))
			t.Cleanup(cdn.Close)

			proxyURL, route := openMP4SplitTestRoute(t, cdn)
			route.dropHeadRest()
			route.mp4.active.Store(true)
			base := strings.TrimSuffix(proxyURL, "stream.mp4")

			headLen := len(route.headData)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, base+mp4SplitVideo, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", headLen, headLen+63))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()

			if got := route.mp4.failed.Load(); got != tc.wantFail {
				t.Fatalf("failed = %v, want %v", got, tc.wantFail)
			}
			if got := route.mp4.bypassHeadCache.Load(); got != tc.wantBypassCache {
				t.Fatalf("bypassHeadCache = %v, want %v", got, tc.wantBypassCache)
			}
			if got := tailAttempts.Load(); got != tc.wantAttempts {
				t.Fatalf("tail attempts = %d, want %d", got, tc.wantAttempts)
			}
		})
	}
}

func TestMP4SplitCancelDuringBackoffDoesNotMarkFailed(t *testing.T) {
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitRetryBackoff = []time.Duration{5 * time.Second, 5 * time.Second}
	t.Cleanup(func() { mp4SplitRetryBackoff = oldBackoff })

	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	firstHit := make(chan struct{}, 1)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		select {
		case firstHit <- struct{}{}:
		default:
		}
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	done := make(chan struct{})
	go func() {
		defer close(done)
		headLen := len(route.headData)
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, base+mp4SplitVideo, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", headLen, headLen+63))
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
	}()

	<-firstHit
	// Give fetchBlock a moment to enter retry backoff, then cancel via stop().
	time.Sleep(20 * time.Millisecond)
	route.mp4.stop()
	<-done

	if route.mp4.failed.Load() {
		t.Fatal("canceling during backoff must not mark split as failed")
	}
}

func TestMP4SplitBlockTimeoutCapsRetryLoop(t *testing.T) {
	oldTimeout := mp4SplitBlockTimeout
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitBlockTimeout = 60 * time.Millisecond
	mp4SplitRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() {
		mp4SplitBlockTimeout = oldTimeout
		mp4SplitRetryBackoff = oldBackoff
	})

	data, _ := mp4SplitFixture("mp4a", false, 2*(mp4SplitBlock+vodHeadCacheSize))
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		<-r.Context().Done()
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	start := time.Now()
	headLen := len(route.headData)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, base+mp4SplitVideo, nil)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", headLen, headLen+63))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("blocked fetch took %v, want bounded by mp4SplitBlockTimeout", took)
	}
	if !route.mp4.failed.Load() {
		t.Fatal("expected mp4Split to fail after block timeout")
	}
}

func TestMP4SplitStalledHeadRestFallsBackToRange(t *testing.T) {
	oldTimeout := mp4SplitBlockTimeout
	oldBackoff := mp4SplitRetryBackoff
	mp4SplitBlockTimeout = 80 * time.Millisecond
	mp4SplitRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() {
		mp4SplitBlockTimeout = oldTimeout
		mp4SplitRetryBackoff = oldBackoff
	})

	data, _ := mp4SplitFixture("mp4a", false, mp4SplitBlock+vodHeadCacheSize)
	var rangeHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[:vodHeadCacheSize+(32<<10)])
			w.(http.Flusher).Flush()
			// Stall preflight body past blockTimeout so fetchBlock must abort rest and resume via Range.
			<-r.Context().Done()
			return
		}
		rangeHits.Add(1)
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.mp4.active.Store(true)
	base := strings.TrimSuffix(proxyURL, "stream.mp4")

	headLen := len(route.headData)
	wantEnd := headLen + mp4SplitBlock - 1
	got := readMP4ProxyRange(t, base+mp4SplitVideo, headLen, wantEnd)
	if !bytes.Equal(got, data[headLen:wantEnd+1]) {
		t.Fatal("block resumed after stalled headRest returned wrong bytes")
	}
	if route.mp4.failed.Load() {
		t.Fatal("stalled headRest should resume cleanly via Range without failing split")
	}
	if rangeHits.Load() < 1 {
		t.Fatal("expected fallback Range request after headRest timed out")
	}
}

// #408: a 2 MiB mp4Split block downloaded at 50-150 KB/s takes longer than
// mp4SplitRangeTimeout in total wall-clock time; active byte progress must
// reset the inactivity timer so the block succeeds without failing mp4Split.
func TestMP4SplitSlowStreamSurvivesPastIdleTimeout(t *testing.T) {
	oldTimeout := mp4SplitRangeTimeout
	mp4SplitRangeTimeout = 140 * time.Millisecond
	t.Cleanup(func() { mp4SplitRangeTimeout = oldTimeout })

	data, _ := mp4SplitFixture("mp4a", false, vodHeadCacheSize+256<<10)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, partial, ok := parseSingleByteRange(r.Header.Get("Range"), int64(len(data)))
		if !ok {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		if partial {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
			w.WriteHeader(http.StatusPartialContent)
		}
		fl, _ := w.(http.Flusher)
		// Send the initial head quickly, then trickle the tail slower than mp4SplitRangeTimeout total.
		pos := start
		if pos < vodHeadCacheSize {
			hi := min(int64(vodHeadCacheSize), end+1)
			_, _ = w.Write(data[pos:hi])
			if fl != nil {
				fl.Flush()
			}
			pos = hi
		}
		const chunk = 32 << 10
		for pos <= end {
			hi := min(pos+chunk, end+1)
			if _, err := w.Write(data[pos:hi]); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			pos = hi
			time.Sleep(40 * time.Millisecond) // ~8 chunks ≈ 320 ms > 140 ms idle
		}
	}))
	defer cdn.Close()

	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.mp4.active.Store(true)
	base := proxyURL[:strings.LastIndexByte(proxyURL, '/')+1]
	blockStart := len(route.mp4.head)
	blockEnd := len(data) - 1

	got := readMP4ProxyRange(t, base+mp4SplitVideo, blockStart, blockEnd)
	if !bytes.Equal(got, data[blockStart:blockEnd+1]) {
		t.Fatalf("slow mp4Split block mismatch: got %d bytes, want %d", len(got), blockEnd-blockStart+1)
	}
	if route.mp4.failed.Load() {
		t.Fatal("mp4Split marked failed despite continuous slow progress")
	}
	if total, lastAt := route.progress(); total < int64(len(data)) || lastAt.IsZero() {
		t.Fatalf("route progress = (%d, %v), want >= %d", total, lastAt, len(data))
	}
}

// A moov the link cannot bring before the preflight's deadline is not waited
// for: the video plays unsplit at once, on the connection its head came on,
// instead of after the whole deadline on a new one (#522).
func TestMP4SplitSkipsMoovTheLinkCannotBringInTime(t *testing.T) {
	oldMax := vodPreflightMax
	vodPreflightMax = 2 * time.Second
	t.Cleanup(func() { vodPreflightMax = oldMax })

	small, _ := mp4SplitFixture("mp4a", false, 6)
	ftypEnd := int(binary.BigEndian.Uint32(small))
	moovEnd := ftypEnd + int(binary.BigEndian.Uint32(small[ftypEnd:]))
	moov := append(bytes.Clone(small[ftypEnd:moovEnd]), buildMP4Box("free", make([]byte, 1<<20))...)
	binary.BigEndian.PutUint32(moov, uint32(len(moov)))
	data := append(append(bytes.Clone(small[:ftypEnd]), moov...), small[moovEnd:]...)

	// 256 KiB/s: the head comes in a second, the 1 MiB moov would take four more.
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, _, ok := parseSingleByteRange(r.Header.Get("Range"), int64(len(data)))
		if !ok {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		const chunk = 16 << 10
		for pos := start; pos <= end; pos += chunk {
			if _, err := w.Write(data[pos:min(pos+chunk, end+1)]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(chunk * time.Second / (256 << 10))
		}
	}))
	defer cdn.Close()

	old := splitAudioSupported
	splitAudioSupported = true
	defer func() { splitAudioSupported = old }()
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: cdn.Client()}
	t0 := time.Now()
	proxyURL, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/stream.mp4", StreamOptions{SplitMP4Audio: true}, true)
	took := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	route := proxy.routeOf(proxyURL)
	if took >= vodPreflightMax {
		t.Fatalf("preflight took %v, the whole deadline, for a moov it could not read", took)
	}
	if route.mp4 != nil {
		t.Fatal("split a file whose moov was not read")
	}
	if route.headRest == nil {
		t.Fatal("dropped the connection the video was coming on")
	}
}

// longMoovMP4 is a split-able MP4 whose moov is padded by about pad bytes,
// as a long video's index is, and where its audio track's type is.
func longMoovMP4(pad int) ([]byte, int) {
	data, soundType := mp4SplitFixture("mp4a", false, 2*vodHeadCacheSize)
	padding := buildMP4Box("free", make([]byte, pad))
	data = bytes.Join([][]byte{data[:soundType-4], padding, data[soundType-4:]}, nil)
	moov := data[binary.BigEndian.Uint32(data):]
	binary.BigEndian.PutUint32(moov, binary.BigEndian.Uint32(moov)+uint32(len(padding)))
	return data, soundType + len(padding)
}

// countingCDN serves *data by range and counts what it sends.
type countingCDN struct {
	data   atomic.Pointer[[]byte]
	sent   atomic.Int64
	open   atomic.Int32 // connections being served
	ranges chan string
}

func newCountingCDN(t *testing.T, data []byte) (*countingCDN, *httptest.Server) {
	c := &countingCDN{ranges: make(chan string, 64)}
	c.data.Store(&data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.open.Add(1)
		defer c.open.Add(-1)
		c.ranges <- r.Header.Get("Range")
		http.ServeContent(sentCounter{w, &c.sent}, r, "stream.mp4", time.Time{}, bytes.NewReader(*c.data.Load()))
	}))
	t.Cleanup(srv.Close)
	return c, srv
}

// settle waits for the connections closed to end: what one was in the midst of
// sending counts only once it notices, and would be the next one's.
func (c *countingCDN) settle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); c.open.Load() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a closed connection is still being served")
		}
	}
}

func (c *countingCDN) take() (ranges []string, sent int64) {
	for {
		select {
		case r := <-c.ranges:
			ranges = append(ranges, r)
		default:
			return ranges, c.sent.Swap(0)
		}
	}
}

type sentCounter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w sentCounter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.n.Add(int64(n))
	return n, err
}

// Regression for #1201: a long video's moov, past the 256 KiB a preload
// reads, is read with the preload, so the video opens on its index.
func TestMP4PreloadReadsLongMoov(t *testing.T) {
	old := splitAudioSupported
	splitAudioSupported = true
	t.Cleanup(func() { splitAudioSupported = old })
	data, _ := longMoovMP4(3 << 20)
	cdn, srv := newCountingCDN(t, data)
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: srv.Client()}
	proxyURL, release, err := proxy.registerOptions(t.Context(), srv.URL+"/preload.mp4", StreamOptions{SplitMP4Audio: true}.forPreload(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	ranges, sent := cdn.take()
	t.Logf("preload asked %q, %d bytes", ranges, sent)
	if route := proxy.routeOf(proxyURL); route.mp4 == nil {
		t.Fatal("the preload left the moov for the video's opening")
	}
}

func TestMP4ReopenDoesNotWaitForAnotherHead(t *testing.T) {
	old := splitAudioSupported
	splitAudioSupported = true
	defer func() { splitAudioSupported = old }()
	data, _ := mp4SplitFixture("mp4a", false, 2<<20)
	var bodySent atomic.Bool
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "video.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		from := vodHeadCacheSize
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(data)-1, len(data)))
		w.Header().Set("Content-Length", fmt.Sprint(len(data)-from))
		w.WriteHeader(http.StatusPartialContent)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
			bodySent.Store(true)
			w.Write(data[from:])
		}
	}))
	defer cdn.Close()
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: cdn.Client()}
	open := func() (string, func()) {
		u, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/video.mp4", StreamOptions{SplitMP4Audio: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		return u, release
	}
	_, release := open()
	release()
	start := time.Now()
	u, release := open()
	defer release()
	t.Logf("reopen %v", time.Since(start))
	if bodySent.Load() {
		t.Error("reopening waited for the next body despite a complete cached index")
	}
	if got := readMP4ProxyRange(t, u, 0, 63); !bytes.Equal(got, data[:64]) {
		t.Fatal("cached prefix changed")
	}
}

// Regression for #1201: a video closed and opened again goes on past the
// head kept of it, its moov not read again, unless the file changed.
func TestMP4ReopenGoesOnPastKeptHead(t *testing.T) {
	old := splitAudioSupported
	splitAudioSupported = true
	t.Cleanup(func() { splitAudioSupported = old })
	data, _ := longMoovMP4(3 << 20)
	cdn, srv := newCountingCDN(t, data)
	source := srv.URL + "/reopen.mp4"
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: srv.Client()}
	open := func() (*proxyRoute, func()) {
		proxyURL, release, err := proxy.registerOptions(t.Context(), source, StreamOptions{SplitMP4Audio: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		route := proxy.routeOf(proxyURL)
		if route.mp4 == nil {
			t.Fatal("not split")
		}
		route.dropHeadRest()
		route.mp4.active.Store(true)
		base := strings.TrimSuffix(proxyURL, "stream.mp4")
		if audio := get(t, base+mp4SplitAudio); !bytes.Equal(audio, *cdn.data.Load()) {
			t.Fatal("the sound's MP4 is not the file")
		}
		return route, release
	}
	first, release := open()
	moovEnd := len(first.mp4.head)
	release()
	cdn.take()

	_, release = open()
	release()
	cdn.settle(t)
	ranges, _ := cdn.take()
	if want := fmt.Sprintf("bytes=%d-", moovEnd); len(ranges) == 0 || ranges[0] != want {
		t.Fatalf("opened again asking %q, want %q first", ranges, want)
	}

	u, release, err := proxy.registerOptions(t.Context(), source, StreamOptions{SplitMP4Audio: true}.forPreload(), true)
	if err != nil {
		t.Fatal(err)
	}
	if proxy.routeOf(u).mp4 == nil {
		t.Error("preloaded continuation lost the index")
	}
	release()
	if ranges, sent := cdn.take(); len(ranges) != 1 || sent != 1 {
		t.Fatalf("cached preload asked %q, sent %d bytes, want one validation byte", ranges, sent)
	}

	changed := bytes.Clone(data)
	changed = append(changed, make([]byte, 4096)...)
	cdn.data.Store(&changed)
	_, release = open()
	release()
	if ranges, _ := cdn.take(); len(ranges) < 2 || ranges[1] != "bytes=0-" {
		t.Fatalf("a changed file asked %q, want it read again from the start", ranges)
	}

	shorter, _ := longMoovMP4(0)
	cdn.data.Store(&shorter)
	_, release = open()
	release()
	if ranges, _ := cdn.take(); len(ranges) < 2 || ranges[1] != "bytes=0-" {
		t.Fatalf("a shorter file (HTTP 416) asked %q, want it read again from the start", ranges)
	}
}

// The heads kept are the last vodHeadStoreMax closed, in vodHeadStoreBytes.
func TestVODHeadStoreBounds(t *testing.T) {
	var s vodHeadStore
	for i := range vodHeadStoreMax + 1 {
		s.put(fmt.Sprint(i), vodHead{data: make([]byte, 10), total: 100})
	}
	if _, ok := s.get("0"); ok {
		t.Error("kept more than vodHeadStoreMax heads")
	}
	s.get("1") // now the most recent
	s.put("big", vodHead{data: make([]byte, vodHeadStoreBytes-15), total: vodHeadStoreBytes})
	if _, ok := s.get("1"); !ok {
		t.Error("dropped the head used last")
	}
	if _, ok := s.get("2"); ok || s.bytes > vodHeadStoreBytes {
		t.Errorf("kept %d bytes, over %d", s.bytes, vodHeadStoreBytes)
	}
}

func openMP4SplitTestRoute(t *testing.T, cdn *httptest.Server) (string, *proxyRoute) {
	t.Helper()
	old := splitAudioSupported
	splitAudioSupported = true
	defer func() { splitAudioSupported = old }()
	proxy := &streamProxy{routes: make(map[string]*proxyRoute), client: cdn.Client()}
	proxyURL, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/stream.mp4", StreamOptions{SplitMP4Audio: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	route := proxy.routeOf(proxyURL)
	if route.mp4 == nil {
		t.Fatal("proxy did not recognize the progressive AAC MP4")
	}
	return proxyURL, route
}

func readMP4ProxyRange(t *testing.T, target string, from, to int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-%d/", from, to)) {
		t.Fatalf("bad range response: HTTP %d %q", resp.StatusCode, resp.Header.Get("Content-Range"))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mp4SplitFixture(audioCodec string, fragmented bool, mdatSize int) (data []byte, audioType int) {
	track := func(handler, codec string, entry []byte) []byte {
		hdlr := buildMP4FullBox("hdlr", 0, 0, append(make([]byte, 4), handler...))
		stsd := buildMP4FullBox("stsd", 0, 0, append([]byte{0, 0, 0, 1}, buildMP4Box(codec, entry)...))
		// One sample: a progressive file to the CENC proxy too.
		stsz := buildMP4FullBox("stsz", 0, 0, []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 6})
		stsc := buildMP4FullBox("stsc", 0, 0, []byte{0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1})
		stco := buildMP4FullBox("stco", 0, 0, []byte{0, 0, 0, 1, 0, 0, 0, 0})
		minf := buildMP4Box("minf", buildMP4Box("stbl", bytes.Join([][]byte{stsd, stsz, stsc, stco}, nil)))
		return buildMP4Box("trak", buildMP4Box("mdia", append(hdlr, minf...)))
	}
	ftyp := buildMP4Box("ftyp", []byte("isom\x00\x00\x00\x01isom"))
	videoTrack := track("vide", "avc1", make([]byte, 78))
	audioTrack := track("soun", audioCodec, append(make([]byte, 28), buildESDS([2]byte{0x11, 0x90})...))
	moovBody := append(videoTrack, audioTrack...)
	if fragmented {
		moovBody = append(moovBody, buildMP4Box("mvex", nil)...)
	}
	data = append(ftyp, buildMP4Box("moov", moovBody)...)
	data = append(data, buildMP4Box("mdat", bytes.Repeat([]byte("sample"), mdatSize/6))...)
	return data, len(ftyp) + 8 + len(videoTrack) + 4
}

func TestRateReach(t *testing.T) {
	if got := rateReach(100, time.Second, 2*time.Second); got != 200 {
		t.Errorf("at 100 B/s, 2 s reach %d", got)
	}
	if got := rateReach(100, 0, time.Second); got < 1<<30 {
		t.Errorf("too fast to time: %d", got)
	}
	if got := rateReach(100, 0, 0); got != 0 {
		t.Errorf("no time left: %d", got)
	}
}

// The block after the one read is asked for before a reader comes to it,
// once the one read is nearly in and no sooner, and none after it (#1059):
// Media Foundation stands still while a read waits for the CDN.
func TestMP4SplitAsksForTheNextBlockAhead(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 3*mp4SplitBlock+vodHeadCacheSize)
	at := func(block int) int { return vodHeadCacheSize + block*mp4SplitBlock }
	asked := make(chan int, 16)
	rest := make(chan struct{})
	release := sync.OnceFunc(func() { close(rest) })
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var from, to int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); err != nil {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		asked <- from
		if from != at(0) {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		// The first block at 2 MB/s, up to its middle, a second from its end.
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(to-from+1))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		half := from + mp4SplitBlock/4
		for ; from < half; from += 32 << 10 {
			_, _ = w.Write(data[from : from+32<<10])
			w.(http.Flusher).Flush()
			time.Sleep(16 * time.Millisecond)
		}
		<-rest
		_, _ = w.Write(data[from : to+1])
	}))
	t.Cleanup(cdn.Close)
	t.Cleanup(release)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.active.Store(true)
	video := strings.TrimSuffix(proxyURL, "stream.mp4") + mp4SplitVideo
	next := func() int {
		t.Helper()
		select {
		case from := <-asked:
			return from
		case <-time.After(5 * time.Second):
			t.Fatal("no block asked for")
			return 0
		}
	}
	none := func(when string) {
		t.Helper()
		select {
		case from := <-asked:
			t.Fatalf("%s: asked for the bytes from %d", when, from)
		case <-time.After(300 * time.Millisecond):
		}
	}

	readMP4ProxyRange(t, video, at(0), at(0)+99)
	if from := next(); from != at(0) {
		t.Fatalf("asked for the bytes from %d first, want %d", from, at(0))
	}
	none("far from the end of the first block")
	release()
	if from := next(); from != at(1) {
		t.Fatalf("then asked for the bytes from %d, want the second block, %d", from, at(1))
	}
	none("no reader in the second block yet")
	if got := readMP4ProxyRange(t, video, at(1), at(1)+99); !bytes.Equal(got, data[at(1):at(1)+100]) {
		t.Fatal("wrong bytes from the block asked for ahead")
	}
	if from := next(); from != at(2) {
		t.Fatalf("in the second block, asked for the bytes from %d, want the third, %d", from, at(2))
	}
}

// The sound's own reader sees the file with the picture's track renamed, and
// lets go of the blocks it skips over: it seldom reads one to its end (#1501).
func TestMP4SplitReaderSkipsThePicture(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 12*mp4SplitBlock)
	_, cdn := newCountingCDN(t, data)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	s := route.mp4
	s.active.Store(true)
	video := strings.TrimSuffix(proxyURL, "stream.mp4") + mp4SplitVideo
	r := &mp4SplitReader{split: s, ctx: t.Context()}
	want := bytes.Clone(data)
	copy(want[bytes.Index(want, []byte("trak")):], "free")
	read := func(at int) {
		t.Helper()
		got := make([]byte, 1000)
		if _, err := r.Seek(int64(at), io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if n, err := io.ReadFull(r, got); err != nil || !bytes.Equal(got, want[at:at+len(got)]) {
			t.Fatalf("read %d bytes at %d: %v", n, at, err)
		}
	}
	read(0)
	read(len(s.head) - 500) // across the head's end
	for i := range 11 {
		at := len(s.head) + i*mp4SplitBlock
		readMP4ProxyRange(t, video, at, at+mp4SplitBlock-1)
		read(at + 5000)
	}
	s.mu.Lock()
	held := len(s.recent)
	s.mu.Unlock()
	if held > mp4SplitKeep {
		t.Fatalf("%d blocks held behind both readers, want %d at most", held, mp4SplitKeep)
	}
	if _, err := r.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Read(make([]byte, 10)); n != 0 || err != io.EOF {
		t.Fatalf("at the end of the file: %d, %v", n, err)
	}
}

// A connection kept from the preflight that has gone silent gives way to a
// new range after mp4SplitRestTimeout (#1501).
func TestMP4SplitLeavesASilentPreflightConnection(t *testing.T) {
	old := mp4SplitRestTimeout
	mp4SplitRestTimeout = 100 * time.Millisecond
	t.Cleanup(func() { mp4SplitRestTimeout = old })
	data, _ := mp4SplitFixture("mp4a", false, 2*vodHeadCacheSize)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[:vodHeadCacheSize])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	if route.headRest == nil {
		t.Fatal("the preflight kept no connection")
	}
	route.mp4.active.Store(true)
	start := time.Now()
	got := readMP4ProxyRange(t, strings.TrimSuffix(proxyURL, "stream.mp4")+mp4SplitVideo, vodHeadCacheSize, vodHeadCacheSize+99)
	if !bytes.Equal(got, data[vodHeadCacheSize:vodHeadCacheSize+100]) {
		t.Fatal("wrong bytes from the new range")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("waited %v on the silent connection", took)
	}
}

// seekFixture is a 10 s MP4 of a hundred frames of 100 KB, its keyframes at
// 0 and 7 s.
func seekFixture() (data []byte, frames int) {
	u32 := func(vs ...uint32) (b []byte) {
		for _, v := range vs {
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return b
	}
	build := func(at uint32) []byte {
		track := func(handler, codec string, entry []byte, tables ...[]byte) []byte {
			mdhd := buildMP4FullBox("mdhd", 0, 0, u32(0, 0, 1000, 10_000, 0))
			hdlr := buildMP4FullBox("hdlr", 0, 0, append(make([]byte, 4), handler...))
			stsd := buildMP4FullBox("stsd", 0, 0, append(u32(1), buildMP4Box(codec, entry)...))
			minf := buildMP4Box("minf", buildMP4Box("stbl", bytes.Join(append(tables, stsd), nil)))
			return buildMP4Box("trak", buildMP4Box("mdia", bytes.Join([][]byte{mdhd, hdlr, minf}, nil)))
		}
		return buildMP4Box("moov", append(
			track("vide", "avc1", make([]byte, 78),
				buildMP4FullBox("stts", 0, 0, u32(2, 40, 100, 60, 100)),
				buildMP4FullBox("stss", 0, 0, u32(2, 1, 71)),
				buildMP4FullBox("stsz", 0, 0, u32(100<<10, 100)),
				buildMP4FullBox("stsc", 0, 0, u32(1, 1, 100, 1)),
				buildMP4FullBox("stco", 0, 0, u32(1, at))),
			track("soun", "mp4a", append(make([]byte, 28), buildESDS([2]byte{0x11, 0x90})...))...))
	}
	ftyp := buildMP4Box("ftyp", []byte("isom\x00\x00\x00\x01isom"))
	frames = len(ftyp) + len(build(0)) + 8
	return bytes.Join([][]byte{ftyp, build(uint32(frames)), buildMP4Box("mdat", make([]byte, 100*100<<10))}, nil), frames
}

// A seek asks for all from the keyframe to the frame at once, not for each
// block as the one before comes in (#1059).
func TestMP4SplitSeekAsksForItsBlocksAtOnce(t *testing.T) {
	data, frames := seekFixture()
	for _, tc := range []struct {
		at         time.Duration
		key, frame int
	}{{0, 0, 0}, {3284 * time.Millisecond, 0, 32}, {6950 * time.Millisecond, 0, 69}, {8 * time.Second, 70, 80}} {
		key, frame, ok := mp4SeekSpan(data[:vodHeadCacheSize], uint64(len(data)), tc.at)
		if !ok || int(key) != frames+tc.key*100<<10 || int(frame) != frames+tc.frame*100<<10 {
			t.Errorf("a seek to %v reads from %d to %d (%v)", tc.at, key, frame, ok)
		}
	}
	if _, _, ok := mp4SeekSpan(data[:vodHeadCacheSize], uint64(len(data)), time.Minute); ok {
		t.Error("a seek past the end has a frame")
	}

	asked := make(chan string, 16)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		asked <- r.Header.Get("Range") // and answers nothing
		<-r.Context().Done()
	}))
	t.Cleanup(cdn.Close)
	_, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	route.mp4.seekTo(6950 * time.Millisecond)
	got := map[string]bool{}
	for range 4 {
		select {
		case r := <-asked:
			got[r] = true
		case <-time.After(5 * time.Second):
			t.Fatalf("asked only for %v", got)
		}
	}
	for i := range 4 {
		from := vodHeadCacheSize + i*mp4SplitBlock
		if want := fmt.Sprintf("bytes=%d-%d", from, from+mp4SplitBlock-1); !got[want] {
			t.Errorf("did not ask for %s: %v", want, got)
		}
	}
}

// Once it plays, a short file comes in whole, one block at a time, so a seek
// past what was read waits for no request (#1997). A seek's block already in
// does not end it, and a file past mp4SplitKeepApart stays a window.
func TestMP4SplitFetchesAShortFileWhole(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, 3*mp4SplitBlock+vodHeadCacheSize)
	var down atomic.Bool
	var now, most atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			t.Errorf("asked the CDN for %s", r.Header.Get("Range"))
		}
		most.Store(max(most.Load(), now.Add(1)))
		defer now.Add(-1)
		http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(cdn.Close)
	proxyURL, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	s := route.mp4
	s.active.Store(true)
	in := func(index int64) bool {
		s.mu.Lock()
		b := s.blocks[index]
		s.mu.Unlock()
		if b == nil {
			return false
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.available == len(b.data)
	}
	waitFor := func(index int64) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !in(index); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("block %d never came in", index)
			}
		}
	}
	s.block(1) // as a seek does
	waitFor(1)
	most.Store(0)
	s.fetchWhole()
	for i := range int64(4) {
		waitFor(i)
	}
	if n := most.Load(); n > 2 { // the next starts as the last packets come
		t.Errorf("%d blocks at once", n)
	}
	down.Store(true)
	video := strings.TrimSuffix(proxyURL, "stream.mp4") + mp4SplitVideo
	from := len(data) - 100
	if got := readMP4ProxyRange(t, video, from, len(data)-1); !bytes.Equal(got, data[from:]) {
		t.Error("wrong bytes at the end")
	}

	long := &mp4Split{total: mp4SplitKeepApart*mp4SplitBlock + 1, blocks: map[int64]*mp4Block{}}
	if long.fetchWhole(); len(long.blocks) != 0 {
		t.Error("fetched a file too long to keep")
	}
}

// Closing the player ends the reads under way. That is no fault of the CDN's
// to log a retry for, as a report took it (#1059).
func TestMP4SplitCloseIsNoRetry(t *testing.T) {
	data, _ := mp4SplitFixture("mp4a", false, mp4SplitBlock)
	asked := make(chan struct{}, 4)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-" {
			http.ServeContent(w, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
			return
		}
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	t.Cleanup(cdn.Close)
	_, route := openMP4SplitTestRoute(t, cdn)
	route.dropHeadRest()
	var logged bytes.Buffer
	videoDiag.mu.Lock()
	oldLog := videoDiag.log
	videoDiag.log = log.New(&logged, "", 0)
	videoDiag.mu.Unlock()
	wasOn := videoDiag.on.Swap(true)
	t.Cleanup(func() {
		videoDiag.on.Store(wasOn)
		videoDiag.mu.Lock()
		videoDiag.log = oldLog
		videoDiag.mu.Unlock()
	})
	block := route.mp4.block(0)
	<-asked
	route.mp4.stop()
	if got := block.bytesAt(t.Context(), 0); got != nil {
		t.Fatalf("read %d bytes the CDN never sent", len(got))
	}
	videoDiag.mu.Lock()
	got := logged.String()
	videoDiag.mu.Unlock()
	if strings.Contains(got, "split MP4 range") {
		t.Errorf("closing logged %q", got)
	}
	if route.mp4.failed.Load() {
		t.Error("closing failed the split")
	}
}
