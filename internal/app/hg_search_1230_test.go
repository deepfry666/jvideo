package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"douyin/internal/hg"
)

type tabHGService struct {
	*stubHGService
	tmu   sync.Mutex
	asked []string
}

func (s *tabHGService) SearchWithOptions(_ context.Context, q, cursor string, filter hg.SearchFilter, tab string, unwatched bool) (hg.Page[hg.Series], error) {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	s.asked = append(s.asked, fmt.Sprint(q, " ", tab, " ", cursor, " ", filter, unwatched))
	n := len(s.asked)
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: fmt.Sprint("d", n), Title: fmt.Sprint(q, "剧集", n)}}, Cursor: fmt.Sprint("p", n), HasMore: n < 3}, nil
}

// 剧集 lists 红果's own tab, page after page, and 只看未看 leaves out what was
// watched, which does not end the list; each starts from its first page (#406).
func TestHGSearchDramasAndUnseen(t *testing.T) {
	svc := &tabHGService{stubHGService: &stubHGService{}}
	svc.searchFn = func(_ context.Context, q, cursor string, _ hg.SearchFilter) (hg.Page[hg.Series], error) {
		switch cursor {
		case "": // all watched
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "w1", Title: q + "看过一"}, {ID: "w2", Title: q + "看过二"}}, Cursor: "2", HasMore: true}, nil
		case "2":
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "w1", Title: q + "看过一"}, {ID: "n1", Title: q + "没看过"}}, Cursor: "4", HasMore: true}, nil
		}
		return hg.Page[hg.Series]{Items: []hg.Series{{ID: "n1", Title: q + "没看过"}}, Cursor: "6", HasMore: true}, nil
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	for _, id := range []string{"w1", "w2"} {
		if err := a.hg.hist.RecordProgress(hg.Series{ID: id, Title: "看过"}, hg.Episode{ID: id + "-1", Index: 1}, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	a.hgSearch("甜")
	done := func() bool { l := a.hg.top().search.active(); return l != nil && l.loaded && !l.loading && !l.hasMore }
	waitUntil(t, a, tt, "综合", done)
	tt.Frame()
	if !tt.HasText("甜看过一") || !tt.HasText("甜没看过") {
		t.Fatalf("综合: %q", tt.Texts())
	}
	hgClick(t, tt, "只看未看")
	waitUntil(t, a, tt, "只看未看", done)
	tt.Frame()
	if tt.HasText("甜看过一") || tt.HasText("甜看过二") || !tt.HasText("甜没看过") || !tt.HasText("按本机和已同步的账号观看记录筛选") {
		t.Fatalf("只看未看: %q", tt.Texts())
	}
	shot(t, tt, "406-unseen.png")
	hgClick(t, tt, "只看未看")
	tt.Frame()
	if !tt.HasText("甜看过一") {
		t.Fatalf("turned off: %q", tt.Texts())
	}
	hgClick(t, tt, "剧集")
	waitUntil(t, a, tt, "剧集", done)
	tt.Frame()
	if !tt.HasText("甜剧集1") || !tt.HasText("甜剧集3") || tt.HasText("甜看过一") {
		t.Fatalf("剧集: %q", tt.Texts())
	}
	svc.tmu.Lock()
	defer svc.tmu.Unlock()
	if len(svc.asked) != 3 || svc.asked[0] != "甜 剧集  false" || svc.asked[1] != "甜 剧集 p1 false" {
		t.Fatalf("asked %q", svc.asked)
	}
}
