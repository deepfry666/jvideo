package fq

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// guardedPages is a site whose directory /<book>/ and chapter
// /<book>/c.html each have a second page, answered by second. Its source is
// allowed local addresses, as the test server's is one.
func guardedPages(t *testing.T, tls bool, qps float64, second http.HandlerFunc) *Service {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/7/":
			fmt.Fprint(w, `<li><a href="/7/c.html">一</a></li><a href="/7/index_2.html">2</a>`)
		case "/7/c.html":
			fmt.Fprint(w, `<p>甲</p><a href="/7/c_2.html">下一页</a>`)
		default:
			second(w, r)
		}
	})
	srv := httptest.NewUnstartedServer(h)
	if tls {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG, cfg.QPS, cfg.Burst = true, qps, 1
	s, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if tls {
		s.sourceClient.localClient.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	}
	if err := s.SaveSource(BookSource{
		ID: "site", Name: "site", BaseURL: srv.URL, Enabled: true, AllowLocal: true, Headers: map[string]string{"X-Key": "secret"},
		Directory: &DirectoryRule{URL: "/{book_id}/", Mode: RuleModeRegex, List: `<li>.*?</li>`, ItemID: `/(\w+)\.html`, Title: `>([^<]+)</a>`},
		Chapter:   &ChapterRule{URL: "/{book_id}/{item_id}.html", Mode: RuleModeRegex, Content: `(<p>.*?</p>)`},
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// The pages after the first are asked for under the rules the first is: no
// metadata address, no HTTPS to HTTP, no more than 4 MiB (#315).
func TestSourcePagesKeepGuards(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer elsewhere.Close()
	for _, tc := range []struct {
		name   string
		tls    bool
		second http.HandlerFunc
		want   error
	}{
		{"metadata address", false, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		}, ErrSSRFBlocked},
		{"HTTPS to HTTP", true, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		}, ErrInvalidURL},
		{"too large", false, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, strings.Repeat(" ", maxSourceBytes+1))
		}, ErrPayloadTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := guardedPages(t, tc.tls, 1000, tc.second)
			_, dirErr := s.Directory(t.Context(), "site", "7", false)
			_, chErr := s.Chapter(t.Context(), "site", "7", "c", false)
			for what, err := range map[string]error{"directory": dirErr, "chapter": chErr} {
				if !errors.Is(err, tc.want) {
					t.Errorf("%s: %v, want %v", what, err, tc.want)
				}
			}
		})
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the HTTP site was asked %d times", n)
	}
}

// A public source's next page may not be on the local network, whatever the
// rule finds.
func TestSourceNextPageStaysOnItsSite(t *testing.T) {
	for _, next := range []string{"http://127.0.0.1/2", "http://192.168.1.1/2", "http://books.example/2", "//elsewhere.example/2", "javascript:;", "file:///etc/passwd"} {
		if got, err := nextSourcePage("https://books.example/7/", next); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("%s led to %q, %v", next, got, err)
		}
	}
}

// Pages read side by side still wait their turn at the site.
func TestSourcePagesKeepSiteRate(t *testing.T) {
	const qps, pages = 50, 8
	s := guardedPages(t, false, qps, func(w http.ResponseWriter, r *http.Request) {
		var n int
		fmt.Sscanf(r.URL.Path, "/7/index_%d.html", &n)
		fmt.Fprintf(w, `<li><a href="/7/c%d.html">%d</a></li><a href="/7/index_%d.html">末页</a>`, n, n, pages)
	})
	start := time.Now()
	dir, err := s.Directory(t.Context(), "site", "7", false)
	if err != nil || len(dir.Chapters) != pages {
		t.Fatalf("%+v, %v", dir, err)
	}
	if took, least := time.Since(start), (pages-1)*time.Second/qps; took < least*9/10 {
		t.Errorf("%d pages took %v, want %v at %d a second", pages, took, least, qps)
	}
}
