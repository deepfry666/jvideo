package app

import (
	"cmp"
	"slices"

	"douyin/internal/dy"
)

// Douyin's search index says who is on air ten minutes late and more: the
// accounts found are looked at again here (upstream #1301).

// dyLiveKey names a room among those shown together.
func dyLiveKey(v dy.Video) string {
	switch {
	case v.Live == nil:
		return v.ID
	case v.Live.WebRID != "":
		return v.Live.WebRID
	case v.Live.RoomID != "":
		return "room:" + v.Live.RoomID
	}
	return cmp.Or(v.AuthorID, v.ID)
}

// liveUsers is the rooms of the accounts on air, each once.
func liveUsers(us []dy.User) []dy.Video {
	var out []dy.Video
	seen := map[string]bool{}
	for _, u := range us {
		if u.Live == nil || u.Live.Live == nil || seen[dyLiveKey(*u.Live)] {
			continue
		}
		seen[dyLiveKey(*u.Live)] = true
		out = append(out, *u.Live)
	}
	return out
}

// withFollowsLive marks the accounts in us that 关注 already knows to be on air.
func (a *app) withFollowsLive(us []dy.User) []dy.User {
	out := slices.Clone(us)
	for i, u := range out {
		if u.Live != nil || u.ID == "" {
			continue
		}
		if at := slices.IndexFunc(a.followLive, func(v dy.Video) bool { return v.AuthorID == u.ID && v.Live != nil && !v.Live.Ended }); at >= 0 {
			v := a.followLive[at]
			out[i].Live = &v
		}
	}
	return out
}

// loadSearchUsers loads the accounts atop a search, again when it is
// refreshed; one overtaken by a refresh is dropped.
func (a *app) loadSearchUsers(p *page) {
	q, gen, c := p.query, p.gen, a.c
	if c == nil {
		return
	}
	go func() {
		us, err := c.SearchUsers(q)
		if err != nil {
			return
		}
		a.post(func() {
			if p.gen == gen {
				p.users = a.withFollowsLive(us)
			}
		})
	}()
}

// searchLivePager finds the rooms on air for q. When Douyin lists none yet,
// the accounts found that are on air stand in.
func (a *app) searchLivePager(q string) dy.Pager[dy.Video] {
	c := a.c
	next, first := c.SearchLive(q), true
	return func() ([]dy.Video, error) {
		vs, err := next()
		if !first || err != nil || len(vs) > 0 {
			first = false
			return vs, err
		}
		first = false
		us, err := c.SearchUsers(q)
		if err != nil {
			return nil, nil // the search itself found nothing
		}
		return liveUsers(us), nil
	}
}
