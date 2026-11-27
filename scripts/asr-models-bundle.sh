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
echo "已生成 $TARGET"
echo "内网部署："
echo "  tar -xzf $(basename "$TARGET") -C ./asr-models"
echo "  # compose 里把 asr-models 卷改成 ./asr-models:/models:ro"
