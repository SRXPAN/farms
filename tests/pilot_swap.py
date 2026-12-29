"""One real video of the pilot is damaged after its montage, the way no unit test can: the file itself changes.

  1. The card says 08:00 instead of the confirmed 09:00. The check stops it, one repair draws the card again and
     neither the voice nor the writer is asked.
  2. Another film is glued to the end. The technical check stops it before anything is compared.
  3. The owner takes back the permission for a shot. Nobody can deliver the video any more.

Run it with the interpreter of adapters/renderer/ffmpeg_stable_ts after the build of bin/factory.exe.
"""

import json
import shutil
import sys
import tempfile
from datetime import UTC, datetime, timedelta
from pathlib import Path

import editorial_pilot as pilot
from pilot_model import Model
from workbench_farm import BASE, database, ffmpeg, running, stamp

sys.path.insert(0, str(BASE / "adapters/renderer/ffmpeg_stable_ts"))
import cards  # the renderer draws the wrong card itself, so only the time differs


class Case:
    def __init__(self, root: Path, api: pilot.Client, video: str):
        self.root, self.api, self.video = root, api, video

    def row(self) -> dict:
        with database(self.root) as db:
            keys = ("status", "script_json", "render_manifest", "video_path", "error_reason")
            return dict(zip(keys, db.execute(f"SELECT {','.join(keys)} FROM variants WHERE id=?", (self.video,)).fetchone(), strict=True))

    def review(self) -> dict:
        return self.api.call("GET", f"/api/variants/{self.video}/review")

    def recheck(self) -> dict:
        got = self.api.call("POST", "/api/studio/recheck", {"variant_id": self.video, "revision": self.review()["revision"]})
        assert not got.get("error"), got
        self.api.idle()
        return self.review()

    def voice(self) -> dict:
        return {p.name: p.stat().st_mtime_ns for p in (self.root / "temp").glob(f"*/{self.video}/voice/*.wav")}


def codes(review: dict) -> list:
    return [(f["level"], f["code"], f.get("scene"), f["at_ms"]) for f in review["decision"]["findings"]]


def wrong_card(case: Case, good: Path, work: Path) -> int:
    row = case.row()
    script, manifest = json.loads(row["script_json"]), json.loads(row["render_manifest"])
    scene = next(i for i, s in enumerate(script["scenes"]) if "09:00" in json.dumps((s.get("show") or {}).get("graphic") or {}, ensure_ascii=False))
    lie = json.loads(json.dumps(script["scenes"][scene]["show"]["graphic"], ensure_ascii=False).replace("09:00", "08:00"))
    x, y, w, h = next(s["graphic_box"] for s in manifest["layout"] if s["scene"] == scene + 1)
    cards.draw(lie, w, h, 1.0, case.root / "data/assets/fonts").save(work / "card.png")
    first, end = next((c["start_ms"], c["end_ms"]) for c in manifest["cuts"] if c["scene"] == scene + 1)
    between = f"between(t,{first / 1000 + 0.7:.2f},{end / 1000 - 0.05:.2f})"
    ffmpeg("-i", good, "-i", work / "card.png", "-filter_complex", f"[0:v][1:v]overlay={x}:{y}:enable='{between}'",
           "-c:a", "copy", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", 18, work / "lie.mp4")
    return scene + 1


def exercise(case: Case, model: Model, work: Path) -> None:
    started = case.row()
    assert started["status"] == "READY", (started["status"], started["error_reason"], case.review())
    file, good, voice = Path(started["video_path"]), work / "good.mp4", case.voice()
    shutil.copyfile(file, good)

    # 1. The wrong time stands only in the picture. The voice, the script and the evidence are right.
    scene = wrong_card(case, good, work)
    shutil.copyfile(work / "lie.mp4", file)
    seen = case.recheck()
    assert seen["decision"]["state"] == "stop" and any(c[0] == "block" and c[2] == scene for c in codes(seen)), codes(seen)
    assert not seen["repairs"] and case.row()["status"] != "READY"
    print("08:00 on the card stops the video:", [c for c in codes(seen) if c[0] == "block"], flush=True)
    calls = dict(model.calls)
    with database(case.root) as db:
        db.execute("UPDATE variants SET status='RENDERED',next_retry_at=? WHERE id=?", (stamp(datetime.now(UTC) + timedelta(hours=1)), case.video))
    # The first check of the file was interrupted and waits. An ordinary pass takes only videos with a place in the
    # plan and this brand has no channel, so "repeat now" is used.
    asked = case.api.call("POST", "/api/retry-now", {"entity": "variant", "id": case.video})
    assert not asked.get("error"), asked
    case.api.idle()
    after, row = case.review(), case.row()
    asked = {k: v - calls.get(k, 0) for k, v in model.calls.items() if v != calls.get(k, 0)}
    assert row["status"] == "READY" and len(after["repairs"]) == 1, (row["status"], row["error_reason"], after)
    assert set(asked) <= {"final"} and case.voice() == voice, asked
    assert json.loads(row["render_manifest"])["speech"]["spoken"] == 0
    print("One repair drew the card again: 0 recorded lines, model calls", asked, "score", after["decision"]["score"], flush=True)

    # 2. A splash nobody has planned.
    file = Path(row["video_path"])
    shutil.copyfile(file, good)
    ffmpeg("-i", good, "-f", "lavfi", "-t", 1.5, "-i", "testsrc=size=1080x1920:rate=30", "-f", "lavfi", "-t", 1.5, "-i", "sine=700:sample_rate=48000",
           "-filter_complex", "[0:v]setsar=1[a];[1:v]setsar=1[b];[0:a]aresample=48000,aformat=channel_layouts=stereo[c];[2:a]aformat=channel_layouts=stereo[d];[a][c][b][d]concat=n=2:v=1:a=1[v][s]",
           "-map", "[v]", "-map", "[s]", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "veryfast", work / "splash.mp4")
    shutil.copyfile(work / "splash.mp4", file)
    seen = case.recheck()
    assert seen["decision"]["state"] == "stop", codes(seen)
    print("A splash at the end stops the video:", [c for c in codes(seen) if c[0] == "block"], flush=True)
    shutil.copyfile(good, file)

    # 3. The file is right again, the permission for one of its shots is not.
    seen = case.recheck()
    assert seen["decision"]["state"] == "ready", codes(seen)
    shot = next(c["shot_id"] for c in json.loads(row["render_manifest"])["cuts"] if c.get("shot_id", "").startswith("shot_"))
    case.api.call("PUT", f"/api/shots/{shot}/rights", {"kind": "denied"})
    seen = case.recheck()
    assert ("block", "rights") in [c[:2] for c in codes(seen)], codes(seen)
    refused = case.api.call("POST", f"/api/variants/{case.video}/approve", {"seen": seen["id"]})
    assert refused.get("error"), refused
    print("A withdrawn permission stops the video and its approval:", refused, flush=True)


def main() -> None:
    topic = pilot.topics("N1")[0]
    model = Model([topic], vouch=True)
    with tempfile.TemporaryDirectory(prefix="swap_", ignore_cleanup_errors=True) as tmp:
        root, work = Path(tmp).resolve() / "farm", Path(tmp).resolve() / "work"
        root.mkdir()
        work.mkdir()
        with running(root, pilot.prepare, **pilot.environment(model)) as url:
            api = pilot.Client(url)
            row = pilot.one(api, root, pilot.brand_for(api, topic), topic, model, work, texts=False)
            exercise(Case(root, api, row["video"]), model, work)
            shutil.copyfile(root / "logs/factory.log", BASE / "temp/pilot_swap.log")


if __name__ == "__main__":
    main()
