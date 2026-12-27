package app

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The players' keys are Douyin's web player's, as its list under ? has them
// (2026-11). Each can be bound to other keys in 设置 → 快捷键: keyActions is
// both what the players register and what 快捷键 lists.

// keyCombo is a key with the modifiers held with it.
type keyCombo struct {
	mods ui.Modifiers
	key  ui.Key
}

// keyScope is where an action's keys work. Two actions can share a key only
// where their scopes do not overlap, as 抖音's X and 红果's.
type keyScope uint8

const (
	scopePlayer     keyScope = iota // every player
	scopeDouyin                     // 抖音 short videos
	scopeDouyinOnly                 // 抖音 recommend/feedback only
	scopeHG                         // 红果短剧's episodes
	scopeWindow                     // the window, whatever it shows: 分屏 / 循环切换模式
	scopeBili                       // Bilibili's videos and live rooms
	scopeGlobal                     // system-wide hotkey: 隐身模式 (#370)
	scopeFanqie                     // 番茄小说阅读: the reader takes these itself, no player beside them
	scopeSearch                     // the window outside the Fanqie reader
)

func (s keyScope) overlaps(o keyScope) bool {
	if s == scopeFanqie || o == scopeFanqie {
		return s == o || s == scopeWindow || o == scopeWindow || s == scopeGlobal || o == scopeGlobal
	}
	return s == o || s == scopeSearch || o == scopeSearch || s == scopePlayer || o == scopePlayer || s == scopeWindow || o == scopeWindow ||
		s == scopeGlobal || o == scopeGlobal ||
		s == scopeDouyin && o == scopeDouyinOnly || s == scopeDouyinOnly && o == scopeDouyin
}

type keyActionID int

const (
	actPlayPause keyActionID = iota
	actPrev
	actNext
	actSeekBack
	actSeekForward
	actSeekStart
	actClear
	actFullscreen
	actTheater
	actPortrait
	actVolumeUp
	actVolumeDown
	actSpeedUp
	actSpeedDown
	actSpeedReset
	actLike
	actComments
	actCommentFind
	actCollect
	actAuthor
	actFollow
	actLater
	actAutoNext
	actDanmaku
	actHGComments
	actNotInterested
	actRecommend
	actRotateVideo
	actResetRotation
	actMirrorH
	actMirrorV
	actDownload
	actHGDownload
	actLocalCategory
	actLocalTrash
	actSplit
	actBiliDrawer
	actBiliFullscreen
	actBiliTheater
	actBiliLike
	actBiliTriple
	actBiliCoin
	actBiliFav
	actBiliDanmaku
	actBiliMute
	actBiliLater
	actBiliFollow
	actBiliPrev
	actBiliNext
	actBiliBack
	actHGNextDrama
	actHGFavorite
	actHGEpisodes
	actHGSeason
	actCycleMode
	actStealth
	actGlobalPlay
	actWindowPin
	actSeeThroughDown
	actSeeThroughUp
	actZoomIn
	actZoomOut
	actZoomReset
	actModeDouyin
	actModeHongguo
	actModeBili
	actModeNetease
	actModeFanqie
	actModeWeread
	actFQPrevChapter
	actFQNextChapter
	actFQPrevPage
	actFQNextPage
	actFQTOC
	actFQBookmark
	actFQTTSToggle
	actFQFind
	actFQComments
	actFQParaBubbles
	actFocusSearch
	actAppMute
	actGlobalMute
	actVideoMute
	actOpenSettings
	actCount
	actNone keyActionID = -1
)

// keyAction is what a key does, and the keys that do it by default. run is
// nil for the keys playerKeys and view handle themselves: play/pause and the
// seeks.
type keyAction struct {
	id    string // as settings.KeyBindings saves it
	scope keyScope
	what  string
	keys  []keyCombo
	run   func(a *app, s *slot) // s is the short video showing, nil elsewhere
}

func key1(k ui.Key) []keyCombo { return []keyCombo{{0, k}} }

func biliDefaultBackKeys() []keyCombo {
	if runtime.GOOS == "darwin" {
		return []keyCombo{{ui.Cmd, ui.KeyBracketLeft}, {ui.Alt, ui.KeyLeft}, {0, ui.KeyBackspace}}
	}
	return []keyCombo{{ui.Alt, ui.KeyLeft}, {0, ui.KeyBackspace}}
}

var keyActions [actCount]keyAction

// initKeyActions populates keyActions from init() so action closures referencing
// *app methods can never form a package-var initialization cycle with pipView -> playerKeys.
func initKeyActions() [actCount]keyAction {
	return [actCount]keyAction{
		actPrev:        {"prev", scopePlayer, "上一个视频 / 上一集", []keyCombo{{0, ui.KeyUp}, {0, ui.KeyW}}, nil},
		actNext:        {"next", scopePlayer, "下一个视频 / 下一集", []keyCombo{{0, ui.KeyDown}, {0, ui.KeyS}}, nil},
		actPlayPause:   {"playPause", scopePlayer, "播放/暂停", key1(ui.KeySpace), nil},
		actSeekBack:    {"seekBack", scopePlayer, "后退 5 秒，按住连续后退", []keyCombo{{0, ui.KeyLeft}, {0, ui.KeyA}}, nil},
		actSeekForward: {"seekForward", scopePlayer, "前进 5 秒，按住 2 倍速播放", []keyCombo{{0, ui.KeyRight}, {0, ui.KeyD}}, nil},
		actSeekStart:   {"seekStart", scopePlayer, "回到开头", key1(ui.Key0), nil},
		actClear: {"clear", scopePlayer, "清屏", key1(ui.KeyJ), func(a *app, _ *slot) {
			a.setClear(!a.clear)
			if a.clear {
				a.biliCloseChapters()
			}
		}},
		actFullscreen: {"fullscreen", scopePlayer, "全屏", key1(ui.KeyH), func(a *app, _ *slot) { a.toggleFullScreen() }},
		actTheater:    {"theater", scopePlayer, "网页全屏", key1(ui.KeyY), func(a *app, _ *slot) { a.toggleTheater() }},
		actPortrait:   {"portrait", scopePlayer, "小竖屏", key1(ui.KeyV), func(a *app, _ *slot) { a.togglePortrait() }},
		actVolumeUp:   {"volumeUp", scopePlayer, "增大音量", []keyCombo{{ui.Shift, ui.KeyEqual}}, func(a *app, _ *slot) { a.nudgeVolume(a.volumeKeyDelta()) }},
		actVolumeDown: {"volumeDown", scopePlayer, "减小音量", []keyCombo{{ui.Shift, ui.KeyMinus}}, func(a *app, _ *slot) { a.nudgeVolume(-a.volumeKeyDelta()) }},
		actSpeedUp:    {"speedUp", scopePlayer, "加速", key1(ui.KeyBracketRight), func(a *app, _ *slot) { a.nudgeSpeed(1) }},
		actSpeedDown:  {"speedDown", scopePlayer, "减速", key1(ui.KeyBracketLeft), func(a *app, _ *slot) { a.nudgeSpeed(-1) }},
		actSpeedReset: {"speedReset", scopePlayer, "切换 1 倍速与上次倍速", key1(ui.KeyBackslash), func(a *app, _ *slot) { a.resetSpeed() }},

		actLike: {"like", scopeDouyin, "点赞", key1(ui.KeyZ), func(a *app, s *slot) {
			if s.v.Live == nil {
				a.like(s)
			}
		}},
		actNotInterested: {"notInterested", scopeDouyinOnly, "不感兴趣（抖音推荐）", []keyCombo{{ui.Alt, ui.KeyR}}, func(a *app, s *slot) {
			a.sendVideoFeedback(s, feedbackNotInterested)
		}},
		actRecommend: {"recommend", scopeDouyinOnly, "推荐给朋友 / 取消推荐（抖音）", key1(ui.KeyP), func(a *app, s *slot) {
			a.sendVideoFeedback(s, feedbackRecommend)
		}},
		actComments: {"comments", scopeDouyin, "打开/关闭评论", key1(ui.KeyX), func(a *app, s *slot) {
			if s.v.Live != nil {
				a.toggleLiveChat()
				return
			}
			a.toggleVideoSheet(s, sheetTabComments)
		}},
		actCollect: {"collect", scopeDouyin, "收藏", key1(ui.KeyC), func(a *app, s *slot) {
			if s.v.Live == nil && !s.saving {
				a.collect(s)
			}
		}},
		actAuthor: {"author", scopeDouyin, "打开/关闭 TA的作品", key1(ui.KeyF), func(a *app, s *slot) {
			if s.v.Live != nil {
				a.openAuthor(a.cur(), s.v.Author, s.v.AuthorID)
				return
			}
			a.toggleVideoSheet(s, sheetTabAuthor)
		}},
		actFollow: {"follow", scopeDouyin, "关注/取消关注", key1(ui.KeyG), func(a *app, s *slot) {
			a.toggleFollow(s.v.AuthorID, s.v.AuthorUID, s.v.Author, s.v.AuthorFollow)
		}},
		actLater:    {"later", scopeDouyin, "稍后再看", key1(ui.KeyL), func(a *app, s *slot) { a.toggleLater(s.v) }},
		actDownload: {"download", scopeDouyin, "下载当前视频/图文", []keyCombo{{ui.Shift, ui.KeyD}}, func(a *app, s *slot) { a.downloadKey(s) }},
		actLocalCategory: {"localCategory", scopeDouyin, "本地视频：打开/关闭分类菜单，打开时按 1～9 勾选分类", key1(ui.KeyE), func(a *app, _ *slot) {
			if a.clear { // the menu is beside the rail
				a.setClear(false)
			}
			a.lv.catOpen = !a.lv.catOpen
		}},
		actLocalTrash: {"localTrash", scopeDouyin, "本地视频：移入废纸篓/回收站（再按一次确认）", []keyCombo{{0, ui.KeyDelete}, {ui.Cmd, ui.KeyBackspace}}, func(a *app, s *slot) { a.askTrashLocal(s) }},
		actAutoNext: {"autoNext", scopeDouyin, "自动连播", key1(ui.KeyK), func(a *app, _ *slot) {
			a.autoNext = !a.autoNext
			a.toast = onOff(a.autoNext, "已开启连播", "已关闭连播")
		}},
		actDanmaku: {"danmaku", scopeDouyin, "开启/关闭弹幕", key1(ui.KeyB), func(a *app, s *slot) {
			if s.v.IsAlbum() {
				a.indicate("图文不支持弹幕", "")
				return
			}
			a.toggleStageDanmaku(a.shortMode())
			if s.v.Live != nil {
				s.clearDanmaku()
			}
			a.toast = onOff(a.dmShows(a.shortMode()), "已开启弹幕", "已关闭弹幕")
		}},

		actRotateVideo: {"rotateVideo", scopePlayer, "顺时针旋转画面 90°", key1(ui.KeyR), func(a *app, _ *slot) {
			a.videoRotation.change(func(o *orientation) { o.turn(1) })
		}},
		actResetRotation: {"resetRotation", scopePlayer, "画面回正", []keyCombo{{ui.Shift, ui.KeyR}}, func(a *app, _ *slot) { a.videoRotation.change((*orientation).reset) }},
		// Unbound: R and Shift+R are rotation's, and single letters are taken (#923).
		actMirrorH: {"mirrorVideoH", scopePlayer, "水平镜像翻转", nil, func(a *app, _ *slot) {
			a.videoRotation.change(func(o *orientation) { o.mirror(true) })
		}},
		actMirrorV: {"mirrorVideoV", scopePlayer, "垂直镜像翻转", nil, func(a *app, _ *slot) {
			a.videoRotation.change(func(o *orientation) { o.mirror(false) })
		}},

		actHGComments:  {"hgComments", scopeHG, "打开/关闭评论", key1(ui.KeyX), func(a *app, _ *slot) { a.hgToggleComments(a.hg.player) }},
		actHGDownload:  {"hgDownload", scopeHG, "下载这一集到「下载」", []keyCombo{{ui.Shift, ui.KeyD}}, func(a *app, _ *slot) { a.hgDownload(a.hg.player, a.hg.player.epIdx) }},
		actHGNextDrama: {"hgNextDrama", scopeHG, "换一部（切到发现里的下一部剧）", key1(ui.KeyN), func(a *app, _ *slot) { a.hgNextDrama() }},
		actHGFavorite: {"hgFavorite", scopeHG, "追剧/取消追剧", key1(ui.KeyC), func(a *app, _ *slot) {
			if s := a.hg.player.series; s.ID != "" {
				a.hgToggleFavorite(s)
			}
		}},
		actHGEpisodes: {"hgEpisodes", scopeHG, "选集：方向键挑、回车播放、Esc 关闭", key1(ui.KeyE), func(a *app, _ *slot) { a.hg.player.togglePicker() }},
		actHGSeason:   {"hgSeason", scopeHG, "选季：换到下一季", []keyCombo{{ui.Shift, ui.KeyE}}, func(a *app, _ *slot) { a.hgNextSeason(a.hg.player) }},

		actBiliDrawer:     {"biliDrawer", scopeBili, "打开/收起侧栏（评论、选集等）", key1(ui.KeyX), func(a *app, _ *slot) { a.biliToggleDrawer() }},
		actBiliFullscreen: {"biliFullscreen", scopeBili, "全屏（B 站）", key1(ui.KeyF), func(a *app, _ *slot) { a.toggleFullScreen() }},
		actBiliTheater:    {"biliTheater", scopeBili, "网页全屏 / 宽屏（B 站）", []keyCombo{{ui.Shift, ui.KeyT}}, func(a *app, _ *slot) { a.toggleTheater() }},
		actBiliLike:       {"biliLike", scopeBili, "点赞 / 取消点赞", key1(ui.KeyQ), func(a *app, _ *slot) { a.biliShortcutLike() }},
		actBiliTriple:     {"biliTriple", scopeBili, "一键三连", []keyCombo{{ui.Shift, ui.KeyQ}}, func(a *app, _ *slot) { a.biliShortcutTriple() }},
		actBiliCoin:       {"biliCoin", scopeBili, "投币", key1(ui.KeyC), func(a *app, _ *slot) { a.biliShortcutCoin() }},
		actBiliFav:        {"biliFav", scopeBili, "收藏", key1(ui.KeyE), func(a *app, _ *slot) { a.biliShortcutFav() }},
		actBiliDanmaku:    {"biliDanmaku", scopeBili, "开启/关闭弹幕", key1(ui.KeyB), func(a *app, _ *slot) { a.biliShortcutDanmaku() }},
		actBiliMute:       {"biliMute", scopeBili, "静音 / 取消静音（B 站）", []keyCombo{{ui.Shift, ui.KeyM}}, func(a *app, _ *slot) { a.biliShortcutMute() }},
		actBiliLater:      {"biliLater", scopeBili, "添加到稍后再看", key1(ui.KeyL), func(a *app, _ *slot) { a.biliShortcutLater() }},
		actBiliFollow:     {"biliFollow", scopeBili, "关注 / 取消关注 UP 主", key1(ui.KeyG), func(a *app, _ *slot) { a.biliShortcutFollow() }},
		actBiliPrev:       {"biliPrev", scopeBili, "上一集 / 播放列表上一条", []keyCombo{{0, ui.KeyP}, {0, ui.KeyPageUp}}, func(a *app, _ *slot) { a.biliStepPart(-1) }},
		actBiliNext:       {"biliNext", scopeBili, "下一集 / 播放列表下一条", []keyCombo{{0, ui.KeyN}, {0, ui.KeyPageDown}}, func(a *app, _ *slot) { a.biliStepPart(1) }},
		actBiliBack:       {"biliBack", scopeBili, "返回上一页", biliDefaultBackKeys(), nil},
		actSplit:          {"split", scopeWindow, "分屏：打开；主栏在播长视频时固定到分屏，否则退出分屏", key1(ui.KeyT), nil},
		actCycleMode:      {"cycleMode", scopeWindow, "循环切换模式", key1(ui.KeyM), nil},
		actFocusSearch:    {"focusSearch", scopeSearch, "聚焦搜索栏", []keyCombo{{ui.Cmd, ui.KeyF}}, nil},
		actStealth:        {"stealth", scopeGlobal, "隐身模式", nil, nil},           // #370
		actGlobalPlay:     {"globalPlay", scopeGlobal, "全局播放 / 暂停", nil, nil},   // #531
		actGlobalMute:     {"globalMute", scopeGlobal, "全局静音 / 取消静音", nil, nil}, // #150
		// The window's; none by default, so that it takes no key from anyone.
		actAppMute: {"appMute", scopeWindow, "应用静音 / 取消静音", nil, nil},
		// Shift+M as B 站's 静音, whose scope this one's leaves.
		actVideoMute:      {"videoMute", scopeDouyin, "单视频静音 / 取消静音", []keyCombo{{ui.Shift, ui.KeyM}}, func(a *app, s *slot) { a.toggleVideoMute(s) }},
		actWindowPin:      {"windowPin", scopeWindow, "窗口置顶", []keyCombo{{ui.Cmd | ui.Shift, ui.KeyT}}, nil},
		actSeeThroughDown: {"seeThroughDown", scopeWindow, "置顶窗口和小窗更透明（会先置顶）", []keyCombo{{ui.Cmd | ui.Shift, ui.KeyBracketLeft}}, nil},
		actSeeThroughUp:   {"seeThroughUp", scopeWindow, "置顶窗口和小窗更不透明", []keyCombo{{ui.Cmd | ui.Shift, ui.KeyBracketRight}}, nil},
		actZoomIn:         {"zoomIn", scopeWindow, "放大界面", []keyCombo{{ui.Cmd, ui.KeyEqual}, {ui.Cmd | ui.Shift, ui.KeyEqual}}, nil}, // ⌘+ where + takes Shift
		actZoomOut:        {"zoomOut", scopeWindow, "缩小界面", []keyCombo{{ui.Cmd, ui.KeyMinus}}, nil},
		actZoomReset:      {"zoomReset", scopeWindow, "还原界面缩放", []keyCombo{{ui.Cmd, ui.Key0}}, nil},
		actOpenSettings:   {"openSettings", scopeWindow, "打开设置", []keyCombo{{ui.Cmd, ui.KeyComma}}, nil}, // #325
		// None by default: 循环切换模式 is, and the digits are others'.
		actModeDouyin:    {"modeDouyin", scopeWindow, "切换到抖音", nil, nil},
		actModeHongguo:   {"modeHongguo", scopeWindow, "切换到红果短剧", nil, nil},
		actModeBili:      {"modeBili", scopeWindow, "切换到哔哩哔哩", nil, nil},
		actModeNetease:   {"modeNetease", scopeWindow, "切换到网易云音乐", nil, nil},
		actModeFanqie:    {"modeFanqie", scopeWindow, "切换到番茄小说", nil, nil},
		actModeWeread:    {"modeWeread", scopeWindow, "切换到微信读书", nil, nil},
		actFQPrevChapter: {"fq_prev_chapter", scopeFanqie, "上一章", key1(ui.KeyBracketLeft), nil},
		actFQNextChapter: {"fq_next_chapter", scopeFanqie, "下一章", key1(ui.KeyBracketRight), nil},
		actFQPrevPage:    {"fq_prev_page", scopeFanqie, "上一页", key1(ui.KeyPageUp), nil},
		actFQNextPage:    {"fq_next_page", scopeFanqie, "下一页", key1(ui.KeyPageDown), nil},
		actFQTOC:         {"fq_toc", scopeFanqie, "打开/收起目录", key1(ui.KeyG), nil},
		actFQBookmark:    {"fq_bookmark", scopeFanqie, "添加/移除快速书签", key1(ui.KeyB), nil},
		actFQTTSToggle:   {"fq_tts_toggle", scopeFanqie, "听书播放/暂停", key1(ui.KeyR), nil},
		actFQFind:        {"fq_find", scopeFanqie, "书内查找", []keyCombo{{ui.Cmd, ui.KeyF}}, nil},
		actFQComments:    {"fq_comments", scopeFanqie, "打开/收起评论面板", key1(ui.KeyC), nil},
		actFQParaBubbles: {"fq_para_bubbles", scopeFanqie, "开启/关闭段评气泡", []keyCombo{{ui.Shift, ui.KeyC}}, nil},
		actCommentFind:   {"commentFind", scopeDouyinOnly, "评论区查找", []keyCombo{{ui.Alt, ui.KeyD}}, nil},
	}
}

// fixedKey is a key 快捷键 lists that cannot be bound elsewhere: one view
// takes itself, or the window's.
type fixedKey struct{ name, what string }

// modeKeys are the actions that switch to a mode.
var modeKeys = map[keyActionID]appMode{
	actModeDouyin: modeDouyin, actModeHongguo: modeHongguo, actModeBili: modeBili,
	actModeNetease: modeNetease, actModeFanqie: modeFanqie, actModeWeread: modeWeread,
}

// windowActions registers the window's own actions in ids on c, run with the
// one pressed. They work while text has the focus, or over a dialog (blocked),
// but for keys without ⌘, Ctrl or Alt, which that may want.
func (a *app) windowActions(c *ui.Context, blocked bool, run func(keyActionID), ids ...keyActionID) {
	if a.keyRec != nil || a.bossKeyRec != nil {
		return // 快捷键 is taking the keys
	}
	for _, id := range ids {
		for _, k := range a.bound(id).combos {
			if blocked && k.mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
				continue
			}
			c.OnWindowShortcut(k.mods, k.key, func() {
				if _, mode := modeKeys[id]; (mode || id == actWindowPin) && c.ShortcutRepeated() {
					return
				}
				run(id)
			})
		}
	}
}

// mainWindowAction is windowActions' run for the main window.
func (a *app) mainWindowAction(id keyActionID) {
	switch id {
	case actWindowPin:
		a.toggleAlwaysOnTop()
	case actSeeThroughDown:
		a.pickSeeThrough(a.seeThrough - 0.1)
	case actSeeThroughUp:
		a.pickSeeThrough(a.seeThrough + 0.1)
	case actZoomIn:
		a.stepZoom(1)
	case actZoomOut:
		a.stepZoom(-1)
	case actZoomReset:
		a.stepZoom(0)
	case actOpenSettings:
		a.settingsOpen = true
	default:
		if m, ok := modeKeys[id]; ok && m != a.mode && a.isModeEnabled(m) {
			a.switchMode(m)
		}
	}
}

// keysName is what ids are bound to together: usual, their short name, while
// they have their default keys, "" when none has any.
func (a *app) keysName(usual string, ids ...keyActionID) string {
	same := true
	var names []string
	for _, id := range ids {
		b := a.bound(id)
		same = same && slices.Equal(b.combos, keyActions[id].keys)
		if len(b.combos) > 0 {
			names = append(names, b.combos[0].label())
		}
	}
	if same {
		return usual
	}
	return strings.Join(names, " / ")
}

// pinTip is the pin button's tooltip, label its state.
func (a *app) pinTip(label string) string {
	if name := a.keysName(pinKeyName, actWindowPin); name != "" {
		return label + " (" + name + ")，右键调透明度"
	}
	return label + "，右键调透明度"
}

// systemKeys are the keys the system and text editing keep: quit, close,
// hide and minimize the window; select all, copy, cut, paste and undo.
var systemKeys = []keyCombo{
	{ui.Cmd, ui.KeyQ}, {ui.Cmd, ui.KeyW}, {ui.Cmd, ui.KeyH}, {ui.Cmd, ui.KeyM},
	{ui.Cmd, ui.KeyA}, {ui.Cmd, ui.KeyC}, {ui.Cmd, ui.KeyX}, {ui.Cmd, ui.KeyV}, {ui.Cmd, ui.KeyZ}, {ui.Cmd | ui.Shift, ui.KeyZ},
	{ui.Alt, ui.KeyF4},
}

// reservedKey names what keeps k, which no action can be bound to.
func reservedKey(k keyCombo) (string, bool) {
	switch {
	case slices.Contains(systemKeys, k):
		return "系统快捷键", true
	case k.mods == ui.Shift && k.key == ui.KeySlash:
		return "快捷键列表", true
	}
	return "", false
}

// The window's own keys, which view registers, named as this OS has them.
var (
	pinKeyName        = onOff(runtime.GOOS == "darwin", "⌘⇧T", "Ctrl + Shift + T")
	seeThroughKeyName = onOff(runtime.GOOS == "darwin", "⌘⇧[ / ⌘⇧]", "Ctrl + Shift + [ / ]")
	zoomKeyName       = onOff(runtime.GOOS == "darwin", "⌘= / ⌘- / ⌘0", "Ctrl + = / - / 0")
)

// keyGroups are 快捷键's lists: the keys that cannot be bound, then the
// actions whose keys can.
var keyGroups = []struct {
	title string
	fixed []fixedKey
	acts  []keyActionID
}{
	{"播放", []fixedKey{
		{"?", "快捷键列表"},
		{onOff(runtime.GOOS == "darwin", "⌘ + 滚轮", "Ctrl + 滚轮"), "缩放画面（抖音与直播），放大后左键拖动画面"},
	}, []keyActionID{actPrev, actNext, actPlayPause, actSeekBack, actSeekForward, actSeekStart, actClear, actFullscreen, actTheater, actPortrait, actVolumeUp, actVolumeDown, actSpeedUp, actSpeedDown, actSpeedReset, actRotateVideo, actResetRotation, actMirrorH, actMirrorV}},
	{"抖音", nil, []keyActionID{actLike, actComments, actCommentFind, actCollect, actAuthor, actFollow, actLater, actDownload, actAutoNext, actDanmaku, actVideoMute, actNotInterested, actRecommend}},
	{"本地视频", nil, []keyActionID{actLocalCategory, actLocalTrash}},
	{"红果短剧", []fixedKey{{"F5", "重新加载正在播放的这一集"}}, []keyActionID{actHGComments, actHGDownload, actHGNextDrama, actHGFavorite, actHGEpisodes, actHGSeason}},
	{"哔哩哔哩", []fixedKey{{"F5", "刷新首页、动态等当前列表或搜索结果"}}, []keyActionID{
		actBiliDrawer, actBiliFullscreen, actBiliTheater,
		actBiliLike, actBiliTriple, actBiliCoin, actBiliFav,
		actBiliDanmaku, actBiliMute, actBiliLater, actBiliFollow,
		actBiliPrev, actBiliNext, actBiliBack,
	}},
	{"番茄小说阅读", nil, fqKeyActionIDs},
	{"窗口", nil, []keyActionID{
		actSplit, actFocusSearch, actWindowPin, actSeeThroughDown, actSeeThroughUp, actZoomIn, actZoomOut, actZoomReset,
		actOpenSettings, actCycleMode, actModeDouyin, actModeHongguo, actModeBili, actModeNetease, actModeFanqie, actModeWeread,
		actAppMute, actStealth, actGlobalPlay, actGlobalMute,
	}},
}

// globalKeyOK reports whether k can be taken system wide: with Ctrl, Alt
// or Super/⌘, or an F1–F24 key, and representable as an accelerator.
func globalKeyOK(k keyCombo) bool {
	if _, ok := k.accelerator(); !ok {
		return false
	}
	return isFunctionKey(k.key) || k.mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
}

// keyName is a key a shortcut can be bound to: id as settings save it,
// label as 快捷键 shows it.
type keyName struct {
	key       ui.Key
	id, label string
}

var keyNames = func() []keyName {
	ns := []keyName{
		{ui.KeySpace, "Space", "空格"}, {ui.KeyEnter, "Enter", "回车"},
		{ui.KeyLeft, "Left", "←"}, {ui.KeyRight, "Right", "→"}, {ui.KeyUp, "Up", "↑"}, {ui.KeyDown, "Down", "↓"},
		{ui.KeyHome, "Home", "Home"}, {ui.KeyEnd, "End", "End"}, {ui.KeyPageUp, "PageUp", "PageUp"}, {ui.KeyPageDown, "PageDown", "PageDown"},
		{ui.KeyDelete, "Delete", "Delete"}, {ui.KeyInsert, "Insert", "Insert"}, {ui.KeyBackspace, "Backspace", onOff(runtime.GOOS == "darwin", "⌫", "Backspace")},
		{ui.KeyMinus, "Minus", "-"}, {ui.KeyEqual, "Equal", "="}, {ui.KeyComma, "Comma", ","}, {ui.KeyPeriod, "Period", "."},
		{ui.KeySlash, "Slash", "/"}, {ui.KeySemicolon, "Semicolon", ";"}, {ui.KeyQuote, "Quote", "'"},
		{ui.KeyBracketLeft, "BracketLeft", "["}, {ui.KeyBracketRight, "BracketRight", "]"},
		{ui.KeyBackslash, "Backslash", "\\"}, {ui.KeyBackquote, "Backquote", "`"},
		// A mouse's side buttons, which mygo sends as Back and Forward (#331).
		{ui.KeyBack, "MouseBack", "鼠标侧键（后退）"}, {ui.KeyForward, "MouseForward", "鼠标侧键（前进）"},
	}
	for k := ui.KeyA; k <= ui.KeyZ; k++ {
		s := string(rune('A' + k - ui.KeyA))
		ns = append(ns, keyName{k, s, s})
	}
	for k := ui.Key0; k <= ui.Key9; k++ {
		s := string(rune('0' + k - ui.Key0))
		ns = append(ns, keyName{k, s, s})
	}
	for k := ui.KeyF1; k <= ui.KeyF24; k++ { // past F12, a macro keyboard's
		s := fmt.Sprintf("F%d", k-ui.KeyF1+1)
		ns = append(ns, keyName{k, s, s})
	}
	return ns
}()

type modName struct {
	mod       ui.Modifiers
	id, label string
}

// modNames are the modifiers in the order a combo names them.
var modNames = []modName{
	{ui.Ctrl, "Ctrl", "Ctrl"},
	{ui.Alt, "Alt", onOff(runtime.GOOS == "darwin", "Option", "Alt")},
	{ui.Shift, "Shift", "Shift"},
	{ui.Super, "Super", onOff(runtime.GOOS == "darwin", "⌘", "Win")},
}

func lookupKey(k ui.Key) (keyName, bool) {
	i := slices.IndexFunc(keyNames, func(n keyName) bool { return n.key == k })
	if i < 0 {
		return keyName{}, false
	}
	return keyNames[i], true
}

// String is k as settings save it, as "Shift+Equal".
func (k keyCombo) String() string {
	var b strings.Builder
	for _, m := range modNames {
		if k.mods&m.mod != 0 {
			b.WriteString(m.id + "+")
		}
	}
	n, _ := lookupKey(k.key)
	return b.String() + n.id
}

// label is k as 快捷键 shows it, as "Shift + =".
func (k keyCombo) label() string {
	var parts []string
	for _, m := range modNames {
		if k.mods&m.mod != 0 {
			parts = append(parts, m.label)
		}
	}
	n, _ := lookupKey(k.key)
	return strings.Join(append(parts, n.label), " + ")
}

// parseCombos reads keys as formatCombos writes them; "" is no key.
func parseCombos(s string) ([]keyCombo, bool) {
	combos := []keyCombo{}
	if s == "" {
		return combos, true
	}
	for one := range strings.SplitSeq(s, ",") {
		var k keyCombo
		parts := strings.Split(one, "+")
		for _, p := range parts[:len(parts)-1] {
			i := slices.IndexFunc(modNames, func(m modName) bool { return m.id == p })
			if i < 0 {
				return nil, false
			}
			k.mods |= modNames[i].mod
		}
		i := slices.IndexFunc(keyNames, func(n keyName) bool { return n.id == parts[len(parts)-1] })
		if i < 0 {
			return nil, false
		}
		k.key = keyNames[i].key
		combos = append(combos, k)
	}
	return combos, true
}

func formatCombos(combos []keyCombo) string {
	ids := make([]string, len(combos))
	for i, k := range combos {
		ids[i] = k.String()
	}
	return strings.Join(ids, ",")
}

// boundKeys are an action's keys as bound, and their name as 快捷键 shows it.
type boundKeys struct {
	combos []keyCombo // nil until resolved
	name   string
}

// keyBindings are every action's keys, resolved as the settings load and
// as a key is bound, so that frames only read them.
type keyBindings [actCount]boundKeys

func bind(combos []keyCombo) boundKeys {
	names := make([]string, len(combos))
	for i, k := range combos {
		names[i] = k.label()
	}
	return boundKeys{combos: combos, name: onOff(len(combos) == 0, "未设置", strings.Join(names, "  或  "))}
}

// validGlobalKey reports whether k is safe to register system-wide: it must
// carry a modifier or F1–F24 key and not collide with reserved window keys.
func validGlobalKey(k keyCombo) bool {
	if !globalKeyOK(k) {
		return false
	}
	_, ok := validateBossKey(k)
	return ok
}

// resolveKeys binds each action to its keys in overrides, or to its default
// ones where overrides has none or none that parse.
func resolveKeys(overrides map[string]string) (b keyBindings) {
	for id, act := range keyActions {
		combos := act.keys
		if s, ok := overrides[act.id]; ok {
			if cs, ok := parseCombos(s); ok {
				combos = cs
			}
		}
		if act.scope == scopeGlobal {
			var valid []keyCombo
			for _, k := range combos {
				if validGlobalKey(k) {
					valid = append(valid, k)
					break
				}
			}
			combos = valid
		}
		b[id] = bind(combos)
	}
	// Existing custom bindings take precedence over defaults added later.
	for _, id := range []keyActionID{
		actSeekStart, actNotInterested, actRecommend, actRotateVideo, actResetRotation,
		actDownload, actHGDownload, actLocalCategory, actLocalTrash, actSplit, actBiliDrawer,
		actBiliFullscreen, actBiliTheater, actBiliLike, actBiliTriple,
		actBiliCoin, actBiliFav, actBiliDanmaku, actBiliMute,
		actBiliLater, actBiliFollow, actBiliPrev, actBiliNext, actBiliBack,
		actHGNextDrama, actHGFavorite, actHGEpisodes, actHGSeason, actFocusSearch, actCommentFind, actCycleMode,
		actWindowPin, actSeeThroughDown, actSeeThroughUp, actZoomIn, actZoomOut, actZoomReset,
		actFQPrevChapter, actFQNextChapter, actFQPrevPage, actFQNextPage,
		actFQTOC, actFQBookmark, actFQTTSToggle, actFQFind, actFQComments, actFQParaBubbles, actVideoMute, actOpenSettings,
	} {
		act := keyActions[id]
		if _, configured := overrides[act.id]; !configured {
			for _, k := range act.keys {
				if len(keyOwners(&b, id, actNone, k)) > 0 {
					b[id] = bind([]keyCombo{})
					break
				}
			}
		}
	}
	return b
}

var defaultBindings keyBindings

func init() {
	keyActions = initKeyActions()
	defaultBindings = resolveKeys(nil)
}

// bound is the keys of action id, the defaults before any settings load.
func (a *app) bound(id keyActionID) *boundKeys {
	if a.keys[id].combos == nil {
		return &defaultBindings[id]
	}
	return &a.keys[id]
}

var fqKeyActionIDs = []keyActionID{
	actFQPrevChapter, actFQNextChapter, actFQPrevPage, actFQNextPage,
	actFQTOC, actFQBookmark, actFQTTSToggle, actFQFind, actFQComments, actFQParaBubbles,
}

// fqShortcutBound reports whether k is one of the reader's own keys, so its
// built-in arrow and space paging steps aside for it.
func (a *app) fqShortcutBound(k keyCombo) bool {
	for _, id := range fqKeyActionIDs {
		if slices.Contains(a.bound(id).combos, k) {
			return true
		}
	}
	return false
}

// setKeyBindings puts b in place, and keeps the keys that are not the
// defaults for the settings to save.
func (a *app) setKeyBindings(b keyBindings) {
	overrides := map[string]string{}
	for id, act := range keyActions {
		if !slices.Equal(b[id].combos, act.keys) {
			overrides[act.id] = formatCombos(b[id].combos)
		}
	}
	if len(overrides) == 0 {
		overrides = nil
	}
	a.keys, a.keyOverrides = b, overrides
	a.applyGlobalActionKeys()
}

// keyOwners returns every action other than id (and skip) that k triggers
// where id's keys work.
func keyOwners(b *keyBindings, id, skip keyActionID, k keyCombo) []keyActionID {
	var out []keyActionID
	for other := range actCount {
		if other != id && other != skip && keyActions[other].scope.overlaps(keyActions[id].scope) && slices.Contains(b[other].combos, k) {
			out = append(out, other)
		}
	}
	return out
}

func (a *app) snapshotBindings() (b keyBindings) {
	for i := range actCount {
		b[i] = *a.bound(i)
	}
	return b
}

// bindKey binds action id to k alone.
func (a *app) bindKey(id keyActionID, k keyCombo) { a.bindKeyAt(id, 0, k) }

// slotKeys splits an action's keys for keyRecording.slot: those kept, those
// given up, and where the new one goes among the kept.
func slotKeys(combos []keyCombo, slot int) (kept, given []keyCombo, at int) {
	switch {
	case slot < 0:
		return combos, nil, len(combos)
	case slot == 0 || slot > len(combos):
		return nil, combos, 0
	}
	return slices.Concat(combos[:slot-1], combos[slot:]), combos[slot-1 : slot], slot - 1
}

// bindKeyAt binds action id to k in place of the keys slot names. Every
// overlapping action k triggered yields k and takes those keys that do not
// clash in its scope: 交换.
func (a *app) bindKeyAt(id keyActionID, slot int, k keyCombo) {
	b := a.snapshotBindings()
	kept, oldKeys, at := slotKeys(b[id].combos, slot)
	if slices.Contains(kept, k) { // it has k already, elsewhere among its keys
		b[id] = bind(kept)
	} else {
		b[id] = bind(slices.Insert(slices.Clone(kept), at, k))
	}
	for _, other := range keyOwners(&b, id, actNone, k) {
		rest := slices.DeleteFunc(slices.Clone(b[other].combos), func(c keyCombo) bool { return c == k })
		for _, old := range oldKeys {
			if keyActions[other].scope == scopeGlobal && !globalKeyOK(old) {
				continue
			}
			if len(keyOwners(&b, other, id, old)) == 0 && !slices.Contains(rest, old) {
				rest = append(rest, old)
			}
		}
		b[other] = bind(rest)
	}
	a.setKeyBindings(b)
	if slot < 0 {
		a.toast = "「" + keyActions[id].what + "」加上了 " + k.label()
		return
	}
	a.toast = "「" + keyActions[id].what + "」改用 " + k.label()
}

// unbindKey takes the key in slot from action id, all of them for 0.
func (a *app) unbindKey(id keyActionID, slot int) {
	b := a.snapshotBindings()
	kept, _, _ := slotKeys(b[id].combos, slot)
	b[id] = bind(append([]keyCombo{}, kept...))
	a.setKeyBindings(b)
}

// keyRecording is 快捷键 waiting for the key of action id, or, once a key
// another action has came, for 交换 or 取消.
type keyRecording struct {
	id    keyActionID
	slot  int  // which of its keys the new one replaces, from 1; 0 for all, -1 for none
	focus bool // the recorder takes the keyboard focus as it shows
	combo keyCombo
	other keyActionID // first conflicting action, actNone before one came
	note  string
}

// recordKey takes the key pressed while 快捷键 records: a key no other action
// has binds; one another has asks to 交换. A modifier alone, Escape and the
// keys the app keeps do not.
func (a *app) recordKey(ev ui.InputEvent) {
	r := a.keyRec
	if r == nil || ev.Kind != ui.InputKeyDown || ev.Repeat || r.other != actNone {
		return
	}
	k := keyCombo{ev.Mods, ev.Key}
	if _, ok := lookupKey(k.key); !ok {
		return
	}
	// Keep Backspace available to existing back and file actions.
	if (r.id == actPrev || r.id == actNext) && ev.Mods == 0 && ev.Key == ui.KeyBackspace {
		a.unbindKey(r.id, max(r.slot, 0))
		a.keyRec = nil
		return
	}
	if keyActions[r.id].scope == scopeGlobal {
		if !globalKeyOK(k) {
			r.note = "隐身模式在别的程序里也生效，要带 " + modNames[0].label + "、" + modNames[1].label + " 或 " + modNames[3].label + "，或者用 F1～F24"
			if r.id == actGlobalMute {
				r.note = "全局静音在别的程序里也生效，要带 " + modNames[0].label + "、" + modNames[1].label + " 或 " + modNames[3].label + "，或者用 F1～F24"
			}
			if r.id == actGlobalPlay {
				r.note = "全局播放 / 暂停在别的程序里也生效，要带 " + modNames[0].label + "、" + modNames[1].label + " 或 " + modNames[3].label + "，或者用 F1～F24"
			}
			return
		}
		if msg, ok := validateBossKey(k); !ok {
			r.note = msg
			return
		}
	} else if what, ok := reservedKey(k); ok {
		r.note = k.label() + " 留给了「" + what + "」，换一个键"
		return
	}
	b := a.snapshotBindings()
	if owners := keyOwners(&b, r.id, actNone, k); len(owners) > 0 {
		r.combo, r.other = k, owners[0]
		_, given, _ := slotKeys(b[r.id].combos, r.slot)
		gets := bind(given).name
		if r.slot < 0 {
			r.note = k.label() + " 已用于「" + keyActions[owners[0]].what + "」，继续后那边不再用这个键"
		} else if len(owners) == 1 {
			r.note = k.label() + " 已用于「" + keyActions[owners[0]].what + "」，交换后它改用 " + gets
		} else {
			r.note = fmt.Sprintf("%s 已用于「%s」等 %d 项，交换后它们改用 %s", k.label(), keyActions[owners[0]].what, len(owners), gets)
		}
		return
	}
	a.bindKeyAt(r.id, r.slot, k)
	a.keyRec = nil
}

// resetKeys binds every action (and the global boss key) to its default keys again.
func (a *app) resetKeys() {
	a.setKeyBindings(defaultBindings)
	a.keyRec = nil
	a.bossKeyRec = nil
	a.bossKey = defaultBossKey
	_ = a.syncBossKey()
	a.toast = "已恢复默认快捷键"
}

func (a *app) searchKeys(c *ui.Context, textFocused bool) {
	zoomed := a.split.on && a.split.zoomed
	mode := a.mode
	if zoomed {
		mode = a.split.side
	}
	if mode == modeFanqie && a.fq != nil {
		if top := a.fq.top(); top != nil && top.kind == fqPageReader {
			return // The reader owns actFQFind.
		}
	}
	if !zoomed && a.fqHosted() {
		return // and so it does in 微信读书
	}
	if !zoomed && mode == modeDouyin {
		a.commentFindKeys(c, textFocused)
	}
	for _, k := range a.bound(actFocusSearch).combos {
		if textFocused && k.mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
			continue
		}
		c.OnShortcut(k.mods, k.key, func() {
			if c.ShortcutRepeated() {
				return
			}
			if zoomed && mode != modeFanqie {
				p := &a.split.picker
				p.open = true
				p.searchBox.SelectAll(c)
				return
			}
			a.focusSearch(c, mode)
		})
	}
}

func (a *app) focusSearch(c *ui.Context, mode appMode) {
	var box *ui.Handle
	switch mode {
	case modeDouyin:
		box = &a.searchBox
		if _, _, ok := a.stageSearchField(c); ok {
			a.stageHUD.wake = true // the field comes with the controls
			box.SelectAll(c)
			return
		}
	case modeHongguo:
		if a.hg == nil {
			return
		}
		box = &a.hg.searchBox
	case modeBili:
		if a.bili == nil {
			return
		}
		box = &a.bili.searchBox
	case modeNetease:
		if a.netease == nil {
			return
		}
		a.netease.lyricsOpen = false
		box = &a.netease.searchBox
	case modeFanqie:
		if a.fq == nil {
			return
		}
		box = &a.fq.searchBox
	case modeWeread:
		if a.wr == nil {
			return
		}
		box = &a.wr.searchBox
	default:
		return
	}
	if a.enlarged() {
		a.setFullScreen(false)
	}
	if mode == modeBili && a.biliImmersiveStage(nil) {
		a.bili.revealSearch = true
	}
	box.SelectAll(c)
}

// defaultBossKey is unset by default so Jvideo never claims a system-wide
// hotkey until the user explicitly configures one.
var defaultBossKey keyCombo

// bossKeyRecording is Settings waiting for a new global boss key combo.
type bossKeyRecording struct {
	focus bool
	note  string
}

var accelPunct = map[ui.Key]string{
	ui.KeyMinus:        "-",
	ui.KeyEqual:        "=",
	ui.KeyComma:        ",",
	ui.KeyPeriod:       ".",
	ui.KeySlash:        "/",
	ui.KeySemicolon:    ";",
	ui.KeyQuote:        "'",
	ui.KeyBracketLeft:  "[",
	ui.KeyBracketRight: "]",
	ui.KeyBackslash:    "\\",
	ui.KeyBackquote:    "`",
}

// accelerator formats k as a mygo.GlobalShortcut accelerator string (e.g.
// "Ctrl+Alt+B", "Alt+`", "F9").
func (k keyCombo) accelerator() (string, bool) {
	if k.key == 0 || k.key == ui.KeyBack || k.key == ui.KeyForward {
		return "", false
	}
	keyName, ok := accelPunct[k.key]
	if !ok {
		n, found := lookupKey(k.key)
		if !found {
			return "", false
		}
		keyName = n.id
	}
	var parts []string
	if k.mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if k.mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if k.mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if k.mods&ui.Super != 0 {
		parts = append(parts, "Super")
	}
	return strings.Join(append(parts, keyName), "+"), true
}

func bossKeyLabel(k keyCombo) string {
	if k.key == 0 {
		return "未设置"
	}
	return k.label()
}

func isFunctionKey(k ui.Key) bool {
	return k >= ui.KeyF1 && k <= ui.KeyF24
}

// validateBossKey checks whether k is safe to register as a system-wide boss key.
func validateBossKey(k keyCombo) (string, bool) {
	if _, ok := k.accelerator(); !ok {
		return "不支持该按键，请换一个键", false
	}
	if !isFunctionKey(k.key) && k.mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
		return onOff(runtime.GOOS == "darwin",
			"全局老板键请搭配 Ctrl / Option / ⌘ 等修饰键，或使用 F1–F24",
			"全局老板键请搭配 Ctrl / Alt 等修饰键，或使用 F1–F24"), false
	}
	switch {
	case k.mods == ui.Cmd|ui.Shift && k.key == ui.KeyT:
		return k.label() + " 留给了「窗口置顶」，换一个键", false
	case k.mods == ui.Cmd|ui.Shift && (k.key == ui.KeyBracketLeft || k.key == ui.KeyBracketRight):
		return k.label() + " 留给了「窗口透明度」，换一个键", false
	case k.mods == ui.Cmd && (k.key == ui.KeyEqual || k.key == ui.KeyMinus || k.key == ui.Key0),
		k.mods == ui.Cmd|ui.Shift && k.key == ui.KeyEqual:
		return k.label() + " 留给了「界面缩放」，换一个键", false
	}
	return "", true
}

// parseBossKey reads settings.BossKey: "" or an invalid value leaves the boss
// key unset.
func parseBossKey(s string) keyCombo {
	if s == "" {
		return keyCombo{}
	}
	if cs, ok := parseCombos(s); ok && len(cs) == 1 {
		if _, valid := validateBossKey(cs[0]); valid {
			return cs[0]
		}
	}
	return keyCombo{}
}

func (a *app) currentBossKey() keyCombo {
	return a.bossKey
}

func (a *app) registerGlobal(acc string, fn func()) error {
	if a.registerGlobalKey != nil {
		return a.registerGlobalKey(acc, fn)
	}
	if a.win == nil {
		return nil
	}
	return mygo.GlobalShortcut.Register(acc, fn)
}

func (a *app) unregisterGlobal(acc string) {
	if a.unregisterGlobalKey != nil {
		a.unregisterGlobalKey(acc)
		return
	}
	if a.win == nil {
		return
	}
	mygo.GlobalShortcut.Unregister(acc)
}

func (a *app) unregisterBossKey() {
	if a.bossKeyReg != "" {
		a.unregisterGlobal(a.bossKeyReg)
		a.bossKeyReg = ""
	}
}

func (a *app) applyBossKey(k keyCombo) error {
	if k.key == 0 {
		a.unregisterBossKey()
		a.bossKeyErr = ""
		return nil
	}
	acc, ok := k.accelerator()
	if !ok {
		a.unregisterBossKey()
		a.bossKeyErr = "老板键配置无效，请重新设置"
		return fmt.Errorf("invalid boss key: %v", k)
	}
	if a.bossKeyReg == acc {
		a.bossKeyErr = ""
		return nil
	}
	a.unregisterBossKey()
	err := a.registerGlobal(acc, func() {
		if a.quitting || a.bossKeyRec != nil {
			return
		}
		a.toggleBossHide()
		a.redraw()
	})
	if err != nil {
		a.bossKeyErr = k.label() + " 已被系统或其他程序占用，请点击右侧重新设置"
		return err
	}
	a.bossKeyReg = acc
	a.bossKeyErr = ""
	return nil
}

// syncBossKey registers the current boss key with the OS unless recording.
func (a *app) syncBossKey() error {
	if a.bossKeyRec != nil {
		return nil
	}
	return a.applyBossKey(a.currentBossKey())
}

// setBossKey updates and registers the global boss key, rolling back to the
// previous binding if OS registration fails.
func (a *app) setBossKey(k keyCombo) error {
	if k.key == 0 {
		a.bossKey = keyCombo{}
		a.bossKeyRec = nil
		a.unregisterBossKey()
		a.bossKeyErr = ""
		a.toast = "已关闭老板键"
		return nil
	}
	prev := a.bossKey
	if err := a.applyBossKey(k); err != nil {
		a.bossKey = prev
		if a.bossKeyRec == nil {
			_ = a.applyBossKey(prev)
		}
		return err
	}
	a.bossKey = k
	a.bossKeyRec = nil
	a.toast = "老板键已设为 " + k.label()
	return nil
}

func (a *app) startBossKeyRec() {
	a.keyRec = nil
	a.bossKeyRec = &bossKeyRecording{focus: true}
	a.unregisterBossKey()
}

func (a *app) cancelBossKeyRec() {
	if a.bossKeyRec == nil {
		return
	}
	a.bossKeyRec = nil
	_ = a.syncBossKey()
}

func (a *app) recordBossKey(ev ui.InputEvent) {
	r := a.bossKeyRec
	if r == nil || ev.Kind != ui.InputKeyDown || ev.Repeat {
		return
	}
	k := keyCombo{ev.Mods, ev.Key}
	if _, ok := lookupKey(k.key); !ok {
		return
	}
	if msg, ok := validateBossKey(k); !ok {
		r.note = msg
		return
	}
	if err := a.setBossKey(k); err != nil {
		r.note = k.label() + " 已被系统或其他程序占用，请换一个键"
		return
	}
}

// anyKeyDown reports whether a key of combos is held.
func anyKeyDown(c *ui.Context, combos []keyCombo) bool {
	for _, k := range combos {
		if c.KeyDown(k.key) {
			return true
		}
	}
	return false
}

// stepKeys runs step(-1) on 上一个's keys and step(1) on 下一个's: ↑ or W
// and ↓ or S by default, as Douyin's web player has them, though its list
// under ? leaves the letters out. Callers register it only while no text
// field, menu or dialog takes the keys (#973).
func (a *app) stepKeys(c *ui.Context, step func(d int)) {
	for _, s := range [...]struct {
		id keyActionID
		d  int
	}{{actPrev, -1}, {actNext, 1}} {
		for _, k := range a.bound(s.id).combos {
			c.OnShortcut(k.mods, k.key, func() { step(s.d) })
		}
	}
}

// defaultBoostRate is what a held → plays at when unconfigured, and boostRates
// are the selectable choices in 设置 → 播放 (#518): allBoostRates up to
// maxSpeed, no 4x on Windows (#1043).
const defaultBoostRate = 2

var (
	allBoostRates = []float64{1.5, 2, 2.5, 3, 4}
	boostRates    = slices.DeleteFunc(slices.Clone(allBoostRates), func(r float64) bool { return r > maxSpeed })
)

// normalizeBoostRate is r where it is a choice, a 4x saved on another
// platform at maxSpeed, and anything else defaultBoostRate.
func normalizeBoostRate(r float64) float64 {
	if slices.Contains(allBoostRates, r) {
		return min(r, maxSpeed)
	}
	return defaultBoostRate
}

// boostRateValue returns the configured hold-forward playback speed, falling
// back to defaultBoostRate when unset or outside boostRates.
func (a *app) boostRateValue() float64 {
	return normalizeBoostRate(a.boostRate)
}

func (a *app) setBoostRate(r float64) {
	a.boostRate = normalizeBoostRate(r)
	if a.fwd.boosted {
		a.applyRate()
	}
}

// boostHoldDelay is how long → must be held before entering boost playback,
// independent of the OS keyboard repeat delay (#475).
const boostHoldDelay = 300 * time.Millisecond

// forward is a key of 前进 (→ or D by default) held: let go of before
// boostHoldDelay, the video goes on 5 s; held past it, it plays at the
// configured boost rate until let go of, as Douyin's.
type forward struct {
	held, boosted bool
	fromPip       bool // only the window that received the press knows when it is released
	downAt        time.Time
	backAt        time.Time // ← held repeats a step back at most every backEvery
	fwdAt         time.Time // → held repeats a step forward at most every backEvery when boost is unsupported
}

const backEvery = 200 * time.Millisecond

// repeatEvery is how often a held key turns the volume or the speed one
// step more, slower than a fast OS repeat that would run it to the end at
// once (#1042). The other actions switch something and take a press once.
var repeatEvery = map[keyActionID]time.Duration{
	actVolumeUp: 100 * time.Millisecond, actVolumeDown: 100 * time.Millisecond,
	actSpeedUp: 140 * time.Millisecond, actSpeedDown: 140 * time.Millisecond,
}

type keyTimes [actCount]time.Time

// onKey runs fn on a press of id's keys, and while they are held again
// every repeatEvery[id], where id has one.
func (a *app) onKey(c *ui.Context, id keyActionID, fn func()) func() {
	every, repeats := repeatEvery[id]
	return func() {
		now := c.Now()
		if c.ShortcutRepeated() && (!repeats || now.Sub(a.keyAt[id]) < every) {
			return
		}
		a.keyAt[id] = now
		fn()
	}
}

// rate is what the mode showing plays at.
func (a *app) rate() float64 {
	return a.rateOf(a.mode)
}

// rateOf is what m's videos play at: its speed, or the configured boost rate
// while → is held over the mode showing, which the keys go to.
func (a *app) rateOf(m appMode) float64 {
	if a.fwd.boosted && m == a.mode {
		return a.boostRateValue()
	}
	return a.speedOf(m)
}

// shownVideo is the short video the player shows, nil over covers.
func (a *app) shownVideo() *slot {
	if a.mode != modeDouyin || len(a.pages) == 0 {
		return nil
	}
	p := a.cur()
	if !p.plays() || p.idx >= len(p.list) {
		return nil
	}
	return p.list[p.idx]
}

// Capture playback state before seeking: a seek can finish a playing video
// or clear its finished flag. Finished videos still accept ← and Home.
func (a *app) seekBy() (seek func(time.Duration), canResume, finished bool) {
	switch a.mode {
	case modeDouyin:
		if s := a.shownVideo(); s != nil && s.v.Live == nil && !s.v.IsAlbum() {
			return func(d time.Duration) { a.seek(s, s.at()+d) }, a.paused && (s.dec != nil || s.live != nil), false
		}
	case modeHongguo:
		if a.hgPlaying() && a.hg.player != nil {
			hp := a.hg.player
			return func(d time.Duration) { a.hgSeek(hp, hp.at()+d) }, hp.paused && hp.pl.vp != nil, hp.finished
		}
	case modeBili:
		if (a.biliPlaying() || (a.pipOn && a.biliHasVideoInPip())) && a.bili != nil && a.bili.player != nil {
			bp := a.bili.player
			return a.biliSeekRelative, bp.paused && bp.pl.vp != nil, bp.finished
		}
	case modeNetease:
		if a.neteaseHasTrack() {
			p := a.netease.player
			return a.neteaseSeekRelative, p.paused && p.audio != nil, false
		}
	}
	return nil, false, false
}

// seekStart runs only where seekBy enables the seek keys. Hold-to-boost can
// start before the stream loads, but a jump needs a player ready to seek.
func (a *app) seekStart(c *ui.Context, pip bool) {
	switch a.mode {
	case modeDouyin:
		s := a.shownVideo()
		if s == nil || (s.dec == nil && s.live == nil) {
			return
		}
		a.seek(s, 0)
	case modeHongguo:
		if a.hg == nil || a.hg.player == nil || a.hg.player.pl.vp == nil {
			return
		}
		a.hgSeek(a.hg.player, 0)
	case modeBili:
		if a.bili == nil || a.bili.player == nil || a.bili.player.pl.vp == nil {
			return
		}
		a.biliSeek(a.bili.player, 0)
	case modeNetease:
		if a.netease == nil || a.netease.player == nil || a.netease.player.audio == nil {
			return
		}
		a.neteaseSeek(0)
	default:
		return
	}
	a.indicate("回到开头", "00:00")
	if pip { // The minimized main stage cannot draw the indicator.
		a.indicatorElsewhere(c)
	}
}

// pipActs are the player's keys 小窗 takes as well as the seek keys (#371):
// those for what it plays and shows, not those opening a panel or going
// full screen in the main window, minimized behind it.
var pipActs = map[keyActionID]bool{
	actVolumeUp: true, actVolumeDown: true, actSpeedUp: true, actSpeedDown: true, actSpeedReset: true,
	actClear: true, actDanmaku: true, actAutoNext: true, actHGNextDrama: true, actVideoMute: true,
}

// neteasePlayerActs are the scopePlayer actions with run callbacks valid in
// NetEase Cloud Music's audio-only mode. Video-only actions (clear, fullscreen,
// theater, portrait, playback speed, rotation) are intentionally excluded.
var neteasePlayerActs = map[keyActionID]bool{
	actVolumeUp:   true,
	actVolumeDown: true,
}

// clearHeldPlayerKey drops the app-side state of a held player shortcut when
// the window loses focus. mygo clears its own key state on blur, so waiting for
// a later KeyUp here can leave → boost active forever.
func (a *app) clearHeldPlayerKey() {
	boosted := a.fwd.boosted
	a.fwd = forward{}
	if boosted {
		a.applyRate()
		a.redraw()
	}
}

// playerKeys registers the keys of the player showing unless blocked, as by
// a dialog or a text field, and ends a held → once it is let go of. In 小窗
// (pip) it registers pipActs alone.
func (a *app) playerKeys(c *ui.Context, blocked, pip bool) {
	seek, canResume, finished := a.seekBy()
	canBoost := a.mode != modeNetease
	if a.fwd.held && (a.fwd.fromPip == pip || !a.pipOn) {
		var resume func()
		if canResume && !finished {
			resume = a.playPause(false, false)
		}
		if !canBoost {
			if a.fwd.boosted {
				a.fwd.boosted = false
				a.applyRate()
				a.redraw()
			}
			a.fwd.held = false
			a.fwd.downAt = time.Time{}
		} else if !anyKeyDown(c, a.bound(actSeekForward).combos) {
			switch {
			case a.fwd.boosted:
				a.fwd.boosted = false
				a.applyRate()
				a.redraw()
			case seek != nil && !finished:
				// Seek while paused so a tap near the end won't trigger auto-next.
				seek(5 * time.Second)
				if resume != nil {
					resume()
				}
				a.indicate("快进", "+5秒")
			}
			a.fwd.held = false
			a.fwd.downAt = time.Time{}
		} else if !a.fwd.boosted && !blocked && seek != nil && !finished {
			if left := a.fwd.downAt.Add(boostHoldDelay).Sub(c.Now()); left <= 0 {
				a.fwd.boosted = true
				a.applyRate()
				if resume != nil {
					resume()
				}
				a.redraw()
			} else {
				c.After(left)
			}
		}
	}
	if blocked {
		return
	}
	if a.mode == modeBili && a.bili != nil && a.bili.top() != nil {
		for _, k := range a.bound(actBiliBack).combos {
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.biliNavigateBack()
				}
			})
		}
	}
	scope := scopePlayer // the players without keys of their own
	neteaseMode := false
	s := a.shownVideo()
	switch {
	case a.hgPlaying() && a.hg.player != nil:
		scope = scopeHG
	case a.biliPlaying() || a.biliLivePlaying() || (pip && (a.biliHasVideoInPip() || a.biliHasLiveInPip())):
		scope = scopeBili
	case a.mode == modeNetease && a.neteaseHasTrack():
		neteaseMode = true
	case s != nil:
		scope = scopeDouyin
	default:
		return
	}
	if !pip && !slices.Contains(a.keyHintTriggers(), questionKey) { // else keyHintKeys takes it (#157)
		c.OnShortcut(ui.Shift, ui.KeySlash, func() { a.openSettings(settingsKeys) })
	}
	if s != nil && len(s.photos()) > 1 { // the seek keys go through a 图文 post's pictures
		for id, d := range map[keyActionID]int{actSeekBack: -1, actSeekForward: 1} {
			for _, k := range a.bound(id).combos {
				c.OnShortcut(k.mods, k.key, func() { a.stepPhoto(s, d) })
			}
		}
	}
	for id := range actCount {
		run, in := keyActions[id].run, keyActions[id].scope
		active := in == scopePlayer || in == scope
		if neteaseMode {
			active = neteasePlayerActs[id]
		}
		switch id {
		case actNotInterested:
			active = a.canMarkNotInterested(s)
		case actRecommend:
			active = a.canRecommend(s)
		case actRotateVideo, actResetRotation, actMirrorH, actMirrorV:
			active = !neteaseMode && a.videoRotation.player != nil
		case actLocalCategory, actLocalTrash:
			active = false // over a local video alone, below
		}
		if s != nil && isLocalVideo(s.v) && (in == scopeDouyin || in == scopeDouyinOnly) {
			active = localKeys[id]
		}
		if run == nil || !active || pip && !pipActs[id] {
			continue
		}
		for _, k := range a.bound(id).combos {
			c.OnShortcut(k.mods, k.key, a.onKey(c, id, func() { run(a, s) }))
		}
	}
	if seek == nil {
		return
	}
	for _, k := range a.bound(actSeekStart).combos {
		c.OnShortcut(k.mods, k.key, func() {
			if !c.ShortcutRepeated() {
				a.seekStart(c, pip)
			}
		})
	}
	back := func() {
		if now := time.Now(); !c.ShortcutRepeated() || now.Sub(a.fwd.backAt) >= backEvery {
			a.fwd.backAt = now
			seek(-5 * time.Second)
			if canBoost {
				a.indicate("快退", "-5秒")
			}
		}
	}
	for _, k := range a.bound(actSeekBack).combos {
		c.OnShortcut(k.mods, k.key, back)
	}
	forward := func() {
		if !canBoost {
			if now := time.Now(); !c.ShortcutRepeated() || now.Sub(a.fwd.fwdAt) >= backEvery {
				a.fwd.fwdAt = now
				seek(5 * time.Second)
			}
			return
		}
		if !c.ShortcutRepeated() && !a.fwd.held {
			a.fwd.held = true
			a.fwd.fromPip = pip
			a.fwd.downAt = c.Now()
			c.After(boostHoldDelay)
		}
	}
	for _, k := range a.bound(actSeekForward).combos {
		c.OnShortcut(k.mods, k.key, forward)
	}
}

// playPause is what the 播放/暂停 keys do in the player showing, nil without
// one that takes them now.
func (a *app) playPause(blocked, shortVideoBlocked bool) func() {
	switch {
	case a.isShortVideo():
		if !shortVideoBlocked {
			return a.toggle
		}
	case blocked:
	case a.hgPlaying():
		return a.hgTogglePlay
	case a.biliPlaying():
		return a.biliTogglePlay
	case a.biliLivePlaying():
		return a.biliToggleLivePlay
	case a.mode == modeNetease && a.neteaseHasTrack():
		return a.neteaseTogglePlay
	}
	return nil
}

// boostBadge shows over the video while a held → plays it at the configured boost rate.
func (a *app) boostBadge(c *ui.Context) {
	if !a.fwd.boosted {
		return
	}
	var top, height, pad, font float32 = 18, 30, 14, 13
	if w, h := c.Size(); w < 300 || h < 250 {
		top, height, pad, font = 8, 24, 8, 11
	}
	ui.Row(c.Key("boost")).Absolute().Top(top).Left(0).Right(0).Justify(ui.Center).PassThrough().ZIndex(20).Children(func() {
		ui.Row(c).Height(height).PaddingX(pad).Radius(height / 2).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
			ui.Text(c, tl(fmt.Sprintf("%g 倍速播放中 ▸▸", a.boostRateValue()))).FontSize(font).FontWeight(600).TextColor(white)
		})
	})
}

// speedSteps are the choices of 调速步进; the first launch's is 0.25.
var speedSteps = []float64{0.1, 0.25, 0.5}

// playSpeedStep is how much the speed keys change the speed.
func (a *app) playSpeedStep() float64 {
	if slices.Contains(speedSteps, a.speedStep) {
		return a.speedStep
	}
	return 0.25
}

// liveShowing reports whether the player showing plays a live stream, which
// keeps to 1x whatever the speed.
func (a *app) liveShowing() bool {
	if s := a.shownVideo(); s != nil && s.v.Live != nil {
		return true
	}
	return a.biliLivePlaying() || (a.pipOn && a.biliHasLiveInPip())
}

// albumShowing reports whether the player showing shows a 图文 post,
// which has no speed.
func (a *app) albumShowing() bool {
	s := a.shownVideo()
	return s != nil && s.v.IsAlbum()
}

// noSpeed says why the speed keys do nothing here, if they do nothing.
func (a *app) noSpeed() bool {
	switch {
	case a.mode == modeNetease:
		return true
	case a.liveShowing():
		a.indicate("直播不能调倍速", "")
	case a.albumShowing():
		a.indicate("图文不能调倍速", "")
	default:
		return false
	}
	return true
}

// nudgeSpeed plays a 调速步进 faster (sign 1) or slower (-1).
func (a *app) nudgeSpeed(sign int) {
	if a.noSpeed() {
		return
	}
	a.keySpeed(max(minSpeed, a.playSpeed()+float64(sign)*a.playSpeedStep()))
	a.indicate("倍速", fmt.Sprintf("%gx", a.playSpeed()))
}

func toggledSpeed(current, previous float64) float64 {
	if current == 1 && previous > 0 {
		return previous
	}
	return 1
}

func (a *app) resetSpeed() {
	if a.noSpeed() {
		return
	}
	a.keySpeed(toggledSpeed(a.playSpeed(), a.previousSpeeds[a.mode]))
	a.indicate("倍速", fmt.Sprintf("%gx", a.playSpeed()))
}

const maxVolumeStep = 25

// volumeStepOf is a saved 音量步进 in percent within 1–25; 0 is the default 10.
func volumeStepOf(pct int) int {
	if pct == 0 {
		return 10
	}
	return min(maxVolumeStep, max(1, pct))
}

// volumeStep is how far the volume keys turn the sound.
func (a *app) volumeStep() int { return volumeStepOf(a.volumeStepPct) }

// wheelVolumeStep is how far a notch of the wheel turns the sound (#1000),
// apart from the keys' step.
func (a *app) wheelVolumeStep() int { return volumeStepOf(a.wheelStepPct) }

func (a *app) volumeKeyDelta() float64 { return float64(a.volumeStep()) / 100 }

// Detached players also use ↑/↓. In the grid and PiP the arrows navigate.
func (a *app) volumeKeys(c *ui.Context, arrows bool, nudge func(float64)) {
	up := a.onKey(c, actVolumeUp, func() { nudge(a.volumeKeyDelta()) })
	down := a.onKey(c, actVolumeDown, func() { nudge(-a.volumeKeyDelta()) })
	if arrows {
		c.OnShortcut(0, ui.KeyUp, up)
		c.OnShortcut(0, ui.KeyDown, down)
	}
	for _, k := range a.bound(actVolumeUp).combos {
		c.OnShortcut(k.mods, k.key, up)
	}
	for _, k := range a.bound(actVolumeDown).combos {
		c.OnShortcut(k.mods, k.key, down)
	}
}

// Remove floating point drift at whole percentages without rounding away
// the smaller deltas from a trackpad.
func nudgedVolume(base, delta float64) float64 {
	v := base + delta
	if rounded := math.Round(v*100) / 100; math.Abs(v-rounded) < 1e-9 {
		return rounded
	}
	return v
}

// nudgeVolume turns the sound up or down by d, unmuted.
func (a *app) nudgeVolume(d float64) {
	a.unmuteShownVideo() // the video muted for itself has its sound back (#150)
	base := a.volume
	if a.muted {
		base = 0
	}
	a.setVolume(nudgedVolume(base, d), false)
	// Under 全局静音 the volume changes for after it, and the sound stays off.
	a.indicate(onOff(a.globalMute, "音量（已全局静音）", "音量"), fmt.Sprintf("%d%%", int(math.Round(a.volume*100))))
}

// indicatorFade is how long the stage's indicator takes to fade out.
const indicatorFade = time.Second

// indicator is a value a key just set, shown at the stage's top left as
// Global Speed shows a page's video speed, fading out as it grows a little
// (#26). Pressing again shows the new value from the start.
type indicator struct {
	label, value string    // as "倍速" "1.25x"; a message has no value
	at           time.Time // when a stage first drew it; zero before
	fresh        bool      // set since the last frame
	drawn        bool      // a stage drew it this frame
}

func (a *app) indicate(label, value string) {
	a.indicator = indicator{label: label, value: value, fresh: true}
}

// stageIndicator draws the indicator at the top left of the stage it is
// called in, below the stage's top bar and the window's buttons, where it
// keeps off the subject of the picture.
func (a *app) stageIndicator(c *ui.Context) {
	in := &a.indicator
	if in.label == "" {
		return
	}
	in.drawn = true
	if in.at.IsZero() {
		in.at = c.Now()
	}
	p := float32(c.Now().Sub(in.at)) / float32(indicatorFade)
	if p >= 1 {
		*in = indicator{}
		return
	}
	c.AnimationFrame()
	p *= p // ease in: slow to start fading, as Global Speed's
	ui.Row(c.Key("stage-indicator")).Absolute().Top(a.stageIndicatorTop()).Left(20).PassThrough().ZIndex(20).Children(func() {
		// About the size of boostBadge's pill, so it says the value without
		// taking the eye from the video.
		ui.Row(c).AlignItems(ui.Baseline).Gap(6).PaddingY(6).PaddingX(14).Radius(100).
			Background(ui.RGBA(0, 0, 0, 0.65)).Border(1, white.Alpha(0.2)). // over a white picture, 4.8:1 for the label
			Opacity(1-p).Scale(0.97+0.06*p, 0.97+0.06*p).TransformOrigin(0, 0.5).Children(func() {
			if in.value == "" {
				ui.Text(c, tl(in.label)).FontSize(13).FontWeight(600).TextColor(white)
				return
			}
			ui.Text(c, tl(in.label)).FontSize(12).TextColor(white.Alpha(0.75))
			ui.Text(c, tl(in.value)).FontSize(16).FontWeight(600).FontFeatures("tnum").TextColor(white)
		})
	})
}

// indicatorElsewhere says a value a key set this frame in a toast where no
// stage shows it, as over the covers of a grid. Run after the stages.
func (a *app) indicatorElsewhere(c *ui.Context) {
	in := &a.indicator
	if in.fresh && !in.drawn {
		c.AddToast(ui.Toast{ID: "indicator", Title: tl(strings.TrimSpace(in.label + " " + in.value))})
		*in = indicator{}
	}
	in.fresh, in.drawn = false, false
}

// toggleTheater fills the window with the video (网页全屏), or not; out of
// the full screen it took, or 小竖屏, either way.
func (a *app) toggleTheater() {
	if a.portrait {
		a.exitPortrait()
		return
	}
	took := a.tookScreen
	a.takeScreen(false)
	a.theater = !a.theater || took && a.fullScreen()
}
