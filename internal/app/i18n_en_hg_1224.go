package app

// English for the watched totals of 我的追剧 (#279).
func init() {
	for zh, en := range map[string]string{
		"按最近观看统计，包含未追剧的作品，每季单独计数": "Based on recent history, including shows you don’t follow. Seasons count separately.",
		"今日观看 %s · 累计 %s":         "Today %s · Total %s",
		"按红果剧集在本机的实际播放时间统计，暂停不计":  "Time dramas actually played on this device, pauses left out",
		"观看记录": "Watch history",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
