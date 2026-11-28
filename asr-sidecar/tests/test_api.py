import io

import pytest
from fastapi.testclient import TestClient

from app.main import app, engine


class FakeEngine:
    """固定返回两个句子，验证 offset 由服务端加、时间戳单调。"""

    model_name = "paraformer-zh"
    device = "cpu"
    loaded = True

    def __init__(self):
        # 记录最后一次 transcribe 的 speaker 参数：断言 Form 的默认值与透传。
        self.speaker_arg = None

    def warmup(self):
        """fixture 在 TestClient 之前替换 engine，lifespan 会调到这里。"""

    def transcribe(self, wav_path, language, hotwords, offset_ms, speaker=True):
        self.speaker_arg = speaker
        base = offset_ms
        # 关闭分离时引擎返回空字符串标签（见 engine._speaker_label），
        # 这里照抄那个契约，才能验证接口层没有二次加工。
        if not speaker:
            labels = ["", ""]
            speakers = [""]
        else:
            labels = ["spk0", "spk1"]
            speakers = ["spk0", "spk1"]
        return {
            "text": "我们先过一下进度。好。",
            "durationMs": 9000,
            "segments": [
                {"startMs": base + 1240, "endMs": base + 4680, "text": "我们先过一下进度。",
                 "speaker": labels[0]},
                {"startMs": base + 5200, "endMs": base + 6100, "text": "好。",
                 "speaker": labels[1]},
            ],
            "speakers": speakers,
        }


@pytest.fixture()
def fake_engine(monkeypatch):
    fake = FakeEngine()
    monkeypatch.setattr("app.main.engine", fake)
    return fake


@pytest.fixture(autouse=True)
def no_duration_probe(monkeypatch):
    """默认让时长探测「失败」，避免测试结果依赖本机是否装了 ffprobe。

    需要走超长路径的测试自己再 monkeypatch 一次，覆盖这个桩。
    """
    monkeypatch.setattr("app.main.probe_duration_seconds", lambda _path: None)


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


def test_health_reports_not_loaded_before_warmup():
    with TestClient(app) as client:
        body = client.get("/health").json()
    assert body["status"] == "ok"
    assert body["engine"] == "funasr"
    # 只断言类型会放过「loaded 恒为 True」的错误实现：健康检查是 Go 侧判断
    # 能不能开始转写的唯一依据，必须断言真实值。测试进程里不会加载模型
    # （warmup 需要下载权重），所以这里必须是 False。
    assert isinstance(body["loaded"], bool)
    assert body["loaded"] is False


def test_transcribe_rejects_audio_longer_than_limit(monkeypatch, fake_engine):
    # 桩掉时长探测：不依赖本机 ffprobe，也不构造真的超长音频。
    monkeypatch.setattr("app.main.probe_duration_seconds", lambda _path: 3600.0)
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
        )
    assert resp.status_code == 400
    assert resp.json()["error"]["code"] == "audio_too_long"
    # 超长必须在解码前就被拦下：引擎一次都不该被调用。
    assert fake_engine.speaker_arg is None


def test_transcribe_skips_guard_when_probe_fails(fake_engine):
    # 默认 fixture 已把探测变成 None（ffprobe 不可用/读不到时长）：
    # 这时不能拦截，Go 侧自己会切片。
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
        )
    assert resp.status_code == 200


def test_transcribe_without_speaker_yields_empty_labels(fake_engine):
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
            data={"speaker": "false"},
        )
    assert resp.status_code == 200
    body = resp.json()
    assert fake_engine.speaker_arg is False, "speaker=false 必须透传到引擎"
    # 空串而不是伪造的 spk0：前端据此走「未知说话人」兜底。
    assert [s["speaker"] for s in body["segments"]] == ["", ""]
    assert body["speakers"] == [""]


def test_transcribe_speaker_defaults_to_true(fake_engine, monkeypatch):
    # 默认（未设置 ASR_ENABLE_SPEAKER）仍是开启分离：保持既有行为。
    monkeypatch.delenv("ASR_ENABLE_SPEAKER", raising=False)
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
        )
    assert resp.status_code == 200
    assert fake_engine.speaker_arg is True, "缺省必须保持原来的 true"


def test_transcribe_speaker_defaults_to_disabled_by_env(fake_engine, monkeypatch):
    # ASR_ENABLE_SPEAKER=false 必须真的关掉分离：以前它只影响 /models，
    # /transcribe 的 speaker 参数硬编码 True，等于这个开关从产品里不可达。
    monkeypatch.setenv("ASR_ENABLE_SPEAKER", "false")
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
        )
    assert resp.status_code == 200
    assert fake_engine.speaker_arg is False, "环境变量关闭分离后引擎必须收到 False"
    assert [s["speaker"] for s in resp.json()["segments"]] == ["", ""]


def test_transcribe_explicit_speaker_overrides_env(fake_engine, monkeypatch):
    # 显式传参优先于环境变量：Go 侧将来要按请求粒度覆盖时不必改配置。
    monkeypatch.setenv("ASR_ENABLE_SPEAKER", "false")
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE"), "audio/wav")},
            data={"speaker": "true"},
        )
    assert resp.status_code == 200
    assert fake_engine.speaker_arg is True


def test_transcribe_rejects_oversized_upload_before_read(fake_engine, monkeypatch):
    # 体积硬闸必须在 read() 之前生效：否则 await file.read() 先把整个文件读进
    # 内存，audio_too_long 那道时长检查根本来不及保护内存。
    monkeypatch.setattr("app.main.MAX_AUDIO_BYTES", 8)
    with TestClient(app) as client:
        resp = client.post(
            "/transcribe",
            files={"file": ("a.wav", io.BytesIO(b"RIFF0000WAVE-too-big"), "audio/wav")},
        )
    assert resp.status_code == 413
    assert resp.json()["error"]["code"] == "audio_too_large"
    assert fake_engine.speaker_arg is None, "超体积的请求不该进入引擎"


def test_models_lists_four_models():
    with TestClient(app) as client:
        body = client.get("/models").json()
    assert set(body) == {"asr", "vad", "punc", "spk"}
    assert body["vad"] == "fsmn-vad"
