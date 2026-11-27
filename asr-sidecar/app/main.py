"""墨匣 ASR sidecar：只在内网被 Go 侧调用，无鉴权（同 docreader 现状）。"""
from __future__ import annotations

import os
import tempfile
import threading
from contextlib import asynccontextmanager

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import JSONResponse
from starlette.exceptions import HTTPException as StarletteHTTPException

from app.engine import Engine

VERSION = "1.0.0"

MAX_AUDIO_SECONDS = int(os.getenv("ASR_MAX_AUDIO_SECONDS", "2400"))
ALLOWED_MIME_PREFIX = "audio/"
# ffmpeg 抽轨后统一成 wav；也接受 video 容器，由 Go 侧先抽轨，这里只兜底 audio/*。
ALLOWED_MIME_EXTRA = {"video/mp4", "video/quicktime", "application/octet-stream"}

engine = Engine()


@asynccontextmanager
async def lifespan(_: FastAPI):
    # 预热放后台线程：加载 20–40 秒，不能阻塞健康检查端口起来。
    threading.Thread(target=engine.warmup, daemon=True).start()
    yield


app = FastAPI(title="weknora-asr-sidecar", version=VERSION, lifespan=lifespan)


@app.exception_handler(StarletteHTTPException)
async def http_exception_handler(_request, exc: StarletteHTTPException):
    detail = exc.detail
    if isinstance(detail, dict) and "code" in detail:
        return JSONResponse(status_code=exc.status_code, content={"error": detail})
    return JSONResponse(
        status_code=exc.status_code,
        content={"error": {"code": "bad_request", "message": str(detail)}},
    )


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
