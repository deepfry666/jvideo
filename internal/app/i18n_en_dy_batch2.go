package app

func init() {
	for zh, en := range map[string]string{
		"查找聊天内容": "Find in chat", "聊天关键词": "Chat search", "消息、昵称或分享标题": "Message, name or share title", "关闭聊天查找": "Close chat search",
		"没有更早的消息了": "No earlier messages", "仅查找已加载消息": "Loaded messages only", "加载更早消息": "Load earlier messages",
		"搜索当前列表": "Search this list", "搜索标题、作者或简介": "Title, author or description", "已加载 %d 条": "%d loaded", "匹配 %d 条 · 已加载 %d 条": "%d found · %d loaded", "已加载的内容中没有匹配结果": "Nothing found in what has loaded",
		"猜你想搜":       "You may want to search",
		"换一换猜你想搜":    "More suggestions",
		"隐藏抖音猜你想搜":   "Hide Douyin's search suggestions",
		"隐藏抖音猜你想搜开关": "Hide Douyin's search suggestions toggle",
		"搜索框下不再显示抖音推荐的搜索词，也不再请求；与「隐藏抖音热搜」互不影响": "The search box no longer shows or asks for the terms Douyin suggests. Separate from hiding trending searches",
		"没能进入直播间，请稍后重试":         "Couldn't open the live room. Try again later",
		"主播已下播":                 "The stream has ended",
		"正在直播，点头像进直播间；点作者名字看主页": "Live now: click the avatar for the live room, the name for the profile",
		"观看%s的直播":               "Watch %s live",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
