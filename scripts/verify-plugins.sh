#!/usr/bin/env bash
# 校验 private/ 下的全部插件源码基线与发布前置条件
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec bash "$ROOT/private/release/verify-plugin-sources.sh" "$@"
