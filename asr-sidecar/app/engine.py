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


# FunASR 的模型别名 → 卷内实际目录名。
#
# 别名是 FunASR 内置的短名（paraformer-zh / fsmn-vad / ct-punc / cam++），
# 卷里的目录才是 modelscope 下载时落盘的名字。两者不一致，所以必须显式映射：
# warmup 时据此拼本地路径，命中就绕开联网下载。
_ALIAS_TO_DIR = {
    "paraformer-zh": "speech_seaco_paraformer_large_asr_nat-zh-cn-16k-common-vocab8404-pytorch",
    "fsmn-vad": "speech_fsmn_vad_zh-cn-16k-common-pytorch",
    "ct-punc": "punc_ct-transformer_cn-en-common-vocab471067-large",
    "cam++": "speech_campplus_sv_zh-cn_16k-common",
}


class Engine:
    """真实实现延迟加载；构造时不碰磁盘。"""

    def __init__(self) -> None:
        self.model_name = os.getenv("ASR_SIDECAR_MODEL", "paraformer-zh")
        self.device = os.getenv("ASR_DEVICE", "auto")
        self.loaded = False
        self._lock = threading.Lock()
        self._model = None

    def _local_model_path(self, alias: str) -> str:
        """把模型别名换成 /models 卷里的本地目录，找不到就原样返回别名。

        为什么必须这么做：FunASR 的 get_or_download_model_dir 只有在 **入参本身
        是已存在的本地路径** 时才跳过下载；传 "paraformer-zh" 这类别名时，即使卷里
        权重齐全，也会走 snapshot_download 逐个联网校验。实测每次启动要多花 3–5
        分钟，网络不通时更会一直卡在「下载模型并加载引擎」——这正是用户看到的卡住。

        卷内布局是 <MODELSCOPE_CACHE>/hub/iic/<模型目录名>（modelscope 1.22 的约定），
        因此按别名到目录名的映射逐个探测。
        """
        rel = _ALIAS_TO_DIR.get(alias)
        if not rel:
            return alias
        cache = os.getenv("MODELSCOPE_CACHE", "/models").strip() or "/models"
        path = os.path.join(cache, "hub", "iic", rel)
        return path if os.path.isdir(path) else alias

    def warmup(self) -> None:
        """后台线程调用；加载失败只记录，健康检查保持 not loaded。"""
        try:
            from funasr import AutoModel

            model = AutoModel(
                model=self._local_model_path(self.model_name),
                vad_model=self._local_model_path("fsmn-vad"),
                punc_model=self._local_model_path("ct-punc"),
                spk_model=self._local_model_path("cam++"),
                disable_update=True,
                device="cpu" if self.device in ("cpu", "auto") else self.device,
            )
            with self._lock:
                self._model = model
                self.loaded = True
        except Exception as exc:  # noqa: BLE001 - 启动失败不应杀死进程
            print(f"[asr-sidecar] warmup failed: {exc}", flush=True)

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
