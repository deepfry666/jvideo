<p align="center">
  <a href="https://jvideo.imfourj.cn/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="docs/banner-multi-dark.webp">
      <img src="docs/banner-multi.webp" width="100%" alt="Jvideo：多个平台，一个窗口">
    </picture>
  </a>
</p>

<p align="center">
  <a href="https://jvideo.imfourj.cn/"><b>官网</b></a> ·
  <a href="https://download.imfourj.cn/jvideo/releases/v0.18.0/jvideo-setup-0.18.0-amd64.exe"><b>下载 Windows 版</b></a> ·
  <a href="https://download.imfourj.cn/jvideo/releases/v0.18.0/jvideo-0.18.0-arm64.dmg"><b>下载 macOS 版</b></a> ·
  <a href="CHANGELOG.md">更新说明</a> ·
  <a href="https://github.com/deepfry666/jvideo/issues">反馈问题</a>
</p>

<p align="center">
  <a href="https://github.com/deepfry666/jvideo/releases/latest"><img src="https://img.shields.io/github/v/release/deepfry666/jvideo?style=flat-square&label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=cf3325" alt="最新正式版"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/deepfry666/jvideo?style=flat-square&label=%E5%BC%80%E6%BA%90%E5%8D%8F%E8%AE%AE&color=191613" alt="Apache-2.0"></a>
  <img src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-191613?style=flat-square" alt="Windows x64">
  <img src="https://img.shields.io/badge/macOS%2013%2B-Apple%20Silicon%20%26%20Intel-191613?style=flat-square" alt="macOS 13+">
</p>

# Jvideo

把抖音、红果短剧、哔哩哔哩、网易云音乐、番茄小说和微信读书装进一个原生桌面客户端。使用 Go + [MyGo](https://github.com/egoist/mygo) 构建，没有 Electron，没有安卓模拟器，由系统硬件解码。

<table>
  <tr>
    <td width="50%"><img src="website/assets/douyin.webp" alt="抖音精选页"><br><b>抖音</b></td>
    <td width="50%"><img src="website/assets/hongguo.webp" alt="红果发现页"><br><b>红果短剧</b></td>
  </tr>
  <tr>
    <td><img src="website/assets/bilibili.webp" alt="B 站番剧页"><br><b>哔哩哔哩</b></td>
    <td><img src="website/assets/netease.webp" alt="网易云双语歌词"><br><b>网易云音乐</b></td>
  </tr>
  <tr>
    <td><img src="website/assets/fanqie.webp" alt="番茄小说书城页"><br><b>番茄小说</b></td>
    <td><img src="website/assets/weread.webp" alt="微信读书首页：猜你喜欢与榜单"><br><b>微信读书</b></td>
  </tr>
</table>

<p align="center">
  <img src="website/assets/fanqie-reader.webp" alt="双页阅读与段评"><br>
  <b>双页阅读，段评就在旁边</b>
</p>

<p align="center">
  <img src="website/assets/search.webp" alt="跨平台搜索：红果、B 站、网易云的结果分组显示"><br>
  <b>搜一次，各个平台一起找</b>
</p>

<table>
  <tr>
    <td width="50%"><img src="website/assets/bilibili.webp" alt="B 站番剧页，深色界面"><br><b>深色界面</b></td>
    <td width="50%"><img src="website/assets/bilibili-light.webp" alt="B 站番剧页，浅色界面"><br><b>浅色界面</b></td>
  </tr>
  <tr>
    <td><img src="website/assets/danmaku.webp" alt="弹幕设置：合并重复、屏蔽词、描边、字号、字重"><br><b>弹幕设置</b></td>
    <td><img src="website/assets/keys.webp" alt="快捷键设置"><br><b>快捷键</b></td>
  </tr>
</table>

<p align="center"><sub>真实界面，未登录状态。截图中的内容归各自权利人所有。</sub></p>

## 下载安装

两个渠道的安装包完全一致，国内网络推荐使用**国内直连镜像**（无需代理）：

| 平台 | 国内直连镜像（不用代理） | GitHub Release |
| --- | --- | --- |
| **Windows (x64 安装包)** | [jvideo-setup-0.18.0-amd64.exe](https://download.imfourj.cn/jvideo/releases/v0.18.0/jvideo-setup-0.18.0-amd64.exe) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.18.0/jvideo-setup-0.18.0-amd64.exe) |
| **macOS (Apple Silicon / M 系列)** | [jvideo-0.18.0-arm64.dmg](https://download.imfourj.cn/jvideo/releases/v0.18.0/jvideo-0.18.0-arm64.dmg) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.18.0/jvideo-0.18.0-arm64.dmg) |
| **macOS (Intel)** | [jvideo-0.18.0-amd64.dmg](https://download.imfourj.cn/jvideo/releases/v0.18.0/jvideo-0.18.0-amd64.dmg) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.18.0/jvideo-0.18.0-amd64.dmg) |
| **校验文件 / 版本清单** | [SHA256SUMS.txt](https://download.imfourj.cn/jvideo/releases/v0.18.0/SHA256SUMS.txt) · [latest.json](https://download.imfourj.cn/jvideo/latest.json) | [全部版本](https://github.com/deepfry666/jvideo/releases/latest) |

- **macOS 系统要求与首次打开**：需要 macOS 13 Ventura 及以上（macOS 12 Monterey 及更早版本暂不支持）。安装包目前为 ad-hoc 签名，打开 DMG 拖入「应用程序」后，如遇系统提示「无法验证开发者」或「已损坏」，可在终端执行 `xattr -dr com.apple.quarantine /Applications/Jvideo.app` 或在「系统设置 → 隐私与安全性」中点击「仍要打开」。
- **Windows SmartScreen 提示**：安装包暂无商业代码签名，若提示「Windows 已保护你的电脑」，点击「更多信息 → 仍要运行」即可。
- **升级**：在「设置 → 更新」里直接升级；也可以退出 Jvideo 后运行新版安装器，保留原安装目录覆盖安装。
- **SHA-256 校验**：
  - macOS：`shasum -a 256 jvideo-0.18.0-arm64.dmg`
  - Windows PowerShell：`Get-FileHash .\jvideo-setup-0.18.0-amd64.exe -Algorithm SHA256`

## 内置模式

点击左上角品牌切换按钮切换模式，**启动时自动恢复上次退出前的模式**（首次启动默认进入抖音）：

| 模式 | 能力概览 |
| --- | --- |
| **抖音** (`Jvideo · 抖音`) | 推荐/精选/关注/朋友/直播/短剧（支持配置启动默认页）、原生硬解、弹幕、评论与带图回复、私信通知 |
| **红果短剧** (`Jvideo · 红果`) | 免登录看免费短剧与漫剧、发现/榜单/分类/上新、流式 CENC 解密、弹幕评论与本地追剧续播 |
| **哔哩哔哩** (`Jvideo · B站`) | 首页/动态/热门/排行榜/番剧/直播、DASH→HLS 硬解、分段弹幕、AI 字幕与视频总结、稍后再看连播、扫码登录 |
| **网易云音乐** (`Jvideo · 网易云`) | 发现/歌单广场/排行榜/我的歌单、单曲与歌单搜索、实时双语滚动歌词、队列与音质切换、扫码登录 |
| **番茄小说** (`Jvideo · 番茄`) | 书城/榜单/搜索、本地书架与续读、目录书签与书内查找、分页/双页阅读、段评章评、官方 AI 听书、系统离线朗读、自定义 TTS 与自动阅读、本地 TXT / EPUB 导入、自定义书源、网页账号登录与云书架同步 |
| **微信读书** (`Jvideo · 微信读书`) | 微信扫码登录、书架与继续阅读、榜单/分类/搜索、书评、阅读进度与微信读书双向同步，正文使用番茄小说的阅读器；未购买的付费章节只显示试读 |

## 主要特性

- **按需安装与运行组件补齐**：Windows 安装器支持按需勾选要启用的平台，未启用模块启动时跳过初始化，并自动检测补齐缺失的 WebView2 与 HEVC 组件。
- **跨平台搜索与统一历史**：一次搜索同时检索各平台结果并分组展示，观看历史统一记录。
- **原生界面与系统硬解**：使用 Go + MyGo 原生绘制，Windows 调用 Media Foundation、macOS 调用 AVFoundation 硬件解码，无需 Electron 或 FFmpeg。
- **独立配置与启动记忆**：自动记住上次退出/切换时的模式（首次启动默认进入抖音），配置文件与缓存位于 `%APPDATA%\Jvideo`（Windows）或 `~/Library/Application Support/Jvideo`（macOS）。开启便携模式并重启后，设置和缓存保存在可执行文件或 `.app` 旁的 `data/` 目录。
- **全局老板键与托盘驻留**：可在「设置 → 播放 / 快捷键」中按需自定义全局老板键，按下立即暂停播放并隐藏到系统托盘，再按恢复窗口；支持自定义关窗行为。
- **同窗分屏与多语言/字体定制**：支持同窗左右/上下分屏同时刷不同平台，内置中/英文界面切换与界面字体自定义。
- **应用内更新**：在「设置 → 更新」检查新版本与历史更新说明，Windows 校验 Ed25519 签名后可在应用内直接升级（支持随时取消下载），macOS 优先直连国内镜像对应架构 DMG。

## 常见问题

### Windows 视频诊断：装好 HEVC 扩展后仍报 `0xc00d36b4`

红果和抖音的诊断步骤一样。完全退出 Jvideo，在 `Jvideo.exe` 所在目录打开 PowerShell，运行：

```powershell
$env:MYDOUYIN_VIDEO_DIAG = '1'
.\Jvideo.exe
```

播放到报错后，再运行下面的命令。确认时间对得上刚才那次失败，把这一行、应用版本和显卡型号发到 [Issue](https://github.com/deepfry666/jvideo/issues)：

```powershell
Select-String -Path "$env:TEMP\mydouyin-video-diag.log" -Pattern 'MF playback failure:' | Select-Object -Last 1 -ExpandProperty Line
```

`size` 是 MP4 视频条目里的宽高。`general_level_idc=186->153 rewrite=true` 表示代理把声明的 Level 从 6.2 降到了 5.1，`rewrite=false` 表示检查过但没改，`unobserved` 表示这条播放路径没有这个观测值。

装了 Windows SDK 的话，还可以看解码器协商的是 `MFVideoFormat_HEVC` 还是 `MFVideoFormat_HEVC_ES`。先打开 Jvideo，不要点播，在另一个 PowerShell 窗口运行下面的命令，复现一次后退出 Jvideo：

```powershell
$mftrace = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\mftrace.exe" | Sort-Object FullName -Descending | Select-Object -First 1
& $mftrace.FullName -a Jvideo.exe -o "$env:TEMP\jvideo-mftrace.txt"
Select-String -Path "$env:TEMP\jvideo-mftrace.txt" -Pattern 'SetInputType|c00d36b4' -Context 1,1
```

在视频解码器的 `SetInputType` 调用里看 `MF_MT_SUBTYPE` 和返回码：HEVC 的 GUID 以 `43564548` 开头，HEVC_ES 以 `53564548` 开头。反馈时只摘录 subtype、返回码和调用顺序，完整跟踪里可能有播放地址。参见[微软 MFTrace 使用说明](https://learn.microsoft.com/windows/win32/medfound/using-mftrace)。

## 开发与构建

环境要求：**Go 1.27.5+**

```sh
# 开发运行
go run .

# 运行内部包单元测试
go test ./internal/...
```

### 官网

主站是 [jvideo.imfourj.cn](https://jvideo.imfourj.cn/)，源码在 `website/`。发版或合并到 `main` 时，GitHub Actions 会同时发布主站和 [GitHub Pages](https://deepfry666.github.io/jvideo)；`./scripts/deploy-website.sh` 只作手动兜底。版本号、下载地址、体积和 SHA-256 取自国内镜像，不用手工改。

### 本地打包

```sh
# 在 macOS 上本地构建 Apple Silicon / Intel DMG 安装镜像
./scripts/build-release.sh --platform darwin/arm64,darwin/amd64
```

```powershell
# 在 Windows (PowerShell 7) 上本地构建安装包
./scripts/build-windows.ps1
```

构建产物输出在 `build.noindex/release-*`（默认保留最新 1 份）。

## 开源许可

本项目是个人开源项目，以 [Apache License 2.0](LICENSE) 发布，与抖音、红果短剧、哔哩哔哩、网易云音乐、番茄小说、微信读书没有隶属关系。

## 致谢

特别感谢 [MyDouyin](https://github.com/margbug01/MyDouyin) 项目及原作者 [@margbug01](https://github.com/margbug01)。Jvideo 基于 MyDouyin 演进而来，其原生客户端架构、播放引擎与多平台适配工作为本项目奠定了重要基础，衷心感谢原作者的开源贡献与持续维护。

Windows 上番茄听书的 Opus 音频格式，由开源库 [darui3018823/opus](https://github.com/darui3018823/opus)（BSD-2-Clause，Copyright (c) 2026, darui3018823）解码。
