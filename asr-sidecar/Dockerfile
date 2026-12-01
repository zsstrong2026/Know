FROM python:3.11-slim-bookworm

ARG TORCH_VARIANT=cpu
ARG APT_MIRROR=""
ARG PIP_INDEX_URL="https://pypi.org/simple"

# APT_MIRROR 允许只写主机名（如 mirrors.tencent.com）：debian.sources 的 URIs
# 需要带协议，只替换主机名会把 "URIs: http://deb.debian.org/debian" 改成
# "URIs: mirrors.tencent.com/debian" 而报 Malformed entry (URI parse)。
# 这里统一补全协议，已带 http(s):// 的保持原样。
RUN if [ -n "$APT_MIRROR" ]; then \
      mirror="$APT_MIRROR"; \
      case "$mirror" in \
        http://*|https://*) ;; \
        *) mirror="https://$mirror" ;; \
      esac; \
      sed -i "s@http://deb.debian.org@${mirror}@g" /etc/apt/sources.list.d/debian.sources; \
    fi \
 && apt-get update && apt-get install -y --no-install-recommends \
      ffmpeg curl libsndfile1 \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /srv
COPY requirements.txt .
RUN pip install --no-cache-dir -i ${PIP_INDEX_URL} \
      --extra-index-url https://download.pytorch.org/whl/${TORCH_VARIANT} \
      -r requirements.txt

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
# 健康检查必须以「模型已加载」为准：端口通了但引擎没加载时不能算 healthy，
# 否则容器显示健康、前端却一直提示「转写服务未启动」。
HEALTHCHECK --start-period=180s --interval=30s --timeout=10s \
  CMD curl -fsS http://localhost:9000/health | grep -q '"loaded":true'

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "9000"]
