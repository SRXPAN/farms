"""Archive footage and photographs from Wikimedia Commons, with the terms of every single file.

Commons removes files with a false licence, needs no key and states the author and the date. The adapter
only reports the terms; whether they are enough for a commercial video is decided by the core.
"""

from __future__ import annotations

import html
import http.client
import re
import urllib.error
import urllib.parse
from collections.abc import Callable
from pathlib import Path
from typing import Any

import stocks

API = "https://commons.wikimedia.org/w/api.php"
FILES = "upload.wikimedia.org"
META = "LicenseShortName|LicenseUrl|Artist|Restrictions|DateTimeOriginal|ImageDescription"
MAX_SECONDS = 900
STILL_WIDTH = 1920
_TAG = re.compile(r"<[^>]*>")
_QUERY = re.compile(r'[:"|()\[\]{}/\\<>\x00-\x1f]')
_FREE = re.compile(r"^(cc0|cc by( |-|$)|public domain|pd\b|no restrictions)", re.IGNORECASE)
_CLOSED = re.compile(r"\b(nc|nd)\b", re.IGNORECASE)


class Unavailable(RuntimeError):
    """No library answered, which is not the same as an empty answer."""


def _plain(value: Any, limit: int = 160) -> str:
    return " ".join(html.unescape(_TAG.sub(" ", str(value or ""))).split())[:limit]


def _own(url: str) -> bool:
    parts = urllib.parse.urlsplit(url)
    return parts.scheme == "https" and parts.hostname == FILES and not parts.username


def _playable(info: dict[str, Any], max_height: int) -> str:
    """The best ready version that is not higher than needed, or the original when it is small enough."""
    ready = []
    for d in info.get("derivatives") or []:
        src, height = str(d.get("src") or ""), int(d.get("height") or 0)
        if _own(src) and 0 < height <= max_height and not str(d.get("type") or "").startswith("audio"):
            ready.append((height, src))
    if ready:
        return max(ready)[1]
    url = str(info.get("url") or "")
    return url if _own(url) and 0 < int(info.get("size") or 0) <= stocks.MAX_STOCK_BYTES else ""


def candidate(page: dict[str, Any], still: bool, max_height: int) -> dict[str, Any] | None:
    """One file, or None when its terms are missing, closed or limited."""
    infos = page.get("videoinfo") or page.get("imageinfo") or []
    if len(infos) != 1:
        return None
    info = infos[0]
    meta = {k: (v or {}).get("value") for k, v in (info.get("extmetadata") or {}).items()}
    name, link = _plain(meta.get("LicenseShortName")), _plain(meta.get("LicenseUrl"))
    if not _FREE.match(name) or _CLOSED.search(name.replace("-", " ")) or _plain(meta.get("Restrictions")):
        return None
    where = str(info.get("descriptionurl") or "")
    if not where.startswith("https://commons.wikimedia.org/"):
        return None
    if still:
        url = str(info.get("thumburl") or info.get("url") or "")
        if not str(info.get("mime") or "").startswith(("image/jpeg", "image/png")) or int(info.get("width") or 0) < 800:
            return None
        seconds = 0.0
    else:
        url, seconds = _playable(info, max_height), float(info.get("duration") or 0)
        if not 3 <= seconds <= MAX_SECONDS:
            return None
    if not _own(url):
        return None
    title = re.sub(r"^File:|\.[A-Za-z0-9]{2,5}$", "", str(page.get("title") or ""))
    return {
        "id": f"commons_{int(page.get('pageid') or 0)}",
        "url": where,
        "download_url": url,
        "title": title,
        "duration": seconds,
        "source": "commons",
        "still": still,
        "author": _plain(meta.get("Artist"), 120),
        "license_terms": f"{name} · {link}" if link else name,
        "taken_at": _plain(meta.get("DateTimeOriginal"), 40),
    }


def search(
    query: str,
    per_page: int,
    max_height: int,
    exclude: set[str],
    still: bool = False,
    fetch: Callable[[str], dict[str, Any]] | None = None,
    agent: str = "",
) -> list[dict[str, Any]]:
    words = " ".join(_QUERY.sub(" ", query).split())[:120]
    if len(words) < 2:
        return []
    kind, extra = ("filetype:bitmap", "|mime") if still else ("filetype:video", "|derivatives")
    args = {
        "action": "query", "format": "json", "formatversion": "2", "maxlag": "5",
        "generator": "search", "gsrnamespace": "6", "gsrlimit": str(max(5, min(20, per_page * 5))),
        "gsrsearch": f"{words} {kind}", "prop": "videoinfo",
        "viprop": "url|size|extmetadata" + extra, "viextmetadatafilter": META, "viextmetadatalanguage": "en",
    }
    if still:
        args["viurlwidth"] = str(STILL_WIDTH)
    url = f"{API}?{urllib.parse.urlencode(args)}"
    doc = fetch(url) if fetch else stocks._fetch_json(url, **({"agent": agent} if agent else {}))
    if doc.get("error"):
        raise RuntimeError(str((doc["error"] or {}).get("code") or "error")[:40])
    pages = sorted((doc.get("query") or {}).get("pages") or [], key=lambda p: int(p.get("index") or 0))
    found = [c for c in (candidate(p, still, max_height) for p in pages) if c and c["url"] not in exclude]
    return found[:per_page]


def targeted(
    p: dict[str, Any], targets: list[str], max_height: int, exclude: set[str], limit: int, cache: Path | None = None
) -> tuple[list[dict[str, Any]], list[str]]:
    """One or two files for every wanted picture, the sources in the order of the core.

    Every picture gets its turn before any of them gets a second file.
    """
    sources: list[tuple[str, Callable[[str, set[str]], list[dict[str, Any]]]]] = []
    # The contact goes to Wikimedia only, as its rules ask.
    named = {"agent": str(p["wiki_agent"])} if p.get("wiki_agent") else {}
    for name in p.get("sources") or []:
        if name == "commons":
            sources.append((name, lambda q, x: search(q, 1, max_height, x, **named)))
            sources.append(("commons", lambda q, x: search(q, 1, max_height, x, still=True, **named)))
        elif name == "pexels" and str(p.get("pexels_api_key") or "").strip():
            sources.append((name, lambda q, x: stocks.search_pexels(q, str(p["pexels_api_key"]), 3, max_height, x)[:1]))
        elif name == "pixabay" and str(p.get("pixabay_api_key") or "").strip():
            sources.append((name, lambda q, x: stocks.search_pixabay(q, str(p["pixabay_api_key"]), 3, max_height, x, cache=cache)[:1]))
    seen, out, warnings = set(exclude), [], []
    tried: dict[str, int] = dict.fromkeys(targets, 0)
    down: set[str] = set()
    for _ in range(2):
        for query in targets:
            while len(out) < limit and tried[query] < len(sources):
                name, find = sources[tried[query]]
                tried[query] += 1
                if name in down:
                    continue
                try:
                    found = find(query, seen)
                except urllib.error.HTTPError as exc:
                    warnings.append(f"{name}: HTTP {exc.code}")
                    down.add(name)
                    exc.close()
                    continue
                except (http.client.HTTPException, OSError, ValueError, RuntimeError, TypeError, AttributeError) as exc:
                    warnings.append(f"{name}: {type(exc).__name__}")  # the text may hold a key
                    down.add(name)
                    continue
                if found:
                    seen.update(c["url"] for c in found)
                    out += [{**c, "query": query} for c in found]
                    break
    if not out and sources and down == {name for name, _ in sources}:
        raise Unavailable("; ".join(warnings))
    return out[:limit], warnings
