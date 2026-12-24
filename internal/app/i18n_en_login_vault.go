package app

func init() {
	for zh, en := range map[string]string{
		"Jvideo-登录信息-%s.jvideo-logins": "Jvideo-sign-ins-%s.jvideo-logins",
		"登录信息":                         "Sign-ins",
		"换电脑时把各平台的登录带过去。必须设置密码，文件会加密；普通设置备份和 WebDAV 同步都不含登录信息": "Take each platform's sign-in to another computer. A password is required and the file is encrypted; settings backups and WebDAV sync never include sign-ins",
		"加密导出":                 "Export encrypted",
		"加密导出登录信息":             "Export encrypted sign-ins",
		"导出登录信息":               "Export sign-ins",
		"导入登录信息":               "Import sign-ins",
		"Jvideo 登录信息":          "Jvideo sign-ins",
		"选择登录信息文件":             "Choose a sign-in file",
		"密码至少需要 %d 位":          "The password needs at least %d characters",
		"请至少选择一个平台":            "Choose at least one platform",
		"两次输入的密码不一致":           "The two passwords do not match",
		"这不是 Jvideo 导出的登录信息文件": "This isn't a sign-in file exported by Jvideo",
		"这个文件来自更新版本的 Jvideo，请先更新再导入": "This file is from a newer Jvideo; please update first",
		"登录信息文件已损坏":                  "The sign-in file is damaged",
		"密码不对，或文件已损坏":                "Wrong password, or the file is damaged",
		"文件里没有可用的登录信息":               "The file holds no usable sign-ins",
		"已加密导出 %d 个平台的登录信息":          "Exported encrypted sign-ins for %d platforms",
		"登录信息已导入，重新打开 Jvideo 后生效":    "Sign-ins imported; reopen Jvideo for them to take effect",
		"登录信息已导入":                    "Sign-ins imported",
		"抖音登录没有导入：%s":                "Douyin's sign-in wasn't imported: %s",
		"找不到设置文件夹":                   "Settings folder not found",
		"关闭登录信息窗口":                   "Close sign-ins window",
		"还没有登录任何平台":                  "No platform is signed in yet",
		"导出的文件能直接登录你的账号，请用不易猜到的密码，不要发给别人。密码忘了无法找回。抖音只导出当前使用的账号。": "The exported file can sign in to your accounts. Use a password that's hard to guess and never share the file. A forgotten password can't be recovered. For Douyin, only the account in use is exported.",
		"只导入你自己导出的文件。所选平台在这台电脑上的登录会被替换。":                         "Import only files you exported yourself. The chosen platforms' sign-ins on this computer will be replaced.",
		"选择要导出的平台":         "Platforms to export",
		"选择要导入的平台":         "Platforms to import",
		"加密密码":             "Password",
		"至少 8 位字符，忘记后无法找回": "At least 8 characters; can't be recovered",
		"确认密码":             "Confirm password",
		"再次输入密码确认":         "Enter the password again",
		"加密中…":             "Encrypting…",
		"导出加密文件":           "Export file",
		"重新选择":             "Choose another",
		"解密密码":             "Password",
		"输入导出时设置的密码":       "The password set when exporting",
		"请输入解密密码":          "Enter the password",
		"解密中…":             "Decrypting…",
		"解密查看":             "Unlock",
		"导出于 %s（%s）":       "Exported %s (%s)",
		"导入所选平台":           "Import selected",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
