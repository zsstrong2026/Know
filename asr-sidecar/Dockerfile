FROM python:3.11-slim-bookworm

ARG TORCH_VARIANT=cpu
ARG APT_MIRROR=""
ARG PIP_INDEX_URL="https://pypi.org/simple"

RUN if [ -n "$APT_MIRROR" ]; then \
      sed -i "s@http://deb.debian.org@${APT_MIRROR}@g" /etc/apt/sources.list.d/debian.sources; \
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

ENV ASR_DEVICE=auto \
    ASR_MODEL_DIR=/models \
    ASR_MAX_CONCURRENCY=1 \
    ASR_MAX_AUDIO_SECONDS=2400 \
    ASR_ENABLE_SPEAKER=true \
    PYTHONUNBUFFERED=1

EXPOSE 9000
HEALTHCHECK --start-period=180s --interval=30s --timeout=10s \
  CMD curl -fsS http://localhost:9000/health || exit 1

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "9000"]
