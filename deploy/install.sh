#!/bin/bash
# 用 macOS 自带的 launchd 把电量监控挂成常驻服务（开机自启、崩溃自动重启）
#
#   bash deploy/install.sh                          安装并启动（只监控，不自动续期）
#   bash deploy/install.sh --relogin 13800138002    安装 + 开启自动续期（iCloud 取码）
#   bash deploy/install.sh --interval 180           改轮询间隔（秒，默认 90）
#   bash deploy/install.sh --status                 看状态（是否在跑 / 是否开了续期）
#   bash deploy/install.sh --fg                     前台跑，Ctrl+C 停（带 caffeinate 防睡眠）
#   bash deploy/install.sh --uninstall              停止并移除
#
# 其它参数：
#   --code-dir PATH   验证码落地目录，默认 iCloud 的 xiaoha/
#   --code-file PATH  单文件模式（快捷指令固定写同一个文件时用）
#   --code-cmd CMD    用命令取码（邮件/Bark/机器人等）
#   --mobile MOBILE   等同于 --relogin
#
# 注意：需要在「终端」里执行（某些受沙箱限制的环境里 launchctl bootstrap 会报 EIO）

set -uo pipefail

LABEL="com.xiaoha.battery"
DIR="$(cd "$(dirname "$0")/.." && pwd)"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
UID_NUM="$(id -u)"

# 解释器：优先用环境变量 PYTHON，其次 python3（需要装了 pycryptodome）
PY="${PYTHON:-$(command -v python3)}"
if [ -z "$PY" ] || [ ! -x "$PY" ]; then
  echo "找不到 python3，请先安装或设置 PYTHON=/path/to/python3"; exit 1
fi

MODE=install
RELOGIN_MOBILE="${RELOGIN_MOBILE:-}"
INTERVAL="${INTERVAL:-90}"
CODE_DIR="${CODE_DIR:-$HOME/Library/Mobile Documents/com~apple~CloudDocs/xiaoha}"
CODE_FILE="${CODE_FILE:-}"
CODE_CMD="${CODE_CMD:-}"

usage() {
  sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --uninstall) MODE=uninstall; shift ;;
    --status)    MODE=status;    shift ;;
    --fg)        MODE=fg;        shift ;;
    --relogin|--mobile) RELOGIN_MOBILE="$2"; shift 2 ;;
    --relogin=*|--mobile=*) RELOGIN_MOBILE="${1#*=}"; shift ;;
    --interval)  INTERVAL="$2";  shift 2 ;;
    --interval=*)  INTERVAL="${1#*=}"; shift ;;
    --code-dir)  CODE_DIR="$2";  shift 2 ;;
    --code-dir=*)  CODE_DIR="${1#*=}"; shift ;;
    --code-file) CODE_FILE="$2"; shift 2 ;;
    --code-file=*) CODE_FILE="${1#*=}"; shift ;;
    --code-cmd)  CODE_CMD="$2";  shift 2 ;;
    --code-cmd=*)  CODE_CMD="${1#*=}"; shift ;;
    -h|--help)   usage; exit 0 ;;
    *) echo "未知参数：$1"; echo; usage; exit 2 ;;
  esac
done

ARGS=("$DIR/xiaoha/battery_watch.py" watch
      --session "$DIR/session.json"
      --csv "$DIR/battery.csv"
      --state "$DIR/.charge_state.json"
      --interval "$INTERVAL" --low 20)

if [ -n "$RELOGIN_MOBILE" ]; then
  ARGS+=(--relogin-mobile "$RELOGIN_MOBILE")
  if [ -n "$CODE_CMD" ]; then
    ARGS+=(--code-cmd "$CODE_CMD")
  elif [ -n "$CODE_FILE" ]; then
    ARGS+=(--code-file "$CODE_FILE")
  else
    mkdir -p "$CODE_DIR"
    ARGS+=(--code-dir "$CODE_DIR")
  fi
fi

case "$MODE" in
  --uninstall|uninstall)
    launchctl bootout "gui/$UID_NUM/$LABEL" 2>/dev/null || launchctl unload "$PLIST" 2>/dev/null || true
    rm -f "$PLIST"
    echo "已停止并移除：$LABEL"
    exit 0 ;;
  status|--status)
    if launchctl print "gui/$UID_NUM/$LABEL" >/dev/null 2>&1; then
      launchctl print "gui/$UID_NUM/$LABEL" | grep -E "state =|pid =|last exit"
    else
      echo "服务：未安装"
    fi
    if [ -f "$PLIST" ]; then
      if grep -q "relogin-mobile" "$PLIST"; then
        echo "自动续期：已开启（$(grep -A1 'relogin-mobile' "$PLIST" | tail -1 | sed 's/.*<string>\(.*\)<\/string>.*/\1/')）"
      else
        echo "自动续期：未开启"
      fi
      echo "配置文件：$PLIST"
    fi
    if [ -f "$DIR/logs/watch.log" ]; then
      echo "---- 最近日志 ----"
      tail -5 "$DIR/logs/watch.log"
    fi
    exit 0 ;;
  fg|--fg)
    mkdir -p "$DIR/logs"
    echo "前台运行中（Ctrl+C 停止）。caffeinate 会在运行期间阻止系统睡眠。"
    [ -n "$RELOGIN_MOBILE" ] && echo "自动续期：已开启（${RELOGIN_MOBILE}）"
    exec caffeinate -is "$PY" "${ARGS[@]}" ;;
esac

mkdir -p "$DIR/logs"

# 把 PY + ARGS 渲染成 plist 的 <string> 序列（路径里有中文/空格都没问题）
ARGS_XML=""
for a in "$PY" "${ARGS[@]}"; do
  ARGS_XML="${ARGS_XML}    <string>${a}</string>
"
done

cat > "$PLIST" <<PLIST_EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$LABEL</string>
  <key>ProgramArguments</key>
  <array>
$ARGS_XML  </array>
  <key>WorkingDirectory</key><string>$DIR</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>30</integer>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>$DIR/logs/watch.log</string>
  <key>StandardErrorPath</key><string>$DIR/logs/watch.err.log</string>
</dict>
</plist>
PLIST_EOF

echo "配置已写入：$PLIST"
echo "解释器：$PY"
if [ -n "$RELOGIN_MOBILE" ]; then
  echo "自动续期：已开启（${RELOGIN_MOBILE}）"
  if [ -n "$CODE_CMD" ]; then echo "  取码方式：命令 $CODE_CMD"
  elif [ -n "$CODE_FILE" ]; then echo "  取码方式：文件 $CODE_FILE"
  else echo "  取码方式：目录 $CODE_DIR"; fi
  echo "  ⚠️ 前提：手机快捷指令要能把验证码写进上面这个位置，否则会白发短信"
else
  echo "自动续期：未开启（要开：bash deploy/install.sh --relogin 你的手机号）"
fi

# 已经加载过就不再 bootout（会真的掐掉正在跑的服务，而且在这个环境里会被拦），
# 改成提示用户手动重载
if launchctl print "gui/$UID_NUM/$LABEL" >/dev/null 2>&1; then
  echo
  echo "⚠️  服务已在运行，配置改动不会自动生效。手动重载："
  echo "    launchctl bootout gui/$UID_NUM/$LABEL; launchctl bootstrap gui/$UID_NUM \"$PLIST\""
  exit 0
fi

if launchctl bootstrap "gui/$UID_NUM" "$PLIST" 2>/dev/null; then
  sleep 2
  launchctl print "gui/$UID_NUM/$LABEL" | grep -E "state =|pid =" || true
  echo "启动成功。轮询每 ${INTERVAL}s 一次。日志：tail -f $DIR/logs/watch.log"
else
  echo
  echo "⚠️  launchctl 拒绝加载（多半是当前环境受沙箱限制）。请在「终端」里执行："
  echo "    launchctl bootstrap gui/$UID_NUM \"$PLIST\""
  echo "  或者先这样跑起来看效果："
  echo "    bash $DIR/deploy/install.sh --fg${RELOGIN_MOBILE:+ --relogin $RELOGIN_MOBILE}"
  exit 1
fi
