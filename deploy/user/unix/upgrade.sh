#!/usr/bin/env bash
# CloudPan 公开升级入口：与管理台在线更新共用同一 Go updater 引擎（自动识别二进制版/源码版）。
# 用法: ./upgrade.sh [--version vX.Y.Z] [--proxy https://ghproxy.example.com]
set -euo pipefail
cd "$(dirname "$0")"
if [ -x ./cloudpanctl ]; then
    exec ./cloudpanctl upgrade "$@"
elif [ -x ./cloudpan ]; then
    exec ./cloudpan upgrade "$@"
elif [ -x ./server/cloudpan ]; then
    exec ./server/cloudpan upgrade "$@"
else
    echo "[upgrade] 未找到 CloudPan 可执行文件或 cloudpanctl" >&2
    exit 1
fi
