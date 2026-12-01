"""FunASR 推理封装。

把模型加载与推理隔离在一个类里，测试可以替换成假的实现，
不必在 CI 上下载几百 MB 权重。
"""
from __future__ import annotations

import os
import threading
import time
from dataclasses import dataclass

# 预热失败后的重试间隔（秒）。模型加载要经 ModelScope 联网校验 revision，
# DNS/网络抖动会让一次加载失败；不重试就只能重启容器才能恢复。
WARMUP_RETRY_SECONDS = float(os.getenv("ASR_WARMUP_RETRY_SECONDS", "30"))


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
        """后台线程调用；加载失败按固定间隔重试，直到成功。

        以前失败只打印一行就放弃，进程余生 loaded=False：健康检查一直报不可用，
        前端「一键启动」轮询超时，看起来像服务起不来，只能重启容器。现在失败会
        重试，后端 /health 与容器 healthcheck 都以 loaded 为准。
        """
        attempt = 0
        while not self.loaded:
            attempt += 1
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
            except Exception as exc:  # noqa: BLE001 - 启动失败不应杀死进程
                print(
                    f"[asr-sidecar] warmup failed (attempt {attempt}), "
                    f"retry in {WARMUP_RETRY_SECONDS:.0f}s: {exc}",
                    flush=True,
                )
                time.sleep(WARMUP_RETRY_SECONDS)
                continue
            with self._lock:
                self._model = model
                self.loaded = True
            print(f"[asr-sidecar] engine loaded (attempt {attempt})", flush=True)

    def transcribe(
        self, wav_path: str, language: str, hotwords: str, offset_ms: int, speaker: bool = True,
    ) -> dict:
        if not self.loaded or self._model is None:
            raise RuntimeError("engine not loaded")
        kwargs: dict = {"input": wav_path, "batch_size_s": 300, "sentence_timestamp": True}
        if language:
            kwargs["language"] = language
        if hotwords:
            kwargs["hotword"] = hotwords
        if not speaker:
            # 调用方明确不需要说话人标签。funasr 里真正管这件事的运行时开关是
            # return_spk_res：spk_model 是 AutoModel 构造期加载的，单次调用关不掉，
            # 但 return_spk_res=False 会跳过说话人聚类（整条流水线里最贵的一步），
            # 结果里也就没有 sentence_info[].spk。直接传 spk_model=False 不是
            # 合法的运行时参数，只会在 kwargs 里留一个没人读的键。
            kwargs["return_spk_res"] = False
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
                "speaker": _speaker_label(speaker_id, speaker),
            })
        speakers = sorted(
            {s["speaker"] for s in segments},
            # 按数字后缀排序，不能按字符串：spk10 会排在 spk2 前面，
            # 10 人以上的会议在 UI 下拉框里顺序就乱了。
            key=_speaker_order,
        )
        text = "".join(s["text"] for s in segments) or str(first.get("text", ""))
        duration_ms = int(first.get("duration", 0) * 1000) if first.get("duration") else (
            segments[-1]["endMs"] - offset_ms if segments else 0
        )
        return {"text": text, "durationMs": duration_ms, "segments": segments, "speakers": speakers}


def _speaker_label(speaker_id, enabled: bool) -> str:
    """拼说话人标签。

    关闭说话人分离时返回空串：前端把空串渲染成「未知说话人」，比编一个
    spk0 更诚实——spk0 会让用户以为那是一个真的被分离出来的 0 号说话人。
    开启分离但模型没给 spk 时仍按原有契约回退到 spk0（调用方一直依赖这条）。
    """
    if not enabled:
        return ""
    return f"spk{speaker_id}" if speaker_id is not None else "spk0"


def _speaker_order(label: str) -> tuple:
    """说话人标签的排序键：数字后缀升序，非数字标签排在后面按字典序。

    直接对字符串排序是字典序：spk10 < spk2，10 人以上的会议在 UI 下拉框里
    顺序就错了。空串（未知说话人）固定排最前，符合「未标注的排在开头」的直觉。
    """
    if not label:
        return (0, 0, "")
    suffix = label[3:] if label.startswith("spk") else label
    if suffix.isdigit():
        return (1, int(suffix), "")
    return (2, 0, label)
