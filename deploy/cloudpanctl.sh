#!/usr/bin/env bash
# CloudPan 服务管理脚本（Linux / macOS 二进制版与源码版通用）
# 用法: cloudpanctl <start|stop|restart|status|logs [N]|upgrade [--version vX.Y.Z]|uninstall [--purge]>
set -euo pipefail

SELF="$0"
while [ -L "$SELF" ]; do
    LINK="$(readlink "$SELF")"
    case "$LINK" in
        /*) SELF="$LINK" ;;
        *) SELF="$(dirname "$SELF")/$LINK" ;;
    esac
done
DIR="$(cd "$(dirname "$SELF")" && pwd)"
ENV_FILE="$DIR/env.local"
META_FILE="$DIR/cloudpan.meta"
UNIT_NAME="cloudpan.service"
UNIT_PATH="/etc/systemd/system/$UNIT_NAME"
LAUNCH_LABEL="com.johngko.cloudpan"
LOG_FILE_DEFAULT="$DIR/logs/cloudpan.log"

say() { printf '[cloudpanctl] %s\n' "$*"; }
die() { printf '[cloudpanctl] 错误: %s\n' "$*" >&2; exit 1; }

read_meta() {
    [ -f "$META_FILE" ] || return 0
    while IFS='=' read -r k v || [ -n "$k" ]; do
        case "$k" in ''|\#*) continue ;; esac
        export "META_$k=$v"
    done < "$META_FILE"
}
read_meta
MODE="${META_MODE:-binary}"
if [ ! -f "$ENV_FILE" ]; then
    if [ -f "$DIR/install.sh" ] && [ ! -f "$META_FILE" ]; then
        die "当前目录是安装包解压目录，尚未安装。请先运行 bash install.sh 完成安装。"
    fi
    die "未找到配置文件 $ENV_FILE（请确认在安装目录运行）"
fi

load_env() {
    while IFS='=' read -r k v || [ -n "$k" ]; do
        case "$k" in ''|\#*) continue ;; esac
        export "$k=$v"
    done < "$ENV_FILE"
    : "${CP_PORT:=18322}"
    : "${CP_DATA:=$DIR/data}"
    : "${CP_DB:=sqlite}"
}
load_env

if [ "$MODE" = "source" ]; then
    BIN_PATH="$DIR/server/cloudpan"
    WORK_DIR="$DIR/server"
else
    BIN_PATH="$DIR/cloudpan"
    WORK_DIR="$DIR"
fi
PID_FILE="$DIR/cloudpan.pid"

use_systemd() {
    command -v systemctl >/dev/null 2>&1 || return 1
    [ -f "$UNIT_PATH" ] || return 1
    grep -Fq "$DIR" "$UNIT_PATH" 2>/dev/null
}

macos_plist() {
    local p
    for p in "$HOME/Library/LaunchAgents/$LAUNCH_LABEL.plist" "/Library/LaunchDaemons/$LAUNCH_LABEL.plist"; do
        if [ -f "$p" ] && grep -Fq "$DIR" "$p" 2>/dev/null; then
            printf '%s\n' "$p"
            return 0
        fi
    done
    return 1
}
macos_domain() {
    if [ "$(id -u)" = "0" ]; then echo "system"; else echo "gui/$(id -u)"; fi
}

resolve_log() {
    if use_systemd; then
        echo "/var/log/cloudpan/cloudpan.log"
    elif [ -n "${META_LOG:-}" ]; then
        echo "$META_LOG"
    else
        echo "$LOG_FILE_DEFAULT"
    fi
}

pid_alive() {
    [ -f "$PID_FILE" ] || return 1
    local p
    p="$(cat "$PID_FILE" 2>/dev/null || true)"
    [ -n "$p" ] && kill -0 "$p" 2>/dev/null
}

start_service() {
    [ -x "$BIN_PATH" ] || die "找不到可执行文件 $BIN_PATH"
    if use_systemd; then
        say "通过 systemd 启动 $UNIT_NAME ..."
        systemctl start "$UNIT_NAME"
        return 0
    fi
    if command -v launchctl >/dev/null 2>&1 && plist="$(macos_plist)"; then
        local domain label
        domain="$(macos_domain)"
        say "通过 launchd 启动 $LAUNCH_LABEL ..."
        launchctl bootout "$domain/$LAUNCH_LABEL" 2>/dev/null || true
        launchctl bootstrap "$domain" "$plist" 2>/dev/null || launchctl load -w "$plist"
        return 0
    fi
    if pid_alive; then
        say "CloudPan 已在运行（PID $(cat "$PID_FILE")）"
        return 0
    fi
    local log
    log="$(resolve_log)"
    mkdir -p "$(dirname "$log")" "$DIR/logs"
    touch "$log" && chmod 600 "$log" 2>/dev/null || true
    say "后台启动 CloudPan（无 systemd/launchd）..."
    (
        set -a
        # shellcheck disable=SC1090
        . "$ENV_FILE"
        set +a
        cd "$WORK_DIR"
        nohup "$BIN_PATH" >> "$log" 2>&1 &
        echo $! > "$PID_FILE"
    )
    disown 2>/dev/null || true
}

stop_service() {
    if use_systemd; then
        say "停止 systemd 服务 $UNIT_NAME ..."
        systemctl stop "$UNIT_NAME" 2>/dev/null || true
        rm -f "$PID_FILE"
        return 0
    fi
    if command -v launchctl >/dev/null 2>&1 && macos_plist >/dev/null; then
        local domain
        domain="$(macos_domain)"
        say "停止 launchd 服务 $LAUNCH_LABEL ..."
        launchctl bootout "$domain/$LAUNCH_LABEL" 2>/dev/null || true
        return 0
    fi
    if pid_alive; then
        local p
        p="$(cat "$PID_FILE")"
        say "停止 PID $p ..."
        kill "$p" 2>/dev/null || true
        local i=0
        while [ "$i" -lt 15 ] && kill -0 "$p" 2>/dev/null; do
            sleep 1
            i=$((i + 1))
        done
        kill -0 "$p" 2>/dev/null && kill -9 "$p" 2>/dev/null || true
        rm -f "$PID_FILE"
        return 0
    fi
    rm -f "$PID_FILE"
    say "未在运行"
}

health_code() {
    curl -s -o /dev/null -w '%{http_code}' --max-time 2 "http://127.0.0.1:${CP_PORT}/api/site/public" 2>/dev/null || echo 000
}

cmd_status() {
    say "模式: $MODE  目录: $DIR"
    say "端口: $CP_PORT  数据目录: $CP_DATA  数据库: $CP_DB"
    if use_systemd; then
        if systemctl is-active --quiet "$UNIT_NAME" 2>/dev/null; then
            say "服务: systemd $UNIT_NAME 运行中"
        else
            say "服务: systemd $UNIT_NAME 未运行"
        fi
    elif command -v launchctl >/dev/null 2>&1 && plist="$(macos_plist)"; then
        say "服务: launchd $LAUNCH_LABEL（$plist）"
    elif pid_alive; then
        say "进程: PID $(cat "$PID_FILE") 运行中"
    else
        say "进程: 未运行"
    fi
    local code
    code="$(health_code)"
    if [ "$code" = "200" ]; then
        say "健康检查: 正常 (HTTP 200)  访问地址: http://127.0.0.1:${CP_PORT}/"
    else
        say "健康检查: 异常 (HTTP $code)"
        return 1
    fi
}

cmd_logs() {
    local n="${1:-80}" log
    log="$(resolve_log)"
    if [ ! -f "$log" ]; then
        die "日志文件不存在: $log"
    fi
    tail -n "$n" "$log"
}

cmd_uninstall() {
    local purge=0
    for a in "$@"; do
        [ "$a" = "--purge" ] && purge=1
    done
    stop_service
    if use_systemd; then
        systemctl disable "$UNIT_NAME" 2>/dev/null || true
        rm -f "$UNIT_PATH"
        systemctl daemon-reload 2>/dev/null || true
        say "已移除 systemd 单元 $UNIT_PATH"
    fi
    if command -v launchctl >/dev/null 2>&1 && plist="$(macos_plist)"; then
        local domain
        domain="$(macos_domain)"
        launchctl bootout "$domain/$LAUNCH_LABEL" 2>/dev/null || true
        rm -f "$plist"
        say "已移除 launchd 配置 $plist"
    fi
    for link in /usr/local/bin/cloudpanctl "$HOME/.local/bin/cloudpanctl"; do
        if [ -L "$link" ] && [ "$(readlink "$link" 2>/dev/null || true)" = "$DIR/cloudpanctl" ]; then
            rm -f "$link"
            say "已移除命令链接 $link"
        fi
    done
    if [ "$purge" = "1" ]; then
        case "$DIR" in
            /|/usr|/usr/local|/opt|/etc|"$HOME"|"") die "拒绝删除目录: $DIR" ;;
        esac
        [ -f "$DIR/env.local" ] || [ -f "$DIR/cloudpan.meta" ] || die "目录不像 CloudPan 安装目录，拒绝删除: $DIR"
        rm -rf "$DIR"
        say "已彻底删除安装目录与数据: $DIR"
    else
        say "已停止服务并移除自启动；安装目录与数据仍保留在: $DIR"
        say "如需彻底删除请执行: $DIR/cloudpanctl uninstall --purge"
    fi
}

cmd="${1:-status}"
shift || true
case "$cmd" in
    start)
        start_service
        say "已发出启动指令；查看状态: cloudpanctl status"
        ;;
    stop)
        stop_service
        ;;
    restart)
        stop_service
        sleep 1
        start_service
        ;;
    status) cmd_status ;;
    logs) cmd_logs "${1:-80}" ;;
    upgrade)
        [ -x "$BIN_PATH" ] || die "找不到可执行文件 $BIN_PATH"
        exec "$BIN_PATH" upgrade "$@"
        ;;
    uninstall) cmd_uninstall "$@" ;;
    -h|--help|help)
        cat <<EOF
用法: cloudpanctl <命令>
  start              启动服务（systemd / launchd / 后台进程）
  stop               停止服务
  restart            重启服务
  status             查看运行状态与健康检查
  logs [N]           查看最近 N 行日志（默认 80）
  upgrade [--version vX.Y.Z]  检查并在线更新（二进制版/源码版自动识别，校验 SHA256，失败自动回滚）
  uninstall [--purge] 停止并移除自启动；加 --purge 彻底删除安装目录与数据
EOF
        ;;
    *)
        die "未知命令: $cmd（可用: start|stop|restart|status|logs|uninstall）"
        ;;
esac