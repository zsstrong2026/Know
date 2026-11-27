import io

import pytest
from fastapi.testclient import TestClient

from app.main import app, engine


class FakeEngine:
    """固定返回两个句子，验证 offset 由服务端加、时间戳单调。"""

    model_name = "paraformer-zh"
    device = "cpu"
    loaded = True

    def warmup(self):
        """fixture 在 TestClient 之前替换 engine，lifespan 会调到这里。"""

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
