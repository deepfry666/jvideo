package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
)

// 同音乐作品 (#428) opens from the music's name on the picture: who made it, how
// many use it and its posts, page after page, which play one after another.
// 返回 goes back to the covers, then to the video it was opened over.
func TestDyMusicVideos428(t *testing.T) {
	fail := false
	client := newDyMockClient(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/aweme/v1/web/music/aweme/":
			if fail {
				return `{"status_code":5}`
			}
			at := 0
			fmt.Sscan(r.URL.Query().Get("cursor"), &at)
			var list []string
			for i := range 12 {
				list = append(list, fmt.Sprintf(`{"aweme_id":"70000000000000%05d","desc":"作品%d","author":{"nickname":"作者%d"},"video":{"play_addr":{"url_list":["https://a.example/aweme/v1/play/?%d"]}}}`, at+i, at+i+1, at+i+1, at+i))
			}
			return fmt.Sprintf(`{"status_code":0,"cursor":%d,"has_more":%d,"aweme_list":[%s]}`, at+12, onOff(at < 24, 1, 0), strings.Join(list, ","))
		case "/aweme/v1/web/music/detail/":
			return `{"status_code":0,"music_info":{"id_str":"77","title":"晚风 (Remix)","author":"阿木","status":1,"play_url":{"url_list":["https://a.example/77.mp3"]},"user_count":240316}}`
		}
		return `{"status_code":0}`
	})
	if err := client.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".douyin.com"}}); err != nil {
		t.Fatal(err)
	}
	feed := stub("推荐", 2)
	feed.list[0].v = dy.Video{ID: "1", Author: "作者", Desc: "傍晚的海边", Music: remix1481()}
	feed.list[1].v = dy.Video{ID: "2", Author: "作者", Desc: "没有音乐"}
	a := withRoots(&app{pages: []*page{feed}, c: client, signedIn: true, posted: make(chan func(), 64), setMusicSaved: func(string, bool) error { return nil }})
	tt := newTester(a)
	tt.Move(500, 400)
	tt.Frame()
	shot(t, tt, "428-chip.png")
	clickMusic1481(t, tt, "同音乐作品")
	p := a.cur()
	waitFor(t, a, tt, func() bool { return len(p.list) >= 12 && p.musicOf != nil && p.musicOf.users > 0 })
	tt.Frame()
	shot(t, tt, "428-page.png")
	if !tt.HasText("晚风 (Remix)") || !tt.HasText("阿木") || !tt.HasText("24万 人使用") && !tt.HasText("24.0万 人使用") || !tt.HasText("作品1") {
		t.Fatalf("the page says %q", tt.Texts())
	}

	a.play(p, 11) // near the end the next page loads
	waitFor(t, a, tt, func() bool { return len(p.list) >= 24 })
	a.step(1)
	if v := p.list[p.idx].v; v.Desc != "作品13" {
		t.Fatalf("after the twelfth plays %q", v.Desc)
	}
	a.back()
	if a.cur() != p || p.playing {
		t.Fatal("返回 from a post does not show the covers")
	}
	a.back()
	tt.Frame()
	if a.cur() != feed || feed.idx != 0 || !tt.HasText("傍晚的海边") {
		t.Fatalf("返回 shows %q", a.cur().title)
	}

	// Without a music there is no way in.
	a.lastNav = time.Time{}
	a.step(1)
	tt.Move(501, 400)
	tt.Frame()
	if tt.HasText("同音乐作品") {
		t.Fatal("offered for a video without music")
	}

	// A failure says so, and is tried again.
	fail = true
	a.openMusicVideos(remix1481())
	p = a.cur()
	waitFor(t, a, tt, func() bool { return !p.fetching && p.msg != "" && tt.HasText("重试") })
	fail = false
	clickMusic1481(t, tt, "重试")
	waitFor(t, a, tt, func() bool { return len(p.list) > 0 && tt.HasText("作品1") })
}

// App 推荐 names a video's music without its address: it is asked for as the
// music is to be heard.
func TestDyMusicOfAppRecommend428(t *testing.T) {
	client := newDyMockClient(t, func(r *http.Request) string {
		if r.URL.Path == "/aweme/v1/web/music/detail/" {
			return `{"status_code":0,"music_info":{"id_str":"77","title":"晚风 (Remix)","status":1,"play_url":{"url_list":["https://a.example/77.mp3"]}}}`
		}
		return `{"status_code":0}`
	})
	if err := client.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".douyin.com"}}); err != nil {
		t.Fatal(err)
	}
	feed := stub("App 推荐", 1)
	feed.list[0].v = dy.Video{ID: "1", Music: dy.Music{ID: "77", Title: "晚风 (Remix)"}}
	var tr fakeMusicAudioTracker
	a := withRoots(&app{pages: []*page{feed}, c: client, posted: make(chan func(), 64), openMusicTrack: tr.open})
	tt := newTester(a)
	tt.Move(500, 400)
	tt.Frame()
	clickMusic1481(t, tt, "听配乐")
	waitFor(t, a, tt, func() bool { p := tr.last(); return p != nil && p.Playing() })
	if tr.last().url != "https://a.example/77.mp3" || !a.paused {
		t.Fatalf("plays %q, the video paused %v", tr.last().url, a.paused)
	}
}
