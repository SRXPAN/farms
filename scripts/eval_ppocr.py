"""Reproducible evaluation harness for PP-OCR text-box detector (OSS #1).

Checks model SHA-256 against config/ppocr.json, loads manual DB verdicts if present,
and evaluates one Detector instance on a deterministic 100-shot synthetic corpus
(clean, bottom captions, corner HUD, street signs, centered white titles).
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import sqlite3
import statistics
import sys
import tempfile
import time
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
SCOUT_DIR = ROOT / "adapters" / "ingestion" / "footage_scout"
if str(SCOUT_DIR) not in sys.path:
    sys.path.insert(0, str(SCOUT_DIR))

import cv2 as cv
import numpy as np
import shots
import text_hints


def verify_model_sha256(root: Path) -> dict[str, Any]:
    spec = json.loads((root / "config" / "ppocr.json").read_text("utf8"))
    model = root / "tools" / "models" / "opencv" / spec["model"]
    if not model.is_file():
        return {"ok": False, "model": str(model), "error": "model file missing"}
    blob = model.read_bytes()
    actual = hashlib.sha256(blob).hexdigest()
    ok = actual == spec["sha256"] and len(blob) == spec["size_bytes"]
    return {
        "ok": ok,
        "model": spec["model"],
        "size_bytes": len(blob),
        "expected_sha256": spec["sha256"],
        "actual_sha256": actual,
    }


def _make_bg(rng: np.random.Generator, w: int, h: int, style: int) -> np.ndarray:
    """Create varied non-text backgrounds: dark, bright, gradient, noisy, geometric."""
    mode = style % 5
    if mode == 0:  # dark gradient
        ramp = np.linspace(18, 68, h, dtype=np.uint8)[:, None]
        bg = np.repeat(np.repeat(ramp, w, axis=1)[:, :, None], 3, axis=2)
        bg[:, :, 0] = np.clip(bg[:, :, 0] + int(rng.integers(0, 25)), 0, 255)
    elif mode == 1:  # bright studio / sky
        base = int(rng.integers(175, 225))
        bg = np.full((h, w, 3), (base, min(255, base + 8), max(0, base - 10)), dtype=np.uint8)
    elif mode == 2:  # textured mid-tone
        base = rng.integers(75, 145, size=3, dtype=np.uint8)
        bg = np.broadcast_to(base, (h, w, 3)).copy()
        noise = rng.integers(-18, 19, size=(h // 4, w // 4, 3), dtype=np.int16)
        noise = cv.resize(noise.astype(np.float32), (w, h), interpolation=cv.INTER_LINEAR)
        bg = np.clip(bg.astype(np.float32) + noise, 0, 255).astype(np.uint8)
    elif mode == 3:  # natural landscape bands
        bg = np.zeros((h, w, 3), dtype=np.uint8)
        horizon = h // 2 + int(rng.integers(-40, 40))
        bg[:horizon] = (int(rng.integers(160, 215)), int(rng.integers(130, 175)), int(rng.integers(70, 110)))
        bg[horizon:] = (int(rng.integers(40, 80)), int(rng.integers(85, 130)), int(rng.integers(35, 70)))
    else:  # abstract shapes (tests false positives on non-text edges)
        bg = np.full((h, w, 3), int(rng.integers(35, 95)), dtype=np.uint8)
        for _ in range(4):
            cx, cy = int(rng.integers(60, w - 60)), int(rng.integers(40, h - 40))
            rad = int(rng.integers(22, 65))
            color = tuple(int(c) for c in rng.integers(60, 210, size=3))
            cv.circle(bg, (cx, cy), rad, color, -1, cv.LINE_AA)
    return bg


def _draw_text(img: np.ndarray, text: str, org: tuple[int, int], scale: float, fg: tuple[int, int, int], thick: int) -> None:
    # Subtle outline on bright backgrounds keeps letters legible just like burned-in video overlays.
    if sum(fg) > 550 and float(img.mean()) > 150:
        cv.putText(img, text, org, cv.FONT_HERSHEY_SIMPLEX, scale, (35, 35, 35), thick + 2, cv.LINE_AA)
    cv.putText(img, text, org, cv.FONT_HERSHEY_SIMPLEX, scale, fg, thick, cv.LINE_AA)


def _write_shot_views(base: Path, frames: list[np.ndarray]) -> Path:
    thumb = base.with_suffix(".jpg")
    for path, frame in zip(shots.samples(thumb), frames, strict=True):
        cv.imwrite(str(path), frame, [cv.IMWRITE_JPEG_QUALITY, 90])
    return thumb


def build_synthetic_corpus(tmp: Path, seed: int = 2026) -> list[dict[str, Any]]:
    """Deterministic 100-shot corpus: 20 shots per category, 3 sample JPEGs per shot."""
    rng = np.random.default_rng(seed)
    w, h = 640, 360
    caption_lines = [
        "BREAKING NEWS UPDATE", "WAIT FOR THE END", "WATCH THIS MOMENT", "TODAY WE DISCOVER",
        "THE FINAL CHAPTER", "NO WAY THIS HAPPENED", "FIVE YEARS LATER", "HOW IT ALL BEGAN",
        "NEW RECORD SET TODAY", "FOLLOW FOR PART TWO",
    ]
    hud_lines = ["HP 98", "SCORE 1240", "00:42", "LVL 15", "LIVE REC", "FPS 60", "DAY 4", "AMMO 12"]
    sign_lines = ["STOP", "EXIT", "MAIN ST", "OPEN", "CAFE", "PARK", "BANK", "NO TURN"]
    title_lines = ["LOGIC FILMS", "CHAPTER ONE", "NEW ERA", "EPISODE 4", "THE FUTURE", "START NOW"]
    corpus: list[dict[str, Any]] = []

    for idx in range(20):
        # 1. Clean footage (no text)
        bg = _make_bg(rng, w, h, idx)
        frames = [np.roll(bg, shift=s * 4, axis=1) for s in range(3)]
        thumb = _write_shot_views(tmp / f"clean_{idx:02d}", frames)
        corpus.append({"id": f"clean_{idx:02d}", "category": "clean", "thumb_path": str(thumb)})

        # 2. Bottom captions (centered wide text across 3 views)
        bg = _make_bg(rng, w, h, idx + 1)
        line = caption_lines[idx % len(caption_lines)]
        fg = (255, 255, 255) if idx % 3 != 1 else (255, 232, 80)
        frames = []
        for s in range(3):
            fr = np.roll(bg, shift=s * 3, axis=1).copy()
            (tw, _), _ = cv.getTextSize(line, cv.FONT_HERSHEY_SIMPLEX, 0.95, 2)
            _draw_text(fr, line, (max(12, (w - tw) // 2), int(h * 0.86)), 0.95, fg, 2)
            frames.append(fr)
        thumb = _write_shot_views(tmp / f"captions_{idx:02d}", frames)
        corpus.append({"id": f"captions_{idx:02d}", "category": "captions", "thumb_path": str(thumb)})

        # 3. Corner HUD (persistent across all 3 views)
        bg = _make_bg(rng, w, h, idx + 2)
        tag = hud_lines[idx % len(hud_lines)]
        corner = idx % 4
        coords = [(18, 42), (w - 165, 42), (18, h - 22), (w - 165, h - 22)][corner]
        frames = []
        for s in range(3):
            fr = np.roll(bg, shift=s * 3, axis=1).copy()
            cv.rectangle(fr, (coords[0] - 6, coords[1] - 26), (coords[0] + 150, coords[1] + 8), (20, 20, 24), -1)
            _draw_text(fr, tag, coords, 0.72, (245, 245, 245), 2)
            frames.append(fr)
        thumb = _write_shot_views(tmp / f"hud_{idx:02d}", frames)
        corpus.append({"id": f"hud_{idx:02d}", "category": "hud", "thumb_path": str(thumb)})

        # 4. Street signs (off-center text in middle frame only)
        bg = _make_bg(rng, w, h, idx + 3)
        sign = sign_lines[idx % len(sign_lines)]
        frames = [np.roll(bg, shift=s * 3, axis=1).copy() for s in range(3)]
        sx = 120 if idx % 2 == 0 else w - 230
        sy = int(h * 0.48)
        cv.rectangle(frames[1], (sx - 10, sy - 32), (sx + 125, sy + 14), (210, 220, 225), -1)
        cv.rectangle(frames[1], (sx - 10, sy - 32), (sx + 125, sy + 14), (40, 50, 60), 2)
        _draw_text(frames[1], sign, (sx, sy), 0.8, (20, 25, 35), 2)
        thumb = _write_shot_views(tmp / f"signs_{idx:02d}", frames)
        corpus.append({"id": f"signs_{idx:02d}", "category": "signs", "thumb_path": str(thumb)})

        # 5. Centered white titles (large text across varied backgrounds)
        bg = _make_bg(rng, w, h, idx + 4)
        title = title_lines[idx % len(title_lines)]
        frames = []
        for s in range(3):
            fr = np.roll(bg, shift=s * 2, axis=1).copy()
            (tw, th), _ = cv.getTextSize(title, cv.FONT_HERSHEY_SIMPLEX, 1.55, 4)
            _draw_text(fr, title, (max(10, (w - tw) // 2), (h + th) // 2), 1.55, (250, 250, 250), 4)
            frames.append(fr)
        thumb = _write_shot_views(tmp / f"titles_{idx:02d}", frames)
        corpus.append({"id": f"titles_{idx:02d}", "category": "titles", "thumb_path": str(thumb)})

    return corpus


def load_real_manual_shots(root: Path) -> list[dict[str, Any]]:
    db_path = root / "data" / "factory.db"
    if not db_path.is_file():
        return []
    conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    try:
        rows = conn.execute(
            "SELECT id, thumb_path, is_clean FROM topic_shots WHERE manual = 1 AND thumb_path != ''"
        ).fetchall()
    except sqlite3.Error:
        return []
    finally:
        conn.close()
    out: list[dict[str, Any]] = []
    for sid, thumb, is_clean in rows:
        p = Path(thumb) if Path(thumb).is_absolute() else root / thumb
        if p.is_file():
            out.append({"id": sid, "thumb_path": str(p), "is_clean": bool(is_clean)})
    return out


def percentile(values: list[float], pct: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    k = max(0, min(len(ordered) - 1, math.ceil(pct / 100.0 * len(ordered)) - 1))
    return ordered[k]


def evaluate(root: Path, detector: text_hints.Detector, items: list[dict[str, Any]]) -> dict[str, Any]:
    latencies_ms: list[float] = []
    by_cat: dict[str, dict[str, int]] = {}
    for item in items:
        cat = item.get("category") or ("clean" if item.get("is_clean") else "bad")
        t0 = time.perf_counter()
        hint = detector.inspect(Path(item["thumb_path"]))
        latencies_ms.append((time.perf_counter() - t0) * 1000.0)
        label = hint["label"]
        bucket = by_cat.setdefault(cat, {"clear": 0, "text": 0, "hud": 0, "captions": 0})
        bucket[label] = bucket.get(label, 0) + 1

    total = len(items)
    clean_b = by_cat.get("clean", {})
    clean_total = sum(clean_b.values())
    false_rej = clean_total - clean_b.get("clear", 0)

    cap_b = by_cat.get("captions", {})
    cap_total = sum(cap_b.values())
    missed_cap_clear = cap_b.get("clear", 0)
    missed_cap_label = cap_total - cap_b.get("captions", 0)

    hud_b = by_cat.get("hud", {})
    hud_total = sum(hud_b.values())
    hud_detected = hud_total - hud_b.get("clear", 0)

    title_b = by_cat.get("titles", {})
    title_total = sum(title_b.values())
    title_detected = title_total - title_b.get("clear", 0)

    persistent_flagged = sum(b.get("captions", 0) + b.get("hud", 0) for b in by_cat.values())
    any_flagged = sum(sum(b.values()) - b.get("clear", 0) for b in by_cat.values())
    baseline_sheets = math.ceil(total / 16) if total else 0
    sheets_after_persistent = math.ceil((total - persistent_flagged) / 16) if total else 0
    sheets_after_any = math.ceil((total - any_flagged) / 16) if total else 0

    return {
        "total_shots": total,
        "by_category": by_cat,
        "false_rejections_clean": false_rej,
        "false_rejection_rate": round(false_rej / clean_total, 4) if clean_total else 0.0,
        "missed_captions_as_clear": missed_cap_clear,
        "missed_captions_wrong_label": missed_cap_label,
        "caption_recall_non_clear": round((cap_total - missed_cap_clear) / cap_total, 4) if cap_total else 0.0,
        "caption_exact_recall": round(cap_b.get("captions", 0) / cap_total, 4) if cap_total else 0.0,
        "hud_recall_non_clear": round(hud_detected / hud_total, 4) if hud_total else 0.0,
        "hud_exact_recall": round(hud_b.get("hud", 0) / hud_total, 4) if hud_total else 0.0,
        "title_recall_non_clear": round(title_detected / title_total, 4) if title_total else 0.0,
        "baseline_vision_sheets": baseline_sheets,
        "sheets_saved_persistent": baseline_sheets - sheets_after_persistent,
        "sheets_saved_any_text": baseline_sheets - sheets_after_any,
        "persistent_flagged": persistent_flagged,
        "any_text_flagged": any_flagged,
        "latency_median_ms": round(statistics.median(latencies_ms), 2) if latencies_ms else 0.0,
        "latency_p95_ms": round(percentile(latencies_ms, 95), 2) if latencies_ms else 0.0,
        "total_seconds": round(sum(latencies_ms) / 1000.0, 2),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Evaluate PP-OCR detector on manual DB verdicts and synthetic corpus.")
    parser.add_argument("--root", type=Path, default=ROOT, help="Project root directory.")
    parser.add_argument("--json", action="store_true", help="Emit JSON report.")
    args = parser.parse_args()

    root = args.root.resolve()
    sha = verify_model_sha256(root)
    if not sha["ok"]:
        print(json.dumps({"model_check": sha}, indent=2))
        return 1

    detector = text_hints.Detector(root)
    real_items = load_real_manual_shots(root)
    real_report = evaluate(root, detector, real_items) if real_items else None

    with tempfile.TemporaryDirectory(prefix="eval_ppocr_") as tmp:
        corpus = build_synthetic_corpus(Path(tmp))
        synth_report = evaluate(root, detector, corpus)

    result = {
        "model_check": sha,
        "real_manual_verdicts": len(real_items),
        "real_eval": real_report,
        "synthetic_eval": synth_report,
        "source": "real+synthetic" if real_items else "synthetic_fallback",
    }

    if args.json:
        print(json.dumps(result, indent=2))
        return 0

    print(f"PP-OCR model SHA-256: PASS ({sha['model']}, {sha['size_bytes']} bytes)")
    print(f"Real DB manual verdicts: {len(real_items)}" + (" (falling back to 100-shot synthetic corpus)" if not real_items else ""))
    s = synth_report
    print(f"Synthetic corpus ({s['total_shots']} shots, 3 views/shot, 1 Detector instance):")
    for cat, counts in s["by_category"].items():
        print(f"  {cat:<9} clear={counts.get('clear',0):2d} text={counts.get('text',0):2d} hud={counts.get('hud',0):2d} captions={counts.get('captions',0):2d}")
    print(f"False rejections (clean): {s['false_rejections_clean']}/{sum(s['by_category']['clean'].values())} ({s['false_rejection_rate']*100:.1f}%)")
    print(f"Missed captions (clear):  {s['missed_captions_as_clear']}/20 (non-clear recall {s['caption_recall_non_clear']*100:.1f}%, exact label {s['caption_exact_recall']*100:.1f}%)")
    print(f"HUD recall:               non-clear {s['hud_recall_non_clear']*100:.1f}%, exact label {s['hud_exact_recall']*100:.1f}%")
    print(f"Centered title recall:    {s['title_recall_non_clear']*100:.1f}%")
    print(f"Vision sheets baseline:   {s['baseline_vision_sheets']} (16 shots/sheet)")
    print(f"Sheets saved (persistent): {s['sheets_saved_persistent']} ({s['persistent_flagged']} captions/hud shots)")
    print(f"Sheets saved (any text):  {s['sheets_saved_any_text']} ({s['any_text_flagged']} flagged shots)")
    print(f"Detector latency/shot:    median {s['latency_median_ms']} ms | p95 {s['latency_p95_ms']} ms (total {s['total_seconds']} s)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
