package app

// English for the watched totals of 我的追剧 (#279).
func init() {
	for zh, en := range map[string]string{
		"按最近观看统计，包含未追剧的作品，每季单独计数": "Based on recent history, including shows you don’t follow. Seasons count separately.",
		"观看记录": "Watch history",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
