package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	// Register zh-Hans as the application's language and link MyGo's
	// Simplified Chinese strings for built-in controls and context menus.
	_ "douyin/locales"
)

// menuTheme derives the in-window UI theme used by PopoverMenus (including
// text input and selectable text editing menus) and themed controls from the
// window's base theme, giving popovers an opaque, rounded Jvideo surface while
// the window root keeps a transparent background for the native video layer.
func (a *app) menuTheme(base ui.Theme) ui.Theme {
	t := base
	t.Background = pal.popover
	t.Border = pal.popoverBd
	if pal.dark {
		t.Surface = ui.Hex("#22242d")
		t.SurfaceHover = ui.Hex("#2c2f3a")
		t.SurfacePressed = ui.Hex("#353946")
	} else {
		t.Surface = ui.Hex("#f1f3f8")
		t.SurfaceHover = ui.Hex("#e7eaf2")
		t.SurfacePressed = ui.Hex("#dce0eb")
	}
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	t.Text = pal.text
	t.TextMuted = pal.muted
	t.Accent = pal.accent
	t.AccentText = white
	t.Font = appFont
	return t
}

// contextMenuOptions styles all explicit in-app right-click menus to match
// Jvideo's modern glass-card popover aesthetic across light and dark modes.
func (a *app) contextMenuOptions() ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{
		Panel: func(panel ui.Element) {
			panel.MinWidth(176).Padding(6).Radius(12).
				Background(pal.popover).
				Border(1, pal.popoverBd).
				NoShadow().
				Shadow(0, 14, 34, -6, pal.cardShadow)
		},
		Item: func(item ui.Element) {
			item.Padding(6, 10).Radius(8)
		},
	}
}

// contextMenu attaches a modern, in-app styled right-click menu to el.
func (a *app) contextMenu(el ui.Element, build func(m *ui.Menu)) {
	el.PopoverMenu(build, a.contextMenuOptions())
}

func (a *app) toggleMute() {
	if a.globalMute || a.shownVideoMuted() { // 取消静音 lifts whatever keeps it silent
		if a.globalMute {
			a.setGlobalMute(false)
		}
		a.unmuteShownVideo()
		a.setVolume(a.volume, false)
		return
	}
	if a.volume == 0 {
		a.volume = 0.5
	}
	a.setVolume(a.volume, !a.muted)
}

func (a *app) copyURL(u, okToast string) {
	if u == "" {
		return
	}
	mygo.Clipboard.WriteText(u)
	a.toast = okToast
}

func (a *app) openURL(u string) {
	if u == "" {
		return
	}
	if err := mygo.Shell.OpenExternal(u); err != nil {
		a.toast = "打不开浏览器：" + err.Error()
	}
}

func (a *app) stageContextMenu(m *ui.Menu, p *page, s *slot) {
	if s == nil {
		return
	}
	if m.Item(tl(onOff(a.paused, "播放", "暂停"))).Chosen() {
		a.toggle()
	}
	if m.Item(tl(onOff(a.muted || a.volume == 0, "取消静音", "静音"))).Chosen() {
		a.toggleMute()
	}
	m.Separator()
	a.addPortraitContextItems(m)
	if m.Item(tl(onOff(a.theater, "退出网页全屏", "网页全屏"))).Chosen() {
		a.toggleTheater()
	}
	if m.Item(tl(onOff(a.fullScreen(), "退出全屏", "全屏"))).Chosen() {
		a.toggleFullScreen()
	}
	if m.Item(tl(onOff(a.clear, "退出清屏模式", "清屏模式"))).Chosen() {
		a.setClear(!a.clear)
	}
	if s.v.Live == nil {
		m.Separator()
		saveLabel := a.downloadMenuLabel(s.v.IsAlbum())
		switch {
		case s.saved == "保存中…":
			saveLabel = "保存中…"
		case strings.HasPrefix(s.saved, "已存到"):
			saveLabel = "已下载"
		}
		if m.Item(tl(saveLabel)).Disabled(!canSave(s)).Chosen() {
			a.requestDownload(s, downloadVideo)
		}
	}
	m.Separator()
	if m.Item(tl("复制链接")).Chosen() {
		a.copyLink(s.v)
	}
	if m.Item(tl("在浏览器中打开")).Chosen() {
		a.openURL(videoURL(s.v))
	}
}

func (a *app) hgStageContextMenu(m *ui.Menu, hp *hgPlayer) {
	if hp == nil {
		return
	}
	if m.Item(tl(onOff(hp.paused, "播放", "暂停"))).Chosen() {
		a.hgTogglePlay()
	}
	if m.Item(tl(onOff(a.muted || a.volume == 0, "取消静音", "静音"))).Chosen() {
		a.toggleMute()
	}
	if len(hp.episodes) > 1 {
		m.Separator()
		if m.Item(tl("上一集")).Disabled(hp.epIdx <= 0).Chosen() {
			a.hgStepEpisode(-1)
		}
		if m.Item(tl("下一集")).Disabled(hp.epIdx >= len(hp.episodes)-1).Chosen() {
			a.hgStepEpisode(1)
		}
	}
	m.Separator()
	a.addPortraitContextItems(m)
	if m.Item(tl(onOff(a.theater, "退出网页全屏", "网页全屏"))).Chosen() {
		a.toggleTheater()
	}
	if m.Item(tl(onOff(a.fullScreen(), "退出全屏", "全屏"))).Chosen() {
		a.toggleFullScreen()
	}
	if m.Item(tl(onOff(a.clear, "退出清屏模式", "清屏模式"))).Chosen() {
		a.setClear(!a.clear)
	}
}

func biliPlayerURL(bp *biliPlayer) string {
	if bp == nil {
		return ""
	}
	if ep, ok := bp.currentPGCEpisode(); ok && ep.EPID > 0 {
		return fmt.Sprintf("https://www.bilibili.com/bangumi/play/ep%d", ep.EPID)
	}
	if bp.pgcWantEPID > 0 {
		return fmt.Sprintf("https://www.bilibili.com/bangumi/play/ep%d", bp.pgcWantEPID)
	}
	if bp.video.BVID != "" {
		return "https://www.bilibili.com/video/" + bp.video.BVID
	}
	if bp.video.AID > 0 {
		return fmt.Sprintf("https://www.bilibili.com/video/av%d", bp.video.AID)
	}
	return ""
}

func (a *app) biliStageContextMenu(m *ui.Menu, bp *biliPlayer) {
	if bp == nil {
		return
	}
	if m.Item(tl(onOff(bp.paused, "播放", "暂停"))).Chosen() {
		a.biliTogglePlay()
	}
	if m.Item(tl(onOff(a.muted || a.volume == 0, "取消静音", "静音"))).Chosen() {
		a.toggleMute()
	}
	m.Separator()
	a.addPortraitContextItems(m)
	if m.Item(tl(onOff(a.theater, "退出网页全屏", "网页全屏"))).Chosen() {
		a.toggleTheater()
	}
	if m.Item(tl(onOff(a.fullScreen(), "退出全屏", "全屏"))).Chosen() {
		a.toggleFullScreen()
	}
	if m.Item(tl(onOff(a.clear, "退出清屏模式", "清屏模式"))).Chosen() {
		a.setClear(!a.clear)
	}
	if u := biliPlayerURL(bp); u != "" {
		m.Separator()
		if m.Item(tl("复制视频链接")).Chosen() {
			a.copyURL(u, "已复制视频链接")
		}
		if m.Item(tl("在浏览器中打开")).Chosen() {
			a.openURL(u)
		}
	}
}

func (a *app) biliLiveStageContextMenu(m *ui.Menu, lp *biliLivePlayer) {
	if lp == nil {
		return
	}
	if m.Item(tl(onOff(lp.paused, "播放", "暂停"))).Chosen() {
		a.biliToggleLivePlay()
	}
	if m.Item(tl(onOff(a.muted || a.volume == 0, "取消静音", "静音"))).Chosen() {
		a.toggleMute()
	}
	m.Separator()
	a.addPortraitContextItems(m)
	if m.Item(tl(onOff(a.theater, "退出网页全屏", "网页全屏"))).Chosen() {
		a.toggleTheater()
	}
	if m.Item(tl(onOff(a.fullScreen(), "退出全屏", "全屏"))).Chosen() {
		a.toggleFullScreen()
	}
	if m.Item(tl(onOff(a.clear, "退出清屏模式", "清屏模式"))).Chosen() {
		a.setClear(!a.clear)
	}
	if lp.room.RoomID > 0 {
		u := fmt.Sprintf("https://live.bilibili.com/%d", lp.room.RoomID)
		m.Separator()
		if m.Item(tl("复制直播间链接")).Chosen() {
			a.copyURL(u, "已复制直播间链接")
		}
		if m.Item(tl("在浏览器中打开")).Chosen() {
			a.openURL(u)
		}
	}
}

// attachWebContextMenu localizes and simplifies the embedded WebView right-click
// menu (used for Douyin web login and verification) into clean Chinese actions.
func (a *app) attachWebContextMenu(page *mygo.Page) {
	if page == nil {
		return
	}
	page.OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if e.Menu == nil {
			return
		}
		var items []*mygo.MenuItem
		appendByID := func(id, label string) {
			if it := e.Menu.ItemByID(id); it != nil && !it.Disabled {
				it.Label = label
				items = append(items, it)
			}
		}
		if e.Editable {
			appendByID(mygo.ContextMenuUndo, "撤销")
			appendByID(mygo.ContextMenuCut, "剪切")
			appendByID(mygo.ContextMenuCopy, "复制")
			appendByID(mygo.ContextMenuPaste, "粘贴")
			appendByID(mygo.ContextMenuSelectAll, "全选")
		} else if e.SelectionText != "" {
			appendByID(mygo.ContextMenuCopy, "复制")
			appendByID(mygo.ContextMenuSelectAll, "全选")
		}
		if len(items) > 0 {
			items = append(items, mygo.Separator())
		}
		items = append(items, &mygo.MenuItem{
			Label: tl("重新加载"),
			Click: func(*mygo.MenuItem, *mygo.Window) { page.Reload() },
		})
		e.Menu = mygo.NewMenu(items)
	})
}
