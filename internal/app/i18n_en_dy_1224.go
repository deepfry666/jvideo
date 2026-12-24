package app

// English for what signing in, verification and sharing say (#269, #271, #272).
func init() {
	for zh, en := range map[string]string{
		"抖音拦下了这次请求（blocked），可能是代理、VPN 或刷得太快触发了风控，请换个网络或过一会儿再试": "Douyin blocked this request, perhaps because of a proxy, a VPN or browsing too fast. Try another network, or again later",
		"评论未发送，请稍后重试":        "Comment not sent. Please try again later.",
		"无法确认抖音网页登录状态，请稍后重试": "Couldn't confirm your Douyin sign-in. Please try again later.",
		"需要完成身份验证，验证后请再点%s":  "Verify your identity, then click %s again",
		"需要完成验证，验证后请再点%s":    "Verification needed. When done, click %s again",
		"验证已完成，请再点%s":        "Verification done. Click %s again",
		"私信还不能发":             "Direct messages are not available yet",
		"私信里没找到和 %s 的会话":     "No chat with %s found in direct messages",
		"发链接":                "Send the link",
		"改发链接":               "Send the link",
		"已把链接私信发给%s":         "Sent the link to %s",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
