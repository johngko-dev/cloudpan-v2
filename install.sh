#!/usr/bin/env bash
# CloudPan 一键在线安装脚本（Linux / macOS）
#   # 二进制版（默认，无需 Go/Node）
#   curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash
#   # 源码版（自动安装依赖并构建）
#   curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash -s -- --source
#   # 指定版本
#   curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash -s -- --version v2.1.0
#
# 也可下载 Release 压缩包后，在包目录内执行 bash install.sh 本地安装二进制版。
# 应用中心插件始终从 https://yun.johngko.com/appstore/v1 下载并与核心分开分发。
set -euo pipefail

REPO="johngko-dev/cloudpan-v2"
STORE_URL="https://yun.johngko.com/appstore/v1"
MODE="binary"
VERSION="latest"
INSTALL_DIR=""
PORT="18322"
ADMIN_USER="admin"
ADMIN_PASSWORD=""
NO_START=0
SCRIPT_DIR=""
if [ -n "${BASH_SOURCE:-}" ]; then
    _src="${BASH_SOURCE[0]}"
    if [ -f "$_src" ]; then
        SCRIPT_DIR="$(cd "$(dirname "$_src")" && pwd)"
    fi
fi

say() { printf '[CloudPan] %s\n' "$*"; }
warn() { printf '[CloudPan] 提示: %s\n' "$*" >&2; }
die() { printf '[CloudPan] 错误: %s\n' "$*" >&2; exit 1; }
usage() {
    cat <<'EOF'
CloudPan 一键安装脚本（Linux / macOS）
用法: bash install.sh [选项]   或   curl -fsSL .../install.sh | bash -s -- [选项]

选项:
  --binary                安装预编译二进制版（默认）
  --source                安装源码版（自动安装 Go/Node 依赖并构建）
  --version <vX.Y.Z>      指定版本（默认 latest 最新 Release）
  --dir <路径>            指定安装目录
  --port <端口>           监听端口（默认 18322）
  --admin-user <用户名>   管理员用户名（默认 admin，仅首次初始化生效）
  --admin-password <密码> 管理员密码（至少 8 位；不传则随机生成并只在输出中显示一次）
  --no-start              仅安装文件与配置，不注册/启动服务
  --help                  显示本帮助

应用中心固定地址: https://yun.johngko.com/appstore/v1
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --binary) MODE="binary" ;;
        --source) MODE="source" ;;
        --version) shift; [ $# -gt 0 ] || die "--version 缺少参数"; VERSION="$1" ;;
        --version=*) VERSION="${1#*=}" ;;
        --dir) shift; [ $# -gt 0 ] || die "--dir 缺少参数"; INSTALL_DIR="$1" ;;
        --dir=*) INSTALL_DIR="${1#*=}" ;;
        --port) shift; [ $# -gt 0 ] || die "--port 缺少参数"; PORT="$1" ;;
        --port=*) PORT="${1#*=}" ;;
        --admin-user) shift; [ $# -gt 0 ] || die "--admin-user 缺少参数"; ADMIN_USER="$1" ;;
        --admin-user=*) ADMIN_USER="${1#*=}" ;;
        --admin-password) shift; [ $# -gt 0 ] || die "--admin-password 缺少参数"; ADMIN_PASSWORD="$1" ;;
        --admin-password=*) ADMIN_PASSWORD="${1#*=}" ;;
        --no-start) NO_START=1 ;;
        -h|--help) usage; exit 0 ;;
        *) die "未知参数: $1（--help 查看用法）" ;;
    esac
    shift
done

case "$PORT" in ''|*[!0-9]*) die "端口必须为数字: $PORT" ;; esac
[ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || die "端口超出范围: $PORT"
case "$ADMIN_USER" in ''|*[!a-zA-Z0-9_-]*) die "管理员用户名只允许字母/数字/下划线/短横线" ;; esac
if [ -n "$ADMIN_PASSWORD" ] && [ "${#ADMIN_PASSWORD}" -lt 8 ]; then
    die "管理员密码至少 8 位"
fi
case "$INSTALL_DIR" in *" "*) die "安装目录不能包含空格: $INSTALL_DIR" ;; esac

need_cmd() { command -v "$1" >/dev/null 2>&1 || die "缺少命令 $1，请先安装后再执行"; }
need_cmd uname
need_cmd tar
need_cmd curl

OS_RAW="$(uname -s 2>/dev/null || true)"
case "$OS_RAW" in
    Linux) TARGET_OS="linux" ;;
    Darwin) TARGET_OS="darwin" ;;
    *) die "仅支持 Linux / macOS，当前系统: $OS_RAW" ;;
esac
ARCH_RAW="$(uname -m 2>/dev/null || true)"
case "$ARCH_RAW" in
    x86_64|amd64) TARGET_ARCH="amd64" ;;
    arm64|aarch64) TARGET_ARCH="arm64" ;;
    *) die "不支持的 CPU 架构: $ARCH_RAW" ;;
esac
case "$TARGET_OS-$TARGET_ARCH" in
    linux-amd64|linux-arm64|darwin-amd64|darwin-arm64) ;;
    *) die "当前平台 $TARGET_OS-$TARGET_ARCH 暂无可用的二进制发布包，可使用 --source 源码安装" ;;
esac

IS_ROOT=0
[ "$(id -u 2>/dev/null || echo 1)" = "0" ] && IS_ROOT=1

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/cloudpan-install.XXXXXX")"
cleanup() { rm -rf "$TMP_DIR"; }
trap cleanup EXIT INT TERM

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        die "缺少 sha256sum/shasum，无法校验下载完整性"
    fi
}

gen_pass() {
    if command -v openssl >/dev/null 2>&1; then
        openssl rand -hex 8
    else
        LC_ALL=C tr -dc 'A-Za-z0-9' < /dev/urandom | dd bs=1 count=16 2>/dev/null || true
    fi
}

resolve_version() {
    if [ "$VERSION" = "latest" ] || [ -z "$VERSION" ]; then
        local tag=""
        # 本地发布包（解压后的 Release 压缩包 / 源码包）优先读取包内 VERSION，避免把本地旧包误装成最新版
        if [ -n "$SCRIPT_DIR" ] && [ -f "$SCRIPT_DIR/VERSION" ]; then
            tag="$(head -n 1 "$SCRIPT_DIR/VERSION" 2>/dev/null | tr -d '\r' | tr -d '[:space:]')"
            case "$tag" in v[0-9]*.[0-9]*.[0-9]*) ;; *) die "本地发布包 VERSION 文件内容无效: $SCRIPT_DIR/VERSION" ;; esac
        fi
        # 兼容没有 VERSION 文件的旧发布包：尝试从目录名 cloudpan-<os>-<arch>-vX.Y.Z 识别版本
        if [ -z "$tag" ] && [ -n "$SCRIPT_DIR" ]; then
            tag="$(basename "$SCRIPT_DIR" | sed -nE 's/^cloudpan-[a-z0-9-]+-(v[0-9]+\.[0-9]+\.[0-9]+[-.0-9A-Za-z]*)$/\1/p')"
        fi
        if [ -z "$tag" ]; then
            # 在线安装：仓库还有 render-helper 等非核心 Release，/releases/latest 可能指向 helper-v*；
            # 从 releases.atom 中筛选最新的 vX.Y.Z 核心发布标签。
            local feed
            feed="$(curl -fsSL --retry 3 --max-time 30 "https://github.com/$REPO/releases.atom" 2>/dev/null || true)"
            tag="$(printf '%s' "$feed" | grep -oE '/releases/tag/[^"<]+' | sed 's#.*/releases/tag/##' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$' | head -1 || true)"
        fi
        [ -n "$tag" ] || die "无法解析最新核心 Release 版本（可检查网络或使用 --version vX.Y.Z 指定）"
        VERSION="$tag"
    fi
    case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
    printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$' || die "版本号格式无效: $VERSION"
}

download() {
    local url="$1" out="$2"
    curl -fsSL --retry 3 --retry-delay 2 --max-time 600 "$url" -o "$out" || die "下载失败: $url"
}

verify_checksum() {
    local file="$1" sums="$2" name="$3" expected actual
    expected="$(awk -v n="$name" '$2==n {print $1}' "$sums" | head -1)"
    [ -n "$expected" ] || die "SHA256SUMS 中没有 $name 的校验值"
    actual="$(sha256_of "$file")"
    [ "$(printf '%s' "$actual" | tr 'A-F' 'a-f')" = "$(printf '%s' "$expected" | tr 'A-F' 'a-f')" ] || die "文件校验失败: $name（可能下载损坏）"
    say "完整性校验通过: $name"
}

wait_health() {
    local port="$1" expected="${2:-}" i code body
    i=0
    while [ "$i" -lt 60 ]; do
        body="$(curl -s --max-time 2 "http://127.0.0.1:${port}/api/site/public" 2>/dev/null || true)"
        code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 2 "http://127.0.0.1:${port}/api/site/public" 2>/dev/null || echo 000)"
        if [ "$code" = "200" ]; then
            if [ -z "$expected" ] || printf '%s' "$body" | grep -Fq "\"version\":\"${expected}\""; then
                return 0
            fi
        fi
        sleep 1
        i=$((i + 1))
    done
    return 1
}

write_env_local() {
    local env_file="$1" data_dir="$2" pw="$3"
    umask 077
    cat > "$env_file" <<EOF
# CloudPan 运行配置（由一键安装脚本自动生成；含管理员初始密码，请勿泄露/提交到 Git）
# 仅首次初始化建库时读取 CP_ADMIN_USER / CP_ADMIN_PASSWORD，之后修改请使用管理后台或 cloudpan reset-admin
CP_PORT=$PORT
CP_DATA=$data_dir
CP_DB=sqlite
CP_PUBLIC_URL=
CP_EDITION=community
CP_APPSTORE_URL=$STORE_URL
CP_ADMIN_USER=$ADMIN_USER
CP_ADMIN_PASSWORD=$pw
EOF
    chmod 600 "$env_file" 2>/dev/null || true
}

print_summary() {
    local mode="$1" pw="$2" dir="$3" ctl="$4"
    echo
    say "================ 安装完成 ================"
    say "版本: $VERSION  模式: $mode"
    say "访问地址: http://127.0.0.1:$PORT/"
    say "管理员账号: $ADMIN_USER"
    if [ -n "$pw" ]; then
        say "管理员初始密码: $pw  （只在本次输出显示一次，请立即登录修改；也保存在 env.local）"
    else
        say "管理员密码: 使用你设置的密码（env.local 中保存）"
    fi
    say "安装目录: $dir"
    say "配置文件: $dir/env.local（权限 600）"
    say "数据目录: $(grep '^CP_DATA=' "$dir/env.local" | head -1 | cut -d= -f2-)"
    say "应用中心: $STORE_URL（官方签名插件，按需在线安装）"
    if [ "$NO_START" = "0" ]; then
        say "管理命令: $ctl status | logs | restart | stop | uninstall [--purge]"
    else
        say "本次使用 --no-start，稍后启动命令见上方提示。"
    fi
    say "========================================="
}

ensure_not_installed() {
    local dir="$1"
    if [ -f "$dir/env.local" ] || [ -d "$dir/data" ] || [ -f "$dir/server/data" ]; then
        die "检测到已有 CloudPan 安装或数据目录: $dir（为避免覆盖数据已中止；升级请使用管理后台在线更新或 cloudpanctl upgrade，卸载请用 cloudpanctl uninstall）"
    fi
}

# ==================== 二进制版 ====================
install_binary() {
    local asset="cloudpan-${TARGET_OS}-${TARGET_ARCH}-${VERSION}.tar.gz"
    local src_dir="$TMP_DIR/pkg"
    if [ -n "$SCRIPT_DIR" ] && { [ -f "$SCRIPT_DIR/cloudpan" ] || [ -f "$SCRIPT_DIR/cloudpan.exe" ]; }; then
        say "使用本地二进制包目录: $SCRIPT_DIR"
        src_dir="$SCRIPT_DIR"
    else
        say "下载CloudPan二进制发布包 $VERSION ($TARGET_OS-$TARGET_ARCH)..."
        mkdir -p "$src_dir"
        download "https://github.com/$REPO/releases/download/$VERSION/$asset" "$TMP_DIR/$asset"
        download "https://github.com/$REPO/releases/download/$VERSION/SHA256SUMS" "$TMP_DIR/SHA256SUMS"
        verify_checksum "$TMP_DIR/$asset" "$TMP_DIR/SHA256SUMS" "$asset"
        tar -xzf "$TMP_DIR/$asset" -C "$src_dir"
    fi
    [ -f "$src_dir/cloudpan" ] || die "发布包中缺少 cloudpan 可执行文件"

    if [ -z "$INSTALL_DIR" ]; then
        if [ "$IS_ROOT" = "1" ]; then
            [ "$TARGET_OS" = "darwin" ] && INSTALL_DIR="/usr/local/cloudpan" || INSTALL_DIR="/opt/cloudpan"
        else
            [ "$TARGET_OS" = "darwin" ] && INSTALL_DIR="$HOME/Library/Application Support/CloudPan" || INSTALL_DIR="$HOME/.local/share/cloudpan"
        fi
    fi
    ensure_not_installed "$INSTALL_DIR"
    case "$INSTALL_DIR" in *" "*) die "安装目录不能包含空格: $INSTALL_DIR" ;; esac

    mkdir -p "$INSTALL_DIR" "$INSTALL_DIR/data" "$INSTALL_DIR/logs"
    install -m 755 "$src_dir/cloudpan" "$INSTALL_DIR/cloudpan"
    [ -f "$src_dir/cloudpanctl" ] && install -m 755 "$src_dir/cloudpanctl" "$INSTALL_DIR/cloudpanctl" || true
    [ -f "$src_dir/env.example" ] && install -m 644 "$src_dir/env.example" "$INSTALL_DIR/env.example" || true
    [ -f "$src_dir/LICENSE" ] && install -m 644 "$src_dir/LICENSE" "$INSTALL_DIR/LICENSE" || true
    [ -f "$src_dir/README-install.txt" ] && install -m 644 "$src_dir/README-install.txt" "$INSTALL_DIR/README-install.txt" || true
    [ -f "$src_dir/VERSION" ] && install -m 644 "$src_dir/VERSION" "$INSTALL_DIR/VERSION" || true
    # 安装目录自带与发布包一致的启动/停止/状态等公开管理脚本（与 Windows 安装目录保持一致）
    for helper in start.sh stop.sh restart.sh status.sh logs.sh upgrade.sh; do
        if [ -f "$src_dir/$helper" ]; then
            install -m 755 "$src_dir/$helper" "$INSTALL_DIR/$helper"
        elif [ -f "$src_dir/deploy/user/unix/$helper" ]; then
            install -m 755 "$src_dir/deploy/user/unix/$helper" "$INSTALL_DIR/$helper"
        fi
    done
    if [ -d "$src_dir/deploy" ]; then
        rm -rf "$INSTALL_DIR/deploy"
        cp -R "$src_dir/deploy" "$INSTALL_DIR/deploy"
    fi
    # 本地仓库/目录直接安装时，若包内没有脚本，从脚本旁边补齐
    if [ ! -x "$INSTALL_DIR/cloudpanctl" ] && [ -n "$SCRIPT_DIR" ] && [ -f "$SCRIPT_DIR/cloudpanctl" ]; then
        install -m 755 "$SCRIPT_DIR/cloudpanctl" "$INSTALL_DIR/cloudpanctl"
    fi
    [ -x "$INSTALL_DIR/cloudpanctl" ] || die "安装包缺少 cloudpanctl 管理脚本"

    local pw="$ADMIN_PASSWORD"
    local generated=0
    if [ -z "$pw" ]; then
        pw="$(gen_pass)"
        [ -n "$pw" ] || die "随机密码生成失败，请通过 --admin-password 指定至少 8 位密码"
        generated=1
    fi
    write_env_local "$INSTALL_DIR/env.local" "$INSTALL_DIR/data" "$pw"
    cat > "$INSTALL_DIR/cloudpan.meta" <<EOF
MODE=binary
VERSION=$VERSION
INSTALL_ROOT=$INSTALL_DIR
LOG=$INSTALL_DIR/logs/cloudpan.log
EOF
    chmod 644 "$INSTALL_DIR/cloudpan.meta"

    if [ "$TARGET_OS" = "darwin" ]; then
        xattr -dr com.apple.quarantine "$INSTALL_DIR" 2>/dev/null || true
    fi
    if [ "$NO_START" = "1" ]; then
        say "已写入文件与配置，未启动服务。启动方式: $INSTALL_DIR/cloudpanctl start"
        print_summary "binary" "$pw" "$INSTALL_DIR" "$INSTALL_DIR/cloudpanctl"
        return 0
    fi

    if [ "$TARGET_OS" = "linux" ] && [ "$IS_ROOT" = "1" ] && command -v systemctl >/dev/null 2>&1; then
        if [ -f /etc/systemd/system/cloudpan.service ] && ! grep -Fq "$INSTALL_DIR" /etc/systemd/system/cloudpan.service; then
            die "系统已存在其他 CloudPan 的 systemd 服务（/etc/systemd/system/cloudpan.service），为避免冲突已中止；可指定 --no-start 手动启动"
        fi
        mkdir -p /var/log/cloudpan
        touch /var/log/cloudpan/cloudpan.log
        chmod 600 /var/log/cloudpan/cloudpan.log
        [ -f "$INSTALL_DIR/deploy/cloudpan.service.tpl" ] || die "安装包缺少 deploy/cloudpan.service.tpl"
        sed -e "s|__DIR__|$INSTALL_DIR|g" -e "s|__LOG__|/var/log/cloudpan/cloudpan.log|g" \
            "$INSTALL_DIR/deploy/cloudpan.service.tpl" > /etc/systemd/system/cloudpan.service
        chmod 644 /etc/systemd/system/cloudpan.service
        systemctl daemon-reload
        systemctl enable --now cloudpan.service
        ln -sf "$INSTALL_DIR/cloudpanctl" /usr/local/bin/cloudpanctl
        CTL_CMD="cloudpanctl"
    elif [ "$TARGET_OS" = "darwin" ]; then
        setup_macos_service "$INSTALL_DIR/cloudpan" "$INSTALL_DIR" "$INSTALL_DIR/logs/cloudpan.log" "$INSTALL_DIR/env.local"
        mkdir -p "$HOME/.local/bin"
        ln -sf "$INSTALL_DIR/cloudpanctl" "$HOME/.local/bin/cloudpanctl"
        CTL_CMD="$HOME/.local/bin/cloudpanctl"
    else
        # Linux 非 root 或没有 systemd：后台进程 + cloudpanctl 管理
        "$INSTALL_DIR/cloudpanctl" start
        mkdir -p "$HOME/.local/bin"
        ln -sf "$INSTALL_DIR/cloudpanctl" "$HOME/.local/bin/cloudpanctl"
        CTL_CMD="$HOME/.local/bin/cloudpanctl"
    fi

    if wait_health "$PORT" "${VERSION#v}"; then
        say "服务健康检查通过"
    else
        warn "健康检查超时，最近日志："
        if [ -f /var/log/cloudpan/cloudpan.log ] && [ "$TARGET_OS" = "linux" ] && [ "$IS_ROOT" = "1" ]; then
            tail -n 30 /var/log/cloudpan/cloudpan.log >&2 || true
        else
            tail -n 30 "$INSTALL_DIR/logs/cloudpan.log" >&2 || true
        fi
        die "服务启动失败，请检查上方日志"
    fi
    if [ "$generated" != "1" ] || [ -n "$ADMIN_PASSWORD" ]; then pw=""; fi
    print_summary "binary" "$pw" "$INSTALL_DIR" "$CTL_CMD"
}

setup_macos_service() {
    local exec_path="$1" work_dir="$2" log_file="$3" env_file="${4:-}"
    local dir; dir="$(dirname "$log_file")"
    mkdir -p "$dir" "$work_dir"
    touch "$log_file" && chmod 600 "$log_file" 2>/dev/null || true
    [ -n "$env_file" ] || env_file="$work_dir/env.local"
    local runner="$work_dir/cloudpan-run.sh"
    cat > "$runner" <<EOF
#!/bin/bash
set -e
DIR="$work_dir"
ENV_FILE="$env_file"
if [ -f "\$ENV_FILE" ]; then
    while IFS='=' read -r k v || [ -n "\$k" ]; do
        case "\$k" in ''|\\#*) continue ;; esac
        export "\$k=\$v"
    done < "\$ENV_FILE"
fi
cd "$work_dir"
exec "$exec_path" "\$@"
EOF
    chmod 755 "$runner"
    local tmpl="$INSTALL_DIR/deploy/com.johngko.cloudpan.plist.tpl"
    [ -f "$tmpl" ] || tmpl="$(dirname "$0")/deploy/com.johngko.cloudpan.plist.tpl"
    [ -f "$tmpl" ] || die "缺少 launchd 模板 deploy/com.johngko.cloudpan.plist.tpl"
    mkdir -p "$dir"
    if [ "$IS_ROOT" = "1" ]; then
        local plist="/Library/LaunchDaemons/com.johngko.cloudpan.plist"
        [ -f "$plist" ] && ! grep -Fq "$work_dir" "$plist" && die "已存在其他 CloudPan 的 launchd 配置: $plist"
        sed -e "s|__RUNNER__|$runner|g" -e "s|__WORKDIR__|$work_dir|g" -e "s|__LOG__|$log_file|g" "$tmpl" > "$plist"
        chown root:wheel "$plist" 2>/dev/null || true
        chmod 644 "$plist"
        launchctl bootout "system/com.johngko.cloudpan" 2>/dev/null || true
        launchctl bootstrap system "$plist" 2>/dev/null || launchctl load -w "$plist"
    else
        local plist="$HOME/Library/LaunchAgents/com.johngko.cloudpan.plist"
        [ -f "$plist" ] && ! grep -Fq "$work_dir" "$plist" && die "已存在其他 CloudPan 的 launchd 配置: $plist"
        sed -e "s|__RUNNER__|$runner|g" -e "s|__WORKDIR__|$work_dir|g" -e "s|__LOG__|$log_file|g" "$tmpl" > "$plist"
        chmod 644 "$plist"
        launchctl bootout "gui/$(id -u)/com.johngko.cloudpan" 2>/dev/null || true
        launchctl bootstrap "gui/$(id -u)" "$plist" 2>/dev/null || launchctl load -w "$plist"
    fi
}

# ==================== 源码版 ====================
install_source() {
    if [ -z "$INSTALL_DIR" ]; then
        if [ "$IS_ROOT" = "1" ]; then
            INSTALL_DIR="/opt/cloudpan"
        else
            INSTALL_DIR="$HOME/cloudpan"
        fi
    fi
    ensure_not_installed "$INSTALL_DIR"
    if [ -e "$INSTALL_DIR" ] && [ -n "$(ls -A "$INSTALL_DIR" 2>/dev/null || true)" ]; then
        die "目标目录已存在且不为空: $INSTALL_DIR"
    fi

    # 源码版构建依赖：Go 1.27+ 与 Node.js 18+/npm
    export PATH="/usr/local/go/bin:/opt/go/bin:/opt/homebrew/bin:$PATH"
    for _d in /opt/nodejs/*/bin /www/server/nodejs/*/bin "$HOME"/.nvm/versions/node/*/bin; do
        [ -d "$_d" ] && PATH="$_d:$PATH"
    done
    export PATH
    if [ "$TARGET_OS" = "darwin" ] && command -v brew >/dev/null 2>&1; then
        for c in go node npm; do
            if ! command -v "$c" >/dev/null 2>&1; then
                say "通过 Homebrew 安装缺失构建依赖: $c ..."
                case "$c" in go) brew install go ;; *) brew install node ;; esac || die "Homebrew 安装依赖失败"
            fi
        done
    fi
    command -v go >/dev/null 2>&1 || die "源码版需要 Go 1.27+：请先安装 Go（https://go.dev/dl/），或改用默认二进制版安装"
    command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1 || die "源码版需要 Node.js 18+ 与 npm：请先安装 Node.js，或改用默认二进制版安装"

    say "下载源码发布包 cloudpan-source-${VERSION}.tar.gz ..."
    local asset="cloudpan-source-${VERSION}.tar.gz"
    local archive="$TMP_DIR/$asset"
    download "https://github.com/$REPO/releases/download/$VERSION/$asset" "$archive"
    download "https://github.com/$REPO/releases/download/$VERSION/SHA256SUMS" "$TMP_DIR/SHA256SUMS"
    verify_checksum "$archive" "$TMP_DIR/SHA256SUMS" "$asset"
    mkdir -p "$TMP_DIR/src"
    tar -xzf "$archive" -C "$TMP_DIR/src"
    local src_root
    src_root="$TMP_DIR/src/cloudpan-source-${VERSION}"
    if [ ! -f "$src_root/build.sh" ]; then
        # 兼容 tar 顶层目录名变化：POSIX 遍历查找，不依赖 GNU find -printf（macOS 可用）
        for cand in "$TMP_DIR/src"/*; do
            if [ -f "$cand/build.sh" ]; then src_root="$cand"; break; fi
            if [ -f "$cand/build.ps1" ] && [ -f "$cand/build.sh" ]; then src_root="$cand"; break; fi
        done
    fi
    [ -n "$src_root" ] && [ -f "$src_root/build.sh" ] || die "源码发布包不完整（缺少 build.sh）"
    mkdir -p "$INSTALL_DIR"
    cp -R "$src_root/." "$INSTALL_DIR/"
    # 兼容：公开源码包根目录自带公开运行模板；若缺失则从包内模板补齐（不涉及任何私有脚本）
    [ -f "$INSTALL_DIR/start.sh" ] || cp "$INSTALL_DIR/deploy/user/unix/start.sh" "$INSTALL_DIR/start.sh" 2>/dev/null || true
    [ -x "$INSTALL_DIR/cloudpanctl" ] || install -m 755 "$INSTALL_DIR/deploy/cloudpanctl.sh" "$INSTALL_DIR/cloudpanctl"
    [ -f "$INSTALL_DIR/deploy/cloudpan.source.service.tpl" ] || die "源码发布包缺少 deploy/cloudpan.source.service.tpl"

    local pw="$ADMIN_PASSWORD"
    local generated=0
    if [ -z "$pw" ]; then
        pw="$(gen_pass)"
        [ -n "$pw" ] || die "随机密码生成失败，请通过 --admin-password 指定"
        generated=1
    fi
    write_env_local "$INSTALL_DIR/env.local" "$INSTALL_DIR/server/data" "$pw"
    cat > "$INSTALL_DIR/cloudpan.meta" <<EOF
MODE=source
VERSION=$VERSION
INSTALL_ROOT=$INSTALL_DIR
LOG=$INSTALL_DIR/logs/cloudpan.log
EOF
    chmod 644 "$INSTALL_DIR/cloudpan.meta"
    mkdir -p "$INSTALL_DIR/logs"

    say "构建源码版（npm ci + 前端构建 + 嵌入 + Go 编译），首次约 1-5 分钟..."
    ( cd "$INSTALL_DIR" && CP_VERSION="$VERSION" bash build.sh ) || die "源码构建失败，请查看上方输出"
    [ -x "$INSTALL_DIR/server/cloudpan" ] || die "源码构建后缺少可执行文件 server/cloudpan"

    if [ "$TARGET_OS" = "darwin" ]; then
        xattr -dr com.apple.quarantine "$INSTALL_DIR" 2>/dev/null || true
    fi
    if [ "$NO_START" = "1" ]; then
        say "源码版已构建但未启动。启动方式: $INSTALL_DIR/cloudpanctl start"
        print_summary "source" "$pw" "$INSTALL_DIR" "$INSTALL_DIR/cloudpanctl"
        return 0
    fi

    if [ "$TARGET_OS" = "linux" ] && [ "$IS_ROOT" = "1" ] && command -v systemctl >/dev/null 2>&1; then
        if [ -f /etc/systemd/system/cloudpan.service ] && ! grep -Fq "$INSTALL_DIR" /etc/systemd/system/cloudpan.service; then
            die "系统已存在其他 CloudPan 的 systemd 服务（/etc/systemd/system/cloudpan.service），为避免冲突已中止"
        fi
        mkdir -p /var/log/cloudpan
        touch /var/log/cloudpan/cloudpan.log
        chmod 600 /var/log/cloudpan/cloudpan.log
        sed -e "s|__ROOT__|$INSTALL_DIR|g" -e "s|__WORKDIR__|$INSTALL_DIR/server|g" -e "s|__LOG__|/var/log/cloudpan/cloudpan.log|g" \
            "$INSTALL_DIR/deploy/cloudpan.source.service.tpl" > /etc/systemd/system/cloudpan.service
        chmod 644 /etc/systemd/system/cloudpan.service
        systemctl daemon-reload
        systemctl enable --now cloudpan.service
        ln -sf "$INSTALL_DIR/cloudpanctl" /usr/local/bin/cloudpanctl
        CTL_CMD="cloudpanctl"
    elif [ "$TARGET_OS" = "darwin" ]; then
        chmod 755 "$INSTALL_DIR/cloudpanctl" 2>/dev/null || true
        setup_macos_service "$INSTALL_DIR/server/cloudpan" "$INSTALL_DIR/server" "$INSTALL_DIR/logs/cloudpan.log" "$INSTALL_DIR/env.local"
        mkdir -p "$HOME/.local/bin"
        ln -sf "$INSTALL_DIR/cloudpanctl" "$HOME/.local/bin/cloudpanctl"
        CTL_CMD="$HOME/.local/bin/cloudpanctl"
    else
        "$INSTALL_DIR/cloudpanctl" start || die "源码版启动失败"
        ln -sf "$INSTALL_DIR/cloudpanctl" "$HOME/.local/bin/cloudpanctl" 2>/dev/null || true
        CTL_CMD="$INSTALL_DIR/cloudpanctl"
    fi

    if wait_health "$PORT" "${VERSION#v}"; then
        say "服务健康检查通过（版本 ${VERSION#v}）"
    else
        warn "健康检查超时，最近日志："
        tail -n 30 "$INSTALL_DIR/logs/cloudpan.log" 2>/dev/null >&2 || true
        die "源码版服务启动失败，请检查日志"
    fi
    if [ "$generated" != "1" ] || [ -n "$ADMIN_PASSWORD" ]; then pw=""; fi
    print_summary "source" "$pw" "$INSTALL_DIR" "$CTL_CMD"
}

resolve_version
say "目标版本: $VERSION  平台: $TARGET_OS-$TARGET_ARCH  模式: $MODE"
if [ "$MODE" = "source" ]; then
    install_source
else
    install_binary
fi