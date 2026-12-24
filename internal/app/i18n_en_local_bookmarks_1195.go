package app

var enTextLocalBookmarks1195 = map[string]string{
	"本地收藏":      "Local bookmarks",
	"已本地收藏":     "Bookmarked",
	"加入本地收藏":    "Add to local bookmarks",
	"取消本地收藏":    "Remove local bookmark",
	"本地收藏 %s":   "Bookmark %s locally",
	"取消本地收藏 %s": "Remove %s from local bookmarks",
	"已加入本地收藏":   "Added to local bookmarks",
	"已取消本地收藏":   "Removed from local bookmarks",
	"未登录账号，已保存到「本地收藏」": "Not signed in; saved to Local bookmarks",
	"已从「本地收藏」移除":       "Removed from Local bookmarks",
	"观看记录":             "Watch history",
	"搜索本地收藏":           "Search local bookmarks",
	"搜索本地收藏…":          "Search local bookmarks…",
	"没有匹配的本地收藏":        "No matching local bookmarks",
	"还没有本地收藏":          "No local bookmarks yet",
	"在播放页、剧集详情或观看记录里点星标即可本地收藏，无需登录，清空历史也不会丢。": "Click the star in a player, a series page or the watch history. No sign-in needed, and clearing history keeps them.",
}

func init() {
	enText = mergeEnText(enText, enTextLocalBookmarks1195)
}
