#!/usr/bin/env bash
# CloudPan 公开升级脚本：从 GitHub Release 下载当前系统最新核心包并替换二进制，保留 env.local / 数据 / 站点文件。
set -euo pipefail
cd "$(dirname "$0")"
DIR="$(pwd)"
OWNER="${CP_GH_OWNER:-johngko-dev}"
REPO="${CP_GH_REPO:-cloudpan-v2}"
API="https://api.github.com/repos/${OWNER}/${REPO}/releases/latest"
case "$(uname -s)" in Linux) os=linux ;; Darwin) os=darwin ;; *) echo "不支持的系统: $(uname -s)" >&2; exit 1 ;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "不支持的架构: $(uname -m)" >&2; exit 1 ;; esac
echo "[upgrade] 查询最新版本：$API"
TMP="$(mktemp -d /tmp/cloudpan-upgrade.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
AUTH=()
[ -n "${GH_TOKEN:-}" ] && AUTH=(-H "Authorization: Bearer ${GH_TOKEN}")
if command -v curl >/dev/null 2>&1; then
  json="$(curl -fsSL "${AUTH[@]}" "$API")"
else
  json="$(python3 -c 'import sys,urllib.request; print(urllib.request.urlopen(sys.argv[1]).read().decode())' "$API")"
fi
TAG="$(printf '%s' "$json" | python3 -c 'import sys,json; print(json.load(sys.stdin)["tag_name"])')"
ASSET="cloudpan-${os}-${arch}-${TAG}.tar.gz"
URL="$(printf '%s' "$json" | ASSET="$ASSET" python3 -c 'import sys,json,os; d=json.load(sys.stdin); a=[x for x in d["assets"] if x["name"]==os.environ["ASSET"]]; print(a[0]["browser_download_url"] if a else "")')"
SUMURL="$(printf '%s' "$json" | python3 -c 'import sys,json; d=json.load(sys.stdin); a=[x for x in d["assets"] if x["name"]=="SHA256SUMS"]; print(a[0]["browser_download_url"] if a else "")')"
[ -n "$URL" ] && [ -n "$SUMURL" ] || { echo "[upgrade] Release $TAG 中没有 $ASSET 或 SHA256SUMS" >&2; exit 1; }
echo "[upgrade] 下载 $TAG（$ASSET）"
curl -fsSL "$URL" -o "$TMP/$ASSET"
curl -fsSL "$SUMURL" -o "$TMP/SHA256SUMS"
(cd "$TMP" && grep "  ${ASSET}$" SHA256SUMS | sha256sum -c -) || { echo "[upgrade] SHA256 校验失败" >&2; exit 1; }
mkdir -p "$TMP/new"
tar -xzf "$TMP/$ASSET" -C "$TMP/new"
[ -f "$TMP/new/cloudpan" ] || { echo "[upgrade] 新包内缺少 cloudpan 二进制" >&2; exit 1; }
[ -f ./cloudpanctl ] && ./cloudpanctl stop || true
if [ -f "$DIR/cloudpan" ]; then
  mkdir -p "$DIR/backups"
  cp -p "$DIR/cloudpan" "$DIR/backups/cloudpan.$(date +%Y%m%d%H%M%S).bak"
fi
cp -f "$TMP/new/cloudpan" "$DIR/cloudpan"
chmod 755 "$DIR/cloudpan" "$DIR/cloudpanctl" 2>/dev/null || true
# 同步随包发布的公开管理脚本（不覆盖 env.local / 数据目录）
for f in cloudpanctl start.sh stop.sh restart.sh status.sh logs.sh upgrade.sh README-install.txt; do
  [ -f "$TMP/new/$f" ] && [ "$f" != "cloudpan" ] && cp -f "$TMP/new/$f" "$DIR/$f" || true
done
chmod 755 "$DIR"/*.sh "$DIR/cloudpanctl" 2>/dev/null || true
if [ -f "$DIR/cloudpanctl" ]; then ./cloudpanctl start; else echo "[upgrade] 已替换二进制，请手动启动服务"; fi
echo "[upgrade] 已升级到 $TAG"
