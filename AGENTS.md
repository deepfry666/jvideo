# Jvideo

独立原生桌面视频客户端（内置抖音 / 红果短剧 / 哔哩哔哩 / 网易云音乐 / 番茄小说 / 微信读书六模式），仓库 `deepfry666/jvideo`。

## 打包与磁盘占用规则

- 正式/跨平台打包一律走 `./scripts/build-release.sh`（macOS）或 `./scripts/build-windows.ps1`（Windows），不要手工在 `build.noindex/release-*` 里建 `src/` 快照。
- 发布正式版用 `./scripts/release.sh vX.Y.Z`：macOS 安装包在本机构建，其余由 GitHub Actions 完成。不要注册自托管 runner，不要把签名密钥拿到本机。
- 本仓库使用独立的应用内更新机制（`mygo.json` 不含 `updates` 字段）。
- `build.noindex/release-*` 默认只保留最新 **1** 份（可通过 `KEEP_RELEASES` / `--keep` / `-KeepReleases` 调整），构建失败自动清理半成品目录。
- 如需清理构建缓存释放磁盘空间，运行 `./scripts/build-release.sh --prune-only --keep 0`。
- Windows 播放直接使用系统原生 Media Foundation（`mygo/ui/video` + 内存回环代理），无需打包或缓存任何 FFmpeg 可执行文件与 DLL。
- 测试和一次性验证脚本使用 `t.TempDir()` 或 `$TMPDIR` 并在结束时清理。

## 开发与 PR 规范

- 新增或修改功能并在本地测试通过后，默认主动提交改动、推送分支并创建 PR（无需等待用户额外催促）。

## 上游同步

- 上游 `margbug01/MyDouyin` 只是情报源，没有共同 git 历史；同步流程、依赖 fork 与发版步骤见 `docs/MAINTAINING.md`。
- `mygo` / `openhongguo` 通过 `go.mod` 的 `replace` 指向 `deepfry666/*` 的 `jvideo` 分支，更新一律用 `./scripts/sync-dep.sh`，不要改回 margbug01 的仓库。
- 移植上游修复时保持 `internal/{sign,dy,hg,bili,media,fq}` 的文件与函数结构接近上游（`internal/fq` 与 `internal/app/fq_*.go` 逐字同步，Jvideo 接入代码只放 `internal/app/fq_jvideo*.go`），PR 描述列出移植的上游短 SHA，并用 `Closes #N` 关联对应 Issue。
- 查上游更新用 `python3 scripts/upstream_radar.py`；筛出要做的，每项建一个 Issue（关系紧密的合并，只用 `bug` / `enhancement` 标签），逐个处理。不建常驻汇总 Issue，也不加定时任务。
