package dy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestDownloadSlowSteadyExceedsIdleTimeout(t *testing.T) {
	chunk := bytes.Repeat([]byte("A"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		for range 6 {
			_, _ = w.Write(chunk)
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(75 * time.Millisecond)
		}
	}))
	defer srv.Close()

	c := &Client{
		http:                srv.Client(),
		downloadIdleTimeout: 300 * time.Millisecond,
	}
	dst := filepath.Join(t.TempDir(), "steady.mp4")
	if err := c.DownloadWithProgress(context.Background(), srv.URL, dst, nil); err != nil {
		t.Fatalf("slow steady download failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6*len(chunk) {
		t.Fatalf("downloaded %d bytes, want %d", len(got), 6*len(chunk))
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() == 0o600 {
			t.Fatalf("downloaded file kept restrictive 0600 mode: %o", info.Mode().Perm())
		}
	}
}

func TestDownloadStalledBodyTimesOutAndCleansTemp(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial-data"))
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	dir := t.TempDir()
	dst := filepath.Join(dir, "stalled.mp4")
	c := &Client{
		http:                srv.Client(),
		downloadIdleTimeout: 80 * time.Millisecond,
	}
	err := c.DownloadWithProgress(context.Background(), srv.URL, dst, nil)
	if !errors.Is(err, ErrDownloadStalled) {
		t.Fatalf("stalled body err=%v, want ErrDownloadStalled", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("stalled download left temp files: %v", entries)
	}
}

func TestDownloadStalledHeadersTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	dir := t.TempDir()
	dst := filepath.Join(dir, "headers.mp4")
	c := &Client{
		http:                srv.Client(),
		downloadIdleTimeout: 80 * time.Millisecond,
	}
	err := c.DownloadWithProgress(context.Background(), srv.URL, dst, nil)
	if !errors.Is(err, ErrDownloadStalled) {
		t.Fatalf("stalled headers err=%v, want ErrDownloadStalled", err)
	}
}

func TestDownloadConcurrentSameTargetNoCorruption(t *testing.T) {
	payload := bytes.Repeat([]byte("video-frame-0123456789"), 2048)
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	seen := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen++
		id := seen
		mu.Unlock()
		fl, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:len(payload)/2])
		if fl != nil {
			fl.Flush()
		}
		if id == 1 {
			close(firstStarted)
		} else if id == 2 {
			close(secondStarted)
		}
		<-release
		_, _ = w.Write(payload[len(payload)/2:])
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "same.mp4")
	c := &Client{http: srv.Client()}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- c.DownloadWithProgress(context.Background(), srv.URL, dst, nil)
		}()
	}

	<-firstStarted
	<-secondStarted
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent download failed: %v", err)
		}
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("concurrent target corrupted: got %d bytes, want %d", len(got), len(payload))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "same.mp4" {
		t.Fatalf("unexpected leftover files: %v", entries)
	}
}

func TestDownloadCancelOneDoesNotAffectSiblingToSameTarget(t *testing.T) {
	payload := bytes.Repeat([]byte("keep-me-intact-"), 4096)
	aStarted := make(chan struct{})
	bStarted := make(chan struct{})
	releaseB := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		if r.URL.Path == "/a" {
			_, _ = w.Write([]byte("wrong-canceled-stream"))
			if fl != nil {
				fl.Flush()
			}
			close(aStarted)
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(payload[:len(payload)/2])
		if fl != nil {
			fl.Flush()
		}
		close(bStarted)
		<-releaseB
		_, _ = w.Write(payload[len(payload)/2:])
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "shared.mp4")
	c := &Client{http: srv.Client()}

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()

	errA := make(chan error, 1)
	errB := make(chan error, 1)
	go func() { errA <- c.DownloadWithProgress(ctxA, srv.URL+"/a", dst, nil) }()
	go func() { errB <- c.DownloadWithProgress(context.Background(), srv.URL+"/b", dst, nil) }()

	<-aStarted
	<-bStarted
	cancelA()
	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled download err=%v, want context.Canceled", err)
	}

	close(releaseB)
	if err := <-errB; err != nil {
		t.Fatalf("sibling download failed after other canceled: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("sibling payload corrupted: got %d bytes, want %d", len(got), len(payload))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "shared.mp4" {
		t.Fatalf("unexpected leftover files: %v", entries)
	}
	_ = io.EOF
}
