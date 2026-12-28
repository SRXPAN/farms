"""Offline acceptance of the Colab side: the handoff folder, the notebooks, a broken session and the counting.

No network, no GPU, no model. The real run of generate.ipynb is replaced by a fake library, so 0 units are spent."""
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import types
from pathlib import Path
from zipfile import ZipFile

import pytest
from PIL import Image, ImageDraw, PngImagePlugin

ROOT = Path(__file__).resolve().parents[4]
LAB = ROOT / "scripts" / "colab"
sys.path.insert(0, str(LAB))
import experiments
import guard
import handoff
import painter
import session
from pack import batch, local, sha

BOLT = ROOT / "config/mascots/bolt"
SECRET = "control_value_9f2c41"


def read(name):
    return json.loads((LAB / name).read_text(encoding="utf-8"))


@pytest.fixture(autouse=True)
def offline(monkeypatch):
    def refuse(*args, **options):
        raise AssertionError("Network disabled")

    def no_gpu(*args, **options):
        raise FileNotFoundError("nvidia-smi")

    monkeypatch.setattr(socket.socket, "connect", refuse)
    monkeypatch.setattr("subprocess.check_output", no_gpu)


@pytest.fixture
def env(tmp_path):
    path = tmp_path / "settings"
    path.write_text(f"LLM_KEY={SECRET}\nPROXY_URL='{SECRET}_proxy'\nUI=1\n", encoding="utf-8")
    return path


def play(folder, name, monkeypatch, change=()):
    """Run a notebook the way a kernel does: only the first cell may find its folder."""
    monkeypatch.chdir(folder.parent)
    monkeypatch.setattr(sys, "path", [str(LAB), *sys.path])
    monkeypatch.setitem(sys.modules, "IPython", types.ModuleType("IPython"))
    shown = types.ModuleType("IPython.display")
    shown.HTML = str
    monkeypatch.setitem(sys.modules, "IPython.display", shown)
    ns = {"display": lambda _: None}
    for cell in json.loads((folder / name).read_text(encoding="utf-8"))["cells"]:
        if cell["cell_type"] == "code":
            text = "".join(cell["source"])
            for old, new in change:
                text = text.replace(old, new)
            exec(text, ns)  # noqa: S102 - the notebooks of this repository
    return ns


def photo(path):
    meta = PngImagePlugin.PngInfo()
    meta.add_text("GPS", SECRET)
    img = Image.new("RGB", (900, 600), "#8a4")
    exif = img.getexif()
    exif[0x010E] = SECRET
    img.save(path, pnginfo=meta, exif=exif)
    return path


def test_notebooks_are_clean_and_portable():
    for name in ("prepare", "generate", "compare"):
        doc = read(f"{name}.ipynb")
        assert doc["nbformat"] == 4 and doc["metadata"]["kernelspec"]["name"] == "python3"
        ids = [c["id"] for c in doc["cells"]]
        assert len(set(ids)) == len(ids)
        code = [c for c in doc["cells"] if c["cell_type"] == "code"]
        assert all(c["outputs"] == [] and c["execution_count"] is None for c in code)
        text = "\n".join("".join(c["source"]) for c in code)
        assert "from guard import inspect" in "".join(code[0]["source"])  # nothing runs before the check
        assert not re.search(r"google\.colab|drive\.mount|userdata|!pip|%pip|farms|SRX", text)
    assert read("approval.example.json")["approved"] is False


def test_the_folder_holds_only_what_was_shown(tmp_path, env):
    source = tmp_path / "bolt"
    shutil.copytree(BOLT, source)
    meta = PngImagePlugin.PngInfo()
    meta.add_text("Comment", SECRET)
    with Image.open(source / "head.png") as head:
        head.load()
        head.save(source / "head.png", pnginfo=meta)
    for stray in (".env", "factory.db", "cookies.json"):
        (source / stray).write_text(SECRET)
    got = handoff.assemble("prepare", tmp_path / "go", spec=read("example.json"), folder=source, env=env)
    names = {p.relative_to(got["folder"]).as_posix() for p in got["folder"].rglob("*") if p.is_file()}
    assert names == {f["name"] for f in got["files"]} | {"handoff.json"}
    assert not any(SECRET.encode() in p.read_bytes() for p in got["folder"].rglob("*") if p.is_file())
    assert str(tmp_path) not in (got["folder"] / "handoff.json").read_text(encoding="utf-8")
    with pytest.raises(ValueError, match="нову теку"):
        handoff.assemble("compare", got["folder"], env=env)
    spec = read("example.json")
    spec["origin"]["note"] = SECRET  # a hidden field of the description
    with pytest.raises(guard.Unsafe):
        handoff.assemble("prepare", tmp_path / "leak", spec=spec, folder=source, env=env)
    assert not (tmp_path / "leak").exists()
    with pytest.raises((ValueError, KeyError)):
        handoff.assemble("prepare", tmp_path / "bad", spec=read("invalid.json"), folder=source, env=env)
    assert not (tmp_path / "bad").exists()


@pytest.mark.skipif(os.name != "nt" or not (ROOT / "bin/factory.exe").is_file(), reason="потрібні Windows і зібране ядро")
def test_protected_keys_stay_at_home(tmp_path):
    """Once the keys are protected, the settings no longer show them: the program itself looks through the folder."""
    farm = tmp_path / "farm"
    farm.mkdir()
    env = farm / ".env"
    env.write_text("PEXELS_API_KEY=" + SECRET + "\n", encoding="utf-8")
    subprocess.run([ROOT / "bin/factory.exe", "secrets", "protect", "--root", farm], check=True, capture_output=True)
    assert SECRET not in env.read_text(encoding="utf-8")
    handoff.assemble("prepare", tmp_path / "go", spec=(spec := read("example.json")), folder=BOLT, env=env)
    spec["origin"]["note"] = SECRET
    with pytest.raises(guard.Unsafe, match="захищений ключ"):
        handoff.assemble("prepare", tmp_path / "leak", spec=spec, folder=BOLT, env=env)
    assert not (tmp_path / "leak").exists()


def test_references_lose_everything_but_the_picture(tmp_path, env):
    ref = photo(tmp_path / "Private person.png")
    tasks = read("jobs.example.json")
    got = handoff.assemble("generate", tmp_path / "go", refs=[ref], permission=read("approval.example.json"), tasks=tasks, env=env)
    [kept] = [f["name"] for f in got["files"] if f["name"].startswith("references/")]
    raw = (got["folder"] / kept).read_bytes()
    assert SECRET.encode() not in raw and "person" not in kept.lower()
    assert json.loads((got["folder"] / "approval.json").read_text())["references"] == [sha(raw)]
    for bad in ({"prompt": "see C:\\Users\\me"}, {"prompt": "https://example.com/a"}, {"prompt": "mail me@example.com"},
                {"reference": "ref_" + "0" * 20 + ".png"}, {"note": "x"}):
        with pytest.raises(ValueError):
            handoff.assemble("generate", tmp_path / "no", refs=[ref], permission=read("approval.example.json"), tasks=[tasks[0] | bad], env=env)
        assert not (tmp_path / "no").exists()


@pytest.mark.parametrize("stray", [".env", "factory.db", "factory.db-wal", "proxies.json", "cookies.sqlite", "cookies.txt", "notes.md", "checkpoints/.env"])
def test_a_stray_file_stops_the_notebook(tmp_path, env, stray, monkeypatch):
    got = handoff.assemble("compare", tmp_path / "go", env=env)
    path = got["folder"] / stray
    path.parent.mkdir(exist_ok=True)
    path.write_text(SECRET)
    with pytest.raises(guard.Unsafe) as err:
        play(got["folder"], "compare.ipynb", monkeypatch)
    assert SECRET not in str(err.value)


def test_the_server_around_the_folder(tmp_path, env):
    server = tmp_path / "content"
    server.mkdir()
    (server / "sample_data").mkdir()
    folder = handoff.assemble("compare", server / "go", env=env)["folder"]
    assert guard.inspect(folder, server)["place"] == "Colab"
    (server / "farms").mkdir()  # the whole workspace was uploaded as well
    (server / "farms" / ".env").write_text(SECRET)
    with pytest.raises(guard.Unsafe, match="зайве"):
        guard.inspect(folder, server)
    shutil.rmtree(server / "farms")
    (server / "drive").mkdir()
    with pytest.raises(guard.Unsafe, match="Диск"):
        guard.inspect(folder, server)
    (server / "drive").rmdir()
    (folder / "pack.py").write_text("print()")
    with pytest.raises(guard.Unsafe, match="змінено"):
        guard.inspect(folder, server)


def test_prepare_notebook_makes_a_pack(tmp_path, env, monkeypatch):
    got = handoff.assemble("prepare", tmp_path / "go", spec=read("example.json"), folder=BOLT, env=env)
    ns = play(got["folder"], "prepare.ipynb", monkeypatch)
    with ZipFile(got["folder"] / "result.zip") as z:
        assert set(z.namelist()) == {"pack.json", *ns["files"]}
    spec = ns["spec"]
    spec["origin"]["proof"] = "private_token"
    with pytest.raises(ValueError):
        local(spec, got["folder"] / "input", tmp_path / "no.zip")
    guard.inspect(got["folder"], Path("/nowhere"))  # its own results do not stop the next run


def test_rehearsal_never_looks_like_a_result(tmp_path, env, monkeypatch):
    got = handoff.assemble("generate", tmp_path / "go", permission=read("approval.example.json"), tasks=read("jobs.example.json"), env=env)
    ns = play(got["folder"], "generate.ipynb", monkeypatch)
    assert not ns["real"] and ns["summary"]["units"] == "не виміряно" and ns["summary"]["mode"] == "rehearsal"
    with ZipFile(got["folder"] / "drafts.zip") as z:
        doc = json.loads(z.read("drafts.json"))
    assert doc["rehearsal"] and doc["model"] is None and len(doc["files"]) == 3
    # A new session gets the ready drawings from one file and draws nothing again.
    shutil.rmtree(got["folder"] / "checkpoints")
    calls = []
    monkeypatch.setattr(painter, "rehearse", lambda job: calls.append(job))
    ns = play(got["folder"], "generate.ipynb", monkeypatch)
    assert len(ns["done"]) == 3 and not calls


def approval(**values):
    return read("approval.example.json") | {"approved": True, "source": "artist/model", "model": "Test Model", "revision": "a" * 40, "license": "apache-2.0",
                                            "weights": {"unet/model.safetensors": sha(b"weights")}, "gpu": "G4", "min_vram_mib": 1000, "budget_units": 5,
                                            "max_images": 2, "max_minutes": 1} | values


def gpu(monkeypatch, line):
    monkeypatch.setattr("subprocess.check_output", lambda *a, **k: line)


def test_nothing_starts_without_a_decision(monkeypatch):
    for key in ("model", "revision", "license", "source", "weights", "min_vram_mib", "budget_units", "max_images", "max_minutes"):
        assert key in painter.ready(approval(**{key: 0}))
    assert painter.ready(approval(approved="yes")) and painter.ready(approval(revision="main")) and not painter.ready(approval())
    assert "stop" in session.preflight(1000, 5, True)  # no GPU: the request is refused, the tasks stay
    gpu(monkeypatch, "Tesla T4, 15360, 15000")
    assert "погоджено G4" in session.preflight(1000, 5, True, "G4")["stop"] and "stop" not in session.preflight(1000, 5, True, "T4")
    gpu(monkeypatch, "NVIDIA RTX PRO 6000 Blackwell Server Edition, 97887, 97000")
    assert "stop" not in session.preflight(1000, 5, True, "G4") and "VRAM" in session.preflight(99000, 5, True, "G4")["stop"]
    for bad in (float("nan"), 0, None):
        assert "stop" in session.preflight(1000, bad, True, "G4")
    with pytest.raises(ValueError, match="дозволу"):
        painter.model(approval(approved=False), Path())
    with pytest.raises(ValueError):
        handoff.order(approval(token="x"))
    with pytest.raises(ValueError):
        handoff.order(approval(weights={"model.bin": sha(b"")}))


def test_a_real_run_uses_only_the_approved_model(tmp_path, env, monkeypatch):
    """The library is a stand-in. It proves the order of the steps, not the drawing of a real model."""
    asked = []

    def download(repo, **options):
        asked.append((repo, options["revision"], options["token"]))
        path = Path(options["local_dir"]) / "unet"
        path.mkdir(parents=True, exist_ok=True)
        (path / "model.safetensors").write_bytes(weights)
        (path.parent / "model_index.json").write_text('{"_class_name": "StableDiffusionXLPipeline"}')
        return options["local_dir"]

    class Pipe:
        @classmethod
        def from_pretrained(cls, home, **options):
            assert options["use_safetensors"] and options["local_files_only"] and "trust_remote_code" not in options
            return cls()

        def to(self, _):
            return self

        def __call__(self, **options):
            asked.append(options["prompt"])
            img = Image.new("RGB", (512, 512), "#12e012")
            ImageDraw.Draw(img).ellipse((120, 120, 390, 390), fill="#eeeeee", outline="black", width=8)
            return types.SimpleNamespace(images=[img])

    class Generator:
        def __init__(self, _):
            pass

        def manual_seed(self, seed):
            return seed

    hub, torch, diffusers = (types.ModuleType(n) for n in ("huggingface_hub", "torch", "diffusers"))
    hub.snapshot_download = download
    torch.float16, torch.Generator = "half", Generator
    diffusers.AutoPipelineForText2Image, diffusers.AutoPipelineForImage2Image = Pipe, type("Other", (Pipe,), {})
    for m in (hub, torch, diffusers):
        monkeypatch.setitem(sys.modules, m.__name__, m)
    gpu(monkeypatch, "NVIDIA RTX PRO 6000, 97887, 97000")
    monkeypatch.setattr(painter.model, "__defaults__", (tmp_path / "model",))
    got = handoff.assemble("generate", tmp_path / "go", permission=approval(), tasks=read("jobs.example.json"), env=env)
    weights = b"other weights"
    with pytest.raises(ValueError, match="SHA-256"):
        painter.model(approval(), got["folder"])
    weights = b"weights"
    with pytest.raises(SystemExit, match="before"):
        play(got["folder"], "generate.ipynb", monkeypatch)
    spent = [("before = None", "before = 9.5"), ("fresh = None", "fresh = True"), ("after = None", "after = 8.5"), ("accepted = None", "accepted = 2")]
    ns = play(got["folder"], "generate.ipynb", monkeypatch, spent)
    assert ns["real"] and len(ns["done"]) == 2 and ns["summary"]["units_per_accepted"] == 0.5  # the batch keeps its limit
    assert {a for a in asked if isinstance(a, tuple)} == {("artist/model", "a" * 40, False)}
    with ZipFile(got["folder"] / "drafts.zip") as z:
        doc = json.loads(z.read("drafts.json"))
    assert doc["model"] == "Test Model" and doc["files"][0]["params_sha256"] and not doc["rehearsal"]
    with Image.open(ns["done"]["smile_soft.png"]) as img:
        assert img.size == (640, 760) and img.getpixel((5, 755))[3] == 0 and img.getpixel((320, 500))[3] == 255
    ns = play(got["folder"], "generate.ipynb", monkeypatch, spent)
    assert len(ns["done"]) == 2 and sum(isinstance(a, str) for a in asked) == 2  # the order allows two, however often it is started
    with pytest.raises(ValueError, match="погоджену"):
        painter.paint(ns["rows"], ns["order"], None, tmp_path, limit=9, seconds=1, real=True)


def test_klein_keeps_the_character_by_a_reference(tmp_path, env, monkeypatch):
    asked = []

    class Klein:
        @classmethod
        def from_pretrained(cls, home, **options):
            assert options["torch_dtype"] == "brain" and options["use_safetensors"] and options["local_files_only"]
            return cls()

        def to(self, _):
            return self

        def __call__(self, **options):
            assert "negative_prompt" not in options and options["guidance_scale"] == 1.0
            asked.append((options["num_inference_steps"], options.get("image") and options["image"].mode))
            return types.SimpleNamespace(images=[Image.new("RGB", (64, 64), "#8a4")])

    torch, diffusers = types.ModuleType("torch"), types.ModuleType("diffusers")
    torch.bfloat16, torch.Generator = "brain", lambda _: types.SimpleNamespace(manual_seed=lambda seed: seed)
    diffusers.Flux2KleinPipeline = Klein
    for m in (torch, diffusers):
        monkeypatch.setitem(sys.modules, m.__name__, m)
    gpu(monkeypatch, "NVIDIA A100-SXM4-40GB, 40960, 40500")
    home = tmp_path / "model"
    home.mkdir()
    (home / "model_index.json").write_text('{"_class_name": "Flux2KleinPipeline"}')
    monkeypatch.setattr(painter, "fetch", lambda order, place: home)
    task = {"name": "wave.png", "role": "illustration", "prompt": "the same dragon waves", "seed": 7}
    ref = photo(tmp_path / "look.png")
    first = handoff.assemble("generate", tmp_path / "one", permission=approval(gpu="A100", steps=4), tasks=[task], refs=[ref], env=env)["folder"]
    name = next((first / "references").glob("*.png")).name
    run, _ = painter.model(approval(gpu="A100", steps=4), first)
    assert run(task) and run(task | {"reference": name}) and asked == [(4, None), (4, "RGB")]


def test_a_broken_session_repeats_only_the_missing(tmp_path):
    calls = []

    def run(name):
        calls.append(name)
        if len(calls) == 2:
            raise TimeoutError
        return name.encode()

    def resume():
        return batch(["a.png", "b.png"], tmp_path, run, 2, 20, job="fixture")

    with pytest.raises(TimeoutError):
        resume()
    assert len(resume()) == 2 and calls == ["a.png", "b.png", "b.png"]
    bad = tmp_path / "checkpoints.zip"
    with ZipFile(bad, "w") as z:
        z.writestr("../../evil.png", b"x")
    with pytest.raises(ValueError):
        painter.restore(bad, tmp_path / "checkpoints")
    assert not list(tmp_path.parent.glob("**/evil.png"))


def test_units_and_the_price_of_a_result():
    assert session.report(None, None, 2)["units_per_accepted"] is None and session.report(None, 5, 2)["units"] == "не виміряно"
    assert session.report(8, 6, 0)["units_per_accepted"] is None and session.report(8, 6, 2)["units_per_accepted"] == 1
    assert session.report(6, 8, 1)["units"] == "не виміряно"  # the balance has grown: a purchase, not a price


def test_paired_metrics():
    rows = experiments.sample()
    out = experiments.compare(rows)
    assert all(v["sample_complete"] for v in out.values())
    assert out["script"]["local"]["wins"] == 12 and out["vision"]["candidate"]["false_place"] == 30
    assert out["speech"]["candidate"]["wer"] == 0.5 and out["speech"]["candidate"]["boundary_mae_ms"] == 30
    assert out["speech"]["candidate"]["units_per_accepted"] is None and out["speech"]["local"]["seconds_each"] == 3
    assert all("невизначена" in v["text"] for v in experiments.advice(out).values())
    rows[0]["candidate"].update(error=True, units=2)
    part = experiments.compare(rows[:1])
    assert part["vision"]["candidate"]["failed"] == 1 and part["vision"]["candidate"]["units_per_accepted"] is None
    assert "неповна" in experiments.advice(part)["vision"]["text"]
    for r in rows:
        r["candidate"] |= {"accepted": True, "units": 0.5, "error": None, "first": 1}
    text = experiments.advice(experiments.compare(rows))
    assert text["vision"]["text"] == "Локальний шлях не гірший"  # equal quality does not pay for the cloud
    for r in rows[:15]:
        r["local"]["first"] = 2
    assert "0.50" in experiments.advice(experiments.compare(rows))["vision"]["text"]


def test_measured_trials_and_blind_pairs(tmp_path, env, monkeypatch):
    good = experiments.trial("v1", lambda: {"accepted": True, "first": 1}, units=1)
    lost = experiments.trial("v1", lambda: 1 / 0)
    assert good["accepted"] and good["compute_s"] >= 0 and lost["error"] == "ZeroDivisionError" and "accepted" not in lost
    seen = {experiments.blind(str(i), {"local": "L", "candidate": "C"})[0]["A"] for i in range(20)}
    text, key = experiments.blind("x", {"local": "L", "candidate": "C"})
    assert seen == {"L", "C"} and text[key["local"]] == "L" and set(key.values()) == {"A", "B"}
    got = handoff.assemble("compare", tmp_path / "go", env=env)
    ns = play(got["folder"], "compare.ipynb", monkeypatch)
    assert ns["result"]["vision"]["local"]["samples"] == 30 and json.loads((got["folder"] / "report.json").read_text())["made_up"]
