from __future__ import annotations

import hashlib
import io
import json
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parents[1]
ROOT = HERE.parents[2]
sys.path.insert(0, str(HERE))
sys.path.insert(0, str(ROOT / "scripts"))

import model_download

import main as adapter
import shots
import text_hints


def local_request(tmp_path: Path, **fields):
    req = adapter.AdapterRequest(job_id="top_demo", stage="ingestion", schema_version="1.1",
                                 workdir=str(tmp_path / "work"), payload={"project_root": str(tmp_path), **fields})
    return adapter.process_request(req)


def test_hints_are_suggestions_not_verdicts():
    caption = [200, 755, 800, 880]
    hud = [710, 60, 890, 168]
    sign = [210, 345, 790, 630]
    assert text_hints.summarize([[], [], []], []) == {"label": "clear", "frames": 3, "hits": 0, "boxes": []}
    assert text_hints.summarize([[caption], [], []], [])["label"] == "text"
    assert text_hints.summarize([[sign]] * 3, [sign])["label"] == "text"
    assert text_hints.summarize([[hud]] * 3, [hud])["label"] == "hud"
    result = text_hints.summarize([[caption], [], [caption]], [])
    assert result == {"label": "captions", "frames": 3, "hits": 2, "boxes": []}


def test_missing_or_untrusted_model_never_hides_a_shot(tmp_path):
    rows = [{"thumb_path": "thumbnail.jpg", "n": 12}]
    assert text_hints.analyze(tmp_path, rows)
    f = tmp_path / "tools/models/opencv/bad.onnx"
    f.parent.mkdir(parents=True)
    f.write_bytes(b"bad")
    (tmp_path / "config").mkdir()
    (tmp_path / "config/ppocr.json").write_text(json.dumps({"model": f.name, "size_bytes": 3, "sha256": "0"*64}))
    with pytest.raises(ValueError, match="SHA-256"):
        text_hints.Detector(tmp_path)
    assert text_hints.analyze(tmp_path, rows)
    assert rows == [{"thumb_path": "thumbnail.jpg", "n": 12}]


def test_local_batch_loads_once_and_never_touches_other_data(monkeypatch, tmp_path):
    d = tmp_path / "data/assets/topics/topic/shots"
    d.mkdir(parents=True)
    touches = []
    for p in (d / "a.jpg", d / "b.jpg", tmp_path / "protected.jpg"):
        p.write_bytes(b"fixture")
    monkeypatch.setattr(text_hints.Detector, "__init__", lambda self, root: touches.append("load"))
    monkeypatch.setattr(text_hints.Detector, "detect", lambda self, p: touches.append(p.name) or [])
    res = local_request(tmp_path, action="inspect_text", files={"a": str(d / "a.jpg"), "b": str(d / "b.jpg"),
                        "bad": str(tmp_path / "protected.jpg"), "missing": str(d / "c.jpg")})
    assert res.ok and set(res.data["hints"]) == {"a", "b"}
    assert res.data["hints"]["a"]["frames"] == 1
    assert touches == ["load", "a.jpg", "b.jpg"]


def test_scene_limit_filter_and_repeated_source(monkeypatch, tmp_path):
    # A sequence of short scenes cannot be treated as one continuous shot.
    scenes = [(0.0, 1.8), (1.8, 3.6), (3.6, 5.4)]
    assert not shots.plan_shots(scenes, 5.4, 0, 0, 1, 3, 5, min_scene_sec=2)
    assert len(shots.plan_shots(scenes, 5.4, 0, 0, 1, 3, 5, min_scene_sec=1)) == 3
    d = tmp_path / "shots"
    d.mkdir()
    original = d / "film_000.mp4"
    original.write_bytes(b"shared")
    monkeypatch.setattr(shots, "probe_duration", lambda _: 3)
    monkeypatch.setattr(shots, "detect_scenes", lambda _: [(0, 3)])
    monkeypatch.setattr(shots, "cut_shot", lambda *args: args[-2].write_bytes(b"fresh"))
    monkeypatch.setattr(adapter.hashing, "is_black_transition", lambda _: True)
    monkeypatch.setattr(adapter.hashing, "compute_hashes", lambda _: ("0"*16, "a"*16))
    req = adapter.AdapterRequest(job_id="test", stage="ingestion", schema_version="1.1",
                                 workdir=str(tmp_path), payload={"filter_black": True})
    video = {"id": "film", "title": "Film", "url": "local"}
    assert not adapter.cut_video(req, video, original, d, d, 1)
    assert original.read_bytes() == b"shared"
    req.payload["filter_black"] = False
    kept = adapter.cut_video(req, video, original, d, d, 1)
    assert len(kept) == 1 and Path(kept[0]["file_path"]).read_bytes() == b"fresh"
    assert original.read_bytes() == b"shared"


def test_decode_upload_duration_and_hashes(tmp_path, monkeypatch):
    bin_dir = ROOT / "tools/ffmpeg"
    if (bin_dir / "ffmpeg.exe").exists():
        import os
        monkeypatch.setenv("PATH", str(bin_dir) + os.pathsep + os.environ.get("PATH", ""))
    if not shutil.which("ffmpeg") or not shutil.which("ffprobe"):
        pytest.skip("local FFmpeg required")
    d = tmp_path / "data/assets/topics/topic/shots"
    d.mkdir(parents=True)
    mp4 = d / "up_fixture.mp4"
    mp4.write_bytes(b"0000ftypinvalid")
    bad = local_request(tmp_path, action="inspect_upload", upload=str(mp4))
    assert not bad.ok and bad.error_code == "INVALID_MEDIA" and not list(d.glob("*.jpg"))
    subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=2:r=25",
                    "-c:v", "libx264", "-y", str(mp4)], check=True)
    ok = local_request(tmp_path, action="inspect_upload", upload=str(mp4))
    assert ok.ok and ok.data["duration_ms"] == 2000
    assert len(ok.data["phash"]) == len(ok.data["dhash"]) == 16
    assert len(list(d.glob("*.jpg"))) == 3 and not list(d.glob("*.part*"))


def test_offline_integrity_and_atomic_install(monkeypatch, tmp_path):
    target = tmp_path / "model.onnx"
    url = "https://media.githubusercontent.com/media/opencv/fixture"
    sha = hashlib.sha256(b"model").hexdigest()
    with pytest.raises(FileNotFoundError):
        model_download.ensure(target, url, sha, True)
    with pytest.raises(ValueError):
        model_download.ensure(target, "https://huggingface.co.invalid/model", sha, False)
    assert not model_download.allowed("http://huggingface.co/files")
    assert not model_download.allowed("https://user@huggingface.co/files")
    monkeypatch.setattr(model_download, "build_opener", lambda *_: type("Opener", (), {
        "open": lambda *a, **k: io.BytesIO(b"model")})())
    with pytest.raises(ValueError):
        model_download.ensure(target, url, "0"*64, False)
    assert not list(tmp_path.iterdir())
    model_download.ensure(target, url, sha, False)
    model_download.ensure(target, url, sha, True)
    with pytest.raises(ValueError):
        model_download.ensure(target, url, "0"*64, False)
    assert target.read_bytes() == b"model"
