#!/bin/bash
# CloudPan 私有资产备份：env.local、ops 脚本、私有插件源码（含私有 Git 历史与发布脚本）、签名私钥。
# 产物保存到 /www/backup/cloudpan-private/，权限 600，保留最近 7 份。
# 不备份可重建的构建产物：node_modules、插件 resources、release/out、appstore/public、upstream 源码缓存。
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${CP_PRIVATE_BACKUP_DIR:-/www/backup/cloudpan-private}"
KEEP="${CP_PRIVATE_BACKUP_KEEP:-7}"
[ -d "$ROOT/private" ] || { echo "[backup-private] $(date '+%F %T') 未发现 private/，跳过"; exit 0; }
mkdir -p "$OUT_DIR"
STAMP="$(date +%Y%m%d-%H%M%S)"
OUT="$OUT_DIR/cloudpan-private-$STAMP.tar.gz"
TMP="$OUT.tmp"
trap 'rm -f "$TMP"' EXIT

echo "[backup-private] $(date '+%F %T') 开始备份 env.local / ops / private（排除构建产物）"
tar -C "$ROOT" -czf "$TMP" \
    --exclude='*/node_modules' \
    --exclude='*/resources' \
    --exclude='*/frontend/dist' \
    --exclude='*/release/out' \
    --exclude='*/release/source-backups' \
    --exclude='*/appstore/public' \
    --exclude='*/appstore/source' \
    --exclude='*/appstore/stage' \
    --exclude='*/appstore/build' \
    --exclude='*/_upstream-source' \
    env.local ops private/plugins private/release private/appstore/keys
mv "$TMP" "$OUT"
chmod 600 "$OUT"
SIZE=$(stat -c %s "$OUT")
echo "[backup-private] 完成: $OUT ($((SIZE/1024)) KB)"

# 备份根目录留一份恢复说明，换服务器时照做即可
cat > "$OUT_DIR/README.txt" <<'README'
CloudPan 私有资产备份恢复说明
1) 停止 CloudPan 服务；
2) 在项目根目录解压最新备份： tar -C /www/wwwroot/yun.johngko.com -xzf cloudpan-private-YYYYMMDD-HHMMSS.tar.gz
3) 恢复权限： chmod 600 env.local private/appstore/keys/*.key；chmod 700 server/data server/data/storage
4) 依次恢复数据库备份（ops/backup-cloudpan.sh 产物）和用户数据快照（ops/backup-storage.sh 产物）；
5) 执行 bash ops/setup-ops.sh --all 安装 systemd/日志轮转/swap/定时任务，再执行 ./start.sh start。
私钥 official-ed25519.key 丢失将无法发布能让现有客户端信任的插件更新，请单独离线加密保管一份。
README
chmod 600 "$OUT_DIR/README.txt"

ls -1t "$OUT_DIR"/cloudpan-private-*.tar.gz 2>/dev/null | tail -n +$((KEEP + 1)) | while read -r old; do
    rm -f "$old"; echo "[backup-private] 清理过期: $old"
done
