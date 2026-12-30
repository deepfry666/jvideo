package hg

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// pagedHistory is an account with count series, newest first.
type pagedHistory struct {
	count   int
	failAt  int  // the offset whose page fails, 0 for none
	repeats bool // every page is the first, its offset going on
	reads   int
}

func (h *pagedHistory) CloudHistory(ctx context.Context, bookType, offset, limit int) (CloudHistoryPage, error) {
	if err := ctx.Err(); err != nil {
		return CloudHistoryPage{}, err
	}
	if bookType != BookTypeSeries {
		return CloudHistoryPage{}, nil
	}
	h.reads++
	if h.failAt > 0 && offset >= h.failAt {
		return CloudHistoryPage{}, errors.New("offline")
	}
	from := offset
	if h.repeats {
		from = 0
	}
	var page CloudHistoryPage
	for i := from; i < min(from+limit, h.count); i++ {
		page.Items = append(page.Items, CloudProgress{Series: Series{ID: fmt.Sprint(i + 1)}, EpisodeIndex: 1, UpdatedAt: time.Unix(int64(1_000_000-i), 0)})
	}
	page.NextOffset = offset + limit
	page.HasMore = h.repeats || page.NextOffset < h.count
	return page, nil
}

// The account's history is read to its end, however long (#399).
func TestReadCloudHistoryHasNoLimit(t *testing.T) {
	h := &pagedHistory{count: 3450}
	items, whole, err := ReadCloudHistory(t.Context(), h, nil)
	if err != nil || !whole || len(items) != 3450 || items[0].Series.ID != "1" || items[3449].Series.ID != "3450" {
		t.Fatalf("%d items, whole %v, %v", len(items), whole, err)
	}

	// A page that fails leaves the ones read, and says there is more.
	items, whole, err = ReadCloudHistory(t.Context(), &pagedHistory{count: 3450, failAt: 2100}, nil)
	if err != nil || whole || len(items) != 2100 {
		t.Fatalf("cut short: %d items, whole %v, %v", len(items), whole, err)
	}

	// Offsets that go on over the same rows end.
	h = &pagedHistory{count: 250, repeats: true}
	if items, _, err = ReadCloudHistory(t.Context(), h, nil); err != nil || len(items) != 100 || h.reads > 5 {
		t.Fatalf("repeating: %d items in %d reads, %v", len(items), h.reads, err)
	}

	// Rows known already end it early.
	h = &pagedHistory{count: 3450}
	items, whole, err = ReadCloudHistory(t.Context(), h, func(p CloudProgress) bool { return p.Series.ID != "1" })
	if err != nil || whole || h.reads != 2 || len(items) != 200 {
		t.Fatalf("known: %d items in %d reads, whole %v, %v", len(items), h.reads, whole, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, whole, err = ReadCloudHistory(ctx, &pagedHistory{count: 10}, nil); err == nil || whole {
		t.Fatalf("canceled: whole %v, %v", whole, err)
	}
}
