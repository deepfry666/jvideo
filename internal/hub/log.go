package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrCorruptLog reports that an existing hub log file could not be parsed as JSON.
var ErrCorruptLog = errors.New("hub: corrupt log")

const (
	maxWatched                 = 2000
	maxSearches                = 60    // default dropdown cap when Searches(0) is called
	maxStoredSearches          = 10000 // disk safety cap across all sources
	DefaultSearchRetentionDays = 365
	SearchRetentionUnlimited   = -1
)

// Query is one search typed into the app, and the mode it was typed in.
type Query struct {
	Text   string    `json:"q"`
	Source Source    `json:"src,omitempty"`
	At     time.Time `json:"at"`
}

// Log is the watch timeline and recent searches kept on this machine, one
// file for both. Writes coalesce on a timer so the UI thread never waits on
// the disk; Flush on the way out.
type Log struct {
	bookmarks map[string]Item // 本地收藏, by Item.Key
	folders   []Folder        // of bookmarks, oldest first

	searchRetentionDays int // 0 is DefaultSearchRetentionDays

	path     string
	baseDir  string
	mu       sync.Mutex
	saveMu   sync.Mutex // serializes snapshot -> marshal -> writeFn without holding mu during disk I/O
	watched  map[string]Item
	searches []Query
	// cleared is when each source's history was last cleared: what its
	// site still lists from before then stays hidden.
	cleared map[Source]time.Time
	// hidden is when individual items were deleted: a site copy from
	// before then stays hidden until watched again.
	hidden map[string]time.Time
	// forgottenAt remembers the in-memory (episode, progress) of an item
	// when it was forgotten so a passive checkpoint at the same position
	// (e.g. a paused player) does not clear its tombstone until playback
	// actually moves on.
	forgottenAt map[string]forgottenPos
	dirty       bool
	timer       *time.Timer
	timerGen    uint64
	retryDelay  time.Duration
	writeDelay  time.Duration // optional test override; default 1500ms
	retryBase   time.Duration // optional test override; default 2s
	retryMax    time.Duration // optional test override; default 60s
	now         func() time.Time
	writeFn     func(path string, data []byte) error
}

type forgottenPos struct {
	episode  int
	progress time.Duration
}

type logFile struct {
	Version   int                  `json:"version"`
	Watched   []Item               `json:"watched"`
	Bookmarks []Item               `json:"bookmarks,omitempty"`
	Folders   []Folder             `json:"folders,omitempty"`
	Searches  []Query              `json:"searches,omitempty"`
	Cleared   map[Source]time.Time `json:"cleared,omitempty"`
	Hidden    map[string]time.Time `json:"hidden,omitempty"`
}

// OpenLog reads path, or starts an empty log when it is missing. An empty
// path keeps the log in memory only, as tests and a settings-less run do.
func OpenLog(path string) (*Log, error) {
	l := &Log{
		path:        path,
		watched:     map[string]Item{},
		bookmarks:   map[string]Item{},
		cleared:     map[Source]time.Time{},
		hidden:      map[string]time.Time{},
		forgottenAt: map[string]forgottenPos{},
		now:         time.Now,
		writeFn:     writeAtomic,
	}
	if path == "" {
		return l, nil
	}
	l.baseDir = existingAncestorDir(filepath.Dir(path))
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	var f logFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCorruptLog, err)
	}
	for _, it := range f.Watched {
		if it.ID == "" {
			continue
		}
		l.watched[it.Key()] = it
	}
	for _, it := range f.Bookmarks {
		if it.ID == "" {
			continue
		}
		l.bookmarks[it.Key()] = it
	}
	for _, f := range f.Folders {
		if f.ID == "" {
			continue
		}
		f.Items = slices.DeleteFunc(f.Items, func(key string) bool { _, ok := l.bookmarks[key]; return !ok })
		l.folders = append(l.folders, f)
	}
	l.searches = f.Searches
	sort.SliceStable(l.searches, func(i, j int) bool { return l.searches[i].At.After(l.searches[j].At) })
	for src, t := range f.Cleared {
		l.cleared[src] = t
	}
	for k, t := range f.Hidden {
		if k != "" && !t.IsZero() {
			l.hidden[k] = t
		}
	}
	return l, nil
}

// Record puts it on the timeline, timestamped now unless it carries its own.
// A key recorded again takes this play's episode and progress (falling back to
// the earlier progress only when this record has none), plus any metadata the
// earlier record had and this lacks.
func (l *Log) Record(it Item) {
	l.record([]Item{it}, false)
}

// RecordBatch merges another device's timeline and trims it once. Unlike a
// play here, a drama's record there does not take it back (#1026).
func (l *Log) RecordBatch(items []Item) {
	l.record(items, true)
}

func (l *Log) record(items []Item, synced bool) {
	if l == nil || len(items) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	for _, it := range items {
		if it.ID != "" && l.recordLocked(it, synced) {
			changed = true
		}
	}
	if changed {
		l.pruneLocked()
		l.scheduleLocked()
	}
}

func (l *Log) recordLocked(it Item, synced bool) bool {
	if it.WatchedAt.IsZero() {
		it.WatchedAt = l.now()
	}
	key := it.Key()
	if _, hidden := l.hidden[key]; hidden {
		if fp, ok := l.forgottenAt[key]; ok &&
			it.Episode == fp.episode &&
			(it.Progress-fp.progress).Abs() < time.Second {
			return false
		}
	}
	if old, ok := l.watched[key]; ok {
		if synced && it.Source == Hongguo {
			it = mergeItem(old, it)
		} else {
			it = mergeRecord(old, it)
		}
	}
	l.watched[key] = it
	if bm, ok := l.bookmarks[key]; ok && bm.ContentKind == "" && it.ContentKind != "" {
		bm.ContentKind = it.ContentKind // bookmarked before the kind was known
		l.bookmarks[key] = bm
	}
	delete(l.hidden, key)
	delete(l.forgottenAt, key)
	return true
}

// Get returns the current record for a source and ID.
func (l *Log) Get(source Source, id string) (Item, bool) {
	if l == nil {
		return Item{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	it, ok := l.watched[Item{Source: source, ID: id}.Key()]
	return it, ok
}

// Recent is the timeline, newest first, up to limit (all when 0).
func (l *Log) Recent(limit int) []Item {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	out := make([]Item, 0, len(l.watched))
	for _, it := range l.watched {
		out = append(out, it)
	}
	l.mu.Unlock()
	sortNewest(out)
	return clip(out, limit)
}

// RecordSearch remembers a search typed in source. Repeating one moves it to
// the front instead of listing it twice.
func (l *Log) RecordSearch(q string, source Source) {
	q = strings.TrimSpace(q)
	if l == nil || q == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, old := range l.searches {
		if old.Source == source && strings.EqualFold(old.Text, q) {
			l.searches = append(l.searches[:i], l.searches[i+1:]...)
			break
		}
	}
	query := Query{Text: q, Source: source, At: l.now()}
	i := sort.Search(len(l.searches), func(i int) bool { return !l.searches[i].At.After(query.At) })
	l.searches = append(l.searches, Query{})
	copy(l.searches[i+1:], l.searches[i:])
	l.searches[i] = query
	l.pruneSearchesLocked()
	l.scheduleLocked()
}

// SetSearchRetentionDays sets how many days search history is kept (0 uses
// DefaultSearchRetentionDays; negative keeps searches indefinitely up to the
// storage safety cap) and prunes entries that now exceed the window.
func (l *Log) SetSearchRetentionDays(days int) int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case days < 0:
		l.searchRetentionDays = SearchRetentionUnlimited
	case days == 0:
		l.searchRetentionDays = DefaultSearchRetentionDays
	default:
		l.searchRetentionDays = days
	}
	removed := l.pruneSearchesLocked()
	if removed > 0 {
		l.scheduleLocked()
	}
	return removed
}

// SearchRetentionDays reports the active search history retention in days, or
// SearchRetentionUnlimited (-1) when kept indefinitely.
func (l *Log) SearchRetentionDays() int {
	if l == nil {
		return DefaultSearchRetentionDays
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.effectiveSearchRetentionDaysLocked()
}

// SearchCount returns the total number of stored search queries.
func (l *Log) SearchCount() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.searches)
}

// ForgetSearchesOlderThan deletes all search records dated before cutoff and
// returns how many entries were removed.
func (l *Log) ForgetSearchesOlderThan(cutoff time.Time) int {
	if l == nil || cutoff.IsZero() {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.searches[:0]
	removed := 0
	for _, s := range l.searches {
		if !s.At.IsZero() && s.At.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, s)
	}
	if removed > 0 {
		clear(l.searches[len(kept):])
		l.searches = kept
		l.scheduleLocked()
	}
	return removed
}

func (l *Log) effectiveSearchRetentionDaysLocked() int {
	if l.searchRetentionDays == 0 {
		return DefaultSearchRetentionDays
	}
	return l.searchRetentionDays
}

func (l *Log) pruneSearchesLocked() int {
	before := len(l.searches)
	if days := l.effectiveSearchRetentionDaysLocked(); days > 0 {
		cutoff := l.now().AddDate(0, 0, -days)
		kept := l.searches[:0]
		for _, s := range l.searches {
			if !s.At.IsZero() && s.At.Before(cutoff) {
				continue
			}
			kept = append(kept, s)
		}
		clear(l.searches[len(kept):])
		l.searches = kept
	}
	if len(l.searches) > maxStoredSearches {
		clear(l.searches[maxStoredSearches:])
		l.searches = l.searches[:maxStoredSearches]
	}
	return before - len(l.searches)
}

// Clear empties src's watch history, or every source's when src is "": its
// records here go, and Visible hides what its site lists from before now.
// The sites' own histories are not touched.
func (l *Log) Clear(src Source) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, s := range allSources {
		if src == "" || s == src {
			l.cleared[s] = now
		}
	}
	for k, it := range l.watched {
		if src == "" || it.Source == src {
			delete(l.watched, k)
		}
	}
	for k := range l.hidden {
		if src == "" || strings.HasPrefix(k, string(src)+":") {
			delete(l.hidden, k)
		}
	}
	for k := range l.forgottenAt {
		if src == "" || strings.HasPrefix(k, string(src)+":") {
			delete(l.forgottenAt, k)
		}
	}
	l.scheduleLocked()
}

// Forget removes one item from the local timeline and records a tombstone so
// copies from a site's own history watched at or before now stay hidden until
// the item is watched again.
func (l *Log) Forget(src Source, id string) bool {
	if l == nil || id == "" {
		return false
	}
	key := Item{Source: src, ID: id}.Key()
	l.mu.Lock()
	defer l.mu.Unlock()
	if old, ok := l.watched[key]; ok && old.Progress > 0 {
		l.forgottenAt[key] = forgottenPos{episode: old.Episode, progress: old.Progress}
	} else {
		delete(l.forgottenAt, key)
	}
	delete(l.watched, key)
	l.hidden[key] = l.now()
	l.scheduleLocked()
	return true
}

// Visible drops from items what was watched before its source was cleared or
// the item was forgotten, as well as undated copies which may be as old.
func (l *Log) Visible(items []Item) []Item {
	if l == nil {
		return items
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := items[:0:0]
	for _, it := range items {
		if t, ok := l.cleared[it.Source]; ok && !it.WatchedAt.After(t) {
			continue
		}
		if t, ok := l.hidden[it.Key()]; ok && !it.WatchedAt.After(t) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// SearchHistory is a view over the log. Isolation applies equally to reads,
// deletion and clearing, even for a term typed in more than one mode.
type SearchHistory struct {
	Log      *Log
	Source   Source
	Isolated map[Source]bool
}

func (h SearchHistory) includes(src Source) bool {
	return src == h.Source || !h.Isolated[h.Source] && !h.Isolated[src]
}

func (l *Log) ForgetSearch(q string) {
	SearchHistory{Log: l}.ForgetSearch(q)
}

// ForgetSearch drops q, or the whole visible group when q is empty.
func (h SearchHistory) ForgetSearch(q string) {
	l := h.Log
	if l == nil {
		return
	}
	q = strings.TrimSpace(q)
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.searches[:0]
	for _, s := range l.searches {
		if !h.includes(s.Source) || q != "" && !strings.EqualFold(s.Text, q) {
			kept = append(kept, s)
		}
	}
	l.searches = kept
	l.scheduleLocked()
}

// Searches is the recent searches, newest first.
func (l *Log) Searches(limit int) []Query {
	return SearchHistory{Log: l}.Searches(limit)
}

// Searches folds shared duplicates only after filtering, newest spelling first.
func (h SearchHistory) Searches(limit int) []Query {
	l := h.Log
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 {
		limit = maxSearches
	}
	var out []Query
	for _, q := range l.searches {
		if !h.includes(q.Source) || slices.ContainsFunc(out, func(prev Query) bool { return strings.EqualFold(prev.Text, q.Text) }) {
			continue
		}
		out = append(out, q)
		if len(out) == limit {
			break
		}
	}
	return out
}

// Flush writes anything still owed to disk.
func (l *Log) Flush() error {
	if l == nil || l.path == "" {
		return nil
	}
	l.mu.Lock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.timerGen++
	l.mu.Unlock()
	return l.write()
}

func (l *Log) scheduleLocked() {
	l.dirty = true
	if l.path == "" || l.timer != nil {
		return
	}
	delay := l.writeDelay
	if delay <= 0 {
		delay = 1500 * time.Millisecond
	}
	l.armTimerLocked(delay)
}

func (l *Log) armTimerLocked(delay time.Duration) {
	l.timerGen++
	gen := l.timerGen
	l.timer = time.AfterFunc(delay, func() {
		l.mu.Lock()
		if l.timer == nil || l.timerGen != gen {
			l.mu.Unlock()
			return
		}
		l.timer = nil
		l.mu.Unlock()
		if err := l.writeWithMode(true); err != nil {
			log.Printf("hub: write %s: %v", l.path, err)
			l.scheduleRetry()
		}
	})
}

func (l *Log) scheduleRetry() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.dirty || l.path == "" || l.timer != nil {
		return
	}
	base := l.retryBase
	if base <= 0 {
		base = 2 * time.Second
	}
	maxDelay := l.retryMax
	if maxDelay <= 0 {
		maxDelay = 60 * time.Second
	}
	if l.retryDelay <= 0 {
		l.retryDelay = base
	} else {
		l.retryDelay *= 2
		if l.retryDelay > maxDelay {
			l.retryDelay = maxDelay
		}
	}
	l.armTimerLocked(l.retryDelay)
}

func (l *Log) write() error { return l.writeWithMode(false) }

func (l *Log) writeWithMode(scheduled bool) error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()

	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return nil
	}
	// A delayed save must not recreate a removed profile directory.
	// Leave the snapshot dirty so an explicit Flush can still save it.
	if scheduled && l.baseDir != "" {
		l.mu.Unlock()
		if _, err := os.Stat(l.baseDir); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		l.mu.Lock()
	}
	items := make([]Item, 0, len(l.watched))
	for _, it := range l.watched {
		items = append(items, it)
	}
	sortNewest(items)
	bookmarks := make([]Item, 0, len(l.bookmarks))
	for _, it := range l.bookmarks {
		bookmarks = append(bookmarks, it)
	}
	sortBookmarksNewest(bookmarks)
	folders := cloneFolders(l.folders)
	searches := append([]Query(nil), l.searches...)
	cleared := make(map[Source]time.Time, len(l.cleared))
	for src, t := range l.cleared {
		cleared[src] = t
	}
	hidden := make(map[string]time.Time, len(l.hidden))
	for k, t := range l.hidden {
		hidden[k] = t
	}
	l.dirty = false
	path, writeFn := l.path, l.writeFn
	l.mu.Unlock()

	data, err := json.Marshal(logFile{Version: 1, Watched: items, Bookmarks: bookmarks, Folders: folders, Searches: searches, Cleared: cleared, Hidden: hidden})
	if err != nil {
		l.mu.Lock()
		l.dirty = true
		l.mu.Unlock()
		return err
	}
	if werr := writeFn(path, data); werr != nil {
		l.mu.Lock()
		l.dirty = true // still owed
		l.mu.Unlock()
		return werr
	}
	l.mu.Lock()
	l.retryDelay = 0
	l.mu.Unlock()
	return nil
}

func (l *Log) pruneLocked() {
	if len(l.watched) <= maxWatched {
		return
	}
	items := make([]Item, 0, len(l.watched))
	for _, it := range l.watched {
		items = append(items, it)
	}
	sortNewest(items)
	for _, drop := range items[maxWatched:] {
		delete(l.watched, drop.Key())
	}
}

func existingAncestorDir(dir string) string {
	for cur := filepath.Clean(dir); cur != ""; {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hub-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
