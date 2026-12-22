#!/bin/bash
# 发布正式版：在本机构建并检查 macOS 安装包，交给 GitHub Actions 完成其余步骤。
#
#   ./scripts/release.sh v0.14.0                本机构建 macOS，然后发布
#   ./scripts/release.sh v0.14.0 --build-only   只在本机构建和检查，不上传、不发布
#   ./scripts/release.sh v0.14.0 --github-macos 不在本机构建，改用 GitHub 的 macOS 机器
#
# 标签必须先推送，并且在 origin/main 上。签名密钥和服务器密钥只在 GitHub，本机不接触：
# 安装包经草稿 Release 中转，流程核对 SHA-256 后才签名发布。
set -euo pipefail

repo=deepfry666/jvideo
die() { printf 'release: %s\n' "$*" >&2; exit 1; }

tag=${1:-}
mode=${2:-}
[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || die "用法: $0 vX.Y.Z [--build-only|--github-macos]"
case "$mode" in ''|--build-only|--github-macos) ;; *) die "不认识的选项: $mode" ;; esac
version=${tag#v}
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

# 只认 GitHub 上的标签和 main，不认本机可能改过的同名标签。
url=https://github.com/$repo.git
commit=$(git ls-remote "$url" "refs/tags/$tag^{}" | cut -f1)
[[ -n $commit ]] || commit=$(git ls-remote "$url" "refs/tags/$tag" | cut -f1)
[[ -n $commit ]] || die "GitHub 上没有标签 ${tag}，先合并到 main 并推送标签"
git fetch -q --no-tags "$url" main "refs/tags/$tag"
main=$(git ls-remote "$url" refs/heads/main | cut -f1)
git merge-base --is-ancestor "$commit" "$main" || die "$tag 不在 main 上"

work=$(mktemp -d "${TMPDIR:-/tmp}/jvideo-release.XXXXXX")
src=$work/src
cleanup() {
  cd "$root"
  git -C "$root" worktree remove --force "$src" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

dispatch() {
  gh workflow run release.yml --repo "$repo" --ref main -f "tag=$tag" "$@"
  local id=""
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    sleep 3
    id=$(gh run list --repo "$repo" --workflow release.yml --event workflow_dispatch -L 5 \
      --json databaseId,displayTitle,status --jq "[.[]|select(.displayTitle==\"发布 $tag\" and .status!=\"completed\")][0].databaseId // empty")
    [[ -n $id ]] && break
  done
  [[ -n $id ]] || die "没找到刚启动的发布流程，请到 Actions 页面查看"
  echo "发布流程: https://github.com/$repo/actions/runs/$id"
  gh run watch "$id" --repo "$repo" --exit-status --interval 15 >/dev/null || die "发布流程失败，见上面的链接"
  gh release view "$tag" --repo "$repo" --json url --jq '"已发布: "+.url'
}

if [[ $mode == --github-macos ]]; then
  dispatch
  exit 0
fi

[[ $(uname -s) == Darwin ]] || die "只能在 macOS 上构建 DMG"
git worktree add -q --detach "$src" "$commit"
cd "$src"
[[ $(plutil -extract version raw -o - mygo.json) == "$version" ]] || die "mygo.json 的版本不是 $version"

# 依赖必须与 go.sum 一致；不受本机 go.work、GOFLAGS 等设置影响。
export GOWORK=off GOFLAGS=-mod=readonly GOPRIVATE= GONOSUMDB= GONOSUMCHECK= GOINSECURE= LC_ALL=en_US.UTF-8
# 固定用 go.mod 指定的 Go 版本，缺少时由官方校验库核对后下载。
gover=$(awk '$1=="go"{print $2; exit}' go.mod)
export GOTOOLCHAIN=go$gover
[[ $(go env GOVERSION) == "go$gover" ]] || die "没有可用的 Go $gover"
go mod verify

echo "构建并测试 ${tag}（${commit:0:12}）…"
out=$work/dist
go tool mygo build -platform darwin/arm64,darwin/amd64 -version "$version" -o "$out" >"$work/build.log" 2>&1 &
build=$!
(go vet ./... && go test -count=1 -timeout 15m ./...) >"$work/test.log" 2>&1 &
tests=$!
ok=1
wait "$build" || { ok=0; tail -40 "$work/build.log" >&2; echo "构建失败" >&2; }
wait "$tests" || { ok=0; grep -E '^(---|FAIL|panic)|_test\.go:[0-9]+' "$work/test.log" >&2 || tail -40 "$work/test.log" >&2; echo "测试没有通过" >&2; }
[[ $ok == 1 ]] || exit 1

check() { # arch macho-arch
  local dmg=$out/darwin-$1/jvideo-$version-$1.dmg mnt=$work/mnt-$1 app bin info
  [[ -s $dmg ]] || die "没有生成 $dmg"
  mkdir -p "$mnt"
  hdiutil attach -quiet -nobrowse -readonly -mountpoint "$mnt" "$dmg"
  app=$mnt/Jvideo.app
  bin=$app/Contents/MacOS/Jvideo
  info=$(go version -m "$bin" 2>&1) || true
  local err=""
  [[ $(plutil -extract CFBundleShortVersionString raw -o - "$app/Contents/Info.plist") == "$version" ]] || err="版本号不对"
  [[ $(lipo -archs "$bin") == "$2" ]] || err="架构不对"
  codesign --verify --deep --strict "$app" 2>/dev/null || err="代码签名无效"
  grep -q "vcs.revision=$commit" <<<"$info" || err="不是从 $commit 构建的"
  grep -q "vcs.modified=false" <<<"$info" || err="构建时源码有改动"
  # 安装包是公开的，不能带上本机的用户名和路径。
  if grep -rqaF -e "$HOME" -e "$work" "$app"; then err="包含本机路径"; fi
  hdiutil detach -quiet "$mnt"
  [[ -z $err ]] || die "$1 安装包: $err"
}
check arm64 arm64
check amd64 x86_64

arm=$out/darwin-arm64/jvideo-$version-arm64.dmg
amd=$out/darwin-amd64/jvideo-$version-amd64.dmg
arm_sum=$(shasum -a 256 "$arm" | cut -d' ' -f1)
amd_sum=$(shasum -a 256 "$amd" | cut -d' ' -f1)
printf '检查通过:\n  %s  %s\n  %s  %s\n' "$arm_sum" "$(basename "$arm")" "$amd_sum" "$(basename "$amd")"
[[ $mode != --build-only ]] || exit 0

# 草稿只有仓库成员能看到，发布后由流程删除。
staging=macos-$tag
gh release delete "$staging" --repo "$repo" --yes >/dev/null 2>&1 || true
gh release create "$staging" "$arm" "$amd" --repo "$repo" --draft --latest=false \
  --title "${staging}（中转，自动删除）" --notes "本机构建的 macOS 安装包，等待核对后发布。" >/dev/null
dispatch -f "macos_arm64_sha256=$arm_sum" -f "macos_amd64_sha256=$amd_sum"
