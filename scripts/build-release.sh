#!/usr/bin/env bash
# CloudPan 多平台核心发布包构建脚本（公开核心，不包含任何插件源码/插件二进制/私钥）
# 用法: bash scripts/build-release.sh --version v2.1.0 [--out-dir release-artifacts]
# 产物:
#   cloudpan-linux-amd64-vX.Y.Z.tar.gz
#   cloudpan-linux-arm64-vX.Y.Z.tar.gz
#   cloudpan-darwin-amd64-vX.Y.Z.tar.gz
#   cloudpan-darwin-arm64-vX.Y.Z.tar.gz
#   cloudpan-windows-amd64-vX.Y.Z.zip
#   SHA256SUMS
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
VERSION=""
OUT_DIR="$ROOT/release-artifacts"
while [ $# -gt 0 ]; do
    case "$1" in
        --version) shift; [ $# -gt 0 ] || { echo "missing version for --version" >&2; exit 2; }; VERSION="$1" ;;
        --version=*) VERSION="${1#*=}" ;;
        --out-dir) shift; [ $# -gt 0 ] || { echo "missing value for --out-dir" >&2; exit 2; }; OUT_DIR="$1" ;;
        -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
        *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
    shift
done
[ -n "$VERSION" ] || { echo "用法: bash scripts/build-release.sh --version vX.Y.Z" >&2; exit 2; }
case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$' || { echo "版本号格式无效: $VERSION" >&2; exit 2; }
VER="${VERSION#v}"

export PATH="/usr/local/go/bin:/opt/go/bin:/opt/nodejs/22/bin:$PATH"
command -v go >/dev/null 2>&1 || { echo "缺少 go（需要 1.27+）" >&2; exit 1; }
command -v node >/dev/null 2>&1 || { echo "缺少 node（需要 18+）" >&2; exit 1; }
command -v npm >/dev/null 2>&1 || { echo "缺少 npm" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "缺少 python3" >&2; exit 1; }

for required in install.sh install.ps1 env.example deploy/cloudpanctl.sh deploy/cloudpanctl.ps1 deploy/cloudpan.service.tpl deploy/com.johngko.cloudpan.plist.tpl server/go.mod web/package.json; do
    [ -e "$ROOT/$required" ] || { echo "缺少发布所需文件: $required" >&2; exit 1; }
done

echo "[build-release] 版本 $VERSION"
echo "[build-release] 1/4 构建前端"
if [ ! -d web/node_modules ]; then
    (cd web && npm ci --no-audit --no-fund) || { echo "npm ci 失败" >&2; exit 1; }
fi
(cd web && node scripts/check-app-registry.mjs && npm run build) || { echo "前端构建失败" >&2; exit 1; }
rm -rf server/internal/web/dist
cp -R web/dist server/internal/web/dist
touch server/internal/web/dist/.keep

mkdir -p "$OUT_DIR"
TMP="$OUT_DIR/.stage"
rm -rf "$TMP"
mkdir -p "$TMP"

copy_common_unix() {
    local stage="$1"
    cp "$ROOT/install.sh" "$stage/install.sh"
    cp "$ROOT/env.example" "$stage/env.example"
    cp "$ROOT/LICENSE" "$stage/LICENSE" 2>/dev/null || true
    cp "$ROOT/deploy/cloudpanctl.sh" "$stage/cloudpanctl"
    cp "$ROOT/deploy/README-install.txt" "$stage/README-install.txt"
    mkdir -p "$stage/deploy/user/unix" "$stage/deploy/user/windows"
    cp "$ROOT/deploy/cloudpanctl.sh" "$ROOT/deploy/cloudpanctl.ps1" "$ROOT/deploy/cloudpan.service.tpl" "$ROOT/deploy/com.johngko.cloudpan.plist.tpl" "$ROOT/deploy/README-install.txt" "$stage/deploy/"
    cp "$ROOT/deploy/user/unix/"*.sh "$stage/"
    cp "$ROOT/deploy/user/unix/"*.sh "$stage/deploy/user/unix/"
    cp "$ROOT/deploy/user/windows/"* "$stage/deploy/user/windows/"
    chmod 755 "$stage/install.sh" "$stage/cloudpanctl" "$stage/deploy/cloudpanctl.sh" "$stage/"*.sh "$stage/deploy/user/unix/"*.sh
    chmod 755 "$stage/deploy" "$stage/deploy/user" "$stage/deploy/user/unix" "$stage/deploy/user/windows"
    chmod 644 "$stage/env.example" "$stage/README-install.txt" "$stage/deploy/"*.ps1 "$stage/deploy/"*.tpl "$stage/deploy/README-install.txt" "$stage/deploy/user/windows/"* 2>/dev/null || true
}
copy_common_windows() {
    local stage="$1"
    cp "$ROOT/install.ps1" "$stage/install.ps1"
    cp "$ROOT/env.example" "$stage/env.example"
    cp "$ROOT/LICENSE" "$stage/LICENSE" 2>/dev/null || true
    cp "$ROOT/deploy/cloudpanctl.ps1" "$stage/cloudpanctl.ps1"
    cp "$ROOT/deploy/README-install.txt" "$stage/README-install.txt"
    mkdir -p "$stage/deploy/user/unix" "$stage/deploy/user/windows"
    cp "$ROOT/deploy/cloudpanctl.ps1" "$ROOT/deploy/cloudpan.service.tpl" "$ROOT/deploy/com.johngko.cloudpan.plist.tpl" "$ROOT/deploy/README-install.txt" "$stage/deploy/"
    cp "$ROOT/deploy/user/windows/"* "$stage/"
    cp "$ROOT/deploy/user/windows/"* "$stage/deploy/user/windows/"
    cp "$ROOT/deploy/user/unix/"* "$stage/deploy/user/unix/"
    chmod 644 "$stage/README-install.txt" 2>/dev/null || true
}
check_magic() {
    local file="$1" goos="$2"
    local magic
    magic="$(head -c 4 "$file" | od -An -tx1 | tr -d ' \n')"
    case "$goos" in
        linux) [ "$magic" = "7f454c46" ] || { echo "构建产物不是 ELF: $file ($magic)" >&2; exit 1; } ;;
        darwin)
            case "$magic" in cffaedfe|cefaedfe|cafebabe|feedface|feedfacf) ;; *) echo "构建产物不是 Mach-O: $file ($magic)" >&2; exit 1 ;; esac ;;
        windows) case "$magic" in 4d5a*) ;; *) echo "构建产物不是 PE: $file ($magic)" >&2; exit 1 ;; esac ;;
    esac
}
make_zip() {
    local stage="$1" out="$2"
    python3 - "$stage" "$out" <<'PY'
import os, sys, zipfile
stage, out = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for base, dirs, files in os.walk(stage):
        dirs.sort(); files.sort()
        for f in files:
            full = os.path.join(base, f)
            rel = os.path.relpath(full, stage)
            z.write(full, rel)
PY
}

echo "[build-release] 2/4 交叉编译 5 个平台并打包"
TARGETS="linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64"
ASSETS=()
for target in $TARGETS; do
    goos="${target%-*}"; goarch="${target#*-}"
    name="cloudpan-${target}-${VERSION}"
    stage="$TMP/$name"
    mkdir -p "$stage"
    bin="$stage/cloudpan"
    [ "$goos" = "windows" ] && bin="$stage/cloudpan.exe"
    echo "  -> $target"
    (cd server && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=${VER}" -o "$bin" .) || { echo "编译失败: $target" >&2; exit 1; }
    check_magic "$bin" "$goos"
    if [ "$goos" = "windows" ]; then
        copy_common_windows "$stage"
        out="$OUT_DIR/cloudpan-windows-amd64-${VERSION}.zip"
        rm -f "$out"
        make_zip "$stage" "$out"
    else
        copy_common_unix "$stage"
        out="$OUT_DIR/cloudpan-${target}-${VERSION}.tar.gz"
        rm -f "$out"
        tar -czf "$out" -C "$stage" .
    fi
    ASSETS+=("$(basename "$out")")
    echo "     $(basename "$out") $(du -h "$out" | awk '{print $1}')"
done

echo "[build-release] 2.5/4 生成公开源码包（排除私有脚本与凭据）"
python3 - "$ROOT" "$OUT_DIR" "$VERSION" <<'PYSRC'
import os, sys, tarfile
root, out_dir, version = sys.argv[1], sys.argv[2], sys.argv[3]
out = os.path.join(out_dir, f"cloudpan-source-{version}.tar.gz")
prefix = f"cloudpan-source-{version}"
exclude_dirs = {".git", "node_modules", "release-artifacts", "private", "备份", "backups", "backup", "data", "server/data", "web/dist", "web/public/downloads"}
root_private_files = {"start.sh", "build.bat", "start.bat"}
exclude_files_anywhere = {"AGENTS.md", "env.local", ".env", "cloudpan.exe", "cloudpan"}
def skip(path):
    rel = os.path.relpath(path, root).replace(os.sep, "/")
    parts = rel.split("/")
    if any(p in exclude_dirs for p in parts): return True
    if len(parts) == 1 and parts[0] in root_private_files: return True
    if parts[-1] in exclude_files_anywhere: return True
    if parts[-1].endswith((".key", ".pem", ".p12", ".pfx", ".cpapp", ".db", ".sqlite", ".sqlite3")): return True
    if rel.startswith("server/internal/web/dist/") and parts[-1] != ".keep": return True
    return False
with tarfile.open(out, "w:gz") as tar:
    for base, dirs, files in os.walk(root):
        dirs[:] = sorted(d for d in dirs if not skip(os.path.join(base, d)))
        for f in sorted(files):
            full = os.path.join(base, f)
            if skip(full): continue
            rel = os.path.relpath(full, root).replace(os.sep, "/")
            ti = tar.gettarinfo(full, arcname=os.path.join(prefix, rel))
            ti.uid = ti.gid = 0; ti.uname = ti.gname = "root"
            with open(full, "rb") as fp: tar.addfile(ti, fp)
PYSRC
ASSETS+=("cloudpan-source-${VERSION}.tar.gz")
echo "     cloudpan-source-${VERSION}.tar.gz $(du -h "$OUT_DIR/cloudpan-source-${VERSION}.tar.gz" | awk '{print $1}')"

echo "[build-release] 3/4 生成 SHA256SUMS"
rm -f "$OUT_DIR/SHA256SUMS"
(
    cd "$OUT_DIR"
    for f in "${ASSETS[@]}"; do
        sha256sum "$f"
    done > SHA256SUMS
)

echo "[build-release] 4/4 清理并输出结果"
rm -rf "$TMP"
(cd "$OUT_DIR" && cat SHA256SUMS)
echo "[build-release] 完成，产物目录: $OUT_DIR"
total="$(du -sh "$OUT_DIR" | awk '{print $1}')"
echo "[build-release] 合计: $total（5 个平台包 + 源码包 + SHA256SUMS）"