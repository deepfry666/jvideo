package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeSized(t *testing.T, size int, files ...string) {
	t.Helper()
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// What WebView2 cached goes once over the limit, in the app's folder and a
// proxied session's, and what holds the logins stays (#396).
func TestClearWebCacheKeepsLogins(t *testing.T) {
	t.Parallel()
	local := t.TempDir()
	own := filepath.Join(local, "Jvideo", "WebView2", "EBWebView")
	proxied := filepath.Join(local, "Jvideo", "WebView2Proxy", "s1", "EBWebView")
	cached := []string{
		filepath.Join(own, "GrShaderCache", "data_1"),
		filepath.Join(own, "Default", "Cache", "Cache_Data", "f_000001"),
		filepath.Join(own, "Default", "Service Worker", "CacheStorage", "x", "y"),
		filepath.Join(own, "Crashpad", "reports", "a.dmp"),
		filepath.Join(proxied, "s1", "Code Cache", "js", "b"),
	}
	kept := []string{
		filepath.Join(own, "Local State"),
		filepath.Join(own, "Default", "Network", "Cookies"),
		filepath.Join(own, "Default", "Local Storage", "leveldb", "000003.log"),
		filepath.Join(own, "Default", "IndexedDB", "db", "1"),
		filepath.Join(own, "Default", "Service Worker", "Database", "1"),
		filepath.Join(proxied, "s1", "Network", "Cookies"),
		filepath.Join(local, "Jvideo", "videos", "Cache", "v.mp4"),                 // the app's own
		filepath.Join(local, "Other", "WebView2", "EBWebView", "Default", "Cache"), // another app's
	}
	writeSized(t, 100, append(slices.Clone(cached), kept...)...)
	there := func(files []string, want bool) {
		t.Helper()
		for _, f := range files {
			if onDiskFile(f) != want {
				t.Errorf("%s there = %v, want %v", f, !want, want)
			}
		}
	}
	roots := webViewRoots("", local, "Jvideo")
	if got := webCacheSize(roots, -1); got != 500 {
		t.Fatalf("%d bytes cached, want 500", got)
	}
	if err := clearWebCache(roots, 500); err != nil { // not over it
		t.Fatal(err)
	}
	there(cached, true)
	if err := clearWebCache(roots, 499); err != nil {
		t.Fatal(err)
	}
	there(cached, false)
	there(kept, true)
	if got := webCacheSize(roots, -1); got != 0 {
		t.Errorf("%d bytes still counted", got)
	}
	for _, root := range roots { // on the same disk, out of WebView2's folders
		if trash := webCacheTrash(root); slices.Contains(roots, trash) {
			t.Errorf("%s is a folder of WebView2's", trash)
		}
	}
}

func TestWebViewRoots(t *testing.T) {
	t.Parallel()
	local := t.TempDir()
	if got := webViewRoots("P", local, "Jvideo"); !slices.Equal(got, []string{"P"}) {
		t.Errorf("portable: %q", got)
	}
	if got := webViewRoots("", "", "Jvideo"); got != nil {
		t.Errorf("without %%LOCALAPPDATA%%: %q", got)
	}
	if got := webViewRoots("", local, "a:b"); !slices.Equal(got, []string{filepath.Join(local, "a_b", "WebView2")}) {
		t.Errorf("odd name: %q", got)
	}
}

// 设置 shows how much there is, and keeps what was asked of the next launch.
func TestWebCacheSetting(t *testing.T) {
	a := settingsApp(t, `{}`)
	a.cur().grid = true
	root := filepath.Join(t.TempDir(), "WebView2")
	writeSized(t, 3<<20, filepath.Join(root, "EBWebView", "Default", "Cache", "f"))
	a.webCache.roots = []string{root}
	a.posted = make(chan func(), 16)
	tt := newTesterSized(a, 1280, 920)
	a.openSettings(settingsGeneral)
	tt.Frame()
	drain(t, a, func() bool { return a.webCache.size > 0 })
	tt.Frame()
	clickScrolled(t, tt, "下次启动时清理")
	tt.Frame()
	if !tt.HasText("将在下次启动时清理，不影响登录") {
		t.Fatalf("not told: %q", tt.Texts())
	}
	shot(t, tt, "396-web-cache.png")
	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(a.settingsFile)
	if !b.webCache.clearNext {
		t.Fatal("the next launch does not know")
	}
	exported := a.current()
	exported.keepLocal(settings{})
	if exported.WebCacheClearNext {
		t.Error("a backup carries it to another computer")
	}
}
