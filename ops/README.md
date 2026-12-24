# CloudPan 运维与备份

| 项目 | 位置/命令 | 说明 |
| --- | --- | --- |
| systemd | `ops/cloudpan.service.tpl` → `/etc/systemd/system/cloudpan.service` | `./start.sh` 自动识别 systemd 单元并改用 `systemctl` 启停；未安装时回退 nohup |
| 日志 | `/var/log/cloudpan/*.log` | `cloudpan.log`（服务）、`watchdog.log`、`backup*.log`、`disk-alert.log` |
| 日志轮转 | `ops/logrotate-cloudpan` → `/etc/logrotate.d/cloudpan` | 每日或 >50MB 切分，压缩保留 14 份 |
| swap | `/swapfile` 4G，`vm.swappiness=10` | `bash ops/setup-ops.sh --swap` |
| 磁盘告警 | `/www/wwwroot/yun.johngko.com/ops/check-disk-cloudpan.sh` | 每 10 分钟检查，`/` 使用率 ≥85% 写日志并告警（6 小时内不重复）；可设 `CP_ALERT_WEBHOOK` |
| 数据库备份 | `ops/backup-cloudpan.sh` | 每日 03:30，`/www/backup/database/cloudpan/`，保留 14 份 |
| 私有资产备份 | `ops/backup-private.sh` | 每日 04:00，`env.local`、`ops/`、`private/plugins`（含源码与私有 Git）、`private/release` 脚本、`private/appstore/keys` 私钥；保留 7 份 |
| 用户数据备份 | `ops/backup-storage.sh` | 每日 04:30，`server/data/storage` 的 rsync 硬链接增量快照，保留 2 份；备份前检查磁盘空间 |
| 恢复演练 | `ops/restore-drill.sh` | 临时隔离 MySQL 实例导入最新 dump + 解压校验私有资产（含私钥一致性）+ 抽样恢复 storage 快照文件 |

## 全新服务器初始化

```bash
./start.sh software          # 安装 Go（按 go.mod 要求）/ Node / Python / rsync / logrotate / ffmpeg
./start.sh install           # 配置数据库、管理员、构建、启动
bash ops/setup-ops.sh --all  # 安装 systemd、logrotate、swap、定时任务；再 ./start.sh restart 由 systemd 接管
```

已有服务器从旧 nohup 切换到 systemd：

```bash
bash ops/setup-ops.sh --systemd --logrotate --cron
./start.sh stop   # 停掉旧的 nohup ./cloudpan
./start.sh start  # 走 systemctl start cloudpan，并 health check
```

## 从备份完整恢复

1. 停服务：`./start.sh stop`（systemd 环境用 `systemctl stop cloudpan`）。
2. 恢复私有资产：`tar -C /www/wwwroot/yun.johngko.com -xzf /www/backup/cloudpan-private/<最新>.tar.gz`，并 `chmod 600 env.local private/appstore/keys/*.key`。
3. 重建数据库与配置：确认 MySQL 已建库/账号（与 `env.local` 一致），然后 `gunzip -c /www/backup/database/cloudpan/<最新>.sql.gz | mysql -h <host> -u <user> -p <db>`。
4. 恢复用户数据（任选一个快照，将快照内容同步回 `server/data/storage/`，保留权限）：
   `rsync -aH --numeric-ids /www/backup/cloudpan-storage/snapshots/<时间>/ "$(grep '^CP_DATA=' /www/wwwroot/yun.johngko.com/env.local | cut -d= -f2-)/storage/"`
5. 若换了路径/服务器：`bash ops/setup-ops.sh --all`，`./start.sh software && ./start.sh deps && ./start.sh build && ./start.sh start`。
6. 跑一次演练：`bash ops/restore-drill.sh`。

## 签名私钥

`private/appstore/keys/official-ed25519.key` 是插件更新信任根，丢失后无法给现有客户端签发可验证的新版插件；已纳入每日私有资产备份，建议再单独离线加密保存一份（与服务器分开存放）。
