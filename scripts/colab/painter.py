"""Drafts for an artist. A rehearsal draws plain shapes without a model. A real run needs the decision of the owner.

Nothing here logs in, accepts terms, buys units or picks another model. The libraries of the model are imported only
after every check has passed."""
from __future__ import annotations

import colorsys
import hashlib
import json
from datetime import date
from io import BytesIO
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile

import ledger as book
from pack import SAFE, batch, sha
from PIL import Image, ImageChops, ImageDraw
from session import preflight, stop_reason

NOTEBOOK = "generate.ipynb v2"
CANVAS = (640, 760)


def rehearse(job: dict) -> bytes:
    """A numbered shape. It shows the whole path of a file and is never taken for a drawing."""
    layer = job["role"] != "illustration"
    img = Image.new("RGBA", CANVAS if layer else (1080, 1080), (0, 0, 0, 0) if layer else (236, 236, 240, 255))
    pen, shade = ImageDraw.Draw(img), int(sha(job["name"].encode())[:6], 16)
    ink = tuple(int(c * 255) for c in colorsys.hsv_to_rgb((shade % 360) / 360, 0.5, 0.75))
    pen.ellipse((170, 230, 470, 530), fill=(*ink, 255))
    pen.text((190, 370), job["name"][:32], fill=(20, 20, 24, 255))
    out = BytesIO()
    img.save(out, format="PNG")
    return out.getvalue()


def cutout(img: Image.Image, reach: int = 38) -> Image.Image:
    """Take away the plain background that touches the edges. The figure keeps its own light areas."""
    rgb = img.convert("RGB")
    mark, w, h = (255, 0, 255), *rgb.size
    flood = rgb.copy()
    for spot in ((0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1), (w // 2, 0)):
        ImageDraw.floodfill(flood, spot, mark, thresh=reach)
    same = ImageChops.difference(flood, Image.new("RGB", rgb.size, mark)).convert("L").point(lambda v: 0 if v == 0 else 255)
    out = rgb.convert("RGBA")
    out.putalpha(same)
    return out


def fit(img: Image.Image) -> Image.Image:
    """Put a drawing on the canvas of the character without stretching it."""
    img = img.copy()
    img.thumbnail(CANVAS)
    page = Image.new("RGBA", CANVAS, (0, 0, 0, 0))
    page.alpha_composite(img.convert("RGBA"), ((CANVAS[0] - img.width) // 2, CANVAS[1] - img.height))
    return page


def ready(order: dict) -> str:
    """Why a real run may not start. Empty when the owner has decided everything."""
    if order.get("approved") is not True:
        return "Немає дозволу власника на модель, матеріали, GPU і бюджет"
    for key in ("model", "revision", "license", "source", "weights", "min_vram_mib", "budget_units", "max_images", "max_minutes"):
        if not order.get(key):
            return f"У дозволі не заповнено {key}"
    if len(str(order["revision"])) != 40:
        return "Потрібна точна ревізія моделі: 40 знаків"
    if order.get("hard_budget"):
        return "Замовлення вимагає жорсткої грошової межі, а Colab її не має. Приберіть цю вимогу або не запускайте"
    return ""


def fetch(order: dict, place: Path) -> Path:
    """The approved files of the approved revision only. A model behind a consent form stops here: the owner decides."""
    from huggingface_hub import snapshot_download

    home = Path(snapshot_download(order["source"], revision=order["revision"], local_dir=str(place), token=False,
                                  allow_patterns=[*order["weights"], "*.json", "*/*.json", "*/*.txt", "*/*.jinja", "*/*.model"]))
    for name, want in order["weights"].items():
        with (home / name).open("rb") as f:
            if hashlib.file_digest(f, "sha256").hexdigest() != want:
                raise ValueError(f"SHA-256 ваг не збігається: {name}")
    return home


def finish(img: Image.Image, job: dict) -> bytes:
    out = BytesIO()
    (img.convert("RGB") if job["role"] == "illustration" else fit(cutout(img))).save(out, format="PNG")
    return out.getvalue()


def klein(order: dict, folder: Path, home: Path):
    """FLUX.2 klein draws and edits with one pipeline, so a reference keeps the character. It has no list of things to avoid."""
    import torch
    from diffusers import Flux2KleinPipeline

    pipe = Flux2KleinPipeline.from_pretrained(str(home), torch_dtype=torch.bfloat16, use_safetensors=True, local_files_only=True).to("cuda")
    size = int(order.get("size") or 1024)

    def run(job: dict) -> bytes:
        extra = {}
        if job.get("reference"):
            with Image.open(folder / "references" / job["reference"]) as ref:
                extra["image"] = ref.convert("RGB")
        img = pipe(prompt=job["prompt"], width=size, height=size, guidance_scale=1.0, num_inference_steps=int(order.get("steps") or 4),
                   generator=torch.Generator("cuda").manual_seed(job["seed"]), **extra).images[0]
        return finish(img, job)

    return run


def model(order: dict, folder: Path, place: Path = Path("/tmp/farm-model")):  # beside the folder its "tokenizer" would stop the guard
    """The painter of a real run. Weights are safetensors, code from the model repository is never executed."""
    if why := ready(order):
        raise ValueError(why)
    state = preflight(order["min_vram_mib"], order["budget_units"], order["approved"], order.get("gpu", ""))
    if why := stop_reason(state):
        raise ValueError(why)
    home = fetch(order, place)
    if json.loads((home / "model_index.json").read_text(encoding="utf-8")).get("_class_name") == "Flux2KleinPipeline":
        return klein(order, folder, home), state
    import torch
    from diffusers import AutoPipelineForImage2Image, AutoPipelineForText2Image

    options = {"torch_dtype": torch.float16, "use_safetensors": True, "local_files_only": True}
    pipes, size = {}, int(order.get("size") or 1024)

    def run(job: dict) -> bytes:
        kind = AutoPipelineForImage2Image if job.get("reference") else AutoPipelineForText2Image
        if kind not in pipes:
            pipes[kind] = kind.from_pretrained(str(home), **options).to("cuda")
        extra = {"width": size, "height": size}
        if job.get("reference"):
            with Image.open(folder / "references" / job["reference"]) as ref:
                extra = {"image": ref.convert("RGB").resize((size, size))}
        img = pipes[kind](prompt=job["prompt"], negative_prompt=job.get("avoid") or None, num_inference_steps=int(order.get("steps") or 30),
                          generator=torch.Generator("cuda").manual_seed(job["seed"]), **extra).images[0]
        return finish(img, job)

    return run, state


def paint(rows: list, order: dict, run, folder: Path, *, limit: int, seconds: int, real: bool, spent=None, again: tuple = ()) -> dict:
    """One small batch. Ready drawings are kept. A name with a lost result is asked again only when the owner lists it."""
    by = {r["name"]: r for r in rows}
    if real and limit > order["max_images"]:
        raise ValueError("Партія більша за погоджену кількість")
    job = json.dumps([NOTEBOOK, real, rows, {k: order.get(k) for k in ("model", "revision", "weights", "size", "steps")}], sort_keys=True)
    if not real:
        return batch(by, folder, lambda name: run(by[name]), limit, seconds, job=job)
    if spent is None:
        raise ValueError("Справжній запуск потребує журналу замовлення")
    with spent:
        return batch(by, folder, lambda name: run(by[name]), limit, seconds, job=job, ledger=spent, again=again)


def drafts(rows: list, order: dict, done: dict, dest: Path, *, real: bool) -> dict:
    """Drawings with their origin. The artist cleans them on the PC, only then pack.py makes a pack for the farm."""
    files = []
    for r in rows:
        if r["name"] in done:
            params = {k: r.get(k) for k in ("prompt", "avoid", "seed", "reference")} | {k: order.get(k) for k in ("size", "steps")}
            files.append({"name": r["name"], "role": r["role"], "tags": r.get("tags", []), "poses": r.get("poses", []), "seed": r["seed"],
                          "sha256": sha(done[r["name"]].read_bytes()), "params_sha256": sha(json.dumps(params, sort_keys=True).encode())})
    doc = {"rehearsal": not real, "date": date.today().isoformat(), "notebook": NOTEBOOK, "references": order.get("references", []),
           "model": order.get("model") if real else None, "revision": order.get("revision") if real else None,
           "license": order.get("license") if real else None, "files": files}
    tmp = dest.with_suffix(".zip.part")
    with ZipFile(tmp, "w", ZIP_DEFLATED) as z:
        z.writestr("drafts.json", json.dumps(doc, ensure_ascii=False, indent=1))
        for f in files:
            z.write(done[f["name"]], f["name"])
    tmp.replace(dest)
    return doc


def keep(folder: Path, dest: Path) -> int:
    """Ready drawings in one file, to carry them into a new session."""
    names = [p for p in sorted(folder.glob("*/*")) if p.suffix in (".png", ".sha256")]
    record = folder / book.NAME
    tmp = dest.with_suffix(".zip.part")
    with ZipFile(tmp, "w", ZIP_DEFLATED) as z:
        for p in names:
            z.write(p, f"{p.parent.name}/{p.name}")
        if record.is_file():
            z.write(record, book.NAME)
    tmp.replace(dest)
    return sum(p.suffix == ".png" for p in names)


def restore(source: Path, folder: Path) -> int:
    """Take the drawings of a broken session. A name outside the rules stops the whole file."""
    if not source.is_file():
        return 0
    count = 0
    with ZipFile(source) as z:
        for f in z.infolist():
            if f.filename == book.NAME and f.file_size <= book.MAX:
                book.merge(folder / book.NAME, z.read(f))
                continue
            job, _, name = f.filename.partition("/")
            stem = name.removesuffix(".sha256").removesuffix(".png") + ".png"
            if len(job) != 24 or set(job) - set("0123456789abcdef") or not SAFE.fullmatch(stem) or f.file_size > 12 << 20:
                raise ValueError("Файл контрольних точок пошкоджено")
            path = folder / job / name
            if not path.exists():
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(z.read(f))
                count += name.endswith(".png")
    return count
