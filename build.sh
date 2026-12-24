#!/bin/bash
# CloudPan 构建脚本（Linux/macOS）
set -e
cd "$(dirname "$0")"

# 纯 Go 构建（SQLite 驱动为 modernc 纯 Go 实现），便于跨发行版部署
export CGO_ENABLED=0

echo "[1/3] building frontend..."
# 构建前对账：APPS 与注册表加载器一一对应（缺失会静默回落成记事本窗口）
cd web && node scripts/check-app-registry.mjs && npm run build && cd ..

echo "[2/3] embedding dist..."
rm -rf server/internal/web/dist
cp -r web/dist server/internal/web/dist
# 保留 embed 占位（.gitignore 排除 dist 内容，占位文件保证空克隆也能 go build）
touch server/internal/web/dist/.keep

echo "[3/3] building..."
# -s -w 去符号表瘦身（355MB→约 330MB，嵌入的 dist 占大头）；Version 注入与 start.sh do_build 对齐
VER="${CP_VERSION:-$(git -C .. describe --tags --always 2>/dev/null || echo dev)}"
cd server && go build -ldflags "-s -w -X cloudpan/internal/handler.Version=$VER" -o cloudpan .

echo "BUILD OK: server/cloudpan (version=$VER)"
