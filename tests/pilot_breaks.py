"""One part of the farm is taken away, or its power, while a real video is made. It has to go on, use its reserve or stop and say why.

  pilot_breaks.py [--only killed,no_voice] [--out temp/r8/breaks]

killed      the program dies right after the voice is recorded and starts again
no_clip     the local model that compares pictures with words is not installed
no_voice    the voice model is not installed
no_model    nobody answers at the address of the language model
no_encoder  the chosen hardware encoder does not exist on this computer

Run it with the interpreter of adapters/renderer/ffmpeg_stable_ts. Nothing leaves the machine and no graphics card works.
"""

import argparse
import json
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import editorial_pilot as pilot
from pilot_model import Model
from workbench_farm import BASE, database, environment, running

TOPIC = "N1"


def made(root: Path) -> list:
    keys = ("id", "status", "qc_status", "error_reason", "video_path")
    with database(root) as db:
        return [dict(zip(keys, r, strict=True)) for r in db.execute(f"SELECT {','.join(keys)} FROM variants").fetchall()]


def killed(work: Path) -> dict:
    topic = pilot.topics(TOPIC)[0]
    model, root = Model([topic], vouch=True), work / "farm"
    root.mkdir()
    env = environment() | pilot.environment(model)

    def voices() -> dict:
        return {p.name: p.stat().st_mtime_ns for p in root.glob("temp/*/*/voice/*.wav")}

    with running(root, pilot.prepare, **pilot.environment(model)) as url:
        api = pilot.Client(url)
        brand = pilot.brand_for(api, topic)
        real = api.idle
        calls = []

        def stop() -> dict:
            """The order has started: wait for the whole narration and let the program die."""
            end = time.monotonic() + 300
            while not list(root.glob("temp/*/*/narration.wav")):
                assert time.monotonic() < end, "озвучення не з’явилося"
                time.sleep(0.05)
            calls.append(voices())
            for line in subprocess.run(["powershell", "-NoProfile", "-Command", f"(Get-NetTCPConnection -State Listen -LocalPort {url.rstrip('/').rsplit(':', 1)[1]}).OwningProcess"],
                                       capture_output=True, encoding="utf8", check=True).stdout.split():
                subprocess.run(["taskkill", "/F", "/PID", line], capture_output=True, check=True)
            raise ConnectionAbortedError

        api.idle = stop
        try:
            pilot.one(api, root, brand, topic, model, work, texts=False)
        except ConnectionAbortedError:
            pass
        api.idle = real
    before, asked, left = calls[0], dict(model.calls), made(root)
    proc = subprocess.Popen([BASE / "bin/factory.exe", "ui", "--addr", "127.0.0.1:0", "--no-browser"], cwd=root, env=env, stdout=subprocess.PIPE, encoding="utf8")
    try:
        api = pilot.Client(proc.stdout.readline().split()[2])
        end = time.monotonic() + 60
        while made(root)[0]["status"] == "RENDERING":  # the program gives the work back a moment after it starts
            assert time.monotonic() < end, "перервану роботу не повернуто"
            time.sleep(0.2)
        given = made(root)[0]["status"]
        got = api.call("POST", "/api/run", {"dry_run": False})
        assert got.get("running"), got
        after = api.idle()
        rows = made(root)
        return {"when_killed": left, "given_back": given, "job": after, "videos": rows, "voice_kept": voices() == before and bool(before),
                "model_calls_after": {k: v - asked.get(k, 0) for k, v in model.calls.items() if v != asked.get(k, 0)}, "parts_left": len(list(root.glob("temp/**/*.part"))),
                "ok": len(rows) == 1 and rows[0]["status"] == "READY" and voices() == before}
    finally:
        proc.terminate()
        proc.wait(timeout=10)


def without(work: Path, case: str) -> dict:
    topic = pilot.topics(TOPIC)[0]
    model, root = Model([topic], vouch=True), work / "farm"
    root.mkdir()
    extra = pilot.environment(model)

    def prepare(place: Path) -> None:
        pilot.prepare(place)
        for name in {"no_clip": ["clip"], "no_voice": ["piper"]}.get(case, []):
            shutil.rmtree(place / "tools/models" / name)

    if case == "no_model":
        extra["LLM_BASE_URL"] = "http://127.0.0.1:9/v1"
    if case == "no_encoder":
        extra["FFMPEG_ENCODER"] = "h264_nvenc"
    with running(root, prepare, **extra) as url:
        api = pilot.Client(url)
        row = pilot.one(api, root, pilot.brand_for(api, topic), topic, model, work, texts=False)
        rows = made(root)
        encoder = ""
        if rows:
            with database(root) as db:
                encoder = json.loads(db.execute("SELECT render_manifest FROM variants").fetchone()[0] or "{}").get("encoder", "")
    kept = {k: row.get(k) for k in ("status", "state", "score", "checked", "approval", "qc", "error", "stop", "findings", "voice", "sec")}
    return kept | {"videos": rows, "encoder": encoder, "mp4": (work / f"{TOPIC}.mp4").exists()}


CASES = ("killed", "no_clip", "no_voice", "no_model", "no_encoder")


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("--only", default="")
    args.add_argument("--out", type=Path, default=BASE / "temp/r8/breaks")
    a = args.parse_args()
    chosen = [c for c in CASES if not a.only or c in a.only.split(",")]
    a.out.mkdir(parents=True, exist_ok=True)
    if len(chosen) > 1:
        jobs = [subprocess.Popen([sys.executable, "-X", "utf8", __file__, "--only", c, "--out", str(a.out.resolve())], stdin=subprocess.DEVNULL) for c in chosen]
        codes = [j.wait() for j in jobs]
        sys.exit(any(codes))
    case = chosen[0]
    with tempfile.TemporaryDirectory(prefix="stops_", ignore_cleanup_errors=True) as tmp:
        work = Path(tmp).resolve()
        got = killed(work) if case == "killed" else without(work, case)
        log = work / "farm/logs/factory.log"
        if log.is_file():
            shutil.copyfile(log, a.out / f"{case}.log")
    (a.out / f"{case}.json").write_text(json.dumps(got, ensure_ascii=False, indent=1), encoding="utf8")
    print(case, json.dumps(got, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
