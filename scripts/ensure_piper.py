"""Install the optional EXO 7 Piper voices on Windows. Standard library only.

Run with adapters/mutator/tts/.venv/Scripts/python.exe scripts/ensure_piper.py
or add --check for a strictly offline verification. Existing files are immutable.
"""

import argparse
import hashlib
import os
import sys
import tempfile
from pathlib import Path
from urllib.parse import urlparse
from urllib.request import HTTPRedirectHandler, build_opener

REV = "97f2183611472245675bc257b5849a85ad0e853e"
ORIGIN = "https://huggingface.co/rhasspy/piper-voices/resolve/" + REV
ROOT = Path(__file__).resolve().parents[1]
# Verify the public model cards and configs against the revision, and weights
# against its LFS object IDs. The ONNX is promoted last, after its dependencies.
PACKS = {
    "DE": (
        "de/de_DE/thorsten/medium", "de_DE-thorsten-medium",
        "c638118fb06eb07d59e60270097c250cf2de81a037320a8a6306fec652ad13b0",
        "e5bb7410dcbbcc0be6f4544f6bc66612b315ab5cb3099ec44bb46d860bc7cca9",
        "fd270eb3d1ebf91d763f8a0f949b1b1bebdfefaea18c3aaf8577dd34536e064f",
    ),
    "UK": (
        "en/en_GB/cori/medium", "en_GB-cori-medium",
        "b1cdf93d1b0586941518677eb69c4ebd2db65573c57daeb7e45d3a658aae6cb8",
        "7204f5ead17759278419129290e51ebb414f09f7ac6cd0e567532592956bbbac",
        "2e0a55e140de672aa19b182602b407607bd2e6c35fc6020c0b1516053c02e995",
    ),
    "FR": (
        "fr/fr_FR/siwis/medium", "fr_FR-siwis-medium",
        "f75d76ec577b5e7a49a7462883d31ef65383022387818a9a0b75bdaf90b9010c",
        "3b3efdbcdcae930c40d8255527170ec5c87bf05e510b67f53d75fd028df40f43",
        "b1d946fd68d0347155fa59bce0a018924abbef3c1561181db45ca463d83963ef",
    ),
}


class PublicRedirects(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        dest = urlparse(newurl)
        host = dest.hostname or ""
        if dest.scheme != "https" or not (host == "huggingface.co" or host.endswith((".huggingface.co", ".hf.co"))):
            raise ValueError("unapproved download host")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def digest(path: Path) -> str:
    with path.open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()


def ensure(target: Path, url: str, expected: str, check: bool) -> None:
    if target.is_symlink() or target.exists():
        if target.is_symlink() or not target.is_file() or digest(target) != expected:
            raise ValueError("existing file differs, left untouched")
        return
    if check:
        raise FileNotFoundError(target.name)
    target.parent.mkdir(parents=True, exist_ok=True)
    fd, filename = tempfile.mkstemp(dir=target.parent, suffix=".part")
    tmp = Path(filename)
    try:
        cap = 64_000_000 if target.suffix == ".onnx" else 16384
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


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="no writes or network")
    parser.add_argument("--regions", nargs="+", choices=list(PACKS), default=list(PACKS))
    args = parser.parse_args()
    base = ROOT / "tools" / "models" / "piper"
    if not base.resolve().is_relative_to(ROOT):
        raise SystemExit("Unexpected Piper directory outside the farm")
    failed = False
    for code in args.regions:
        folder, model, card, config, weights = PACKS[code]
        for local, remote, sha in (
            (model + ".MODEL_CARD", "MODEL_CARD", card),
            (model + ".onnx.json", model + ".onnx.json", config),
            (model + ".onnx", model + ".onnx", weights),
        ):
            try:
                ensure(base / local, f"{ORIGIN}/{folder}/{remote}", sha, args.check)
                print("OK", local, sha[:12], flush=True)
            except (OSError, ValueError) as exc:
                # A redirect may contain a temporary signed URL. Never print it.
                detail = str(exc) if isinstance(exc, ValueError) else type(exc).__name__
                print("FAIL", local, detail, file=sys.stderr)
                failed = True
                break
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
