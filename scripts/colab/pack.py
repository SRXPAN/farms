"""Offline packer for the E7 notebook and the renderer uv environment. No network or model imports."""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import re
import time
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile

from PIL import Image, ImageOps

SAFE = re.compile(r"[a-z][a-zA-Z0-9_-]{0,60}\.png")
REQUIRED = {"head.png", "eyes_open.png", "eyes_closed.png", "mouth_X.png", "mouth_D.png", "body_idle.png"}
ROLES = {"base", "expression", "pose", "outfit", "prop", "illustration"}
FORBIDDEN = re.compile(r"(?i)secret|token|password|passwd|^/|^[a-z]/|api.key|bearer|cookie|sk-|https?[:/]|\.\.|[a-z0-9_-]{45}")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def clean(raw: bytes, layer: bool) -> tuple[bytes, tuple[int, int]]:
    if len(raw) > 12 << 20:
        raise ValueError("Файл більший за 12 МБ")
    with Image.open(io.BytesIO(raw), formats=["PNG", "JPEG", "WEBP"]) as img:
        if img.width * img.height > 9_000_000 or max(img.size) > 4096 or getattr(img, "is_animated", False):
            raise ValueError("Лише нерухомі зображення до 9 Мп")
        img = ImageOps.exif_transpose(img).convert("RGBA")
        if layer and (img.size != (640, 760) or img.getchannel("A").getextrema()[0] or not img.getbbox()):
            raise ValueError("Шар має бути на прозорому полотні 640 × 760")
        # Fresh pixels only. Discard EXIF, comments, profiles, filenames and invisible RGB.
        out = Image.new("RGBA", img.size)
        out.paste(img)
        out.paste((0, 0, 0, 0), (0, 0, *img.size), img.getchannel("A").point(lambda x: 255 if x == 0 else 0))
        data = io.BytesIO()
        out.save(data, format="PNG")
        return data.getvalue(), out.size


def references(inputs: list[Path], folder: Path) -> list[dict]:
    """Supply explicit local files. Inspect the result BEFORE transferring approved copies by hand."""
    folder.mkdir(parents=True, exist_ok=True)
    if folder.is_symlink() or any(folder.iterdir()):
        raise ValueError("Виберіть порожню теку")
    records = []
    for path in inputs:
        if path.is_symlink() or not path.is_file() or path.stat().st_size > 12 << 20:
            raise ValueError("Виберіть звичайний файл зображення")
        raw, _ = clean(path.read_bytes(), False)
        key = sha(raw)
        name = f"ref_{key[:20]}.png"
        (folder / name).write_bytes(raw)
        records.append({"name": name, "size": len(raw), "sha256": key})
    return records


def public(value):
    if not isinstance(value, str) or not re.fullmatch(r"[\w .(),+'’/-]{1,140}", value) or FORBIDDEN.search(value):
        raise ValueError("Лише публічні позначення без адрес, ключів і шляхів")
    return value


def build(spec: dict, material: dict[str, bytes], dest: Path):
    """Output contains only approved metadata fields and the explicitly enumerated PNGs."""
    layers = spec["files"]
    if not 6 <= len(layers) <= 192:
        raise ValueError("У наборі має бути від 6 до 192 файлів")
    origin = spec["origin"]
    provenance = {k: public(origin[k]) for k in ("author", "date", "terms", "proof", "method")}
    if origin["method"] == "generated":
        provenance.update({k: public(origin[k]) for k in ("model", "revision", "license", "notebook")})
        provenance["params_sha256"] = origin["params_sha256"]
        if "seed" in origin:
            provenance["seed"] = int(origin["seed"])
        if not origin.get("references"):
            raise ValueError("Для генерації потрібні відбитки референсів")
    elif origin["method"] != "drawn":
        raise ValueError("Невідомий метод створення")
    provenance["references"] = list(origin.get("references", []))
    for value in [*provenance["references"], provenance.get("params_sha256", "0"*64)]:
        if not re.fullmatch("[a-f0-9]{64}", value):
            raise ValueError("Неправильний відбиток SHA-256")
    neck = [int(x) for x in spec["neck"]]
    if len(neck) != 2 or not (0 < neck[0] < 640 and 0 < neck[1] < 760):
        raise ValueError("Точка шиї поза полотном")
    doc = {"id": public(spec["id"]), "name": public(spec["name"]), "revision": int(spec["revision"]), "origin": provenance,
               "format": 1, "width": 640, "height": 760, "neck": neck, "files": []}
    output, hashes, total = {}, set(), 0
    for f in layers:
        name, role = f["name"], f["role"]
        if not SAFE.fullmatch(name) or FORBIDDEN.search(name) or name.lower() in {n.lower() for n in output} or role not in ROLES:
            raise ValueError("Назва повторюється або назва чи роль неприпустима")
        raw, (w, h) = clean(material[name], role != "illustration")
        total += len(raw)
        if sha(raw) in hashes or len(raw) > 12 << 20 or total > 127 << 20:
            raise ValueError("Зображення повторюється або завелике")
        hashes.add(sha(raw))
        output[name] = raw
        doc["files"].append({"name": name, "role": role, "tags": [public(t) for t in f.get("tags", [])],
                                 "poses": [public(t) for t in f.get("poses", [])], "width": w, "height": h, "size": len(raw), "sha256": sha(raw)})
    if not REQUIRED.issubset(output):
        raise ValueError("Бракує обов’язкових шарів")
    dest.parent.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_suffix(".zip.part")
    try:
        with ZipFile(tmp, "w", ZIP_DEFLATED) as z:
            z.writestr("pack.json", json.dumps(doc, ensure_ascii=False))
            for name, raw in output.items():
                z.writestr(name, raw)
        if tmp.stat().st_size > 64 << 20:
            raise ValueError("Архів більший за 64 МБ")
        tmp.replace(dest)
    finally:
        tmp.unlink(missing_ok=True)
    return doc


def batch(ids, folder, run, limit, seconds, *, job, ledger=None, again=()):
    """Interruptible local batch. The limits here are of this batch only, the whole order is held by its ledger."""
    if not job or limit <= 0 or seconds <= 0:
        raise ValueError("Потрібні додатні межі й відбиток завдання")
    folder = Path(folder) / sha(job.encode())[:24]
    folder.mkdir(exist_ok=True, parents=True)
    clock = ledger.clock if ledger else time.monotonic
    lost = set(ledger.state()["unknown"]) - set(again) if ledger else set()
    end, calls = clock() + seconds, 0
    ready = {}
    for name in ids:
        if not SAFE.fullmatch(name):
            raise ValueError("Неприпустима назва результату")
        dest = folder / name
        stamp = dest.with_suffix(".sha256")
        if dest.exists() and stamp.exists() and sha(dest.read_bytes()) == stamp.read_text():
            ready[name] = dest
            continue
        left = end - clock()
        if calls >= limit or left <= 0 or name in lost or ledger and ledger.why():
            continue
        calls += 1
        data = ledger.call(name, lambda name=name: run(name), left) if ledger else run(name)
        tmp = dest.with_suffix(".part")
        tmp.write_bytes(data)
        tmp.replace(dest)
        stamp.write_text(sha(data))
        ready[name] = dest
    return ready


def local(spec: dict, folder: Path, dest: Path):
    def read(name):
        path = folder / name
        if not SAFE.fullmatch(name) or FORBIDDEN.search(name) or path.is_symlink() or not path.is_file() or path.stat().st_size > 12 << 20:
            raise ValueError("Немає файлу або неприпустима назва")
        return path.read_bytes()
    if not 6 <= len(spec["files"]) <= 192:
        raise ValueError("У наборі має бути від 6 до 192 файлів")
    files, total = {}, 0
    for f in spec["files"]:
        files[f["name"]] = read(f["name"])
        total += len(files[f["name"]])
        if total > 128 << 20:
            raise ValueError("Матеріали більші за 128 МБ")
    return build(spec, files, dest)


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("spec", type=Path)
    cli.add_argument("folder", type=Path)
    cli.add_argument("output", type=Path)
    args = cli.parse_args()
    print(len(local(json.loads(args.spec.read_text(encoding="utf-8")), args.folder, args.output)["files"]), "images")
