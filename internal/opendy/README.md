# opendy

抖音 App（aid=1128）的客户端，供「App 推荐」使用，也在网页接口要求验证时匿名读取评论和回复（`sdk/comments.go`）。

取自 [margbug01/MyDouyin](https://github.com/margbug01/MyDouyin) 的 `opendy/`（`2f2da5e`、`49cec6e`，Apache-2.0，
版权归原作者），只保留设备注册、签名、推荐流和评论读取；搜索、详情、播放上报、远程签名服务和命令行工具都没有带进来。

移植上游修复时，把导入路径 `github.com/margbug01/opendy` 换成 `douyin/internal/opendy`。
