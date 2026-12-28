"""Optional legal B-roll stock footage via official free Pexels & Pixabay APIs ($0).

If PEXELS_API_KEY / PIXABAY_API_KEY are empty, all functions return immediately with zero network calls.
"""

from __future__ import annotations

import hashlib
import http.client
import json
import os
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from contextlib import suppress
from pathlib import Path
from typing import Any

USER_AGENT = "FarmOrchestrator/1.0 (+local-footage-scout)"
MAX_STOCK_BYTES = 150 << 20
# Both libraries publish one licence for all their videos.
PEXELS_LICENSE = "Pexels License · https://www.pexels.com/license/"
PIXABAY_LICENSE = "Pixabay Content License · https://pixabay.com/service/license-summary/"


def _fetch_json(url: str, headers: dict[str, str] | None = None, timeout: int = 15, agent: str = "") -> dict[str, Any]:
    req = urllib.request.Request(url, headers={"User-Agent": agent or USER_AGENT})
    for name, value in (headers or {}).items():
        req.add_unredirected_header(name, value)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        if resp.status != 200:
            raise RuntimeError(f"HTTP {resp.status}")
        data = json.loads(resp.read(4 << 20).decode("utf-8", errors="replace"))
        if not isinstance(data, dict):
            raise TypeError("invalid stock response")
        return data


def _kept_json(url: str, name: str, folder: Path | None) -> dict[str, Any]:
    """Pixabay asks to keep every answer for 24 hours. name is the question without the key."""
    kept = folder / f"{hashlib.sha256(name.encode()).hexdigest()[:32]}.json" if folder else None
    if kept:
        with suppress(OSError, ValueError):
            if 0 <= time.time() - kept.stat().st_mtime < 86400:
                old = json.loads(kept.read_text("utf-8"))
                if isinstance(old, dict):
                    return old
    data = _fetch_json(url)
    if kept:
        with suppress(OSError):
            kept.parent.mkdir(parents=True, exist_ok=True)
            part = kept.with_suffix(".part")
            part.write_text(json.dumps(data), "utf-8")
            os.replace(part, kept)
    return data


def _pick_pexels_file(files: list[dict[str, Any]], max_height: int) -> str:
    mp4s = [f for f in files if str(f.get("file_type") or "") == "video/mp4" and str(f.get("link") or "").startswith("https://")]
    if not mp4s:
        return ""
    under = [f for f in mp4s if 0 < int(f.get("height") or 0) <= max_height]
    pool = under or mp4s
    pool.sort(key=lambda f: int(f.get("height") or 0), reverse=True)
    return str(pool[0]["link"])


def search_pexels(
    query: str,
    api_key: str,
    per_page: int,
    max_height: int,
    exclude_urls: set[str],
    base_url: str = "https://api.pexels.com/v1/videos/search",
) -> list[dict[str, Any]]:
    key = api_key.strip()
    if not key:
        return []
    qs = urllib.parse.urlencode({"query": query, "per_page": max(1, min(per_page, 10))})
    data = _fetch_json(f"{base_url}?{qs}", headers={"Authorization": key})
    out: list[dict[str, Any]] = []
    for v in data.get("videos") or []:
        page_url = str(v.get("url") or "").strip()
        vid_id = str(v.get("id") or "").strip()
        if not vid_id or not page_url or page_url in exclude_urls:
            continue
        dl = _pick_pexels_file(list(v.get("video_files") or []), max_height)
        dur = float(v.get("duration") or 0)
        if not dl or dur < 3:
            continue
        out.append(
            {
                "id": f"pexels_{vid_id}",
                "url": page_url,
                "download_url": dl,
                "title": f"Pexels B-roll: {query} #{vid_id}",
                "duration": dur,
                "source": "pexels",
                "author": str((v.get("user") or {}).get("name") or "").strip(),
                "license_terms": PEXELS_LICENSE,
            }
        )
    return out


def _pick_pixabay_file(videos: dict[str, Any], max_height: int) -> str:
    candidates: list[tuple[int, str]] = []
    for variant in ("large", "medium", "small", "tiny"):
        info = videos.get(variant) or {}
        link = str(info.get("url") or "").strip()
        h = int(info.get("height") or 0)
        if link.startswith("https://"):
            candidates.append((h, link))
    if not candidates:
        return ""
    under = [c for c in candidates if 0 < c[0] <= max_height]
    pool = under or candidates
    pool.sort(key=lambda c: c[0], reverse=True)
    return pool[0][1]


def search_pixabay(
    query: str,
    api_key: str,
    per_page: int,
    max_height: int,
    exclude_urls: set[str],
    base_url: str = "https://pixabay.com/api/videos/",
    cache: Path | None = None,
) -> list[dict[str, Any]]:
    key = api_key.strip()
    if not key:
        return []
    ask = {"q": query, "per_page": max(3, min(per_page, 10)), "safesearch": "true"}
    data = _kept_json(f"{base_url}?{urllib.parse.urlencode({'key': key, **ask})}", urllib.parse.urlencode(ask), cache)
    out: list[dict[str, Any]] = []
    for hit in data.get("hits") or []:
        page_url = str(hit.get("pageURL") or "").strip()
        hit_id = str(hit.get("id") or "").strip()
        if not hit_id or not page_url or page_url in exclude_urls:
            continue
        dl = _pick_pixabay_file(dict(hit.get("videos") or {}), max_height)
        dur = float(hit.get("duration") or 0)
        if not dl or dur < 3:
            continue
        tags = str(hit.get("tags") or query).strip()
        out.append(
            {
                "id": f"pixabay_{hit_id}",
                "url": page_url,
                "download_url": dl,
                "title": f"Pixabay B-roll: {tags}",
                "duration": dur,
                "source": "pixabay",
                "author": str(hit.get("user") or "").strip(),
                "license_terms": PIXABAY_LICENSE,
            }
        )
    return out


def search_stock_candidates(
    query: str,
    pexels_key: str,
    pixabay_key: str,
    per_source: int,
    max_height: int,
    exclude_urls: set[str],
    cache: Path | None = None,
) -> tuple[list[dict[str, Any]], list[str]]:
    candidates: list[dict[str, Any]] = []
    warnings: list[str] = []
    for source, key, search, extra in (("pexels", pexels_key, search_pexels, {}), ("pixabay", pixabay_key, search_pixabay, {"cache": cache})):
        if not key.strip():
            continue
        try:
            candidates.extend(search(query, key, per_source, max_height, exclude_urls, **extra))
        except urllib.error.HTTPError as exc:
            warnings.append(f"{source}: HTTP {exc.code}")
            exc.close()
        except (http.client.HTTPException, OSError, ValueError, RuntimeError, TypeError, AttributeError, OverflowError) as exc:
            # Exceptions can include the full Pixabay key or raw Pexels headers.
            warnings.append(f"{source}: {type(exc).__name__}")
    return candidates, warnings


def download_stock_video(download_url: str, dest: Path, timeout: int = 60) -> bool:
    if not download_url.startswith("https://"):
        return False
    part = None
    total = 0
    try:
        req = urllib.request.Request(download_url, headers={"User-Agent": USER_AGENT})
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            if resp.status != 200 or not resp.geturl().startswith("https://"):
                return False
            size = resp.headers.get("Content-Length")
            expected = int(size) if size is not None else None
            if expected is not None and not 0 < expected <= MAX_STOCK_BYTES:
                return False
            with tempfile.NamedTemporaryFile(dir=dest.parent, prefix=dest.name + ".", suffix=".part", delete=False) as out:
                part = Path(out.name)
                while chunk := resp.read(262144):
                    total += len(chunk)
                    if total > MAX_STOCK_BYTES:
                        return False
                    out.write(chunk)
        if total == 0 or (expected is not None and total != expected):
            return False
        os.replace(part, dest)
        return True
    except urllib.error.HTTPError as exc:
        exc.close()
        return False
    except (http.client.HTTPException, OSError, ValueError):
        return False
    finally:
        # Windows won't remove an open file. Leave the last complete video alone.
        if part is not None:
            with suppress(OSError):
                part.unlink(missing_ok=True)
