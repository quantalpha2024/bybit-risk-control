#!/usr/bin/env bash
# 环境自检脚本：验证 AI 编程环境与网络连通性
set -u
fail=0
ok()   { printf '  [OK] %s\n' "$*"; }
warn() { printf '  [!!] %s\n' "$*"; }
err()  { printf '  [ERR] %s\n' "$*"; fail=1; }

echo "== 运行时 =="
for c in python3 node npm tsc tsx go git rg fd fzf tmux jq sqlite3 claude; do
  if command -v "$c" >/dev/null 2>&1; then ok "$c -> $(command -v "$c")"; else err "$c 未找到"; fi
done

echo "== 版本 =="
python3 --version 2>&1
node --version 2>&1
go version 2>&1
claude --version 2>&1

echo "== Python 虚拟环境 =="
VENV=/root/bybit/.venv
if [ -x "$VENV/bin/python" ]; then
  "$VENV/bin/python" - <<'PY' && ok "venv 依赖导入成功" || err "venv 依赖导入失败"
import requests, httpx, aiohttp, websockets, fastapi, pydantic, pandas, numpy, pybit, pytest
PY
else
  err "$VENV 不存在"
fi

echo "== Bybit API 连通性 =="
if curl -sf --max-time 8 https://api.bybit.com/v5/market/time >/dev/null; then
  ok "api.bybit.com 可达"
else
  err "api.bybit.com 不可达"
fi

echo "== Claude Code =="
if claude --version >/dev/null 2>&1; then ok "claude CLI 可用（配置见 ~/.claude/settings.json）"; else err "claude CLI 不可用"; fi

echo
if [ "$fail" -eq 0 ]; then echo "全部检查通过 ✅"; else echo "存在异常 ❌"; fi
exit "$fail"
