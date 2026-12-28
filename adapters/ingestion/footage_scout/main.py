"""footage_scout adapter: topic query -> clean silent 2–5 s shots + numbered contact sheets.

stdin: AdapterRequest JSON. stdout: JSONL PipelineEvents + final AdapterResult.
"""

from __future__ import annotations

import inspect
import sys
from pathlib import Path
from typing import Any
from uuid import uuid4

from pydantic import ValidationError

import archives
import hashing
import scout
import shots
import stocks
import text_hints
from protocol import AdapterRequest, AdapterResult, emit, emit_step, force_utf8_stdio

DEFAULT_MODIFIERS = ["footage", "b-roll 4k", "documentary"]  # the core knows which topics are about games
LIBRARIES = {"pexels", "pixabay", "commons"}  # short clips without an intro and an outro


def _cfg(p: dict[str, Any], key: str, default: float) -> float:
    try:
        return float(p.get(key, default))
    except (TypeError, ValueError):
        return default


def _cleanup_shot_files(mp4: Path, thumb: Path) -> None:
    mp4.unlink(missing_ok=True)
    for sample_path in shots.samples(thumb):
        sample_path.unlink(missing_ok=True)


def cut_video(
    req: AdapterRequest,
    video: dict[str, Any],
    raw: Path,
    shots_dir: Path,
    thumbs_dir: Path,
    next_n: int,
    seen_hashes: list[dict[str, Any]] | None = None,
    stats: dict[str, int] | None = None,
) -> list[dict[str, Any]]:
    """Detect scenes in one downloaded video and cut its shots; returns shot records numbered from next_n."""
    p = req.payload
    if seen_hashes is None:
        seen_hashes = []
    duration = shots.probe_duration(raw) or float(video["duration"])
    try:
        scenes = shots.detect_scenes(raw)
    except Exception as exc:  # noqa: BLE001 — a bad decode must not kill the whole scout
        emit_step(req, "RUNNING", 50, f"PySceneDetect не зміг розібрати відео ({exc}); ріжу рівними шматками")
        scenes = []
    is_stock = video.get("source") in LIBRARIES
    plan = shots.plan_shots(
        scenes,
        duration,
        0 if is_stock else _cfg(p, "head_skip_sec", 12),
        0 if is_stock else _cfg(p, "tail_skip_sec", 12),
        _cfg(p, "shot_min_sec", 2),
        _cfg(p, "shot_max_sec", 5),
        int(_cfg(p, "max_shots_per_video", 24)),
        min_scene_sec=max(0.5, min(5.0, _cfg(p, "min_scene_sec", 1.5))) if "min_scene_sec" in p else None,
    )
    slug = scout.safe_slug(video["id"])
    out: list[dict[str, Any]] = []
    for k, (start, length) in enumerate(plan):
        mp4 = shots_dir / f"{slug}_{k:03d}.mp4"
        thumb = thumbs_dir / f"{slug}_{k:03d}.jpg"
        # Shared clones may still point to an earlier run of the same source.
        if mp4.exists() or any(sample.exists() for sample in shots.samples(thumb)):
            unique = f"{slug}_{k:03d}_{uuid4().hex[:12]}"
            mp4, thumb = shots_dir / f"{unique}.mp4", thumbs_dir / f"{unique}.jpg"
        if not shots.cut_shot(raw, start, length, mp4, thumb):
            continue
        if p.get("filter_black", True) and hashing.is_black_transition(shots.samples(thumb)):
            _cleanup_shot_files(mp4, thumb)
            continue
        dhash, phash = hashing.compute_hashes(thumb)
        if hashing.is_duplicate_hash(dhash, phash, seen_hashes, max_dist=int(_cfg(p, "max_hash_distance", 6))):
            _cleanup_shot_files(mp4, thumb)
            if stats is not None:
                stats["duplicates_skipped"] = stats.get("duplicates_skipped", 0) + 1
            continue
        seen_hashes.append({"dhash": dhash, "phash": phash})
        out.append(
            {
                "n": next_n + len(out),
                "file_path": str(mp4),
                "thumb_path": str(thumb),
                "duration_ms": round(length * 1000),
                "source_url": video["url"],
                "source_title": video["title"],
                "author": str(video.get("author") or ""),
                "license_terms": str(video.get("license_terms") or ""),
                "taken_at": str(video.get("taken_at") or ""),
                "dhash": dhash,
                "phash": phash,
            }
        )
    return out


def fetch_library(video: dict[str, Any], raw: Path, seconds: float) -> bool:
    """A photograph becomes a slow short move over the picture, so the montage needs no other kind of shot."""
    if not video.get("still"):
        return stocks.download_stock_video(str(video["download_url"]), raw)
    photo = raw.with_suffix(".img")
    try:
        return stocks.download_stock_video(str(video["download_url"]), photo) and shots.still_clip(photo, seconds + 0.4, raw)
    finally:
        photo.unlink(missing_ok=True)


def process_request(req: AdapterRequest) -> AdapterResult:
    p = req.payload
    if p.get("action") in ("inspect_text", "inspect_upload", "inspect_composition"):
        from local_inspection import inspect_local

        return inspect_local(req)
    query = str(p.get("query") or "").strip()
    if not query:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="відсутня тема (payload.query)")
    shots_dir = Path(str(p.get("shots_dir") or Path(req.workdir) / "shots"))
    project_root = Path(str(p.get("project_root") or Path(__file__).resolve().parents[3]))
    thumbs_dir, sheets_dir, raw_dir = shots_dir / "thumbs", shots_dir.parent / "sheets", Path(req.workdir) / "raw"
    for d in (shots_dir, thumbs_dir, sheets_dir, raw_dir):
        d.mkdir(parents=True, exist_ok=True)

    if req.dry_run:
        emit_step(req, "DONE", 100, f"dry-run footage scout: {query}")
        return AdapterResult(ok=True, data={"dry_run": True, "shots": [], "sheets": [], "videos": []})

    modifiers = [str(m) for m in (p.get("modifiers") or DEFAULT_MODIFIERS) if str(m).strip()]
    exclude = set(p.get("exclude_urls") or [])
    max_videos = int(_cfg(p, "max_videos", 3))
    max_height = int(_cfg(p, "max_height", 1080))
    pot_url = scout.resolve_pot_url(p)
    emit_step(req, "RUNNING", 3, f"пошук чистого футажу: {query}")
    targets = [str(t).strip() for t in p.get("targets") or [] if str(t).strip()]
    kept = project_root / "data" / "cache" / "pixabay"
    if targets:  # pictures of particular scenes: only libraries with known terms
        try:
            stock_candidates, stock_warns = archives.targeted(p, targets, max_height, exclude, max_videos, kept)
        except archives.Unavailable as exc:
            if not p.get("web_search"):
                return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=f"бібліотеки не відповіли: {exc}")
            stock_candidates, stock_warns = [], [str(exc)]
    else:
        stock_candidates, stock_warns = stocks.search_stock_candidates(
            query,
            str(p.get("pexels_api_key") or ""),
            str(p.get("pixabay_api_key") or ""),
            max_videos,
            max_height,
            exclude,
            kept,
        )
    if stock_warns:
        emit_step(req, "RUNNING", 4, f"стоки: {'; '.join(stock_warns)[:180]}")
    candidates: list[dict[str, Any]] = list(stock_candidates[:max_videos])
    search_err = ""
    if len(candidates) < max_videos and (not targets or p.get("web_search")):
        search_kwargs: dict[str, Any] = {"pot_url": pot_url} if pot_url else {}
        yt_candidates, search_err = scout.search_candidates(
            query,
            modifiers,
            int(_cfg(p, "per_query", 2)),
            _cfg(p, "min_video_sec", 20),
            _cfg(p, "max_video_sec", 900),
            exclude | {c["url"] for c in candidates},
            **search_kwargs,
        )
        candidates.extend(yt_candidates)
    if not candidates:
        code = scout.classify_error(search_err) if search_err else "INVALID_MEDIA"
        reason = search_err or "; ".join(stock_warns) or "пошук не знайшов відео потрібної тривалості"
        return AdapterResult(ok=False, error_code=code, error_reason=reason, data={"source_warnings": stock_warns})
    candidates = candidates[:max_videos]

    seen_hashes: list[dict[str, Any]] = list(p.get("existing_hashes") or [])
    stats: dict[str, int] = {"duplicates_skipped": 0}
    all_shots: list[dict[str, Any]] = []
    videos: list[dict[str, Any]] = []
    next_n = int(_cfg(p, "start_n", 1))
    for i, video in enumerate(candidates):
        pct = 5 + 80 * i / len(candidates)
        emit_step(req, "RUNNING", pct, f"завантаження відео без звуку {i + 1}/{len(candidates)}")
        raw = raw_dir / f"{scout.safe_slug(video['id'])}.mp4"
        if video.get("source") in LIBRARIES and video.get("download_url"):
            if not fetch_library(video, raw, _cfg(p, "shot_max_sec", 5)):
                emit_step(req, "RUNNING", pct, f"пропущено стокове відео {i + 1}")
                continue
        else:
            dl_kwargs: dict[str, Any] = {"pot_url": pot_url} if pot_url else {}
            proc = scout.download_video_only(video["url"], raw, max_height, **dl_kwargs)
            if proc.returncode != 0 or not raw.exists():
                emit_step(req, "RUNNING", pct, f"пропущено відео {i + 1}: {(proc.stderr or '').strip()[:160]}")
                continue
            video = {**video, **scout.parse_credit(proc.stdout)}
        emit_step(req, "RUNNING", pct + 40 / len(candidates), f"нарізка планів 2–5 с, відео {i + 1}")
        if "seen_hashes" in inspect.signature(cut_video).parameters:
            cut = cut_video(req, video, raw, shots_dir, thumbs_dir, next_n, seen_hashes=seen_hashes, stats=stats)
        else:
            cut = cut_video(req, video, raw, shots_dir, thumbs_dir, next_n)
        raw.unlink(missing_ok=True)  # the long download is not kept, only the short silent shots
        next_n += len(cut)
        all_shots.extend(cut)
        # The CDN link may contain a temporary signature. Only expose the source page.
        public = {k: v for k, v in video.items() if k != "download_url"}
        videos.append({**public, "shots": len(cut)})

    dup_skipped = stats["duplicates_skipped"]
    if not all_shots:
        # The core remembers these videos, so the next search does not download them again.
        return AdapterResult(
            ok=False,
            error_code="INVALID_MEDIA",
            error_reason="не вдалося нарізати жодного плану",
            data={"videos": videos, "duplicates_skipped": dup_skipped, "source_warnings": stock_warns},
        )

    emit_step(req, "RUNNING", 87, "перевірка написів на кадрах")
    warning = text_hints.analyze(project_root, all_shots)
    if warning:
        emit_step(req, "RUNNING", 89, warning)
    emit_step(req, "RUNNING", 90, "контактні сітки для Vision-тегування")
    size = max(4, min(16, int(_cfg(p, "sheet_size", 16))))
    font = shots.first_font(project_root)
    sheets: list[dict[str, Any]] = []
    for start in range(0, len(all_shots), size):
        group = all_shots[start : start + size]
        first = group[0]["n"]
        batch = uuid4().hex
        views = list(zip(*(shots.samples(Path(s["thumb_path"])) for s in group), strict=True))
        paths = [sheets_dir / f"sheet_{first:04d}_{batch}_{j}.jpg" for j in range(3)]
        if all(shots.build_sheet(list(view), first, path, project_root, font)
               for view, path in zip(views, paths, strict=True)):
            sheets.append({"paths": [str(path) for path in paths], "first_n": first, "count": len(group)})
        else:
            return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason="не створено три сітки Vision")

    emit_step(req, "DONE", 100, f"готово: {len(all_shots)} планів із {len(videos)} відео")
    return AdapterResult(
        ok=True,
        data={"videos": videos, "shots": all_shots, "sheets": sheets, "duplicates_skipped": dup_skipped,
              "text_warning": warning, "source_warnings": stock_warns},
    )


def main() -> int:
    force_utf8_stdio()
    try:
        req = AdapterRequest.model_validate_json(sys.stdin.read())
        res = process_request(req)
        emit(res)
        return 0 if res.ok else 1
    except (ValidationError, OSError, ValueError, RuntimeError) as exc:
        emit(AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc)))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
