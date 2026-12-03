#!/usr/bin/env bash
# 快速更新：跳过镜像构建，把前端产物 / 后端二进制直接替换进运行中的容器。
#
# 前端：
#   只用 frontend/Dockerfile 的 builder 阶段编出 dist（复用 BuildKit 层缓存），
#   落盘到宿主机 frontend/dist。docker-compose.override.yml 已把它只读挂进
#   WeKnora-frontend:/usr/share/nginx/html，浏览器刷新即可看到新版本。
#   若容器还是旧配置（没挂载），脚本会自动把 dist 拷进容器作为兜底。
#
# 后端：
#   复用 scripts/build-anydoc-image.sh --binary-only 编出带 anydoc 的 WeKnora，
#   先拷到容器内 /app/.WeKnora.new，再用 mv 覆盖（rename 不受 Text file busy
#   限制，可在运行中替换），同步 migrations/versioned 后重启容器。
#
# 与镜像构建的区别：
#   - 不是热加载：后端仍要重启（几秒），只是省掉镜像构建和容器重建。
#   - 容器可写层里的改动会在 `docker compose up --force-recreate` 时丢失，
#     退回镜像内版本；前端走宿主机挂载，重建后依然生效。
#
# 用法：
#   scripts/quick-update.sh                     # 前端 + 后端（app）
#   scripts/quick-update.sh --frontend          # 只更新前端
#   scripts/quick-update.sh --backend           # 只更新后端
#   scripts/quick-update.sh --target meeting    # 后端二进制同时替换会议实例
#   scripts/quick-update.sh --no-restart        # 只准备产物，不重启容器
#   scripts/quick-update.sh -h                  # 查看帮助
#
# 环境变量：
#   FRONTEND_CONTAINER  前端容器名，默认 WeKnora-frontend
#   APP_CONTAINER       主应用容器名，默认 WeKnora-app
#   MEETING_CONTAINER   会议实例容器名，默认 WeKnora-meeting
#   MEETING_RUNTIME_DIR 会议实例 /app 对应的宿主目录，默认 deploy/meeting/runtime

set -euo pipefail

# Git-Bash/MSYS 会改写容器内 POSIX 路径，必须关闭；宿主机路径用 cygpath -w 转换
export MSYS_NO_PATHCONV=1
export MSYS2_ARG_CONV_EXCL='*'

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
WIN_ROOT="$(cygpath -w "$ROOT_DIR")"

FRONTEND_CONTAINER="${FRONTEND_CONTAINER:-WeKnora-frontend}"
APP_CONTAINER="${APP_CONTAINER:-WeKnora-app}"
MEETING_CONTAINER="${MEETING_CONTAINER:-WeKnora-meeting}"
MEETING_RUNTIME_DIR="${MEETING_RUNTIME_DIR:-$ROOT_DIR/deploy/meeting/runtime}"

BUILDER_IMAGE="weknora-ui-builder:local"

DO_FRONTEND=0
DO_BACKEND=0
TARGET=app
NO_RESTART=0

log()  { printf '\033[0;34m[quick-update]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[quick-update]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[0;31m[quick-update]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  sed -n '2,32p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
  exit 0
}

while [ $# -gt 0 ]; do
  case "$1" in
    --frontend)   DO_FRONTEND=1 ;;
    --backend)    DO_BACKEND=1 ;;
    --target)     shift; TARGET="${1:-}" ;;
    --no-restart) NO_RESTART=1 ;;
    -h|--help)    usage ;;
    *) die "未知参数：$1（-h 查看用法）" ;;
  esac
  shift
done

# 不指定分量时默认全量更新
if [ "$DO_FRONTEND" -eq 0 ] && [ "$DO_BACKEND" -eq 0 ]; then
  DO_FRONTEND=1
  DO_BACKEND=1
fi

case "$TARGET" in
  app|meeting|all) ;;
  *) die "不支持的 --target=$TARGET（可选 app / meeting / all）" ;;
esac

command -v docker >/dev/null 2>&1 || die "未找到 docker 命令"

container_exists() { docker inspect "$1" >/dev/null 2>&1; }

# ---------------------------------------------------------------------------
# 前端：编 dist + 同步到容器
# ---------------------------------------------------------------------------
build_frontend_dist() {
  log "构建前端 dist（仅 builder 阶段，复用构建缓存）"
  docker build --target builder \
    -f "$(cygpath -w "$ROOT_DIR/frontend/Dockerfile")" \
    -t "$BUILDER_IMAGE" \
    "$WIN_ROOT"

  # 用临时容器把镜像内的 dist 取到宿主机（覆盖旧文件，保留挂载目录本身）
  local tmp="weknora-dist-$$"
  docker create --name "$tmp" "$BUILDER_IMAGE" >/dev/null
  mkdir -p "$ROOT_DIR/frontend/dist"
  docker cp "$tmp:/app/frontend/dist/." "$(cygpath -w "$ROOT_DIR/frontend/dist")"
  docker rm -f "$tmp" >/dev/null
  log "dist 已更新：frontend/dist"
}

sync_frontend_container() {
  if ! container_exists "$FRONTEND_CONTAINER"; then
    warn "容器 $FRONTEND_CONTAINER 不存在，仅更新宿主机 dist"
    return
  fi

  # 已按 override 挂载了 dist，宿主机文件即是容器内容，无需再拷贝
  if docker inspect "$FRONTEND_CONTAINER" \
       --format '{{range .Mounts}}{{.Destination}} {{end}}' 2>/dev/null |
       grep -q '/usr/share/nginx/html'; then
    log "检测到 dist 挂载，无需拷贝；刷新浏览器即可"
    return
  fi

  # 兜底：旧配置未挂载时，把 dist 拷进容器（重建容器前临时生效）
  warn "容器未挂载 frontend/dist，改用 docker cp 写入（容器重建后会失效）"
  docker exec "$FRONTEND_CONTAINER" sh -c 'rm -rf /tmp/weknora-dist-new' 2>/dev/null || true
  docker cp "$(cygpath -w "$ROOT_DIR/frontend/dist")" \
    "$FRONTEND_CONTAINER:/tmp/weknora-dist-new"
  docker exec "$FRONTEND_CONTAINER" sh -c \
    'rm -rf /usr/share/nginx/html/* && cp -a /tmp/weknora-dist-new/. /usr/share/nginx/html/ && rm -rf /tmp/weknora-dist-new'
  log "dist 已写入容器（nginx 直接读文件，无需 reload）"
}

# ---------------------------------------------------------------------------
# 后端：编二进制 + 准备产物
# ---------------------------------------------------------------------------
build_backend_binary() {
  log "编译后端二进制（带 anydoc），复用 scripts/build-anydoc-image.sh --binary-only"
  bash "$SCRIPT_DIR/build-anydoc-image.sh" --binary-only
  [ -f "$ROOT_DIR/WeKnora" ] || die "编译未产出 $ROOT_DIR/WeKnora"
  log "二进制就绪：WeKnora（$(du -h "$ROOT_DIR/WeKnora" | cut -f1)）"
}

# 等待容器恢复：有 healthcheck 等 healthy，没有则等 running
wait_ready() {
  local ctr="$1" status
  for _ in $(seq 1 40); do
    status="$(docker inspect "$ctr" \
      --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' \
      2>/dev/null || echo unknown)"
    if [ "$status" = "healthy" ] || [ "$status" = "running" ]; then
      log "$ctr 已就绪（$status）"
      return
    fi
    sleep 3
  done
  warn "$ctr 120 秒内未就绪，请查看 docker logs $ctr"
}

deploy_app_binary() {
  local ctr="$APP_CONTAINER"
  container_exists "$ctr" || die "容器 $ctr 不存在，无法替换二进制"

  # 先落到同目录临时名，再 mv 覆盖：运行中的可执行文件不能被直接写入
  docker cp "$(cygpath -w "$ROOT_DIR/WeKnora")" "$ctr:/app/.WeKnora.new"
  docker exec "$ctr" sh -c 'mv -f /app/.WeKnora.new /app/WeKnora && chmod +x /app/WeKnora'

  # 迁移必须与二进制同批更新：AUTO_MIGRATE 以 /app/migrations 为源
  docker cp "$(cygpath -w "$ROOT_DIR/migrations/versioned")" "$ctr:/tmp/versioned.new"
  docker exec "$ctr" sh -c \
    'cp -a /tmp/versioned.new/. /app/migrations/versioned/ && rm -rf /tmp/versioned.new'

  if [ "$NO_RESTART" -eq 1 ]; then
    warn "已跳过重启：新二进制在下次容器重启后生效"
    return
  fi
  docker restart "$ctr" >/dev/null
  wait_ready "$ctr"
}

deploy_meeting_binary() {
  # 会议实例的 /app 是宿主机目录挂载，替换文件后重启即可
  [ -d "$MEETING_RUNTIME_DIR" ] ||
    die "会议实例目录不存在：$MEETING_RUNTIME_DIR"

  local bin="$MEETING_RUNTIME_DIR/wk-meeting"
  if [ -f "$bin" ]; then
    local bak="$bin.bak-$(date +%Y%m%d%H%M%S)"
    cp -f "$bin" "$bak"
    log "已备份旧会议二进制：$(basename "$bak")"
  fi

  cp -f "$ROOT_DIR/WeKnora" "$bin.new"
  chmod +x "$bin.new"
  mv -f "$bin.new" "$bin"
  log "会议二进制已替换：$MEETING_RUNTIME_DIR/wk-meeting"

  if [ "$NO_RESTART" -eq 1 ]; then
    warn "已跳过重启：会议实例下次重启后生效"
    return
  fi
  docker restart "$MEETING_CONTAINER" >/dev/null
  wait_ready "$MEETING_CONTAINER"
}

# ---------------------------------------------------------------------------
main() {
  if [ "$DO_FRONTEND" -eq 1 ]; then
    build_frontend_dist
    sync_frontend_container
  fi

  if [ "$DO_BACKEND" -eq 1 ]; then
    build_backend_binary
    if [ "$TARGET" = "app" ] || [ "$TARGET" = "all" ]; then
      deploy_app_binary
    fi
    if [ "$TARGET" = "meeting" ] || [ "$TARGET" = "all" ]; then
      deploy_meeting_binary
    fi
  fi

  log "完成"
  if [ "$DO_FRONTEND" -eq 1 ]; then
    log "前端：浏览器强制刷新（Ctrl+F5）以丢弃旧缓存"
  fi
}

main "$@"
