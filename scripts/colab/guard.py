"""First cell of every notebook. Only the files the owner has approved may be next to a cloud kernel.

The list is written on the PC by handoff.py. A repository, a database, `.env`, a browser profile or a mounted Drive
stops the notebook before anything is read. Standard library only, so it also runs on an empty server."""
from __future__ import annotations

import hashlib
import json
import os
import re
from pathlib import Path

LIST = "handoff.json"
NAME = re.compile(r"((input|references)/)?[a-z][a-zA-Z0-9_-]{0,60}\.(png|json|py|ipynb)")
OUTPUT = {"checkpoints.zip", "drafts.zip", "result.zip", "report.json"}
PRIVATE = re.compile(r"(?i)^\.env|\.(db|sqlite3?|log|pem|key|kdbx|bak|zst)(-wal|-shm)?$|^\.git$|cookie|proxy|proxies|profile|secret|"
                     r"credential|token|^(factory|farms|outbox|logs)$|passport|user.data|^id_(rsa|ed25519)")
SERVER = Path("/content")


class Unsafe(ValueError):
    """The place holds something the owner has not approved."""


def digest(path: Path) -> str:
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def stranger(root: Path, path: Path) -> str:
    return path.relative_to(root).as_posix()[:80]


def surroundings(server: Path) -> None:
    """An upload of a whole workspace lands beside the approved folder, so its neighbours are looked at too."""
    if not server.is_dir():
        return
    if (server / "drive").exists():
        raise Unsafe("Диск Google підключено. Він не потрібен: створіть новий сервер без нього")
    for path in server.iterdir():
        inner = [path, *path.iterdir()] if path.is_dir() and not path.is_symlink() and path.name not in (".config", "sample_data") else [path]
        for p in inner:
            if PRIVATE.search(p.name):
                raise Unsafe(f"На сервері зайве: {stranger(server, p)}. Видаліть сервер командою Colab: Remove Server")


def inspect(folder: Path, server: Path = SERVER) -> dict:
    """Compare a folder with its list. Returns what the owner should see before any work."""
    folder = Path(folder).resolve()
    surroundings(server)
    doc = json.loads((folder / LIST).read_text(encoding="utf-8"))
    if doc.get("format") != 1 or not isinstance(doc.get("files"), list) or not 1 <= len(doc["files"]) <= 260:
        raise Unsafe("Перелік файлів пошкоджено. Створіть теку передачі ще раз")
    known = {}
    for f in doc["files"]:
        if not NAME.fullmatch(str(f.get("name"))) or f["name"] in known:
            raise Unsafe("У переліку неприпустима назва")
        known[f["name"]] = f
    seen = set()
    for path in sorted(folder.rglob("*")):
        name = path.relative_to(folder).as_posix()
        if path.is_symlink():
            raise Unsafe(f"Посилання не передають: {name[:80]}")
        if path.is_dir() or name == LIST or name in OUTPUT or name.split("/")[0] in ("checkpoints", "__pycache__", ".ipynb_checkpoints"):
            if PRIVATE.search(path.name):
                raise Unsafe(f"Зайвий файл: {name[:80]}")
            continue
        if name not in known:
            raise Unsafe(f"Файлу немає в переліку: {name[:80]}")
        # An editor rewrites a notebook on every run. The rest must stay exactly as it was shown to the owner.
        if not name.endswith(".ipynb") and digest(path) != known[name]["sha256"]:
            raise Unsafe(f"Файл змінено після перевірки: {name}")
        seen.add(name)
    if missing := sorted(set(known) - seen):
        raise Unsafe("Передано не все: " + ", ".join(missing[:5]))
    return {"mode": doc["mode"], "files": len(seen), "bytes": sum((folder / n).stat().st_size for n in seen),
            "place": "Colab" if server.is_dir() or "COLAB_RELEASE_TAG" in os.environ else "цей комп’ютер"}
