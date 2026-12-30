package hg

import (
	"context"
	"slices"
	"time"
)

// PreferCloudProgressRecord reports whether cand should replace cur when two
// cloud history rows refer to the same series across pages or book types:
// the further row, the newer of two at the same point (#1026).
func PreferCloudProgressRecord(cand, cur CloudProgress) bool {
	if Ahead(cand.EpisodeIndex, cand.Position, cur.EpisodeIndex, cur.Position) {
		return true
	}
	if Ahead(cur.EpisodeIndex, cur.Position, cand.EpisodeIndex, cand.Position) {
		return false
	}
	return cand.UpdatedAt.After(cur.UpdatedAt)
}

// MergeCloudProgressRecords picks the better of two cloud rows for the same
// series and preserves any non-empty metadata from the other row.
func MergeCloudProgressRecords(cur, cand CloudProgress) CloudProgress {
	best, other := cur, cand
	if PreferCloudProgressRecord(cand, cur) {
		best, other = cand, cur
	}
	best.Series = fillSeries(best.Series, other.Series)
	if best.EpisodeCount == 0 {
		best.EpisodeCount = other.EpisodeCount
	}
	if best.Series.EpisodeCount == 0 {
		best.Series.EpisodeCount = best.EpisodeCount
	}
	if best.EpisodeID == "" && best.EpisodeIndex == other.EpisodeIndex {
		best.EpisodeID = other.EpisodeID
	}
	if best.Duration == 0 && best.EpisodeIndex == other.EpisodeIndex {
		best.Duration = other.Duration
	}
	if best.BookType == 0 {
		best.BookType = other.BookType
	}
	return best
}

// CloudHistoryAPI is the account's history, a page at a time.
type CloudHistoryAPI interface {
	CloudHistory(ctx context.Context, bookType, offset, limit int) (CloudHistoryPage, error)
}

const (
	cloudHistoryPage = 100
	// cloudHistoryStale is how many pages in a row may bring no series not
	// read before: offsets that go on without end repeat what they gave.
	cloudHistoryStale = 3
)

// cloudHistoryPageTimeout bounds one page, as the history may have any number.
var cloudHistoryPageTimeout = 20 * time.Second

// ReadCloudHistory pages through the account's whole history of series,
// long-form albums, and single videos, newest first; the best row of a series
// wins. Albums and single videos are extra: when they fail to load, the series
// still count. whole is false when a page failed or ctx ended on the way:
// items are then not all there are.
//
// known, if not nil, tells a row the caller has as it is. The pages come
// newest first, so one of those alone ends the reading of its book type, and
// whole is false.
func ReadCloudHistory(ctx context.Context, api CloudHistoryAPI, known func(CloudProgress) bool) (items []CloudProgress, whole bool, err error) {
	at := map[string]int{}
	whole = true
	for _, bookType := range []int{BookTypeSeries, BookTypeAlbum, BookTypeSingle} {
		read, stale := 0, 0
		seen := map[string]bool{}
		for offset := 0; ; {
			pctx, cancel := context.WithTimeout(ctx, cloudHistoryPageTimeout)
			page, err := api.CloudHistory(pctx, bookType, offset, cloudHistoryPage)
			cancel()
			if err != nil {
				if bookType == BookTypeSeries && read == 0 {
					return nil, false, err
				}
				whole = false
				break
			}
			read += len(page.Items)
			fresh, unknown := false, false
			for _, p := range page.Items {
				fresh = fresh || !seen[p.Series.ID]
				seen[p.Series.ID] = true
				unknown = unknown || known == nil || !known(p)
				if i, ok := at[p.Series.ID]; !ok {
					at[p.Series.ID] = len(items)
					items = append(items, p)
				} else {
					items[i] = MergeCloudProgressRecords(items[i], p)
				}
			}
			if stale++; fresh {
				stale = 0
			}
			if !page.HasMore || page.NextOffset <= offset || stale >= cloudHistoryStale {
				break
			}
			if len(page.Items) > 0 && !unknown {
				whole = false
				break
			}
			offset = page.NextOffset
		}
	}
	SortCloudHistory(items)
	return items, whole, nil
}

// SortCloudHistory puts the newest first.
func SortCloudHistory(items []CloudProgress) {
	slices.SortStableFunc(items, func(x, y CloudProgress) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
}
