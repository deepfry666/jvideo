<p align="center">
  <a href="https://jvideo.imfourj.cn/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="docs/banner-dark.webp">
      <img src="docs/banner.webp" width="100%" alt="Jvideo：四个平台，一个窗口">
    </picture>
  </a>
</p>

<p align="center">
  <a href="https://jvideo.imfourj.cn/"><b>官网</b></a> ·
  <a href="https://download.imfourj.cn/jvideo/releases/v0.3.1/jvideo-setup-0.3.1-amd64.exe"><b>下载 Windows 版</b></a> ·
  <a href="https://download.imfourj.cn/jvideo/releases/v0.3.1/jvideo-0.3.1-arm64.dmg"><b>下载 macOS 版</b></a> ·
  <a href="CHANGELOG.md">更新说明</a> ·
  <a href="https://github.com/deepfry666/jvideo/issues">反馈问题</a>
</p>

<p align="center">
  <a href="https://github.com/deepfry666/jvideo/releases/latest"><img src="https://img.shields.io/github/v/release/deepfry666/jvideo?style=flat-square&label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=cf3325" alt="最新正式版"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/deepfry666/jvideo?style=flat-square&label=%E5%BC%80%E6%BA%90%E5%8D%8F%E8%AE%AE&color=191613" alt="Apache-2.0"></a>
  <img src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-191613?style=flat-square" alt="Windows x64">
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon%20%26%20Intel-191613?style=flat-square" alt="macOS">
</p>

# Jvideo

把抖音、红果短剧、哔哩哔哩和网易云音乐装进一个原生桌面客户端。使用 Go + [MyGo](https://github.com/egoist/mygo) 构建，没有 Electron，没有安卓模拟器，由系统硬件解码。

<table>
  <tr>
    <td width="50%"><img src="website/assets/douyin.webp" alt="抖音精选页"><br><b>抖音</b></td>
    <td width="50%"><img src="website/assets/hongguo.webp" alt="红果发现页"><br><b>红果短剧</b></td>
  </tr>
  <tr>
    <td><img src="website/assets/bilibili.webp" alt="B 站番剧页"><br><b>哔哩哔哩</b></td>
    <td><img src="website/assets/netease.webp" alt="网易云双语歌词"><br><b>网易云音乐</b></td>
  </tr>
</table>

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

<p align="center"><sub>0.2.1 真实界面，未登录状态。截图中的内容归各自权利人所有。</sub></p>

## 下载安装

两个渠道的安装包完全一致，国内网络推荐使用**国内直连镜像**（无需代理）：

| 平台 | 国内直连镜像（不用代理） | GitHub Release |
| --- | --- | --- |
| **Windows (x64 安装包)** | [jvideo-setup-0.3.1-amd64.exe](https://download.imfourj.cn/jvideo/releases/v0.3.1/jvideo-setup-0.3.1-amd64.exe) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.3.1/jvideo-setup-0.3.1-amd64.exe) |
| **macOS (Apple Silicon / M 系列)** | [jvideo-0.3.1-arm64.dmg](https://download.imfourj.cn/jvideo/releases/v0.3.1/jvideo-0.3.1-arm64.dmg) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.3.1/jvideo-0.3.1-arm64.dmg) |
| **macOS (Intel)** | [jvideo-0.3.1-amd64.dmg](https://download.imfourj.cn/jvideo/releases/v0.3.1/jvideo-0.3.1-amd64.dmg) | [GitHub 下载](https://github.com/deepfry666/jvideo/releases/download/v0.3.1/jvideo-0.3.1-amd64.dmg) |
| **校验文件 / 版本清单** | [SHA256SUMS.txt](https://download.imfourj.cn/jvideo/releases/v0.3.1/SHA256SUMS.txt) · [latest.json](https://download.imfourj.cn/jvideo/latest.json) | [全部版本](https://github.com/deepfry666/jvideo/releases/latest) |

- **macOS 首次打开提示「无法验证开发者」或「已损坏」**：安装包目前为 ad-hoc 签名，打开 DMG 拖入「应用程序」后，如遇系统拦截可在终端执行 `xattr -dr com.apple.quarantine /Applications/Jvideo.app` 或在「系统设置 → 隐私与安全性」中点击「仍要打开」。
- **Windows SmartScreen 提示**：安装包暂无商业代码签名，若提示「Windows 已保护你的电脑」，点击「更多信息 → 仍要运行」即可。
- **从 0.2.0 升级**：退出 Jvideo 后运行新版安装器，保留原安装目录即可覆盖安装。从 0.2.1 起可在「设置 → 更新」检查后续版本。
- **SHA-256 校验**：
  - macOS：`shasum -a 256 jvideo-0.3.1-arm64.dmg`
  - Windows PowerShell：`Get-FileHash .\jvideo-setup-0.3.1-amd64.exe -Algorithm SHA256`

## 内置模式

点击左上角品牌切换按钮切换模式，**启动时自动恢复上次退出前的模式**（首次启动默认进入抖音）：

| 模式 | 能力概览 |
| --- | --- |
| **抖音** (`Jvideo · 抖音`) | 推荐/精选/关注/朋友/直播/短剧（支持配置启动默认页）、原生硬解、弹幕、评论与带图回复、私信通知 |
| **红果短剧** (`Jvideo · 红果`) | 免登录看免费短剧与漫剧、发现/榜单/分类/上新、流式 CENC 解密、弹幕评论与本地追剧续播 |
| **哔哩哔哩** (`Jvideo · B站`) | 首页/动态/热门/排行榜/番剧/直播、DASH→HLS 硬解、分段弹幕、AI 字幕、扫码登录 |
| **网易云音乐** (`Jvideo · 网易云`) | 发现/歌单广场/排行榜/我的歌单、单曲与歌单搜索、实时双语滚动歌词、队列与音质切换、扫码登录 |

## 主要特性

- **按需安装与运行组件补齐**：Windows 安装器支持按需勾选要启用的平台，未启用模块启动时跳过初始化，并自动检测补齐缺失的 WebView2 与 HEVC 组件。
- **跨平台搜索与统一历史**：一次搜索同时检索各平台结果并分组展示，观看历史统一记录。
- **原生界面与系统硬解**：使用 Go + MyGo 原生绘制，Windows 调用 Media Foundation、macOS 调用 AVFoundation 硬件解码，无需 Electron 或 FFmpeg。
- **独立配置与启动记忆**：自动记住上次退出/切换时的模式（首次启动默认进入抖音），配置文件与缓存位于 `%APPDATA%\Jvideo`（Windows）或 `~/Library/Application Support/Jvideo`（macOS）。
- **全局老板键与托盘驻留**：可在「设置 → 播放 / 快捷键」中按需自定义全局老板键，按下立即暂停播放并隐藏到系统托盘，再按恢复窗口；支持自定义关窗行为。
- **应用内更新**：在「设置 → 更新」检查新版本与历史更新说明，Windows 校验安装包后可在应用内直接升级，macOS 一键直达发布页下载。

## 开发与构建

环境要求：**Go 1.27.3+**

```sh
# 开发运行
go run .

# 运行内部包单元测试
go test ./internal/...
```

### 官网

主站是 [jvideo.imfourj.cn](https://jvideo.imfourj.cn/)，源码在 `website/`，用 `./scripts/deploy-website.sh` 发布。合并到 `main` 时，GitHub Actions 会同步一份到 [GitHub Pages](https://deepfry666.github.io/jvideo)。版本号、下载地址、体积和 SHA-256 取自国内镜像，不用手工改。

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

本项目是个人开源项目，以 [Apache License 2.0](LICENSE) 发布，与抖音、红果短剧、哔哩哔哩、网易云音乐没有隶属关系。
