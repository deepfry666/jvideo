package app

import "github.com/egoist/mygo/ui"

// App 推荐 is the recommendation feed of Douyin's phone App, beside 推荐's of
// the web. It is off unless asked for, and asks Douyin as a guest unless told
// to use the login: to Douyin, that login then runs on a phone it has not seen.

// setAppFeed shows or hides App 推荐's entry in the dock. Hidden while on
// screen, it gives way to 推荐.
func (a *app) setAppFeed(on bool) {
	if a.appFeedOn == on {
		return
	}
	a.appFeedOn = on
	p := a.appFeed
	if on || p == nil {
		return
	}
	if len(a.pages) > 0 && a.pages[0] == p && a.feed != nil {
		a.root(a.feed)
	}
	a.empty(p)
}

// setAppFeedLogin has App 推荐 ask as the login in use, or as a guest. What it
// showed was for the other, so it loads anew.
func (a *app) setAppFeedLogin(on bool) {
	if a.appFeedLogin == on {
		return
	}
	a.appFeedLogin = on
	if a.c != nil {
		a.c.UseLoginInAppFeed(on)
	}
	p := a.appFeed
	if p == nil {
		return
	}
	if len(a.pages) > 0 && a.cur() == p {
		a.refresh(p)
	} else {
		a.empty(p)
	}
}

// appFeedRows are App 推荐's rows in 抖音's settings.
func (a *app) appFeedRows(s *settingsUI) {
	s.row("App 推荐", "在侧栏显示抖音手机 App 的推荐流，内容与「推荐」不同。首次打开时，会以一台虚拟手机向抖音注册", func() {
		on := a.appFeedOn
		if ui.Switch(s.c.Key("appFeed"), &on).Label(tl("App 推荐开关")).Changed() {
			a.setAppFeed(on)
		}
	})
	if !a.appFeedOn {
		return
	}
	s.row("App 推荐使用当前账号", "关闭时以未登录方式获取。开启后推荐可能更符合你的喜好，但抖音会看到你的账号在一台新手机上使用，可能触发风控，建议先用小号试", func() {
		on := a.appFeedLogin
		if ui.Switch(s.c.Key("appFeedLogin"), &on).Label(tl("App 推荐使用当前账号开关")).Changed() {
			a.setAppFeedLogin(on)
		}
	})
}
