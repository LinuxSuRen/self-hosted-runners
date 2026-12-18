#!/usr/bin/env bash
# 同时启动 Runner Deck 前后端：后端健康检查通过后再起前端；Ctrl-C 时清理全部子进程。
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
backend_port="${BACKEND_PORT:-8090}"
frontend_port="${FRONTEND_PORT:-5190}"
health_path="${HEALTH_PATH:-/healthz}"
port_drift="${PORT_DRIFT:-true}"
log_dir="$root/.dev"
mkdir -p "$log_dir"

# 端口探测：端口被占用时（PORT_DRIFT=true，默认）向后找空闲端口，
# 避免本机已有服务占着 8090 时 make dev 直接失败。
port_free() {
  ! (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}

find_free_port() {
  local port="$1"
  local candidate
  for candidate in $(seq "$port" $((port + 20))); do
    if port_free "$candidate"; then
      echo "$candidate"
      return 0
    fi
  done
  echo "从 ${port} 起连续 20 个端口都被占用" >&2
  return 1
}

if [ "$port_drift" = "true" ]; then
  requested_backend_port="$backend_port"
  requested_frontend_port="$frontend_port"
  backend_port="$(find_free_port "$backend_port")" || exit 1
  frontend_port="$(find_free_port "$frontend_port")" || exit 1
  [ "$backend_port" != "$requested_backend_port" ] && echo "后端端口 ${requested_backend_port} 被占用，改用 ${backend_port}"
  [ "$frontend_port" != "$requested_frontend_port" ] && echo "前端端口 ${requested_frontend_port} 被占用，改用 ${frontend_port}"
else
  for pair in "后端:${backend_port}" "前端:${frontend_port}"; do
    name="${pair%%:*}"; port="${pair#*:}"
    if ! port_free "$port"; then
      echo "${name}端口 ${port} 已被占用。可设置 PORT_DRIFT=true 自动漂移，或用 BACKEND_PORT/FRONTEND_PORT 指定端口。" >&2
      exit 1
    fi
  done
fi

backend_url="http://127.0.0.1:${backend_port}"

config="${CONFIG:-$root/config.yaml}"
if [ ! -f "$config" ]; then
  config="$root/config.example.yaml"
  echo "未找到 config.yaml，使用示例配置（Mock 模式）：$config"
fi

pids=()
cleanup() {
  for pid in "${pids[@]:-}"; do
    kill "$pid" 2>/dev/null || true
  done
  sleep 0.3
  for pid in "${pids[@]:-}"; do
    kill -9 "$pid" 2>/dev/null || true
  done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

echo "编译后端…"
if ! ( cd "$root/server" && go build -o "$log_dir/runnerdeck" ./cmd/server ); then
  echo "后端编译失败，请先修复编译错误" >&2
  exit 1
fi

echo "启动后端 :${backend_port}（日志 $log_dir/backend.log）"
(
  cd "$root/server"
  exec env \
    RUNNERDECK_CONFIG="$config" \
    RUNNERDECK_LISTEN="127.0.0.1:${backend_port}" \
    RUNNERDECK_DB="$root/.dev/runnerdeck.db" \
    "$log_dir/runnerdeck"
) >"$log_dir/backend.log" 2>&1 &
pids+=("$!")

ready=""
for _ in $(seq 1 120); do
  if curl -fsS "${backend_url}${health_path}" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.25
done
if [ -z "$ready" ]; then
  echo "后端在 30s 内未就绪，日志末尾：" >&2
  tail -n 80 "$log_dir/backend.log" >&2 || true
  exit 1
fi

echo "启动前端 :${frontend_port}（/api -> ${backend_url}，日志 $log_dir/web.log）"
(
  cd "$root/web"
  exec env BACKEND_URL="$backend_url" FRONTEND_PORT="$frontend_port" ./node_modules/.bin/vite
) >"$log_dir/web.log" 2>&1 &
pids+=("$!")

echo "Runner Deck 已就绪：${backend_url}（前端 http://127.0.0.1:${frontend_port}）"
# 任一进程退出就清理另一个，避免前端起不来时后端一直挂着。
status=0
if ! wait -n "${pids[@]}"; then
  status=$?
fi
if [ "$status" -eq 130 ] || [ "$status" -eq 143 ]; then
  exit 0
fi
if [ "$status" -eq 0 ]; then
  echo "前端或后端进程已退出，正在停止另一个（日志目录 $log_dir）" >&2
else
  echo "前端或后端进程异常退出，正在停止另一个（日志目录 $log_dir）" >&2
  tail -n 30 "$log_dir/web.log" >&2 2>/dev/null || true
fi
exit 1
