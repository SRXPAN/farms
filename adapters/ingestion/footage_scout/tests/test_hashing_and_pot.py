from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

from PIL import Image, ImageDraw

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import hashing
import main as adapter
import scout
import shots


def _write_pattern_image(path: Path, variant: int = 0) -> None:
    """Create a deterministic high-contrast image; variant=0/1 are visually identical, variant=2 differs."""
    img = Image.new("RGB", (64, 64), (20, 40, 80))
    draw = ImageDraw.Draw(img)
    if variant in (0, 1):
        for i in range(0, 64, 8):
            color = (240, 220, 40) if (i // 8) % 2 == 0 else (30, 180, 220)
            draw.rectangle([i, 0, i + 7, 63], fill=color)
        if variant == 1:
            draw.point((1, 1), fill=(255, 255, 255))
    else:
        for i in range(0, 64, 8):
            color = (255, 50, 120) if (i // 8) % 2 == 0 else (10, 20, 30)
            draw.rectangle([0, i, 63, i + 7], fill=color)
    img.save(path, format="JPEG")


def _write_black_image(path: Path, luma: int = 4) -> None:
    Image.new("RGB", (64, 64), (luma, luma, luma)).save(path, format="JPEG")


def test_plan_shots_drops_sub_1_5s_scenes_and_falls_back() -> None:
    # Sub-1.5s scenes are dropped, longer scenes remain.
    plan = shots.plan_shots(
        [(0.0, 1.2), (1.2, 1.49), (2.0, 10.0)],
        duration=12.0,
        skip_head=0.0,
        skip_tail=0.0,
        shot_min=2.0,
        shot_max=5.0,
        cap=0,
    )
    assert plan and all(s >= 2.0 for s, _ in plan)

    # When every scene is < 1.5s, fall back cleanly to [(0.0, duration)].
    fallback = shots.plan_shots(
        [(0.0, 1.0), (1.0, 2.2), (2.2, 3.5)],
        duration=6.0,
        skip_head=0.0,
        skip_tail=0.0,
        shot_min=2.0,
        shot_max=5.0,
        cap=0,
    )
    assert fallback == [(0.15, 5.0)]


def test_hashing_helpers_hamming_and_black_transition(tmp_path: Path) -> None:
    img_a = tmp_path / "a.jpg"
    img_b = tmp_path / "b.jpg"
    img_c = tmp_path / "c.jpg"
    black = tmp_path / "black.jpg"
    _write_pattern_image(img_a, variant=0)
    _write_pattern_image(img_b, variant=1)
    _write_pattern_image(img_c, variant=2)
    _write_black_image(black, luma=5)

    da, pa = hashing.compute_hashes(img_a)
    db, pb = hashing.compute_hashes(img_b)
    dc, pc = hashing.compute_hashes(img_c)
    assert len(da) == 16 and len(pa) == 16 and da == da.lower() and pa == pa.lower()
    assert hashing.hamming_hex(da, db) <= 6
    assert hashing.hamming_hex(da, dc) > 6
    assert hashing.hamming_hex("", da) == 64
    assert hashing.hamming_hex("zzzz", da) == 64

    existing = [{"dhash": da, "phash": pa}]
    assert hashing.is_duplicate_hash(db, pb, existing, max_dist=6) is True
    assert hashing.is_duplicate_hash(dc, pc, existing, max_dist=6) is False

    # Any black sample (first, middle, or last) triggers black transition.
    assert hashing.is_black_transition((img_a, img_a, img_a)) is False
    assert hashing.is_black_transition((black, img_a, img_a)) is True
    assert hashing.is_black_transition((img_a, black, img_a)) is True
    assert hashing.is_black_transition((img_a, img_a, black)) is True


def test_cut_video_skips_black_and_duplicates_and_cleans_artifacts(monkeypatch, tmp_path: Path) -> None:
    shots_dir = tmp_path / "shots"
    thumbs_dir = shots_dir / "thumbs"
    shots_dir.mkdir(parents=True)
    thumbs_dir.mkdir(parents=True)
    raw = tmp_path / "raw.mp4"
    raw.write_bytes(b"raw")

    monkeypatch.setattr(shots, "probe_duration", lambda _p: 20.0)
    monkeypatch.setattr(shots, "detect_scenes", lambda _p: [(0.0, 20.0)])
    monkeypatch.setattr(
        shots,
        "plan_shots",
        lambda *a, **k: [(0.0, 3.0), (3.0, 3.0), (6.0, 3.0), (9.0, 3.0)],
    )

    def fake_cut_shot(_src: Path, start: float, _length: float, out_mp4: Path, thumb: Path) -> bool:
        out_mp4.write_bytes(b"mp4")
        first, mid, last = shots.samples(thumb)
        if start == 0.0:
            # Black first frame -> should be dropped as black transition
            _write_black_image(first, luma=3)
            _write_pattern_image(mid, variant=0)
            _write_pattern_image(last, variant=0)
        elif start == 3.0:
            # Clean unique shot #1 (variant=0)
            for p in (first, mid, last):
                _write_pattern_image(p, variant=0)
        elif start == 6.0:
            # Visually duplicate of start=3.0 (variant=1) -> should be rejected & cleaned
            for p in (first, mid, last):
                _write_pattern_image(p, variant=1)
        else:
            # Distinct shot #2 (variant=2), but will match existing_hashes if pre-seeded
            for p in (first, mid, last):
                _write_pattern_image(p, variant=2)
        return True

    monkeypatch.setattr(shots, "cut_shot", fake_cut_shot)

    # Pre-compute hash for variant=2 and pass as existing_hashes to test cross-run dedup too.
    ref_img = tmp_path / "ref_v2.jpg"
    _write_pattern_image(ref_img, variant=2)
    ref_d, ref_p = hashing.compute_hashes(ref_img)

    req = adapter.AdapterRequest(
        job_id="top_1",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={"query": "test", "existing_hashes": [{"dhash": ref_d, "phash": ref_p}]},
    )
    seen_hashes = list(req.payload["existing_hashes"])
    stats = {"duplicates_skipped": 0}
    video = {"id": "vid1", "title": "Vid", "duration": 20.0, "url": "https://youtu.be/vid1"}

    kept = adapter.cut_video(req, video, raw, shots_dir, thumbs_dir, 1, seen_hashes=seen_hashes, stats=stats)
    assert len(kept) == 1
    assert kept[0]["n"] == 1
    assert len(kept[0]["dhash"]) == 16 and len(kept[0]["phash"]) == 16
    assert stats["duplicates_skipped"] == 2

    # Only vid1_001 artifacts should remain; 000 (black), 002 (intra-dup), 003 (existing-dup) cleaned.
    assert (shots_dir / "vid1_001.mp4").is_file()
    for idx in (0, 2, 3):
        assert not (shots_dir / f"vid1_{idx:03d}.mp4").exists()
        for p in shots.samples(thumbs_dir / f"vid1_{idx:03d}.jpg"):
            assert not p.exists()


def test_process_request_reports_duplicates_skipped(monkeypatch, tmp_path: Path) -> None:
    video = {"id": "v1", "title": "V1", "duration": 30.0, "url": "https://youtu.be/v1"}
    monkeypatch.setattr(scout, "search_candidates", lambda *a, **k: ([video], ""))
    def fake_download(url, dest, max_height, **k):
        dest.write_bytes(b"raw")
        return subprocess.CompletedProcess([url], 0)

    monkeypatch.setattr(scout, "download_video_only", fake_download)

    def fake_cut_video(req, v, raw, shots_dir, thumbs_dir, next_n, seen_hashes=None, stats=None):
        mp4 = shots_dir / "v1_000.mp4"
        thumb = thumbs_dir / "v1_000.jpg"
        mp4.write_bytes(b"mp4")
        for p in shots.samples(thumb):
            _write_pattern_image(p, variant=0)
        if stats is not None:
            stats["duplicates_skipped"] += 3
        return [{
            "n": next_n,
            "file_path": str(mp4),
            "thumb_path": str(thumb),
            "duration_ms": 3000,
            "source_url": v["url"],
            "source_title": v["title"],
            "dhash": "0" * 16,
            "phash": "0" * 16,
        }]

    monkeypatch.setattr(adapter, "cut_video", fake_cut_video)
    monkeypatch.setattr(shots, "build_sheet", lambda *a, **k: True)
    req = adapter.AdapterRequest(
        job_id="top_1",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={"query": "GTA 6", "shots_dir": str(tmp_path / "shots")},
    )
    res = adapter.process_request(req)
    assert res.ok is True and res.data is not None
    assert res.data["duplicates_skipped"] == 3


def test_pot_provider_url_injection_and_fallback(monkeypatch, tmp_path: Path) -> None:
    calls: list[list[str]] = []

    def fake_subproc(cmd, **kw):
        calls.append(cmd)
        if "--extractor-args" in cmd:
            return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="bgutil connection refused")
        line = json.dumps({"id": "x1", "title": "Ok", "duration": 60, "url": "https://youtu.be/x1"})
        return subprocess.CompletedProcess(cmd, 0, stdout=line, stderr="")

    monkeypatch.setattr(scout.subprocess, "run", fake_subproc)
    pot = scout.resolve_pot_url({"pot_provider_url": "http://127.0.0.1:4416"})
    assert pot == "http://127.0.0.1:4416"
    found, err = scout.search_candidates("GTA", ["trailer"], 1, 20, 900, set(), pot_url=pot)
    assert err == "" and len(found) == 1
    assert len(calls) == 2
    assert "--extractor-args" in calls[0]
    assert "youtubepot-bgutilhttp:base_url=http://127.0.0.1:4416" in calls[0]
    assert "--extractor-args" not in calls[1]

    # Env fallback when payload has no pot_provider_url
    monkeypatch.setenv("YTDLP_POT_PROVIDER_URL", "http://localhost:4416")
    assert scout.resolve_pot_url({}) == "http://localhost:4416"


def test_failed_vision_sheets_report_a_valid_error_code(monkeypatch, tmp_path: Path) -> None:
    """An unknown code would raise ValidationError and replace the real reason."""
    video = {"id": "v1", "title": "V1", "duration": 30.0, "url": "https://youtu.be/v1"}
    monkeypatch.setattr(scout, "search_candidates", lambda *a, **k: ([video], ""))

    def fake_download(url, dest, max_height, **k):
        dest.write_bytes(b"raw")
        return subprocess.CompletedProcess([url], 0)

    def fake_cut_video(req, v, raw, shots_dir, thumbs_dir, next_n, seen_hashes=None, stats=None):
        return [{"n": next_n, "file_path": str(shots_dir / "a.mp4"), "thumb_path": str(thumbs_dir / "a.jpg"),
                 "duration_ms": 3000, "source_url": v["url"], "source_title": v["title"], "dhash": "", "phash": ""}]

    monkeypatch.setattr(scout, "download_video_only", fake_download)
    monkeypatch.setattr(adapter, "cut_video", fake_cut_video)
    monkeypatch.setattr(shots, "build_sheet", lambda *a, **k: False)
    res = adapter.process_request(adapter.AdapterRequest(
        job_id="top_1", stage="ingestion", schema_version="1.1", workdir=str(tmp_path / "work"),
        payload={"query": "GTA 6", "shots_dir": str(tmp_path / "shots")}))
    assert not res.ok and res.error_code == "TRANSIENT_ERROR" and "Vision" in (res.error_reason or "")
