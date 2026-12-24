package app

import (
	"testing"
	"time"

	"douyin/internal/fq"
)

func TestFQRemoveOneRecentBook(t *testing.T) {
	a, tt := newFQTestApp(t, nil)
	f := a.ensureFQ()
	for i, title := range []string{"甲书", "乙书"} {
		id := []string{"7100000000000000001", "7100000000000000002"}[i]
		if _, err := f.svc.AddToShelf(fq.ShelfItem{BookID: id, Title: title, LastItemID: "c3", LastOrder: 3, LastReadAt: time.Now().Add(-time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	f.reloadLocal()
	a.switchMode(modeFanqie)
	a.fqSelectRoot(fqRootRecent)
	tt.Frame()
	if len(f.recent) != 2 {
		t.Fatalf("recent %+v", f.recent)
	}
	if err := tt.Click("从阅读历史移除，进度和书架不变"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(f.recent) != 1 || f.recent[0].Title != "乙书" || tt.HasText("甲书") {
		t.Fatalf("after removing 甲书: %+v", f.recent)
	}
	it, ok := f.shelfLookup("", "7100000000000000001")
	if !ok || !it.InShelf || it.LastOrder != 3 {
		t.Fatalf("shelf and progress must stay: %+v", it)
	}
	it.LastReadAt = time.Now()
	if _, err := f.svc.SetProgress(it); err != nil {
		t.Fatal(err)
	}
	f.reloadLocal()
	if len(f.recent) != 2 {
		t.Fatalf("reading again must bring it back: %+v", f.recent)
	}
}
