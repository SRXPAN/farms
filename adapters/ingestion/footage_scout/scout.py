"""Search clean footage with yt-dlp (ytsearch) and download video-only streams (never audio)."""

from __future__ import annotations

import json
import re
import subprocess
from pathlib import Path
from typing import Any

from protocol import direct_env

LIVE_STATES = {"is_live", "is_upcoming", "post_live"}


def run_ytdlp(args: list[str], timeout: float | None = None) -> subprocess.CompletedProcess[str]:
    cmd = ["yt-dlp", "--proxy", "", "--no-playlist", "--no-warnings", *args]
    return subprocess.run(
        cmd,
        env=direct_env(),
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
        timeout=timeout,
    )


def classify_error(stderr: str) -> str:
    low = (stderr or "").lower()
    if any(
        t in low for t in ("unsupported url", "sign in", "nsig", "signature", "unable to extract", "http error 403")
    ):
        return "EXTRACTOR_OUTDATED"
    if any(
        t in low for t in ("timed out", "temporary failure", "http error 429", "http error 5", "connection", "network")
    ):
        return "TRANSIENT_ERROR"
    return "INVALID_MEDIA"


def safe_slug(raw: str, max_len: int = 24) -> str:
    """ASCII-only file name part ([a-z0-9_-]); video titles never reach the disk."""
    slug = re.sub(r"[^a-z0-9_-]+", "-", raw.lower()).strip("-")
    return (slug or "v")[:max_len]


def search_candidates(
    query: str,
    modifiers: list[str],
    per_query: int,
    min_sec: float,
    max_sec: float,
    exclude_urls: set[str],
) -> tuple[list[dict[str, Any]], str]:
    """Return unique, non-live videos within [min_sec, max_sec] for every "query modifier" search."""
    seen: set[str] = set()
    out: list[dict[str, Any]] = []
    last_err = ""
    for mod in modifiers or [""]:
        term = f"{query} {mod}".strip()
        proc = run_ytdlp(["--flat-playlist", "--dump-json", f"ytsearch{per_query}:{term}"], timeout=120)
        if proc.returncode != 0:
            last_err = (proc.stderr or proc.stdout or "").strip()[:400]
            continue
        for line in proc.stdout.splitlines():
            try:
                entry = json.loads(line)
            except json.JSONDecodeError:
                continue
            vid = str(entry.get("id") or "")
            url = str(entry.get("url") or f"https://www.youtube.com/watch?v={vid}")
            dur = entry.get("duration")
            if not vid or vid in seen or url in exclude_urls or entry.get("live_status") in LIVE_STATES:
                continue
            if not isinstance(dur, (int, float)) or not (min_sec <= dur <= max_sec):
                continue
            seen.add(vid)
            out.append(
                {"id": vid, "title": str(entry.get("title") or ""), "duration": float(dur), "url": url, "query": term}
            )
    return out, last_err


def download_video_only(url: str, dest: Path, max_height: int) -> subprocess.CompletedProcess[str]:
    """Video-only stream (bv*): the original soundtrack is never downloaded at all."""
    fmt = f"bv*[height<={max_height}][ext=mp4]/bv*[height<={max_height}]"
    return run_ytdlp(["-f", fmt, "-o", str(dest), url], timeout=900)
