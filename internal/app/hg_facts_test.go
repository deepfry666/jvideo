package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
)

// onlineHGService says when each series came out, and counts how often it is asked.
type onlineHGService struct {
	*stubHGService
	asked *atomic.Int32
}

func (s onlineHGService) OnlineTime(_ context.Context, id string) (time.Time, error) {
	s.asked.Add(1)
	if id == "1004" {
		return time.Time{}, fmt.Errorf("no page")
	}
	return time.Date(2026, 2, int(id[len(id)-1]-'0'), 9, 58, 0, 0, time.Local), nil
}

// Each drama and season of 我的追剧 and 最近观看 names its 出品方 and says when
// it came out, asked for once and kept; what is not known shows nothing (#393, #394).
func TestHGTrackNamesProducerAndRelease(t *testing.T) {
	var batches atomic.Int32
	svc := onlineHGService{&stubHGService{}, &atomic.Int32{}}
	svc.batchFn = func(_ context.Context, ids []string) ([]hg.Series, error) {
		batches.Add(1)
		var out []hg.Series
		for _, id := range ids {
			out = append(out, hg.Series{ID: id, Producer: map[string]string{"1001": "光宇", "1002": "笔尖动漫剧场", "1003": "梦绘星界"}[id]})
		}
		return out, nil
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	h := a.hg
	for i, title := range []string{"逆江湖之苍生为局", "逆江湖之苍生为局第二季", "独立短剧", "下架短剧"} {
		s := hg.Series{ID: fmt.Sprint(1001 + i), Title: title, EpisodeCount: 5}
		a.hgSetFavorite(s, true)
		if err := h.hist.RecordProgress(s, hg.Episode{ID: s.ID + "-1", Index: 1}, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		h.trackRev++
	}
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	want := []string{"上线 2026-02-01 09:58", "上线 2026-02-02 09:58", "上线 2026-02-03 09:58", "出品方 光宇", "出品方 笔尖动漫剧场", "出品方 梦绘星界"}
	for _, tab := range []string{"我的追剧 (4)", "最近观看 (4)"} {
		hgClick(t, tt, tab)
		hgClick(t, tt, "展开 2 季")
		for _, waterfall := range []bool{false, true} {
			a.setHGTrackWaterfall(waterfall)
			tt.Frame()
			waitUntil(t, a, tt, fmt.Sprintf("%s, waterfall %v", tab, waterfall), func() bool {
				for _, text := range want {
					if !tt.HasText(text) {
						return false
					}
				}
				return !h.facts.busy
			})
			if dir := os.Getenv("DY_SPLIT_SHOT"); dir != "" && tab == "我的追剧 (4)" {
				shoot(t, tt, filepath.Join(dir, fmt.Sprintf("393-waterfall-%v.png", waterfall)))
			}
		}
		a.setHGTrackWaterfall(false)
	}
	if n := svc.asked.Load(); n != 4 {
		t.Errorf("asked for release times %d times, want once for each", n)
	}
	if n := batches.Load(); n > 2 { // one of them may be the update check's
		t.Errorf("asked for the series %d times", n)
	}
	kept := loadHGFacts(a.hgDir()).byID
	if kept["1002"].Online.IsZero() || kept["1002"].Producer == nil || !kept["1004"].Online.IsZero() || kept["1004"].Producer == nil {
		t.Fatalf("kept %+v", kept)
	}
}
