package app

// English for 番茄's directory sections (#321) and reading on from a
// double-clicked paragraph (#322).
func init() {
	for zh, en := range map[string]string{
		"下一段 %s": "Next: %s",
		"听书已停止，双击正文可从该处继续朗读": "Reading aloud stopped. Double-click the text to go on from there",
	} {
		enText[zh] = en
	}
}
