package app

func init() {
	for zh, en := range map[string]string{
		"翻译模板": "Translation templates",
		"支持任意 OpenAI 兼容接口，填入后可自由修改接口地址、API Key 和模型名":        "Any OpenAI-compatible API works; after filling in, you can freely edit the URL, API key and model name",
		"填到 /v1 或完整的 /chat/completions 地址均可":                "Either the /v1 address or the full /chat/completions URL works",
		"只把字幕文本发送到你填写的接口；不配置语音识别，也能在播放器的字幕菜单里翻译本地字幕和 B 站字幕": "Only subtitle text is sent to the API you enter. Without speech recognition, the player's subtitle menu can still translate local and Bilibili subtitles",
		"翻译已配置，可单独测试；AI 实时字幕还需配置语音识别（%s）":                   "Translation is set up and can be tested on its own; AI live subtitles also need speech recognition (%s)",
		"AI 翻译接口连接成功；语音识别尚未就绪，目前仅用于翻译视频自带的外语字幕":             "AI translation API connected. Speech recognition isn't set up yet, so it's used only for a video's own foreign subtitles",
		"未配置自定义 AI 翻译": "No custom AI translation is set up",
		"国内直连，性价比高，支持 deepseek-chat / deepseek-reasoner，需填 DeepSeek API Key": "Direct access in China, great value; supports deepseek-chat / deepseek-reasoner; needs a DeepSeek API key",
		"国内直连，需填硅基流动 API Key":                                                "Direct access in China; needs a SiliconFlow API key",
		"官方接口，需填 OpenAI API Key":                                             "Official API; needs an OpenAI API key",
		"本机 Ollama":                                                          "Local Ollama",
		"本机服务可留空 API Key":                                                    "Local services can leave the API key empty",
		"正在翻译字幕…":                                                            "Translating subtitles…",
		"AI 翻译当前字幕":                                                          "Translate this track with AI",
		"字幕翻译失败：%s":                                                          "Couldn't translate subtitles: %s",
		"这条字幕已经是目标语言":                                                        "This track is already in the target language",
		"部分字幕没有翻译成功，未翻译的显示原文":                                                "Some lines couldn't be translated and show the original",
		"字幕已翻译":                                                              "Subtitles translated",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
