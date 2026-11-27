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
