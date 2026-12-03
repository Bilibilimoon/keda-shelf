#!/bin/sh
# 可达书柜发版脚本：构建签名包 → 打 tag → 推送 → 建 GitHub Release 并上传 fpk。
#
# 用法：
#   tools/release.sh X.Y.Z "Release 标题" [release-notes 文件]
#
# 前置（脚本不代劳）：
#   1. manifest 的 version、src/main.go 的 appVersion 已改成 X.Y.Z（build.sh 会校验）；
#   2. CHANGELOG.md 与 release-notes-vX.Y.Z.md 已写好；
#   3. 改动已 commit，工作区干净（脚本发现脏工作区会退出）。
#
# 本机凭据（见 DEVELOPMENT.md §12.1）：
#   - git push 用 ~/.ssh/id_ed25519（全局 core.sshCommand 已配置）；
#   - gh 在 agent 用户的 $HOME/bin/gh，登录态在 $HOME/.config/gh（GH_CONFIG_DIR）；
#   - gh 必须走本机代理 http://127.0.0.1:7890，否则超时。
set -eu

VERSION="${1:?用法: tools/release.sh X.Y.Z \"Release 标题\" [release-notes 文件]}"
TITLE="${2:?缺少 Release 标题}"
NOTES="${3:-release-notes-v${VERSION}.md}"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

GH="${GH_BIN:-$HOME/bin/gh}"
export GH_CONFIG_DIR="${GH_CONFIG_DIR:-$HOME/.config/gh}"
export HTTPS_PROXY="${HTTPS_PROXY:-http://127.0.0.1:7890}"
export HTTP_PROXY="${HTTP_PROXY:-http://127.0.0.1:7890}"

fail() { echo "错误：$*" >&2; exit 1; }

[ -x "$GH" ] || fail "找不到 gh：$GH"
[ -f "$NOTES" ] || fail "找不到 release notes：$NOTES"

MANIFEST_VERSION="$(awk -F'= *' '$1 ~ /^version/ {print $2; exit}' pkg/mangagate/manifest)"
[ "$MANIFEST_VERSION" = "$VERSION" ] || fail "manifest 版本为 $MANIFEST_VERSION，与参数 $VERSION 不一致"

if [ -n "$(git status --porcelain)" ]; then
    git status --short
    fail "工作区不干净，请先 commit（或确认改动已提交）"
fi

git rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && fail "本地已存在 tag v$VERSION"

echo "==> 构建并签名 $VERSION"
sh build.sh

echo "==> 打 tag v$VERSION"
git tag -a "v$VERSION" -m "$TITLE"

echo "==> 推送 main 与 tag"
git push origin main
git push origin "v$VERSION"

echo "==> 创建 GitHub Release"
"$GH" release create "v$VERSION" --title "$TITLE" --notes-file "$NOTES" \
    pkg/mangagate/mangagate.fpk

echo "==> 核对 Release 资产"
"$GH" release view "v$VERSION" --json tagName,publishedAt,assets \
    --jq '{tagName,publishedAt,assets:[.assets[]|{name,size,state}]}'

echo "完成：$(git rev-parse --short HEAD)  v$VERSION"
