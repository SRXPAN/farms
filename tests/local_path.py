"""The one local path of release step R0.3: own MP4 files -> script -> Piper -> FFmpeg -> checked MP4 (docs/specs/distribution.md).

  local_path.py [--without clip,fastembed,exiftool] [--keep temp/local_path] [--check]
  local_path.py --installed <data folder> --exe <factory.exe>     a farm made by "factory setup", with its own Python

The farm gets only the parts named in PARTS, its own copy of factory.exe and a system PATH, so a part that is missing
from the list shows up as a failure and not as a tool of this PC. The script comes from the stand-in model of the pilot:
the product cannot write a video from the author's own text yet. The adapters keep the environments of this checkout,
only --installed proves the ones a buyer gets. No network service is asked and nothing is published.
Run it with the interpreter of adapters/renderer/ffmpeg_stable_ts.
"""

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import pilot_clips
from editorial_pilot import Client, topics
from pilot_model import Model
from workbench_farm import BASE, database

TOPIC = "R3"  # eight scenes, a picture in each one, invented story: no research and no drawn host
VOICE = "uk_UA-ukrainian_tts-medium"
# name -> what the farm receives. Adapters bring their code here, their Python packages are counted separately.
PARTS = {
    "ffmpeg": ["tools/ffmpeg/ffmpeg.exe"],
    "ffprobe": ["tools/ffmpeg/ffprobe.exe"],
    "exiftool": ["tools/exiftool"],
    "voice": [f"tools/models/piper/{VOICE}.onnx", f"tools/models/piper/{VOICE}.onnx.json"],
    "fonts": ["data/assets/fonts"],
    "clip": ["tools/models/clip"],
    "fastembed": ["tools/models/fastembed"],
    "footage_scout": ["adapters/ingestion/footage_scout"],
    "tts": ["adapters/mutator/tts"],
    "renderer": ["adapters/renderer/ffmpeg_stable_ts"],
    "semantic_embed": ["adapters/ingestion/semantic_embed"],
}
SKIP = shutil.ignore_patterns(".venv", "__pycache__", "tests", ".pytest_cache", ".ruff_cache")


def weight(path: Path) -> int:
    return path.stat().st_size if path.is_file() else sum(f.stat().st_size for f in path.rglob("*") if f.is_file())


def link(src: str, dst: str) -> None:
    try:
        os.link(src, dst)
    except OSError:  # another disk
        shutil.copyfile(src, dst)


def stage(root: Path, without: set) -> dict:
    sizes = {}
    shutil.copytree(BASE / "config", root / "config")
    shutil.copyfile(BASE / ".env.example", root / ".env")
    shutil.copyfile(BASE / "bin/factory.exe", root / "factory.exe")
    (root / "tools").mkdir()  # without it the core looks for tools near its own file
    for name, items in PARTS.items():
        if name in without:
            continue
        for item in items:
            src, dst = BASE / item, root / item
            dst.parent.mkdir(parents=True, exist_ok=True)
            if src.is_file():
                link(str(src), str(dst))
            else:
                shutil.copytree(src, dst, ignore=SKIP, copy_function=link)
        sizes[name] = sum(weight(root / i) for i in items)
        if items[0].startswith("adapters/"):
            sizes[name] += weight(BASE / items[0] / ".venv")
            manifest = root / items[0] / "adapter.json"
            data = json.loads(manifest.read_text(encoding="utf8"))
            data["entry_command"] = [str(BASE / items[0] / ".venv/Scripts/python.exe"), "main.py"]
            manifest.unlink()  # a hard link: the file of the checkout must stay as it is
            manifest.write_text(json.dumps(data), encoding="utf8")
            (root / items[0] / ".venv").mkdir()  # the core only looks whether the adapter is installed
    return sizes


def clean_env(root: Path, model: Model) -> dict:
    """Nothing of the developer's environment except what Windows itself needs."""
    home = root / "home"
    (home / "temp").mkdir(parents=True, exist_ok=True)
    windows = os.environ["SystemRoot"]
    return {
        "SystemRoot": windows, "SystemDrive": os.environ["SystemDrive"], "ComSpec": f"{windows}\\System32\\cmd.exe", "PATHEXT": ".COM;.EXE;.BAT;.CMD",
        "PATH": f"{windows}\\System32;{windows}", "TEMP": str(home / "temp"), "TMP": str(home / "temp"), "USERPROFILE": str(home), "LOCALAPPDATA": str(home), "APPDATA": str(home),
        "LLM_PROVIDER": "lmstudio", "LLM_BASE_URL": model.url, "LLM_MODEL": "prepared", "TTS_PROVIDER": "local", "HARDWARE_DEVICE": "cpu", "FFMPEG_ENCODER": "libx264",
    }  # fmt: skip


def upload(api: Client, topic_id: str, file: Path, title: str) -> dict:
    mark = uuid.uuid4().hex
    body = b"".join([
        f'--{mark}\r\nContent-Disposition: form-data; name="own"\r\n\r\ntrue\r\n'.encode(),
        f'--{mark}\r\nContent-Disposition: form-data; name="file"; filename="{title}.mp4"\r\nContent-Type: video/mp4\r\n\r\n'.encode(),
        file.read_bytes(), f"\r\n--{mark}--\r\n".encode(),
    ])  # fmt: skip
    head = {"X-Factory-UI": "1", "Origin": api.url, "Content-Type": f"multipart/form-data; boundary={mark}"}
    try:
        with urllib.request.urlopen(urllib.request.Request(f"{api.url}/api/topics/{topic_id}/shots/upload", body, head), timeout=180) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        return {"http": e.code, **json.loads(e.read() or b"{}")}


def confirm(api: Client, root: Path, out: dict) -> bool:
    """The author looks at the scenes the program is not sure about, takes the clip of the scene and starts the montage."""
    with database(root) as db:
        row = db.execute("SELECT id,script_json FROM variants ORDER BY created_at DESC LIMIT 1").fetchone()
        shots = dict(db.execute("SELECT source_title,id FROM topic_shots"))
    if not row:
        return False
    asked, revision = [], ""
    for n, scene in enumerate(json.loads(row[1])["scenes"], 1):
        if (scene.get("pick") or {}).get("state") == "ok":
            continue
        view = api.call("GET", f"/api/studio/script/footage?variant={row[0]}&scene={n}")
        order = {"variant_id": row[0], "revision": view.get("revision", ""), "scene": n, "shot_id": shots[scene["visual"]], "own": False}
        asked.append((n, api.call("PUT", "/api/studio/script/footage", order).get("error", "confirmed")))
        revision = api.call("GET", f"/api/studio/script/footage?variant={row[0]}&scene={n}").get("revision", "")
    out["author_confirms"] = asked
    if asked:
        out["approve"] = api.call("POST", "/api/studio/script/approve", {"variant_id": row[0], "revision": revision}).get("error") or "started"
    return bool(asked)


def make(api: Client, root: Path, topic: dict, clips: list, out: dict) -> None:
    new = {"name": "Мій канал", "slug": "local", "market_country": "UA", "niche": "Історії", "language": "uk-UA"}
    brand = api.call("POST", "/api/brands", new)["id"]
    api.call("PUT", f"/api/brands/{brand}/qc-retry", {"enabled": True})
    made = api.call("POST", "/api/topics", {"brand_id": brand, "query": topic["topic"], "modifiers": []})["id"]
    began = time.monotonic()
    answers = [upload(api, made, file, title) for title, file in clips]
    out["import_sec"] = round(time.monotonic() - began, 1)
    if bad := [a for a in answers if "id" not in a]:
        out["stop"] = ("import", bad[0])
        return
    order = {"count": 1, "draft": False, "genre": topic["genre"], "duration_preset": "by_content", "show_style": topic["show"]}
    began = time.monotonic()
    started = api.call("POST", f"/api/topics/{made}/generate", order)
    state = api.idle()
    if confirm(api, root, out):
        state = api.idle()
    out["make_sec"] = round(time.monotonic() - began, 1)
    with database(root) as db:
        row = db.execute("SELECT status,qc_status,qc_report,error_reason,video_path,render_manifest FROM variants ORDER BY created_at DESC LIMIT 1").fetchone()
        out["publications"], out["paid"] = (db.execute(q).fetchone()[0] for q in ("SELECT count(*) FROM publications", "SELECT coalesce(sum(cost_micro),0) FROM llm_usage"))
    if not row or not row[4] or not Path(row[4]).is_file():
        out["stop"] = ("video", (row and row[3]) or state.get("error") or started)
        return
    out |= {"status": row[0], "qc": row[1], "voice": json.loads(row[5] or "{}").get("voice"), "file": row[4]}
    if row[1] != "PASSED":
        out["stop"] = ("qc", json.loads(row[2] or "{}").get("reasons") or row[3])


def play(file: str, out: dict) -> None:
    """Plays the whole file: every frame and sample is decoded, a broken one is an error."""
    probe = subprocess.run([BASE / "tools/ffmpeg/ffprobe.exe", "-v", "error", "-show_entries", "stream=codec_name,width,height:format=duration,size", "-of", "json", file], capture_output=True, check=True)
    info = json.loads(probe.stdout)
    out["codecs"] = [s["codec_name"] for s in info["streams"]]
    out["frame"] = next([s["width"], s["height"]] for s in info["streams"] if s.get("width"))
    out["length_sec"], out["mb"] = round(float(info["format"]["duration"]), 1), round(int(info["format"]["size"]) / 1e6, 1)
    decode = subprocess.run([BASE / "tools/ffmpeg/ffmpeg.exe", "-v", "error", "-xerror", "-i", file, "-f", "null", "-"], capture_output=True, check=False)
    out["played"] = decode.returncode == 0 and not decode.stderr


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("--without", default="", help="parts to leave out: " + ", ".join(PARTS))
    args.add_argument("--keep", type=Path, help="folder for the finished file and the report")
    args.add_argument("--installed", type=Path, help="data folder of an installed copy, it receives one video")
    args.add_argument("--exe", type=Path, help="factory.exe of the installed copy")
    args.add_argument("--check", action="store_true", help="fail unless the finished file passed the check and plays")
    a = args.parse_args()
    without = {x for x in a.without.split(",") if x}
    if unknown := without - PARTS.keys():
        args.error(f"unknown parts: {', '.join(sorted(unknown))}")
    if bool(a.installed) != bool(a.exe) or (a.installed and without):
        args.error("--installed and --exe go together and without --without")
    topic, model = topics(TOPIC)[0], None
    out: dict = {"without": sorted(without)}
    with tempfile.TemporaryDirectory(prefix="local_path_", ignore_cleanup_errors=True) as tmp:
        root = a.installed.resolve() if a.installed else Path(tmp).resolve() / "Моя ферма"
        root.mkdir(exist_ok=True)
        material = Path(tmp) / "material"
        material.mkdir()
        shown = [line[4].split("|", 1) for line in topic["lines"] if len(line) > 4 and line[4]]
        with ThreadPoolExecutor(3) as pool:
            files = list(pool.map(lambda p: Path(pilot_clips.clip(material, f"own_{p[0]}", p[1][0], p[0])["file_path"]), enumerate(shown)))
        model = Model([topic], vouch=True)
        sizes = {"installed": weight(root)} if a.installed else stage(root, without)
        exe = a.exe.resolve() if a.exe else root / "factory.exe"
        out["parts_mb"] = {k: round(v / 1e6, 1) for k, v in sizes.items()} | {"total": round(sum(sizes.values()) / 1e6)}
        proc = subprocess.Popen([exe, "ui", "--root", root, "--addr", "127.0.0.1:0", "--no-browser"], cwd=root, env=clean_env(root, model), stdout=subprocess.PIPE, encoding="utf8")
        try:
            url = proc.stdout.readline().split()[2]
            make(Client(url), root, topic, list(zip([text for _, text in shown], files, strict=True)), out)
            out["model_calls"] = model.calls
        finally:
            proc.terminate()
            proc.wait(timeout=10)
        if out.get("file"):
            play(out["file"], out)
            out["ok"] = out["played"] and "stop" not in out
        if a.keep:
            a.keep.mkdir(parents=True, exist_ok=True)
            name = "installed" if a.installed else "no_" + "_".join(sorted(without)) if without else "full"
            if out.get("file"):
                shutil.copyfile(out["file"], a.keep / f"{name}.mp4")
            shutil.copyfile(root / "logs/factory.log", a.keep / f"{name}.log")
            (a.keep / f"{name}.json").write_text(json.dumps(out, ensure_ascii=False, indent=1), encoding="utf8")
        out.pop("file", None)
    print(json.dumps(out, ensure_ascii=False))
    sys.exit(bool(a.check and not out.get("ok")))


if __name__ == "__main__":
    main()
