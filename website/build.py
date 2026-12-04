#!/usr/bin/env python3
"""生成可发布的官网目录：python3 website/build.py <输出目录>

版本号、下载地址、体积和 SHA-256 取自国内镜像的 latest.json，
更新记录取自仓库根目录的 CHANGELOG.md（并以镜像 latest.json 的 body 补齐最新版），
所以官网展示的版本与更新内容始终和镜像上真正能下载到的版本一致。
镜像暂时不可用时，保留 index.html 里写好的版本，并用 CHANGELOG.md 刷新更新记录。
"""
import html as html_lib
import json
import re
import shutil
import sys
import urllib.request
from pathlib import Path

MIRROR = "https://download.imfourj.cn/jvideo"
SRC = Path(__file__).resolve().parent
CHANGELOG_PATH = SRC.parent / "CHANGELOG.md"

SEMVER_RE = re.compile(r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
LINK_RE = re.compile(r"\[([^\]]+)\]\((https://[^)\s]+)\)")
CODE_RE = re.compile(r"`([^`]+)`")
CHANGELOG_BLOCK_RE = re.compile(
    r"(<!-- changelog:start -->).*?(<!-- changelog:end -->)",
    re.DOTALL,
)
PLUS_SVG = (
    '<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">'
    '<path d="M5 12h14M12 5v14" fill="none" stroke="currentColor" '
    'stroke-width="2" stroke-linecap="round"/></svg>'
)


def parse_semver(raw: str):
    ver = raw.strip().lstrip("vV")
    m = SEMVER_RE.match(ver)
    if not m:
        return None
    return tuple(int(g) for g in m.groups())


def clean_inline_plain(text: str) -> str:
    text = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", text)
    text = text.replace("**", "").replace("__", "").replace("`", "")
    return text.strip()


def format_inline_html(text: str) -> str:
    """安全渲染有限行内 Markdown（https 链接、行内代码），其余全部转义。"""
    tokens = []

    def stash(fragment: str) -> str:
        key = f"\x00T{len(tokens)}\x00"
        tokens.append(fragment)
        return key

    def replace_link(match):
        label = html_lib.escape(match.group(1))
        href = html_lib.escape(match.group(2), quote=True)
        return stash(f'<a href="{href}" rel="noopener">{label}</a>')

    def replace_code(match):
        code = html_lib.escape(match.group(1))
        return stash(f"<code>{code}</code>")

    s = LINK_RE.sub(replace_link, text)
    s = CODE_RE.sub(replace_code, s)
    s = s.replace("**", "").replace("__", "")
    s = html_lib.escape(s)
    for i, frag in enumerate(tokens):
        s = s.replace(f"\x00T{i}\x00", frag)
    return s.strip()


def parse_note_item(raw_line: str):
    s = raw_line.strip()
    if not s or s.startswith("#"):
        return None
    for prefix in ("- ", "* ", "• "):
        if s.startswith(prefix):
            s = s[len(prefix):].strip()
            break
    else:
        s = s.lstrip("-• ").strip()
    if not s:
        return None

    if s.startswith("**"):
        end = s.find("**", 2)
        if end > 2:
            lead = clean_inline_plain(s[2:end])
            rest = s[end + 2:].strip().lstrip("：:。.—- ").strip()
            if lead and rest:
                return {"lead": lead, "text": rest}
            if lead:
                return {"lead": "", "text": lead}
    return {"lead": "", "text": s}


def parse_release_body(body: str):
    intro_lines = []
    items = []
    for raw in body.replace("\r\n", "\n").split("\n"):
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        if line.startswith(("- ", "* ", "• ")):
            item = parse_note_item(line)
            if item:
                items.append(item)
        elif not items:
            intro_lines.append(line)
    return {"intro": "\n".join(intro_lines).strip(), "items": items}


def parse_changelog(markdown: str):
    releases = []
    cur = None
    for raw in markdown.replace("\r\n", "\n").split("\n"):
        line = raw.strip()
        if line.startswith("## "):
            heading = line[3:].strip()
            if heading.startswith("[") and heading.endswith("]"):
                ver = heading[1:-1].strip()
                if parse_semver(ver) is not None:
                    cur = {"version": ver, "intro": "", "items": []}
                    releases.append(cur)
                    continue
            if releases:
                break
            cur = None
            continue
        if cur is None or not line or line.startswith("#"):
            continue
        if line.startswith(("- ", "* ", "• ")):
            item = parse_note_item(line)
            if item:
                cur["items"].append(item)
        elif not cur["items"]:
            cur["intro"] = (cur["intro"] + "\n" + line).strip() if cur["intro"] else line
    return releases


def merge_releases(changelog_releases, latest=None, active_version=None):
    releases = [dict(r, items=list(r["items"])) for r in changelog_releases]
    if latest:
        ver = str(latest.get("tag_name", "")).removeprefix("v").strip()
        body = str(latest.get("body", "")).strip()
        if parse_semver(ver) is not None:
            parsed = parse_release_body(body) if body else {"intro": "", "items": []}
            existing = next((r for r in releases if r["version"] == ver), None)
            if existing is None:
                if parsed["items"] or parsed["intro"]:
                    releases.insert(0, {"version": ver, **parsed})
            elif (parsed["items"] or parsed["intro"]) and not existing["items"]:
                existing["intro"] = parsed["intro"]
                existing["items"] = parsed["items"]
            if active_version is None:
                active_version = ver

    if active_version and parse_semver(active_version) is not None:
        active_tuple = parse_semver(active_version)
        filtered = [r for r in releases if parse_semver(r["version"]) <= active_tuple]
        if filtered:
            releases = filtered
    return releases


def render_items_html(items) -> str:
    parts = []
    for item in items:
        lead = item.get("lead", "").strip()
        text = format_inline_html(item.get("text", ""))
        if lead and text:
            parts.append(
                f'<li><strong>{html_lib.escape(lead)}</strong>'
                f'<span class="rel-sep">：</span>{text}</li>'
            )
        elif text:
            parts.append(f"<li>{text}</li>")
    return "".join(parts)


def render_summary_preview(rel) -> str:
    leads = [it["lead"] for it in rel["items"] if it.get("lead")]
    if leads:
        return " · ".join(leads[:4])
    if rel["items"]:
        first = clean_inline_plain(rel["items"][0]["text"])
        return first[:36] + ("…" if len(first) > 36 else "")
    return ""


def render_changelog_html(releases) -> str:
    if not releases:
        return ""
    latest = releases[0]
    history = releases[1:]

    intro_html = ""
    if latest.get("intro"):
        intro_html = f'<p class="rel-intro" data-latest-intro>{format_inline_html(latest["intro"])}</p>'
    else:
        intro_html = '<p class="rel-intro" data-latest-intro hidden></p>'

    latest_html = (
        f'<article class="rel latest" data-latest-release data-r>'
        f'<header class="rel-head">'
        f'<span class="rel-ver">v<span data-latest-ver>{html_lib.escape(latest["version"])}</span></span>'
        f'<span class="rel-badge">最新</span>'
        f'</header>'
        f'{intro_html}'
        f'<ul class="rel-list" data-latest-list>{render_items_html(latest["items"])}</ul>'
        f'</article>'
    )

    hist_parts = []
    for rel in history:
        preview = render_summary_preview(rel)
        preview_html = f'<span class="rel-preview">{html_lib.escape(preview)}</span>' if preview else ""
        h_intro = (
            f'<p class="rel-intro">{format_inline_html(rel["intro"])}</p>'
            if rel.get("intro")
            else ""
        )
        hist_parts.append(
            f'<details class="rel-old" data-ver-entry="{html_lib.escape(rel["version"], quote=True)}" data-r>'
            f'<summary>'
            f'<span class="rel-old-title"><span class="rel-ver">v{html_lib.escape(rel["version"])}</span>{preview_html}</span>'
            f'{PLUS_SVG}'
            f'</summary>'
            f'<div class="rel-old-body">{h_intro}<ul class="rel-list">{render_items_html(rel["items"])}</ul></div>'
            f'</details>'
        )

    history_html = f'<div class="rel-history" data-history-list>{"".join(hist_parts)}</div>'
    return f"{latest_html}\n        {history_html}"


def inject_changelog(page_html: str, releases) -> str:
    if not releases or not CHANGELOG_BLOCK_RE.search(page_html):
        return page_html
    rendered = render_changelog_html(releases)
    return CHANGELOG_BLOCK_RE.sub(
        lambda m: f"{m.group(1)}\n        {rendered}\n        {m.group(2)}",
        page_html,
        count=1,
    )


def fetch(url):
    req = urllib.request.Request(url, headers={"User-Agent": "website-build"})
    with urllib.request.urlopen(req, timeout=20) as r:
        return r.read().decode("utf-8")


def parse_sums(sums_text: str) -> dict[str, str]:
    out = {}
    for line in sums_text.splitlines():
        parts = line.strip().split()
        if len(parts) >= 2 and re.fullmatch(r"[0-9a-f]{64}", parts[0].lower()):
            out[parts[-1].lstrip("*")] = parts[0].lower()
    return out


def set_btn_attrs(html: str, os_key: str, url: str, size: str, sha: str) -> str:
    pattern = re.compile(rf'(<button\b[^>]*data-os-btn="{re.escape(os_key)}"[^>]*>)')

    def repl(match):
        tag = match.group(1)
        for attr, val in (("data-url", url), ("data-size", size), ("data-sha", sha)):
            tag = re.sub(rf'{attr}="[^"]*"', f'{attr}="{html_lib.escape(val, quote=True)}"', tag)
        return tag

    return pattern.sub(repl, html, count=1)


def stamp(html, latest, sums):
    version = latest["tag_name"].removeprefix("v")
    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        raise ValueError(f"unexpected version {version!r}")
    by_name = {a["name"]: a for a in latest.get("assets", []) if a.get("name")}
    sha_map = parse_sums(sums)

    win_name = f"jvideo-setup-{version}-amd64.exe"
    asset = by_name[win_name]
    sha = sha_map.get(win_name, "")
    if not re.fullmatch(r"[0-9a-f]{64}", sha):
        raise ValueError("unexpected SHA-256")
    old = re.search(r'data-version="([^"]+)"', html)[1]
    win_url = f"{MIRROR}/releases/v{version}/{win_name}"
    win_size = f"{round(asset['size'] / 1e6)} MB"

    html = html.replace(f"/v{old}/jvideo-setup-{old}-", f"/v{version}/jvideo-setup-{version}-")
    html = html.replace(f'data-version="{old}"', f'data-version="{version}"')
    html = html.replace(f"<span data-ver>{old}<", f"<span data-ver>{version}<")
    html = re.sub(r"(data-size>)[^<]+", rf"\g<1>{win_size}", html)
    html = re.sub(r"(data-sha>)[^<]+", rf"\g<1>{sha}", html)
    html = set_btn_attrs(html, "win", win_url, win_size, sha)

    for os_key, arch in (("mac-arm64", "arm64"), ("mac-amd64", "amd64")):
        dmg_name = f"jvideo-{version}-{arch}.dmg"
        dmg_asset = by_name.get(dmg_name)
        dmg_sha = sha_map.get(dmg_name, "")
        if dmg_asset and re.fullmatch(r"[0-9a-f]{64}", dmg_sha):
            dmg_url = f"{MIRROR}/releases/v{version}/{dmg_name}"
            dmg_size = f"{round(dmg_asset['size'] / 1e6)} MB"
            html = set_btn_attrs(html, os_key, dmg_url, dmg_size, dmg_sha)

    return html, version


def main():
    out = Path(sys.argv[1])
    shutil.copytree(SRC, out, dirs_exist_ok=True, ignore=shutil.ignore_patterns("*.py", "*.md", "__pycache__"))
    page = out / "index.html"
    page_html = page.read_text("utf-8")
    changelog_releases = (
        parse_changelog(CHANGELOG_PATH.read_text("utf-8"))
        if CHANGELOG_PATH.exists()
        else []
    )
    latest = None
    active_version = None
    try:
        latest = json.loads(fetch(f"{MIRROR}/latest.json"))
        sums = fetch(f"{MIRROR}/releases/{latest['tag_name']}/SHA256SUMS.txt")
        page_html, active_version = stamp(page_html, latest, sums)
        print(f"stamped {active_version}")
    except Exception as e:  # noqa: BLE001  镜像异常不应阻断发布
        m = re.search(r'data-version="([^"]+)"', page_html)
        if m:
            active_version = m.group(1)
        print(f"::warning::镜像版本信息不可用，保留页面内版本：{e}")

    merged = merge_releases(changelog_releases, latest=latest, active_version=active_version)
    if merged:
        page_html = inject_changelog(page_html, merged)
    page.write_text(page_html, "utf-8")


if __name__ == "__main__":
    main()
