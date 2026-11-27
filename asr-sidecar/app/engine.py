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
