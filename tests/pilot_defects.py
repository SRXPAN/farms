"""Finished videos of the pilot are damaged one fault at a time, and the check of the file is asked again.

  pilot_defects.py --list temp/r8/defects.json [--only N1] [--out temp/r8/defects]

The list of faults is written before the first damaged file exists and is not changed afterwards. Every fault is counted:
caught (the video is stopped), held (not stopped, but nobody may call it ready) or missed (still ready). The undamaged
file is checked before and after its series, so a needless stop is seen too. Nothing here is a target to fit: the
numbers go into the acceptance as they are. Run it with the interpreter of adapters/renderer/ffmpeg_stable_ts.
"""

import argparse
import json
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import editorial_pilot as pilot
from PIL import Image
from pilot_model import Model
from pilot_swap import Case
from workbench_farm import BASE, ffmpeg, running

sys.path.insert(0, str(BASE / "adapters/renderer/ffmpeg_stable_ts"))
import backdrop  # the renderer draws the room and the card itself, so a fault differs from the plan in one thing only
import cards
import finalcheck

OUT = ["-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", 18]
PLAIN = ("tint", "kind", "label", "facts", "shape")  # never drawn as the words of a card


class Film:
    """One finished video with everything needed to spoil a chosen place of it."""

    def __init__(self, case: Case, good: Path, work: Path):
        row = case.row()
        self.root, self.good, self.work = case.root, good, work
        self.subs = Path(row["video_path"]).with_name("subs.ass")
        self.scenes, self.plan = json.loads(row["script_json"])["scenes"], json.loads(row["render_manifest"])
        self.spans = {}
        for c in self.plan["cuts"]:
            n = max(1, c.get("scene", 0))
            self.spans[n] = (self.spans.get(n, (c["start_ms"] / 1000,))[0], c["end_ms"] / 1000)
        self.layout = {s["scene"]: s for s in self.plan.get("layout") or []}
        self.lines = [(x["start_ms"] / 1000, x["end_ms"] / 1000) for x in self.plan["speech"]["lines"]]
        self.length = max(b for _, b in self.spans.values())
        self.middle = sorted(self.spans)[len(self.spans) // 2]
        self.line = self.lines[len(self.lines) // 2]

    def during(self, a: float, b: float) -> str:
        return f"enable='between(t,{a:.3f},{b:.3f})'"

    def inner(self, scene: int) -> tuple:
        a, b = self.spans[scene]
        return a + 0.4, b - 0.2

    def video(self, graph: str, *inputs) -> None:
        ffmpeg("-i", self.good, *inputs, "-filter_complex", graph, "-map", "[v]", "-map", "0:a", "-c:a", "copy", *OUT, self.work / "bad.mp4")

    def audio(self, graph: str, *inputs) -> None:
        ffmpeg("-i", self.good, *inputs, "-filter_complex", graph, "-map", "0:v", "-map", "[a]", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", self.work / "bad.mp4")

    def over(self, picture: Image.Image, x: int, y: int, a: float, b: float) -> None:
        picture.save(self.work / "over.png")
        self.video(f"[0:v][1:v]overlay={x}:{y}:{self.during(a, b)}[v]", "-i", self.work / "over.png")

    # The picture.
    def foreign_picture(self):
        self.video(f"[0:v][1:v]overlay=190:420:shortest=0:{self.during(*self.inner(self.middle))}[v]", "-f", "lavfi", "-t", self.length, "-i", "testsrc2=size=700x500:rate=30")

    def swapped_scene(self):
        (a, b), other = self.spans[self.middle], self.spans[self.middle - 1]
        self.video(f"[1:v]setpts=PTS-STARTPTS+{a}/TB[o];[0:v][o]overlay=eof_action=repeat:{self.during(a, b)}[v]", "-ss", other[0] + 0.3, "-t", min(b - a, other[1] - other[0] - 0.3), "-i", self.good)

    def black(self):
        a, _ = self.inner(self.middle)
        self.video(f"[0:v]drawbox=color=black:t=fill:{self.during(a, a + 2)}[v]")

    def frozen(self):
        a, b = self.inner(self.middle)
        ffmpeg("-ss", a, "-i", self.good, "-frames:v", 1, self.work / "still.png")
        self.video(f"[0:v][1:v]overlay=0:0:{self.during(a, b)}[v]", "-i", self.work / "still.png")

    def webcam(self):
        a, b = self.spans[self.middle]
        circle = "testsrc2=size=260x260:rate=30,format=yuva420p,geq=lum='lum(X,Y)':cb='cb(X,Y)':cr='cr(X,Y)':a='255*lte(hypot(X-130,Y-130),128)'"
        self.video(f"[0:v][1:v]overlay=770:210:{self.during(a, b)}[v]", "-f", "lavfi", "-t", self.length, "-i", circle)

    def flash(self):
        a, b = self.spans[self.middle]
        at = round((a + b) / 2 * 30)
        self.video(f"[0:v][1:v]overlay=0:0:enable='eq(n,{at})'[v]", "-f", "lavfi", "-t", self.length, "-i", "testsrc=size=1080x1920:rate=30")

    def wrong_card(self):
        for n, scene in enumerate(self.scenes, 1):
            graphic = (scene.get("show") or {}).get("graphic")
            box = self.layout.get(n, {}).get("graphic_box")
            text = json.dumps({k: v for k, v in (graphic or {}).items() if k not in PLAIN}, ensure_ascii=False)
            shown = re.search(r'"(?:value|text|label|title|unit)": "[^"]*?(\d)', text)
            if box and shown:
                at = shown.start(1)
                lie = json.loads(text[:at] + str((int(text[at]) + 3) % 10) + text[at + 1:]) | {k: graphic[k] for k in PLAIN if k in graphic}
                a, b = self.spans[n]
                return self.over(cards.draw(lie, box[2], box[3], 1.0, self.root / "data/assets/fonts"), box[0], box[1], a + 0.95, b - 0.05)
        return "у ролику немає картки з цифрою"

    def host_gone(self):
        drawn = [n for n in self.layout if self.layout[n].get("boxes") and (self.scenes[n - 1].get("show") or {}).get("type") in finalcheck.BARE]
        if not drawn:
            return "немає намальованої сцени з ведучим"
        n = drawn[len(drawn) // 2]
        place, show = self.layout[n], self.scenes[n - 1]["show"]
        colour, (a, b) = backdrop.colour_of(show.get("graphic"), show.get("emotion") or ""), self.spans[n]
        room = Image.fromarray(backdrop.frame(None, colour, 30, None, backdrop.floor_of([tuple(f) for f in place.get("floor") or []])))
        clear = Image.new("L", room.size, 0)
        for box in place["boxes"]:
            rows, cols = finalcheck.grown(box, 0.22)
            clear.paste(255, (cols.start, rows.start, cols.stop, rows.stop))
        room.putalpha(clear)
        self.over(room, 0, 0, a, b)

    def covered_words(self):
        a, b = self.spans[self.middle]
        rel = "logs/probe.ass"
        shutil.copyfile(self.subs, self.root / rel)
        _, alpha = next(finalcheck.words_layer(rel, [round((a + b) / 2 * 30)], self.root))
        rows = [int(y) for y in (alpha > 0.5).any(axis=1).nonzero()[0]]
        if not rows:
            return "посеред сцени немає субтитрів"
        self.video(f"[0:v]drawbox=x=0:y={rows[0] - 20}:w=1080:h={rows[-1] - rows[0] + 40}:color=0x303030:t=fill:{self.during(a, b)}[v]")

    # The sound.
    def silent_line(self):
        self.audio(f"[0:a]volume=0:{self.during(*self.line)}[a]")

    def other_line(self):
        (a, b), other = self.line, self.lines[0]
        self.audio(f"[0:a]asplit[x][y];[x]volume=0:{self.during(a, b)}[x1];[y]atrim={other[0]}:{min(other[1], other[0] + b - a)},asetpts=PTS-STARTPTS,"
                   f"adelay={round(a * 1000)}:all=1[y1];[x1][y1]amix=inputs=2:duration=first:normalize=0[a]")

    def late_sound(self):
        self.audio(f"[0:a]adelay=1500:all=1,atrim=0:{self.length}[a]")

    def beep(self):
        self.audio(f"[1:a]volume=0:enable='not(between(t,{self.line[0]},{self.line[1]}))'[t];[0:a][t]amix=inputs=2:duration=first:normalize=0[a]",
                   "-f", "lavfi", "-t", self.length, "-i", "sine=1000:sample_rate=48000,volume=8dB")

    def quiet(self):
        self.audio("[0:a]volume=-30dB[a]")

    def no_sound(self):
        ffmpeg("-i", self.good, "-an", "-c:v", "copy", self.work / "bad.mp4")

    # The file.
    def splash(self):
        ffmpeg("-i", self.good, "-f", "lavfi", "-t", 1.5, "-i", "testsrc=size=1080x1920:rate=30", "-f", "lavfi", "-t", 1.5, "-i", "sine=700:sample_rate=48000", "-filter_complex",
               "[0:v]setsar=1[a];[1:v]setsar=1[b];[0:a]aresample=48000,aformat=channel_layouts=stereo[c];[2:a]aformat=channel_layouts=stereo[d];[a][c][b][d]concat=n=2:v=1:a=1[v][s]",
               "-map", "[v]", "-map", "[s]", *OUT, self.work / "bad.mp4")

    def short_end(self):
        ffmpeg("-i", self.good, "-t", self.length - 3, *OUT, "-c:a", "aac", self.work / "bad.mp4")

    def broken_file(self):
        raw = self.good.read_bytes()
        (self.work / "bad.mp4").write_bytes(raw[: len(raw) * 6 // 10])

    def landscape(self):
        self.video("[0:v]scale=-2:1080,pad=1920:1080:-1:-1,setsar=1[v]")


def answer(case: Case) -> dict:
    began, seen = time.monotonic(), case.recheck()
    decision = seen["decision"]
    return {"state": decision["state"], "score": decision["score"], "sec": round(time.monotonic() - began, 1),
            "why": [f"{f['level']}:{f['code']}:{f.get('scene') or 0}" for f in decision["findings"] if f["level"] != "note"][:8]}


def series(case: Case, faults: list, work: Path, out: Path, name: str) -> dict:
    row = case.row()
    assert row["status"] == "READY", (row["status"], row["error_reason"])
    file, good = Path(row["video_path"]), work / "good.mp4"
    shutil.copyfile(file, good)
    film = Film(case, good, work)
    got = {"control_before": answer(case)}
    print(name, "control", got["control_before"], flush=True)
    for fault in faults:
        (work / "bad.mp4").unlink(missing_ok=True)
        try:
            skipped = getattr(film, fault)()
        except subprocess.CalledProcessError as e:
            skipped = f"не вдалося створити: {e}"
        if skipped:
            got[fault] = {"skipped": skipped}
        else:
            shutil.copyfile(work / "bad.mp4", file)
            got[fault] = answer(case)
            if got[fault]["state"] != "stop":  # kept for a person to look at
                shutil.copyfile(work / "bad.mp4", out / f"{name}_{fault}.mp4")
        print(name, fault, got[fault], flush=True)
    shutil.copyfile(good, file)
    got["control_after"] = answer(case)
    print(name, "control", got["control_after"], flush=True)
    return got


def one(name: str, faults: list, out: Path) -> None:
    topic = pilot.topics(name)[0]
    model = Model([topic], vouch=True)
    with tempfile.TemporaryDirectory(prefix="faults_", ignore_cleanup_errors=True) as tmp:
        root, work = Path(tmp).resolve() / "farm", Path(tmp).resolve() / "work"
        root.mkdir()
        work.mkdir()
        with running(root, pilot.prepare, **pilot.environment(model)) as url:
            api = pilot.Client(url)
            row = pilot.one(api, root, pilot.brand_for(api, topic), topic, model, work, texts=False)
            got = series(Case(root, api, row["video"]), faults, work, out, name)
    (out / f"{name}.json").write_text(json.dumps(got, ensure_ascii=False, indent=1), encoding="utf8")


def summary(names: list, out: Path) -> dict:
    total = {"caught": [], "held": [], "missed": [], "skipped": [], "needless": [], "controls": 0}
    for name in names:
        for fault, got in json.loads((out / f"{name}.json").read_text(encoding="utf8")).items():
            if fault.startswith("control"):
                total["controls"] += 1
                if got["state"] != "ready":
                    total["needless"].append(f"{name}:{fault}")
                continue
            kind = "skipped" if "skipped" in got else {"stop": "caught", "ready": "missed"}.get(got["state"], "held")
            total[kind].append(f"{name}:{fault}")
    total["applied"] = sum(len(total[k]) for k in ("caught", "held", "missed"))
    return total


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("--list", type=Path, required=True)
    args.add_argument("--only", default="")
    args.add_argument("--faults", default="")
    args.add_argument("--out", type=Path, default=BASE / "temp/r8/defects")
    a = args.parse_args()
    plan = json.loads(a.list.read_text(encoding="utf8"))
    faults = [f for f in plan["defects"] if not a.faults or f in a.faults.split(",")]
    a.out.mkdir(parents=True, exist_ok=True)
    if a.only:
        return one(a.only, faults, a.out.resolve())
    flags = ["--list", str(a.list.resolve()), "--faults", a.faults, "--out", str(a.out.resolve())]
    jobs = [subprocess.Popen([sys.executable, "-X", "utf8", __file__, *flags, "--only", n], stdin=subprocess.DEVNULL) for n in plan["videos"]]
    failed = [j.wait() for j in jobs]
    if any(failed):
        sys.exit(f"не завершено: {failed}")
    total = summary(plan["videos"], a.out)
    (a.out / "summary.json").write_text(json.dumps(total, ensure_ascii=False, indent=1), encoding="utf8")
    print(json.dumps(total, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
