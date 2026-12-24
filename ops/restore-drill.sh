#!/bin/bash
# CloudPan 备份恢复演练：
#   1) 数据库：把最新 mysqldump 导入临时隔离的 MySQL 实例，校验表数量与关键表行数后销毁；
#   2) 私有资产：解压最新 private 备份到临时目录，校验 env.local、私有插件源码、私有 Git、发布脚本与签名私钥；
#   3) 用户数据：读取最新 storage 快照，校验文件可读并抽取最小文件做真实 rsync 恢复 + 校验和比对。
# 不触碰正在运行的生产数据库、生产数据目录和线上服务。用法: ops/restore-drill.sh
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$ROOT/env.local"
[ -f "$ENV_FILE" ] && { set -a; . "$ENV_FILE"; set +a; }
DB_DIR="${CP_DB_BACKUP_DIR:-/www/backup/database/cloudpan}"
PRIV_DIR="${CP_PRIVATE_BACKUP_DIR:-/www/backup/cloudpan-private}"
STORAGE_BACKUP_ROOT="${CP_STORAGE_BACKUP_DIR:-/www/backup/cloudpan-storage}"
MYSQLD="${CP_MYSQLD_BIN:-/www/server/mysql/bin/mysqld}"
MYSQL_BIN="${CP_MYSQL_CLIENT:-mysql}"
TMP="$(mktemp -d /tmp/cloudpan-restore-drill.XXXXXX)"
chmod 700 "$TMP"
DRILL_MYSQL_PID=""
cleanup() {
    if [ -n "$DRILL_MYSQL_PID" ] && kill -0 "$DRILL_MYSQL_PID" 2>/dev/null; then
        "$MYSQL_BIN" --no-defaults --socket="$TMP/mysql.sock" -u root -e "SHUTDOWN;" >/dev/null 2>&1 || kill "$DRILL_MYSQL_PID" 2>/dev/null || true
        sleep 2
        kill -9 "$DRILL_MYSQL_PID" 2>/dev/null || true
    fi
    rm -rf "$TMP"
}
trap cleanup EXIT

echo "===== [1/3] 数据库恢复演练 ====="
DB_DUMP="$(ls -1t "$DB_DIR"/cloudpan-*.sql.gz 2>/dev/null | head -1 || true)"
[ -n "$DB_DUMP" ] || { echo "未找到数据库备份（$DB_DIR）"; exit 1; }
echo "最新数据库备份: $DB_DUMP"
gzip -t "$DB_DUMP"
if [ ! -x "$MYSQLD" ]; then
    echo "未找到可用的 mysqld（$MYSQLD），无法做真实导入演练"
    exit 1
fi
mkdir -p "$TMP/data"
chown -R mysql:mysql "$TMP" 2>/dev/null || true
chmod 755 "$TMP"
"$MYSQLD" --no-defaults --initialize-insecure --user=mysql --basedir="$(dirname "$(dirname "$MYSQLD")")" --datadir="$TMP/data" --log-error="$TMP/init.err"
"$MYSQLD" --no-defaults --user=mysql --basedir="$(dirname "$(dirname "$MYSQLD")")" --datadir="$TMP/data" --socket="$TMP/mysql.sock" --pid-file="$TMP/mysqld.pid" --skip-networking --log-error="$TMP/mysqld.err" --daemonize
for _ in $(seq 1 30); do
    [ -S "$TMP/mysql.sock" ] && break
    sleep 1
done
[ -S "$TMP/mysql.sock" ] || { echo "临时 MySQL 实例启动失败:"; tail -20 "$TMP/mysqld.err" 2>/dev/null || true; exit 1; }
DRILL_MYSQL_PID="$(cat "$TMP/mysqld.pid" 2>/dev/null || true)"
"$MYSQL_BIN" --no-defaults --socket="$TMP/mysql.sock" -u root -e "CREATE DATABASE cloudpan_restore_drill CHARACTER SET utf8mb4;"
gunzip -c "$DB_DUMP" | "$MYSQL_BIN" --no-defaults --socket="$TMP/mysql.sock" -u root cloudpan_restore_drill
RESTORED_TABLES="$("$MYSQL_BIN" --no-defaults --socket="$TMP/mysql.sock" -u root -N -B -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='cloudpan_restore_drill';")"
RESTORED_USERS="$("$MYSQL_BIN" --no-defaults --socket="$TMP/mysql.sock" -u root -N -B -e "SELECT COUNT(*) FROM cloudpan_restore_drill.users;" 2>/dev/null || echo 0)"
echo "临时库恢复完成: 表数量=$RESTORED_TABLES, users 表行数=$RESTORED_USERS"
[ "$RESTORED_TABLES" -gt 10 ] || { echo "恢复后的表数量异常($RESTORED_TABLES)，判定演练失败"; exit 1; }
if [ -n "${CP_MYSQL_PASSWORD:-}" ] && [ -n "${CP_MYSQL_NAME:-}" ]; then
    PROD_TABLES="$(MYSQL_PWD="$CP_MYSQL_PASSWORD" "$MYSQL_BIN" --no-defaults -h "${CP_MYSQL_HOST:-127.0.0.1}" -P "${CP_MYSQL_PORT:-3306}" -u "$CP_MYSQL_USER" -N -B -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='${CP_MYSQL_NAME}';" 2>/dev/null || echo "")"
    if [ -n "$PROD_TABLES" ]; then
        echo "生产库当前表数量=$PROD_TABLES（备份恢复=$RESTORED_TABLES）"
        [ "$RESTORED_TABLES" -ge "$PROD_TABLES" ] || { echo "恢复表数量少于生产库，判定演练失败"; exit 1; }
    fi
fi
echo "数据库恢复演练通过"

echo "===== [2/3] 私有资产恢复演练 ====="
PRIV_TAR="$(ls -1t "$PRIV_DIR"/cloudpan-private-*.tar.gz 2>/dev/null | head -1 || true)"
[ -n "$PRIV_TAR" ] || { echo "未找到私有资产备份（$PRIV_DIR）"; exit 1; }
echo "最新私有资产备份: $PRIV_TAR"
mkdir -p "$TMP/private-restore"
tar -C "$TMP/private-restore" -xzf "$PRIV_TAR"
for f in env.local ops/backup-cloudpan.sh private/plugins/.git private/release/release-plugin.py private/appstore/keys/official-ed25519.key; do
    [ -e "$TMP/private-restore/$f" ] || { echo "私有备份缺少关键内容: $f"; exit 1; }
done
bash -n "$TMP/private-restore/ops/backup-cloudpan.sh"
bash -n "$TMP/private-restore/ops/backup-private.sh"
python3 -m py_compile "$TMP/private-restore/private/release/release-plugin.py"
git -C "$TMP/private-restore/private/plugins" rev-parse --short HEAD >/dev/null
LIVE_KEY_SHA="$(sha256sum "$ROOT/private/appstore/keys/official-ed25519.key" | awk '{print $1}')"
BAK_KEY_SHA="$(sha256sum "$TMP/private-restore/private/appstore/keys/official-ed25519.key" | awk '{print $1}')"
[ "$LIVE_KEY_SHA" = "$BAK_KEY_SHA" ] || { echo "备份中的签名私钥与线上不一致"; exit 1; }
PLUGIN_COUNT="$(find "$TMP/private-restore/private/plugins" -mindepth 1 -maxdepth 1 -type d ! -name .git | wc -l)"
echo "私有资产解压校验通过: 插件源码目录=$PLUGIN_COUNT, 私有 Git HEAD=$(git -C "$TMP/private-restore/private/plugins" rev-parse --short HEAD), 签名私钥一致"
echo "私有资产恢复演练通过"

echo "===== [3/3] 用户数据快照恢复演练 ====="
SNAP=""
if [ -f "$STORAGE_BACKUP_ROOT/LATEST" ]; then
    SNAP="$STORAGE_BACKUP_ROOT/snapshots/$(cat "$STORAGE_BACKUP_ROOT/LATEST")"
fi
[ -d "$SNAP" ] || SNAP="$(ls -1dt "$STORAGE_BACKUP_ROOT"/snapshots/*/ 2>/dev/null | head -1 || true)"
SNAP="${SNAP%/}"
[ -n "$SNAP" ] && [ -d "$SNAP" ] || { echo "未找到 storage 快照（$STORAGE_BACKUP_ROOT/snapshots）"; exit 1; }
echo "最新用户数据快照: $SNAP"
SNAP_FILES="$(find "$SNAP" -type f | wc -l)"
echo "快照包含文件数: $SNAP_FILES"
[ "$SNAP_FILES" -gt 0 ] || { echo "快照为空，判定失败"; exit 1; }
# 挑一个最小文件实际 rsync 恢复到临时目录，核对内容与校验和
SAMPLE_REL="$(cd "$SNAP" && find . -type f -printf '%s %P\n' | sort -n | awk 'NR == 1 { sub(/^[0-9]+ /, ""); first = $0 } END { print first }')"
[ -n "$SAMPLE_REL" ] || { echo "无法选取样例文件"; exit 1; }
mkdir -p "$TMP/storage-restore/$(dirname "$SAMPLE_REL")"
rsync -a "$SNAP/$SAMPLE_REL" "$TMP/storage-restore/$SAMPLE_REL"
SHA_SNAP="$(sha256sum "$SNAP/$SAMPLE_REL" | awk '{print $1}')"
SHA_RESTORED="$(sha256sum "$TMP/storage-restore/$SAMPLE_REL" | awk '{print $1}')"
[ "$SHA_SNAP" = "$SHA_RESTORED" ] || { echo "样例文件恢复后校验和不一致"; exit 1; }
echo "样例文件恢复通过: $SAMPLE_REL ($(stat -c %s "$TMP/storage-restore/$SAMPLE_REL") B, sha256=${SHA_RESTORED:0:16}…)"
echo "用户数据恢复演练通过（完整恢复命令见 /www/backup/cloudpan-storage/README.txt 或 docs/OPERATIONS.md）"

echo "===== 恢复演练全部通过 ====="
