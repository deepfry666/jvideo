package media

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

// A source that breaks off part way through a response and then answers 502
// for a moment is asked again: the player was promised the whole range (#1640).
func TestProxyRidesOutGatewayErrorsMidResponse(t *testing.T) {
	fastProxyRetries(t)
	payload := mkvPayload(6 << 20)
	const from, broke = 1 << 20, 3 << 20
	var bad atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, partial, ok := parseSingleByteRange(r.Header.Get("Range"), int64(len(payload)))
		if !ok || !partial {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start == broke && bad.Add(1) <= proxyRetryMax+2 { // more than one fetch's own retries
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		if start < broke && end >= broke {
			end = broke - 1
		}
		_, _ = w.Write(payload[start : end+1])
	}))
	defer srv.Close()
	u, release, err := ExposeProxy(t.Context(), srv.URL+"/movie.mkv", StreamOptions{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	code, got, err := getRange(t, u, from, len(payload)-1)
	if err != nil || code != http.StatusPartialContent || string(got) != string(payload[from:]) {
		t.Fatalf("status=%d len=%d want=%d err=%v", code, len(got), len(payload)-from, err)
	}
	if bad.Load() <= proxyRetryMax+2 {
		t.Fatalf("the upstream was asked %d times, the test wants its 502s used up", bad.Load())
	}
}
