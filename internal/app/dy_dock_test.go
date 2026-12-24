package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func fullDouyinDockApp(t *testing.T, signedIn bool) *app {
	t.Helper()
	feed := stub("推荐", 2)
	picks := stub("精选", 2)
	picks.grid = true
	follow := stub("关注", 2)
	friends := stub("朋友", 2)
	live := stub("直播", 1)
	drama := stub("短剧", 1)
	local := stub("本地", 1)

	a := &app{
		c:       &dy.Client{},
		feed:    feed,
		picks:   picks,
		follow:  follow,
		friends: friends,
		live:    live,
		drama:   drama,
		lv:      localVideos{page: local},
		pages:   []*page{feed},
	}
	if signedIn {
		a.signedIn = true
		a.me = dy.User{ID: "u_me", Name: "测试用户"}
		a.mine = map[string]*page{
			"作品":   stub("作品", 1),
			"喜欢":   stub("喜欢", 2),
			"收藏":   stub("收藏", 2),
			"观看历史": stub("观看历史", 1),
			"稍后再看": stub("稍后再看", 1),
		}
		for _, p := range a.mine {
			p.grid = true
		}
		a.mineTab = "作品"
	}
	return a
}

func TestDouyinDockDefaultShowsLikesAndSaves(t *testing.T) {
	t.Parallel()
	t.Run("signed in", func(t *testing.T) {
		a := fullDouyinDockApp(t, true)
		tt := ui.NewTester(a.view, 1280, 960)
		tt.Frame()

		wantOrder := []string{"历史", "下载列表", "推荐", "精选", "关注", "朋友", "直播", "短剧", "我的喜欢", "我的收藏", "本地", "私信", "通知"}
		var prevY float32 = -1
		for _, label := range wantOrder {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing dock entry %q in %q", label, tt.Texts())
			}
			if r.Y <= prevY {
				t.Fatalf("dock entry %q at Y=%.1f not below previous Y=%.1f", label, r.Y, prevY)
			}
			prevY = r.Y
		}

		if err := tt.Click("我的喜欢"); err != nil {
			t.Fatalf("click 我的喜欢: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["喜欢"] || a.mineTab != "喜欢" {
			t.Fatalf("after clicking 我的喜欢: cur=%q mineTab=%q", a.cur().title, a.mineTab)
		}

		// Pressing 我的喜欢 while watching a liked video returns to its covers grid first.
		a.play(a.mine["喜欢"], 0)
		tt.Frame()
		if !a.cur().playing {
			t.Fatal("expected liked video playing")
		}
		if err := tt.Click("我的喜欢"); err != nil {
			t.Fatalf("click 我的喜欢 while playing: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["喜欢"] || a.cur().playing {
			t.Fatalf("expected return to 我的喜欢 covers grid, cur=%q playing=%v", a.cur().title, a.cur().playing)
		}

		if err := tt.Click("我的收藏"); err != nil {
			t.Fatalf("click 我的收藏: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["收藏"] || a.mineTab != "收藏" {
			t.Fatalf("after clicking 我的收藏: cur=%q mineTab=%q", a.cur().title, a.mineTab)
		}
	})

	t.Run("signed out", func(t *testing.T) {
		a := fullDouyinDockApp(t, false)
		loginCalls := 0
		a.openLoginFn = func() {
			loginCalls++
			a.loginOpen = true
		}
		tt := ui.NewTester(a.view, 1280, 960)
		tt.Frame()

		for _, tc := range []struct {
			label string
			toast string
		}{
			{"我的喜欢", "登录后可查看我的喜欢"},
			{"我的收藏", "登录后可查看我的收藏"},
		} {
			a.loginOpen = false
			tt.Frame()
			if err := tt.Click(tc.label); err != nil {
				t.Fatalf("click %s while signed out: %v", tc.label, err)
			}
			tt.Frame()
			if !a.loginOpen {
				t.Fatalf("click %s while signed out did not open login", tc.label)
			}
			if !tt.HasText(tc.toast) {
				t.Fatalf("click %s missing toast %q in %q", tc.label, tc.toast, tt.Texts())
			}
		}
		if loginCalls != 2 {
			t.Fatalf("loginCalls = %d, want 2", loginCalls)
		}
	})
}

func TestDouyinDockCustomizationAndPersistence(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := fullDouyinDockApp(t, true)
	// At 本地, the page left shown below, hiding the others moves no page (#753).
	a.pages = []*page{a.lv.page}
	a.loadSettings(file)
	if s := a.current(); s.DockOrder != nil || s.HiddenDock != nil {
		t.Fatalf("first launch saved DockOrder=%v HiddenDock=%v", s.DockOrder, s.HiddenDock)
	}

	// Normalization: ignore unknown IDs, deduplicate, append missing canonical IDs,
	// and never allow every root page to be hidden.
	parsed := parseDyDockLayout(
		[]string{"likes", "bogus", "likes", "saves"},
		[]string{"bogus", dyDockFeed, dyDockApp, dyDockPicks, dyDockFollow, dyDockFriends, dyDockLive, dyDockDrama, dyDockLikes, dyDockSaves, dyDockLocal},
	)
	wantOrder := []string{dyDockLikes, dyDockSaves, dyDockHist, dyDockDownloads, dyDockFeed, dyDockApp, dyDockPicks, dyDockFollow, dyDockFriends, dyDockLive, dyDockDrama, dyDockLocal, dyDockDM, dyDockBell}
	if got := parsed.ordered(); !slices.Equal(got, wantOrder) {
		t.Fatalf("normalized order = %v, want %v", got, wantOrder)
	}
	if parsed.isHidden(dyDockLikes, nil) {
		t.Fatal("first ordered root page should remain visible when all pages were hidden")
	}

	// Open settings UI (频道与账号 tab) and customize Douyin sidebar.
	tt := ui.NewTester(a.view, 1100, 820)
	a.openSettings(settingsChannels)
	tt.Frame()

	clickScrolled := func(label string) {
		t.Helper()
		for range 50 {
			err := tt.Click(label)
			if err == nil {
				return
			}
			if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
				t.Fatal(err)
			}
			dy := float32(120)
			if r, ok := tt.Find(label); ok && r.Y < 300 {
				dy = -120
			}
			tt.Scroll(600, 360, 0, dy)
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
		t.Fatalf("could not scroll %q into view", label)
	}

	if !tt.HasText("抖音侧栏") {
		t.Fatalf("missing 抖音侧栏 settings group: %q", tt.Texts())
	}
	if tt.HasText("重置侧栏") {
		t.Fatal("重置侧栏 should not be visible while layout matches default")
	}

	// Move 我的喜欢 up, and hide 历史, 下载列表, 私信, 通知.
	clickScrolled("我的喜欢 上移")
	tt.Frame()
	if ord := a.dyDock.ordered(); ord[8] != dyDockLikes || ord[9] != dyDockDrama {
		t.Fatalf("expected 我的喜欢 moved above 短剧, got %v", ord)
	}
	if !tt.HasText("重置侧栏") {
		t.Fatal("重置侧栏 should appear after customizing dock order")
	}

	for _, label := range []string{"显示 历史", "显示 下载列表", "显示 私信", "显示 通知"} {
		clickScrolled(label)
		tt.Frame()
	}

	// Try hiding every available root page: the last one must stay visible.
	for _, label := range []string{
		"显示 推荐", "显示 精选", "显示 关注", "显示 朋友",
		"显示 直播", "显示 短剧", "显示 我的喜欢", "显示 我的收藏", "显示 本地",
	} {
		if err := tt.Click(label); err == nil {
			tt.Frame()
		} else if strings.Contains(err.Error(), "outside the window") || strings.Contains(err.Error(), "no visible area") {
			clickScrolled(label)
			tt.Frame()
		}
	}
	avail := a.dyDockAvailablePages()
	if got := a.dyDock.visiblePageCount(avail); got != 1 {
		t.Fatalf("visible root page count = %d, want 1", got)
	}

	// Persist and reload from JSON file.
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings: %v", err)
	}
	reloaded := fullDouyinDockApp(t, true)
	reloaded.loadSettings(file)
	if !reloaded.dyDock.equal(a.dyDock) {
		t.Fatalf("reloaded dyDock mismatch: got (%v, %v), want (%v, %v)",
			reloaded.dyDock.order, reloaded.dyDock.hidden, a.dyDock.order, a.dyDock.hidden)
	}

	// Reloaded dock should render only the single remaining visible page (no leading/trailing/double dividers).
	tt2 := ui.NewTester(reloaded.view, 1100, 820)
	tt2.Frame()
	items, divs := reloaded.dyDockRenderItems()
	if len(items) != 1 || divs != 0 {
		t.Fatalf("single remaining dock item should have 0 dividers, got items=%d divs=%d", len(items), divs)
	}

	// Restore defaults via Settings button.
	a.openSettings(settingsChannels)
	tt.Frame()
	clickScrolled("恢复默认侧栏")
	tt.Frame()
	if ord, hid := a.dyDock.names(); ord != nil || hid != nil {
		t.Fatalf("after reset: order=%v hidden=%v, want nil/nil", ord, hid)
	}
	if tt.HasText("重置侧栏") {
		t.Fatal("重置侧栏 should disappear once layout is back to default")
	}
}

func TestDouyinDockShortWindowScrollProtection(t *testing.T) {
	t.Parallel()
	a := fullDouyinDockApp(t, true)
	a.dockLabels = true
	tt := ui.NewTester(a.view, 1100, 640)
	tt.Frame()

	histRect, ok := tt.Find("历史")
	if !ok {
		t.Fatalf("missing 历史 in short-window dock: %q", tt.Texts())
	}
	if histRect.Y < topBarHeight {
		t.Fatalf("dock top item overlapped topBar: hist.Y=%.1f < topBarHeight=%d", histRect.Y, topBarHeight)
	}

	// Before scrolling, the bottom-most item (本地) is clipped inside the capped scroll container
	// rather than overflowing past the bottom of the 640px window.
	if err := tt.Click("本地"); err == nil {
		t.Fatalf("expected 本地 to require scrolling in 640px window with dockLabels=true")
	}

	// Scroll the dock down and verify 本地 becomes reachable and stays within [topBarHeight, 640-dockBottomClear].
	for range 10 {
		tt.Scroll(histRect.X+histRect.W/2, histRect.Y+histRect.H/2, 0, 120)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	localRect, ok := tt.Find("本地")
	if !ok {
		t.Fatal("missing 本地 after scrolling dock")
	}
	if localRect.Y+localRect.H > 640-dockBottomClear {
		t.Fatalf("scrolled 本地 exceeded bottom clearance: bottom=%.1f > %.1f", localRect.Y+localRect.H, 640-dockBottomClear)
	}
	if err := tt.Click("本地"); err != nil {
		t.Fatalf("click scrolled 本地: %v", err)
	}
	tt.Frame()
	if a.cur() != a.lv.page {
		t.Fatalf("cur after clicking 本地 = %q, want 本地", a.cur().title)
	}
}

func TestDouyinDockEnglishLabels(t *testing.T) {
	prevLang := uiLang()
	setUILang(langEnglish)
	defer setUILang(prevLang)

	dyApp := fullDouyinDockApp(t, true)
	ttDY := ui.NewTester(dyApp.view, 1280, 960)
	ttDY.Frame()
	r, ok := ttDY.Find("My likes")
	if !ok {
		t.Fatalf("English dock missing My likes: %q", ttDY.Texts())
	}
	if _, ok := ttDY.Find("My favorites"); !ok {
		t.Fatalf("English dock missing My favorites: %q", ttDY.Texts())
	}
	ttDY.Move(r.X+r.W/2, r.Y+r.H/2)
	ttDY.Advance(400 * time.Millisecond)
	ttDY.Frame()
	if !ttDY.HasText("My likes") || !ttDY.HasText("My favorites") {
		t.Fatalf("expanded English dock missing translated labels: %q", ttDY.Texts())
	}
}
