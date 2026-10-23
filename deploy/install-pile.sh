#!/bin/bash
# 把「麦希充充电桩监控」挂成独立的 launchd 服务（与 com.xiaoha.battery 并存，互不影响）
#
#   bash deploy/install-pile.sh                 安装并启动
#   bash deploy/install-pile.sh --interval 120  空闲轮询间隔（秒，默认 300；充电中固定 60）
#   bash deploy/install-pile.sh --status        看状态 + 最近日志
#   bash deploy/install-pile.sh --fg            前台跑，Ctrl+C 停
#   bash deploy/install-pile.sh --uninstall     停止并移除
#
# 注意：需要在「终端」里执行（某些受沙箱限制的环境里 launchctl bootstrap 会报 EIO）

set -uo pipefail

LABEL="com.xiaoha.pile"
DIR="$(cd "$(dirname "$0")/.." && pwd)"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
UID_NUM="$(id -u)"
PY="${PYTHON:-$(command -v python3)}"

if [ -z "$PY" ] || [ ! -x "$PY" ]; then
  echo "找不到 python3，请先安装或设置 PYTHON=/path/to/python3"; exit 1
fi

MODE=install
INTERVAL="${INTERVAL:-300}"

usage() { sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --uninstall) MODE=uninstall; shift ;;
    --status)    MODE=status;    shift ;;
    --fg)        MODE=fg;        shift ;;
    --interval)  INTERVAL="$2";  shift 2 ;;
    --interval=*) INTERVAL="${1#*=}"; shift ;;
    -h|--help)   usage; exit 0 ;;
    *) echo "未知参数：$1"; echo; usage; exit 2 ;;
  esac
done

ARGS=("$DIR/xiaoha/pile_watch.py" watch
      --config "$DIR/pile.json"
      --csv "$DIR/pile.csv"
      --state "$DIR/.pile_state.json"
      --interval "$INTERVAL" --interval-active 60)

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
    [ -f "$PLIST" ] && echo "配置文件：$PLIST"
    if [ -f "$DIR/logs/pile.log" ]; then
      echo "---- 最近日志 ----"; tail -5 "$DIR/logs/pile.log"
    fi
    exit 0 ;;
  fg|--fg)
    mkdir -p "$DIR/logs"
    echo "前台运行中（Ctrl+C 停止）。caffeinate 会在运行期间阻止系统睡眠。"
    exec caffeinate -is "$PY" "${ARGS[@]}" ;;
esac

if [ ! -f "$DIR/pile.json" ]; then
  echo "缺少 pile.json。先建一份："
  echo '  {"token": "<抓包 checkPhoneNumber 响应里的 data.token>", "obtained_at": "2026-10-23 17:20:50"}'
  exit 1
fi

mkdir -p "$DIR/logs"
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
  <key>StandardOutPath</key><string>$DIR/logs/pile.log</string>
  <key>StandardErrorPath</key><string>$DIR/logs/pile.err.log</string>
</dict>
</plist>
PLIST_EOF

echo "配置已写入：$PLIST"
echo "解释器：$PY"

if launchctl print "gui/$UID_NUM/$LABEL" >/dev/null 2>&1; then
  echo
  echo "⚠️  服务已在运行，配置改动不会自动生效。手动重载："
  echo "    launchctl bootout gui/$UID_NUM/$LABEL; launchctl bootstrap gui/$UID_NUM \"$PLIST\""
  exit 0
fi

if launchctl bootstrap "gui/$UID_NUM" "$PLIST" 2>/dev/null; then
  sleep 2
  launchctl print "gui/$UID_NUM/$LABEL" | grep -E "state =|pid =" || true
  echo "启动成功。日志：tail -f $DIR/logs/pile.log"
else
  echo
  echo "⚠️  launchctl 拒绝加载（多半是当前环境受沙箱限制）。请在「终端」里执行："
  echo "    launchctl bootstrap gui/$UID_NUM \"$PLIST\""
  echo "  或者先这样跑起来看效果："
  echo "    bash $DIR/deploy/install-pile.sh --fg"
  exit 1
fi
