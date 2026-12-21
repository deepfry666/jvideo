module douyin

go 1.27.5

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/beilunyang/openhongguo v0.4.1
	github.com/coder/websocket v1.8.16
	github.com/darui3018823/opus v1.9.1
	github.com/ebitengine/purego v0.11.3
	github.com/egoist/mygo v0.11.1
	github.com/gen2brain/h265 v0.2.7
	github.com/klauspost/compress v1.20.5
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
)

require (
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/hajimehoshi/go-mp3 v0.3.4 // indirect
	github.com/ulikunitz/xz v0.5.15 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	golang.org/x/crypto v0.61.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

// Jvideo 自己维护的两个 fork（见 docs/MAINTAINING.md「依赖 fork」）：
//   - deepfry666/openhongguo 的 jvideo 分支 = beilunyang/openhongguo v0.4.1
//     + 红果协议补丁（x-medusa、剧集封面、搜索过滤），同步自 margbug01/openhongguo@mydouyin。
//   - deepfry666/mygo 的 jvideo 分支 = egoist/mygo v0.11.1 + 2 个补丁，同步自 margbug01/mygo。
// 更新方式：scripts/sync-dep.sh <openhongguo|mygo>。
replace github.com/beilunyang/openhongguo => github.com/deepfry666/openhongguo v0.4.2-0.20261203031615-37a904767800

replace github.com/egoist/mygo => github.com/deepfry666/mygo v0.11.2-0.20261215104506-1c354b0262ef
