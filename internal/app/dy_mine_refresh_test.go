package app

import (
	"errors"
	"testing"
	"time"

	"douyin/internal/dy"
)

// mineRefreshApp is 我的 with a 喜欢 and a 收藏 that count how often they load
// from the top, opened from 推荐 on a clock of its own.
func mineRefreshApp(t *testing.T) (a *app, now *time.Time, loads map[string]int) {
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now, loads = &at, map[string]int{}
	a = withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16), signedIn: true, now: func() time.Time { return at }})
	a.mine, a.mineTab = map[string]*page{}, "喜欢"
	for _, tab := range []string{"喜欢", "收藏"} {
		restart := func() dy.Pager[dy.Video] {
			loads[tab]++
			sent := false
			return func() ([]dy.Video, error) {
				if sent {
					return nil, nil
				}
				sent = true
				return []dy.Video{{ID: tab + "1"}, {ID: tab + "2"}}, nil
			}
		}
		p := &page{title: tab, grid: true, restart: restart}
		p.next = restart()
		a.mine[tab] = p
	}
	return a, now, loads
}

func (a *app) loaded(t *testing.T, tab string) {
	t.Helper()
	drain(t, a, func() bool { return !a.mine[tab].fetching })
}

// 喜欢 keeps its list and where it was scrolled to, till a like made here or a
// while away calls for a new one (#421).
func TestMineLoadsAnewAfterAChange421(t *testing.T) {
	a, now, loads := mineRefreshApp(t)
	feed, likes := a.pages[0], a.mine["喜欢"]
	a.showMine("喜欢")
	a.more(likes)
	a.loaded(t, "喜欢")
	kept := likes.list[0]
	show := func(what string, want int) {
		t.Helper()
		a.showMine("喜欢")
		a.more(likes)
		a.loaded(t, "喜欢")
		if loads["喜欢"] != want || a.cur() != likes || len(likes.list) == 0 {
			t.Fatalf("%s: loaded %d times, want %d; %d listed", what, loads["喜欢"], want, len(likes.list))
		}
	}

	// A video of the list and back, however long it played: as it was.
	a.play(likes, 1)
	*now = now.Add(time.Hour)
	a.back()
	if likes.list[0] != kept || loads["喜欢"] != 1 {
		t.Fatalf("back from a video: loaded %d times", loads["喜欢"])
	}
	a.root(feed)
	*now = now.Add(mineAwayFor / 2)
	show("away a moment", 1)
	a.root(feed)
	*now = now.Add(mineAwayFor)
	show("away long", 2)

	like := func(err error) {
		t.Helper()
		a.setLiked = func(string, bool) error { return err }
		s := &slot{v: dy.Video{ID: "9"}}
		a.like(s)
		drain(t, a, func() bool { return !s.liking })
	}
	a.root(feed)
	like(errors.New("网络断了"))
	show("a like refused", 2)
	a.root(feed)
	like(nil)
	show("a like", 3)
	if likes.dirty {
		t.Fatal("still marked as changed")
	}

	// What is being looked for stays as found; so does a video left playing.
	a.root(feed)
	like(nil)
	likes.find.query = "猫"
	show("searched", 3)
	likes.find = mineFind{}
	a.root(feed)
	a.dl.batch = &dyBatch{from: "喜欢"}
	show("下载全部 in it", 3)
	a.dl.batch = nil
	a.play(likes, 0)
	a.root(feed)
	show("left playing", 3)
	a.back()
	a.root(feed)
	show("the like at last", 4)
}

// The account card's covers follow a like too, without 喜欢 being opened, and
// a list that fails to load is not asked for on every frame.
func TestAccountCardCoversAfterALike421(t *testing.T) {
	a, _, loads := mineRefreshApp(t)
	likes := a.mine["喜欢"]
	a.warmLikes()
	a.loaded(t, "喜欢")
	a.warmLikes()
	if loads["喜欢"] != 1 || len(likes.list) != 2 {
		t.Fatalf("loaded %d times, %d listed", loads["喜欢"], len(likes.list))
	}
	a.markMineDirty("喜欢")
	likes.restart = func() dy.Pager[dy.Video] {
		loads["喜欢"]++
		return func() ([]dy.Video, error) { return nil, errors.New("网络断了") }
	}
	for range 3 {
		a.warmLikes()
		a.loaded(t, "喜欢")
	}
	if loads["喜欢"] != 2 || likes.msg == "" {
		t.Fatalf("loaded %d times, says %q", loads["喜欢"], likes.msg)
	}
}
