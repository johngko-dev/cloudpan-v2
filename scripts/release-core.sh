#!/usr/bin/env bash
# CloudPan 核心安全发布脚本：
#   bash scripts/release-core.sh --check                 防泄漏扫描 + 前端类型检查/构建 + Go 测试
#   bash scripts/release-core.sh --push                  check 后推送当前 HEAD 到 cloudpan-v2 main
#   bash scripts/release-core.sh --release 2.0.1         额外构建 Linux 核心发布包 release-artifacts/cloudpan-linux-amd64-v2.0.1.tar.gz
#   bash scripts/release-core.sh --release 2.0.1 --push  构建发布包 + 推送 main + 推送 tag v2.0.1（仍需把发布包上传到对应 GitHub Release）
# 插件源码/二进制/私钥永不进入本仓库；旧仓库 cloudpan 不触碰。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
PUSH=0
RELEASE_VER=""
while [ $# -gt 0 ]; do
  case "$1" in
    --check) ;;
    --push) PUSH=1 ;;
    --release) shift; [ $# -gt 0 ] || { echo "missing version for --release" >&2; exit 2; }; RELEASE_VER="${1#v}" ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
  shift
done
fail() { echo "[release-core] BLOCKED: $*" >&2; exit 1; }

echo "[release-core] repo: $ROOT ($(git rev-parse --short HEAD 2>/dev/null || echo no-commit))"

# 1) 禁止路径（已跟踪 + 待提交/未跟踪未忽略）
FORBIDDEN_RE='(^|/)(private|extensions|cloudpan-extensions|cloudpan-release|cloudpan-appstore|backups?|备份)(/|$)|^plugins/|\.cpapp$|\.(key|pem|p12|pfx)$|(^|/)(env\.local|pluginconfig\.key|secret\.key|official-ed25519\.key)$|(^|/)server/data/|(^|/)data/.*\.(db|sqlite3?)$'
TRACKED_FORBIDDEN="$(git ls-files | grep -E "$FORBIDDEN_RE" || true)"
UNTRACKED_FORBIDDEN="$(git status --porcelain --untracked-files=all | awk '{print $2}' | grep -E "$FORBIDDEN_RE" || true)"
[ -z "$TRACKED_FORBIDDEN" ] || fail "tracked forbidden paths:\n$TRACKED_FORBIDDEN"
[ -z "$UNTRACKED_FORBIDDEN" ] || fail "untracked forbidden paths present (remove/ignore before release):\n$UNTRACKED_FORBIDDEN"

# 2) 已跟踪文件中不允许出现 ELF/Mach-O/PE 可执行插件二进制（核心源码仓库只留源码/文本资源）
while IFS= read -r f; do
  [ -f "$f" ] || continue
  magic="$(head -c 4 "$f" | od -An -tx1 | tr -d ' \n')"
  case "$magic" in
    7f454c46|feedface|feedfacf|cffaedfe|cefaedfe|4d5a*)
      # 允许 Web 端 wasm 静态资源（0061736d），禁止原生可执行文件
      fail "native binary detected in tracked files: $f ($magic)" ;;
  esac
done < <(git ls-files)

# 3) 凭据/私钥内容扫描（仅扫描已跟踪且非二进制文本）
git grep -I -n -E 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}' -- . \
  && fail "private key or GitHub token pattern found in tracked files" || true

# 4) 核心基础校验：前端类型检查/构建、Go 编译/测试（任何一项失败都阻断发布）
export PATH="/usr/local/go/bin:$PATH"
if [ -d web ] && [ -f web/package.json ]; then
  (cd web && npm run typecheck >/tmp/release-core-typecheck.log 2>&1) || { tail -40 /tmp/release-core-typecheck.log >&2; fail "web typecheck failed"; }
  (cd web && npm run build >/tmp/release-core-web.log 2>&1) || { tail -30 /tmp/release-core-web.log >&2; fail "web build failed"; }
fi
if [ -d server ]; then
  (cd server && go test ./... >/tmp/release-core-gotest.log 2>&1) || { tail -40 /tmp/release-core-gotest.log >&2; fail "go test failed"; }
fi
echo "[release-core] leak scan + build/tests OK"

# 5) 可选：构建核心发布包（供 GitHub Release 资产与核心在线升级器下载）
if [ -n "$RELEASE_VER" ]; then
  mkdir -p release-artifacts
  rm -rf release-artifacts/.tmp
  mkdir -p release-artifacts/.tmp
  # 嵌入最新前端 dist
  rm -rf server/internal/web/dist
  cp -r web/dist server/internal/web/dist
  touch server/internal/web/dist/.keep
  (cd server && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=$RELEASE_VER" -o ../release-artifacts/.tmp/cloudpan .) \
    || fail "release binary build failed"
  magic="$(head -c 4 release-artifacts/.tmp/cloudpan | od -An -tx1 | tr -d ' \n')"
  [ "$magic" = "7f454c46" ] || fail "release binary is not an ELF executable"
  OUT="release-artifacts/cloudpan-linux-amd64-v${RELEASE_VER}.tar.gz"
  rm -f "$OUT"
  tar -czf "$OUT" -C release-artifacts/.tmp cloudpan
  rm -rf release-artifacts/.tmp
  echo "[release-core] release bundle: $OUT ($(du -h "$OUT" | awk '{print $1}'))"
  echo "[release-core] sha256: $(sha256sum "$OUT" | awk '{print $1}')"
  echo "[release-core] upload this asset to GitHub Release v${RELEASE_VER}; core updater downloads it for online upgrades"
fi

# 6) 可选：推送 GitHub
if [ "$PUSH" = "1" ]; then
  git diff --quiet && git diff --cached --quiet || fail "working tree has uncommitted changes; commit before pushing"
  PUSH_REMOTE=""
  for r in origin v2; do
    url="$(git remote get-url "$r" 2>/dev/null || true)"
    case "$url" in *cloudpan-v2*) PUSH_REMOTE="$r"; break ;; esac
  done
  [ -n "$PUSH_REMOTE" ] || fail "no remote pointing to cloudpan-v2 (set origin or v2 to https://github.com/johngko-dev/cloudpan-v2.git)"
  git push "$PUSH_REMOTE" HEAD:main
  echo "[release-core] pushed HEAD to cloudpan-v2 main via remote '$PUSH_REMOTE'"
  if [ -n "$RELEASE_VER" ]; then
    tag="v${RELEASE_VER}"
    if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
      [ "$(git rev-list -n1 "$tag")" = "$(git rev-parse HEAD)" ] || fail "tag $tag already exists and does not point to HEAD"
    else
      git tag -a "$tag" -m "CloudPan v${RELEASE_VER}"
    fi
    git push "$PUSH_REMOTE" "refs/tags/$tag"
    echo "[release-core] pushed tag $tag"
  fi
else
  echo "[release-core] push skipped (use --push; release mode bundles asset locally)"
fi
