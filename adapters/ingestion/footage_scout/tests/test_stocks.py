"""Offline unit tests for optional Pexels & Pixabay B-roll stock search."""

from __future__ import annotations

import http.server
import io
import json
import sys
import threading
import urllib.error
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import main as adapter
import stocks


def _start_mock_server():
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path.startswith("/redirect"):
                assert self.headers.get("Authorization") == "px-key"
                self.send_response(302)
                self.send_header("Location", "/target")
                self.end_headers()
                return
            if self.path == "/target":
                assert self.headers.get("Authorization") is None
                payload = {"videos": []}
            elif self.path.startswith("/pexels"):
                assert self.headers.get("Authorization") == "px-key"
                payload = {
                    "videos": [
                        {
                            "id": 1001,
                            "url": "https://www.pexels.com/video/1001/",
                            "duration": 12,
                            "user": {"id": 7, "name": "Ann Lee", "url": "https://www.pexels.com/@ann"},
                            "video_files": [
                                {"file_type": "video/mp4", "height": 1080, "link": "https://cdn.pexels.test/1001.mp4"},
                                {"file_type": "video/mp4", "height": 2160, "link": "https://cdn.pexels.test/4k.mp4"},
                            ],
                        }
                    ]
                }
            elif self.path.startswith("/pixabay"):
                payload = {
                    "hits": [
                        {
                            "id": 2002,
                            "pageURL": "https://pixabay.com/videos/2002/",
                            "duration": 15,
                            "tags": "ai, server, code",
                            "videos": {
                                "medium": {"height": 720, "url": "https://cdn.pixabay.test/2002.mp4"},
                            },
                        }
                    ]
                }
            else:
                self.send_response(404)
                self.end_headers()
                return
            body = json.dumps(payload).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_args):
            pass

    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    t = threading.Thread(target=srv.serve_forever, daemon=True)
    t.start()
    return srv


def test_empty_keys_return_no_candidates():
    cands, warns = stocks.search_stock_candidates("ai", "", "", 3, 1080, set())
    assert cands == [] and warns == []


def test_pexels_and_pixabay_parsing_and_https_download_guard(tmp_path: Path):
    srv = _start_mock_server()
    base = f"http://127.0.0.1:{srv.server_port}"
    try:
        assert stocks.search_pexels("ai", "px-key", 2, 1080, set(), base_url=f"{base}/redirect") == []
        px = stocks.search_pexels("ai", "px-key", 2, 1080, set(), base_url=f"{base}/pexels")
        assert len(px) == 1
        assert px[0]["id"] == "pexels_1001"
        assert px[0]["download_url"] == "https://cdn.pexels.test/1001.mp4"
        assert px[0]["author"] == "Ann Lee" and px[0]["license_terms"].startswith("Pexels License")

        pb = stocks.search_pixabay("ai", "pb-key", 3, 1080, set(), base_url=f"{base}/pixabay")
        assert len(pb) == 1
        assert pb[0]["id"] == "pixabay_2002"
        assert pb[0]["download_url"] == "https://cdn.pixabay.test/2002.mp4"
        assert pb[0]["author"] == "" and pb[0]["license_terms"].startswith("Pixabay Content License")

        # Exclude URL works
        assert stocks.search_pexels("ai", "px-key", 2, 1080, {"https://www.pexels.com/video/1001/"}, base_url=f"{base}/pexels") == []
    finally:
        srv.shutdown()
        srv.server_close()

    # Non-HTTPS download URL must be refused.
    assert not stocks.download_stock_video("http://insecure.example/vid.mp4", tmp_path / "v.mp4")


def test_search_errors_do_not_expose_keys_or_provider_messages(monkeypatch):
    def failed(url, headers=None):
        if headers:
            raise urllib.error.HTTPError(url, 429, f"private {headers}", {}, None)
        raise urllib.error.URLError(f"private {url}")

    monkeypatch.setattr(stocks, "_fetch_json", failed)
    candidates, warnings = stocks.search_stock_candidates("ocean", "key/1", "key/2", 3, 1080, set())
    assert candidates == []
    assert warnings == ["pexels: HTTP 429", "pixabay: URLError"]


@pytest.mark.parametrize(
    "body, length, status, ok",
    [
        (b"movie", None, 200, True),
        (b"movie", "5", 200, True),
        (b"movie", "6", 200, False),
        (b"movie", "invalid", 200, False),
        (b"movie", None, 206, False),
        (b"", None, 200, False),
        (b"too long", None, 200, False),
        (b"too long", "8", 200, False),
    ],
)
def test_only_publish_complete_downloads(monkeypatch, tmp_path, body, length, status, ok):
    url = "https://cdn.example/clip"
    response = io.BytesIO(body)
    response.status = status
    response.geturl = lambda: url
    response.headers = {"Content-Length": length}
    monkeypatch.setattr(stocks.urllib.request, "urlopen", lambda *a, **kw: response)
    monkeypatch.setattr(stocks, "MAX_STOCK_BYTES", 6)
    dest = tmp_path / "clip.mp4"
    dest.write_bytes(b"old")
    active = tmp_path / "clip.mp4.part"
    active.write_bytes(b"another job")
    assert stocks.download_stock_video(url, dest) is ok
    assert response.closed
    assert dest.read_bytes() == (body if ok else b"old")
    assert list(tmp_path.glob("*.part")) == [active]
    assert active.read_bytes() == b"another job"


def test_scout_never_exports_signed_download_url(monkeypatch, tmp_path, capsys):
    video = {
        "id": "px_42",
        "source": "pexels",
        "url": "https://www.pexels.com/video/42/",
        "download_url": "https://cdn.example/clip?signature=private",
    }
    monkeypatch.setattr(stocks, "search_stock_candidates", lambda *args: ([video], []))
    monkeypatch.setattr(stocks, "download_stock_video", lambda url, path: path.write_bytes(b"clip"))
    monkeypatch.setattr(adapter, "cut_video", lambda *args: [])
    req = adapter.AdapterRequest(
        job_id="top_x", stage="ingestion", schema_version="1.1", workdir=str(tmp_path),
        payload={"query": "ocean", "max_videos": 1},
    )
    result = adapter.process_request(req)
    assert result.data["videos"][0]["url"] == video["url"]
    assert "signature" not in result.model_dump_json() + capsys.readouterr().out
