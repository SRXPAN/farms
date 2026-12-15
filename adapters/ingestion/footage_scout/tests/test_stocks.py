"""Offline unit tests for optional Pexels & Pixabay B-roll stock search."""

from __future__ import annotations

import http.server
import json
import sys
import threading
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import stocks


def _start_mock_server():
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path.startswith("/pexels"):
                assert self.headers.get("Authorization") == "px-key"
                payload = {
                    "videos": [
                        {
                            "id": 1001,
                            "url": "https://www.pexels.com/video/1001/",
                            "duration": 12,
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
        px = stocks.search_pexels("ai", "px-key", 2, 1080, set(), base_url=f"{base}/pexels")
        assert len(px) == 1
        assert px[0]["id"] == "pexels_1001"
        assert px[0]["download_url"] == "https://cdn.pexels.test/1001.mp4"

        pb = stocks.search_pixabay("ai", "pb-key", 3, 1080, set(), base_url=f"{base}/pixabay")
        assert len(pb) == 1
        assert pb[0]["id"] == "pixabay_2002"
        assert pb[0]["download_url"] == "https://cdn.pixabay.test/2002.mp4"

        # Exclude URL works
        assert stocks.search_pexels("ai", "px-key", 2, 1080, {"https://www.pexels.com/video/1001/"}, base_url=f"{base}/pexels") == []
    finally:
        srv.shutdown()

    # Non-HTTPS download URL must be refused.
    assert not stocks.download_stock_video("http://insecure.example/vid.mp4", tmp_path / "v.mp4")
