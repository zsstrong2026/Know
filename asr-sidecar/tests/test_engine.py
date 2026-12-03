"""`Engine.transcribe` 的直接单测。

`test_api.py` 里的 `FakeEngine` 自己就把 `offset_ms` 加进了片段，所以那一层只能
证明 `main.py` 没有二次叠加，碰不到 `engine.py` 的算术。这里用假的 `_model`
模仿 funasr 的返回形状（`generate()` -> `list[dict]`，`sentence_info` 里是毫秒），
把 offset 叠加、`durationMs` 回退、`sentence_info[].spk` 到 `spk<N>` 的映射钉住。
不加载 funasr、不联网、不读真实音频。
"""

import pytest

from app.engine import Engine

OFFSET_MS = 1_200_000

# funasr 的 sentence_info：start/end 已是毫秒，spk 是整数，最后一行故意不带 spk。
SENTENCES = [
    {"start": 1240, "end": 4680, "text": " 我们先过一下进度。 ", "spk": 0},
    {"start": 5200, "end": 6100, "text": "好。", "spk": 1},
    {"start": 7000, "end": 7500, "text": "没有说话人标签。"},
]


class StubModel:
    """替代 funasr AutoModel：只回放构造时给的 payload，并记录调用参数。"""

    def __init__(self, payload: dict):
        self.payload = payload
        self.calls: list[dict] = []

    def generate(self, **kwargs):
        self.calls.append(kwargs)
        return [self.payload]


def make_engine(payload: dict) -> Engine:
    engine = Engine()
    engine._model = StubModel(payload)
    engine.loaded = True
    return engine


def test_offset_ms_is_added_to_every_segment():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    # 原始 1240 -> 1201240，逐段精确到毫秒，没有二次叠加或漏加。
    assert [s["startMs"] for s in result["segments"]] == [1201240, 1205200, 1207000]
    assert [s["endMs"] for s in result["segments"]] == [1204680, 1206100, 1207500]


def test_speaker_is_mapped_from_sentence_info_spk():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    # 前两行有 spk，最后一行 spk 缺失 -> "spk0"。
    assert [s["speaker"] for s in result["segments"]] == ["spk0", "spk1", "spk0"]


def test_text_is_stripped_and_concatenated():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    assert [s["text"] for s in result["segments"]] == ["我们先过一下进度。", "好。", "没有说话人标签。"]
    assert result["text"] == "我们先过一下进度。好。没有说话人标签。"


def test_duration_falls_back_to_last_raw_end_without_offset():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    # 模型没给 duration：回退到 segments[-1].endMs - offset_ms，即原始末段 end 7500，
    # 而不是叠加后的 1207500。
    assert "duration" not in engine._model.payload
    assert result["durationMs"] == 7500


def test_duration_uses_model_value_in_seconds_when_present():
    engine = make_engine({"duration": 9.5, "sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    # funasr 的 duration 是秒，转成毫秒。
    assert result["durationMs"] == 9500


def test_speakers_lists_each_distinct_label_once():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    assert result["speakers"] == ["spk0", "spk1"]


def test_empty_sentence_info_yields_no_segments_and_zero_duration():
    engine = make_engine({"text": "回退文本"})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS)

    assert result["segments"] == []
    assert result["speakers"] == []
    assert result["text"] == "回退文本"
    assert result["durationMs"] == 0


def test_generate_receives_input_and_only_non_empty_language_and_hotwords():
    engine = make_engine({"sentence_info": SENTENCES})

    engine.transcribe("unused.wav", "", "", OFFSET_MS)
    engine.transcribe("unused.wav", "zh", "墨匣,会议", OFFSET_MS)

    bare, full = engine._model.calls
    assert bare == {"input": "unused.wav", "batch_size_s": 300, "sentence_timestamp": True}
    assert full["language"] == "zh"
    assert full["hotword"] == "墨匣,会议"
    assert full["input"] == "unused.wav"


def test_transcribe_raises_when_not_loaded():
    engine = Engine()
    assert engine.loaded is False
    assert engine._model is None

    with pytest.raises(RuntimeError, match="engine not loaded"):
        engine.transcribe("unused.wav", "", "", OFFSET_MS)


def test_speaker_false_skips_diarization_and_emits_empty_labels():
    engine = make_engine({"sentence_info": SENTENCES})

    result = engine.transcribe("unused.wav", "", "", OFFSET_MS, speaker=False)

    # 不请求说话人分离：return_spk_res=False 是 funasr 运行时的开关。
    assert engine._model.calls[0]["return_spk_res"] is False
    # 标签必须是空串，不能编一个 spk0：前端把空串渲染成「未知说话人」。
    assert [s["startMs"] for s in result["segments"]] == [1201240, 1205200, 1207000]
    assert {s["speaker"] for s in result["segments"]} == {""}
    assert result["speakers"] == [""]


def test_speaker_true_does_not_pass_return_spk_res():
    engine = make_engine({"sentence_info": SENTENCES})

    engine.transcribe("unused.wav", "", "", OFFSET_MS, speaker=True)

    # 默认路径必须与改动前完全一致：不多传任何键。
    assert "return_spk_res" not in engine._model.calls[0]


def test_speakers_are_sorted_by_numeric_suffix():
    # 10 个以上说话人：字符串排序会得到 spk1, spk10, spk2…
    sentences = [
        {"start": i * 100, "end": i * 100 + 50, "text": f"第{i}句", "spk": i}
        for i in range(12)
    ]
    engine = make_engine({"sentence_info": sentences})

    result = engine.transcribe("unused.wav", "", "", 0)

    assert result["speakers"] == [f"spk{i}" for i in range(12)]


def test_local_model_path_resolves_alias_to_volume_dir(tmp_path, monkeypatch):
    """别名命中卷内目录时返回本地绝对路径，避免每次启动联网重下。

    FunASR 只有在入参本身是已存在的本地路径时才跳过 snapshot_download；
    传 "paraformer-zh" 这类别名会无论权重是否齐全都联网校验。
    """
    from app.engine import _ALIAS_TO_DIR

    dirname = _ALIAS_TO_DIR["paraformer-zh"]
    target = tmp_path / "hub" / "iic" / dirname
    target.mkdir(parents=True)
    monkeypatch.setenv("MODELSCOPE_CACHE", str(tmp_path))

    engine = Engine()
    engine.model_name = "paraformer-zh"

    assert engine._local_model_path("paraformer-zh") == str(target)


def test_local_model_path_falls_back_to_alias_when_missing(tmp_path, monkeypatch):
    """卷内没有该模型时保留别名，让 FunASR 自己下载（首次安装路径）。"""
    monkeypatch.setenv("MODELSCOPE_CACHE", str(tmp_path))

    engine = Engine()

    assert engine._local_model_path("paraformer-zh") == "paraformer-zh"


def test_local_model_path_passes_unknown_name_through(tmp_path, monkeypatch):
    """未知别名（用户自填的本地路径或第三方模型）不做映射，原样透传。"""
    monkeypatch.setenv("MODELSCOPE_CACHE", str(tmp_path))

    engine = Engine()

    assert engine._local_model_path("/custom/local/model") == "/custom/local/model"
