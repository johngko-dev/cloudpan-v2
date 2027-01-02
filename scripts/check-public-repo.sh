#!/usr/bin/env bash
# 公开仓库与发布包防泄漏门禁：禁止作者私有脚本、插件源码/凭据、代理口令进入 Git 跟踪。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
fail=0
bad() { echo "[check-public-repo] 失败: $*" >&2; fail=1; }

if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    for f in start.sh build.bat start.bat AGENTS.md env.local; do
        if git ls-files --error-unmatch "$f" >/dev/null 2>&1; then bad "禁止跟踪 $f（作者私有/应由 deploy/user 提供公开模板）"; fi
    done
    if git ls-files | grep -Eq '(^|/)(private|plugins|cloudpan-appstore|release-artifacts|ops)(/|$)'; then bad "检测到私有目录或私有运维脚本被 Git 跟踪"; fi
    if git ls-files | grep -Eq '(^|/)motherlicense(/|$)'; then bad "检测到母程序专属代码注入目录被 Git 跟踪（源码只允许在 private/mother/）"; fi
    if git ls-files | grep -Eq '^web/public/downloads/'; then bad "检测到官方下载中心页面/安装包进入公开仓库（应迁入母程序 private/downloads）"; fi
    if git ls-files | grep -Eq '^storage/'; then bad "检测到运行期用户存储目录 storage/ 被 Git 跟踪"; fi
    if git ls-files | grep -Eq '\.(cpapp|key|pem|p12|pfx)$'; then bad "检测到插件包或密钥文件被 Git 跟踪"; fi
fi

leak_hits=/tmp/cp_public_leak_hits
rm -f "$leak_hits"
# 仅使用通用模式检测“带账号口令的代理 URL / IP:端口”，不得在公开脚本中写入任何真实代理地址或凭据。
LEAK_PATTERN='https?://[^/[:space:]@]+:[^@[:space:]]+@|([0-9]{1,3}\.){3}[0-9]{1,3}:[0-9]{4,5}'
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    # 只扫描 Git 跟踪的文件：作者私有 start.sh 等未跟踪文件不参与公开仓库门禁。
    while IFS= read -r -d '' f; do
        [ -f "$f" ] || continue
        grep -InaE "$LEAK_PATTERN" "$f" 2>/dev/null | grep -Ev '127\.0\.0\.1|0\.0\.0\.0|localhost|example\.com|192\.168\.|(^|[^0-9])10\.|172\.(1[6-9]|2[0-9]|3[01])\.' >>"$leak_hits" || true
    done < <(git ls-files -z)
else
    grep -RIna --exclude-dir=.git --exclude-dir=node_modules --exclude-dir=dist --exclude-dir=release-artifacts \
        -E "$LEAK_PATTERN" . 2>/dev/null | grep -Ev '127\.0\.0\.1|0\.0\.0\.0|localhost|example\.com|192\.168\.|(^|[^0-9])10\.|172\.(1[6-9]|2[0-9]|3[01])\.' >"$leak_hits" || true
fi
if [ -s "$leak_hits" ]; then
    cat "$leak_hits" >&2
    bad "检测到疑似代理地址/凭据字符串进入公开文件"
fi
rm -f "$leak_hits"

for f in deploy/user/unix/start.sh deploy/user/unix/stop.sh deploy/user/unix/restart.sh deploy/user/unix/status.sh deploy/user/unix/logs.sh deploy/user/unix/upgrade.sh \
         deploy/user/windows/start.bat deploy/user/windows/stop.bat deploy/user/windows/restart.bat deploy/user/windows/status.bat deploy/user/windows/logs.bat deploy/user/windows/install.bat deploy/user/windows/upgrade.bat; do
    [ -s "$f" ] || bad "缺少公开管理脚本 $f"
done
# 公开版必须保留系统更新入口（按部署形态区分二进制/源码），且不得含母程序静态商店/下载中心托管
grep -q 'update/check' server/internal/handler/router.go || bad "公开版缺少系统更新路由"
grep -q 'func RegisterStoreStatic' server/internal/handler/appstore.go || bad "缺少商店静态托管实现"
grep -q 'IsOfficial()' server/internal/handler/router.go || bad "商店静态托管缺少官方版门控"
[ "$fail" = "0" ] || exit 1
echo "[check-public-repo] OK：公开仓库未包含私有脚本、插件源码或代理凭据"
