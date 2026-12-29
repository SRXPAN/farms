"""E7 on a real offline farm: a pack goes from a folder of drawings to a finished video about route No. 7.

  1. The pack is made without a model or a network, imported, refused until the owner approves it.
  2. One video is made. Its host wears the layers of the pack, one scene shows the picture of the pack with its mark,
     the scheme says 09:00-12:00 from the correction of E1.
  3. Another gesture repeats the montage and the check only: 0 lines of voice, 0 texts of the model.
  4. A new edition does not touch the finished video, and the older one can be chosen again.
  5. After the rights are taken back nobody approves the video until its host and its picture are replaced.

Run it with the interpreter of adapters/renderer/ffmpeg_stable_ts after the build of bin/factory.exe. The film and the
contact sheet stay in temp/colab_library."""

import copy
import json
import shutil
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

import editorial_pilot as pilot
import pilot_clips
from PIL import Image, ImageDraw
from pilot_model import Model
from workbench_farm import BASE, database, ffmpeg, running

sys.path.insert(0, str(BASE / "scripts/colab"))
import handoff
from pack import local

OUT = BASE / "temp/colab_library"
PARK = 4  # the scene of the picture
POSES = ["idle", "wave", "point", "cheer", "think", "shrug", "hold"]


def drawings(folder: Path) -> dict:
    """The allowed test set: two looks, two gestures, two outfits, one thing and one picture of our own robot."""
    shutil.copytree(BASE / "config/mascots/bolt", folder)
    files = [{"name": p.name, "role": "base"} for p in sorted(folder.glob("*.png"))
             if p.name.startswith(("head", "body_idle", "body_hold", "body_think", "eyes_", "mouth_", "prop_card")) and p.stem != "eyes_happy"]
    for name, source, role, tags, poses in (("smile_wide", "eyes_happy", "expression", ["delight"], []), ("look_up", "eyes_up", "expression", ["curious"], []),
                                            ("point_board", "body_point", "pose", [], ["point"]), ("wave_hello", "body_wave", "pose", [], ["wave"]),
                                            ("magnifier", "prop_lens", "prop", ["lens"], [])):
        with Image.open(folder / f"{source}.png") as img:
            layer = img.convert("RGBA")
        layer.putpixel((0, 759), (1, 1, 1, 1))  # another file than the base layer, the same drawing for the eye
        layer.save(folder / f"{name}.png")
        files.append({"name": f"{name}.png", "role": role, "tags": tags, "poses": poses})
    for name, box, ink in (("bow_tie", (276, 505, 364, 545), "#c0392b"), ("badge", (350, 560, 392, 602), "#1f4e79")):
        layer = Image.new("RGBA", (640, 760))
        pen = ImageDraw.Draw(layer)
        if name == "bow_tie":
            x0, y0, x1, y1 = box
            pen.polygon([(x0, y0), (x1, y1), (x1, y0), (x0, y1)], fill=ink)
        else:
            pen.ellipse(box, fill=ink, outline="white", width=4)
        layer.save(folder / f"{name}.png")
        files.append({"name": f"{name}.png", "role": "outfit", "tags": ["news" if name == "bow_tie" else "science"], "poses": POSES})
    pilot_clips.picture("🏞", 5).crop((0, 500, 1296, 1796)).save(folder / "park.png")
    files.append({"name": "park.png", "role": "illustration", "tags": ["park", "green trees"]})
    return json.loads((BASE / "scripts/colab/example.json").read_text(encoding="utf8")) | {"id": "bolt_pilot", "name": "Болт", "files": files}


# The search of the real libraries stays closed as in the pilot, the check of an own picture is the real one.
INSPECT = """import json, subprocess, sys
raw = sys.stdin.buffer.read()
if json.loads(raw)["payload"].get("action") == "inspect_upload":
    sys.exit(subprocess.run([sys.executable, MAIN], input=raw).returncode)
print(json.dumps({"type": "result", "ok": True, "data": {"videos": [], "shots": [], "sheets": []}}))
"""


def prepare(root: Path) -> None:
    pilot.prepare(root)
    main_file = BASE / "adapters/ingestion/footage_scout/main.py"
    (root / "adapters/ingestion/footage_scout/scout.py").write_text(INSPECT.replace("MAIN", repr(str(main_file))), encoding="utf8")


class Library:
    def __init__(self, api: pilot.Client, root: Path, brand: str):
        self.api, self.root, self.brand = api, root, brand

    def load(self, raw: bytes) -> dict:
        ask = urllib.request.Request(f"{self.api.url}/api/studio/art/import?brand={self.brand}", raw, {"X-Factory-UI": "1", "Origin": self.api.url}, method="POST")
        try:
            with urllib.request.urlopen(ask, timeout=120) as r:
                return json.loads(r.read())
        except urllib.error.HTTPError as e:
            return json.loads(e.read()) | {"error": e.code}

    def editions(self) -> dict:
        return {e["key"]: e for e in self.api.call("GET", f"/api/studio/art?brand={self.brand}")["items"]}

    def decide(self, key: str, kind: str = "own") -> dict:
        grant = {"kind": kind} | ({} if kind == "denied" else {"proof": "Власний малюнок 07", "platforms": []})
        return self.api.call("POST", "/api/studio/art/decision", {"brand_id": self.brand, "key": key, "version": self.editions()[key]["version"], "grant": grant})

    def wear(self, mascot: str) -> dict:
        settings = self.api.call("GET", f"/api/studio/host?brand={self.brand}")["settings"] | {"mascot": mascot}
        return self.api.call("PUT", "/api/studio/host", {"brand_id": self.brand, "settings": settings})


def good(answer: dict) -> dict:
    assert not answer.get("error"), answer
    return answer


def video(root: Path, key: str) -> dict:
    names = ("status", "script_json", "render_manifest", "video_path", "error_reason", "qc_status")
    with database(root) as db:
        row = dict(zip(names, db.execute(f"SELECT {','.join(names)} FROM variants WHERE id=?", (key,)).fetchone(), strict=True))
    row["stage"] = {s["scene"]: s for s in json.loads(row["render_manifest"] or "{}").get("stage") or []}
    return row


def layers(row: dict) -> dict:
    return {n: {f["role"]: f["name"] for a in s.get("art") or [] for f in a["layers"] if f["role"] != "base"} for n, s in row["stage"].items()}


def sheet(row: dict, name: str) -> None:
    """The start, the middle and the end of every scene: all joints of the film are among them."""
    film = Path(row["video_path"])
    shutil.copyfile(film, OUT / f"{name}.mp4")
    times = [t for s in row["stage"].values() for t in (s["start_ms"] + 40, (s["start_ms"] + s["end_ms"]) // 2, s["end_ms"] - 60)]
    page = Image.new("RGB", (270 * 6, 480 * -(-len(times) // 6)))
    for i, t in enumerate(times):
        ffmpeg("-ss", t / 1000, "-i", film, "-frames:v", 1, "-vf", "scale=270:480", OUT / "one.jpg")
        with Image.open(OUT / "one.jpg") as img:
            page.paste(img, (270 * (i % 6), 480 * (i // 6)))
    (OUT / "one.jpg").unlink()
    page.save(OUT / f"{name}.jpg", quality=88)


def main() -> None:
    began = time.monotonic()
    shutil.rmtree(OUT, ignore_errors=True)
    OUT.mkdir(parents=True)
    topic = copy.deepcopy(pilot.topics("N1")[0])
    model = Model([topic], OUT / "model.jsonl", vouch=True)

    def say(*text) -> None:
        print(f"{time.monotonic() - began:5.0f}s", *text, flush=True)

    with tempfile.TemporaryDirectory(prefix="colab_", ignore_cleanup_errors=True) as tmp:
        root, desk = Path(tmp).resolve() / "farm", Path(tmp).resolve() / "desk"
        root.mkdir()
        desk.mkdir()
        spec = drawings(desk / "layers")
        got = handoff.assemble("prepare", desk / "go", spec=spec, folder=desk / "layers", env=desk / "none")
        local(spec, got["folder"] / "input", desk / "one.zip")
        local(spec | {"revision": 2}, got["folder"] / "input", desk / "two.zip")
        with running(root, prepare, **pilot.environment(model)) as url:
            api = pilot.Client(url)
            brand = pilot.brand_for(api, topic)
            lib = Library(api, root, brand)
            assert lib.editions() == {}  # a clean farm works without any pack

            first = good(lib.load((desk / "one.zip").read_bytes()))["key"]
            assert good(lib.load((desk / "one.zip").read_bytes()))["key"] == first and len(lib.editions()) == 1
            broken = lib.load((desk / "one.zip").read_bytes()[:-900])
            assert broken.get("error") and lib.editions()[first]["status"] == "pending", broken
            assert lib.wear("art_" + first[:24]).get("error"), "a pack without a decision was worn"
            good(lib.decide(first))
            good(lib.wear("art_" + first[:24]))
            say("Набір імпортовано й схвалено:", lib.editions()[first]["coverage"])

            plain = pilot_clips.footage

            def picture(root_: Path, brand_: str, topic_id: str, topic_: dict, look: str) -> int:
                """The scene about the park gets no footage of its own, only the drawing of the pack."""
                count = plain(root_, brand_, topic_id, topic_, look)
                with database(root) as db:
                    db.execute("DELETE FROM topic_shots WHERE id=?", (f"shot_n1_{PARK - 1}",))
                ask = {"brand_id": brand, "topic_id": topic_id, "key": first, "files": ["park.png"], "scenes": [PARK]}
                assert good(api.call("POST", "/api/studio/art/pictures", ask))["added"] == 1
                return count

            pilot_clips.footage = picture
            row = pilot.one(api, root, brand, topic, model, OUT, texts=False)
            pilot_clips.footage = plain
            key = row["video"]

            def accept() -> dict:
                """Nobody has looked at the picture yet, so the rules hold the video for the owner, who looks and allows it."""
                seen = api.call("GET", f"/api/variants/{key}/review")
                found = [(f["level"], f["code"], f.get("scene")) for f in seen["decision"]["findings"]]
                assert video(root, key)["status"] == "REVIEW_BUFFER" and found == [("unknown", "unlooked", PARK)], (found, video(root, key)["error_reason"])
                good(api.call("POST", f"/api/variants/{key}/approve", {"seen": seen["id"]}))
                assert video(root, key)["status"] == "READY"
                return seen["decision"]

            row["score"] = accept()["score"]
            now = video(root, key)
            worn = layers(now)
            sheet(now, "first")
            say("Перше відео готове:", row["score"], "балів, шари за сценами", worn)
            hosted = [n for n, s in now["stage"].items() if s["host"]]
            assert {worn[n]["outfit"] for n in hosted} == {"bow_tie.png"}  # one outfit from the first scene to the last
            assert worn[PARK].get("illustration") == "park.png" and now["stage"][PARK]["label"] == "illustration", now["stage"][PARK]
            assert any(worn[n].get("pose") == "point_board.png" and now["stage"][n]["type"] == "scheme" for n in hosted), worn
            shown = json.dumps([s.get("show") for s in json.loads(now["script_json"])["scenes"]], ensure_ascii=False)
            assert "09:00" in shown and "08:00" not in shown and not row["forbidden"]
            for s in now["stage"].values():
                for a in s.get("art") or []:
                    assert a["key"] == first and a["revision"] == 1 and a["origin"]["author"] and all(len(f["sha256"]) == 64 for f in a["layers"])
            assert "Власний малюнок" not in now["render_manifest"]  # the document of the owner stays in the farm

            # Another gesture of the author.
            plan = api.call("GET", f"/api/studio/stage?variant={key}")
            scene = next(n for n in hosted if now["stage"][n]["type"] in ("host", "scheme") and worn[n].get("pose") != "wave_hello.png")
            show = plan["scenes"][scene - 1]["show"] | {"pose": "wave", "prop": "", "layers": ["wave_hello.png"]}
            good(api.call("PUT", "/api/studio/stage", {"variant_id": key, "revision": plan["revision"], "scene": scene, "show": show}))
            held = video(root, key)["status"]
            assert held != "READY", "the approval has outlived the change"
            calls = dict(model.calls)

            def montage() -> dict:
                revision = api.call("GET", f"/api/studio/stage?variant={key}")["revision"]
                good(api.call("POST", "/api/studio/script/approve", {"variant_id": key, "revision": revision}))
                api.idle()
                return video(root, key)

            now = montage()
            asked = {k: v - calls.get(k, 0) for k, v in model.calls.items() if v != calls.get(k, 0)}
            accept()
            assert layers(now)[scene].get("pose") == "wave_hello.png", (now["error_reason"], layers(now))
            assert set(asked) <= {"final"} and json.loads(now["render_manifest"])["speech"]["spoken"] == 0, asked
            sheet(now, "gesture")
            say("Замінено жест у сцені", scene, "· стан під час зміни", held, "· виклики моделі", asked, "· нових реплік 0")

            # A new edition, then back to the first one.
            second = good(lib.load((desk / "two.zip").read_bytes()))["key"]
            good(lib.decide(second))
            good(lib.wear("art_" + second[:24]))
            assert layers(video(root, key)) == layers(now) and good(api.call("GET", f"/api/variants/{key}/review"))
            good(lib.wear("art_" + first[:24]))
            say("Нова ревізія не зачепила готове відео, попередню повернуто")

            # The rights are gone.
            good(lib.decide(first, "denied"))
            seen = api.call("GET", f"/api/variants/{key}/review")
            again = api.call("POST", "/api/studio/recheck", {"variant_id": key, "revision": seen["revision"]})
            api.idle()
            seen = api.call("GET", f"/api/variants/{key}/review")
            assert seen["decision"]["state"] != "ready", (again, seen["decision"])
            stops = {(f["code"], f.get("scene")) for f in seen["decision"]["findings"] if f["level"] == "block"}
            assert {("host_rights", 1), ("rights", PARK)} <= stops, seen["decision"]["findings"]
            refused = api.call("POST", f"/api/variants/{key}/approve", {"seen": seen["id"]})
            assert refused.get("error") and lib.wear("art_" + first[:24]).get("error"), refused
            say("Відкликання зупинило відео:", refused)
            good(lib.wear("bolt"))
            plan = api.call("GET", f"/api/studio/stage?variant={key}")
            show = plan["scenes"][PARK - 1]["show"] | {"type": "host", "layers": []}
            good(api.call("PUT", "/api/studio/stage", {"variant_id": key, "revision": plan["revision"], "scene": PARK, "show": show}))
            now = montage()
            assert now["status"] == "READY" and not any(s.get("art") for s in now["stage"].values()), (now["error_reason"], layers(now))
            sheet(now, "replaced")
            say("Після заміни ведучого й ілюстрації відео знову готове")

            with database(root) as db:
                sent, paid = (db.execute(q).fetchone()[0] for q in ("SELECT count(*) FROM publications", "SELECT coalesce(sum(cost_micro),0) FROM llm_usage"))
            assert (sent, paid) == (0, 0)
            log = (root / "logs/factory.log").read_text(encoding="utf8", errors="replace").lower()
            assert "google" not in log and "colab" not in log
            say("Публікацій", sent, "· оплачено", paid, "· звернень до Google 0 · виклики заготовленої моделі", dict(model.calls))


if __name__ == "__main__":
    main()
