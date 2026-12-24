# CloudPan 私有插件工作区与项目迁移说明

> 本文件属于核心文档，可随 `cloudpan-v2` 公开；不包含任何插件源码、签名私钥或生产凭据。

## 目录结构

所有母程序私有资产统一收进核心项目根目录下的 `private/`，该目录已在核心 `.gitignore` 中整体忽略，并由 `scripts/release-core.sh` 防泄漏检查阻断，绝不进入 GitHub：

```text
/www/wwwroot/yun.johngko.com/
├── server/                       # 核心 Go 服务（公开）
├── web/                          # 核心前端（公开）
├── scripts/                      # 核心脚本与插件发布入口（公开）
├── docs/                         # 核心文档（公开）
├── env.local                     # 运行时配置（忽略，不公开）
├── server/data/                  # 运行时数据、已安装插件、用户云盘（忽略，不公开）
└── private/                      # 私有插件工作区（整体忽略，不公开）
    ├── plugins/                  # 28 个插件源码 + sdk + _upstream-source + 私有 Git
    ├── release/                  # 发布器、out/、releases/、source-backups/、plugin-sources.json、verify-plugin-sources.sh
    ├── appstore/                 # public/v1（对外商店目录）、keys（Ed25519 签名私钥）
    └── backups/                  # 迁移备份（稳定后清理）
```

`private/` 是唯一私有源码工作区；旧 `/www/cloudpan-extensions`、`/www/cloudpan-release`、`/www/cloudpan-appstore` 已永久移除，不再保留第二份副本或兼容软链接。

## 日常二次开发与发布

所有脚本从自身位置推导项目根目录，不依赖旧 `/www/cloudpan-*` 固定路径：

```bash
cd /www/wwwroot/yun.johngko.com

# 1. 校验全部 28 个插件源码、文档、许可说明、自检脚本与符号链接边界
bash scripts/verify-plugins.sh

# 2. 修改插件源码（例如云幕剪辑）
cd private/plugins/yunmu
# 前端源码 frontend/src，构建产物 resources/ 可再生，不进入私有 Git

# 3. 从核心项目根一键完成插件构建、签名发布与 catalog 更新
cd /www/wwwroot/yun.johngko.com
bash start.sh plugin-release yunmu
# 一次发布多个：bash start.sh plugin-release yunmu weather
# 或分步：bash start.sh plugin-build yunmu && bash start.sh plugin-publish yunmu
# 兼容旧入口：bash scripts/release-plugin.sh yunmu

# 4. 私有 Git 提交与离线备份（无 GitHub remote）
cd private/plugins
git add -A && git commit -m "feat(yunmu): ..."
git bundle create ../release/source-backups/cloudpan-extensions-$(date +%Y%m%d).bundle --all
```

私有 `git` 绝不配置 GitHub remote；核心公开仓库只包含核心代码、公开脚本与文档。

## 应用商店与在线安装

- 核心内置官方商店地址：`https://yun.johngko.com/appstore/v1`，内置官方 Ed25519 公钥。
- 本机商店静态目录由 `env.local` 中 `CP_APPSTORE_DIR=/www/wwwroot/yun.johngko.com/private/appstore/public/v1` 指定；核心只暴露 `/appstore/v1/*`，并拒绝直接访问 `/private/`、`/.git/`、`/server/`、`/env.local`、`/cloudpan-*`。
- 其他人从 GitHub 下载 `cloudpan-v2` 后，无需本地插件源码，即可在应用中心从 `yun.johngko.com` 拉取已签名目录并安装/升级 28 个插件。

## 更换服务器迁移步骤

1. 新服务器安装同等运行环境（Go、Node.js/npm、MySQL、必要媒体工具），开放业务端口与 HTTPS 反代。
2. 克隆核心仓库到相同或新的项目目录：`git clone https://github.com/johngko-dev/cloudpan-v2.git /www/wwwroot/yun.johngko.com`。
3. 同步私有目录 `private/`（插件源码、发布工具、商店目录、签名私钥）到新服务器同目录；可排除 `private/plugins/**/node_modules`，首次构建会自动 `npm ci`。保留 `private/appstore/keys` 权限 700、文件 600。
4. 同步 `env.local`、`server/data/`（含 `server/data/apps` 已安装插件、用户文件）以及 MySQL 数据库导入。
5. 更新 `env.local` 中的 `CP_DATA`、`CP_APPSTORE_DIR` 等绝对路径到新根目录；如域名变化，同步更新 `CP_APPSTORE_URL` 与官方公钥分发策略。
6. 安装软件与依赖，构建核心并启动（根目录统一脚本会自动补齐 PATH）：
   ```bash
   cd /www/wwwroot/yun.johngko.com
   bash start.sh software        # 安装 Go/Node/Python/ffmpeg/MySQL 客户端等系统软件
   bash start.sh deps            # 安装核心与私有插件依赖
   bash scripts/verify-plugins.sh
   bash scripts/release-core.sh --check
   bash start.sh build           # 一键构建核心（build.sh 同样委托此命令）
   bash start.sh start
   # 之后插件更新/发布/应用中心同步：bash start.sh pipeline
   ```
7. 验收：公网 `/appstore/v1/catalog.json`、`catalog.sig`、`packages/**` 可下载并验签；应用中心 28 个应用、`yunmu`/`weather` ready；从 GitHub 重新克隆的临时实例能在线安装 `yunmu` 并打开。

## 安全红线

- `private/`、`.git/`、`*.key`、`server/data/`、`env.local` 永不进入公开仓库；核心发布前运行 `scripts/release-core.sh --check`。
- 商店公网只允许 `/appstore/v1/` 下的已签名产物；插件源码、发布脚本、签名私钥、备份均不对公网开放。
- 插件只能作为 CloudPan 应用在 PackageHost 内运行，不能单独运行或独立部署。