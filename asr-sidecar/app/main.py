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

# 说话人分离开关的唯一事实来源。
#
# 以前 /transcribe 的 speaker 参数硬编码默认 True，于是 ASR_ENABLE_SPEAKER=false 只
# 影响 /models 的模型列表，真正干活的接口永远开着分离 —— 运维以为关掉了，实际没关。
def speaker_enabled_by_default() -> bool:
    return os.getenv("ASR_ENABLE_SPEAKER", "true").strip().lower() == "true"


# MAX_AUDIO_BYTES 是「读进内存之前」的体积硬闸，由 MAX_AUDIO_SECONDS 反推：
# 按 64 kbps（8 KB/s）这种很宽松的码率估算，正常音频绝不会超过它；它只用来
# 挡明显不可能的体积（防止 read() 把内存打满）。上限再压到 512 MB，避免把
# 超长配置（例如有人把 ASR_MAX_AUDIO_SECONDS 调到几天）放大成荒谬的值。
MAX_AUDIO_BYTES = min(MAX_AUDIO_SECONDS * 8_000, 512 * 1024 * 1024)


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
        "spk": "cam++" if speaker_enabled_by_default() else "",
    }


@app.post("/transcribe")
async def transcribe(
    file: UploadFile = File(...),
    language: str = Form(""),
    hotwords: str = Form(""),
    offset_ms: int = Form(0),
    speaker: bool | None = Form(None),
) -> dict:
    if not (file.content_type or "").startswith(ALLOWED_MIME_PREFIX) \
            and file.content_type not in ALLOWED_MIME_EXTRA:
        raise HTTPException(
            status_code=400,
            detail={"code": "unsupported_format", "message": f"unsupported mime {file.content_type}"},
        )
    # 调用方没传 speaker 时按 ASR_ENABLE_SPEAKER 兜底：运维关掉分离就真的关掉，
    # 而不是只有 /models 里少一个模型名。
    enable_speaker = speaker_enabled_by_default() if speaker is None else speaker
    # 先按上传声明的大小拦一次：await file.read() 会把整个文件读进内存，
    # 而「时长超限」的判定在那之后（要落临时文件才能 ffprobe），对 2 小时的
    # 高码率音频来说，那时内存早就被打满了。这里用宽松的 64 kbps 估算出字节
    # 上限（真正的权威判定仍是下面的时长探测），只挡明显不可能的体积。
    # Starlette 在 multipart 解析时填好 size；拿不到（旧版本）就跳过。
    if file.size is not None and file.size > MAX_AUDIO_BYTES:
        raise HTTPException(
            status_code=413,
            detail={
                "code": "audio_too_large",
                "message": (
                    f"upload is {file.size} bytes, exceeds limit {MAX_AUDIO_BYTES}"
                ),
            },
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
            result = engine.transcribe(tmp.name, language, hotwords, offset_ms, enable_speaker)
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
