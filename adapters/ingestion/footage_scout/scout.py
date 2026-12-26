"""Search clean footage with yt-dlp (ytsearch) and download video-only streams (never audio)."""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
from pathlib import Path
from typing import Any

from protocol import direct_env

CREDIT_TEMPLATE = "credit:%(.{channel,uploader,license})j"
LIVE_STATES = {"is_live", "is_upcoming", "post_live"}


def resolve_pot_url(payload: dict[str, Any] | None = None) -> str:
    """Resolve optional bgutil PO-token provider base URL from payload or YTDLP_POT_PROVIDER_URL."""
    raw = (payload or {}).get("pot_provider_url") or os.environ.get("YTDLP_POT_PROVIDER_URL", "")
    return str(raw).strip()


def _exec_ytdlp(args: list[str], timeout: float | None = None) -> subprocess.CompletedProcess[str]:
    runtime = ["--js-runtimes", "node"] if shutil.which("node") else []
    cmd = ["yt-dlp", "--ignore-config", "--proxy", "", "--no-playlist", "--no-warnings", *runtime, *args]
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


def run_ytdlp(
    args: list[str], timeout: float | None = None, pot_url: str = ""
) -> subprocess.CompletedProcess[str]:
    pot = pot_url.strip()
    if pot:
        pot_args = ["--extractor-args", f"youtubepot-bgutilhttp:base_url={pot}", *args]
        proc = _exec_ytdlp(pot_args, timeout=timeout)
        if proc.returncode == 0:
            return proc
    return _exec_ytdlp(args, timeout=timeout)


def parse_credit(stdout: str | None) -> dict[str, str]:
    """Author and licence from the download output. A field that the platform did not state is absent."""
    for line in (stdout or "").splitlines():
        if not line.startswith("credit:"):
            continue
        try:
            info = json.loads(line.removeprefix("credit:"))
        except json.JSONDecodeError:
            return {}
        if not isinstance(info, dict):
            return {}
        found = {"author": info.get("channel") or info.get("uploader"), "license_terms": info.get("license")}
        return {k: str(v).strip() for k, v in found.items() if v and str(v).strip()}
    return {}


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
    pot_url: str = "",
) -> tuple[list[dict[str, Any]], str]:
    """Return unique, non-live videos within [min_sec, max_sec] for every "query modifier" search."""
    effective_pot = pot_url.strip() or resolve_pot_url()
    seen: set[str] = set()
    out: list[dict[str, Any]] = []
    last_err = ""
    for mod in modifiers or [""]:
        raw_mod = str(mod or "").strip()
        is_url = raw_mod.lower().startswith(("https://", "http://"))
        if is_url:
            term = raw_mod
            args = ["--no-playlist", "--dump-json", raw_mod]
        else:
            q_low = query.strip().lower()
            if raw_mod and q_low and q_low in raw_mod.lower():
                term = raw_mod
            else:
                term = f"{query} {raw_mod}".strip()
            args = ["--flat-playlist", "--dump-json", f"ytsearch{per_query}:{term}"]
        proc = run_ytdlp(args, timeout=120, pot_url=effective_pot) if effective_pot else run_ytdlp(args, timeout=120)
        if proc.returncode != 0:
            last_err = (proc.stderr or proc.stdout or "").strip()[:400]
            continue
        for line in proc.stdout.splitlines():
            try:
                entry = json.loads(line)
            except json.JSONDecodeError:
                continue
            vid = str(entry.get("id") or "")
            url = str(entry.get("webpage_url") if is_url else (entry.get("url") or f"https://www.youtube.com/watch?v={vid}"))
            if not url:
                url = raw_mod if is_url else f"https://www.youtube.com/watch?v={vid}"
            dur = entry.get("duration")
            if not vid or vid in seen or url in exclude_urls or entry.get("live_status") in LIVE_STATES:
                continue
            if not isinstance(dur, (int, float)) or not (min_sec <= dur <= max_sec):
                continue
            seen.add(vid)
            out.append(
                {"id": vid, "title": str(entry.get("title") or ""), "duration": float(dur), "url": url, "query": term,
                 "author": str(entry.get("channel") or entry.get("uploader") or "").strip()}
            )
    return out, last_err


def download_video_only(
    url: str, dest: Path, max_height: int, pot_url: str = ""
) -> subprocess.CompletedProcess[str]:
    """Video-only stream (bv*): the original soundtrack is never downloaded at all."""
    effective_pot = pot_url.strip() or resolve_pot_url()
    fmt = f"bv*[height<={max_height}][ext=mp4]/bv*[height<={max_height}]"
    # One line with the credit fields of the full page; search results do not carry the licence.
    args = ["-f", fmt, "--print", "after_move:" + CREDIT_TEMPLATE, "-o", str(dest), url]
    return run_ytdlp(args, timeout=900, pot_url=effective_pot) if effective_pot else run_ytdlp(args, timeout=900)
