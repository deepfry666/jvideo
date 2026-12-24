package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

func TestLocalBookmarks1195DouyinSignedOutCollectFallback(t *testing.T) {
	a := newHubApp(t)
	a.signedIn = false
	p := stub("推荐", 1)
	p.list[0].v = dy.Video{ID: "dy-42", Desc: "免登录收藏测试视频", Author: "创作者甲", Duration: 30 * time.Second}
	ready(t, p.list[0])
	a.pages = []*page{p}
	s := p.list[0]

	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏 signed out: %v", err)
	}
	tt.Frame()
	if !s.v.Saved || !a.hub.IsBookmarked(hub.Douyin, "dy-42") {
		t.Fatalf("expected signed-out collect to bookmark locally: saved=%v bookmarked=%v", s.v.Saved, a.hub.IsBookmarked(hub.Douyin, "dy-42"))
	}
	if !tt.HasText("未登录账号，已保存到「本地收藏」") {
		t.Fatalf("missing signed-out local bookmark notice; texts=%q", tt.Texts())
	}

	// Clicking again removes it from local bookmarks.
	if err := tt.Click("取消收藏"); err != nil {
		t.Fatalf("click 取消收藏 signed out: %v", err)
	}
	tt.Frame()
	if s.v.Saved || a.hub.IsBookmarked(hub.Douyin, "dy-42") {
		t.Fatalf("expected second click to remove local bookmark: saved=%v", s.v.Saved)
	}
	if !tt.HasText("已从「本地收藏」移除") {
		t.Fatalf("missing removal notice; texts=%q", tt.Texts())
	}
}

func TestLocalBookmarks1195HubSwitchFilterSearchStarRow(t *testing.T) {
	a := newHubApp(t)

	a.hub.Record(hub.Item{Source: hub.Douyin, ID: "v-hist", Title: "历史里的猫视频", Author: "铲屎官"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Hongguo, ID: "r1", Title: "东京调频电台", Author: "Japan · Music", Live: true})
	a.hub.SaveBookmark(hub.Item{Source: hub.Bili, ID: "s1::m1", Title: "沙丘2", Author: "主站"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Fanqie, ID: "n9", Title: "京都赏樱攻略", Author: "旅行家", ContentKind: "book"})

	tt := newTester(a)
	tt.Frame()

	// 1) Open 历史 and pin a watch-history row directly via its star button.
	a.openHubHistory()
	drainPost(t, a)
	tt.Frame()
	if !tt.HasText("历史里的猫视频") {
		t.Fatalf("watch history missing seeded item: %q", tt.Texts())
	}
	if err := tt.Click("本地收藏 历史里的猫视频"); err != nil {
		t.Fatalf("click row star in watch history: %v", err)
	}
	tt.Frame()
	if !a.hub.IsBookmarked(hub.Douyin, "v-hist") {
		t.Fatal("row star in watch history did not bookmark item")
	}

	// 2) Switch to 本地收藏 via header mode switcher.
	if err := tt.Click("本地收藏"); err != nil {
		t.Fatalf("click hub mode switcher 本地收藏: %v", err)
	}
	tt.Frame()
	if a.hubUI.mode != hubPanelBookmarks {
		t.Fatalf("mode = %v, want hubPanelBookmarks", a.hubUI.mode)
	}
	for _, want := range []string{"历史里的猫视频", "东京调频电台", "沙丘2", "京都赏樱攻略"} {
		if !tt.HasText(want) {
			t.Fatalf("本地收藏 missing %q: %q", want, tt.Texts())
		}
	}

	// 3) Source filter chips narrow the list.
	if err := tt.Click(hub.Bili.Label()); err != nil {
		t.Fatalf("click Bilibili chip: %v", err)
	}
	tt.Frame()
	if a.hubUI.bookmarkFilter != hub.Bili {
		t.Fatalf("bookmarkFilter = %q, want bili", a.hubUI.bookmarkFilter)
	}
	if !tt.HasText("沙丘2") || tt.HasText("东京调频电台") || tt.HasText("京都赏樱攻略") {
		t.Fatalf("filtered bookmarks mismatch: %q", tt.Texts())
	}

	// Reset filter to 全部 and filter by instant keyword search.
	if err := tt.Click("全部"); err != nil {
		t.Fatalf("click 全部 chip: %v", err)
	}
	a.hubUI.bookmarkQuery = "赏樱"
	tt.Frame()
	if !tt.HasText("京都赏樱攻略") || tt.HasText("沙丘2") || tt.HasText("东京调频电台") {
		t.Fatalf("search-filtered bookmarks mismatch: %q", tt.Texts())
	}
	a.hubUI.bookmarkQuery = ""
}
