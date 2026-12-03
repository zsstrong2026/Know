FROM python:3.11-slim-bookworm

ARG TORCH_VARIANT=cpu
ARG APT_MIRROR=""
ARG PIP_INDEX_URL="https://pypi.org/simple"

RUN if [ -n "$APT_MIRROR" ]; then \
      sed -i "s|http://deb.debian.org|${APT_MIRROR}|g" /etc/apt/sources.list.d/debian.sources; \
    fi \
 && apt-get update && apt-get install -y --no-install-recommends \
      ffmpeg curl libsndfile1 \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /srv
COPY requirements.txt .
# 本地二开：把 PyTorch 索引设为主索引、公共 PyPI 设为附加索引。
# 原写法用 --extra-index-url 时主索引（国内镜像）优先级更高，会装上 CUDA 版 torch
# 并连带下载数 GB nvidia-* 依赖；改为该顺序后可正确安装 +cpu 变体。
RUN pip install --no-cache-dir \
      --index-url https://download.pytorch.org/whl/${TORCH_VARIANT} \
      --extra-index-url ${PIP_INDEX_URL} \
      -r requirements.txt

# 修复：pip 解析多索引时可能把 torchaudio 装成 PyPI 的 CUDA wheel（其依赖 libtorch_cuda.so），
# 与 +cpu 的 torch 不匹配导致 warmup 报 libtorch_cuda.so not found。
# 必须 force-reinstall，否则 pip 认为 2.5.1 已满足而跳过；--no-deps 避免连带重装全部依赖。
RUN pip install --no-cache-dir --force-reinstall --no-deps \
      --index-url https://download.pytorch.org/whl/${TORCH_VARIANT} \
      torch==2.5.1 torchaudio==2.5.1

COPY app/ /srv/app/
COPY tests/ /srv/tests/

# ModelScope 默认往 ~/.cache/modelscope 下载，那样挂到 /models 的命名卷永远是空的。
# 指到 /models 后权重落在 /models/hub，与离线包（tar 内顶层 hub/）的路径一致。
ENV ASR_DEVICE=auto \
    ASR_MODEL_DIR=/models \
    MODELSCOPE_CACHE=/models \
    ASR_MAX_CONCURRENCY=1 \
    ASR_MAX_AUDIO_SECONDS=2400 \
    ASR_ENABLE_SPEAKER=true \
    PYTHONUNBUFFERED=1

EXPOSE 9000
HEALTHCHECK --start-period=180s --interval=30s --timeout=10s \
  CMD curl -fsS http://localhost:9000/health || exit 1

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "9000"]
