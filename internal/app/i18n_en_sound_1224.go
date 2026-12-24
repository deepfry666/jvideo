package app

func init() {
	for zh, en := range map[string]string{
		"直播时不自动暂停":   "Keep live streams playing",
		"直播时不自动暂停开关": "Keep live streams playing toggle",
		"切到其他程序或最小化窗口时，直播继续播放，视频仍会暂停": "Live streams play on as you leave the window; videos still pause",
		"启动音量":    "Startup volume",
		"启动音量选择":  "Startup volume choice",
		"启动音量百分比": "Startup volume percent",
		"记住上次":    "Last used",
		"固定音量":    "Fixed",
		"默认记住上次的音量。选固定音量后，下次启动从这个音量开始": "Remembers the last volume. With a fixed one, every launch starts from it",
		"直播单独记住音量":                               "Separate volume for live streams",
		"直播单独记住音量开关":                             "Separate live volume toggle",
		"抖音和 B 站直播使用自己的音量，和视频互不影响":               "Douyin and Bilibili live streams keep their own volume, apart from videos",
		"切换窗口时暂停":                                "Pause when switching windows",
		"切换窗口时暂停开关":                              "Pause when switching windows toggle",
		"切到 Jvideo 的其他窗口时暂停播放，切回来后手动继续":          "Pause when switching to another Jvideo window. Resume by hand when you return",
		"全局静音在别的程序里也生效，要带 %s、%s 或 %s，或者用 F1～F24": "Mute everywhere works in other programs too, so it needs %s, %s or %s, or one of F1–F24",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
