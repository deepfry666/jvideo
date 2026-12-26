package app

func init() {
	for zh, en := range map[string]string{
		"内置网页打不开，请重启软件后再试":       "The built-in browser couldn't open. Restart the app and try again",
		"抖音直播间网页没有加载出来，请检查网络后再试": "Douyin's live room page didn't load. Check your network and try again",
		"抖音直播间网页的签名还没就绪，请稍后再试":   "Douyin's live room page isn't ready to sign yet. Try again later",
		"免打扰": "Muted",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
