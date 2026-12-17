import json
import subprocess
import sys
import time
from pathlib import Path
from types import SimpleNamespace

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import growth
import main as adapter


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


def test_missing_view_count_stays_none_never_zero():
    def run(args):
        return SimpleNamespace(returncode=0, stdout='{"like_count": 7}')

    got = growth.extract("metrics", "https://youtu.be/01234567890", run)
    assert got == {"view_count": None, "like_count": 7, "comment_count": None}
    assert got["view_count"] is None


@pytest.mark.parametrize(
    ("returncode", "stdout"),
    [
        (1, "{}"),
        (0, "not-json"),
        (0, "null"),
        (0, '{"view_count": "123"}'),
        (0, '{"view_count": "N/A"}'),
        (0, '{"view_count": 12.5}'),
        (0, '{"view_count": true}'),
        (0, '{"view_count": -1}'),
        (0, '{"like_count": "bad"}'),
    ],
)
def test_non_numeric_or_bad_returncode_raises_value_error(returncode: int, stdout: str):
    def run(args):
        return SimpleNamespace(returncode=returncode, stdout=stdout)

    with pytest.raises(ValueError):
        growth.extract("metrics", "https://youtu.be/01234567890", run)


def test_channel_bad_returncode_raises_value_error():
    def run(args):
        return SimpleNamespace(returncode=2, stdout="")

    with pytest.raises(ValueError):
        growth.extract("channel", "https://www.youtube.com/@test/videos", run)


def test_channel_14_day_filter_and_tiktok():
    now = time.time()
    tiktok_recent_id = str((int(now - 3600) << 32) | 12345)
    tiktok_old_id = str((int(now - 15 * 86400) << 32) | 99999)

    def run_yt(args):
        entries = [
            {"id": "recent13day", "timestamp": now - 13 * 86400},
            {"id": "recent13day", "timestamp": now - 13 * 86400},  # duplicate
            {"id": "expired15dy", "timestamp": now - 15 * 86400},
            {"id": "future00001", "timestamp": now + 3600},
            {"id": "upcoming001", "timestamp": now - 60, "live_status": "is_upcoming"},
            {"id": "bad_id", "timestamp": now - 60},
        ]
        return SimpleNamespace(returncode=0, stdout=json.dumps({"entries": entries}))

    assert growth.extract("channel", "https://www.youtube.com/@test/videos", run_yt) == {
        "videos": ["https://www.youtube.com/watch?v=recent13day"]
    }

    def run_tt(args):
        entries = [
            {"id": tiktok_recent_id},
            {"id": tiktok_old_id},
        ]
        return SimpleNamespace(returncode=0, stdout=json.dumps({"entries": entries}))

    assert growth.extract("channel", "https://www.tiktok.com/@creator", run_tt) == {
        "videos": [f"https://www.tiktok.com/@creator/video/{tiktok_recent_id}"]
    }


def test_proxy_arg_passed_through_to_run(monkeypatch, tmp_path: Path):
    proxy = "http://user:pass@127.0.0.1:8123"
    seen: list[tuple[list[str], str | None]] = []

    def fake_run(cmd, **kwargs):
        seen.append((cmd, kwargs.get("input")))
        return subprocess.CompletedProcess(cmd, 0, stdout='{"view_count": 42}', stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    req = adapter.AdapterRequest(
        job_id="m_proxy",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path),
        payload={"mode": "metrics", "url": "https://youtu.be/01234567890", "proxy": proxy},
    )
    res = adapter.process_request(req)
    assert res.ok is True
    assert res.data == {"view_count": 42, "like_count": None, "comment_count": None}
    assert len(seen) == 1
    cmd, stdin_text = seen[0]
    assert "--config-locations" in cmd and proxy not in " ".join(cmd)
    assert stdin_text is not None and f"--proxy {proxy}" in stdin_text
