package app

func init() {
	enText = mergeEnText(enText, map[string]string{
		"置顶窗口和小窗更透明（会先置顶）": "Make the pinned window and Mini Player more see-through (pins first)",
		"置顶窗口和小窗更不透明":      "Make the pinned window and Mini Player more opaque",
		"放大界面":             "Zoom in",
		"缩小界面":             "Zoom out",
		"还原界面缩放":           "Reset zoom",
		"切换到抖音":            "Go to Douyin",
		"切换到红果短剧":          "Go to Hongguo",
		"切换到哔哩哔哩":          "Go to Bilibili",
		"切换到网易云音乐":         "Go to NetEase Music",
		"切换到番茄小说":          "Go to Fanqie",
		"切换到微信读书":          "Go to WeRead",
		"添加备用快捷键":          "Add another key",
		"添加%s的备用快捷键":       "Add another key for %s",
		"删除快捷键":            "Remove key",
		"修改%s的快捷键 %s":      "Change key for %s, %s",
		"删除%s的快捷键 %s":      "Remove key for %s, %s",
		"「%s」加上了 %s":       "\"%s\" now also uses %s",
		"%s 已用于「%s」，继续后那边不再用这个键": "%s is used by \"%s\", which will lose it if you continue",
		"%s，右键调透明度":              "%s, right-click to adjust opacity",
		"已置顶窗口，右键置顶按钮调透明度":       "Window pinned; right-click the pin to adjust opacity",
		"文字与按钮整体缩放":              "Scales text and buttons",
		"调节主窗口与小窗透明度，也可右键置顶按钮":   "Opacity of the main window and Mini Player; or right-click the pin button",
		"窗口置顶和小窗时生效，也可右键置顶按钮":    "For the pinned window and Mini Player; or right-click the pin button",
	})
}
