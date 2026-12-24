#!/usr/bin/env python3
"""上游雷达：手动查看 margbug01/MyDouyin 有哪些与 Jvideo 相关的新变化
（提交、Issue、依赖版本和红果热配置）。只在终端输出，不写 GitHub。

  python3 scripts/upstream_radar.py          # 列出上次处理之后的变化，可反复运行
  python3 scripts/upstream_radar.py --done   # 要做的都建好 Issue 后记下进度，下次从那里往后看

只用标准库；token 取自 GITHUB_TOKEN 或 gh auth token。进度存在本机
~/.config/jvideo/upstream-radar.json（可用 JVIDEO_RADAR_STATE 改位置）。
"""
from __future__ import annotations

import base64
import datetime as dt
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

API = "https://api.github.com"
UPSTREAM = "margbug01/MyDouyin"
# 没有本机进度时的起点：2026-12-18 核对到的位置，此前要做的都已建 Issue。
BASELINE = {
    "mydouyin_sha": "067a910a6e5c71167bccfda868d22f58416f44d6",
    "issues_since": "2026-12-18T04:44:37Z",
    "hg_config_rev": 2,
}
STATE_FILE = Path(os.environ.get("JVIDEO_RADAR_STATE") or Path.home() / ".config/jvideo/upstream-radar.json")
HG_CONFIG_URL = "https://mydouyin.pages.dev/mydouyin/hg-playback.json"
DEPS = {
    "openhongguo": ("github.com/beilunyang/openhongguo", "P0"),
    "mygo": ("github.com/egoist/mygo", "P1"),
}

SKIP_TYPES = {"docs", "test", "tests", "ci", "style", "chore", "build", "release", "revert"}
EXCLUDED_SCOPES = {
    "yt", "youtube", "tiktok", "tk", "tv", "tvbox", "mytv", "android", "android-tv",
    "companion", "rr", "netproxy", "progress", "bench", "benchmark", "linux", "tools",
}
IGNORED_PREFIXES = (
    "internal/yt/", "internal/tiktok/", "internal/tvbox/", "internal/companion/",
    "internal/rr/", "internal/netproxy/", "internal/core/", "android/", "tv/",
    "docs/", "website/", "testdata/", ".github/", "scripts/", "locales/",
)
IGNORED_FILES = ("CHANGELOG.md", "PROGRESS.md", "PERFORMANCE.md", "README.md", "AGENTS.md", "mygo.json", "go.sum")
CORE_PREFIXES = ("internal/dy/", "internal/hg/", "internal/sign/", "internal/bili/", "internal/media/", "internal/hub/", "internal/fq/")
URGENT = re.compile(
    r"签名|a_?bogus|x-medusa|medusa|风控|拒播|失效|无法播放|播放失败|播不了|放不出|打不开|"
    r"-?412|校验失败|登录失效|验证码|只有声音|不出画|黑屏|白屏",
    re.I,
)
BREAK_ISSUE = re.compile(
    r"播放失败|播不了|无法播放|不能播放|失效|打不开|加载失败|加载不出|刷不出|登录不了|无法登录|登录失败|"
    r"报错|白屏|黑屏|没有画面|不出画|只有声音|卡住|412|风控|验证码|闪退|崩溃",
    re.I,
)
# 标题只讲 Jvideo 没有的平台时跳过（除非同时提到抖音/红果/B 站）
OFFTOPIC_COMMIT = re.compile(r"youtube|sabr|mytv|tiktok|linux|gstreamer|va-api|nvdec|android|电视|客厅", re.I)
OURS_COMMIT = re.compile(r"抖音|红果|b ?站|哔哩|douyin|hongguo|\bhg\b|bili|弹幕|danmaku|番茄|fanqie|\bfq\b", re.I)
OFFTOPIC_ISSUE = re.compile(r"tiktok|youtube|油管|mytv|tvbox|电视|安卓|android|投屏", re.I)
CONVENTIONAL = re.compile(r"^(\w+)(?:\(([^)]*)\))?!?\s*[:：]\s*(.+)$")
SECTIONS = [
    ("P0", "🚨 P0 立即处理（签名 / 协议 / 播放失效 / 红果依赖）"),
    ("DEP", "📦 依赖与热配置"),
    ("P1", "🔧 P1 修复（建议同步）"),
    ("P2", "✨ P2 新功能与优化（按需挑选）"),
    ("WARN", "👀 上游 Issue 预警（平台可能改了接口，上游正在处理）"),
]


class GitHub:
    def __init__(self, token: str):
        self.token = token
        self.calls = 0

    def request(self, method: str, path: str, body=None, raw: bool = False, ok404: bool = False):
        url = path if path.startswith("http") else API + path
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(url, data=data, method=method)
        req.add_header("Authorization", f"Bearer {self.token}")
        req.add_header("Accept", "application/vnd.github.raw" if raw else "application/vnd.github+json")
        req.add_header("X-GitHub-Api-Version", "2022-11-28")
        req.add_header("User-Agent", "upstream-radar")
        if data is not None:
            req.add_header("Content-Type", "application/json")
        for attempt in range(4):
            self.calls += 1
            try:
                with urllib.request.urlopen(req, timeout=30) as resp:
                    payload = resp.read()
                break
            except urllib.error.HTTPError as e:
                if ok404 and e.code in (404, 422):
                    return None
                if e.code >= 500 and attempt < 3:
                    time.sleep(2 ** attempt)
                    continue
                raise SystemExit(f"GitHub API {method} {path} 失败: HTTP {e.code} {e.read()[:300]!r}")
            except (urllib.error.URLError, TimeoutError, ConnectionError) as e:
                if attempt == 3:
                    raise SystemExit(f"GitHub API {method} {path} 网络失败: {e}")
                time.sleep(2 ** attempt)
        if raw:
            return payload.decode()
        return json.loads(payload) if payload else None

    def get(self, path: str, **kw):
        return self.request("GET", path, **kw)


def short(sha: str) -> str:
    return sha[:7]


def parse_subject(subject: str):
    m = CONVENTIONAL.match(subject)
    if not m:
        return "", set(), subject
    scopes = {s.strip().lower() for s in re.split(r"[,/\s]+", m.group(2) or "") if s.strip()}
    return m.group(1).lower(), scopes, m.group(3)


def modules_for(files: list[str], scopes: set[str]) -> list[str]:
    tags = []
    joined = " ".join(files) + " " + " ".join(scopes)
    rules = [
        ("抖音", r"internal/dy/|internal/sign/(?!fq/)|internal/app/dy|\bdouyin\b|\bdy\b|\bsign\b|\balbum\b|\bshare\b|\bsave\b"),
        ("红果", r"internal/hg/|internal/app/hg|\bhongguo\b|\bhg\b"),
        ("B站", r"internal/bili/|internal/app/bili|\bbili\b|\bbilibili\b"),
        ("播放引擎", r"internal/media/|\bmedia\b|\bvideo\b|\bhevc\b"),
        ("弹幕", r"danmaku|\bdanmaku\b"),
        ("网易云", r"netease"),
        ("番茄", r"internal/fq/|internal/sign/fq/|internal/app/fq_|\bfq\b|\bfanqie\b"),
        ("微信读书", r"builtin/weread/|\bweread\b"),
        ("更新/安装", r"\bupdate\b|installer|internal/app/update"),
    ]
    for name, pattern in rules:
        if re.search(pattern, joined, re.I):
            tags.append(name)
    return tags or ["界面"]


def classify_commit(commit: dict, files: list[str]):
    """返回 (section, line_text) 或 None（与 Jvideo 无关）。"""
    message = commit["commit"]["message"]
    subject = message.splitlines()[0].strip()
    if len(commit.get("parents", [])) > 1:
        return None
    if subject.startswith(("release:", "Release", "版本 ")) or re.match(r"^v?\d+\.\d+\.\d+", subject):
        return None
    ctype, scopes, _ = parse_subject(subject)
    if ctype in SKIP_TYPES:
        return None
    if scopes and not (scopes - EXCLUDED_SCOPES):
        return None
    if OFFTOPIC_COMMIT.search(subject) and not OURS_COMMIT.search(subject):
        return None
    relevant_files = [
        f for f in files
        if not f.startswith(IGNORED_PREFIXES) and f not in IGNORED_FILES and not f.endswith("_test.go")
    ]
    if not relevant_files:
        return None
    if any(f.startswith("internal/sign/") for f in relevant_files) or URGENT.search(subject):
        section = "P0"
    elif ctype == "fix" or (not ctype and re.search(r"修复|修正|不再|恢复", subject)):
        section = "P1"
    else:
        section = "P2"
    date = commit["commit"]["author"]["date"][5:10]
    tags = "/".join(modules_for(relevant_files, scopes))
    url = commit["html_url"]
    return section, f"**{tags}** [`{short(commit['sha'])}`]({url}) {date} {subject}"


def read_local_replace(module: str) -> str:
    gomod = Path(__file__).resolve().parent.parent / "go.mod"
    m = re.search(rf"^replace {re.escape(module)} => \S+ (\S+)$", gomod.read_text(), re.M)
    return m.group(1).rsplit("-", 1)[-1] if m else ""


def upstream_replaces(gh: GitHub) -> dict[str, tuple[str, str]]:
    text = gh.get(f"/repos/{UPSTREAM}/contents/go.mod", raw=True)
    out = {}
    for name, (module, _) in DEPS.items():
        m = re.search(rf"^replace {re.escape(module)} => (\S+) (\S+)$", text, re.M)
        if m:
            out[name] = (m.group(1), m.group(2))
    return out


def fetch_hg_config():
    try:
        req = urllib.request.Request(HG_CONFIG_URL, headers={"User-Agent": "upstream-radar"})
        with urllib.request.urlopen(req, timeout=15) as resp:
            signed = json.loads(resp.read(64 << 10))
        return json.loads(base64.b64decode(signed["payload"]))
    except Exception as e:  # 热配置拿不到不影响其他检查，也不制造噪音
        print(f"红果热配置读取失败（忽略）: {e}")
        return None


def load_state() -> dict:
    try:
        return {**BASELINE, **json.loads(STATE_FILE.read_text())}
    except FileNotFoundError:
        return dict(BASELINE)


def save_state(state: dict) -> None:
    STATE_FILE.parent.mkdir(parents=True, exist_ok=True)
    tmp = STATE_FILE.with_suffix(".tmp")
    tmp.write_text(json.dumps(state, ensure_ascii=False, indent=2) + "\n")
    tmp.replace(STATE_FILE)


def mark_done() -> int:
    state = load_state()
    seen = state.pop("seen", None)
    if not seen:
        print("没有待确认的内容，先不带参数运行一次。")
        return 1
    state.update(seen)
    save_state(state)
    print(f"已记下进度，下次从 {short(state['mydouyin_sha'])} 之后开始看。")
    return 0


def main() -> int:
    args = sys.argv[1:]
    if args == ["--done"]:
        return mark_done()
    if args:
        print(__doc__)
        return 0 if args[0] in ("-h", "--help") else 2

    token = os.environ.get("GITHUB_TOKEN") or subprocess.run(
        ["gh", "auth", "token"], capture_output=True, text=True, check=True).stdout.strip()
    gh = GitHub(token)
    now_dt = dt.datetime.now(dt.timezone.utc)
    state = load_state()
    seen = {"issues_since": now_dt.strftime("%Y-%m-%dT%H:%M:%SZ")}
    items: dict[str, list[str]] = {key: [] for key, _ in SECTIONS}
    subjects: set[str] = set()

    # 1. 上游提交
    head = gh.get(f"/repos/{UPSTREAM}/commits?per_page=1")[0]["sha"]
    base = state["mydouyin_sha"]
    commits = []
    if base != head:
        page = 1
        while True:
            cmp = gh.get(f"/repos/{UPSTREAM}/compare/{base}...{head}?per_page=100&page={page}", ok404=True)
            if cmp is None:  # 上游改写了历史，退回按时间取最近 3 天
                since = (now_dt - dt.timedelta(days=3)).isoformat()
                commits = gh.get(f"/repos/{UPSTREAM}/commits?since={since}&per_page=100")[::-1]
                break
            commits += cmp["commits"]
            if len(cmp["commits"]) < 100:
                break
            page += 1
    # 逐个提交取改动文件：并行请求，结果仍按提交顺序处理
    with ThreadPoolExecutor(max_workers=8) as pool:
        details = list(pool.map(lambda c: gh.get(f"/repos/{UPSTREAM}/commits/{c['sha']}"), commits))
    for detail in details:
        files = [f["filename"] for f in detail.get("files", [])]
        res = classify_commit(detail, files)
        if res:
            # 同一标题的提交（上游常把一个修复拣选到多个分支）只列一次
            subject = detail["commit"]["message"].splitlines()[0].strip()
            if subject not in subjects:
                subjects.add(subject)
                items[res[0]].append(res[1])
    seen["mydouyin_sha"] = head

    # 2. 上游 Issue 预警
    since = state["issues_since"]
    for it in gh.get(f"/repos/{UPSTREAM}/issues?state=all&since={since}&per_page=100&sort=created&direction=desc") or []:
        if "pull_request" in it or it["created_at"] < since:
            continue
        title = it["title"]
        if BREAK_ISSUE.search(title) and not OFFTOPIC_ISSUE.search(title):
            closed = "（上游已关闭）" if it["state"] == "closed" else ""
            items["WARN"].append(f"[#{it['number']}]({it['html_url']}) {it['created_at'][5:10]} {title}{closed}")

    # 3. 依赖：上游 go.mod 的 replace 是否领先于 Jvideo
    for name, (path, version) in upstream_replaces(gh).items():
        module, sec = DEPS[name]
        theirs = version.rsplit("-", 1)[-1]
        ours = read_local_replace(module)
        if theirs and theirs != ours:
            items["P0" if sec == "P0" else "DEP"].append(
                f"**依赖** 上游把 `{name}` 升到 `{theirs}`（{path}），Jvideo 还在 `{ours or '未知'}`："
                f"运行 `./scripts/sync-dep.sh {name}`")

    # 4. 红果播放热配置（Jvideo 目前直接读取上游这份签名配置）
    cfg = fetch_hg_config()
    if cfg is not None:
        rev = cfg.get("revision")
        if state["hg_config_rev"] != rev:
            items["DEP"].append(
                f"**红果热配置** 上游发布 revision {rev}（{cfg.get('updated_at', '')}），"
                f"路由 {','.join(cfg.get('routes', []))}、版本 {cfg.get('version_name', '')}；"
                "Jvideo 用户会在 6 小时内自动拿到，检查内置默认值是否需要跟进")
        seen["hg_config_rev"] = rev

    state["seen"] = seen
    save_state(state)

    total = sum(map(len, items.values()))
    print(f"上游 {short(base)}..{short(head)}：{len(commits)} 个提交，{total} 条与 Jvideo 有关")
    print(f"https://github.com/{UPSTREAM}/compare/{short(base)}...{short(head)}")
    for key, title in SECTIONS:
        if items[key]:
            print(f"\n## {title}（{len(items[key])}）")
            print("\n".join(f"- {text}" for text in items[key]))
    if total:
        print("\n要做的都建好 Issue 后运行 python3 scripts/upstream_radar.py --done")
    return 0


if __name__ == "__main__":
    sys.exit(main())
