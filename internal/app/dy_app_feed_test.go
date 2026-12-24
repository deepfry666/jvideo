package app

import (
	"slices"
	"testing"

	"douyin/internal/dy"
)

// App 推荐 follows 推荐's rules: it leaves out ads and what was shown before,
// and offers 不感兴趣.
func TestAppFeedFollowsRecommendRules(t *testing.T) {
	ad := dy.Video{ID: "ad", Ad: true}
	served := false
	p := &page{title: "App 推荐", next: func() ([]dy.Video, error) {
		if served {
			return nil, nil
		}
		served = true
		return []dy.Video{{ID: "seen"}, ad, {ID: "new"}}, nil
	}}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64), skipAds: true, mode: modeDouyin})
	a.appFeed, a.appFeedOn, a.pages = p, true, []*page{p}
	a.markNotInterested = func(string) error { return nil }
	a.keepShownInFeed([]string{"seen"})
	a.more(p)
	(<-a.posted)()
	if len(p.list) != 1 || p.list[0].v.ID != "new" {
		t.Fatalf("App 推荐 shows %d videos, want only the new one", len(p.list))
	}
	if !slices.Contains(a.shownInFeed(), "new") {
		t.Error("what App 推荐 showed is not kept for the next run")
	}
	if !a.canMarkNotInterested(p.list[0]) {
		t.Error("App 推荐 offers no 不感兴趣")
	}
}

func appFeedApp() (*app, *int) {
	restarts := 0
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64), mode: modeDouyin})
	a.appFeed = stub("App 推荐", 3)
	a.appFeed.restart = func() dy.Pager[dy.Video] {
		restarts++
		return func() ([]dy.Video, error) { return nil, nil }
	}
	return a, &restarts
}

// App 推荐 has no entry until it is switched on, and leaves the screen for
// 推荐 as it is switched off.
func TestAppFeedIsOffUnlessAskedFor(t *testing.T) {
	a, _ := appFeedApp()
	shown := func() bool {
		items, _ := a.dyDockRenderItems()
		return slices.ContainsFunc(items, func(it dyDockRenderItem) bool { return it.spec.id == dyDockApp })
	}
	if shown() {
		t.Fatal("App 推荐 shows although it is off")
	}
	a.setAppFeed(true)
	if !shown() {
		t.Fatal("App 推荐 is on and does not show")
	}
	a.pages = []*page{a.appFeed}
	a.setAppFeed(false)
	if a.cur() != a.feed || shown() || len(a.appFeed.list) != 0 {
		t.Fatalf("switched off, it is at %q with %d videos kept", a.cur().title, len(a.appFeed.list))
	}
}

// What App 推荐 showed a guest gives way as it takes the account, and back; so
// does an account's at 切换账号 and 退出登录.
func TestAppFeedLoadsAnewForAnotherLogin(t *testing.T) {
	a, restarts := appFeedApp()
	a.setAppFeedLogin(true)
	if len(a.appFeed.list) != 0 || *restarts != 1 {
		t.Fatalf("%d of the guest's videos kept, %d restarts", len(a.appFeed.list), *restarts)
	}
	a.appFeed.list = stub("", 2).list
	a.resetAccount()
	if len(a.appFeed.list) != 0 {
		t.Fatalf("%d videos of the account before kept", len(a.appFeed.list))
	}
}

// Both choices are kept, off by default, and 推荐页视图 is App 推荐's too.
func TestAppFeedSettings(t *testing.T) {
	a, _ := appFeedApp()
	if s := a.current(); s.AppFeed || s.AppFeedLogin {
		t.Fatal("App 推荐 or its use of the account is on by default")
	}
	a.setAppFeed(true)
	a.setAppFeedLogin(true)
	if s := a.current(); !s.AppFeed || !s.AppFeedLogin {
		t.Fatalf("kept as %v, %v", s.AppFeed, s.AppFeedLogin)
	}
	a.setFeedGrid(true)
	if !a.appFeed.grid || !a.feed.grid {
		t.Fatal("the grid is not both pages'")
	}
}
