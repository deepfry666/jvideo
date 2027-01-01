package app

import (
	"strings"
	"time"
)

// mineAwayFor is how long after 我的 was left its 喜欢, 收藏 and 稍后再看 load
// anew, for what changed on a phone or the web. Left for less, they keep where
// they were scrolled to.
const mineAwayFor = time.Minute

// markMineDirty has the tab of 我的 load anew when next shown: something here
// put a video in it, or took one out (#421).
func (a *app) markMineDirty(tab string) {
	if p := a.mine[tab]; p != nil {
		p.dirty = true
	}
}

// mineLeft notes that the root p is left, if it is a tab of 我的.
func (a *app) mineLeft(p *page) {
	if a.isMine(p) {
		p.seenAt = a.clockNow()
	}
}

// mineStale tells whether the tab of 我的 is to load anew as it shows: changed
// here, or left mineAwayFor ago. It is kept while it shows, plays a video or
// has a page open over it, while it is searched or 下载全部 goes through it,
// and while 收藏 lists its 音乐 or 合集.
func (a *app) mineStale(tab string) bool {
	p := a.mine[tab]
	if p == nil || tab != "喜欢" && tab != "收藏" && tab != "稍后再看" ||
		p.restart == nil || len(a.pages) == 0 || a.pages[0] == p || len(a.stacks[p]) > 1 || p.playing ||
		strings.TrimSpace(p.find.query) != "" || p.dramas != nil || p.music != nil ||
		a.dl.batch != nil && a.dl.batch.from == tab {
		return false
	}
	return p.dirty || !p.seenAt.IsZero() && a.clockNow().Sub(p.seenAt) >= mineAwayFor
}
