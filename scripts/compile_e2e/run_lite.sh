#!/usr/bin/env bash
# 运行 Lite 模式（SQLite + 内存队列）知识编译全链路冒烟，不依赖 Docker。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$ROOT"

export WEKNORA_COMPILE_E2E_LITE=1
unset WEKNORA_COMPILE_E2E_DSN WEKNORA_COMPILE_E2E_REDIS || true

go test -count=1 -v ./tests/compile_standard/...
