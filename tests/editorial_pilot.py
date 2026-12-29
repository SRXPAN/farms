"""The offline pilot of docs/editorial/acceptance.md: thirty topics from the question to a checked video.

  editorial_pilot.py [--farms 3] [--only N1,F4] [--texts] [--out temp/pilot]

Real: research over prepared local articles, script rules, Piper, FFmpeg, CLIP, the check of the finished file.
Prepared: the texts of the model and the pictures. Not measured: whether a picture suits its line and whether the video is
good to watch, because no model and no person has looked. So an honest video of the pilot ends as "unchecked" and waits for
a person: see pilot_sheet.py. Nothing leaves the machine and nothing is published.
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
from datetime import UTC, datetime, timedelta
from pathlib import Path

import pilot_clips
from pilot_model import Model
from workbench_farm import BASE, database, insert, running, stamp

DATA = Path(__file__).parent / "fixtures/pilot"
MONTHS = ["січня", "лютого", "березня", "квітня", "травня", "червня", "липня", "серпня", "вересня", "жовтня", "листопада", "грудня"]
WAIT = 900


def topics(only: str = "") -> list:
    order = ["games", "news", "history", "facts", "fun", "science"]
    out = [t | {"group": g} for g in order for t in json.loads((DATA / f"{g}.json").read_text(encoding="utf8"))]
    wanted = [x for x in only.upper().split(",") if x]
    return [t for t in out if not wanted or t["id"] in wanted]


class Client:
    def __init__(self, url: str):
        self.url = url.rstrip("/")

    def call(self, method: str, path: str, data=None):
        body = json.dumps(data).encode() if data is not None else None
        head = {"X-Factory-UI": "1", "Origin": self.url, "Content-Type": "application/json"}
        try:
            with urllib.request.urlopen(urllib.request.Request(self.url + path, body, head, method=method), timeout=180) as r:
                return json.loads(r.read() or b"null")
        except urllib.error.HTTPError as e:
            return {"error": e.code, **json.loads(e.read() or b"{}")}

    def idle(self) -> dict:
        end = time.monotonic() + WAIT
        while time.monotonic() < end:
            state = self.call("GET", "/api/run")
            if not state.get("running"):
                return state
            time.sleep(0.5)
        raise TimeoutError("конвеєр не завершив роботу")


# The real libraries are never asked: the search always comes back empty and the pipeline has to cope with it.
SCOUT = 'import json, sys\nsys.stdin.read()\nprint(json.dumps({"type": "result", "ok": True, "data": {"videos": [], "shots": [], "sheets": []}}))\n'


def prepare(root: Path) -> None:
    for folder in ("piper", "clip", "fastembed"):
        shutil.copytree(BASE / "tools/models" / folder, root / "tools/models" / folder, copy_function=os.link)
    for folder in ("mutator/tts", "renderer/ffmpeg_stable_ts", "ingestion/semantic_embed", "ingestion/footage_scout"):
        src, target = BASE / "adapters" / folder, root / "adapters" / folder
        (target / ".venv").mkdir(parents=True)  # the core only looks whether the adapter is installed
        manifest = json.loads((src / "adapter.json").read_text(encoding="utf8"))
        manifest["entry_command"] = [str(src / ".venv/Scripts/python.exe"), str(target / "scout.py" if "scout" in folder else src / "main.py")]
        (target / "adapter.json").write_text(json.dumps(manifest), encoding="utf8")
    (root / "adapters/ingestion/footage_scout/scout.py").write_text(SCOUT, encoding="utf8")


def articles(root: Path, brand: str, topic: dict) -> None:
    """Dated training messages: every age is counted from the start of the pilot."""
    now = datetime.now(UTC)
    day = (now + timedelta(days=1)).date()
    event = f"{day.day} {MONTHS[day.month - 1]} {day.year}"
    ts = stamp(now)
    with database(root) as db:
        db.execute("INSERT INTO brand_feeds(id,brand_id,provider,target,status,created_at,updated_at) VALUES(?,?,'hackernews','pilot','ACTIVE',?,?)", ("feed_" + brand, brand, ts, ts))
        for n, (site, ago, text) in enumerate(topic["sources"]):
            site, _, tail = site.partition("/")
            domain = {"primary": "city.example.org", "paper": "paper.example.com"}[site]
            key, url = f"{topic['id'].lower()}_{n}", f"https://{domain}/{topic['id'].lower()}{tail and '-' + tail}"
            insert(db, "feed_items", id="it_" + key, feed_id="feed_" + brand, brand_id=brand, external_id=key, title=topic["topic"], title_fp="fp" + key, url=url, status="NEW", created_at=ts)
            insert(db, "feed_article_facts", feed_item_id="it_" + key, source_url=url, domain=domain, title=topic["topic"], author="Навчальне джерело",
                   published_date=(now - timedelta(days=ago)).strftime("%Y-%m-%d"), extracted_text=text.replace("{event}", event), headline_only=0, extracted_at=ts)


def parts_of(made: dict) -> list:
    """Where every scene stands in the film and what is said there, for the person who watches it."""
    spans = {}
    for c in made.get("cuts") or []:
        n = max(1, c.get("scene", 0))
        spans[n] = (spans.get(n, (c["start_ms"],))[0], c["end_ms"])
    return [{"scene": n, "start": a / 1000, "end": b / 1000, "say": made["scenes"][n - 1]["narration"], "show": (made["scenes"][n - 1].get("show") or {}).get("type")} for n, (a, b) in sorted(spans.items())]


def seen_of(scenes: list, manifest: dict) -> list:
    """What the program itself has measured about every scene: how it is shown, where the host stands and how near the
    local model finds the shot to its words. None of it says that the picture is right: that needs somebody who looks."""
    cuts = {c["scene"]: c for c in manifest.get("stage") or []}
    out = []
    for n, s in enumerate(scenes, 1):
        c, pick = cuts.get(n, {}), s.get("pick") or {}
        out.append({"scene": n, "type": c.get("type"), "graphic": c.get("graphic"), "host": c.get("host", False), "side": c.get("side"), "hides": c.get("hides", 0),
                    "problem": c.get("problem"), "shot": pick.get("shot"), "score": pick.get("score"), "state": pick.get("state")})
    return out


def film_of(root: Path, topic_id: str):
    with database(root) as db:
        return db.execute(
            "SELECT v.id,v.status,v.qc_status,v.qc_report,v.render_manifest,v.script_json,v.video_path,v.error_reason,v.duration_sec "
            "FROM variants v JOIN source_clips c ON c.id=v.clip_id WHERE c.source_id=? ORDER BY v.created_at DESC LIMIT 1", ("src_" + topic_id,)).fetchone()


def author(api: Client, video: str, topic: dict) -> list:
    """The program stopped and asks a person to look at the shots. The person here knows which picture was made for which
    words, chooses it the way the editor does, and starts the montage. The scenes changed by hand are named in the result."""
    path = f"/api/variants/{video}/storyboard"
    edit, changed = api.call("GET", path)["edit"], []
    for n, scene in enumerate(edit["scenes"]):
        meant = f"shot_{topic['id'].lower()}_{n}"
        if scene.get("shot_id") and scene["shot_id"] != meant:
            scene["shot_id"] = meant
            changed.append(n + 1)
    assert not (told := api.call("PUT", path, edit)).get("error"), told
    api.idle()
    return changed


def one(api: Client, root: Path, brand: str, topic: dict, model: Model, out: Path, texts: bool) -> dict:
    began, row = time.monotonic(), {k: topic[k] for k in ("id", "group", "topic", "genre", "show", "control")}
    made = api.call("POST", "/api/topics", {"brand_id": brand, "query": topic["topic"], "modifiers": []})
    articles(root, brand, topic)
    if topic["kind"]:
        ask = {"kind": topic["kind"], "urls": [], "wiki": False, "days": 3650 if topic["kind"] == "explain" else 30}
        found = api.call("POST", "/api/research", {"brand_id": brand, "topic_id": made["id"], "settings": ask, "revision": 0, "refresh": False})
        report = found.get("report") or {}
        row["research"] = {"claims": [(c["id"], c["status"], c["text"]) for c in report.get("claims") or []], "error": found.get("error_reason") or found.get("message") or found.get("error")}
    row["shots"] = 0 if texts else pilot_clips.footage(root, brand, made["id"], topic, pilot_clips.VOUCHED if model.vouch else pilot_clips.UNSEEN)
    for n in range(len(topic["lines"])) if row["shots"] else ():
        api.call("PUT", f"/api/shots/shot_{topic['id'].lower()}_{n}/rights", {"kind": "own"})
    before = dict(model.calls)
    order = {"count": 1, "draft": texts, "genre": topic["genre"], "duration_preset": "by_content", "show_style": topic["show"]}
    started = api.call("POST", f"/api/topics/{made['id']}/generate", order)
    state = api.idle()
    row["model_calls"] = {k: v - before.get(k, 0) for k, v in model.calls.items() if v - before.get(k, 0)}
    found = film_of(root, made["id"])
    if found and not found[6] and "перегляньте кадри" in (found[7] or ""):
        row["asked_person"] = found[7]
        row["changed_by_hand"] = author(api, found[0], topic)
        found = film_of(root, made["id"])
    if not found:
        reason = started.get("message") or started.get("error_reason") or started.get("error") or json.dumps(state.get("last") or state, ensure_ascii=False)[:600]
        return row | {"status": "no_video", "stop": reason, "sec": round(time.monotonic() - began, 1)}
    video, status, qc, qc_report, manifest, script, path, error, length = found
    script, manifest = json.loads(script), json.loads(manifest or "{}")
    spoken = " ".join(s["narration"] for s in script["scenes"])
    row |= {
        "video": video, "status": status, "qc": qc, "error": error, "length_sec": length, "scenes": len(script["scenes"]),
        "voice": manifest.get("voice"), "answer_kept": script["scenes"][-1]["narration"] == topic["lines"][-1][2],
        "forbidden": [x for x in topic.get("never", []) if x in spoken + script["caption_text"]],
        "vouched": model.vouch, "parts": parts_of({"cuts": manifest.get("cuts"), "scenes": script["scenes"]}),
        "shown": [(s.get("show") or {}).get("type") + (":" + s["show"]["graphic"]["kind"] if s["show"].get("graphic") else "") for s in script["scenes"] if s.get("show")],
    }
    row["stage"] = seen_of(script["scenes"], manifest)
    row["speech"] = {k: (manifest.get("speech") or {}).get(k) for k in ("mode", "guest_voice", "spoken", "problems", "control", "control_skipped")} | {"captions": bool(manifest.get("captions")), "drift_ms": manifest.get("drift_ms")}
    if qc == "FAILED":
        row["qc_reasons"] = json.loads(qc_report or "{}").get("reasons")
    review = api.call("GET", f"/api/variants/{video}/review")
    if decision := review.get("decision"):
        row |= {
            "state": decision["state"], "score": decision["score"], "checked": decision["checked"], "approval": review["approval"],
            "marks": [(m["id"], m["points"], m["checked"]) for m in decision["marks"]],
            "findings": [{k: f.get(k) for k in ("level", "code", "scene", "at_ms", "why", "by")} for f in decision["findings"]],
        }
    row |= {"repairs": len(review.get("repairs") or []), "usage": review.get("usage"), "sec": round(time.monotonic() - began, 1)}
    if path and Path(path).is_file():
        shutil.copyfile(path, out / f"{topic['id']}.mp4")
    return row


def environment(model: Model) -> dict:
    return {"LLM_BASE_URL": model.url, "LLM_MODEL": "prepared", "RESEARCH_PRIMARY": "city.example.org", "RESEARCH_NEWS": "paper.example.com", "UV_NO_SYNC": "1"}


def brand_for(api: Client, topic: dict) -> str:
    """Every topic has its own brand: the news archive of a brand is shared by its topics."""
    new = {"name": f"Ліхтар {topic['id']}", "slug": topic["id"].lower(), "market_country": "UA", "niche": "Пояснення", "language": "uk-UA"}
    brand = api.call("POST", "/api/brands", new)["id"]
    if topic.get("mascot"):
        host = api.call("GET", f"/api/studio/host?brand={brand}")["settings"] | {"mascot": topic["mascot"]}
        assert not api.call("PUT", "/api/studio/host", {"brand_id": brand, "settings": host}).get("error")
    # The owner of this farm allows the rules to approve. Nothing can be published: the brand has no channel.
    api.call("PUT", "/api/studio/node/settings", {"type": "qc", "brand_id": brand, "settings": {"auto_editor": True, "auto_approve_policy": "qc_pass"}})
    api.call("PUT", f"/api/brands/{brand}/qc-retry", {"enabled": True})  # and to repair a video twice at most
    return brand


def farm(list_: list, out: Path, texts: bool) -> None:
    """One isolated farm: its own database, cache, media and stand-in model."""
    model = Model(list_, out / f"model_{list_[0]['id']}.jsonl")
    with tempfile.TemporaryDirectory(prefix="pilot_", ignore_cleanup_errors=True) as tmp:
        root = Path(tmp).resolve()
        with running(root, prepare, **environment(model)) as url:
            api = Client(url)
            for topic in list_:
                try:
                    brand = brand_for(api, topic)
                    row = one(api, root, brand, topic, model, out, texts)
                except Exception as e:  # noqa: BLE001 - one broken topic must not hide the others
                    row = {k: topic[k] for k in ("id", "group", "topic", "genre", "show")} | {"status": "harness_error", "stop": repr(e)}
                (out / f"{topic['id']}.json").write_text(json.dumps(row, ensure_ascii=False, indent=1), encoding="utf8")
                print(topic["id"], row["status"], row.get("state"), row.get("score"), row.get("sec"), str(row.get("stop") or row.get("error") or "")[:300], flush=True)
            with database(root) as db:
                facts = {"publications": db.execute("SELECT count(*) FROM publications").fetchone()[0],
                         "paid_micro": db.execute("SELECT coalesce(sum(cost_micro),0) FROM llm_usage").fetchone()[0]}
            facts["cost"] = api.call("GET", "/api/economics/videos?month=" + datetime.now(UTC).strftime("%Y-%m"))
            (out / f"farm_{list_[0]['id']}.json").write_text(json.dumps(facts, ensure_ascii=False, indent=1), encoding="utf8")
            shutil.copyfile(root / "logs/factory.log", out / f"farm_{list_[0]['id']}.log")


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("--farms", type=int, default=3)
    args.add_argument("--only", default="")
    args.add_argument("--texts", action="store_true", help="stop at the finished script")
    args.add_argument("--out", type=Path, default=BASE / "temp/pilot")
    args.add_argument("--single", action="store_true", help=argparse.SUPPRESS)
    a = args.parse_args()
    chosen = topics(a.only)
    a.out.mkdir(parents=True, exist_ok=True)
    if a.single or a.farms < 2 or len(chosen) < 2:
        return farm(chosen, a.out.resolve(), a.texts)
    began = time.monotonic()
    parts = [chosen[i :: a.farms] for i in range(min(a.farms, len(chosen)))]
    flags = ["--single", "--out", str(a.out.resolve()), *(["--texts"] if a.texts else [])]
    jobs = [subprocess.Popen([sys.executable, "-X", "utf8", __file__, *flags, "--only", ",".join(t["id"] for t in p)], stdin=subprocess.DEVNULL) for p in parts]
    failed = [j.wait() for j in jobs]
    print(f"Тем: {len(chosen)}, ферм: {len(parts)}, {time.monotonic() - began:.0f} с, коди {failed}", flush=True)
    sys.exit(any(failed))


if __name__ == "__main__":
    main()
