#!/bin/bash
# Build 可达书柜 (mangagate) into a single multi-architecture fnOS package.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
GO="$ROOT/tools/go/bin/go"
PKG="$ROOT/pkg/mangagate"
FPK="$PKG/mangagate.fpk"
GO_VERSION="1.23.4"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-off}"
export GOFLAGS="${GOFLAGS:--mod=mod}"

need() { command -v "$1" >/dev/null 2>&1 || { echo "缺少依赖：$1"; exit 1; }; }
need curl
need tar
need fnpack

if [ ! -x "$GO" ]; then
    echo "==> 下载 Go ${GO_VERSION}（仅项目内，不安装到系统）"
    case "$(uname -m)" in
        x86_64|amd64) GOARCH_DL=amd64 ;;
        aarch64|arm64) GOARCH_DL=arm64 ;;
        *) echo "不支持的开发机架构：$(uname -m)"; exit 1 ;;
    esac
    mkdir -p "$ROOT/tools"
    curl -fL --retry 3 -o "$ROOT/tools/go.tar.gz" \
        "https://dl.google.com/go/go${GO_VERSION}.linux-${GOARCH_DL}.tar.gz"
    tar -xzf "$ROOT/tools/go.tar.gz" -C "$ROOT/tools"
    rm -f "$ROOT/tools/go.tar.gz"
fi

echo "==> 校验版本一致性（manifest / src/main.go）"
MANIFEST_VERSION=$(sed -n 's/^version[[:space:]]*=[[:space:]]*//p' "$PKG/manifest" | head -n 1 | tr -d '[:space:]')
SRC_VERSION=$(sed -n 's/^const appVersion = "\(.*\)"/\1/p' "$ROOT/src/main.go" | head -n 1)
if [ -z "$MANIFEST_VERSION" ] || [ -z "$SRC_VERSION" ]; then
    echo "无法读取版本号：manifest='${MANIFEST_VERSION}' src='${SRC_VERSION}'"
    exit 1
fi
if [ "$MANIFEST_VERSION" != "$SRC_VERSION" ]; then
    echo "版本不一致：manifest=${MANIFEST_VERSION} src/main.go=${SRC_VERSION}"
    exit 1
fi
echo "    version=${MANIFEST_VERSION}"

echo "==> 检查开发者签名证书"
CERT_OUT="$(fnpack cert status 2>&1)" || true
if ! printf '%s\n' "$CERT_OUT" | grep -qi 'ready'; then
    echo "$CERT_OUT"
    echo "开发者证书未就绪，请先执行：fnpack cert import -key <key> -crt <crt>"
    exit 1
fi
echo "    证书已就绪（fnpack cert status）"

echo "==> 生成图标（圆角蒙版）"
# gen_icon lives outside the src module but needs x/image, so run it from src/.
( cd "$ROOT/src" && "$GO" run ../tools/gen_icon.go --out "$PKG" --src ../tools/icon.png )
if command -v file >/dev/null 2>&1; then
    for pair in "ICON.PNG:64 x 64" "ICON_256.PNG:256 x 256"; do
        icon="${pair%%:*}"
        dims="${pair#*:}"
        if ! file "$PKG/$icon" | grep -q "$dims"; then
            echo "图标尺寸不正确：$PKG/$icon（期望 ${dims}）"
            exit 1
        fi
        if [ "$(stat -c%s "$PKG/$icon")" -gt 1048576 ]; then
            echo "图标超过 1024 KB：$PKG/$icon"
            exit 1
        fi
    done
fi

echo "==> go vet"
( cd "$ROOT/src" && "$GO" vet ./... )

echo "==> go test"
( cd "$ROOT/src" && "$GO" test ./... )

echo "==> 编译 arm64 / amd64（静态链接）"
mkdir -p "$PKG/app/server"
(
    cd "$ROOT/src"
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 "$GO" build -trimpath -ldflags '-s -w' \
        -o "$PKG/app/server/mangagate-arm64" .
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "$GO" build -trimpath -ldflags '-s -w' \
        -o "$PKG/app/server/mangagate-amd64" .
)

echo "==> 准备打包目录（工作区文件可能属于其他用户，chmod 会失败）"
STAGE="$ROOT/build/fpk-stage"
rm -f "$FPK"
rm -rf "$STAGE"
mkdir -p "$STAGE"
cp -a "$PKG/." "$STAGE/"
find "$STAGE" -type d -exec chmod 755 {} +
find "$STAGE" -type f -exec chmod 644 {} +
chmod 755 "$STAGE/cmd/"* "$STAGE/app/server/"*

echo "==> 打包 fpk（签名）"
(
    cd "$STAGE"
    fnpack build
)
cp -f "$STAGE/mangagate.fpk" "$FPK"
chmod 644 "$FPK"

echo "==> 校验签名产物"
for f in META-INF/signature.json META-INF/checksums.json META-INF/developer.crt; do
    if ! tar -tzf "$FPK" | grep -qx "$f"; then
        echo "签名包缺少：$f"
        exit 1
    fi
done
for f in ICON.PNG ICON_256.PNG manifest wizard/install wizard/config wizard/uninstall; do
    if ! tar -tzf "$FPK" | grep -qx "$f"; then
        echo "应用包缺少：$f"
        exit 1
    fi
done

echo
echo "完成：$FPK"
ls -lh "$FPK"
