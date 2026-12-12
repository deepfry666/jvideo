// Package settingsfile defines the shared settings.json schema. The installer
// must validate backups without linking the UI, media or speech engines.
package settingsfile

import "encoding/json"

// Profile uses the app's behavior-bearing types at runtime and their plain
// data representations for installer validation.
type Profile[Enhance, TTS, Subtitle any] struct {
	AutoNext           bool     `json:"autoNext"`
	ReverseNext        bool     `json:"reverseNext,omitempty"`  // 倒序连播 in an author's works or a 合集 (#229)
	FollowLatest       bool     `json:"followLatest,omitempty"` // 关注 sorted 最新, the newest videos first (#227)
	SearchVideos       bool     `json:"searchVideos,omitempty"` // 抖音 searches 视频 only, not 综合 (#358)
	SkipLive           bool     `json:"skipLive,omitempty"`
	SkipAds            bool     `json:"skipAds,omitempty"`      // 推荐 skips what Douyin marks an ad, 带货 among them (#183)
	AutoHideHUD        bool     `json:"autoHideHUD,omitempty"`  // 抖音播放时自动隐藏底栏、标题与互动栏；默认关闭（常驻显示）
	LoudnessNorm       bool     `json:"loudnessNorm,omitempty"` // 音量均衡
	Danmaku            bool     `json:"danmaku"`
	DanmakuSpeed       float64  `json:"danmakuSpeed,omitempty"`
	DanmakuSize        float32  `json:"danmakuSize,omitempty"`
	DanmakuWeight      int      `json:"danmakuWeight,omitempty"`
	DanmakuStroke      string   `json:"danmakuStroke,omitempty"`
	DanmakuOpacity     float32  `json:"danmakuOpacity,omitempty"`
	DanmakuArea        float32  `json:"danmakuArea,omitempty"`
	DanmakuMerge       *bool    `json:"danmakuMerge,omitempty"`     // nil or true folds repeats into one, as 来了×12
	DanmakuMergeText   bool     `json:"danmakuMergeText,omitempty"` // the count as 来了(12) in the comment's white (#349)
	DanmakuOverBars    bool     `json:"danmakuOverBars,omitempty"`  // comments take the black bar above the picture (#349)
	DanmakuHoverHold   bool     `json:"danmakuHoverHold,omitempty"` // hovering a bullet comment holds it still with a highlight pill
	DanmakuBlock       []string `json:"danmakuBlock,omitempty"`     // words whose bullet comments are not shown
	Quality            string   `json:"quality"`                    // "" or 智能 for Douyin's pick
	LiveQuality        string   `json:"liveQuality,omitempty"`      // "" or 智能 for live default
	Volume             float64  `json:"volume"`
	PlaybackSpeed      float64  `json:"playbackSpeed"`
	DouyinDefaultSpeed float64  `json:"douyinDefaultSpeed,omitempty"` // 抖音全局默认倍速 (#576); 0 = 记住上次
	BiliDefaultSpeed   float64  `json:"biliDefaultSpeed,omitempty"`   // B 站全局默认倍速 (#576); 0 = 记住上次
	SpeedStep          float64  `json:"speedStep,omitempty"`          // 调速步进 of the speed keys
	BoostRate          float64  `json:"boostRate,omitempty"`          // 长按前进倍速 while → is held (#518)
	Muted              bool     `json:"muted"`
	StartMute          *bool    `json:"startMute,omitempty"`          // 启动时静音: nil or true starts Douyin silent
	AutoCheckUpdate    *bool    `json:"autoCheckUpdate,omitempty"`    // nil or true enables automatic update checks
	LastSeenVersion    string   `json:"lastSeenVersion,omitempty"`    // last app version whose release notes were seen
	Theme              string   `json:"theme,omitempty"`              // "", "light", or "dark"
	StartPage          string   `json:"startPage,omitempty"`          // Douyin: "" (推荐), "picks", "follow", "friends", "live", "drama"
	DownloadDir        string   `json:"downloadDir,omitempty"`        // Douyin download directory; "" for ~/Downloads
	DownloadConfirm    *bool    `json:"downloadConfirm,omitempty"`    // nil or true: confirm before starting a download
	DownloadCover      bool     `json:"downloadCover,omitempty"`      // 下载时保存封面 (#473)
	DownloadDanmakuSub bool     `json:"downloadDanmakuSub,omitempty"` // 下载时保存字幕与弹幕 (#473)
	Mode               string   `json:"mode,omitempty"`
	EnabledModes       []string `json:"enabledModes,omitempty"`
	ModeOrder          []string `json:"modeOrder,omitempty"`   // order of the modes in the menu and edge dock (#197)
	HiddenModes        []string `json:"hiddenModes,omitempty"` // modes left out of the menu, edge dock and cycling (#197)
	DockOrder          []string `json:"dockOrder,omitempty"`   // Douyin's sidebar order by dyDockID; nil for default (#449)
	HiddenDock         []string `json:"hiddenDock,omitempty"`  // Douyin's hidden sidebar entries (#449)
	EdgeDockOff        bool     `json:"edgeDockOff,omitempty"` // do not bring the mode dock out at the window's left edge (#197)
	ExtPlayer          string   `json:"extPlayer,omitempty"`   // mpv, potplayer, iina, vlc or custom; "" picks first found (#185)
	ExtPlayerPath      string   `json:"extPlayerPath,omitempty"`
	ExtPlayerArgs      string   `json:"extPlayerArgs,omitempty"`   // extra args for the external player, e.g. mpv 4K upscale / interpolation (#185)
	ExtEnhance         Enhance  `json:"extEnhance,omitempty"`      // composable mpv 超分 / 画面增强 / 60·90·120 补帧 (#546)
	HGStartPage        string   `json:"hgStartPage,omitempty"`     // Hongguo: "" (发现), "rank", "filter", "new", "track"
	HGAutoNext         *bool    `json:"hgAutoNext,omitempty"`      // nil or true: auto-advance Hongguo episodes
	HGNextSeason       *bool    `json:"hgNextSeason,omitempty"`    // nil or true: a season's last episode goes on to the next season's first (#189)
	HGQuality          string   `json:"hgQuality,omitempty"`       // "" or 智能 for Hongguo's pick
	BiliStartPage      string   `json:"biliStartPage,omitempty"`   // Bilibili: "" (首页), "dynamic", "popular", "rank", "pgc", "live", "mine"
	BiliAutoPip        *bool    `json:"biliAutoPip,omitempty"`     // nil or true: auto-open 小窗 when leaving a playing Bilibili video/live
	BiliAutoNext       *bool    `json:"biliAutoNext,omitempty"`    // nil or true: auto-advance Bilibili parts / PGC episodes
	BiliQuality        int      `json:"biliQuality,omitempty"`     // 0 for auto, or Bilibili QN
	BiliGridDensity    string   `json:"biliGridDensity,omitempty"` // Bilibili feed card density: "", "medium", or "compact"
	BiliWatchLayout    string   `json:"biliWatchLayout,omitempty"` // Bilibili watch page layout: "" (classic wide) or "immersive"
	BiliWindowMode     string   `json:"biliWindowMode,omitempty"`  // Bilibili window mode: "" (single window) or "multi" (independent video windows, #541)
	BiliWindowSize     [2]int   `json:"biliWindowSize,omitzero"`   // last normal video window size in DIPs
	BiliRightClick     string   `json:"biliRightClick,omitempty"`  // a right click on the picture: a biliRightAction, "" for none (#361)
	BiliRightDouble    string   `json:"biliRightDouble,omitempty"` // a right double click on it
	BiliDrawerWidth    float32  `json:"biliDrawerWidth,omitempty"` // Bilibili video side panel width; 0 for default (#349)
	// 空降助手 (#278): off with no server until the user fills one in, and
	// each category's policy where not its default.
	BiliSponsor       bool              `json:"biliSponsor,omitempty"`
	BiliSponsorServer string            `json:"biliSponsorServer,omitempty"`
	BiliSponsorPolicy map[string]string `json:"biliSponsorPolicy,omitempty"`
	NeteaseStartPage  string            `json:"neteaseStartPage,omitempty"` // NetEase: "" (发现), "playlists", "toplists", "mine"
	NeteaseQuality    string            `json:"neteaseQuality,omitempty"`
	NeteasePlayMode   string            `json:"neteasePlayMode,omitempty"`  // "" (列表循环), "single", "shuffle"
	NeteaseShowTrans  *bool             `json:"neteaseShowTrans,omitempty"` // nil or true: show translated lyrics

	// 弹幕保存格式 (#473): "both", "ass" or "xml". A file kept before it reads
	// as "xml", what was saved then; a first launch saves "both".
	DownloadDanmakuFormat string `json:"downloadDanmakuFormat,omitempty"`
	// 未置顶时也应用透明度 (#485): the main window takes 透明度 pinned or not.
	SeeThroughUnpinned bool `json:"seeThroughUnpinned,omitempty"`

	// 番茄小说 reader, as upstream MyDouyin saves them (fq_jvideo.go).
	FQFontSize           int       `json:"fqFontSize,omitempty"`
	FQLineHeight         int       `json:"fqLineHeight,omitempty"` // line-height percent 130..240 (1.30..2.40); 0 for default 175
	FQPageWidth          int       `json:"fqPageWidth,omitempty"`
	FQPaperTheme         string    `json:"fqPaperTheme,omitempty"` // "", "follow", "paper", "sepia", "green", "night"
	FQPageMode           string    `json:"fqPageMode,omitempty"`
	FQSpineStyle         string    `json:"fqSpineStyle,omitempty"`
	FQCommentsLayout     string    `json:"fqCommentsLayout,omitempty"` // "", "modal", "docked"
	FQParaBubbles        *bool     `json:"fqParaBubbles,omitempty"`    // nil or true shows inline paragraph comment bubbles
	FQCacheLimitMB       *int      `json:"fqCacheLimitMB,omitempty"`
	FQRecordHistory      *bool     `json:"fqRecordHistory,omitempty"` // nil or true records local reading history
	FQSidecarURL         string    `json:"fqSidecarURL,omitempty"`
	FQSidecarAllowRemote bool      `json:"fqSidecarAllowRemote,omitempty"`
	FQSidecarChapterPath string    `json:"fqSidecarChapterPath,omitempty"`
	FQTTS                *TTS      `json:"fqTTS,omitempty"`
	HGDirect             *bool     `json:"hgDirect,omitempty"`
	HGSignerURL          string    `json:"hgSignerURL,omitempty"`
	HGSignerToken        string    `json:"hgSignerToken,omitempty"`
	HGSourceReader       bool      `json:"hgSourceReader,omitempty"`   // Media Engine here rejected 红果's HEVC (#52)
	HGDenseGrid          bool      `json:"hgDenseGrid,omitempty"`      // 红果's series grids show smaller cards, more to a screen (#199)
	HGTrackWaterfall     bool      `json:"hgTrackWaterfall,omitempty"` // 红果追剧/最近观看/预约瀑布流视图 (#509)
	SubtitleSize         float32   `json:"subtitleSize,omitempty"`     // 字幕大小, a scale of subSizes; 0 for 标准
	AISub                *Subtitle `json:"aiSub,omitempty"`            // AI 实时字幕用户自填接口配置
	AISubAuto            bool      `json:"aiSubAuto,omitempty"`        // 无自带字幕时自动启用 AI 字幕
	Lang                 string    `json:"lang,omitempty"`             // 界面语言: "" for Chinese, "en" for English (#228)
	SeeThrough           float64   `json:"seeThrough,omitempty"`       // the pinned window's and 小窗's 透明度, 0 to maxSeeThrough
	PipShape             string    `json:"pipShape,omitempty"`         // 小窗方向: "" follows the picture, "portrait" or "landscape" (#371)
	CloseAction          string    `json:"closeAction,omitempty"`      // "", "ask", "tray", or "quit"
	CloseToTray          bool      `json:"closeToTray,omitempty"`      // legacy alias for closeAction == "tray"
	MinimizeToTray       bool      `json:"minimizeToTray,omitempty"`   // 最小化窗口时缩到托盘 (#362)
	AlwaysShowTray       bool      `json:"alwaysShowTray,omitempty"`   // 托盘图标常驻 (#503)
	TrayKeepsPlaying     bool      `json:"trayPlaying,omitempty"`      // 缩到托盘时继续播放 rather than pause/hibernate (#362)
	CommentsWidth        float32   `json:"commentsWidth,omitempty"`    // 抖音右侧评论区宽度，拖动左边缘后记住；0 为跟随窗口默认 (#226)
	CommentsBelow        bool      `json:"commentsBelow,omitempty"`    // 互动面板放在视频下方，适合竖屏与分栏阅读 (#207, #325)
	CommentsHeight       float32   `json:"commentsHeight,omitempty"`   // 互动面板在视频下方时的高度，拖动分隔条后记住；0 为默认 (#207)
	BlurAction           string    `json:"blurAction,omitempty"`       // 切走窗口时: "", "pause" or "pip" (#220)
	ClearScreen          bool      `json:"clearScreen,omitempty"`      // 清屏模式: video alone, no title/rail/danmaku or bar flash on switch (#247)
	DockLabels           bool      `json:"dockLabels,omitempty"`       // 侧栏显示文字: each dock entry's name under its icon (#151)
	DockAway             bool      `json:"dockAway,omitempty"`         // 播放时隐藏侧栏: collapse the left dock while a video plays (#331)
	SoftwareRender       bool      `json:"softwareRender,omitempty"`   // Windows 兼容渲染模式 (MYGO_GPU=0, #457)
	UIScale              float32   `json:"uiScale,omitempty"`          // 界面大小, one of uiScales; 0 for 100%
	UIFont               string    `json:"uiFont,omitempty"`           // 界面字体, "" for default, preset value, or custom family list (#498)

	// KeyBindings are the shortcuts bound to other keys than their defaults,
	// by keyAction id, as "speedUp": "Shift+Period"; "" for none.
	KeyBindings map[string]string `json:"keyBindings,omitempty"`
	// BossKey is the global boss key combo (e.g. "Alt+Backquote"); "" when unset.
	BossKey string `json:"bossKey,omitempty"`

	// ModeSpeeds are each mode's speed by appMode.String, 1x left out (#217).
	// nil, as written before, plays every mode at PlaybackSpeed.
	ModeSpeeds map[string]float64 `json:"modeSpeeds,omitempty"`
}

type Enhancement struct {
	Upscale string `json:"upscale,omitempty"` // "" (off), "hq", "rtx" (Windows), "anime4k"
	Picture string `json:"picture,omitempty"` // "" (off), "vivid", "cinema", "rtx_hdr" (Windows)
	Interp  string `json:"interp,omitempty"`  // "" (off), "60", "90", "120", "svp"
}

type Speech struct {
	Provider       string  `json:"provider,omitempty"`
	SystemVoice    string  `json:"systemVoice,omitempty"`
	OpenAIBaseURL  string  `json:"openAIBaseURL,omitempty"`
	OpenAIModel    string  `json:"openAIModel,omitempty"`
	OpenAIVoice    string  `json:"openAIVoice,omitempty"`
	OpenAIFormat   string  `json:"openAIFormat,omitempty"`
	Speed          float64 `json:"speed,omitempty"`
	FallbackSystem *bool   `json:"fallbackSystem,omitempty"`
	CacheDir       string  `json:"cacheDir,omitempty"`
	CacheLimitMB   *int    `json:"cacheLimitMB,omitempty"`
}

type TranslateMode string

type SubtitleConfig struct {
	BaseURL  string `json:"baseUrl,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
	Model    string `json:"model,omitempty"`
	Language string `json:"language,omitempty"` // "" = auto-detect, or ISO-639-1 ("en", "ja", ...)

	TranslateMode  TranslateMode `json:"translateMode,omitempty"`
	TargetLang     string        `json:"targetLang,omitempty"` // default "zh-CN"
	Bilingual      bool          `json:"bilingual,omitempty"`
	VerticalOffset int           `json:"verticalOffset,omitempty"`

	LLMBaseURL string `json:"llmBaseUrl,omitempty"`
	LLMAPIKey  string `json:"llmApiKey,omitempty"`
	LLMModel   string `json:"llmModel,omitempty"`
}

// Valid rejects null and any profile the app would discard during startup.
// Unknown keys are allowed and must survive an installer merge.
func Valid(raw []byte) bool {
	var doc *Profile[Enhancement, Speech, SubtitleConfig]
	return json.Unmarshal(raw, &doc) == nil && doc != nil
}
