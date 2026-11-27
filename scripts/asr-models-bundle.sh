#!/usr/bin/env bash
# 在联网机器上打包 FunASR 权重，供内网部署时 bind mount 到 /models。
#
# 用法：
#   ./scripts/asr-models-bundle.sh ./out
# 产物：
#   ./out/asr-models-YYYYmmdd.tar.gz
set -euo pipefail

OUT_DIR="${1:-./out}"
MODEL_CACHE="${MODELSCOPE_CACHE:-$HOME/.cache/modelscope}"
STAMP="$(date +%Y%m%d)"
TARGET="$OUT_DIR/asr-models-$STAMP.tar.gz"

mkdir -p "$OUT_DIR"

if [ ! -d "$MODEL_CACHE/hub" ]; then
  echo "未找到 ModelScope 缓存：$MODEL_CACHE/hub" >&2
  echo "请先在一台联网机器上启动 sidecar 并完成一次转写，让四个模型落盘。" >&2
  exit 1
fi

tar -czf "$TARGET" -C "$MODEL_CACHE" hub
echo "已生成 $TARGET（顶层条目为 hub/）"
echo ""
echo "内网部署："
echo "  # 1) 解包。目标目录必须先存在，tar -C 不会替你创建。"
echo "  mkdir -p ./asr-models"
echo "  tar -xzf $(basename "$TARGET") -C ./asr-models"
echo "  # 解包后模型位于 ./asr-models/hub/<model-id>/..."
echo ""
echo "  # 2) 让容器看到它们（二选一）："
echo "  #    a) bind mount（推荐）：把 compose 里的 asr-models:/models 换成"
echo "  #       ./asr-models:/models:ro"
echo "  #    b) 保留命名卷/其他挂载：把 MODELSCOPE_CACHE 指向包含 hub/ 的那一层目录"
echo "  #       （容器内默认 /models，即模型需位于 /models/hub；宿主目录则是 ./asr-models）。"
echo "  #       只把 hub/ 本身挂到 /models 是错的，那样会变成 /models/hub/hub。"
