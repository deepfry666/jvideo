package app

// English for 单解码引擎 (#305).
func init() {
	for zh, en := range map[string]string{
		"单解码引擎":     "Single decoding engine",
		"红果单解码引擎开关": "Hongguo single decoding engine toggle",
		"播放快结束时卡死可开启：不再提前打开下一集，切集会慢一点，封面预览也会停用。较旧的核显默认开启": "Turn on if playback freezes near the end of an episode: the next episode no longer opens early, so switching takes a little longer, and cover previews are off. On by default for older integrated graphics",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
