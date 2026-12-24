#!/bin/bash
# CloudPan 运维初始化：安装 systemd 单元、logrotate、4G swap、磁盘告警/备份/watchdog 定时任务。
# 用法: bash ops/setup-ops.sh [--systemd] [--logrotate] [--swap] [--cron] [--all]
# 迁移服务器后执行一次，unit 中的路径会按当前项目根目录自动生成。
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DO_SYSTEMD=0; DO_LOGROTATE=0; DO_SWAP=0; DO_CRON=0
[ $# -eq 0 ] && { echo "用法: $0 [--systemd] [--logrotate] [--swap] [--cron] [--all]"; exit 1; }
for a in "$@"; do
    case "$a" in
        --systemd) DO_SYSTEMD=1;;
        --logrotate) DO_LOGROTATE=1;;
        --swap) DO_SWAP=1;;
        --cron) DO_CRON=1;;
        --all) DO_SYSTEMD=1; DO_LOGROTATE=1; DO_SWAP=1; DO_CRON=1;;
        *) echo "未知参数: $a"; exit 1;;
    esac
done
[ "$(id -u)" = "0" ] || { echo "需要 root 运行"; exit 1; }

install -d -m 750 -o root -g root /var/log/cloudpan /var/lib/cloudpan
chmod 600 /var/log/cloudpan/*.log 2>/dev/null || true

if [ "$DO_SYSTEMD" = "1" ]; then
    sed "s|__ROOT__|$ROOT|g" "$ROOT/ops/cloudpan.service.tpl" > /etc/systemd/system/cloudpan.service
    chmod 644 /etc/systemd/system/cloudpan.service
    systemctl daemon-reload
    systemctl enable cloudpan.service >/dev/null
    echo "[setup-ops] 已安装 systemd 单元: /etc/systemd/system/cloudpan.service"
    echo "            请先 ./start.sh stop 停掉旧的 nohup 进程，再 ./start.sh start 由 systemd 接管"
fi

if [ "$DO_LOGROTATE" = "1" ]; then
    install -m 644 "$ROOT/ops/logrotate-cloudpan" /etc/logrotate.d/cloudpan
    logrotate -d /etc/logrotate.d/cloudpan >/dev/null 2>&1 || logrotate -d /etc/logrotate.d/cloudpan || true
    echo "[setup-ops] 已安装日志轮转: /etc/logrotate.d/cloudpan"
fi

if [ "$DO_SWAP" = "1" ]; then
    if swapon --show --noheadings 2>/dev/null | grep -q .; then
        echo "[setup-ops] swap 已存在，跳过创建"
    elif [ -f /swapfile ]; then
        chmod 600 /swapfile
        mkswap /swapfile >/dev/null
        swapon /swapfile
        echo "[setup-ops] 已启用已有 /swapfile"
    else
        SWAP_SIZE="${CP_SWAP_SIZE:-4G}"
        if ! fallocate -l "$SWAP_SIZE" /swapfile 2>/dev/null; then
            dd if=/dev/zero of=/swapfile bs=1M count=4096 status=none
        fi
        chmod 600 /swapfile
        mkswap /swapfile >/dev/null
        swapon /swapfile
        echo "[setup-ops] 已创建并启用 ${SWAP_SIZE} swap: /swapfile"
    fi
    grep -qE '^/swapfile[[:space:]]' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
    echo 'vm.swappiness=10' > /etc/sysctl.d/99-cloudpan-swap.conf
    sysctl -w vm.swappiness=10 >/dev/null 2>&1 || true
    echo "[setup-ops] swap 当前状态: $(swapon --show --noheadings | awk '{print $1,$3}' | tr '\n' ' ')"
fi

if [ "$DO_CRON" = "1" ]; then
    command -v crontab >/dev/null 2>&1 || { echo "未找到 crontab，跳过定时任务"; exit 0; }
    TMP="$(mktemp)"
    crontab -l 2>/dev/null | grep -vE "(${ROOT//./\\.}/ops/|${ROOT//./\\.}/start\\.sh|^LANG=|^LC_ALL=|^# CloudPan 运维)" > "$TMP" || true
    cat >> "$TMP" <<CRON
# CloudPan 运维（由 ops/setup-ops.sh 管理）
30 3 * * * umask 077; $ROOT/ops/backup-cloudpan.sh >> /var/log/cloudpan/backup.log 2>&1
0 4 * * * umask 077; $ROOT/ops/backup-private.sh >> /var/log/cloudpan/backup-private.log 2>&1
30 4 * * * umask 077; $ROOT/ops/backup-storage.sh >> /var/log/cloudpan/backup-storage.log 2>&1
*/10 * * * * umask 077; $ROOT/ops/check-disk-cloudpan.sh >> /var/log/cloudpan/disk-alert.log 2>&1
* * * * * umask 077; $ROOT/start.sh ensure >> /var/log/cloudpan/watchdog.log 2>&1
CRON
    crontab "$TMP"
    rm -f "$TMP"
    echo "[setup-ops] 已更新定时任务（数据库/私有资产/用户数据备份、磁盘告警、watchdog）"
    crontab -l | grep -E "backup-|check-disk|start.sh ensure" || true
fi
