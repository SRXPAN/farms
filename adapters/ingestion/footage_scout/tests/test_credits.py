"""Author and licence of the footage: stated by the platform or left unknown."""

from __future__ import annotations

import functools
import http.server
import json
import shutil
import subprocess
import sys
import threading
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter
import scout
import shots

YTDLP = Path(__file__).resolve().parents[4] / "tools" / "yt-dlp" / "yt-dlp.exe"


def test_parse_credit_keeps_unknown_unknown() -> None:
    assert scout.parse_credit(None) == {}
    assert scout.parse_credit("[download] 100%\ncredit:{}\n") == {}
    assert scout.parse_credit("credit:not json") == {} and scout.parse_credit("credit:[1]") == {}
    line = 'credit:{"channel": "Chan", "uploader": "Up", "license": "Creative Commons Attribution"}'
    assert scout.parse_credit(line) == {"author": "Chan", "license_terms": "Creative Commons Attribution"}
    assert scout.parse_credit('credit:{"uploader": "Up", "license": null}') == {"author": "Up"}


def test_shots_carry_the_credit_of_their_video(monkeypatch, tmp_path: Path) -> None:
    videos = [
        {"id": "a", "title": "A", "duration": 30.0, "url": "https://youtu.be/a", "author": "Search name"},
        {"id": "b", "title": "B", "duration": 30.0, "url": "https://youtu.be/b", "author": ""},
    ]
    monkeypatch.setattr(scout, "search_candidates", lambda *a, **k: (videos, ""))

    def fake_download(url, dest, max_height):
        dest.write_bytes(b"raw")
        out = 'credit:{"channel": "Page name", "license": "CC BY"}' if url.endswith("a") else ""
        return subprocess.CompletedProcess([url], 0, stdout=out, stderr="")

    def fake_cut(raw, start, length, mp4, thumb):
        mp4.write_bytes(b"shot")
        return True

    monkeypatch.setattr(scout, "download_video_only", fake_download)
    monkeypatch.setattr(shots, "probe_duration", lambda raw: 30.0)
    monkeypatch.setattr(shots, "detect_scenes", lambda raw: [])
    monkeypatch.setattr(shots, "cut_shot", fake_cut)
    monkeypatch.setattr(shots, "build_sheet", lambda *a: True)
    monkeypatch.setattr(adapter.hashing, "is_black_transition", lambda paths: False)
    monkeypatch.setattr(adapter.hashing, "compute_hashes", lambda thumb: ("", ""))
    monkeypatch.setattr(adapter.text_hints, "analyze", lambda root, items: "")
    req = adapter.AdapterRequest(job_id="t", stage="ingestion", schema_version="1.1", workdir=str(tmp_path / "w"),
                                 payload={"query": "x", "shots_dir": str(tmp_path / "shots"), "max_videos": 2})
    res = adapter.process_request(req)
    assert res.ok, res.error_reason
    credits = {s["source_url"]: (s["author"], s["license_terms"]) for s in res.data["shots"]}
    assert credits == {"https://youtu.be/a": ("Page name", "CC BY"), "https://youtu.be/b": ("", "")}


def test_real_ytdlp_downloads_and_prints_the_credit(tmp_path: Path) -> None:
    """--print normally only simulates. The after_move stage must keep the download itself."""
    exe = str(YTDLP) if YTDLP.is_file() else shutil.which("yt-dlp")
    if not exe:
        pytest.skip("yt-dlp недоступний")
    www = tmp_path / "www"
    www.mkdir()
    (www / "clip.mp4").write_bytes(b"x" * 4096)
    handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(www))
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    try:
        link = f"http://127.0.0.1:{srv.server_port}/clip.mp4?sig=SECRET"
        info = {"id": "x1", "title": "T", "extractor": "test", "extractor_key": "Generic",
                "webpage_url": "https://example.test/1", "channel": "Канал", "license": "CC BY",
                "formats": [{"format_id": "1", "url": link, "ext": "mp4", "vcodec": "h264", "acodec": "none"}]}
        (tmp_path / "info.json").write_text(json.dumps(info), encoding="utf-8")
        dest = tmp_path / "out.mp4"
        proc = subprocess.run(
            [exe, "--ignore-config", "--proxy", "", "--no-warnings", "--fixup", "never", "--load-info-json", str(tmp_path / "info.json"),
             "--print", "after_move:" + scout.CREDIT_TEMPLATE, "-o", str(dest)],
            capture_output=True, text=True, encoding="utf-8", check=False, timeout=60)
    finally:
        srv.shutdown()
        srv.server_close()
    assert proc.returncode == 0, proc.stderr
    assert dest.stat().st_size == 4096
    assert scout.parse_credit(proc.stdout) == {"author": "Канал", "license_terms": "CC BY"}
    assert "SECRET" not in proc.stdout
