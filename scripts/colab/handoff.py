"""Build the only folder that may go to Colab. Runs on the PC, opens no connection and sends nothing.

Images are drawn again without EXIF, GPS, comments and paths. Text may hold only public labels. The result is a new
folder with its list, and the list is printed for the owner. Every other file of the farm stays where it is."""
from __future__ import annotations

import argparse
import json
import re
import shutil
import subprocess
import sys
from pathlib import Path

from guard import LIST, Unsafe, digest, inspect
from pack import FORBIDDEN, SAFE, clean, public, references

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
MODES = {"prepare": ("pack.py", "session.py"), "generate": ("pack.py", "session.py", "painter.py", "ledger.py"), "compare": ("pack.py", "experiments.py")}
KEYS = {"approved", "model", "revision", "license", "weights", "gpu", "min_vram_mib", "budget_units", "max_images", "max_minutes",
        "source", "size", "steps", "references", "order", "hard_budget"}


def phrase(value: str) -> str:
    """A description of a drawing. Longer than a label, but still without addresses, paths and keys."""
    if not isinstance(value, str) or not 3 <= len(value) <= 600 or FORBIDDEN.search(value) or "@" in value or "\\" in value:
        raise ValueError("Опис малюнка: до 600 знаків без адрес, шляхів, пошти й ключів")
    return value


def own_secrets(env: Path) -> list[bytes]:
    """Values of the local settings. They are only compared with the folder, never printed or written."""
    if not env.is_file():
        return []
    lines = [line.split("=", 1)[1].strip().strip("\"'") for line in env.read_text(encoding="utf-8", errors="replace").splitlines()
             if "=" in line and not line.lstrip().startswith("#")]
    return [v.encode() for v in lines if len(v) >= 8 and not re.fullmatch(r"[a-z_./:-]+|\d+", v)]


def protected_secrets(env: Path, dest: Path) -> bool:
    """Protected keys open only for the program itself, so it looks through the folder and names no value."""
    if not env.with_name(".env.vault").is_file():
        return False
    core = next((p for p in (env.parent / "bin/factory.exe", ROOT / "bin/factory.exe") if p.is_file()), None)
    if core is None:
        raise Unsafe("Немає factory.exe, тому захищені ключі не звірено. Теку не створено")
    code = subprocess.run([core, "secrets", "find", "--root", env.parent, "--env", env, "--dir", dest], capture_output=True, check=False).returncode
    if code not in (0, 1):
        raise Unsafe("Захищені ключі не вдалося звірити. Теку не створено")
    return code == 1


def order(doc: dict) -> dict:
    """The permission of the owner. A copy without a decision is allowed: the notebook then only rehearses."""
    if set(doc) - KEYS or type(doc.get("approved")) is not bool:
        raise ValueError("У дозволі зайві або відсутні поля")
    for key in ("model", "revision", "license", "gpu", "order"):
        if doc.get(key):
            public(doc[key])
    if type(doc.get("hard_budget", False)) is not bool:
        raise ValueError("hard_budget: так або ні")
    if doc.get("source") and not re.fullmatch(r"[\w.-]{1,60}/[\w.-]{1,90}", doc["source"]):
        raise ValueError("Джерело моделі вказують як автор/назва")
    for name, sha in (doc.get("weights") or {}).items():
        if not re.fullmatch(r"([\w-]+/)?[\w.-]+\.safetensors", name) or ".." in name or not re.fullmatch("[a-f0-9]{64}", sha):
            raise ValueError("Ваги: лише файли safetensors з відбитком SHA-256")
    return doc


def jobs(rows: list) -> list:
    out = []
    for r in rows:
        if set(r) - {"name", "role", "tags", "poses", "prompt", "avoid", "seed", "reference"} or not SAFE.fullmatch(r["name"]):
            raise ValueError("У завданні зайві поля або неприпустима назва")
        if r.get("reference") and not re.fullmatch(r"ref_[a-f0-9]{20}\.png", r["reference"]):
            raise ValueError("Референс вказують назвою очищеної копії")
        out.append(r | {"prompt": phrase(r["prompt"]), "tags": [public(t) for t in r.get("tags", [])], "seed": int(r["seed"])}
                   | ({"avoid": phrase(r["avoid"])} if r.get("avoid") else {}))
    if not 1 <= len(out) <= 192 or len({r["name"].lower() for r in out}) != len(out):
        raise ValueError("Потрібно від 1 до 192 завдань з різними назвами")
    return out


def assemble(mode: str, dest: Path, *, spec: dict | None = None, folder: Path | None = None, refs: list[Path] = (),
             permission: dict | None = None, tasks: list | None = None, pairs: list | None = None, env: Path = ROOT / ".env") -> dict:
    dest = Path(dest)
    if dest.exists():
        raise ValueError("Виберіть нову теку: наявну не змінюємо")
    texts = {}
    try:
        dest.mkdir(parents=True)
        for name in ("guard.py", *MODES[mode]):
            shutil.copyfile(HERE / name, dest / name)
        shutil.copyfile(HERE / f"{mode}.ipynb", dest / f"{mode}.ipynb")
        if mode == "prepare":
            texts["spec.json"] = spec
            (dest / "input").mkdir()
            for f in spec["files"]:
                source = Path(folder) / f["name"]
                if not SAFE.fullmatch(f["name"]) or FORBIDDEN.search(f["name"]) or source.is_symlink() or not source.is_file():
                    raise ValueError("Немає файлу або неприпустима назва")
                (dest / "input" / f["name"]).write_bytes(clean(source.read_bytes(), f["role"] != "illustration")[0])
        elif mode == "generate":
            made = references([Path(p) for p in refs], dest / "references") if refs else []
            tasks = jobs(tasks)
            if any(t.get("reference") and t["reference"] not in {m["name"] for m in made} for t in tasks):
                raise ValueError("Завдання посилається на незатверджений референс")
            texts |= {"approval.json": order(permission) | {"references": [m["sha256"] for m in made]}, "jobs.json": tasks}
        elif pairs is not None:
            texts["pairs.json"] = pairs
        for name, doc in texts.items():
            (dest / name).write_text(json.dumps(doc, ensure_ascii=False, indent=1), encoding="utf-8")
        private = own_secrets(env)
        files = []
        for path in sorted(p for p in dest.rglob("*") if p.is_file()):
            raw = path.read_bytes()
            if any(value in raw for value in private):
                raise Unsafe("У файлі є значення з локальних налаштувань. Теку не створено")
            files.append({"name": path.relative_to(dest).as_posix(), "size": len(raw), "sha256": digest(path)})
        if protected_secrets(Path(env).resolve(), dest.resolve()):
            raise Unsafe("У файлі є захищений ключ. Теку не створено")
        (dest / LIST).write_text(json.dumps({"format": 1, "mode": mode, "files": files}, indent=1), encoding="utf-8")
        inspect(dest, Path("/nowhere"))
    except BaseException:
        shutil.rmtree(dest, ignore_errors=True)
        raise
    return {"folder": dest, "files": files}


def read(path: Path | None):
    return json.loads(path.read_text(encoding="utf-8")) if path else None


def main() -> None:
    sys.stdout.reconfigure(encoding="utf-8")
    cli = argparse.ArgumentParser(description="Тека передачі для Colab. Нічого не надсилає")
    cli.add_argument("mode", choices=MODES)
    cli.add_argument("dest", type=Path, help="нова тека, наприклад temp/colab/pilot-1")
    cli.add_argument("--spec", type=Path, help="опис набору")
    cli.add_argument("--input", type=Path, help="тека з готовими шарами")
    cli.add_argument("--reference", type=Path, action="append", default=[], help="дозволений референс, можна кілька")
    cli.add_argument("--approval", type=Path, help="дозвіл власника")
    cli.add_argument("--jobs", type=Path, help="завдання на малюнки")
    cli.add_argument("--pairs", type=Path, help="розмічені пари для порівняння")
    a = cli.parse_args()
    need = {"prepare": a.spec and a.input, "generate": a.approval and a.jobs, "compare": True}[a.mode]
    if not need:
        cli.error("бракує файлів для цього режиму")
    try:
        got = assemble(a.mode, a.dest, spec=read(a.spec), folder=a.input, refs=a.reference, permission=read(a.approval), tasks=read(a.jobs), pairs=read(a.pairs))
    except (ValueError, KeyError, OSError) as exc:
        sys.exit(f"Теку не створено: {exc}")
    print("Лише ці файли можна передати в Colab:")
    for f in got["files"]:
        print(f"  {f['size']:>10}  {f['name']}")
    print(f"Разом файлів {len(got['files'])}, байт {sum(f['size'] for f in got['files'])}")
    print(f"Готова тека: {got['folder'].resolve()}\nВідкрийте в окремому вікні VS Code теку над нею, потім права кнопка на готовій теці → Upload to Colab")


if __name__ == "__main__":
    main()
