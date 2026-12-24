#!/bin/bash
# CloudPan 磁盘空间告警：根分区 / 默认使用率 >= 85% 时写日志并可选发送 Webhook。
# 环境变量：CP_DISK_ALERT_PCT(默认85) CP_DISK_ALERT_PATH(默认/) CP_DISK_ALERT_STATE_DIR(默认/var/lib/cloudpan)
#           CP_ALERT_WEBHOOK（可选，POST JSON: {"text": "..."}），CP_DISK_ALERT_INTERVAL(秒，默认21600)
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$ROOT/env.local"
if [ -f "$ENV_FILE" ]; then
    set -a; . "$ENV_FILE"; set +a
fi
THRESHOLD="${CP_DISK_ALERT_PCT:-85}"
TARGET="${CP_DISK_ALERT_PATH:-/}"
STATE_DIR="${CP_DISK_ALERT_STATE_DIR:-/var/lib/cloudpan}"
INTERVAL="${CP_DISK_ALERT_INTERVAL:-21600}"
mkdir -p "$STATE_DIR" 2>/dev/null || true
STATE_FILE="$STATE_DIR/disk-alert.last"
read -r USAGE AVAIL < <(df -P "$TARGET" | awk 'NR==2{gsub(/%/,"",$5); print $5, $4}')
[ -n "${USAGE:-}" ] || { echo "[disk-alert] 无法读取 $TARGET 使用率"; exit 1; }
if [ "$USAGE" -lt "$THRESHOLD" ]; then
    [ -f "$STATE_FILE" ] && rm -f "$STATE_FILE"
    exit 0
fi
NOW="$(date +%s)"
LAST="$(cat "$STATE_FILE" 2>/dev/null || echo 0)"
case "$LAST" in ''|*[!0-9]*) LAST=0;; esac
if [ $((NOW - LAST)) -lt "$INTERVAL" ]; then
    exit 0
fi
echo "$NOW" > "$STATE_FILE"
AVAIL_H="$(df -h "$TARGET" | awk 'NR==2{print $4}')"
MSG="[CloudPan] 磁盘告警: $TARGET 已用 ${USAGE}% (阈值 ${THRESHOLD}%)，可用 ${AVAIL_H}，主机 $(hostname)，时间 $(date '+%F %T')"
echo "$MSG"
if [ -n "${CP_ALERT_WEBHOOK:-}" ]; then
    python3 - "$CP_ALERT_WEBHOOK" "$MSG" <<'PY' || echo "[disk-alert] Webhook 发送失败" >&2
import json, sys, urllib.request
url, text = sys.argv[1], sys.argv[2]
req = urllib.request.Request(url, data=json.dumps({'text': text, 'msgtype': 'text', 'msg': text}).encode(),
                             headers={'Content-Type': 'application/json'}, method='POST')
with urllib.request.urlopen(req, timeout=10) as r:
    if r.status >= 300:
        raise SystemExit(1)
PY
fi
exit 1
