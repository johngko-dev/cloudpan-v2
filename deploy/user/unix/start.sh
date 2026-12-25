#!/usr/bin/env bash
# CloudPan 运行管理（公开版）：启动服务
set -euo pipefail
cd "$(dirname "$0")"
if [ -x ./cloudpanctl ]; then exec ./cloudpanctl start "$@"; fi
echo "未找到 cloudpanctl，请先运行 ./install.sh 安装。" >&2
exit 1
