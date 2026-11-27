"""墨匣 ASR sidecar：只在内网被 Go 侧调用，无鉴权（同 docreader 现状）。"""
from __future__ import annotations

import os
import subprocess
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


def probe_duration_seconds(path: str) -> float | None:
    """用 ffprobe 读容器时长（秒）；读不到时返回 None。

    为什么要有这一层：MAX_AUDIO_SECONDS 是保护性上限（默认 40 分钟），
    以前只写在文档里、代码从不检查——超长文件会一路进入推理，把内存和
    显存打满。这里只问容器头的 format=duration，不扫流：会议录音是单一
    音轨，扫流在几百 MB 文件上会慢一个数量级。

    任何失败（ffprobe 没装、容器头没写时长、输出无意义）都返回 None 并
    继续：Go 侧本来就会按片切开，这个上限只是兜底，不该让「探测不到」
    变成「整个上传失败」。
    """
    try:
        out = subprocess.run(
            [
                "ffprobe", "-v", "error",
                "-show_entries", "format=duration",
                "-of", "default=nw=1:nk=1", path,
            ],
            capture_output=True, timeout=10, check=False,
        )
    except (OSError, subprocess.SubprocessError) as exc:  # noqa: BLE001
        print(f"[asr-sidecar] ffprobe unavailable, skip duration guard: {exc}", flush=True)
        return None
    if out.returncode != 0:
        print(
            f"[asr-sidecar] ffprobe failed (rc={out.returncode}), skip duration guard",
            flush=True,
        )
        return None
    try:
        duration = float(out.stdout.decode("utf-8", "replace").strip())
    except ValueError:
        return None
    if duration <= 0:
        return None
    return duration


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
        # 解码前先量时长：超长音频进推理会把内存/显存打满，而且一次转写要
        # 跑很久，用户等到最后才失败。探测失败不拦截（见 probe_duration_seconds），
        # 因为 Go 侧本来就会按片切开。
        duration = probe_duration_seconds(tmp.name)
        if duration is not None and duration > MAX_AUDIO_SECONDS:
            raise HTTPException(
                status_code=400,
                detail={
                    "code": "audio_too_long",
                    "message": (
                        f"audio duration {duration:.0f}s exceeds limit {MAX_AUDIO_SECONDS}s"
                    ),
                },
            )
        try:
            result = engine.transcribe(tmp.name, language, hotwords, offset_ms, speaker)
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
