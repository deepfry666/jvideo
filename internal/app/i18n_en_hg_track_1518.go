package app

// English for a season watched again on the 追剧 cards (#323).
func init() {
	for zh, en := range map[string]string{
		"已看完 · 重温第 %d 集": "Watched · Rewatching Ep. %d",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
