import json
import sys
import time
from pathlib import Path
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import growth


def test_flat_channel():
    def run(args):
        assert "--flat-playlist" in args and "--yes-playlist" in args
        entries = [
            {"id": "abcdefghijk", "timestamp": time.time() - 3},
            {"id": "ABCDEFGHIJK", "timestamp": 1},
            {"id": "01234567890", "timestamp": time.time(), "live_status": "is_live"},
        ]
        return SimpleNamespace(returncode=0, stdout=json.dumps({"entries": entries}))

    result = growth.extract("channel", "https://www.youtube.com/@test/videos", run)
    assert result == {"videos": ["https://www.youtube.com/watch?v=abcdefghijk"]}


def test_metrics():
    def run(args):
        assert "--dump-json" in args and "--skip-download" in args and "--no-playlist" in args
        return SimpleNamespace(returncode=0, stdout='{"view_count":0,"comment_count":12,"url":"secret"}')

    assert growth.extract("metrics", "https://youtu.be/01234567890", run) == {
        "view_count": 0,
        "comment_count": 12,
        "like_count": None,
    }
