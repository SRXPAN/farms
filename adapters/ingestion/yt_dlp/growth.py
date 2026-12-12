"""Read-only public metadata. Never pass extractor diagnostics or signed URLs upstream."""

import json
import re
import time
from datetime import UTC, datetime


def extract(mode, url, run):
    common = ["--ignore-config", "--skip-download", "--socket-timeout", "12", "--retries", "1"]
    if mode == "metrics":
        proc = run([*common, "--no-playlist", "--dump-json", "--", url])
        if proc.returncode:
            raise ValueError("metadata unavailable")
        info = json.loads(proc.stdout)
        return {k: info.get(k) for k in ("view_count", "like_count", "comment_count")}

    proc = run(
        [
            *common,
            "--yes-playlist",
            "--flat-playlist",
            "--playlist-end",
            "10",
            "--extractor-args",
            "youtubetab:approximate_date",
            "--dump-single-json",
            "--",
            url,
        ]
    )
    if proc.returncode:
        raise ValueError("channel unavailable")
    items = []
    for row in json.loads(proc.stdout).get("entries", [])[:10]:
        if not row or row.get("live_status") in ("is_live", "is_upcoming"):
            continue
        key = str(row.get("id", ""))
        stamp = row.get("timestamp") or row.get("release_timestamp")
        if not stamp and row.get("upload_date"):
            stamp = datetime.strptime(row["upload_date"], "%Y%m%d").replace(tzinfo=UTC).timestamp()
        if "tiktok.com/" in url and re.fullmatch(r"[0-9]{15,21}", key):
            video = url + "/video/" + key
            stamp = stamp or (int(key) >> 32)
        elif "youtube.com/" in url and re.fullmatch(r"[A-Za-z0-9_-]{11}", key):
            video = "https://www.youtube.com/watch?v=" + key
        else:
            continue
        if stamp and 0 <= time.time() - stamp <= 14 * 86400 and video not in items:
            items.append(video)
    return {"videos": items}
