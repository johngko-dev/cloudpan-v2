#!/bin/bash
# CloudPan 用户数据（server/data/storage）快照备份：rsync 硬链接增量，默认保留最近 2 份。
# 快照位于 /www/backup/cloudpan-storage/snapshots/YYYYMMDD-HHMMSS/，未改动的文件与上一份共享磁盘块。
# 使用 --link-dest 实现增量；删除旧快照不会破坏新快照中的硬链接文件。
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$ROOT/env.local"
if [ -f "$ENV_FILE" ]; then
    set -a; . "$ENV_FILE"; set +a
fi
if [ -n "${CP_STORAGE_SRC:-}" ]; then
    SRC="$CP_STORAGE_SRC"
elif [ -n "${CP_DATA:-}" ]; then
    SRC="$CP_DATA/storage"
else
    SRC="$ROOT/server/data/storage"
fi
DEST_ROOT="${CP_STORAGE_BACKUP_DIR:-/www/backup/cloudpan-storage}"
SNAPS="$DEST_ROOT/snapshots"
KEEP="${CP_STORAGE_BACKUP_KEEP:-2}"

command -v rsync >/dev/null 2>&1 || { echo "[backup-storage] 缺少 rsync，请执行 ./start.sh software 安装"; exit 1; }
[ -d "$SRC" ] || { echo "[backup-storage] 用户数据目录不存在: $SRC（如未启用云盘存储则跳过）"; exit 0; }
mkdir -p "$SNAPS"

# 防止定时任务重叠执行
LOCK_FILE="${CP_STORAGE_BACKUP_LOCK:-/var/lock/cloudpan-storage-backup.lock}"
exec 9>"$LOCK_FILE"
flock -n 9 || { echo "[backup-storage] 已有备份任务运行，跳过本次"; exit 0; }

SRC_KB=$(du -sk "$SRC" | awk '{print $1}')
AVAIL_KB=$(df -Pk "$DEST_ROOT" | awk 'NR==2{print $4}')
PREV="$(ls -1dt "$SNAPS"/*/ 2>/dev/null | head -1 || true)"
PREV="${PREV%/}"
if [ -z "$PREV" ]; then
    NEED_KB=$((SRC_KB * 11 / 10))
    [ "$AVAIL_KB" -ge "$NEED_KB" ] || { echo "[backup-storage] 磁盘可用 $((AVAIL_KB/1024)) MB 小于首次快照所需 $((NEED_KB/1024)) MB，已中止"; exit 1; }
else
    NEED_KB=$((SRC_KB / 5))
    [ "$AVAIL_KB" -ge "$NEED_KB" ] || { echo "[backup-storage] 磁盘可用 $((AVAIL_KB/1024)) MB 小于安全阈值 $((NEED_KB/1024)) MB，已中止"; exit 1; }
fi

STAMP="$(date +%Y%m%d-%H%M%S)"
TMP="$SNAPS/.tmp-$STAMP"
SNAP="$SNAPS/$STAMP"
cleanup() { [ -d "$TMP" ] && rm -rf "$TMP" || true; }
trap cleanup EXIT
mkdir -p "$TMP"
echo "[backup-storage] $(date '+%F %T') 开始增量快照: $SRC -> $SNAP (源 ${SRC_KB} KB, 可用 ${AVAIL_KB} KB, 上一份: ${PREV:-无})"
RSYNC_ARGS=(-aH --numeric-ids --delete)
[ -n "$PREV" ] && [ -d "$PREV" ] && RSYNC_ARGS+=(--link-dest="$PREV")
rsync "${RSYNC_ARGS[@]}" "$SRC/" "$TMP/"
mv "$TMP" "$SNAP"
trap - EXIT
echo "$STAMP" > "$DEST_ROOT/LATEST"
SIZE_KB=$(du -sk "$SNAP" | awk '{print $1}')
echo "[backup-storage] 完成: $SNAP (快照实际占用 ${SIZE_KB} KB)"

ls -1dt "$SNAPS"/*/ 2>/dev/null | tail -n +$((KEEP + 1)) | while read -r old; do
    old="${old%/}"
    echo "[backup-storage] 清理过期快照: $old"
    rm -rf "$old"
done
