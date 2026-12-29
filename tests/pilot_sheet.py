"""Counts a finished pilot and makes the page for the person who watches it.

  pilot_sheet.py temp/pilot                          summary.json by the six groups and review.html beside the videos
  pilot_sheet.py temp/pilot --answers answers.json   the same with the answers saved from that page

The denominator is always the thirty topics: a topic without a video is counted and never replaced. What only a person may
say stays empty until the answers come: nobody has watched is not the same as good. A state or a score the test has prepared
for itself is refused, and "measured" holds only what the program has counted: it does not say that a picture is right.
"""

import argparse
import html
import json
import sys
from collections import Counter, defaultdict
from itertools import groupby
from pathlib import Path

import editorial_pilot as pilot

GROUPS = {"games": "Ігри", "news": "Новини", "history": "Історія", "facts": "Факти", "fun": "Розваги", "science": "Наука"}
QUESTIONS = {"story": "Зрозумілі початок, розвиток і відповідь?", "as_is": "Можна брати без ручного перемонтажу?", "voice": "Голос і вимова придатні?"}
GOALS = {"as_is": 24, "story": 27}


def rows_of(folder: Path) -> list:
    out = []
    for t in pilot.topics():
        file = folder / f"{t['id']}.json"
        row = json.loads(file.read_text(encoding="utf8")) if file.is_file() else {"status": "missing"}
        cuts = folder / f"cuts_{t['id']}.json"
        if "parts" not in row and cuts.is_file():
            row["parts"] = pilot.parts_of(json.loads(cuts.read_text(encoding="utf8")))
        out.append({k: t[k] for k in ("id", "group", "topic", "genre", "show", "control")} | row | {"mp4": (folder / f"{t['id']}.mp4").is_file()})
    return out


def measured(some: list) -> dict:
    """Counts of the finished scenes: how they are shown, what the host hides and who speaks."""
    films = [r.get("stage") or [] for r in some if r["mp4"]]
    scenes, longest = [s for f in films for s in f], []
    for f in films:
        views = [f"{s['type']}:{s.get('graphic') or ''}" if s["type"] != "shot" else f"shot:{s['shot']}" for s in f]
        longest.append(max((len(list(g)) for _, g in groupby(views)), default=0))
    corners, scores = [s for s in scenes if s["type"] == "corner"], [s["score"] for s in scenes if s.get("shot") and s.get("score") is not None]
    return {
        "views": dict(Counter(s["type"] for s in scenes)), "only_host": sum(bool(f) and all(s["type"] == "host" for s in f) for f in films), "longest_same_view": max(longest, default=0),
        "corners": len(corners), "host_left_a_corner": sum(not s["host"] for s in corners), "most_hidden": max((s["hides"] for s in corners if s["host"]), default=0),
        "lowest_likeness": min(scores, default=None), "pictures_nobody_looked_at": sum(bool(s.get("shot")) for s in scenes),
        "second_voice": sum(bool((r.get("speech") or {}).get("guest_voice")) for r in some), "voice_problems": sum(len((r.get("speech") or {}).get("problems") or []) for r in some),
    }


def count(rows: list, answers: dict) -> dict:
    if praised := [r["id"] for r in rows if r.get("vouched")]:
        sys.exit(f"Оцінки цих роликів тест поставив собі сам, рахувати їх не можна: {', '.join(praised)}")

    def part(some: list) -> dict:
        watched = [r for r in some if r["id"] in answers]
        said = {q: sum(answers[r["id"]].get(q) == "yes" for r in watched) for q in QUESTIONS}
        scenes = [v for r in watched for v in (answers[r["id"]].get("scenes") or {}).values()]
        return {
            "planned": len(some), "videos": sum(r["mp4"] for r in some), "states": {s: sum((r.get("state") or "no_video") == s for r in some) for s in sorted({r.get("state") or "no_video" for r in some})},
            "accepted_by_rules": sum(r.get("approval") == "auto" for r in some), "repairs": sum(r.get("repairs") or 0 for r in some),
            "scenes": sum(len(r.get("parts") or []) for r in some), "minutes_of_work": round(sum(r.get("sec") or 0 for r in some) / 60, 1),
            "seconds_of_video": round(sum(r.get("length_sec") or 0 for r in some), 1), "paid_micro": sum((r.get("usage") or {}).get("cost_micro") or 0 for r in some),
            "measured": measured(some), "watched": len(watched), **{f"person_{q}": said[q] if watched else None for q in QUESTIONS},
            "scenes_fit": scenes.count("yes"), "scenes_watched": len(scenes), "fit_share": round(scenes.count("yes") / len(scenes), 3) if scenes else None,
        }

    groups = defaultdict(list)
    for r in rows:
        groups[r["group"]].append(r)
    total = part(rows)
    total["goals"] = {q: f"{total['person_' + q]}/{len(rows)}, потрібно {n}" if total["watched"] == len(rows) else f"не оцінено: переглянуто {total['watched']} із {len(rows)}" for q, n in GOALS.items()}
    return {"all": total, "groups": {g: part(groups[g]) for g in GROUPS}, "not_finished": [{"id": r["id"], "why": str(r.get("stop") or r.get("error") or "")[:400]} for r in rows if not r["mp4"]]}


PAGE = """<!DOCTYPE html><html lang="uk"><meta charset="utf-8"><title>Перегляд пілота</title><style>
body{font:15px/1.45 system-ui;margin:0 auto;max-width:1080px;padding:20px;background:#0f0f0f;color:#f1f1f1}section{display:flex;gap:20px;border-top:1px solid #3f3f3f;padding:20px 0}
video{width:270px;height:480px;background:#000;flex:none}h2{font-size:18px;margin:0 0 4px}small{color:#aaa}label{margin-right:12px}li{margin:6px 0}button.at{background:#272727;color:#fff;border:0;border-radius:12px;padding:2px 10px;cursor:pointer}
header{position:sticky;top:0;background:#0f0f0f;padding:10px 0;z-index:1}#save{background:#f1f1f1;color:#0f0f0f;border:0;border-radius:18px;padding:8px 18px;font-weight:600;cursor:pointer}</style>
<header><button id="save">Зберегти відповіді</button> <span id="n"></span></header>
<p>Кожен ролик перегляньте до кінця. «Так» біля сцени означає, що картинка відповідає репліці. Відповіді лишаються в браузері, файл answers.json зберігає кнопка.</p>%s
<script>const K='pilot-answers',a=JSON.parse(localStorage.getItem(K)||'{}');
const put=()=>{localStorage.setItem(K,JSON.stringify(a));document.getElementById('n').textContent='Оцінено: '+Object.keys(a).length+' із 30'};
for(const i of document.querySelectorAll('input[type=radio]')){const{id,q,s}=i.dataset,o=a[id]||{};if((s?(o.scenes||{})[s]:o[q])===i.value)i.checked=true;
i.onchange=()=>{const r=a[id]=a[id]||{};if(s)(r.scenes=r.scenes||{})[s]=i.value;else r[q]=i.value;put()}}
for(const b of document.querySelectorAll('.at'))b.onclick=()=>{const v=b.closest('section').querySelector('video');v.currentTime=+b.dataset.t;v.play()};
document.getElementById('save').onclick=()=>{const l=document.createElement('a');l.href=URL.createObjectURL(new Blob([JSON.stringify(a,null,1)],{type:'application/json'}));l.download='answers.json';l.click()};put()</script></html>"""


def page(rows: list) -> str:
    def ask(row: str, q: str, s: str = "") -> str:
        name = f"{row}-{q}{s}"
        return "".join(f'<label><input type="radio" name="{name}" data-id="{row}" data-q="{q}" data-s="{s}" value="{v}"> {t}</label>' for v, t in (("yes", "так"), ("no", "ні")))

    out = []
    for r in rows:
        head = f"<h2>{r['id']}. {html.escape(r['topic'])}</h2><small>{GROUPS[r['group']]} · {html.escape(r['control'])}</small>"
        if not r["mp4"]:
            out.append(f"<section><div>{head}<p>Ролика немає. {html.escape(str(r.get('stop') or r.get('error') or '')[:300])}</p></div></section>")
            continue
        scenes = "".join(f'<li><button class="at" data-t="{p["start"]}">{p["start"]:.0f} с</button> {html.escape(p["say"])}<br>{ask(r["id"], "scene", str(p["scene"]))}</li>' for p in r.get("parts") or [])
        asks = "".join(f"<p>{t}<br>{ask(r['id'], q)}</p>" for q, t in QUESTIONS.items())
        out.append(f'<section><video src="{r["id"]}.mp4" controls preload="none"></video><div>{head}{asks}<ol>{scenes}</ol></div></section>')
    return PAGE % "".join(out)


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("folder", type=Path)
    args.add_argument("--answers", type=Path)
    a = args.parse_args()
    rows = rows_of(a.folder)
    got = count(rows, json.loads(a.answers.read_text(encoding="utf8")) if a.answers else {})
    (a.folder / "summary.json").write_text(json.dumps(got, ensure_ascii=False, indent=1), encoding="utf8")
    (a.folder / "review.html").write_text(page(rows), encoding="utf8")
    print(json.dumps(got, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
