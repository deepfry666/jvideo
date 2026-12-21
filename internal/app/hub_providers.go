package app

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/weread"
)

// hubEnsure sets up src's mode without entering it, so the hub can search it
// and load its covers, as entering it the first time would.
func (a *app) hubEnsure(src hub.Source) {
	if !a.isHubSourceEnabled(src) {
		return
	}
	switch src {
	case hub.Douyin:
		_ = a.ensureDouyin()
	case hub.Hongguo:
		a.ensureHG()
	case hub.Bili:
		a.ensureBili()
	case hub.Netease:
		a.ensureNetease()
	case hub.Fanqie:
		a.ensureFQ()
	case hub.Weread:
		a.ensureWR()
	}
}

// hubProviders are the modes that can answer right now: enabled, their client
// is up, and for a history, signed in. Search works signed out on every site.
func (a *app) hubProviders() []hub.Provider {
	var ps []hub.Provider
	if a.isModeEnabled(modeDouyin) && a.c != nil {
		ps = append(ps, dyHubProvider{a: a})
	}
	if a.isModeEnabled(modeHongguo) && a.hg != nil && a.hg.svc != nil {
		h := a.hg
		ps = append(ps, hgHubProvider{
			svc:   h.svc,
			hist:  h.hist,
			cloud: slices.Clone(h.auth.cloudHistory()),
			read:  h.auth.histRead,
		})
	}
	if a.isModeEnabled(modeBili) && a.bili != nil && a.bili.svc != nil {
		ps = append(ps, biliHubProvider{a: a, b: a.bili})
	}
	if a.isModeEnabled(modeNetease) && a.netease != nil && a.netease.svc != nil {
		ps = append(ps, neteaseHubProvider{a: a, n: a.netease})
	}
	if a.isModeEnabled(modeFanqie) && a.fq != nil && a.fq.svc != nil {
		ps = append(ps, fqHubProvider{svc: a.fq.svc})
	}
	if a.isModeEnabled(modeWeread) && a.wr != nil {
		ps = append(ps, wrHubProvider{client: a.wr.client})
	}
	return ps
}

// hubHistoryNow runs off the UI thread with providers captured before launch.
func (a *app) hubHistoryNow(ctx context.Context, providers []hub.Provider) []hub.Item {
	var local []hub.Item
	if a.hub != nil {
		local = a.hub.Recent(0)
	}
	server, _ := hub.RecentAll(ctx, providers)
	// Hongguo already resolved stale uploads vs intentional rewinds. Keep
	// the log's metadata, but don't let Merge's max position undo that choice.
	checkpoints := make(map[string]*hub.Item)
	for i := range local {
		if local[i].Source == hub.Hongguo {
			checkpoints[local[i].ID] = &local[i]
		}
	}
	for _, it := range server {
		if old := checkpoints[it.ID]; it.Source == hub.Hongguo && old != nil && it.WatchedAt.After(old.WatchedAt) {
			old.Progress = it.Progress
		}
	}
	visible := a.hub.Visible(hub.Merge(local, server))
	out := make([]hub.Item, 0, len(visible))
	for _, it := range visible {
		if a.isHubSourceEnabled(it.Source) {
			out = append(out, it)
		}
	}
	return out
}

// dyHubProvider is Douyin's way into the hub.
type dyHubProvider struct{ a *app }

func (p dyHubProvider) Source() hub.Source { return hub.Douyin }

func (p dyHubProvider) Recent(context.Context) ([]hub.Item, error) {
	c := p.a.c
	if c == nil || !p.a.signedIn {
		return nil, nil
	}
	vs, err := c.History()()
	if err != nil {
		return nil, err
	}
	// 观看历史 carries no watch time: its items stay undated, so they fill in
	// metadata and follow the timed ones rather than pass for just watched.
	return dyHubItems(vs, hub.Douyin), nil
}

func (p dyHubProvider) Search(_ context.Context, q string) ([]hub.Item, error) {
	c := p.a.c
	if c == nil {
		return nil, nil
	}
	vs, err := c.SearchGeneralElseVideos(q)()
	if err != nil {
		return nil, err
	}
	return dyHubItems(vs, hub.Douyin), nil
}

func dyHubItems(vs []dy.Video, src hub.Source) []hub.Item {
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if src == hub.Douyin && v.Live != nil {
			v = normalizeLiveCardVideo(v)
		}
		if v.ID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source:   src,
			ID:       v.ID,
			Title:    v.Desc,
			Author:   v.Author,
			UID:      v.AuthorUID,
			Cover:    v.Cover,
			Live:     v.Live != nil,
			Duration: v.Duration,
		})
	}
	return out
}

// Account fields belong to the UI thread. Recent can read the locked local
// store and a snapshot of the signed-in account, including an offline fallback.
type hgHubProvider struct {
	svc   hg.Service
	hist  *hg.HistoryStore
	cloud []hg.CloudProgress
	read  *hgHistoryRead
}

func (p hgHubProvider) Source() hub.Source { return hub.Hongguo }

func (p hgHubProvider) Recent(ctx context.Context) ([]hub.Item, error) {
	if p.read != nil {
		select {
		case <-p.read.done:
			p.cloud = p.read.items
		case <-ctx.Done():
		}
	}
	entries := hgMergeHistory(p.hist, p.cloud)
	out := make([]hub.Item, 0, len(entries))
	for _, e := range entries {
		out = append(out, hgHubItem(e.WatchEntry))
	}
	return out, nil
}

func hgHubItem(e hg.WatchEntry) hub.Item {
	return hub.Item{
		Source:    hub.Hongguo,
		ID:        e.SeriesID,
		Episode:   e.EpisodeIndex,
		Title:     e.Title,
		Author:    "",
		Cover:     e.CoverURL,
		Duration:  e.Duration,
		Progress:  e.Position,
		WatchedAt: e.UpdatedAt,
	}
}

func (p hgHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	page, err := p.svc.Search(ctx, q, "", hg.SearchAll)
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(page.Items))
	for _, s := range page.Items {
		if s.ID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source: hub.Hongguo,
			ID:     s.ID,
			Title:  s.Title,
			Author: strings.Join(s.Actors, " "),
			Cover:  s.CoverURL,
		})
	}
	return out, nil
}

// biliHubProvider serves Bilibili: its search, and its history when signed in.
// A Bangumi episode goes on the timeline as its season, with the episode in
// Ref, so the card reopens it in the Bangumi player.
type biliHubProvider struct {
	a *app
	b *biliApp
}

func (p biliHubProvider) Source() hub.Source { return hub.Bili }

func (p biliHubProvider) Recent(ctx context.Context) ([]hub.Item, error) {
	if !p.b.signedIn {
		return nil, nil
	}
	page, err := p.b.svc.History(ctx, bili.HistoryCursor{})
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(page.Items))
	for _, it := range page.Items {
		pos := it.Progress
		if pos < 0 { // finished
			pos = it.Video.Duration
		}
		item := hub.Item{
			Source:    hub.Bili,
			ID:        it.Video.BVID,
			Title:     it.Video.Title,
			Author:    it.Video.Owner.Name,
			Cover:     it.Video.Cover,
			Duration:  it.Video.Duration,
			Progress:  pos,
			WatchedAt: it.ViewAt,
			Ref:       it.Video.CID, // the part, as biliReportProgress records it
		}
		if it.Business == "pgc" {
			if it.SeasonID <= 0 {
				continue
			}
			item.ID, item.Ref, item.Author = biliSeasonID(it.SeasonID), it.EPID, ""
		}
		if item.ID == "" {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

// biliSeasonID is a Bangumi season's id on the timeline, one entry for the
// whole season as for a drama: "ss" and the number, as the player names it.
func biliSeasonID(season int64) string { return "ss" + strconv.FormatInt(season, 10) }

// biliSeasonOf reads a season back from biliSeasonID, 0 for a plain video.
func biliSeasonOf(id string) int64 {
	if !strings.HasPrefix(id, "ss") {
		return 0
	}
	n, _ := strconv.ParseInt(id[2:], 10, 64)
	return n
}

func (p biliHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	vs, _, err := p.b.svc.Search(ctx, q, 1)
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if v.BVID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source:   hub.Bili,
			ID:       v.BVID,
			Title:    v.Title,
			Author:   v.Owner.Name,
			Cover:    v.Cover,
			Duration: v.Duration,
		})
	}
	return out, nil
}

type neteaseHubProvider struct {
	a *app
	n *neteaseApp
}

func (p neteaseHubProvider) Source() hub.Source { return hub.Netease }

func (p neteaseHubProvider) Recent(context.Context) ([]hub.Item, error) {
	// Local hub history records played NetEase tracks automatically.
	return nil, nil
}

func (p neteaseHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	songs, _, err := p.n.svc.SearchSongs(ctx, q, 0, 10)
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(songs))
	for _, s := range songs {
		if s.ID <= 0 {
			continue
		}
		out = append(out, hub.Item{
			Source:   hub.Netease,
			ID:       strconv.FormatInt(s.ID, 10),
			Title:    s.Name,
			Author:   s.ArtistText(),
			Cover:    s.CoverURL,
			Duration: s.Duration,
		})
	}
	return out, nil
}

// fqHubProvider serves MyFanqie's built-in novel search. Reading history is
// recorded into hub.Log directly via fqRecordHubProgress when enabled, so
// Recent avoids extra work or network requests.
type fqHubProvider struct {
	svc *fq.Service
}

func (p fqHubProvider) Source() hub.Source { return hub.Fanqie }

func (p fqHubProvider) Recent(context.Context) ([]hub.Item, error) { return nil, nil }

func (p fqHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	if p.svc == nil {
		return nil, nil
	}
	res, err := p.svc.Search(ctx, q, 0, hubSearchPerSource)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	out := make([]hub.Item, 0, len(res.Items))
	for _, b := range res.Items {
		id := fqHubEncodeID(b.SourceID, b.BookID)
		if id == "" {
			continue
		}
		out = append(out, hub.Item{
			Source: hub.Fanqie,
			ID:     id,
			Title:  b.Title,
			Author: b.Author,
			Cover:  b.CoverURL,
		})
	}
	return out, nil
}

// wrHubProvider serves 微信读书's search. Its books go on the timeline as
// they are read, so Recent has none to add.
type wrHubProvider struct{ client *weread.Client }

func (p wrHubProvider) Source() hub.Source { return hub.Weread }

func (p wrHubProvider) Recent(context.Context) ([]hub.Item, error) { return nil, nil }

func (p wrHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	books, _, err := p.client.Search(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	var out []hub.Item
	for _, b := range books[:min(hubSearchPerSource, len(books))] {
		out = append(out, hub.Item{Source: hub.Weread, ID: b.ID, Title: b.Title, Author: b.Author, Cover: b.Cover})
	}
	return out, nil
}
