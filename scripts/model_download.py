"""Immutable model installation with fixed HTTPS hosts and integrity checks."""

import hashlib
import os
import tempfile
from pathlib import Path
from urllib.parse import urlparse
from urllib.request import HTTPRedirectHandler, build_opener


def allowed(url: str) -> bool:
    dest = urlparse(url)
    host = dest.hostname or ""
    return dest.scheme == "https" and dest.username is None and dest.port in (None, 443) and (
        host in ("huggingface.co", "media.githubusercontent.com", "raw.githubusercontent.com")
        or host.endswith((".huggingface.co", ".hf.co"))
    )


class PublicRedirects(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        if not allowed(newurl):
            raise ValueError("unapproved download host")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def digest(path: Path) -> str:
    with path.open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()


def ensure(target: Path, url: str, expected: str, check: bool, cap: int = 0) -> None:
    if target.is_symlink() or target.exists():
        if target.is_symlink() or not target.is_file() or digest(target) != expected:
            raise ValueError("existing file differs, left untouched")
        return
    if check:
        raise FileNotFoundError(target.name)
    if not allowed(url):
        raise ValueError("unapproved download host")
    target.parent.mkdir(parents=True, exist_ok=True)
    fd, filename = tempfile.mkstemp(dir=target.parent, suffix=".part")
    tmp = Path(filename)
    try:
        cap = cap or 64_000_000 if target.suffix == ".onnx" else cap or 16384
        with os.fdopen(fd, "wb") as part, build_opener(PublicRedirects()).open(url, timeout=60) as response:
            while chunk := response.read(1024 * 512):
                cap -= len(chunk)
                if cap < 0:
                    raise ValueError("unexpected file size")
                part.write(chunk)
            part.flush()
            os.fsync(part.fileno())
        if digest(tmp) != expected:
            raise ValueError("SHA-256 mismatch")
        if os.name == "nt":
            tmp.rename(target)  # Atomic, and never replaces an existing Windows file.
        else:
            os.link(tmp, target)
    finally:
        tmp.unlink(missing_ok=True)
