from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter
import scout
import shots

PROJECT_ROOT = Path(__file__).resolve().parents[4]


def _ffmpeg_on_path(monkeypatch) -> bool:
    bundled = PROJECT_ROOT / "tools" / "ffmpeg"
    if (bundled / "ffmpeg.exe").is_file():
        monkeypatch.setenv("PATH", str(bundled) + os.pathsep + os.environ.get("PATH", ""))
    return bool(shutil.which("ffmpeg") and shutil.which("ffprobe"))


def test_plan_shots_skips_intro_outro_trims_edges_and_caps() -> None:
    plan = shots.plan_shots(
        [(0, 20), (20, 33), (33, 60)], 60, skip_head=12, skip_tail=12, shot_min=2, shot_max=5, cap=0
    )
    assert all(12 <= s and s + d <= 48 for s, d in plan), plan  # intro/outro dropped
    assert all(2 <= d <= 5 for _, d in plan)
    assert plan[0][0] == 12.0  # scene 0..20 clipped to the head boundary
    assert any(abs(s - 20.15) < 1e-6 for s, _ in plan)  # edge trim avoids transition frames
    capped = shots.plan_shots([], 600, 12, 12, 2, 5, cap=10)
    assert len(capped) == 10 and capped[0][0] < capped[-1][0]  # evenly sampled across the video


def test_plan_shots_short_clip_keeps_middle() -> None:
    assert shots.plan_shots([], 8, skip_head=12, skip_tail=12, shot_min=2, shot_max=5, cap=0) == [
        (0.15, 5.0),
        (5.15, 2.7),
    ]


def test_search_filters_live_duration_dupes_and_excluded(monkeypatch) -> None:
    lines = [
        {"id": "a1", "title": "Trailer", "duration": 150, "url": "https://www.youtube.com/watch?v=a1"},
        {"id": "a1", "title": "dupe", "duration": 150},
        {"id": "live", "duration": 500, "live_status": "is_live"},
        {"id": "long", "duration": 5000},
        {"id": "nodur"},
        {"id": "old", "duration": 100, "url": "https://www.youtube.com/watch?v=old"},
    ]
    calls: list[list[str]] = []

    def fake(args, timeout=None):
        calls.append(args)
        return subprocess.CompletedProcess(args, 0, stdout="\n".join(json.dumps(x) for x in lines), stderr="")

    monkeypatch.setattr(scout, "run_ytdlp", fake)
    found, err = scout.search_candidates(
        "GTA 6", ["official trailer", "gameplay no commentary"], 3, 20, 900, {"https://www.youtube.com/watch?v=old"}
    )
    assert err == "" and [v["id"] for v in found] == ["a1"]
    assert calls[0][-1] == "ytsearch3:GTA 6 official trailer" and "--flat-playlist" in calls[0]


def test_safe_slug_is_ascii_only() -> None:
    assert scout.safe_slug("Ab-C_d!ЖЖ") == "ab-c_d"
    assert scout.safe_slug("ЖЖЖ") == "v"


def test_download_is_video_only(monkeypatch, tmp_path: Path) -> None:
    seen: list[list[str]] = []
    monkeypatch.setattr(
        scout, "run_ytdlp", lambda args, timeout=None: seen.append(args) or subprocess.CompletedProcess(args, 0)
    )
    scout.download_video_only("https://x", tmp_path / "raw.mp4", 1080)
    fmt = seen[0][seen[0].index("-f") + 1]
    assert fmt.startswith("bv*") and "+ba" not in fmt and "ba" not in fmt.split("/")[-1]


@pytest.fixture()
def synthetic_trailer(monkeypatch, tmp_path: Path) -> Path:
    if not _ffmpeg_on_path(monkeypatch):
        pytest.skip("ffmpeg недоступний")
    out = tmp_path / "trailer.mp4"
    colors = ["red", "blue", "green", "white", "yellow", "purple"]
    boxes = [
        "drawbox=x=80:y=80:w=320:h=520:color=white:t=fill",
        "drawbox=x=500:y=60:w=600:h=220:color=yellow:t=fill,drawbox=x=100:y=420:w=400:h=220:color=black:t=fill",
        "drawbox=x=100:y=100:w=220:h=220:color=black:t=fill,drawbox=x=520:y=250:w=240:h=240:color=white:t=fill,drawbox=x=920:y=420:w=260:h=240:color=red:t=fill",
        "drawbox=x=40:y=40:w=180:h=640:color=navy:t=fill,drawbox=x=900:y=100:w=300:h=480:color=crimson:t=fill",
        "drawbox=x=440:y=40:w=400:h=640:color=purple:t=fill,drawbox=x=40:y=260:w=1200:h=180:color=teal:t=fill",
        "drawbox=x=640:y=360:w=560:h=320:color=lime:t=fill",
    ]
    inputs: list[str] = []
    for c in colors:
        inputs += ["-f", "lavfi", "-i", f"color=c={c}:s=1280x720:r=30:d=7"]
    inputs += ["-f", "lavfi", "-i", "sine=frequency=500:duration=42"]
    shaped = ";".join(f"[{i}:v]{boxes[i]}[v{i}]" for i in range(len(colors)))
    vf = shaped + ";" + "".join(f"[v{i}]" for i in range(len(colors))) + f"concat=n={len(colors)}:v=1:a=0[v]"
    proc = subprocess.run(
        [
            "ffmpeg",
            "-y",
            "-hide_banner",
            "-loglevel",
            "error",
            *inputs,
            "-filter_complex",
            vf,
            "-map",
            "[v]",
            "-map",
            f"{len(colors)}:a",
            "-c:v",
            "libx264",
            "-preset",
            "ultrafast",
            "-pix_fmt",
            "yuv420p",
            "-c:a",
            "aac",
            "-shortest",
            str(out),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    return out


def test_end_to_end_scout_on_synthetic_trailer(monkeypatch, tmp_path: Path, synthetic_trailer: Path) -> None:
    video = {"id": "GtA6_Trailer", "title": "GTA 6 Trailer", "duration": 42.0, "url": "https://youtu.be/gta6"}
    monkeypatch.setattr(scout, "search_candidates", lambda *a, **k: ([video], ""))

    def fake_download(url, dest, max_height):
        shutil.copyfile(synthetic_trailer, dest)
        return subprocess.CompletedProcess([url], 0, stdout="", stderr="")

    monkeypatch.setattr(scout, "download_video_only", fake_download)
    shots_dir = tmp_path / "topics" / "top_x" / "shots"
    req = adapter.AdapterRequest(
        job_id="top_x",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={
            "query": "GTA 6",
            "shots_dir": str(shots_dir),
            "project_root": str(PROJECT_ROOT),
            "head_skip_sec": 7,
            "tail_skip_sec": 7,
            "start_n": 5,
        },
    )
    res = adapter.process_request(req)
    assert res.ok is True, res.error_reason
    got = res.data["shots"]
    assert len(got) >= 4 and got[0]["n"] == 5 and [s["n"] for s in got] == list(range(5, 5 + len(got)))
    for s in got:
        assert 2000 <= s["duration_ms"] <= 5000 and Path(s["thumb_path"]).is_file()
        assert Path(s["file_path"]).name.isascii() and Path(s["file_path"]).name.startswith("gta6_trailer_")
        probe = subprocess.run(
            ["ffprobe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", s["file_path"]],
            capture_output=True,
            text=True,
            check=False,
        )
        assert probe.stdout.split() == ["video"], "shots must carry no audio stream (-an)"
    paths = res.data["sheets"][0]["paths"]
    assert len(set(paths)) == 3 and all(Path(p).is_file() for p in paths)
    assert all(all(p.is_file() for p in shots.samples(Path(s["thumb_path"]))) for s in got)
    assert res.data["sheets"][0]["first_n"] == 5
    assert not any((tmp_path / "work" / "raw").iterdir()), "raw downloads are deleted after cutting"


def test_videos_without_usable_shots_are_reported(monkeypatch, tmp_path: Path) -> None:
    video = {"id": "short1", "title": "Teaser", "duration": 22.0, "url": "https://youtu.be/short1"}
    monkeypatch.setattr(scout, "search_candidates", lambda *a, **k: ([video], ""))

    def fake_download(url, dest, max_height):
        dest.write_bytes(b"raw")
        return subprocess.CompletedProcess([url], 0, stdout="", stderr="")

    monkeypatch.setattr(scout, "download_video_only", fake_download)
    monkeypatch.setattr(adapter, "cut_video", lambda *a, **k: [])
    req = adapter.AdapterRequest(
        job_id="top_x",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={"query": "GTA 6", "shots_dir": str(tmp_path / "shots"), "project_root": str(PROJECT_ROOT)},
    )
    res = adapter.process_request(req)
    assert not res.ok and res.error_code == "INVALID_MEDIA"
    assert [v["url"] for v in res.data["videos"]] == ["https://youtu.be/short1"]
