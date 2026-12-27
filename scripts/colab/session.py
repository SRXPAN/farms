"""Offline checks. No login, accelerator selection or inference."""
import base64
import json
import math
import subprocess
from pathlib import Path

from pack import FORBIDDEN, SAFE, sha
from PIL import Image, ImageDraw

# Names that nvidia-smi gives to the machine types of Colab.
KNOWN = {"g4": ("rtx pro 6000",), "a100": ("a100",), "l4": ("l4",), "t4": ("t4",)}


def inventory(spec, folder):
    files = {}
    total = 0
    if not 6 <= len(spec["files"]) <= 192:
        raise ValueError("У наборі має бути від 6 до 192 файлів")
    for item in spec["files"]:
        name = item["name"]
        path = folder / name
        if not SAFE.fullmatch(name) or FORBIDDEN.search(name) or path.is_symlink() or not path.is_file():
            raise ValueError("Немає файлу або неприпустима назва")
        total += path.stat().st_size
        if path.stat().st_size > 12 << 20 or total > 128 << 20 or name in files:
            raise ValueError("Матеріали завеликі або файл повторюється")
        files[name] = path.read_bytes()
    job = sha(json.dumps([1, spec, {k: sha(v) for k, v in files.items()}], sort_keys=True).encode())
    return files, job


def sheet(ready):
    page = Image.new("RGB", (4 * 208, ((len(ready)+3)//4)*210), "#dedede")
    pen = ImageDraw.Draw(page)
    for i, (name, path) in enumerate(ready.items()):
        x, y = (i % 4)*208, (i//4)*210
        with Image.open(path) as img:
            img.thumbnail((200, 176))
            layer = img.convert("RGBA")
            page.paste(layer, (x + (208-img.width)//2, y), layer)
        pen.text((x+4, y+178), name[:32], fill="black")
        pen.text((x+4, y+192), name[32:], fill="black")
    return page


def report(before, after, accepted):
    units = None
    if before is not None and after is not None and math.isfinite(before) and 0 <= after <= before:
        units = before - after
    return {"units": units if units is not None else "не виміряно",
            "units_per_accepted": units/accepted if units is not None and accepted > 0 else None}


def preflight(min_mib, budget, approved, wanted=""):
    """What the server really has. The type of the GPU is read, never promised."""
    if approved is not True or not budget or budget <= 0 or not math.isfinite(budget) or not min_mib or min_mib <= 0:
        return {"stop": "Погодьте матеріали, модель, VRAM і бюджет"}
    try:
        info = subprocess.check_output(["nvidia-smi", "--query-gpu=name,memory.total,memory.free",
                                        "--format=csv,noheader,nounits"], text=True, timeout=5)
        name, total, free = info.strip().splitlines()[0].split(",")
        result = {"gpu": name.strip(), "total_mib": int(total), "free_mib": int(free), "budget_units": budget}
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        return {"stop": "Недоступний GPU. Завдання збережено, спробуйте іншу сесію"}
    if wanted and not any(mark in result["gpu"].casefold() for mark in KNOWN.get(wanted.casefold(), (wanted.casefold(),))):
        result["stop"] = f"Сервер має {result['gpu']}, а погоджено {wanted}"
    elif result["free_mib"] < min_mib:
        result["stop"] = "Недостатньо VRAM"
    return result


def stop_reason(state):
    return state.get("stop", "")


def link(path, limit=24 << 20):
    """A download button for VS Code, where google.colab.files does not work. A big file is taken from the Colab panel."""
    from IPython.display import HTML

    path = Path(path)
    if path.stat().st_size > limit:
        return HTML(f"<p>{path.name}: завантажте з панелі Colab у VS Code, розділ Contents</p>")
    data = base64.b64encode(path.read_bytes()).decode()
    return HTML(f'<a download="{path.name}" href="data:application/octet-stream;base64,{data}">Завантажити {path.name}</a>')
