#!/usr/bin/env bash
# CloudPan 核心安全发布脚本：先做防泄漏扫描与基础校验，再按需推送 GitHub cloudpan-v2。
# 插件源码/二进制/私钥永不进入本仓库；旧仓库 cloudpan 不触碰。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
MODE="${1:---check}"
fail() { echo "[release-core] BLOCKED: $*" >&2; exit 1; }

echo "[release-core] repo: $ROOT ($(git rev-parse --short HEAD 2>/dev/null || echo no-commit))"

# 1) 禁止路径（已跟踪 + 待提交/未跟踪未忽略）
FORBIDDEN_RE='(^|/)(extensions|cloudpan-extensions|cloudpan-release|backups?|备份)(/|$)|^plugins/|\.cpapp$|\.(key|pem|p12|pfx)$|(^|/)(env\.local|pluginconfig\.key|secret\.key|official-ed25519\.key)$|(^|/)server/data/|(^|/)data/.*\.(db|sqlite3?)$'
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

# 4) 核心基础校验：前端必须可构建、Go 必须可编译/测试
export PATH="/usr/local/go/bin:$PATH"
if [ -d web ] && [ -f web/package.json ]; then
  (cd web && npm run build >/tmp/release-core-web.log 2>&1) || { tail -30 /tmp/release-core-web.log >&2; fail "web build failed"; }
fi
if [ -d server ]; then
  (cd server && go test ./... >/tmp/release-core-gotest.log 2>&1) || { tail -40 /tmp/release-core-gotest.log >&2; fail "go test failed"; }
fi
echo "[release-core] leak scan + build/tests OK"

if [ "$MODE" = "--push" ]; then
  git remote get-url v2 >/dev/null 2>&1 || fail "remote 'v2' not configured"
  # 推送前再次确认目标仓库不是旧 cloudpan
  url="$(git remote get-url v2)"
  case "$url" in *cloudpan-v2*) ;; *) fail "v2 remote must point to cloudpan-v2, got $url" ;; esac
  git push v2 HEAD:main
  echo "[release-core] pushed HEAD to cloudpan-v2 main"
else
  echo "[release-core] check mode complete (use --push to push)"
fi
