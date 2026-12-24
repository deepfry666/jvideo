package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

// A folder made from the picker takes works of several platforms; the folder,
// platform and 视频/图文 filters stack; removing and deleting keep the
// bookmarks (#1367).
func TestBookmarkFolders1367(t *testing.T) {
	a := newHubApp(t)
	a.hub.SaveBookmark(hub.Item{Source: hub.Bili, ID: "BV1", Title: "B站视频", Duration: time.Minute})
	a.hub.SaveBookmark(hub.Item{Source: hub.Fanqie, ID: "n1", Title: "番茄图文"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Douyin, ID: "1", Title: "抖音旧图文"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Douyin, ID: "2", Title: "抖音视频", Duration: time.Minute})
	tt := newTester(a)
	tt.SetSize(1280, 820)
	a.openHubBookmarks()
	tt.Frame()
	shows := func(when string, want ...string) {
		t.Helper()
		for _, title := range []string{"B站视频", "番茄图文", "抖音旧图文", "抖音视频"} {
			if in := strings.Contains(strings.Join(want, "\n"), title); tt.HasText(title) != in {
				t.Fatalf("%s: %q shown = %v; texts=%q", when, title, !in, tt.Texts())
			}
		}
	}

	clickAll(t, tt, "选择本地收藏夹 B站视频", "收藏夹名称")
	tt.Type("a")
	tt.Frame()
	clickAll(t, tt, "确认") // the name typed is the folder meant
	if fs := a.hub.Folders(); len(fs) != 1 || fs[0].Name != "a" || len(fs[0].Items) != 1 {
		t.Fatalf("folders = %+v", fs)
	}
	for _, title := range []string{"番茄图文", "抖音旧图文"} {
		clickAll(t, tt, "选择本地收藏夹 "+title)
		id := a.hub.Folders()[0].ID
		if a.bookmarkPick.selected[id] {
			t.Fatal("the folder is checked for a work not in it")
		}
		a.bookmarkPick.selected[id] = true
		clickAll(t, tt, "确认")
	}

	clickAll(t, tt, "只看图文")
	shows("图文", "番茄图文", "抖音旧图文")
	clickAll(t, tt, "只看视频")
	shows("视频", "B站视频", "抖音视频")
	clickAll(t, tt, "a")
	shows("视频 in a", "B站视频")
	clickAll(t, tt, "只看图文", "抖音")
	shows("图文 of 抖音 in a", "抖音旧图文")

	clickAll(t, tt, "移出收藏夹 抖音旧图文")
	if n := a.hub.BookmarkCount(); n != 4 {
		t.Fatalf("taking a work out of a folder left %d bookmarks", n)
	}
	clickAll(t, tt, "重命名收藏夹")
	a.hubUI.folderName = "看完再看"
	clickAll(t, tt, "保存")
	if fs := a.hub.Folders(); fs[0].Name != "看完再看" || len(fs[0].Items) != 2 {
		t.Fatalf("renamed = %+v", fs)
	}
	clickAll(t, tt, "删除收藏夹", "确认删除", "全部类型")
	a.hubUI.bookmarkFilter = ""
	tt.Frame()
	if len(a.hub.Folders()) != 0 {
		t.Fatal("folder not deleted")
	}
	shows("after deleting the folder", "B站视频", "番茄图文", "抖音旧图文", "抖音视频")
}

// A work of a mode turned off says so and stays on the panel.
func TestBookmarkOfDisabledMode1367(t *testing.T) {
	a := newHubApp(t)
	a.hub.SaveBookmark(hub.Item{Source: hub.Bili, ID: "BV1", Title: "关掉的模式"})
	a.enabledModes = []appMode{modeDouyin}
	tt := newTester(a)
	tt.SetSize(1280, 820)
	a.openHubBookmarks()
	tt.Frame()
	clickAll(t, tt, "关掉的模式")
	if !a.hubUI.open || a.mode != modeDouyin || !tt.HasText("「"+hub.Bili.Label()+"」没有启用，在设置里打开后才能播放") {
		t.Fatalf("open=%v mode=%v: %q", a.hubUI.open, a.mode, tt.Texts())
	}
}

func TestDouyinBookmarkKind1367(t *testing.T) {
	a := newHubApp(t)
	for _, tc := range []struct {
		v    dy.Video
		want string
	}{
		{dy.Video{ID: "v", PlayURL: "https://x/v.mp4", Duration: time.Second}, "video"},
		{dy.Video{ID: "p", AwemeType: 68, Album: &dy.PhotoAlbum{Photos: []dy.Photo{{URL: "https://x/1.jpg"}}}}, "gallery"},
	} {
		s := &slot{v: tc.v}
		a.toggleDouyinLocalBookmark(s)
		if bm := a.hub.Bookmarks()[0]; bm.ID != tc.v.ID || bm.ContentKind != tc.want {
			t.Errorf("bookmark = %+v, want kind %q", bm, tc.want)
		}
		a.toggleDouyinLocalBookmark(s)
	}
}

func TestBiliPlayerLocalBookmark1367(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "stream ready", func() bool { return a.bili.player != nil && a.bili.player.pl.vp != nil })
	l, err := hub.OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	a.hub = l
	tt.SetSize(1440, 900)
	tt.Frame()
	clickAll(t, tt, "加入本地收藏")
	bvid := a.bili.player.video.BVID
	if bms := a.hub.Bookmarks(); len(bms) != 1 || bms[0].Source != hub.Bili || bms[0].ID != bvid || bms[0].Title == "" {
		t.Fatalf("bookmarks = %+v, want %s", bms, bvid)
	}
	tt.Advance(6 * time.Second) // the toast, which lies over the bar, goes
	tt.Frame()
	clickAll(t, tt, "选择本地收藏夹")
	if !a.bookmarkPick.open || a.bookmarkPick.item.ID != bvid {
		t.Fatalf("picker = %+v", a.bookmarkPick)
	}
	a.bookmarkPick.open = false
	tt.SetSize(1060, 760)
	tt.Move(300, 300)
	a.biliWatchLayout = "immersive"
	tt.SetSize(1280, 800)
	tt.Frame()
	clickAll(t, tt, "详情")
}

// 抖音's 收藏 popover leads to the local folders, signed in or not.
func TestDouyinCollectPopoverLocalFolder1367(t *testing.T) {
	p := stub("推荐", 1)
	p.list[0].v.ID = "dy-42"
	a := withRoots(&app{pages: []*page{p}, c: &dy.Client{}, paused: true})
	a.hub, _ = hub.OpenLog("")
	tt := newTester(a)
	tt.Frame()
	star, ok := tt.Find("收藏")
	if !ok {
		t.Fatal("no 收藏")
	}
	tt.Move(star.X+star.W/2, star.Y+star.H/2)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	clickAll(t, tt, "加入本地收藏夹…")
	if !a.bookmarkPick.open || a.bookmarkPick.item.ID != "dy-42" {
		t.Fatalf("picker = %+v", a.bookmarkPick)
	}
}

// 本地收藏 and its folders go with the settings backup, and a restore adds to
// what is here.
func TestBookmarksInSettingsBackup(t *testing.T) {
	src := settingsApp(t, "{}")
	src.hub, _ = hub.OpenLog("")
	src.hub.SaveBookmark(hub.Item{Source: hub.Bili, ID: "BV1", Title: "一"})
	f, err := src.hub.CreateFolder("周末")
	if err != nil {
		t.Fatal(err)
	}
	src.hub.SetBookmarkFolders(hub.Item{Source: hub.Hongguo, ID: "h1", Title: "二"}, []string{f.ID})
	b, err := src.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dst := settingsApp(t, "{}")
	dst.hub, _ = hub.OpenLog("")
	dst.hub.SaveBookmark(hub.Item{Source: hub.Douyin, ID: "d1", Title: "本机的"})
	if _, err := dst.hub.CreateFolder("周末"); err != nil {
		t.Fatal(err)
	}
	for range 2 { // restoring twice changes nothing more
		if _, err := dst.restoreSettings(b); err != nil {
			t.Fatal(err)
		}
	}
	fs := dst.hub.Folders()
	if dst.hub.BookmarkCount() != 3 || len(fs) != 1 || !slices.Equal(fs[0].Items, []string{hub.Item{Source: hub.Hongguo, ID: "h1"}.Key()}) {
		t.Fatalf("%d bookmarks, folders %+v", dst.hub.BookmarkCount(), fs)
	}
}
