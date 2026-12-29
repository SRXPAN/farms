"""Two finished videos with a host drawn by an order: the simulator of fal.ai, the real check of layers, voice and FFmpeg.

    adapters/renderer/ffmpeg_stable_ts/.venv/Scripts/python.exe -X utf8 tests/cloud_library.py [topic ...]

Every topic has its own farm, they work at the same time. The films and contact sheets stay in temp/cloud_library.
Nothing is paid and nothing leaves the computer, so this proves the way of the files, not the quality of the cloud model."""

import json
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import colab_library as shared
import editorial_pilot as pilot
from cloud_service import KEY, Cloud, drawings
from colab_library import Library, good, layers, sheet, video
from pilot_model import Model
from workbench_farm import BASE, database, running

OUT = BASE / "temp/cloud_library"
TOPICS = ("N1", "F2")
PARTS = ["eyes_closed", "mouth_D", "eyes_happy", "eyes_wide", "mouth_C", "mouth_E", "body_wave", "body_point", "outfit_1"]


def draw(api: pilot.Client, key: str, **wish) -> dict:
    """What the window does with one button: a quote, the consent with the same numbers and the wait."""
    path = f"/api/studio/art/orders/{key}"
    quote = good(api.call("POST", path + "/quote", wish))
    good(api.call("POST", path + "/agree", wish | {"calls": quote["calls"], "micro": quote["most_micro"]}))
    deadline = time.monotonic() + 90
    while (order := api.call("GET", path))["state"] not in ("PICK", "REVIEW"):
        assert time.monotonic() < deadline, order
        time.sleep(0.3)
    return order


def film(name: str) -> None:
    began = time.monotonic()
    topic = pilot.topics(name)[0]
    model = Model([topic], OUT / f"model_{name}.jsonl", vouch=True)

    def say(*text) -> None:
        print(f"{name} {time.monotonic() - began:4.0f}s", *text, flush=True)

    with tempfile.TemporaryDirectory(prefix="cloud_", ignore_cleanup_errors=True) as tmp:
        root = Path(tmp).resolve() / "farm"
        root.mkdir()
        cloud = Cloud(drawings(Path(tmp).resolve() / "shots"))
        with running(root, pilot.prepare, FAL_API_URL=cloud.address, FAL_API_KEY=KEY, **pilot.environment(model)) as url:
            api = pilot.Client(url)
            brand = pilot.brand_for(api, topic)
            lib = Library(api, root, brand)
            order = good(api.call("POST", "/api/studio/art/orders", {"brand_id": brand, "name": "Іскра", "look": "a friendly robot"}))["id"]
            trial = draw(api, order, stage="trial", count=2)
            good(api.call("POST", f"/api/studio/art/orders/{order}/pick", {"call": trial["calls"][0]["id"]}))
            done = draw(api, order, stage="batch", parts=PARTS, outfits=["червоний шарф"])
            assert not done["lack"] and {c["fit"] for c in done["calls"] if c["part"] != "trial"} == {"ok"}, done
            key = good(api.call("POST", f"/api/studio/art/orders/{order}/library", {}))["key"]
            assert lib.wear("art_" + key[:24]).get("error"), "worn without a decision about the rights"
            good(lib.decide(key))
            good(lib.wear("art_" + key[:24]))
            say("Набір з", len(cloud.taken), "запитів у бібліотеці, межа", done["max_calls"])

            row = pilot.one(api, root, brand, topic, model, OUT, texts=False)
            now = video(root, row["video"])
            sheet(now, name)
            hosted = [s for s in now["stage"].values() if s.get("host")]
            worn = layers(now)
            assert {w["outfit"] for w in worn.values()} == {"outfit_1.png"}, worn  # the ordered clothes, from the first scene to the last
            assert now["status"] == "READY" and hosted and all(s["host"] == "art_" + key[:24] or key in json.dumps(s) for s in hosted), (now["error_reason"], hosted)
            with database(root) as db:
                sent, paid = (db.execute(q).fetchone()[0] for q in ("SELECT count(*) FROM publications", "SELECT coalesce(sum(cost_micro),0) FROM llm_usage"))
            assert (sent, paid, cloud.strange) == (0, 0, []) and len(cloud.taken) == 2 + len(PARTS)
            say("Відео готове:", row["score"], "балів,", row["length_sec"], "с, сцен із ведучим", len(hosted), "· шари", worn, "· публікацій 0")


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    shared.OUT = OUT  # the contact sheets of the shared helper
    if len(names := sys.argv[1:] or TOPICS) == 1:
        return film(names[0])
    jobs = [subprocess.Popen([sys.executable, "-X", "utf8", __file__, name], stdin=subprocess.DEVNULL) for name in names]
    codes = [j.wait() for j in jobs]
    sys.exit(any(codes))


if __name__ == "__main__":
    main()
