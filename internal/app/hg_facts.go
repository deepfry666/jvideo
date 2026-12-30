package app

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func init() { enText["上线 %s"] = "Released %s" }

const (
	hgFactsBatch = 10          // series one request asks about
	hgFactsPass  = 100         // series asked about before a pause
	hgFactsRetry = time.Minute // after a failed request, or with more left to ask
)

// hgFact is what 追剧 says of a series that neither the shelf nor the history
// has. Neither changes, so it is asked for once and kept.
type hgFact struct {
	Online time.Time `json:"online,omitzero"` // when it came out (#393)
	// Producer is its 出品方, "" for one Hongguo names none of and nil until
	// asked (#394).
	Producer *string `json:"producer,omitempty"`
}

type hgFacts struct {
	path string
	byID map[string]hgFact
	busy bool
	next time.Time      // when to look again for series to ask about
	seen hgTrackVersion // the lists last looked through

	onlineAsked map[string]bool // series whose Online was asked for in this run
	onlineSlots chan struct{}   // held while one is
}

func loadHGFacts(dir string) hgFacts {
	f := hgFacts{byID: map[string]hgFact{}, onlineAsked: map[string]bool{}, onlineSlots: make(chan struct{}, 2)}
	if dir == "" {
		return f
	}
	f.path = filepath.Join(dir, "hg-series-facts.json")
	if data, err := os.ReadFile(f.path); err == nil {
		if json.Unmarshal(data, &f.byID) != nil || f.byID == nil {
			f.byID = map[string]hgFact{}
		}
	}
	return f
}

func (f *hgFacts) save() {
	if f.path != "" {
		writeJSONAtomic(f.path, f.byID)
	}
}

// noteProducers keeps who made the series ids, asked about with got the answer.
func (f *hgFacts) noteProducers(ids []string, got []hg.Series) {
	names := make(map[string]string, len(ids))
	for _, id := range ids {
		names[id] = ""
	}
	for _, s := range got {
		names[s.ID] = s.Producer
	}
	delete(names, "")
	for id, name := range names {
		known := f.byID[id]
		known.Producer = &name
		f.byID[id] = known
	}
	f.save()
}

// hgLoadProducers asks who made the series of entries, those 追剧 shows, that
// is not known.
func (a *app) hgLoadProducers(c *ui.Context, h *hgApp, lists ...[]hgTrackEntry) {
	f, now := &h.facts, c.Now()
	if h.svc == nil || f.busy || h.updates.busy { // the update check tells of those it asks about
		return
	}
	if f.seen == h.trackCache.watch && (f.next.IsZero() || now.Before(f.next)) {
		if !f.next.IsZero() {
			c.After(f.next.Sub(now))
		}
		return
	}
	f.seen, f.next = h.trackCache.watch, time.Time{}
	var ids []string
	asked := map[string]bool{}
	for _, e := range slices.Concat(lists...) {
		if e.SeriesID == "" || asked[e.SeriesID] || f.byID[e.SeriesID].Producer != nil {
			continue
		}
		if len(ids) == hgFactsPass {
			f.next = now.Add(hgFactsRetry)
			break
		}
		asked[e.SeriesID] = true
		ids = append(ids, e.SeriesID)
	}
	if len(ids) == 0 {
		return
	}
	f.busy = true
	svc := h.svc
	go func() {
		var failed error
		for batch := range slices.Chunk(ids, hgFactsBatch) {
			ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
			got, err := svc.GetSeriesBatch(ctx, batch)
			cancel()
			if err != nil {
				failed = err
				break
			}
			a.post(func() { f.noteProducers(batch, got) })
		}
		a.post(func() {
			f.busy = false
			if failed != nil {
				log.Printf("hongguo: producers of 追剧: %v", failed)
				f.next = time.Now().Add(hgFactsRetry)
			}
		})
	}()
}

// hgOnlineText is when series id came out, "" until known. The first card to
// show the series asks.
func (a *app) hgOnlineText(h *hgApp, id string) string {
	f := &h.facts
	if at := f.byID[id].Online; !at.IsZero() {
		return "上线 " + at.Local().Format("2006-01-02 15:04")
	}
	svc, ok := h.svc.(interface {
		OnlineTime(ctx context.Context, seriesID string) (time.Time, error)
	})
	if !ok || id == "" || f.onlineAsked[id] {
		return ""
	}
	f.onlineAsked[id] = true
	go func() {
		f.onlineSlots <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		at, err := svc.OnlineTime(ctx, id)
		cancel()
		<-f.onlineSlots
		if err != nil {
			return
		}
		a.post(func() {
			known := f.byID[id]
			known.Online = at
			f.byID[id] = known
			f.save()
		})
	}()
	return ""
}

// hgFactsLabels says who made series id and when it came out, each once known.
func (a *app) hgFactsLabels(c *ui.Context, h *hgApp, id string, size float32) {
	if name := h.facts.byID[id].Producer; name != nil && *name != "" {
		ui.Text(c, tl("出品方 "+*name)).FontSize(size).TextColor(pal.muted).SingleLine().MaxWidth(200).Shrink(1).MinWidth(0)
	}
	if text := a.hgOnlineText(h, id); text != "" {
		ui.Text(c, tl(text)).FontSize(size).TextColor(pal.faint).SingleLine().Shrink(0)
	}
}

type hgContentTyper interface {
	NoteContentType(id string, contentType int)
}

// hgNoteContentType tells the service what s is known to be here, so that the
// account's shelf takes it as that: a 合集 or a single video is kept there
// under a type of its own (#405).
func hgNoteContentType(h *hgApp, s hg.Series) {
	svc, ok := h.svc.(hgContentTyper)
	if !ok {
		return
	}
	contentType := s.ContentType
	if contentType == 0 {
		if d := h.detailCache[s.ID]; d != nil {
			contentType = d.series.ContentType
		}
	}
	if contentType == 0 {
		switch h.auth.histBy[s.ID].BookType {
		case hg.BookTypeAlbum:
			contentType = hg.ContentTypeAlbum
		case hg.BookTypeSingle:
			contentType = hg.ContentTypePUGC
		}
	}
	if contentType == 0 {
		for _, f := range h.auth.favs {
			if f.Series.ID == s.ID {
				contentType = f.Series.ContentType
			}
		}
	}
	svc.NoteContentType(s.ID, contentType)
}
