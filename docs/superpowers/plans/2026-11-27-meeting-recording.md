# 会议记录（录音转写 · AI 纪要 · 事项识别）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让用户在墨匣里上传会议录音或直接录音，自动得到带时间轴与说话人的转写、可溯源的 AI 纪要、以及需要人工确认的事项候选。

**Architecture:** 新增 FunASR sidecar（独立容器，HTTP/JSON）承担转写；Go 侧以 asynq 后台任务做切片、偏移重排、摘要生成；前端作为工作台的一种条目类型 `kind=meeting` 呈现。音频走现有 `FileService`，元数据与新表 `meeting_recordings`。

**Tech Stack:** Go 1.2x + Gin + GORM + asynq；Python 3.11 + FastAPI + FunASR（paraformer-zh / fsmn-vad / ct-punc / cam++）+ ffmpeg；Vue 3 + TypeScript + TDesign。

**Spec:** [docs/superpowers/specs/2026-11-27-meeting-recording-design.md](../specs/2026-11-27-meeting-recording-design.md)

## Global Constraints

- 迁移文件命名与编号：`migrations/versioned/000179_meeting_recording.{up,down}.sql`，SQL 必须同时兼容 PostgreSQL 与 SQLite（参照既有迁移写法）。
- 所有工作台数据按 `(tenant_id, owner_id)` 过滤；越权一律返回"不存在"，不返回 403。
- 会议录音路由为 **JWT-only**，`/workbench` 组已挂 `middleware.DenyAPIKeyPrincipal()`，新路由沿用。
- 音频单条上限 `MEETING_AUDIO_MAX_MB`（默认 500），保留天数 `MEETING_AUDIO_RETENTION_DAYS`（默认 30，0 = 永久）。
- 转写并发 `TRANSCRIPT_SLICE_CONCURRENCY = 2`；sidecar 单请求超时 900s。
- >40 分钟才切片（20 分钟/片 + 1 秒重叠）；≤40 分钟整段转写。
- 纪要每条必须带 `atMs`，且 `actionItems[].evidence` 必须是原文摘录。
- Go 代码注释用中文，注释解释"为什么"而不是"做什么"；与仓库既有风格一致。
- 不在工作台资产表存音频（`WorkbenchMaxAssetBytes = 20MB`）。
- 前端不手写 URL，一律走 `frontend/src/api/workbench.ts`；owner 不作为参数传递。
- 中文文案进 `frontend/src/i18n/locales/{zh-CN,zh-TW,en-US,ja-JP,ko-KR}/local.ts`，五语言同步。

## 目录与命名决策（相对 spec 的微调）

spec 里写的 `internal/application/service/meeting_recording/` 在 Go 中带下划线不合本仓库惯例（既有 `workbench/`、`insight/`），因此实现用 **`internal/application/service/meetingrecording/`**，包名 `meetingrecording`。其余路径与 spec 一致。

## 文件结构

**新建（Go）**
| 文件 | 职责 |
|---|---|
| `migrations/versioned/000179_meeting_recording.up.sql` / `.down.sql` | 两张表与索引 |
| `internal/types/meeting_recording.go` | 类型、状态常量、`Validate()`、纪要结构 |
| `internal/types/interfaces/meeting_recording.go` | 仓储接口 |
| `internal/application/repository/meeting_recording.go` | GORM 实现 |
| `internal/adapters/asrclient/client.go` | sidecar HTTP 客户端 |
| `internal/adapters/asrclient/client_test.go` | 契约测试（httptest） |
| `internal/application/service/meetingrecording/service.go` | 上传收敛、列表、详情、删除、保留期 |
| `internal/application/service/meetingrecording/chunk.go` | 分片上传与拼装 |
| `internal/application/service/meetingrecording/slice.go` | ffmpeg 切片 + 偏移重排 + 去重 |
| `internal/application/service/meetingrecording/slice_test.go` | 纯函数单测 |
| `internal/application/service/meetingrecording/pipeline.go` | asynq 任务编排 |
| `internal/application/service/meetingrecording/summarize.go` | 结构化纪要生成 |
| `internal/application/service/meetingrecording/summarize_test.go` | JSON 容错与重试 |
| `internal/application/service/meetingrecording/speaker.go` | 说话人改名与摘要重算 |
| `internal/handler/workbench_meeting.go` | HTTP 端点 |
| `asr-sidecar/app/main.py` | FastAPI 应用 |
| `asr-sidecar/app/engine.py` | FunASR 封装（可 mock） |
| `asr-sidecar/requirements.txt` | 依赖 |
| `asr-sidecar/Dockerfile` | CPU/GPU 双镜像 |
| `asr-sidecar/tests/test_api.py` | 端点测试 |
| `scripts/asr-models-bundle.sh` | 离线模型包 |

**修改（Go）**
| 文件 | 改动 |
|---|---|
| `internal/types/workbench.go` | `WorkbenchKindMeeting` 常量；`Validate()` 白名单 |
| `internal/application/service/workbench/items.go:32` | CreateItem kind 校验 |
| `internal/models/asr/asr.go:11` | `Segment` 加 `Speaker` 字段 |
| `internal/types/task.go` | `TypeMeetingChunkFinalize` / `TypeMeetingTranscribe` / `QueueMeeting` |
| `internal/router/task.go` | 注册两个任务 handler |
| `internal/router/routes_workbench.go` | 注册 `/meeting-recordings` |
| `internal/router/router.go` | 传新 handler、feature flag |
| `internal/container/container.go` | Provide 新服务与 handler |
| `internal/config/config.go` | `MeetingsEnabled`、`MeetingRecordingConfig` |
| `internal/handler/session/...`（无需改动，仅确认） | — |

**新建/修改（前端）**
| 文件 | 职责 |
|---|---|
| `frontend/src/types/workbench.ts` | 会议记录类型 |
| `frontend/src/api/workbench.ts` | 8 个 API 函数 |
| `frontend/src/router/index.ts` | 两条路由 |
| `frontend/src/views/workbench/components/WorkbenchNav.vue` | 导航项（gate: meetings） |
| `frontend/src/views/workbench/MeetingsView.vue` | 列表 + 详情容器 |
| `frontend/src/views/workbench/components/MeetingNewDrawer.vue` | 上传/录音抽屉 |
| `frontend/src/views/workbench/components/MeetingDetail.vue` | 播放条 + 三 Tab + 侧栏 |
| `frontend/src/composables/useMeetingRecorder.ts` | 边录边传 |
| `frontend/src/composables/useMeetingRecorder.test.ts` | 单测 |

---

## M1 · sidecar（Task 1–3）

### Task 1: sidecar 骨架与健康检查

**Files:**
- Create: `asr-sidecar/requirements.txt`
- Create: `asr-sidecar/app/__init__.py`
- Create: `asr-sidecar/app/engine.py`
- Create: `asr-sidecar/app/main.py`
- Create: `asr-sidecar/tests/test_api.py`
- Create: `asr-sidecar/Dockerfile`
- Create: `asr-sidecar/.dockerignore`

**Interfaces:**
- Produces: `GET /health` → `{"status":"ok","engine":"funasr","version":str,"device":str,"loaded":bool}`；`GET /models` → `{"asr":str,"vad":str,"punc":str,"spk":str}`。Task 2 在此之上加 `/transcribe`。

- [ ] **Step 1: 写失败的测试**

`asr-sidecar/tests/test_api.py`:

```python
from fastapi.testclient import TestClient

from app.main import app


def test_health_reports_not_loaded_before_warmup():
    with TestClient(app) as client:
        body = client.get("/health").json()
    assert body["status"] == "ok"
    assert body["engine"] == "funasr"
    assert isinstance(body["loaded"], bool)


def test_models_lists_four_models():
    with TestClient(app) as client:
        body = client.get("/models").json()
    assert set(body) == {"asr", "vad", "punc", "spk"}
    assert body["vad"] == "fsmn-vad"
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd asr-sidecar && python -m pytest tests/test_api.py -q`
Expected: FAIL，`ModuleNotFoundError: No module named 'app'`

- [ ] **Step 3: 写最小实现**

`asr-sidecar/requirements.txt`:

```
fastapi==0.115.6
uvicorn[standard]==0.34.0
python-multipart==0.0.20
funasr==1.2.6
modelscope==1.22.0
numpy<2
soundfile==0.12.1
pytest==8.3.4
httpx==0.28.1
```

`asr-sidecar/app/__init__.py`: 空文件。

`asr-sidecar/app/engine.py`:

```python
"""FunASR 推理封装。

把模型加载与推理隔离在一个类里，测试可以替换成假的实现，
不必在 CI 上下载几百 MB 权重。
"""
from __future__ import annotations

import os
import threading
from dataclasses import dataclass


@dataclass
class Segment:
    start_ms: int
    end_ms: int
    text: str
    speaker: str


class Engine:
    """真实实现延迟加载；构造时不碰磁盘。"""

    def __init__(self) -> None:
        self.model_name = os.getenv("ASR_SIDECAR_MODEL", "paraformer-zh")
        self.device = os.getenv("ASR_DEVICE", "auto")
        self.loaded = False
        self._lock = threading.Lock()
        self._model = None

    def warmup(self) -> None:
        """后台线程调用；加载失败只记录，健康检查保持 not loaded。"""
        try:
            from funasr import AutoModel

            model = AutoModel(
                model=self.model_name,
                vad_model="fsmn-vad",
                punc_model="ct-punc",
                spk_model="cam++",
                disable_update=True,
                device="cpu" if self.device in ("cpu", "auto") else self.device,
            )
            with self._lock:
                self._model = model
                self.loaded = True
        except Exception as exc:  # noqa: BLE001 - 启动失败不应杀死进程
            print(f"[asr-sidecar] warmup failed: {exc}", flush=True)

    def transcribe(self, wav_path: str, language: str, hotwords: str, offset_ms: int) -> dict:
        raise NotImplementedError("Task 2 实现")
```

`asr-sidecar/app/main.py`:

```python
"""墨匣 ASR sidecar：只在内网被 Go 侧调用，无鉴权（同 docreader 现状）。"""
from __future__ import annotations

import os
import threading
from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.engine import Engine

VERSION = "1.0.0"

engine = Engine()


@asynccontextmanager
async def lifespan(_: FastAPI):
    # 预热放后台线程：加载 20–40 秒，不能阻塞健康检查端口起来。
    threading.Thread(target=engine.warmup, daemon=True).start()
    yield


app = FastAPI(title="weknora-asr-sidecar", version=VERSION, lifespan=lifespan)


@app.get("/health")
def health() -> dict:
    return {
        "status": "ok",
        "engine": "funasr",
        "version": VERSION,
        "device": engine.device,
        "loaded": engine.loaded,
    }


@app.get("/models")
def models() -> dict:
    return {
        "asr": engine.model_name,
        "vad": "fsmn-vad",
        "punc": "ct-punc",
        "spk": "cam++" if os.getenv("ASR_ENABLE_SPEAKER", "true") == "true" else "",
    }
```

`asr-sidecar/Dockerfile`:

```dockerfile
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
```

`asr-sidecar/.dockerignore`:

```
__pycache__
*.pyc
.pytest_cache
models/
```

- [ ] **Step 4: 运行测试确认通过**

Run: `cd asr-sidecar && pip install -r requirements.txt && python -m pytest tests/test_api.py -q`
Expected: `2 passed`

- [ ] **Step 5: 提交**

```bash
git add asr-sidecar/
git commit -m "feat(asr-sidecar): 骨架与健康检查端点"
```

---

### Task 2: `/transcribe` 端点

**Files:**
- Modify: `asr-sidecar/app/engine.py`（实现 `transcribe`）
- Modify: `asr-sidecar/app/main.py`（加端点）
- Modify: `asr-sidecar/tests/test_api.py`

**Interfaces:**
- Consumes: Task 1 的 `Engine`
- Produces: `POST /transcribe`（multipart: `file`, `language?`, `hotwords?`, `offset_ms?`, `speaker?`）→ `{"text":str,"durationMs":int,"segments":[{"startMs","endMs","text","speaker"}],"speakers":[str],"engine":{...}}`；错误 → `{"error":{"code","message"}}`，400/413/500。

- [ ] **Step 1: 写失败的测试**

追加到 `asr-sidecar/tests/test_api.py`:

```python
import io

import pytest

from app.main import engine


class FakeEngine:
    """固定返回两个句子，验证 offset 由服务端加、时间戳单调。"""

    model_name = "paraformer-zh"
    device = "cpu"
    loaded = True

    def transcribe(self, wav_path, language, hotwords, offset_ms):
        base = offset_ms
        return {
            "text": "我们先过一下进度。好。",
            "durationMs": 9000,
            "segments": [
                {"startMs": base + 1240, "endMs": base + 4680, "text": "我们先过一下进度。", "speaker": "spk0"},
                {"startMs": base + 5200, "endMs": base + 6100, "text": "好。", "speaker": "spk1"},
            ],
            "speakers": ["spk0", "spk1"],
        }


@pytest.fixture()
def fake_engine(monkeypatch):
    fake = FakeEngine()
    monkeypatch.setattr("app.main.engine", fake)
    return fake


def test_transcribe_applies_offset_and_returns_segments(fake_engine):
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
            data={"offset_ms": "1200000", "language": "zh"},
        )
    assert resp.status_code == 200
    body = resp.json()
    assert body["segments"][0]["startMs"] == 1201240
    assert body["segments"][1]["startMs"] == 1205200
    assert body["speakers"] == ["spk0", "spk1"]


def test_transcribe_rejects_missing_file():
    with TestClient(app) as client:
        resp = client.post("/transcribe", data={"language": "zh"})
    assert resp.status_code == 422


def test_transcribe_rejects_bad_mime(fake_engine):
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.txt", io.BytesIO(b"hello"), "text/plain")},
        )
    assert resp.status_code == 400
    assert resp.json()["error"]["code"] == "unsupported_format"
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd asr-sidecar && python -m pytest tests/test_api.py -q -k transcribe`
Expected: FAIL，`404 Not Found`（端点不存在）

- [ ] **Step 3: 写最小实现**

`asr-sidecar/app/engine.py` 的 `transcribe` 替换为真实实现：

```python
    def transcribe(self, wav_path: str, language: str, hotwords: str, offset_ms: int) -> dict:
        if not self.loaded or self._model is None:
            raise RuntimeError("engine not loaded")
        kwargs: dict = {"input": wav_path, "batch_size_s": 300, "sentence_timestamp": True}
        if language:
            kwargs["language"] = language
        if hotwords:
            kwargs["hotword"] = hotwords
        result = self._model.generate(**kwargs)
        first = result[0] if result else {}
        raw = first.get("sentence_info") or []
        segments = []
        for item in raw:
            speaker_id = item.get("spk")
            segments.append({
                "startMs": int(item.get("start", 0)) + offset_ms,
                "endMs": int(item.get("end", 0)) + offset_ms,
                "text": str(item.get("text", "")).strip(),
                "speaker": f"spk{speaker_id}" if speaker_id is not None else "spk0",
            })
        speakers = sorted({s["speaker"] for s in segments})
        text = "".join(s["text"] for s in segments) or str(first.get("text", ""))
        duration_ms = int(first.get("duration", 0) * 1000) if first.get("duration") else (
            segments[-1]["endMs"] - offset_ms if segments else 0
        )
        return {"text": text, "durationMs": duration_ms, "segments": segments, "speakers": speakers}
```

`asr-sidecar/app/main.py` 追加：

```python
import os
import tempfile

from fastapi import FastAPI, File, Form, HTTPException, UploadFile

MAX_AUDIO_SECONDS = int(os.getenv("ASR_MAX_AUDIO_SECONDS", "2400"))
ALLOWED_MIME_PREFIX = "audio/"
# ffmpeg 抽轨后统一成 wav；也接受 video 容器，由 Go 侧先抽轨，这里只兜底 audio/*。
ALLOWED_MIME_EXTRA = {"video/mp4", "video/quicktime", "application/octet-stream"}


@app.post("/transcribe")
async def transcribe(
    file: UploadFile = File(...),
    language: str = Form(""),
    hotwords: str = Form(""),
    offset_ms: int = Form(0),
    speaker: bool = Form(True),
) -> dict:
    if not (file.content_type or "").startswith(ALLOWED_MIME_PREFIX) \
            and file.content_type not in ALLOWED_MIME_EXTRA:
        raise HTTPException(
            status_code=400,
            detail={"code": "unsupported_format", "message": f"unsupported mime {file.content_type}"},
        )
    data = await file.read()
    if not data:
        raise HTTPException(status_code=400, detail={"code": "empty_file", "message": "empty upload"})
    suffix = os.path.splitext(file.filename or "a.wav")[1] or ".wav"
    with tempfile.NamedTemporaryFile(suffix=suffix, delete=True) as tmp:
        tmp.write(data)
        tmp.flush()
        try:
            result = engine.transcribe(tmp.name, language, hotwords, offset_ms)
        except RuntimeError as exc:
            raise HTTPException(
                status_code=503,
                detail={"code": "engine_not_loaded", "message": str(exc)},
            ) from exc
        except Exception as exc:  # noqa: BLE001
            raise HTTPException(
                status_code=500,
                detail={"code": "engine_failed", "message": str(exc)},
            ) from exc
    result["engine"] = {"asr": engine.model_name, "spk": "cam++", "device": engine.device}
    return result
```

`main.py` 顶部再加一个异常处理器，把 `detail` 里的 `code/message` 摊平成契约里的形状：

```python
from fastapi.responses import JSONResponse
from starlette.exceptions import HTTPException as StarletteHTTPException


@app.exception_handler(StarletteHTTPException)
async def http_exception_handler(_request, exc: StarletteHTTPException):
    detail = exc.detail
    if isinstance(detail, dict) and "code" in detail:
        return JSONResponse(status_code=exc.status_code, content={"error": detail})
    return JSONResponse(
        status_code=exc.status_code,
        content={"error": {"code": "bad_request", "message": str(detail)}},
    )
```

- [ ] **Step 4: 运行测试确认通过**

Run: `cd asr-sidecar && python -m pytest tests/test_api.py -q`
Expected: `5 passed`

- [ ] **Step 5: 提交**

```bash
git add asr-sidecar/
git commit -m "feat(asr-sidecar): 转写端点与时间戳偏移"
```

---

### Task 3: compose 编排、环境变量与离线模型包

**Files:**
- Modify: `docker-compose.yml`（新增 `asr-sidecar` 服务与 `asr-models` 卷）
- Modify: `.env.example`（新增 8 个变量）
- Create: `scripts/asr-models-bundle.sh`

**Interfaces:**
- Produces: 容器内可达地址 `asr-sidecar:9000`；volume `asr-models`；环境变量见 `.env.example`。

- [ ] **Step 1: 加 compose 服务**

在 `docker-compose.yml` 的 `docreader:` 服务块之后插入：

```yaml
  asr-sidecar:
    image: wechatopenai/weknora-asr:${WEKNORA_VERSION:-latest}
    build:
      context: ./asr-sidecar
      args:
        TORCH_VARIANT: ${ASR_TORCH_VARIANT:-cpu}
        PIP_INDEX_URL: ${PIP_INDEX_URL:-https://pypi.org/simple}
        APT_MIRROR: ${APT_MIRROR:-}
    container_name: WeKnora-asr
    # 仅在内网被 app 调用，不映射到宿主机（同 docreader 的安全边界）。
    expose:
      - "9000"
    volumes:
      - asr-models:/models
    environment:
      - TZ=${TZ:-Asia/Shanghai}
      - ASR_DEVICE=${ASR_DEVICE:-auto}
      - ASR_SIDECAR_MODEL=${ASR_SIDECAR_MODEL:-paraformer-zh}
      - ASR_MAX_CONCURRENCY=${ASR_MAX_CONCURRENCY:-1}
      - ASR_MAX_AUDIO_SECONDS=${ASR_MAX_AUDIO_SECONDS:-2400}
      - ASR_ENABLE_SPEAKER=${ASR_ENABLE_SPEAKER:-true}
      - MODEL_SCOPE=${MODEL_SCOPE:-}
      - HF_ENDPOINT=${HF_ENDPOINT:-}
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:9000/health"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 180s
    networks:
      - WeKnora-network
    restart: unless-stopped
```

在 `volumes:` 段追加：

```yaml
  asr-models:
```

- [ ] **Step 2: 加 app 侧环境变量**

在 `docker-compose.yml` 的 `app.environment` 里追加：

```yaml
      - ASR_SIDECAR_ENABLED=${ASR_SIDECAR_ENABLED:-true}
      - ASR_SIDECAR_ADDR=${ASR_SIDECAR_ADDR:-asr-sidecar:9000}
      - ASR_SIDECAR_TIMEOUT=${ASR_SIDECAR_TIMEOUT:-900}
      - MEETING_AUDIO_MAX_MB=${MEETING_AUDIO_MAX_MB:-500}
      - MEETING_AUDIO_RETENTION_DAYS=${MEETING_AUDIO_RETENTION_DAYS:-30}
```

注意：**不**给 app 加 `depends_on: asr-sidecar`——sidecar 挂掉不应拖垮应用启动，只让转写任务报错。

- [ ] **Step 3: 写 `.env.example` 段落**

追加：

```
# ==================== 会议记录 / ASR sidecar ====================
# 关闭后会议记录功能整体隐藏（前端按 feature flag 判定），适合 Lite 与不需要该功能的部署。
ASR_SIDECAR_ENABLED=true
ASR_SIDECAR_ADDR=asr-sidecar:9000
# 单次转写请求超时（秒）。20 分钟音频在 CPU 上约 2–6 分钟，留足余量。
ASR_SIDECAR_TIMEOUT=900
# cpu | cuda。auto 由 sidecar 自行探测。
ASR_DEVICE=auto
# 构建镜像时的 torch 变体：cpu | cu121
ASR_TORCH_VARIANT=cpu
# paraformer-zh（与既有部署一致）| SenseVoice-Small（更快更准，结果会有差异）
ASR_SIDECAR_MODEL=paraformer-zh
ASR_MAX_CONCURRENCY=1
# sidecar 侧安全阀：超过该时长直接拒绝，迫使 Go 侧切片。
ASR_MAX_AUDIO_SECONDS=2400
ASR_ENABLE_SPEAKER=true
# 单条录音上限与保留期（0 = 永久保留）
MEETING_AUDIO_MAX_MB=500
MEETING_AUDIO_RETENTION_DAYS=30
```

- [ ] **Step 4: 写离线模型包脚本**

`scripts/asr-models-bundle.sh`:

```bash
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
```

- [ ] **Step 5: 验证 compose 语法与脚本可执行**

```bash
chmod +x scripts/asr-models-bundle.sh
docker compose config > /dev/null && echo "compose OK"
bash -n scripts/asr-models-bundle.sh && echo "script OK"
```

Expected: 两行 OK

- [ ] **Step 6: 提交**

```bash
git add docker-compose.yml .env.example scripts/asr-models-bundle.sh
git commit -m "feat(asr-sidecar): compose 编排、环境变量与离线模型包"
```

---

## M2 · Go 后端（Task 4–12）

### Task 4: 迁移与类型

**Files:**
- Create: `migrations/versioned/000179_meeting_recording.up.sql`
- Create: `migrations/versioned/000179_meeting_recording.down.sql`
- Create: `migrations/sqlite/000079_meeting_recording.up.sql`
- Create: `migrations/sqlite/000079_meeting_recording.down.sql`
- Create: `internal/types/meeting_recording.go`
- Test: `internal/types/meeting_recording_test.go`

**Interfaces:**
- Produces:
  - 常量 `MeetingSourceUpload` / `MeetingSourceMic`
  - 常量 `MeetingStatusUploading|Queued|Preprocessing|Transcribing|Summarizing|Ready|Partial|Failed|Cancelled`（值即字符串）
  - 常量 `MeetingErrEngineUnavailable|UnsupportedFormat|AudioTooLarge|SummaryFailed|QuotaExceeded`
  - `MeetingSegment{StartMs,EndMs int64; Text,Speaker string}`
  - `MeetingPoint{Text string; AtMs int64}`
  - `MeetingActionItem{Description,Owner,Due,Evidence string; AtMs int64}`
  - `MeetingSummary{Title,DurationMin,Attendees,KeyPoints,Decisions,OpenQuestions,Blockers,ActionItems}`
  - `SliceState{Total int; Done int; Failed []int}`
  - `MeetingRecording` + `Validate()` + `IsTerminal()` + `HasTranscript()`
  - `MeetingRecordingChunk`

**注意**：仓库已有 `types.JSON`（`internal/types/json.go:11`，`type JSON json.RawMessage`），四列 JSON 字段直接用它；`len(r.Segments) > 0` 可用。

- [ ] **Step 1: 写失败的测试**

`internal/types/meeting_recording_test.go`:

```go
package types

import (
	"testing"
	"time"
)

func baseMeeting() *MeetingRecording {
	now := time.Now().UTC()
	return &MeetingRecording{
		ID: "r1", TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Source: MeetingSourceUpload, Status: MeetingStatusQueued,
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestMeetingRecordingValidateRejectsUnknownStatus(t *testing.T) {
	r := baseMeeting()
	r.Status = "weird"
	if err := r.Validate(); err == nil {
		t.Fatal("expected error for unknown status")
	}
}

func TestMeetingRecordingValidateRejectsUnknownSource(t *testing.T) {
	r := baseMeeting()
	r.Source = "tape"
	if err := r.Validate(); err == nil {
		t.Fatal("expected error for unknown source")
	}
}

func TestMeetingRecordingValidateAcceptsPartial(t *testing.T) {
	r := baseMeeting()
	r.Status = MeetingStatusPartial
	if err := r.Validate(); err != nil {
		t.Fatalf("partial is a valid terminal status: %v", err)
	}
	if !r.IsTerminal() {
		t.Fatal("partial must be terminal")
	}
}

func TestMeetingRecordingRequiresItemID(t *testing.T) {
	r := baseMeeting()
	r.ItemID = ""
	if err := r.Validate(); err == nil {
		t.Fatal("expected error when item_id is empty")
	}
}

func TestMeetingRecordingHasTranscript(t *testing.T) {
	r := baseMeeting()
	if r.HasTranscript() {
		t.Fatal("empty segments must not count as transcript")
	}
	r.Segments = JSON(`[{"startMs":0,"endMs":1000,"text":"好","speaker":"spk0"}]`)
	if !r.HasTranscript() {
		t.Fatal("non-empty segments must count as transcript")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/types/ -run TestMeetingRecording -v`
Expected: FAIL，`undefined: MeetingRecording`

- [ ] **Step 3: 写类型**

`internal/types/meeting_recording.go`:

```go
package types

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// 会议记录的采集来源。
const (
	MeetingSourceUpload = "upload"
	MeetingSourceMic    = "mic"
)

// 会议记录状态机（spec §3.4）。
//
// partial 是终态而不是错误码：转写已产出可用内容，但有片段缺失。
// 这样前端只读一个字段就能决定展示方式，不用同时看 status 与 error_code。
const (
	MeetingStatusUploading     = "uploading"
	MeetingStatusQueued        = "queued"
	MeetingStatusPreprocessing = "preprocessing"
	MeetingStatusTranscribing  = "transcribing"
	MeetingStatusSummarizing   = "summarizing"
	MeetingStatusReady         = "ready"
	MeetingStatusPartial       = "partial"
	MeetingStatusFailed        = "failed"
	MeetingStatusCancelled     = "cancelled"
)

// 错误码（spec §9）。片段缺失不占错误码，记在 SliceState.Failed。
const (
	MeetingErrEngineUnavailable = "engine_unavailable"
	MeetingErrUnsupportedFormat = "unsupported_format"
	MeetingErrAudioTooLarge     = "audio_too_large"
	MeetingErrSummaryFailed     = "summary_failed"
	MeetingErrQuotaExceeded     = "quota_exceeded"
)

var (
	ErrMeetingUnknownStatus = errors.New("unknown meeting recording status")
	ErrMeetingUnknownSource = errors.New("unknown meeting recording source")
	ErrMeetingMissingItem   = errors.New("meeting recording requires item_id")
	ErrMeetingMissingID     = errors.New("meeting recording requires id")
)

// MeetingSegment 是时间轴上的一句话。
type MeetingSegment struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
}

// MeetingPoint 是纪要里带时间点的一条。
//
// 每条都带 AtMs 是本方案与 AFFiNE 的核心差异：结论必须能回听核对。
type MeetingPoint struct {
	Text string `json:"text"`
	AtMs int64  `json:"atMs"`
}

// MeetingActionItem 是事项候选。
//
// Evidence 必须是原文摘录，用来挡住模型自由发挥；Owner 来自说话人映射，
// 未识别时为空串，前端显示「负责人待补」。
type MeetingActionItem struct {
	Description string `json:"description"`
	Owner       string `json:"owner"`
	Due         string `json:"due,omitempty"`
	Evidence    string `json:"evidence"`
	AtMs        int64  `json:"atMs"`
}

// MeetingSummary 是结构化纪要（spec §3.5）。
type MeetingSummary struct {
	Title         string              `json:"title"`
	DurationMin   int                 `json:"durationMinutes"`
	Attendees     []string            `json:"attendees"`
	KeyPoints     []MeetingPoint      `json:"keyPoints"`
	Decisions     []MeetingPoint      `json:"decisions"`
	OpenQuestions []MeetingPoint      `json:"openQuestions"`
	Blockers      []MeetingPoint      `json:"blockers"`
	ActionItems   []MeetingActionItem `json:"actionItems"`
}

// SliceState 记录切片转写进度与失败片号。
type SliceState struct {
	Total  int   `json:"total"`
	Done   int   `json:"done"`
	Failed []int `json:"failed"`
}

// MeetingRecording 是一条会议录音的元数据与产物。
//
// 音频与转写体积大、更新频繁，因此独立成表，不复用 workbench_items 的 YDoc。
type MeetingRecording struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id"`
	OwnerID  string `json:"owner_id" gorm:"type:varchar(36);index"`
	ItemID   string `json:"item_id" gorm:"type:varchar(36);index"`
	Source   string `json:"source" gorm:"type:varchar(16);not null"`
	Status   string `json:"status" gorm:"type:varchar(24);not null"`
	Title    string `json:"title" gorm:"type:text;not null"`

	AudioPath      string     `json:"-" gorm:"column:audio_path;type:text"`
	AudioMime      string     `json:"audio_mime" gorm:"type:varchar(64)"`
	AudioBytes     int64      `json:"audio_bytes"`
	DurationMs     int64      `json:"duration_ms"`
	AudioExpiresAt *time.Time `json:"audio_expires_at"`

	Language    string `json:"language" gorm:"type:varchar(16);not null;default:'zh'"`
	ASRModelID  string `json:"asr_model_id" gorm:"type:varchar(64)"`
	ChatModelID string `json:"chat_model_id" gorm:"type:varchar(64)"`
	Hotwords    string `json:"hotwords" gorm:"type:text"`

	Segments    JSON `json:"segments,omitempty" gorm:"column:segments;type:jsonb"`
	SpeakerMap  JSON `json:"speaker_map,omitempty" gorm:"column:speaker_map;type:jsonb"`
	SummaryJSON JSON `json:"summary,omitempty" gorm:"column:summary_json;type:jsonb"`
	SliceState  JSON `json:"slice_state,omitempty" gorm:"column:slice_state;type:jsonb"`

	ErrorCode    string `json:"error_code" gorm:"type:varchar(32)"`
	ErrorMessage string `json:"error_message" gorm:"type:text"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// Validate 只校验能独立判定的不变量；归属由服务层校验。
func (r *MeetingRecording) Validate() error {
	if r == nil || r.ID == "" {
		return ErrMeetingMissingID
	}
	if r.ItemID == "" {
		return ErrMeetingMissingItem
	}
	switch r.Source {
	case MeetingSourceUpload, MeetingSourceMic:
	default:
		return fmt.Errorf("%w: %q", ErrMeetingUnknownSource, r.Source)
	}
	switch r.Status {
	case MeetingStatusUploading, MeetingStatusQueued, MeetingStatusPreprocessing,
		MeetingStatusTranscribing, MeetingStatusSummarizing, MeetingStatusReady,
		MeetingStatusPartial, MeetingStatusFailed, MeetingStatusCancelled:
	default:
		return fmt.Errorf("%w: %q", ErrMeetingUnknownStatus, r.Status)
	}
	return nil
}

// IsTerminal 报告状态是否已不再变化。
func (r *MeetingRecording) IsTerminal() bool {
	switch r.Status {
	case MeetingStatusReady, MeetingStatusPartial, MeetingStatusFailed, MeetingStatusCancelled:
		return true
	}
	return false
}

// HasTranscript 报告是否已有可用转写（用于「只重跑摘要」）。
func (r *MeetingRecording) HasTranscript() bool {
	return len(r.Segments) > 0
}

// MeetingRecordingChunk 是边录边传的一片。
//
// 唯一索引 (recording_id, seq) 让重传天然幂等：同一片传两次不会产生两行。
type MeetingRecordingChunk struct {
	ID          string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	RecordingID string    `json:"recording_id" gorm:"type:varchar(36);index"`
	Seq         int       `json:"seq"`
	StartMs     int64     `json:"start_ms"`
	Bytes       int64     `json:"bytes"`
	StoragePath string    `json:"-" gorm:"column:storage_path;type:text"`
	CreatedAt   time.Time `json:"created_at"`
}
```

- [ ] **Step 4: 写迁移**

`migrations/versioned/000179_meeting_recording.up.sql`:

```sql
-- Migration: 000179_meeting_recording
-- Description: 会议记录（录音转写 / 纪要 / 事项候选）

CREATE TABLE IF NOT EXISTS meeting_recordings (
  id                varchar(36)  PRIMARY KEY,
  tenant_id         bigint       NOT NULL,
  owner_id          varchar(36)  NOT NULL,
  item_id           varchar(36)  NOT NULL,
  source            varchar(16)  NOT NULL,
  status            varchar(24)  NOT NULL,
  title             text         NOT NULL DEFAULT '',
  audio_path        text         NOT NULL DEFAULT '',
  audio_mime        varchar(64)  NOT NULL DEFAULT '',
  audio_bytes       bigint       NOT NULL DEFAULT 0,
  duration_ms       bigint       NOT NULL DEFAULT 0,
  audio_expires_at  timestamptz  NULL,
  language          varchar(16)  NOT NULL DEFAULT 'zh',
  asr_model_id      varchar(64)  NOT NULL DEFAULT '',
  chat_model_id     varchar(64)  NOT NULL DEFAULT '',
  hotwords          text         NOT NULL DEFAULT '',
  segments          jsonb        NULL,
  speaker_map       jsonb        NULL,
  summary_json      jsonb        NULL,
  slice_state       jsonb        NULL,
  error_code        varchar(32)  NOT NULL DEFAULT '',
  error_message     text         NOT NULL DEFAULT '',
  created_at        timestamptz  NOT NULL,
  updated_at        timestamptz  NOT NULL,
  deleted_at        timestamptz  NULL
);

CREATE INDEX IF NOT EXISTS idx_mr_owner_created
  ON meeting_recordings (tenant_id, owner_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mr_item
  ON meeting_recordings (item_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_mr_expiry
  ON meeting_recordings (audio_expires_at) WHERE audio_expires_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS meeting_recording_chunks (
  id            varchar(36) PRIMARY KEY,
  recording_id  varchar(36) NOT NULL,
  seq           int         NOT NULL,
  start_ms      bigint      NOT NULL,
  bytes         bigint      NOT NULL,
  storage_path  text        NOT NULL,
  created_at    timestamptz NOT NULL,
  CONSTRAINT uq_mrc_recording_seq UNIQUE (recording_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_mrc_recording
  ON meeting_recording_chunks (recording_id, seq);
```

`migrations/versioned/000179_meeting_recording.down.sql`:

```sql
DROP TABLE IF EXISTS meeting_recording_chunks;
DROP TABLE IF EXISTS meeting_recordings;
```

`migrations/sqlite/000079_meeting_recording.up.sql`: 与 versioned 相同，仅两处替换：
- `timestamptz` → `datetime`
- `jsonb` → `TEXT`
- 部分索引 `WHERE deleted_at IS NULL` / `WHERE audio_expires_at IS NOT NULL` 在 SQLite 下改为普通索引（去掉 WHERE 子句）

`migrations/sqlite/000079_meeting_recording.down.sql`: 同 versioned down。

- [ ] **Step 5: 运行测试确认通过**

Run: `go build ./... && go test ./internal/types/ -run TestMeetingRecording -v`
Expected: PASS（5 个测试）

- [ ] **Step 6: 暂不提交，与 Task 5 一起提交**

避免「类型有了但没有使用方」的中间态。

---

### Task 5: 仓储接口与实现

**Files:**
- Create: `internal/types/interfaces/meeting_recording.go`
- Create: `internal/application/repository/meeting_recording.go`
- Test: `internal/application/repository/meeting_recording_test.go`

**Interfaces:**
- Consumes: Task 4 的类型
- Produces: `interfaces.MeetingRecordingRepository`：

```go
CreateRecording(ctx, r *types.MeetingRecording) error
GetRecording(ctx, tenantID uint64, ownerID, id string) (*types.MeetingRecording, error)
ListRecordings(ctx, tenantID uint64, ownerID string, limit int) ([]*types.MeetingRecording, error)
ListByItem(ctx, tenantID uint64, ownerID, itemID string) ([]*types.MeetingRecording, error)
UpdateFields(ctx, tenantID uint64, ownerID, id string, fields map[string]any) error
SoftDelete(ctx, tenantID uint64, ownerID, id string) error
ListExpiredAudio(ctx, now time.Time, limit int) ([]*types.MeetingRecording, error)
ClearAudio(ctx, id string) error
UpsertChunk(ctx, c *types.MeetingRecordingChunk) error
ListChunks(ctx, recordingID string) ([]*types.MeetingRecordingChunk, error)
DeleteChunks(ctx, recordingID string) error
```

- [ ] **Step 1: 写失败的测试**

`internal/application/repository/meeting_recording_test.go`（仓库没有共享的 test-DB helper，每个测试自建 sqlite 内存库，参照 `agent_grant_repository_test.go:16`）：

```go
package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
)

func newMeetingDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.MeetingRecording{}, &types.MeetingRecordingChunk{}))
	return db
}

func newMeetingRow(id string) *types.MeetingRecording {
	now := time.Now().UTC()
	return &types.MeetingRecording{
		ID: id, TenantID: 1, OwnerID: "u1", ItemID: "item-1",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusQueued,
		Title: "周会", CreatedAt: now, UpdatedAt: now,
	}
}

func TestMeetingRecordingCreateAndGetIsScopedByOwner(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, "周会", got.Title)

	_, err = repo.GetRecording(ctx, 1, "u2", "r1")
	require.Error(t, err)
}

func TestMeetingRecordingUpdateFieldsDropsUnknownColumns(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	require.NoError(t, repo.UpdateFields(ctx, 1, "u1", "r1", map[string]any{
		"status":   types.MeetingStatusTranscribing,
		"owner_id": "attacker",
	}))

	got, err := repo.GetRecording(ctx, 1, "u1", "r1")
	require.NoError(t, err)
	require.Equal(t, types.MeetingStatusTranscribing, got.Status)
	require.Equal(t, "u1", got.OwnerID)
}

func TestMeetingRecordingChunkUpsertIsIdempotent(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()
	require.NoError(t, repo.CreateRecording(ctx, newMeetingRow("r1")))

	require.NoError(t, repo.UpsertChunk(ctx, &types.MeetingRecordingChunk{
		ID: "c1", RecordingID: "r1", Seq: 0, StartMs: 0, Bytes: 100,
		StoragePath: "p1", CreatedAt: time.Now().UTC(),
	}))
	require.NoError(t, repo.UpsertChunk(ctx, &types.MeetingRecordingChunk{
		ID: "c2", RecordingID: "r1", Seq: 0, StartMs: 0, Bytes: 200,
		StoragePath: "p2", CreatedAt: time.Now().UTC(),
	}))

	chunks, err := repo.ListChunks(ctx, "r1")
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	require.EqualValues(t, 200, chunks[0].Bytes)
}

func TestMeetingRecordingListExpiredAudio(t *testing.T) {
	repo := NewMeetingRecordingRepository(newMeetingDB(t))
	ctx := context.Background()

	expired := newMeetingRow("r-expired")
	past := time.Now().Add(-time.Hour)
	expired.AudioExpiresAt = &past
	expired.AudioPath = "meeting/r-expired"
	require.NoError(t, repo.CreateRecording(ctx, expired))

	future := newMeetingRow("r-future")
	next := time.Now().Add(24 * time.Hour)
	future.AudioExpiresAt = &next
	require.NoError(t, repo.CreateRecording(ctx, future))

	rows, err := repo.ListExpiredAudio(ctx, time.Now(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "r-expired", rows[0].ID)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/repository/ -run TestMeetingRecording -v`
Expected: FAIL，`undefined: NewMeetingRecordingRepository`

- [ ] **Step 3: 写接口与实现**

`internal/types/interfaces/meeting_recording.go` 按上面的 Produces 定义，并加注释说明「读取一律按 tenant_id + owner_id 过滤，越权即不存在，不返回 403」。

`internal/application/repository/meeting_recording.go` 要点：

- 列白名单：

```go
var meetingRecordingMutableFields = map[string]bool{
	"status": true, "title": true, "segments": true, "speaker_map": true,
	"summary_json": true, "slice_state": true, "error_code": true,
	"error_message": true, "duration_ms": true, "audio_path": true,
	"audio_mime": true, "audio_bytes": true, "audio_expires_at": true,
	"language": true, "hotwords": true, "asr_model_id": true,
	"chat_model_id": true, "updated_at": true,
}
```

- `UpdateFields` 先过滤白名单，再 `db.Model(&types.MeetingRecording{}).Where(...).Updates(fields)`
- `UpsertChunk` 用 `gorm.io/gorm/clause`：`OnConflict{Columns: []clause.Column{{Name:"recording_id"},{Name:"seq"}}, DoUpdates: clause.AssignmentColumns([]string{"start_ms","bytes","storage_path"})}`
- `ListExpiredAudio`：`WHERE audio_expires_at IS NOT NULL AND audio_expires_at <= ? AND audio_path <> '' AND deleted_at IS NULL`
- `ClearAudio`：把 `audio_path`、`audio_mime`、`audio_bytes` 清零，`audio_expires_at` 置 NULL，`updated_at` 刷新

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/application/repository/ -run TestMeetingRecording -v`
Expected: PASS（4 个测试）

- [ ] **Step 5: 提交**

```bash
git add migrations/ \
        internal/types/meeting_recording.go internal/types/meeting_recording_test.go \
        internal/types/interfaces/meeting_recording.go \
        internal/application/repository/meeting_recording.go \
        internal/application/repository/meeting_recording_test.go
git commit -m "feat(meeting): 类型、迁移与仓储"
```

---

### Task 6: 扩展 workbench kind 与 asr.Segment

**Files:**
- Modify: `internal/types/workbench.go:17-18`、`:309`、`:277` 附近
- Modify: `internal/application/service/workbench/items.go:32`、`applyJournalAndMode`
- Modify: `internal/models/asr/asr.go:11`
- Test: `internal/types/workbench_meeting_test.go`

**Interfaces:**
- Produces: `types.WorkbenchKindMeeting = "meeting"`；`(*WorkbenchItem).IsMeeting() bool`；`asr.Segment.Speaker string`

- [ ] **Step 1: 写失败的测试**

`internal/types/workbench_meeting_test.go`:

```go
package types

import "testing"

func TestWorkbenchItemMeetingKindIsValid(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	if err := it.Validate(); err != nil {
		t.Fatalf("meeting kind should be valid: %v", err)
	}
	if !it.IsMeeting() {
		t.Fatal("IsMeeting should be true")
	}
}

func TestMeetingItemCannotCarryJournalDate(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	it.JournalDate = DateOnly{Valid: true, Date: "2026-11-27"}
	if err := it.Validate(); err == nil {
		t.Fatal("meeting must not join journals")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/types/ -run TestWorkbenchItemMeeting -v`
Expected: FAIL，`undefined: WorkbenchKindMeeting`

- [ ] **Step 3: 改代码**

`internal/types/workbench.go` 常量组追加：

```go
	// WorkbenchKindMeeting 是会议记录（录音转写 + 纪要 + 事项）。
	// 它不进 Journals，current_mode 只允许 page：会议没有画布形态。
	WorkbenchKindMeeting = "meeting"
```

`Validate()` 的 kind 判断改三值：

```go
	if it.Kind != WorkbenchKindCanvas && it.Kind != WorkbenchKindDatabase &&
		it.Kind != WorkbenchKindMeeting {
		return fmt.Errorf("%w: %q", ErrWorkbenchInvalidKind, it.Kind)
	}
```

`IsDatabase()` 之后追加：

```go
// IsMeeting 判断是否为会议记录条目。
func (it *WorkbenchItem) IsMeeting() bool {
	return it != nil && it.Kind == WorkbenchKindMeeting
}
```

`internal/application/service/workbench/items.go` 的 `CreateItem`：

```go
	if kind != types.WorkbenchKindCanvas && kind != types.WorkbenchKindDatabase &&
		kind != types.WorkbenchKindMeeting {
		return nil, apperrors.NewBadRequestError("kind must be canvas, database or meeting")
	}
```

`applyJournalAndMode` 末尾追加：

```go
	if item.Kind == types.WorkbenchKindMeeting {
		// 会议不是画布：忽略前端传来的 mode，统一按 page 存，
		// 避免有人用 edgeless 打开一条没有 YDoc 的会议条目。
		mode := types.WorkbenchModePage
		item.CurrentMode = &mode
	}
```

`internal/models/asr/asr.go` 的 `Segment`：

```go
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
	// Speaker 是说话人标签（如 "spk0"）。厂商不返回时为空串，
	// 调用方应把它当作「未知说话人」而不是「没有说话人概念」。
	Speaker string `json:"speaker,omitempty"`
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go build ./... && go test ./internal/types/ -run "Meeting" -v && go test ./internal/application/service/workbench/ -count=1`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/types/workbench.go internal/types/workbench_meeting_test.go \
        internal/application/service/workbench/items.go \
        internal/models/asr/asr.go
git commit -m "feat(workbench): 新增 meeting 条目类型；asr 分段支持说话人"
```

---

### Task 7: asrclient（sidecar HTTP 客户端）

**Files:**
- Create: `internal/adapters/asrclient/client.go`
- Test: `internal/adapters/asrclient/client_test.go`

**Interfaces:**
- Produces:

```go
type Config struct{ Addr string; Timeout time.Duration }
func New(cfg Config) *Client

type Health struct{ Status, Engine, Version, Device string; Loaded bool }
func (c *Client) Health(ctx context.Context) (*Health, error)

type TranscribeRequest struct {
	FilePath, FileName, MimeType, Language, Hotwords string
	OffsetMs int64
}
type Segment struct{ StartMs, EndMs int64; Text, Speaker string }
type TranscribeResult struct {
	Text string; DurationMs int64
	Segments []Segment; Speakers []string
}
func (c *Client) Transcribe(ctx context.Context, req TranscribeRequest) (*TranscribeResult, error)

var ErrUnavailable, ErrEngine, ErrRejected error
type RejectedError struct{ Code, Message string }
```

- [ ] **Step 1: 写失败的测试**

`internal/adapters/asrclient/client_test.go`:

```go
package asrclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTempWav(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(p, []byte("RIFF0000WAVE"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func addrOf(srv *httptest.Server) string {
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestTranscribeSendsOffsetAndParsesSegments(t *testing.T) {
	var gotOffset string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/transcribe" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotOffset = r.FormValue("offset_ms")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "好。", "durationMs": 9000,
			"segments": []map[string]any{
				{"startMs": 1201240, "endMs": 1204680, "text": "好。", "speaker": "spk0"},
			},
			"speakers": []string{"spk0"},
		})
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	res, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav", OffsetMs: 1200000,
	})
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if gotOffset != "1200000" {
		t.Fatalf("offset_ms = %q", gotOffset)
	}
	if len(res.Segments) != 1 || res.Segments[0].Speaker != "spk0" {
		t.Fatalf("segments = %+v", res.Segments)
	}
}

func TestTranscribeSortsAndDropsBadSegments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "x", "durationMs": 9000,
			"segments": []map[string]any{
				{"startMs": 5000, "endMs": 6000, "text": "后", "speaker": "spk0"},
				{"startMs": 1000, "endMs": 2000, "text": "先", "speaker": "spk0"},
				{"startMs": 7000, "endMs": 7000, "text": "坏", "speaker": "spk0"},
			},
		})
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	res, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if len(res.Segments) != 2 {
		t.Fatalf("want 2 valid segments, got %d", len(res.Segments))
	}
	if res.Segments[0].Text != "先" {
		t.Fatalf("want sorted order, got %+v", res.Segments)
	}
}

func TestTranscribeMaps4xxToRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"unsupported_format","message":"bad"}}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{FilePath: writeTempWav(t), FileName: "a.wav"})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("want ErrRejected, got %v", err)
	}
	var rej *RejectedError
	if !errors.As(err, &rej) || rej.Code != "unsupported_format" {
		t.Fatalf("want code unsupported_format, got %+v", err)
	}
}

func TestHealthNotLoadedIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","loaded":false}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 2 * time.Second})
	if _, err := c.Health(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestTranscribeUnreachableIsUnavailable(t *testing.T) {
	c := New(Config{Addr: "127.0.0.1:1", Timeout: 300 * time.Millisecond})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/adapters/asrclient/ -v`
Expected: FAIL（包不存在）

- [ ] **Step 3: 写实现**

`internal/adapters/asrclient/client.go` 要点：

```go
// Package asrclient 是墨匣 ASR sidecar 的 HTTP 客户端。
//
// 与 internal/models/asr 的分工：后者是「厂商 ASR 模型」的运行时（走
// catalog 与凭证体系，协议随 vendor 分支）；这里的 sidecar 是内网固定
// 服务，无凭证、无 vendor 分支。混在一起会让 catalog 逻辑变脏。
```

- `Config.Addr` 不带 scheme（compose 里写 `asr-sidecar:9000`），`New` 里补 `http://`
- `Transcribe`：`multipart/form-data`，字段 `file`（带文件名）、`language`、`hotwords`、`offset_ms`
- 响应解析后做**单调性防御**：按 `StartMs` 稳定排序；`EndMs <= StartMs` 的段丢弃
- 错误映射：

```go
var (
	ErrUnavailable = errors.New("asr sidecar unavailable")
	ErrEngine      = errors.New("asr sidecar engine failure")
	ErrRejected    = errors.New("asr sidecar rejected the request")
)

type RejectedError struct{ Code, Message string }

func (e *RejectedError) Error() string {
	return fmt.Sprintf("asr rejected: %s: %s", e.Code, e.Message)
}

func (e *RejectedError) Unwrap() error { return ErrRejected }
```

- `Health` 在 `loaded == false` 时返回 `ErrUnavailable`（服务在但模型没就绪，对调用方是同一件事：现在不能转写）

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/adapters/asrclient/ -v`
Expected: PASS（5 个测试）

- [ ] **Step 5: 提交**

```bash
git add internal/adapters/asrclient/
git commit -m "feat(meeting): asr sidecar HTTP 客户端"
```

---

### Task 8: 切片与偏移重排（纯函数）

**Files:**
- Create: `internal/application/service/meetingrecording/slice.go`
- Test: `internal/application/service/meetingrecording/slice_test.go`

**Interfaces:**
- Produces:

```go
// 常量
const (
	SliceThresholdMs = 40 * 60 * 1000 // 超过才切片
	SliceLengthMs    = 20 * 60 * 1000 // 单片长度
	SliceOverlapMs   = 1000           // 重叠
	SliceConcurrency = 2
)

// Plan 根据总时长给出切片计划。空切片表示整段处理。
type Slice struct {
	Index   int
	StartMs int64
	LengthMs int64
}
func PlanSlices(totalMs int64) []Slice

// MergeSegments 合并多片结果：按 start 排序、单调修正、去重。
func MergeSegments(slices [][]types.MeetingSegment) []types.MeetingSegment

// BuildTranscript 渲染成 "HH:MM:SS 说话人: 文本" 的全文。
func BuildTranscript(segments []types.MeetingSegment, speakerMap map[string]string) string
```

- [ ] **Step 1: 写失败的测试**

`internal/application/service/meetingrecording/slice_test.go`:

```go
package meetingrecording

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestPlanSlicesShortAudioIsWhole(t *testing.T) {
	require.Empty(t, PlanSlices(30*60*1000), "30 分钟整段处理")
	require.Empty(t, PlanSlices(40*60*1000), "正好 40 分钟仍整段")
}

func TestPlanSlicesLongAudioCoversWholeTimeline(t *testing.T) {
	total := int64(72 * 60 * 1000) // 1 小时 12 分
	slices := PlanSlices(total)
	require.Len(t, slices, 4)
	require.EqualValues(t, 0, slices[0].StartMs)
	for i, s := range slices {
		require.Equal(t, i, s.Index)
		require.EqualValues(t, int64(i)*SliceLengthMs, s.StartMs)
	}
	last := slices[len(slices)-1]
	require.GreaterOrEqual(t, last.StartMs+last.LengthMs, total)
}

func TestMergeSegmentsSortsAndDedupesOverlap(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{
		{
			{StartMs: 0, EndMs: 2000, Text: "开头的", Speaker: "spk0"},
			{StartMs: 1199000, EndMs: 1201000, Text: "切点这句", Speaker: "spk0"},
		},
		{
			// 第二片的第一句与第一片最后一句重叠，文本相同 → 去重
			{StartMs: 1199000, EndMs: 1201000, Text: "切点这句", Speaker: "spk0"},
			{StartMs: 1202000, EndMs: 1205000, Text: "后来的", Speaker: "spk1"},
		},
	})

	require.Len(t, merged, 3)
	require.Equal(t, "开头的", merged[0].Text)
	require.Equal(t, "切点这句", merged[1].Text, "重叠的同文句只保留一次")
	require.Equal(t, "后来的", merged[2].Text)
	for i := 1; i < len(merged); i++ {
		require.GreaterOrEqual(t, merged[i].StartMs, merged[i-1].EndMs, "时间必须单调")
	}
}

func TestMergeSegmentsDropsZeroLengthAndSorts(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{{
		{StartMs: 5000, EndMs: 6000, Text: "后"},
		{StartMs: 1000, EndMs: 2000, Text: "先"},
		{StartMs: 7000, EndMs: 7000, Text: "零长"},
	}})

	require.Len(t, merged, 2)
	require.Equal(t, "先", merged[0].Text)
	require.Equal(t, "后", merged[1].Text)
}

func TestMergeSegmentsPushesStartForwardOnOverlap(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{{
		{StartMs: 1000, EndMs: 3000, Text: "a"},
		{StartMs: 2000, EndMs: 4000, Text: "b"}, // start 早于前一句 end
	}})

	require.Len(t, merged, 2)
	require.EqualValues(t, 3000, merged[1].StartMs, "start 被推到前一句 end")
}

func TestBuildTranscriptFormatsTimestampsAndSpeakers(t *testing.T) {
	out := BuildTranscript([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "开始。", Speaker: "spk0"},
		{StartMs: 3725000, EndMs: 3728000, Text: "一小时后。", Speaker: "spk1"},
	}, map[string]string{"spk0": "张三", "spk1": "李四"})

	require.Equal(t, "00:00:00 张三: 开始。\n01:02:05 李四: 一小时后。", out)
}

func TestBuildTranscriptFallsBackToRawLabelWhenUnmapped(t *testing.T) {
	out := BuildTranscript([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "好。", Speaker: "spk3"},
	}, nil)
	require.Equal(t, "00:00:00 spk3: 好。", out)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/service/meetingrecording/ -run "TestPlan|TestMerge|TestBuild" -v`
Expected: FAIL（包不存在）

- [ ] **Step 3: 写实现**

`slice.go` 要点：

- `PlanSlices(totalMs)`：`totalMs <= SliceThresholdMs` 返回 `nil`
- 分片数 `ceil(totalMs / SliceLengthMs)`；每片 `LengthMs = min(SliceLengthMs + SliceOverlapMs, totalMs - StartMs)`，保证能覆盖到结尾（含重叠）
- `MergeSegments`：
  1. 展平后按 `StartMs`、`EndMs` 稳定排序
  2. 丢弃 `EndMs <= StartMs` 与 `Text` 为空的段
  3. 单调修正：`StartMs = max(StartMs, prev.EndMs)`；修正后若 `EndMs <= StartMs` 则丢弃
  4. 去重键 `fmt.Sprintf("%d|%d|%s", StartMs, EndMs, Text)`
- `BuildTranscript`：`formatTs(ms)` 输出 `HH:MM:SS`（超 99 小时不回绕，直接三位小时）；说话人取 `speakerMap[speaker]`，未命中回退到原始标签；空 speaker 渲染为 `未知说话人`
- `formatTs` 需单独可测，导出为 `FormatTimestamp(ms int64) string` 并在测试里断言 `3725000 → "01:02:05"`

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/application/service/meetingrecording/ -run "TestPlan|TestMerge|TestBuild|TestFormat" -v`
Expected: PASS（7 个测试）

- [ ] **Step 5: 提交**

```bash
git add internal/application/service/meetingrecording/
git commit -m "feat(meeting): 切片计划、时间轴合并与转写渲染"
```

---

### Task 9: ffmpeg 调用与音频规范化

**Files:**
- Create: `internal/application/service/meetingrecording/media.go`
- Test: `internal/application/service/meetingrecording/media_test.go`

**Interfaces:**
- Produces:

```go
// Probe 返回时长（毫秒）。
func ProbeDuration(ctx context.Context, path string) (int64, error)
// Normalize 转成 16k 单声道 s16le wav，返回临时文件路径（调用方负责删）。
func Normalize(ctx context.Context, src, workDir string) (string, error)
// CutSlice 从已规范化的 wav 切一片（不重编码）。
func CutSlice(ctx context.Context, wav, workDir string, s Slice) (string, error)
```

- [ ] **Step 1: 写失败的测试**

`internal/application/service/meetingrecording/media_test.go`：用 `testing.Short()` 跳过需 ffmpeg 的用例，提供一个只测参数拼装的表驱动测试：

```go
package meetingrecording

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// 参数拼装是纯逻辑，不需要真的跑 ffmpeg。
func TestNormalizeArgs(t *testing.T) {
	args := normalizeArgs("in.m4a", "out.wav")
	require.Equal(t, []string{
		"-y", "-i", "in.m4a", "-vn", "-ac", "1", "-ar", "16000",
		"-c:a", "pcm_s16le", "-f", "wav", "out.wav",
	}, args)
}

func TestCutSliceArgs(t *testing.T) {
	args := cutSliceArgs("norm.wav", "slice_1.wav", Slice{Index: 1, StartMs: 1200000, LengthMs: 1201000})
	require.Equal(t, []string{
		"-y", "-i", "norm.wav", "-ss", "1200.000", "-t", "1201.000",
		"-c", "copy", "slice_1.wav",
	}, args)
}

func TestFfmpegMissingIsReportedNotPanicked(t *testing.T) {
	if runtime.GOOS == "windows" && testing.Short() {
		t.Skip("Windows 短模式跳过")
	}
	if _, err := ProbeDuration(t.Context(), "/nonexistent/definitely-not-audio.m4a"); err == nil {
		t.Fatal("expected error for missing file")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/service/meetingrecording/ -run "TestNormalize|TestCutSlice|TestFfmpeg" -v`
Expected: FAIL，`undefined: normalizeArgs`

- [ ] **Step 3: 写实现**

`media.go` 要点：

- `normalizeArgs` / `cutSliceArgs` 单独抽出来，便于不依赖 ffmpeg 的单元测试（上面测试就是为它们准备的）
- `exec.CommandContext` 调用 `ffmpeg` / `ffprobe`；`ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 <path>`
- 错误信息包含 stderr 末尾 2KB，便于排障
- 秒数格式化用 `fmt.Sprintf("%.3f", float64(ms)/1000)`，与测试断言一致
- `Normalize` 输出路径 `filepath.Join(workDir, "norm.wav")`

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/application/service/meetingrecording/ -run "TestNormalize|TestCutSlice|TestFfmpeg" -v`
Expected: PASS（3 个测试）

- [ ] **Step 5: 提交**

```bash
git add internal/application/service/meetingrecording/media.go \
        internal/application/service/meetingrecording/media_test.go
git commit -m "feat(meeting): ffmpeg 探测、规范化与切片调用"
```

---

### Task 10: 纪要生成

**Files:**
- Create: `internal/application/service/meetingrecording/summarize.go`
- Test: `internal/application/service/meetingrecording/summarize_test.go`

**Interfaces:**
- Consumes: `types.MeetingSummary`（Task 4）
- Produces:

```go
type Summarizer struct { /* model chat.Chat */ }
func NewSummarizer(model chat.Chat) *Summarizer

// Summarize 从带时间轴的转写生成结构化纪要。
func (s *Summarizer) Summarize(
	ctx context.Context, transcript string, speakerMap map[string]string, durationMs int64,
) (*types.MeetingSummary, error)

// 解析器单独导出，便于不调模型的单测。
func ParseSummaryJSON(raw string) (*types.MeetingSummary, error)
```

- [ ] **Step 1: 写失败的测试**

`internal/application/service/meetingrecording/summarize_test.go`:

```go
package meetingrecording

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSummaryJSONPlain(t *testing.T) {
	raw := `{"title":"周会","durationMinutes":47,"attendees":["张三"],
		"keyPoints":[{"text":"定移动端","atMs":521000}],
		"decisions":[],"openQuestions":[],"blockers":[],
		"actionItems":[{"description":"出方案","owner":"张三","due":"2026-12-05",
			"evidence":"张三：我出方案","atMs":2490000}]}`

	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "周会", s.Title)
	require.Len(t, s.KeyPoints, 1)
	require.EqualValues(t, 521000, s.KeyPoints[0].AtMs)
	require.Equal(t, "张三", s.ActionItems[0].Owner)
}

func TestParseSummaryJSONStripsCodeFence(t *testing.T) {
	raw := "```json\n{\"title\":\"x\",\"keyPoints\":[],\"decisions\":[]," +
		"\"openQuestions\":[],\"blockers\":[],\"actionItems\":[]}\n```"
	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "x", s.Title)
}

func TestParseSummaryJSONTrimsLeadingProse(t *testing.T) {
	raw := "好的，这是结果：\n{\"title\":\"x\",\"keyPoints\":[],\"decisions\":[]," +
		"\"openQuestions\":[],\"blockers\":[],\"actionItems\":[]}\n以上。"
	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "x", s.Title)
}

func TestParseSummaryJSONRejectsTruncated(t *testing.T) {
	_, err := ParseSummaryJSON(`{"title":"x","keyPoints":[{"text":"未闭合`)
	require.Error(t, err)
}

func TestParseSummaryJSONFillsEmptyArrays(t *testing.T) {
	s, err := ParseSummaryJSON(`{"title":"x"}`)
	require.NoError(t, err)
	require.Empty(t, s.KeyPoints)
	require.Empty(t, s.ActionItems)
	require.NotNil(t, s.KeyPoints, "nil 切片序列化成 null，前端要处理两种空态")
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/service/meetingrecording/ -run TestParseSummary -v`
Expected: FAIL，`undefined: ParseSummaryJSON`

- [ ] **Step 3: 写实现**

`summarize.go` 要点：

- system prompt（中文，硬约束三条）：

```
你是会议纪要助手，从带时间轴的会议转写中抽取结构化纪要。
输出只包含一个 JSON 对象，结构必须严格匹配给定 schema。

硬要求：
1. 每一条都必须带 atMs，取该结论在转写里出现的时间点（毫秒），不得编造；
2. actionItems[].evidence 必须是转写原文的连续摘录，逐字复制，不得改写；
3. 原文没有的信息不要补，宁可少给几条，也不要推测负责人或截止日期。
```

- user prompt：注入 `HH:MM:SS 说话人: 文本` 的转写全文 + `说话人映射：spk0=张三, ...` + `会议时长：47 分钟`
- 调用 `chat.Chat`，`Temperature: 0.2`，`MaxCompletionTokens: 8192`
- 失败时按 insight 的既有做法追加一条「只输出完整合法 JSON」重试一次（参照 `internal/application/service/insight/prompt.go:210` 的 `callChatJSON`，**照抄这段模式**，不要 import insight 包——那是不同业务域）
- `ParseSummaryJSON` 按步骤做：去代码围栏 → 截取第一个 `{` 到最后一个 `}` → `json.Unmarshal` → 规范化空切片为 `[]T{}`（避免前端拿到 `null`）
- 若 `ActionItems[].Owner` 为空但 `Evidence` 里能匹配到 `speakerMap` 的某个人名，不做自动推断——留给用户

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/application/service/meetingrecording/ -run TestParseSummary -v`
Expected: PASS（5 个测试）

- [ ] **Step 5: 提交**

```bash
git add internal/application/service/meetingrecording/summarize.go \
        internal/application/service/meetingrecording/summarize_test.go
git commit -m "feat(meeting): 结构化纪要生成与 JSON 容错解析"
```

---

### Task 11: 配置项与服务装配

**Files:**
- Modify: `internal/config/config.go:288`（`WorkbenchConfig` 加 `MeetingsEnabled`）、`:1139`（defaults）
- Create: `internal/config/meeting.go`
- Test: `internal/config/meeting_test.go`

**Interfaces:**
- Produces:

```go
// MeetingConfig 会议记录运行参数（与 WorkbenchConfig 分离：这些是运行参数，
// 不是发布门禁）。
type MeetingConfig struct {
	AudioMaxMB        int      // MEETING_AUDIO_MAX_MB，默认 500
	RetentionDays     int      // MEETING_AUDIO_RETENTION_DAYS，默认 30，0=永久
	ASRSidecarEnabled bool     // ASR_SIDECAR_ENABLED，默认 true
	ASRSidecarAddr    string   // ASR_SIDECAR_ADDR，默认 asr-sidecar:9000
	ASRSidecarTimeout time.Duration // ASR_SIDECAR_TIMEOUT，默认 900s
}
func (c *Config) Meeting() MeetingConfig   // 永远返回非 nil，带默认值
```

- [ ] **Step 1: 写失败的测试**

`internal/config/meeting_test.go`:

```go
package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMeetingDefaults(t *testing.T) {
	cfg := &Config{}
	m := cfg.Meeting()
	require.Equal(t, 500, m.AudioMaxMB)
	require.Equal(t, 30, m.RetentionDays)
	require.True(t, m.ASRSidecarEnabled)
	require.Equal(t, "asr-sidecar:9000", m.ASRSidecarAddr)
	require.Equal(t, 900*time.Second, m.ASRSidecarTimeout)
}

func TestMeetingEnvOverrides(t *testing.T) {
	t.Setenv("MEETING_AUDIO_MAX_MB", "1024")
	t.Setenv("MEETING_AUDIO_RETENTION_DAYS", "0")
	t.Setenv("ASR_SIDECAR_ENABLED", "false")
	t.Setenv("ASR_SIDECAR_ADDR", "asr:9000")
	t.Setenv("ASR_SIDECAR_TIMEOUT", "300")

	cfg := &Config{}
	cfg.applyMeetingDefaults()
	m := cfg.Meeting()
	require.Equal(t, 1024, m.AudioMaxMB)
	require.Equal(t, 0, m.RetentionDays, "0 表示永久保留，必须能表达")
	require.False(t, m.ASRSidecarEnabled)
	require.Equal(t, "asr:9000", m.ASRSidecarAddr)
	require.Equal(t, 300*time.Second, m.ASRSidecarTimeout)
}

func TestMeetingWorkbenchFlag(t *testing.T) {
	cfg := &Config{Workbench: &WorkbenchConfig{Enabled: true}}
	require.False(t, cfg.Workbench.MeetingsEnabled, "会议默认关闭，由运维显式打开")
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/config/ -run TestMeeting -v`
Expected: FAIL，`undefined: MeetingConfig`

- [ ] **Step 3: 写实现**

`internal/config/meeting.go`：

```go
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// MeetingConfig 是会议记录的运行参数。
//
// 与 WorkbenchConfig 分离：那边是发布门禁（开/关哪块功能），这里是数值参数，
// 两者生命周期不同——门禁随版本发布变，参数由运维按部署环境调。
type MeetingConfig struct {
	AudioMaxMB        int
	RetentionDays     int
	ASRSidecarEnabled bool
	ASRSidecarAddr    string
	ASRSidecarTimeout time.Duration
}

// Meeting 返回会议参数，未配置时用默认值。永不返回 nil。
func (c *Config) Meeting() MeetingConfig {
	if c == nil || c.meeting == nil {
		return defaultMeetingConfig()
	}
	return *c.meeting
}

func defaultMeetingConfig() MeetingConfig {
	return MeetingConfig{
		AudioMaxMB:        500,
		RetentionDays:     30,
		ASRSidecarEnabled: true,
		ASRSidecarAddr:    "asr-sidecar:9000",
		ASRSidecarTimeout: 900 * time.Second,
	}
}

// applyMeetingDefaults 读环境变量覆盖默认值，供 LoadConfig 调用。
func (c *Config) applyMeetingDefaults() {
	m := defaultMeetingConfig()
	if v := strings.TrimSpace(os.Getenv("MEETING_AUDIO_MAX_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.AudioMaxMB = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("MEETING_AUDIO_RETENTION_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			m.RetentionDays = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_ENABLED")); v != "" {
		m.ASRSidecarEnabled = v == "1" || strings.EqualFold(v, "true") ||
			strings.EqualFold(v, "yes") || strings.EqualFold(v, "on")
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_ADDR")); v != "" {
		m.ASRSidecarAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.ASRSidecarTimeout = time.Duration(n) * time.Second
		}
	}
	c.meeting = &m
}
```

`internal/config/config.go`：

1. `Config` 结构体加私有字段 `meeting *MeetingConfig`（不导出，只能通过 `Meeting()` 读）
2. `WorkbenchConfig` 加 `MeetingsEnabled bool \`yaml:"meetings_enabled" json:"meetings_enabled"\``，注释说明「会议记录开关；默认关，需 ASR sidecar 就绪后才应打开」
3. `applyWorkbenchDefaults` 的 env 表加一行 `{"WEKNORA_WORKBENCH_MEETINGS_ENABLED", &cfg.Workbench.MeetingsEnabled}`
4. 在加载配置的位置（与 `applyWorkbenchDefaults` 同一处调用点）调用 `cfg.applyMeetingDefaults()`

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/config/ -run TestMeeting -count=1 -v`
Expected: PASS（3 个测试）

- [ ] **Step 5: 提交**

```bash
git add internal/config/
git commit -m "feat(meeting): 会议记录运行参数与发布门禁"
```

---

### Task 12: 服务层、asynq 任务与 HTTP 端点

**Files:**
- Create: `internal/application/service/meetingrecording/service.go`
- Create: `internal/application/service/meetingrecording/chunk.go`
- Create: `internal/application/service/meetingrecording/pipeline.go`
- Create: `internal/application/service/meetingrecording/speaker.go`
- Create: `internal/handler/workbench_meeting.go`
- Modify: `internal/types/task.go`（新任务类型与队列）
- Modify: `internal/router/task.go`（注册 handler）
- Modify: `internal/router/routes_workbench.go`（注册路由）
- Modify: `internal/router/router.go`（传 handler、flag）
- Modify: `internal/container/container.go`（Provide）
- Test: `internal/application/service/meetingrecording/pipeline_test.go`、`internal/handler/workbench_meeting_test.go`

**Interfaces:**
- Consumes: Task 5 仓储、Task 7 asrclient、Task 8/9 slice/media、Task 10 summarizer、Task 11 config
- Produces: HTTP 端点见下表；`mq.Service` 上的 `ProcessChunkFinalize` / `ProcessTranscribe` 作为 asynq handler

**HTTP 端点**

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/workbench/meeting-recordings` | 上传单文件（multipart `file`、`item_id`、`title`、`language`、`hotwords`），返回记录 |
| POST | `/workbench/meeting-recordings/mic` | 开一条麦克风录音（JSON：`item_id`、`title`），返回记录 id + 期望分片参数 |
| PUT | `/workbench/meeting-recordings/:id/chunks/:seq` | 上传一片（multipart `file`、`start_ms`），幂等 |
| POST | `/workbench/meeting-recordings/:id/finalize` | 结束录音，拼装并入队 |
| POST | `/workbench/meeting-recordings/:id/cancel` | 取消，清理分片 |
| GET | `/workbench/meeting-recordings` | 列表（`limit`） |
| GET | `/workbench/meeting-recordings/:id` | 详情 |
| POST | `/workbench/meeting-recordings/:id/retry` | 重试转写（`?scope=slice&index=2` 或 `?scope=summary`） |
| PUT | `/workbench/meeting-recordings/:id/speakers` | 改名（JSON `{"map":{"spk0":"张三"}}`），可选 `?recompute=1` |
| DELETE | `/workbench/meeting-recordings/:id` | 软删 + 删音频 |

- [ ] **Step 1: 写失败的测试**

`internal/application/service/meetingrecording/pipeline_test.go`：用假仓储 + httptest sidecar，覆盖三个关键行为：

```go
package meetingrecording

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/types"
)

// 断言：单片失败时不整单失败，终态是 partial，失败片号进 SliceState。
func TestTranscribeMarksPartialWhenOneSliceFails(t *testing.T) {
	ctx := context.Background()
	calls := 0
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"engine_failed","message":"boom"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "好", "durationMs": 1000,
			"segments": []map[string]any{
				{"startMs": 0, "endMs": 1000, "text": "好", "speaker": "spk0"},
			},
		})
	}))
	defer srv.Close()

	rec := &types.MeetingRecording{ID: "r1", TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusPreprocessing,
		CreatedAt: time.Now(), UpdatedAt: time.Now()}

	out := runSlicesForTest(t, ctx, rec, asrclient.New(asrclient.Config{
		Addr: strings.TrimPrefix(srv.URL, "http://"), Timeout: 5 * time.Second,
	}), []int64{0, 1000, 2000})

	require.Equal(t, types.MeetingStatusPartial, out.Status)
	require.Equal(t, []int{1}, out.SliceState.Failed)
	require.Len(t, out.Segments, 2)
}

// 断言：健康检查失败时不消耗重试，直接 failed + engine_unavailable。
func TestTranscribeFailsFastWhenSidecarUnavailable(t *testing.T) {
	rec := &types.MeetingRecording{ID: "r1", TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusPreprocessing,
		CreatedAt: time.Now(), UpdatedAt: time.Now()}

	out := runSlicesForTest(t, context.Background(), rec, asrclient.New(asrclient.Config{
		Addr: "127.0.0.1:1", Timeout: 200 * time.Millisecond,
	}), []int64{0})

	require.Equal(t, types.MeetingStatusFailed, out.Status)
	require.Equal(t, types.MeetingErrEngineUnavailable, out.ErrorCode)
}
```

同时提供 `runSlicesForTest` helper（放在 `pipeline_test.go` 内），直接调用 Task 12 里抽出的纯函数 `runSlices(ctx, rec, client, sliceStarts, workDir)`，避免依赖 asynq。

`internal/handler/workbench_meeting_test.go`：用 gin 的 `httptest` 覆盖

- 上传缺 `item_id` → 400
- 详情越权（不同 owner）→ 404
- `PUT /speakers` 传非法 map → 400

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/service/meetingrecording/ ./internal/handler/ -run "Meeting" -v`
Expected: FAIL（service 与 handler 不存在）

- [ ] **Step 3: 写实现**

`internal/types/task.go` 追加：

```go
	TypeMeetingChunkFinalize = "meeting:chunk-finalize"
	TypeMeetingTranscribe    = "meeting:transcribe"

	QueueMeeting = "meeting"
```

`queueDefinitions` 追加一条：

```go
	{Name: QueueMeeting, Pool: WorkerPoolMaintenance, Weight: 1, TaskTypes: []string{
		TypeMeetingChunkFinalize, TypeMeetingTranscribe,
	}},
```

`internal/application/service/meetingrecording/service.go` 要点：

- 构造函数 `NewService(repo, files interfaces.FileService, queue interfaces.TaskEnqueuer, client *asrclient.Client, cfg config.MeetingConfig) *Service`
- 上传：校验 `item_id` 属于当前 owner（复用 `workbench` 的仓储读一次 meta）→ 校验扩展名与大小（用 `cfg.AudioMaxMB`）→ `files.SaveBytes(ctx, data, tenantID, "meeting/"+recordingID, false)` → 写行 → 入队 finalize
- `runSlices(ctx, rec, client, starts, workDir)` **纯函数**（不碰 DB、不碰 asynq），便于测试：
  1. `client.Health` 失败 → 返回 `failed` + `engine_unavailable`
  2. 逐片（并发 2）调 `Transcribe`；单片失败重试 1 次
  3. 收集成功段，失败片号收集
  4. 全失败 → `failed/engine_unavailable`；部分失败 → `partial` + SliceState.Failed
  5. 全部成功 → `ready`
  6. 返回的 `*types.MeetingRecording` 已填 `Segments`、`SliceState`、`Status`、`ErrorCode`
- `chunk.go`：`StartMic`、`PutChunk`、`Finalize`、`Cancel`；`Finalize` 按 seq 顺序 `files.GetFile` 逐片读 → 拼成完整音频 `SaveBytes` → 删分片
- `pipeline.go`：`ProcessChunkFinalize`、`ProcessTranscribe` 两个 asynq handler；后者写完 segments 后直接调用 summarizer **在同一个任务里**（不拆三个任务，减少状态流转）
- `speaker.go`：`RenameSpeakers(ctx, id, map)` 更新 `speaker_map`；`recompute=1` 时重渲染 transcript 并重跑摘要（只跑摘要，不重转）
- `handler/workbench_meeting.go`：10 个端点，全部走 `workbench.Service` 的风格（`callerScope(ctx)` 取 tenant/owner，错误映射到现有的 `apperrors`）

`internal/router/routes_workbench.go` 在 group 内追加（仅当 `flags.Meetings` 为真）：

```go
		group.GET("/meeting-recordings", g.Viewer(), meetingHandler.List)
		group.POST("/meeting-recordings", g.Viewer(), meetingHandler.Upload)
		group.POST("/meeting-recordings/mic", g.Viewer(), meetingHandler.StartMic)
		group.PUT("/meeting-recordings/:id/chunks/:seq", g.Viewer(), meetingHandler.PutChunk)
		group.POST("/meeting-recordings/:id/finalize", g.Viewer(), meetingHandler.Finalize)
		group.POST("/meeting-recordings/:id/cancel", g.Viewer(), meetingHandler.Cancel)
		group.GET("/meeting-recordings/:id", g.Viewer(), meetingHandler.Get)
		group.POST("/meeting-recordings/:id/retry", g.Viewer(), meetingHandler.Retry)
		group.PUT("/meeting-recordings/:id/speakers", g.Viewer(), meetingHandler.RenameSpeakers)
		group.DELETE("/meeting-recordings/:id", g.Viewer(), meetingHandler.Delete)
```

`WorkbenchFeatureFlags` 加 `Meetings bool`，`workbenchFlags` 里从 `cfg.Workbench.MeetingsEnabled` 读。

`container.go`：

```go
	must(container.Provide(func(
		repo interfaces.MeetingRecordingRepository,
		files interfaces.FileService,
		queue interfaces.TaskEnqueuer,
		cfg *config.Config,
	) *meetingrecording.Service {
		mc := cfg.Meeting()
		var client *asrclient.Client
		if mc.ASRSidecarEnabled {
			client = asrclient.New(asrclient.Config{Addr: mc.ASRSidecarAddr, Timeout: mc.ASRSidecarTimeout})
		}
		return meetingrecording.NewService(repo, files, queue, client, mc)
	}))
	must(container.Provide(handler.NewWorkbenchMeetingHandler))
```

`router/task.go` 的 `RunAsynqServer` 里追加：

```go
	if params.MeetingRecordingService != nil {
		mux.HandleFunc(types.TypeMeetingChunkFinalize, params.MeetingRecordingService.ProcessChunkFinalize)
		mux.HandleFunc(types.TypeMeetingTranscribe, params.MeetingRecordingService.ProcessTranscribe)
	}
```

并在 `AsynqTaskParams` 加对应字段、在 server 装配处传入。

- [ ] **Step 4: 运行测试确认通过**

Run: `go build ./... && go test ./internal/application/service/meetingrecording/ ./internal/handler/ -run "Meeting" -count=1 -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/types/task.go internal/router/ internal/container/container.go \
        internal/application/service/meetingrecording/ internal/handler/workbench_meeting.go \
        internal/handler/workbench_meeting_test.go
git commit -m "feat(meeting): 服务层、asynq 任务与 HTTP 端点"
```

---

## M3 · 前端（Task 13–16）

### Task 13: 类型与 API 客户端

**Files:**
- Modify: `frontend/src/types/workbench.ts`
- Modify: `frontend/src/api/workbench.ts`
- Test: `frontend/src/api/workbench.meeting.test.ts`

**Interfaces:**
- Produces: 类型 `MeetingRecording`、`MeetingSegment`、`MeetingSummary`、`MeetingStatus`；10 个 API 函数

- [ ] **Step 1: 写失败的测试**

`frontend/src/api/workbench.meeting.test.ts`：

```ts
import assert from 'node:assert/strict';
import test from 'node:test';

import { meetingRecordingPath, meetingStatusLabel } from './workbench';

test('meetingRecordingPath 拼接不重复前缀', () => {
  assert.equal(meetingRecordingPath('r1'), '/api/v1/workbench/meeting-recordings/r1');
  assert.equal(meetingRecordingPath(), '/api/v1/workbench/meeting-recordings');
});

test('meetingStatusLabel 覆盖全部状态', () => {
  for (const status of ['uploading', 'queued', 'preprocessing', 'transcribing',
    'summarizing', 'ready', 'partial', 'failed', 'cancelled'] as const) {
    assert.ok(meetingStatusLabel(status).length > 0, status);
  }
});

test('partial 不是错误而是终态', () => {
  assert.equal(meetingStatusLabel('partial'), '部分完成');
});
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd frontend && npx tsx --test src/api/workbench.meeting.test.ts`
Expected: FAIL，`meetingRecordingPath is not exported`

- [ ] **Step 3: 写实现**

`frontend/src/types/workbench.ts` 追加（照现有类型风格，字段与后端 JSON 一一对应）：

```ts
export type MeetingStatus =
  | 'uploading' | 'queued' | 'preprocessing' | 'transcribing'
  | 'summarizing' | 'ready' | 'partial' | 'failed' | 'cancelled'
export type MeetingSource = 'upload' | 'mic'

export interface MeetingSegment {
  startMs: number; endMs: number; text: string; speaker: string
}
export interface MeetingPoint { text: string; atMs: number }
export interface MeetingActionItem {
  description: string; owner: string; due?: string; evidence: string; atMs: number
}
export interface MeetingSummary {
  title: string; durationMinutes: number; attendees: string[]
  keyPoints: MeetingPoint[]; decisions: MeetingPoint[]
  openQuestions: MeetingPoint[]; blockers: MeetingPoint[]
  actionItems: MeetingActionItem[]
}
export interface MeetingSliceState { total: number; done: number; failed: number[] }

export interface MeetingRecording {
  id: string; item_id: string; source: MeetingSource; status: MeetingStatus
  title: string; audio_mime: string; audio_bytes: number; duration_ms: number
  audio_expires_at: string | null; language: string
  segments?: MeetingSegment[] | null
  speaker_map?: Record<string, string> | null
  summary?: MeetingSummary | null
  slice_state?: MeetingSliceState | null
  error_code: string; error_message: string
  created_at: string; updated_at: string
}
```

`frontend/src/api/workbench.ts` 追加：

```ts
export function meetingRecordingPath(id?: string): string {
  return id ? `${BASE}/meeting-recordings/${id}` : `${BASE}/meeting-recordings`
}

/** 状态 → 中文标签。partial 是终态而非错误，必须与后端建模一致。 */
export function meetingStatusLabel(status: MeetingStatus): string {
  const map: Record<MeetingStatus, string> = {
    uploading: '上传中', queued: '排队中', preprocessing: '预处理中',
    transcribing: '转写中', summarizing: '生成纪要', ready: '已就绪',
    partial: '部分完成', failed: '失败', cancelled: '已取消',
  }
  return map[status]
}

export function listMeetingRecordings(limit = 50): Promise<MeetingRecording[]> {
  return get(`${BASE}/meeting-recordings?limit=${limit}`)
}
export function getMeetingRecording(id: string): Promise<MeetingRecording> {
  return get(meetingRecordingPath(id))
}
export function uploadMeetingRecording(form: FormData): Promise<MeetingRecording> {
  return postUpload(meetingRecordingPath(), form)
}
export function startMicRecording(body: { item_id: string; title?: string }): Promise<MeetingRecording> {
  return post(`${BASE}/meeting-recordings/mic`, body)
}
export function putMeetingChunk(id: string, seq: number, form: FormData): Promise<void> {
  return put(`${BASE}/meeting-recordings/${id}/chunks/${seq}`, form)
}
export function finalizeMeetingRecording(id: string): Promise<MeetingRecording> {
  return post(`${BASE}/meeting-recordings/${id}/finalize`, {})
}
export function cancelMeetingRecording(id: string): Promise<void> {
  return post(`${BASE}/meeting-recordings/${id}/cancel`, {})
}
export function retryMeetingRecording(id: string, scope?: 'summary' | `slice:${number}`): Promise<MeetingRecording> {
  const q = scope ? `?scope=${encodeURIComponent(scope)}` : ''
  return post(`${BASE}/meeting-recordings/${id}/retry${q}`, {})
}
export function renameMeetingSpeakers(id: string, map: Record<string, string>, recompute = false) {
  return put(`${BASE}/meeting-recordings/${id}/speakers?recompute=${recompute ? 1 : 0}`, { map })
}
export function deleteMeetingRecording(id: string): Promise<void> {
  return del(meetingRecordingPath(id))
}
```

> 注意：`meetingStatusLabel` 的中文暂时硬编码，Task 16 会改成 `i18n` 键；这里先保证可运行，避免测试依赖 i18n 初始化。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd frontend && npx tsx --test src/api/workbench.meeting.test.ts && npm run type-check`
Expected: 测试通过，type-check exit 0

- [ ] **Step 5: 提交**

```bash
git add frontend/src/types/workbench.ts frontend/src/api/workbench.ts \
        frontend/src/api/workbench.meeting.test.ts
git commit -m "feat(meeting): 前端类型与 API 客户端"
```

---

### Task 14: 边录边传 composable

**Files:**
- Create: `frontend/src/composables/useMeetingRecorder.ts`
- Test: `frontend/src/composables/useMeetingRecorder.test.ts`

**Interfaces:**
- Consumes: `putMeetingChunk`、`finalizeMeetingRecording`、`cancelMeetingRecording`
- Produces:

```ts
export interface MeetingRecorderOptions {
  recordingId: () => string | null
  chunkMs?: number            // 默认 30000
  upload?: (id: string, seq: number, blob: Blob, startMs: number) => Promise<void>
  finalize?: (id: string) => Promise<void>
}
export function useMeetingRecorder(opts: MeetingRecorderOptions): {
  state: Ref<'idle' | 'recording' | 'uploading' | 'done' | 'failed'>
  elapsedMs: Ref<number>
  uploadedChunks: Ref<number>
  pendingChunks: Ref<number>
  start(): Promise<void>
  stop(): Promise<void>
}
```

- [ ] **Step 1: 写失败的测试**

`frontend/src/composables/useMeetingRecorder.test.ts`（用 Node 的假 `MediaRecorder`，照 `useVoiceInput.test.ts` 的手法）：

```ts
import assert from 'node:assert/strict';
import test from 'node:test';

import { useMeetingRecorder } from './useMeetingRecorder';

class FakeRecorder {
  static instances: FakeRecorder[] = [];
  state = 'inactive';
  ondataavailable: ((e: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  onstart: (() => void) | null = null;
  constructor(public stream: unknown) { FakeRecorder.instances.push(this); }
  start() { this.state = 'recording'; this.onstart?.(); }
  stop() { this.state = 'inactive'; this.onstop?.(); }
  emit(n: number) { this.ondataavailable?.({ data: new Blob([`chunk-${n}`]) }); }
}

test('每片按时上传，序号严格递增', async () => {
  const uploaded: Array<{ seq: number; startMs: number }> = [];
  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async (_id, seq, _blob, startMs) => { uploaded.push({ seq, startMs }); },
    finalize: async () => {},
  });

  const { state, uploadedChunks, start, stop } = rec;
  globalThis.MediaRecorder = FakeRecorder as never;
  globalThis.navigator = {
    mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) },
  } as never;

  await start();
  const inst = FakeRecorder.instances.at(-1)!;
  inst.emit(0);
  inst.emit(1);
  inst.emit(2);
  await new Promise(r => setTimeout(r, 10));
  await stop();

  assert.equal(state.value, 'done');
  assert.equal(uploadedChunks.value, 3);
  assert.deepEqual(uploaded.map(u => u.seq), [0, 1, 2]);
  assert.deepEqual(uploaded.map(u => u.startMs), [0, 1000, 2000]);
});

test('上传失败进入 failed，不静默丢弃', async () => {
  const rec = useMeetingRecorder({
    recordingId: () => 'r1',
    chunkMs: 1000,
    upload: async () => { throw new Error('network'); },
    finalize: async () => {},
  });
  globalThis.MediaRecorder = FakeRecorder as never;
  globalThis.navigator = {
    mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) },
  } as never;

  await rec.start();
  FakeRecorder.instances.at(-1)!.emit(0);
  await new Promise(r => setTimeout(r, 10));
  await rec.stop();

  assert.equal(rec.state.value, 'failed');
});
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd frontend && npx tsx --test src/composables/useMeetingRecorder.test.ts`
Expected: FAIL（模块不存在）

- [ ] **Step 3: 写实现**

要点：

- 复用 `useVoiceInput.ts` 的成熟模式（`getUserMedia` + `MediaRecorder` + 状态机 + `onBeforeUnmount` 清理），但**不**做录音转写，只分片上传
- `MediaRecorder` 用 `start(chunkMs)` 让浏览器自己 `timeslice`，`ondataavailable` 每次拿到一片，直接 `upload(id, seq++, blob, seq * chunkMs)`
- 上传串行（不并发）：分片保序 + 网络抖动时不至于把带宽打满；`pendingChunks` 反映队列长度
- `stop()`：停止录音 → 等队列清空 → `finalize(id)` → `state='done'`
- 任一片上传失败：`state='failed'`，保留已上传部分（后端可按 seq 续传）
- 不用 `getDisplayMedia`（只录麦克风）

- [ ] **Step 4: 运行测试确认通过**

Run: `cd frontend && npx tsx --test src/composables/useMeetingRecorder.test.ts`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

```bash
git add frontend/src/composables/useMeetingRecorder.ts \
        frontend/src/composables/useMeetingRecorder.test.ts
git commit -m "feat(meeting): 边录边传 composable"
```

---

### Task 15: 列表页与新建抽屉

**Files:**
- Create: `frontend/src/views/workbench/MeetingsView.vue`
- Create: `frontend/src/views/workbench/components/MeetingNewDrawer.vue`
- Modify: `frontend/src/router/index.ts`
- Modify: `frontend/src/views/workbench/components/WorkbenchNav.vue:141`

**Interfaces:**
- Consumes: Task 13 的 API、Task 14 的 recorder
- Produces: 路由 `workbenchMeetings`；组件对外 emit `created(id)`

- [ ] **Step 1: 加路由与导航项**

`frontend/src/router/index.ts` 在 `workbenchInsights` 之后插入：

```ts
            {
              path: 'meetings',
              name: 'workbenchMeetings',
              component: () => import('../views/workbench/MeetingsView.vue'),
              meta: { requiresInit: true, requiresAuth: true },
            },
            {
              path: 'meetings/:recordingId',
              name: 'workbenchMeetingDetail',
              component: () => import('../views/workbench/MeetingsView.vue'),
              props: (route: RouteLocationNormalized) => ({
                recordingId: String(route.params.recordingId || ''),
              }),
              meta: { requiresInit: true, requiresAuth: true },
            },
```

`WorkbenchNav.vue` 的 `navEntries` 加一项：

```ts
    { name: 'workbenchMeetings', labelKey: 'workbench.nav.meetings', icon: 'mic', match: 'workbenchMeetings', gate: 'meetings' },
```

`isActive` 里补：`if (match === 'workbenchMeetings') return name === 'workbenchMeetings' || name === 'workbenchMeetingDetail'`。

- [ ] **Step 2: 写列表页**

`MeetingsView.vue` 结构（严格对齐原型 `docs/design/meeting-recording-prototype.html` 的 `.mcard`）：

- 有 `recordingId` prop 时渲染详情（Task 16 的 `MeetingDetail`），否则渲染列表
- 列表：`onMounted` 调 `listMeetingRecordings()`；每 2 秒轮询，仅当存在非终态记录时（用 `setInterval` + `onBeforeUnmount` 清理）
- 卡片：图标按 `status` 与 `source` 决定；进度条按 `slice_state.done / total`；`partial` 显示 `slice_state.failed` 区间文本
- 顶部筛选：全部 / 进行中 / 已就绪（前端过滤，不做服务端分页）
- 空态：`workbench.meeting.empty.*` 文案

- [ ] **Step 3: 写新建抽屉**

`MeetingNewDrawer.vue`：

- 两个 Tab：`upload` / `mic`
- upload：`<input type="file" accept=".m4a,.mp3,.wav,.mp4,.mov,.aac,.flac,.ogg">`，选后展示文件名与大小；提交时先 `createItem({kind:'meeting', title})` 拿 `item_id`，再 `uploadMeetingRecording(form)`
- mic：`useMeetingRecorder`；录音中展示计时器、分片计数、`pendingChunks`；`stop()` 后跳到详情页
- 两者都先建 `workbench_item`（否则后端 `item_id` 校验会失败）；建完再建录音记录

- [ ] **Step 4: 手工验证**

```bash
cd frontend && npm run dev
```

在浏览器里：
1. 侧栏出现「会议」入口（需 `WEKNORA_WORKBENCH_MEETINGS_ENABLED=true`）
2. 空列表显示空态
3. 传一个 wav → 卡片出现且状态从 `预处理中` 逐步变化
4. 点麦克风 → 允许权限 → 录 10 秒 → 停止 → 卡片出现

- [ ] **Step 5: 提交**

```bash
git add frontend/src/router/index.ts frontend/src/views/workbench/MeetingsView.vue \
        frontend/src/views/workbench/components/MeetingNewDrawer.vue \
        frontend/src/views/workbench/components/WorkbenchNav.vue
git commit -m "feat(meeting): 列表页、新建抽屉与录音入口"
```

---

### Task 16: 详情页（三 Tab + 说话人 + 导出同步）

**Files:**
- Create: `frontend/src/views/workbench/components/MeetingDetail.vue`
- Create: `frontend/src/views/workbench/components/MeetingTimeline.vue`
- Create: `frontend/src/views/workbench/components/MeetingSummary.vue`
- Create: `frontend/src/views/workbench/components/MeetingActions.vue`
- Modify: `frontend/src/i18n/locales/zh-CN/local.ts` 等五语言

**Interfaces:**
- Consumes: Task 13 的 API；工作台既有的 `createItem`、`CollectDialog`、`requestItemCandidates`
- Produces: 详情页组件；导出文档调用 `POST /workbench/items` + `PUT /items/:id/content`；同步事项复用 `requestItemCandidates` 的写入路径

- [ ] **Step 1: 详情容器**

`MeetingDetail.vue`：

- 播放条：`<audio ref>`，`currentTime` 与 `curMs` 双向同步；点击时间点 → `audio.currentTime = atMs/1000` + `play()`
- 状态条：`transcribing` 显示四步；`partial` 显示失败片区间 + 「重试片段」；`failed` 区分 `error_code`
- 到期横幅：`audio_expires_at` 距今 < 7 天时显示
- 侧栏：说话人列表用 `speaker_map` + 从 `segments` 统计每人的句数与首次出现时间；改名后调 `renameMeetingSpeakers(id, map, recompute)`

- [ ] **Step 2: 时间轴组件**

`MeetingTimeline.vue`：

- 行结构：`<span class="ts">{FormatTimestamp(startMs)}</span><span class="who">...</span><span class="say">...</span>`
- `currentMs` 通过 prop 传入，落在哪句就高亮哪句
- 缺失片：`slice_state.failed` 里的每个片号渲染一条橙色占位行，文案为「第 N 片（start–end）转写失败」
- 搜索：前端过滤（转写已全量在内存，不考虑服务端搜索）

- [ ] **Step 3: 纪要组件**

`MeetingSummary.vue`：

- 每个 section（要点/决定/待确认/阻塞）逐条渲染，`@click` 触发 `jump(atMs)`
- 事项预览取前 3 条
- 空 section 不渲染

- [ ] **Step 4: 导出与同步**

`MeetingActions.vue`：

- 「导出为文档」→ 调 `createItem({kind:'canvas', title: `${title} · 会议纪要`})` → 把纪要 Markdown + 时间轴拼成 BlockSuite 可接受的快照 → `PUT /items/:id/content`
- 「同步事项」→ 复用 `requestItemCandidates` 的候选格式（`ItemExtractCandidate`），把 `actionItems` 映射过去 → 打开既有的 `CollectDialog`
- 未识别 owner 的条目在弹窗里显示「负责人待补」标签

- [ ] **Step 5: i18n**

五语言各加一组 `workbench.meeting.*` 键（导航、状态、空态、按钮、错误提示、确认弹窗）。`meetingStatusLabel` 改成 `t('workbench.meeting.status.' + status)`，删掉 Task 13 的硬编码 map，同步更新 `workbench.meeting.test.ts` 为断言键存在。

- [ ] **Step 6: 手工验证**

按原型的对照点逐项确认：播放跳转、时间轴高亮、说话人改名后重算、部分完成的占位行、失败态重试、导出文档、同步事项弹窗。

- [ ] **Step 7: 提交**

```bash
git add frontend/src/views/workbench/components/Meeting*.vue \
        frontend/src/i18n/locales/
git commit -m "feat(meeting): 详情页、时间轴、纪要与事项同步"
```

---

## M4 · 收尾（Task 17–18）

### Task 17: 保留期清理任务

**Files:**
- Create: `internal/application/service/meetingrecording/cleanup.go`
- Modify: `internal/application/service/workbench/cleanup.go`（或在既有的 cleanup runner 里挂一行）
- Test: `internal/application/service/meetingrecording/cleanup_test.go`

**Interfaces:**
- Produces: `func (s *Service) CleanupExpiredAudio(ctx context.Context, now time.Time, batch int) (int, error)`

- [ ] **Step 1: 写失败的测试**

```go
package meetingrecording

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestCleanupClearsAudioButKeepsSummary(t *testing.T) {
	repo := newFakeRepo()
	rec := &types.MeetingRecording{ID: "r1", TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Status: types.MeetingStatusReady, AudioPath: "meeting/r1",
		AudioBytes: 1024, AudioMime: "audio/mpeg"}
	past := time.Now().Add(-time.Hour)
	rec.AudioExpiresAt = &past
	rec.Segments = types.JSON(`[{"startMs":0,"endMs":1000,"text":"好","speaker":"spk0"}]`)
	rec.SummaryJSON = types.JSON(`{"title":"周会","keyPoints":[],"decisions":[],"openQuestions":[],"blockers":[],"actionItems":[]}`)
	repo.rows = append(repo.rows, rec)

	files := &fakeFiles{}
	svc := NewService(repo, files, nil, nil, testMeetingConfig())
	n, err := svc.CleanupExpiredAudio(context.Background(), time.Now(), 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.True(t, files.deleted["meeting/r1"])
 	require.Empty(t, repo.rows[0].AudioPath)
	require.NotEmpty(t, repo.rows[0].Segments, "转写必须保留")
	require.NotEmpty(t, repo.rows[0].SummaryJSON, "纪要必须保留")
	require.Equal(t, types.MeetingStatusReady, repo.rows[0].Status)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/application/service/meetingrecording/ -run TestCleanup -v`
Expected: FAIL，`CleanupExpiredAudio undefined`

- [ ] **Step 3: 写实现**

- `ListExpiredAudio(now, batch)` → 逐条 `files.DeleteFile(audio_path)`（失败只记日志，不中断）→ `repo.ClearAudio(id)`
- 只在 `RetentionDays > 0` 时注册到 cleanup 定时任务；`= 0` 时该任务不注册
- 挂到既有的 workbench cleanup runner 旁（同一个 cron tick），避免再起一个定时器

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/application/service/meetingrecording/ -run TestCleanup -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/application/service/meetingrecording/cleanup.go \
        internal/application/service/meetingrecording/cleanup_test.go
git commit -m "feat(meeting): 音频保留期清理"
```

---

### Task 18: 部署文档与验收

**Files:**
- Modify: `README_CN.md`（功能概览加一行）
- Create: `website-docs/03-features/25-meeting-recording.md`
- Modify: `docker-compose.yml`（如需补 `depends_on` 注释）

- [ ] **Step 1: 写功能文档**

`website-docs/03-features/25-meeting-recording.md` 覆盖：

- 前置：需要一个 ASR sidecar（含模型体积、算力建议）
- 打开方式：`WEKNORA_WORKBENCH_ENABLED=true` + `WEKNORA_WORKBENCH_MEETINGS_ENABLED=true` + `ASR_SIDECAR_ENABLED=true`
- 离线部署：`scripts/asr-models-bundle.sh` 流程
- 已知限制：>40 分钟会议的说话人编号可能跨片错位；CPU 上 1 小时音频约 6–18 分钟
- 存储与保留期说明

- [ ] **Step 2: 端到端验收**

按 spec §10.4 执行：

1. 上传 40 分钟真实中文会议录音
2. 记录从上传到 `ready` 的墙钟时间（目标 ≤10 分钟）
3. 时间轴人工抽检 20 处，逐条核对
4. 事项候选准确率：勾选正确的 / 总数 ≥ 70%
5. 改名说话人 → 重算纪要 → 确认 `owner` 字段跟着变

- [ ] **Step 3: 提交**

```bash
git add README_CN.md website-docs/03-features/25-meeting-recording.md
git commit -m "docs(meeting): 功能文档与部署说明"
```

---

## 自检结果

**1. Spec 覆盖**

| Spec 章节 | 对应 Task |
|---|---|
| §3 数据模型 | Task 4、5 |
| §3.2 workbench kind 改动 | Task 6 |
| §4.1 任务编排 | Task 12 |
| §4.2 切片策略 | Task 8、9 |
| §4.3 sidecar 契约 | Task 2、7 |
| §4.4 偏移重排 | Task 8 |
| §4.5 失败与重试 | Task 12（`runSlices`） |
| §4.6 并发 | Task 8（常量）、Task 12 |
| §5 sidecar 部署 | Task 1、3 |
| §5.6 离线包 | Task 3 |
| §6.1 路由与导航 | Task 15 |
| §6.2 列表页 | Task 15 |
| §6.3 新建抽屉 | Task 15、14 |
| §6.4 详情页 | Task 16 |
| §6.6 导出与同步 | Task 16 |
| §8 存储与配额 | Task 11（参数）、Task 17 |
| §9 错误处理 | Task 4（常量）、Task 12 |
| §10 测试策略 | 各 Task 的测试步骤 |

无遗漏。

**2. 占位符扫描** — 无 TBD / TODO / 「类似 Task N」。所有代码步骤都有可执行内容。

**3. 类型一致性** — 已核对：`MeetingStatusPartial`（后端）↔ `'partial'`（前端）；`MeetingActionItem.Owner` 空串 ↔ 前端 `owner: string`（非可选）；`SliceState.Failed []int` ↔ `slice_state.failed: number[]`。

**4. 一处已知的路径偏差** — spec 写 `internal/application/service/meeting_recording/`，计划用 `meetingrecording/`（Go 包名不带下划线）。已在「目录与命名决策」节说明，实施时以计划为准。

---

## 执行方式

计划共 18 个任务、5 个里程碑：

| 里程碑 | 任务 | 交付物 |
|---|---|---|
| M1 | 1–3 | 可独立 `curl` 的 sidecar |
| M2 | 4–12 | 后端可跑通「上传 → 异步转写 → 纪要」，接口可供前端调 |
| M3 | 13–16 | 列表、录音、详情三 Tab 完整可用 |
| M4 | 17–18 | 清理任务与部署文档 |

每个任务结束都可独立验证、独立提交；M2 结束时可以用 `curl` 完整跑一次端到端，不必等前端。
