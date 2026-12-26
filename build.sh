#!/usr/bin/env bash
# CloudPan 公开源码版构建入口（不依赖作者私有 start.sh）：
#   构建前端 → 嵌入 server/internal/web/dist → 编译 server/cloudpan（版本号取 CP_VERSION，去前导 v）
# 用法: bash build.sh           或   CP_VERSION=v2.6.1 bash build.sh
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

need() { command -v "$1" >/dev/null 2>&1 || { echo "[build] 缺少命令 $1：$2" >&2; exit 1; }; }
need go "请安装 Go 1.27+（server/go.mod 要求）"
need node "请安装 Node.js 18+"
need npm "请安装 npm"

echo "[build] CloudPan 源码构建（版本 ${VER}）"
echo "[build] 1/3 安装前端依赖并构建"
(cd "$ROOT/web" && npm ci --no-audit --no-fund)
(cd "$ROOT/web" && node scripts/check-app-registry.mjs && npm run build)

echo "[build] 2/3 嵌入前端产物"
rm -rf "$ROOT/server/internal/web/dist"
mkdir -p "$ROOT/server/internal/web/dist"
cp -R "$ROOT/web/dist/." "$ROOT/server/internal/web/dist/"
touch "$ROOT/server/internal/web/dist/.keep"

echo "[build] 3/3 编译后端"
(cd "$ROOT/server" && go mod download)
OUT="$ROOT/server/cloudpan"
rm -f "$OUT"
(cd "$ROOT/server" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=${VER}" -o "$OUT" .)
chmod 755 "$OUT"
echo "[build] 完成：$OUT（版本 ${VER}）"
