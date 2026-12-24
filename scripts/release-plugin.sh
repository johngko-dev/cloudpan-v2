#!/usr/bin/env bash
# 从核心项目根发布插件（调用 private/release/release-plugin.py，不进入 GitHub）
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec python3 "$ROOT/private/release/release-plugin.py" "$@"
