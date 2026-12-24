#!/usr/bin/env bash
# CloudPan 根目录构建入口（统一委托 start.sh build，保证 PATH/版本注入一致）
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec bash "$ROOT/start.sh" build "$@"
