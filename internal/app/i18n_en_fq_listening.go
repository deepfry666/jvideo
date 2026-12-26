package app

// English for 番茄's directory sections (#321).
func init() {
	for zh, en := range map[string]string{
		"下一段 %s": "Next: %s",
	} {
		enText[zh] = en
	}
}
