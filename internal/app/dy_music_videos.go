package app

import (
	"log"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// 同音乐作品 (#428): the posts that use the music of a video, opened from the
// music's name on the picture, 更多 or the saved music. Its covers play on from
// one to the next as an author's do, and 返回 goes back to the video.

// dyMusicVideos is what the page of a music says over its posts.
type dyMusicVideos struct {
	music dy.Music
	users int64 // how many posts use it, 0 till told
}

func (a *app) openMusicVideos(m dy.Music) {
	if a.c == nil || m.ID == "" {
		return
	}
	a.stopDyMusic(false)
	if p := a.cur(); p.musicOf != nil && p.musicOf.music.ID == m.ID { // one of its own posts plays
		a.back()
		return
	}
	client, of := a.c, &dyMusicVideos{music: m}
	restart := func() dy.Pager[dy.Video] { return client.MusicVideos(m.ID) }
	p := &page{title: "同音乐作品", grid: true, covers: portraitCovers, next: restart(), restart: restart, musicOf: of}
	a.open(p)
	a.more(p)
	go func() {
		got, users, err := client.MusicInfo(m.ID)
		a.post(func() {
			if err != nil { // the posts are listed without it
				log.Printf("douyin: music %s: %v", m.ID, err)
				return
			}
			if got.ID != m.ID {
				got.ID = m.ID // as the video names it, which saving goes by
			}
			of.music, of.users = got, users
		})
	}()
}

func (a *app) musicVideosHeader(c *ui.Context, p *page) {
	m := p.musicOf.music
	ui.Row(c.Key("music-videos-head")).Padding(0, 24, 14, 24).Gap(14).AlignItems(ui.Center).Children(func() {
		a.musicCover(c, m, 56, false, false)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
			ui.Text(c, rawStr(firstNonEmptyStr(m.Title, tl("视频原声")))).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if m.Author != "" {
					ui.Text(c, rawStr(m.Author)).FontSize(12.5).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
				}
				if n := p.musicOf.users; n > 0 {
					ui.Text(c, tl(count(int(n))+" 人使用")).FontSize(12.5).TextColor(pal.faint).SingleLine().Shrink(0)
				}
			})
		})
		saved := a.musicSaved(m)
		b := ui.Button(c.Key("music-save"), tl(onOff(saved, "取消收藏音乐", "收藏音乐")))
		if b.Clicked() {
			a.toggleMusicSaved(m)
		}
	})
}
