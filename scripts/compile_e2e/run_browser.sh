#!/usr/bin/env bash
# 启动标准模式（PostgreSQL/ParadeDB + Redis）依赖并运行知识编译浏览器回归基线。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$ROOT"

PG_PORT="${COMPILE_E2E_PG_PORT:-15432}"
REDIS_PORT="${COMPILE_E2E_REDIS_PORT:-16379}"
COMPOSE_FILE="$ROOT/docker-compose.compile-e2e.yml"

if [ ! -f frontend/dist/index.html ] || [ "${BUILD_FRONTEND:-0}" = "1" ] || \
  [ -n "$(find frontend/src frontend/package.json frontend/vite.config.ts -newer frontend/dist/index.html -print -quit 2>/dev/null)" ]; then
  (cd frontend && npm run build)
fi

cleanup() {
  docker compose -f "$COMPOSE_FILE" down -v >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker compose -f "$COMPOSE_FILE" up -d --wait

export WEKNORA_COMPILE_E2E_DSN="postgres://postgres:compilee2e@127.0.0.1:${PG_PORT}/weknora_compile_e2e?sslmode=disable"
export WEKNORA_COMPILE_E2E_REDIS="127.0.0.1:${REDIS_PORT}"

node scripts/compile_e2e/browser/compile_regression.mjs
