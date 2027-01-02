package app

// English for what the 追剧 cards say beside their button: a season watched
// again (#323), a new one reserved or under way (#313).
func init() {
	for zh, en := range map[string]string{
		"已看完 · 重温第 %d 集": "Watched · Rewatching Ep. %d",
		"新季已预约":          "New season reminder set",
		"更新至%s":           "%s is out",
		"下一季":            "Next season",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
