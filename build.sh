#!/usr/bin/env bash
# CloudPan 构建入口：
#   bash build.sh           公开精简版构建（与 GitHub 开源仓库内容一致，无任何母程序专属能力）
#   bash build.sh --mother  母程序构建（注入 private/mother/ 专属代码，-tags mother；仅作者私有环境可用）
# 流程：构建前端 → 嵌入 server/internal/web/dist → 编译 server/cloudpan（版本号取 CP_VERSION，去前导 v）
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

# 兼容 systemd-run 等精简 PATH：补齐常见 Go / Node（含宝塔面板 /opt/nodejs、/www/server/nodejs）目录
for _d in /usr/local/go/bin /opt/go/bin /opt/homebrew/bin /usr/local/bin /opt/nodejs/*/bin /www/server/nodejs/*/bin "$HOME"/.nvm/versions/node/*/bin; do
    [ -d "$_d" ] && PATH="$_d:$PATH"
done
export PATH
VERSION="${CP_VERSION:-${VERSION:-dev}}"
VER="${VERSION#v}"
[ -n "$VER" ] || VER="dev"

MOTHER=0
for _arg in "$@"; do
    case "$_arg" in
        --mother) MOTHER=1 ;;
        *) echo "[build] 未知参数: $_arg（可用: --mother）" >&2; exit 2 ;;
    esac
done

need() { command -v "$1" >/dev/null 2>&1 || { echo "[build] 缺少命令 $1：$2" >&2; exit 1; }; }
need go "请安装 Go 1.27+（server/go.mod 要求）"
need node "请安装 Node.js 18+"
need npm "请安装 npm"
need python3 "母构建需要 python3（前端注入脚本）"

# 母构建在 staging 目录进行，公开工作区永不含母专属代码副本
STAGE="$ROOT/private/build/mother"
if [ "$MOTHER" = "1" ]; then
    [ -d "$ROOT/private/mother" ] || { echo "[build] --mother 需要 private/mother/ 母专属代码目录" >&2; exit 1; }
    echo "[build] CloudPan 母程序构建（版本 ${VER}，注入 private/mother 专属代码）"
    rm -rf "$STAGE"
    mkdir -p "$STAGE"
    # 复制核心源码（排除运行数据/构建产物/旧注入副本）
    mkdir -p "$STAGE/server"
    tar -C "$ROOT/server" --exclude=./data --exclude=./cloudpan --exclude=./cloudpan.exe \
        --exclude=./internal/web/dist --exclude=./internal/motherlicense -cf - . | tar -C "$STAGE/server" -xf -
    # 复制前端源码（排除依赖与产物）
    mkdir -p "$STAGE/web"
    tar -C "$ROOT/web" --exclude=./node_modules --exclude=./dist -cf - . | tar -C "$STAGE/web" -xf -
    # 注入母专属 Go 代码（build tag mother）
    mkdir -p "$STAGE/server/internal/motherlicense"
    cp "$ROOT/private/mother/license/"*.go "$STAGE/server/internal/motherlicense/"
    # 生成 blank import：确保 motherlicense 包被链接进二进制（init() 注入 motherext 钩子）。
    # 该文件只存在于 staging，公开工作区与公开仓库不含此文件。
    cat > "$STAGE/server/mother_import.go" <<'EOF'
//go:build mother

// 本文件由 build.sh --mother 在 staging 中生成：把母专属扩展包链接进二进制。
package main

import _ "cloudpan/internal/motherlicense"
EOF
    # 注入母专属前端并打补丁（锚点缺失会直接失败）
    python3 "$ROOT/private/mother/web/apply-patches.py" "$STAGE"
    BUILD_WEB="$STAGE/web"
    BUILD_SERVER="$STAGE/server"
else
    echo "[build] CloudPan 源码构建（公开精简版，版本 ${VER}）"
    # 清理可能残留的母代码注入副本（源在 private/mother/，构建时按 --mother 注入 staging）
    rm -rf "$ROOT/server/internal/motherlicense"
    BUILD_WEB="$ROOT/web"
    BUILD_SERVER="$ROOT/server"
fi

echo "[build] 1/3 安装前端依赖并构建"
(cd "$BUILD_WEB" && npm ci --no-audit --no-fund)
(cd "$BUILD_WEB" && node scripts/check-app-registry.mjs && npm run build)

echo "[build] 2/3 嵌入前端产物"
rm -rf "$BUILD_SERVER/internal/web/dist"
mkdir -p "$BUILD_SERVER/internal/web/dist"
cp -R "$BUILD_WEB/dist/." "$BUILD_SERVER/internal/web/dist/"
touch "$BUILD_SERVER/internal/web/dist/.keep"

echo "[build] 3/3 编译后端"
(cd "$BUILD_SERVER" && go mod download)
OUT="$BUILD_SERVER/cloudpan"
rm -f "$OUT"
if [ "$MOTHER" = "1" ]; then
    (cd "$BUILD_SERVER" && CGO_ENABLED=0 go build -tags mother -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=${VER}" -o "$OUT" .)
else
    (cd "$BUILD_SERVER" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=${VER}" -o "$OUT" .)
fi
chmod 755 "$OUT"
if [ "$MOTHER" = "1" ]; then
    # 母构建产物回写工作区供 start.sh 使用。
    # 用 mv（rename）而非 cp：运行中的服务占用旧二进制时 cp 会报 Text file busy，
    # rename 只替换目录项，旧进程继续持有旧 inode，重启后生效。
    mv -f "$OUT" "$ROOT/server/cloudpan"
    chmod 755 "$ROOT/server/cloudpan"
    echo "[build] 完成：$ROOT/server/cloudpan（母程序版，版本 ${VER}）"
else
    echo "[build] 完成：$OUT（公开精简版，版本 ${VER}）"
fi