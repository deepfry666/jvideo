package app

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func init() {
	enText["存储空间"] = "Storage"
	enText["网页缓存"] = "Web page cache"
	enText["登录和网页用到的缓存，超过 200 MB 会在启动时自动清理，不影响登录"] = "Kept for sign-in and web pages. Cleared at launch once over 200 MB; you stay signed in"
	enText["已占用 %s，超过 200 MB 会在启动时自动清理，不影响登录"] = "Uses %s. Cleared at launch once over 200 MB; you stay signed in"
	enText["将在下次启动时清理，不影响登录"] = "Will be cleared at the next launch; you stay signed in"
	enText["下次启动时清理"] = "Clear at next launch"
	enText["取消清理"] = "Don't clear"
}

// webCacheLimit is how much WebView2 may cache before a launch clears it.
const webCacheLimit = 200 << 20

// webCacheNames are what WebView2 keeps in its folder, and in each profile's,
// only to be faster, or for crash reports and metrics. Cookies, Local Storage,
// IndexedDB and the rest, which hold the logins, are not among them.
var webCacheNames = []string{
	"Cache", "Code Cache", "GPUCache", "ShaderCache", "GrShaderCache", "GraphiteDawnCache",
	"DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "BrowserMetrics",
	filepath.Join("Service Worker", "CacheStorage"), filepath.Join("Crashpad", "reports"),
}

// webCache is what WebView2 cached (#396).
type webCache struct {
	roots     []string // webViewRoots, nil where the system's web view is another
	clearNext bool     // the next launch clears it, however little
	measured  bool
	size      int64
}

// webViewRoots are the folders Jvideo's WebView2 keeps its data in: portable
// mode's, or under local, %LOCALAPPDATA%, the ones mygo makes for the app
// called name, its own and those of its sessions behind a proxy.
func webViewRoots(portable, local, name string) []string {
	if portable != "" {
		return []string{portable}
	}
	if local == "" || name == "" {
		return nil
	}
	name = strings.Map(func(r rune) rune { // as mygo names the folder
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	roots := []string{filepath.Join(local, name, "WebView2")}
	proxied := filepath.Join(local, name, "WebView2Proxy")
	entries, _ := os.ReadDir(proxied)
	for _, e := range entries {
		if e.IsDir() {
			roots = append(roots, filepath.Join(proxied, e.Name()))
		}
	}
	return roots
}

// webCacheDirs are the cache folders there are in root.
func webCacheDirs(root string) (dirs []string) {
	browser := filepath.Join(root, "EBWebView")
	in := []string{browser}
	entries, _ := os.ReadDir(browser)
	for _, e := range entries {
		if e.IsDir() {
			in = append(in, filepath.Join(browser, e.Name()))
		}
	}
	for _, dir := range in {
		for _, name := range webCacheNames {
			d := filepath.Join(dir, name)
			if info, err := os.Lstat(d); err == nil && info.IsDir() {
				dirs = append(dirs, d)
			}
		}
	}
	return dirs
}

// webCacheSize adds up what is cached in roots, no further than past limit
// where that is not negative.
func webCacheSize(roots []string, limit int64) (size int64) {
	for _, root := range roots {
		for _, dir := range webCacheDirs(root) {
			_ = filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
				if err != nil || e.IsDir() {
					return nil
				}
				if info, err := e.Info(); err == nil {
					size += info.Size()
				}
				if limit >= 0 && size > limit {
					return fs.SkipAll
				}
				return nil
			})
			if limit >= 0 && size > limit {
				return size
			}
		}
	}
	return size
}

// webCacheTrash is where a root's caches go to be deleted: beside it, on the
// same disk, so that moving them there takes no time.
func webCacheTrash(root string) string {
	return filepath.Join(filepath.Dir(root), "WebView2Trash")
}

// clearWebCache moves what is cached in roots out of WebView2's way, once over
// limit. It runs before the first web view: WebView2 holds its files open from
// then on. A folder still held, by a browser left of an earlier run, does not
// move and stays whole; the error tells of it.
func clearWebCache(roots []string, limit int64) error {
	if webCacheSize(roots, limit) <= limit {
		return nil
	}
	var errs []error
	for _, root := range roots {
		dirs := webCacheDirs(root)
		if len(dirs) == 0 {
			continue
		}
		trash := webCacheTrash(root)
		if err := os.MkdirAll(trash, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		into, err := os.MkdirTemp(trash, "")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for i, d := range dirs {
			errs = append(errs, os.Rename(d, filepath.Join(into, fmt.Sprint(i))))
		}
	}
	return errors.Join(errs...)
}

// startWebCache clears WebView2's cache at launch, when asked to or too big.
// Asked for and not all done, it is tried again at the next launch.
func (a *app) startWebCache() {
	if runtime.GOOS != "windows" {
		return
	}
	w, portable := &a.webCache, ""
	if st := portableState.Load(); st != nil && st.active {
		portable = st.webviewDir
	}
	w.roots = webViewRoots(portable, os.Getenv("LOCALAPPDATA"), mygo.App.Name())
	if err := clearWebCache(w.roots, onOff[int64](w.clearNext, 0, webCacheLimit)); err != nil {
		log.Printf("web cache: not all cleared: %v", err)
	} else {
		w.clearNext = false
	}
	roots := w.roots
	go func() { // what was moved now, or an earlier run had no time to delete
		for _, root := range roots {
			_ = os.RemoveAll(webCacheTrash(root))
		}
	}()
}

func (a *app) webCacheRow(c *ui.Context, row func(string, string, func())) {
	w := &a.webCache
	if !w.measured {
		w.measured = true
		roots := w.roots
		go func() {
			size := webCacheSize(roots, -1)
			a.post(func() { w.size = size })
		}()
	}
	sub := "登录和网页用到的缓存，超过 200 MB 会在启动时自动清理，不影响登录"
	switch {
	case w.clearNext:
		sub = "将在下次启动时清理，不影响登录"
	case w.size > 0:
		sub = fmt.Sprintf("已占用 %s，超过 200 MB 会在启动时自动清理，不影响登录", fqBytesLabel(w.size))
	}
	row("网页缓存", sub, func() {
		if ui.Button(c.Key("web-cache-clear"), tl(onOff(w.clearNext, "取消清理", "下次启动时清理"))).Clicked() {
			w.clearNext = !w.clearNext
		}
	})
}
