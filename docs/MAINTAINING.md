# Jvideo 维护手册

Jvideo 由本仓库独立维护。它在 2026-12-03 从 [margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
（上游提交 `fe89f6b`，约 0.2.67）整包拷出，两边**没有共同的 git 历史**。上游仍然非常活跃，
抖音、红果、B 站的接口变化通常会先在上游修好，所以上游是我们的**情报源**：看它改了什么，按需移植过来。

## 代码地图

| 目录 | 内容 | 和上游的关系 |
| --- | --- | --- |
| `internal/sign` | 抖音 `a_bogus` 签名 | 与上游保持一致，最值得跟 |
| `internal/dy` / `internal/hg` / `internal/bili` | 抖音 / 红果 / B 站接口客户端 | 尽量保持上游的文件和函数结构，方便移植 |
| `internal/opendy`、`internal/dy/appfeed.go` | 抖音手机 App 的推荐流（App 推荐）：设备注册、签名、解码 | 从上游 `opendy/` 裁剪而来，只留推荐流；移植时把导入路径 `github.com/margbug01/opendy` 换成 `douyin/internal/opendy` |
| `internal/media` | 播放引擎（DASH/HLS 混流、解密、本地代理） | 只跟和这三个平台有关的修复，YouTube 相关的跳过 |
| `internal/netease` | 网易云音乐 | Jvideo 独有，上游没有 |
| `internal/fq`、`internal/fq/tts`、`internal/sign/fq` | 番茄小说（书城、搜索、阅读、字体解混淆、云书架、评论、听书）与它的 App 签名 | 2026-12-11 从上游 `05a5eb6` 整包移植，**保持与上游逐字一致**，方便继续套补丁 |
| `internal/app/fq_*.go` | 番茄小说界面 | 同样逐字取自上游；Jvideo 的接入代码集中在 `fq_jvideo.go`（模式、设置读写、账号行等），改动尽量只落在这里 |
| `internal/weread` | 微信读书网页接口（登录、书架、搜索、正文、进度、书评） | 依据上游早期的原生实现和现在的 `internal/plugin/builtin/weread` 插件改写；上游修协议时对照插件的 `api.ts` / `chapter.ts` / `crypto.ts` 手工移植 |
| `internal/app/wr_*.go` | 微信读书界面 | Jvideo 独有。`wr_reader.go` 把书作为外部书源接进番茄阅读器，其中 `plugin*` 名称是 `fq_*.go` 里上游代码要调用的，不要改名 |
| `internal/app` | 界面与交互 | 已与上游大幅分化，只挑修复移植 |
| `internal/hant` | 简体转繁体，界面和阅读器共用 | 与上游保持一致；词典由 `gen.go` 从 OpenCC 生成 |
| `internal/installer`、`cmd/jvideo-setup` | Windows 安装器 | Jvideo 独有 |

## 上游雷达

想看上游有什么更新时，在本机手动运行：

```sh
python3 scripts/upstream_radar.py          # 列出上次处理之后的变化，可反复运行
python3 scripts/upstream_radar.py --done   # 要做的都建好 Issue 后，记下进度
```

结果只打印在终端，没有定时任务。看完后：

1. 筛掉 Jvideo 用不上的，剩下的先查有没有重复，再**每项建一个 Issue**，只用 `bug` 或 `enhancement` 标签；关系紧密的几个提交合成一个。
2. Issue 标题写用户能看懂的功能或问题，正文附上游提交链接和需要先确定的事。
3. 建完后运行 `--done`，再逐个处理；PR 描述写 `Closes #N`，合并后自动关闭。

不建常驻的汇总 Issue。

| 分组 | 含义 | 建议 |
| --- | --- | --- |
| 🚨 P0 | 碰到签名或 `go.mod`，或提交信息里有签名 / 风控 / 拒播 / 失效 / 412 等字样；红果依赖升级 | 看到后优先处理 |
| 📦 依赖与热配置 | 上游升级了 `mygo`，或红果热配置发布新 revision | 跑 `scripts/sync-dep.sh`，或检查默认值 |
| 🔧 P1 | 与 Jvideo 相关的 bug 修复 | 批量同步 |
| ✨ P2 | 新功能、性能优化 | 按需挑选 |
| 👀 Issue 预警 | 上游有人报"播放失败 / 登录不了"等 | 平台可能改了接口，等上游修复提交出来 |

会被自动过滤掉的：YouTube、TikTok、TV、Android、companion 等 Jvideo 没有的模块，纯文档、测试和发版提交。

进度保存在本机 `~/.config/jvideo/upstream-radar.json`。想重新从某个提交开始看，改里面的 `mydouyin_sha`；
文件不存在时从脚本里的 `BASELINE` 开始。

## 移植一条上游修复

```sh
# 1. 取上游这个提交的补丁
gh api repos/margbug01/MyDouyin/commits/<sha> -H 'Accept: application/vnd.github.diff' > "$TMPDIR/up.diff"

# 2. 平台层目录基本同构，先试三方合并直接套用（只取需要的目录）
git apply -3 --include='internal/hg/*' --include='internal/sign/*' "$TMPDIR/up.diff"

# 3. 套不上的部分对照补丁手工改；internal/app 基本都要手工改
go vet ./... && go test ./internal/...
```

一个 PR 可以带多条修复。PR 描述里列出移植了哪些上游提交（带短 SHA），跳过的写明原因，并用 `Closes #N` 关联对应 Issue。

## 依赖 fork

`go.mod` 里两条 `replace` 指向 Jvideo 自己的 fork，**不依赖 margbug01 的任何仓库**：

| 依赖 | Jvideo fork（`jvideo` 分支） | 原作者 | 上游补丁来源 |
| --- | --- | --- | --- |
| `github.com/egoist/mygo` | [deepfry666/mygo](https://github.com/deepfry666/mygo) | egoist/mygo（MIT） | margbug01/mygo |
| `github.com/beilunyang/openhongguo` | [deepfry666/openhongguo](https://github.com/deepfry666/openhongguo) | beilunyang/openhongguo（Apache-2.0） | margbug01/openhongguo `mydouyin` 分支 |

fork 和原作者、margbug01 的仓库在同一个 GitHub fork 网络里，提交可以直接互通：

```sh
./scripts/sync-dep.sh openhongguo            # 跟到上游 MyDouyin go.mod 里正在用的版本
./scripts/sync-dep.sh mygo <commit-sha>      # 跟到任意提交（例如原作者 egoist/mygo 的 main）
./scripts/sync-dep.sh mygo --dry-run         # 只看会发生什么
```

脚本只调 GitHub API，不 clone：能快进就快进 fork 的 `jvideo` 分支，分叉了就生成合并提交，冲突时会打印手工步骤。
完成后改好 `go.mod` / `go.sum` 并编译，跑完测试再提交。

## 红果播放热配置

`internal/hg/playback_config.go` 每 6 小时从上游作者的服务器读取一份 Ed25519 签名的播放配置
（`https://mydouyin.pages.dev/mydouyin/hg-playback.json`，控制红果播放走哪些接口路由、版本号和设备标志），
验签失败或拿不到时用代码里的内置默认值。这是目前唯一还在运行时访问上游设施的地方。

**决定（2026-12-04）：继续使用上游这份配置，不自托管。** 上游修红果播放路由时，Jvideo 用户无需发版就能自动受益；
就算上游停掉这个地址，客户端也会回退到内置默认值，不会坏。运行雷达脚本时会提示它是否发布了新 revision，
届时把内置默认值同步成新值，这样即使远程配置失效，新装的用户也能用上最新路由。

## 发版

1. 同步三处版本号：`mygo.json`、`CHANGELOG.md`（新增 `## [X.Y.Z]`）、`README.md` 下载链接。`release.yml` 会校验三处一致。
2. 合并到 `main`，打 tag `vX.Y.Z` 并推送。推送标签本身不会触发发布。
3. 在 Mac 上运行 `./scripts/release.sh vX.Y.Z`：
   - 从 GitHub 上的标签取干净的源码，在本机跑测试、构建 macOS 双架构 DMG，并检查版本、架构、签名、对应的提交，以及安装包里没有本机路径；
   - DMG 上传到只有仓库成员可见的草稿 Release，再带着 SHA-256 启动 `release.yml`；
   - GitHub Actions 构建 Windows 安装包，核对 DMG 的 SHA-256，签名并发布 GitHub Release，再通过 SSH 推到国内镜像
     `download.imfourj.cn`，应用内更新随即可见。

   先加 `--build-only` 可以只在本机构建和检查。手边没有 Mac 时用 `--github-macos`，改由 GitHub 的 macOS 机器构建（可能要排很久的队）。
   签名私钥和服务器密钥只放在 GitHub Secrets。**不要给本仓库注册自托管 runner**：仓库是公开的，外部 PR 可能借此在你的电脑上运行代码。
4. 官网自动更新：发版完成、`website/` 或 `CHANGELOG.md` 合并到 `main`、以及每天定时，`pages.yml` 都会同时发布
   GitHub Pages 和国内官网 `jvideo.imfourj.cn`，并核对线上版本号。`./scripts/deploy-website.sh` 只作手动兜底。
   更新记录里的新字由 `website/extra_font.py` 在构建时自动补进字体，本机手动发布需先装 `fonttools` 和 `brotli`。

国内镜像依赖仓库 Secrets `JVIDEO_MIRROR_HOST`、`JVIDEO_MIRROR_SSH_KEY`、`JVIDEO_MIRROR_SSH_KNOWN_HOSTS`，
以及服务器上的受限部署闸门 `/usr/local/libexec/jvideo-download-gate`（提供 `publish-stable` 推安装包、`publish-site` 推官网静态文件；
**不在本仓库**，换服务器时需要另外备份和迁移；注意 `publish-stable` 需放行 `SHA256SUMS.txt.sig`）。

### 应用内更新 Ed25519 签名

为了防止镜像站或传输链路被攻破后下发篡改安装包，应用内更新会对 `SHA256SUMS.txt` 的原始字节做 Ed25519 验签：

- **生成密钥对**：运行 `go run ./cmd/sign-update -genkey`，会输出：
  - `UPDATE_SIGNING_KEY`：32 字节 Ed25519 私钥 seed 的标准 Base64（`cmd/sign-update` 同时兼容 64 字节完整私钥的 Base64）。将其配置到仓库 Actions Secret `UPDATE_SIGNING_KEY`，**切勿提交进仓库**。
  - `PUBLIC_KEY`：32 字节 Ed25519 公钥的标准 Base64。将其写入 `internal/app/update_release.go` 的 `defaultUpdatePublicKey` 常量。
- **签名产物**：`release.yml` 在生成 `SHA256SUMS.txt` 后调用 `go run ./cmd/sign-update -in artifacts/SHA256SUMS.txt -out artifacts/SHA256SUMS.txt.sig`，产出 64 字节 Ed25519 签名的标准 Base64（末尾带换行），随安装包一并上传到 GitHub Release 并同步到国内镜像 `latest.json` 与 `payload.tar.gz`。
- **发版回验**：签名后 `release.yml` 会用 `defaultUpdatePublicKey` 回验签名；公钥仍为占位值或与 Secret 不配对时直接中止发版。
- **客户端验签**：`releaseUpdater` 在下载安装包前必须同时获取 `SHA256SUMS.txt` 与 `SHA256SUMS.txt.sig`，用内置公钥校验 `SHA256SUMS.txt` 原始字节，签名缺失或验签失败时拒绝安装。

## 许可证

Jvideo 以 Apache-2.0 发布。`LICENSE` 里的 `Copyright 2026 margbug01`、`internal/sign` 注明的
Evil0ctal/Douyin_TikTok_Download_API 出处、两个依赖 fork 里原作者的 LICENSE、`NOTICE` 里 OpenCC 词典（`internal/hant`）的说明都**必须保留**；可以追加自己的版权行。

## 定期事项

- **平台接口坏了**：先运行雷达脚本看上游有没有修 → 移植 → 发 `0.x.y` 补丁版。
- **每月**：运行雷达脚本，清一遍 P1/P2；跟一次 `egoist/mygo` 的新版本（可选）。
- **每年**：续阿里云 VPS 与 `imfourj.cn` 域名，确认 Let's Encrypt 自动续期正常。
- 仓库连续 60 天没有提交时，GitHub 会自动停用定时 workflow（官网每日刷新），需要到 Actions 页面重新启用。
