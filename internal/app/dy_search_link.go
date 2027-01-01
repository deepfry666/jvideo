package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

func init() {
	for zh, en := range map[string]string{
		"打不开这个链接：%s":      "Couldn't open this link: %s",
		"正在打开抖音链接…":       "Opening the Douyin link…",
		"这个链接里没有能打开的抖音内容": "Nothing on Douyin to open at this link",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

var (
	// webURLPattern finds the web addresses written in a text. Chinese words
	// run on after an address without a space, so only what an address may hold
	// counts.
	webURLPattern = regexp.MustCompile(`(?i)https?://[A-Za-z0-9\-._~:/?#\[\]@!$&'()*+,;=%]+`)
	// dyBareLink is a Douyin address without its https://. It has a path: the
	// site's name alone is a word like any other.
	dyBareLink = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9\-._~:/?#@&=%])((?:[a-z0-9\-]+\.)*(?:ies)?douyin\.com/[A-Za-z0-9\-._~:/?#\[\]@!$&'()*+,;=%]+)`)
	dyLinkHost = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9\-]+\.)*(?:(?:ies)?douyin\.com|webcast\.amemv\.com)/.`)

	dyLiveLink      = regexp.MustCompile(`(?i)(?://live\.douyin\.com|douyin\.com/(?:root|follow)/live)/([0-9]+)`)
	dyLiveShareLink = regexp.MustCompile(`(?i)/(?:webcast/reflow|share/live)/[0-9]+`) // names the room, not its web_rid
)

// searchedDouyinLink is the Douyin link in q, typed or pasted in the search
// box with or without https:// and the share text around it, or "".
func searchedDouyinLink(q string) string {
	link := webURLPattern.FindString(q)
	if link == "" {
		if m := dyBareLink.FindStringSubmatch(q); m != nil {
			link = "https://" + m[1]
		}
	}
	if link = strings.TrimRight(link, ".,;:!?)]'"); !dyLinkHost.MatchString(link) {
		return ""
	}
	return link
}

// openSearchedLink opens what a Douyin link in the search box names (#424). It
// reports false for what is to be searched for as words.
func (a *app) openSearchedLink(q string) bool {
	link := searchedDouyinLink(q)
	if link == "" {
		return false
	}
	a.toast = "正在打开抖音链接…"
	open := func(link string) {
		if m := dyLiveLink.FindStringSubmatch(link); m != nil {
			a.hubOpenDouyinLive(hub.Item{ID: m[1], Title: "直播"})
		} else if !a.openDouyinLink(link) { // a dead short link leads to Douyin's home page
			a.toast = "这个链接里没有能打开的抖音内容"
		}
	}
	if !dy.IsShortLink(link) && !dyLiveShareLink.MatchString(link) {
		open(link)
		return true
	}
	if a.c == nil {
		a.toast = "抖音尚未连接，请稍后重试"
		return true
	}
	c, from := a.c, a.cur()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		to, err := link, error(nil)
		if dy.IsShortLink(link) {
			to, err = c.ResolveShortLink(ctx, link)
		}
		if err == nil && dyLiveShareLink.MatchString(to) {
			var room string
			if room, _, err = c.ResolveLiveShare(ctx, to); err == nil {
				to = "https://live.douyin.com/" + room
			}
		}
		a.post(func() {
			switch {
			case a.mode != modeDouyin || a.cur() != from: // gone elsewhere meanwhile
			case err != nil:
				a.toast = "打不开这个链接：" + err.Error()
			default:
				open(to)
			}
		})
	}()
	return true
}
