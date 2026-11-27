from fastapi.testclient import TestClient

from app.main import app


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
