package app

func init() {
	for zh, en := range map[string]string{
		"播放画面时间显示": "Clock on the video",
		"在播放画面上角显示当前时间（时:分），不挡画面点击；全屏时看时间无需退出全屏": "Shows the time (hours:minutes) in a top corner of the video without taking its clicks, so you can see it without leaving full screen",
		"播放画面时间显示选择": "Clock on the video",
		"仅全屏显示":      "In full screen only",
		"始终显示":       "Always",
		"时间显示位置":     "Clock position",
		"时间显示位置选择":   "Clock position",
		"右上角":        "Top right",
		"左上角":        "Top left",
		"固定时间位置":     "Pin clock in corner",
		"控制栏显示时保持在顶角，关闭后自动下移避开按钮": "Keep the clock in the corner when controls appear. Turn off to move it below the buttons.",
		"固定时间位置开关":   "Pin clock in corner toggle",
		"自定义":        "Custom",
		"抖音播放画面滚轮":   "Wheel over Douyin's picture",
		"抖音播放画面滚轮选择": "Wheel over Douyin's picture choice",
		"左右分控以画面中线为界；按住 Alt 滚动临时改为另一种操作，评论区照常滚动": "Split choices divide at the picture's middle. Hold Alt for the other action; comments scroll as usual",
		"切换视频":           "Change video",
		"调节音量":           "Volume",
		"左切视频 / 右调音量":    "Left: video, right: volume",
		"左调音量 / 右切视频":    "Left: volume, right: video",
		"B 站播放画面滚轮调音量":   "Wheel over Bilibili's picture sets volume",
		"B 站播放画面滚轮调音量开关": "Bilibili picture wheel volume toggle",
		"关闭后，在 B 站画面上滚动可查看简介或评论，喇叭上的滚轮仍能调音量": "Off, it scrolls the description or comments. The wheel over the speaker still sets the volume",
		"播放画面右键单击": "Right click on the picture",
		"播放画面中键单击": "Middle click on the picture",
		"右键单击动作选择": "Right click action",
		"中键单击动作选择": "Middle click action",
		"选择全屏后，画面上的右键菜单不再弹出；B 站另设了右键动作时以 B 站设置为准": "With a full-screen action the picture's menu no longer opens. Bilibili's own right-click setting comes first",
		"在播放画面上按一下滚轮键":       "Press the wheel over the picture",
		"无":                  "None",
		"切换全屏":               "Full screen",
		"切换网页全屏":             "Fill window",
		"允许 Ctrl + 鼠标滚轮缩放界面": "Zoom the interface with Ctrl + wheel",
		"Ctrl + 鼠标滚轮缩放界面开关":  "Ctrl + wheel zoom toggle",
		"按住 Ctrl（macOS 上 Ctrl 或 ⌘）滚动滚轮放大或缩小界面，右上角短暂显示百分比，Ctrl + 0（macOS ⌘0）恢复 100%；开启后这个组合键不再翻页、切视频、调音量或缩放视频画面": "Hold Ctrl (Ctrl or ⌘ on macOS) and turn the wheel to zoom the interface; the percentage shows at the top right, and Ctrl + 0 (⌘0) resets it. The combination then no longer scrolls, changes videos or volume, or zooms the picture",
		"滚轮缩放步进":         "Wheel zoom step",
		"滚轮缩放步进选择":       "Wheel zoom step choice",
		"滚轮每转一格放大或缩小的幅度": "How much each notch zooms",
		"滚轮缩放范围":         "Wheel zoom range",
		"滚轮最多缩小和放大到的比例":  "How far the wheel zooms out and in",
		"滚轮最小缩放":         "Smallest wheel zoom",
		"滚轮最大缩放":         "Largest wheel zoom",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
