"""Shows the finished videos of the pilot to a real local model and writes down what it sees.

  pilot_eyes.py temp/pilot [--only H3,F5]

For every scene the model gets one frame and the spoken line and says whether the picture helps the line. The same line
with the frame of another topic is asked too: if the model lets the foreign pictures through, its praise is worth nothing,
so both shares stand side by side. The answers are written to eyes.json. They are the opinion of one small model about
still frames, not of a person who has watched the video.

Only a model already loaded in LM Studio on this computer is asked, so nothing is paid, sent out or loaded.
"""

import argparse
import base64
import json
import subprocess
import sys
import urllib.request
from pathlib import Path

HOME = "http://127.0.0.1:1234"
ASK = """The picture is one frame of a short vertical video. While it is on the screen a narrator says (translate it for yourself):
"{say}"
The topic of the video: "{topic}".
First name what is really visible. Then judge strictly: does this frame show or explain THIS line? A cartoon narrator who only
stands there is "host". Words on the frame are the subtitles of the line, they prove nothing.
Answer with one JSON object and nothing else:
{{"seen": "8 to 20 words", "fits": "yes" | "partly" | "no" | "host", "why": "one short sentence"}}"""


def loaded() -> str:
    with urllib.request.urlopen(HOME + "/api/v0/models", timeout=5) as r:
        found = [m["id"] for m in json.load(r)["data"] if m.get("type") == "vlm" and m.get("state") == "loaded"]
    if not found:
        sys.exit("SKIP: у LM Studio не завантажено модель, яка бачить картинки. Це не PASS.")
    return found[0]


def frame(video: Path, at: float) -> bytes:
    return subprocess.run(["ffmpeg", "-v", "error", "-ss", f"{at:.2f}", "-i", str(video), "-frames:v", "1", "-vf", "scale=432:768", "-q:v", "4", "-f", "mjpeg", "-"],
                          capture_output=True, check=True).stdout


def look(model: str, picture: bytes, say: str, topic: str) -> dict:
    content = [{"type": "text", "text": ASK.format(say=say, topic=topic)}, {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64," + base64.b64encode(picture).decode()}}]
    body = {"model": model, "temperature": 0, "max_tokens": 1500, "messages": [{"role": "user", "content": content}], "reasoning_effort": "none"}
    with urllib.request.urlopen(urllib.request.Request(HOME + "/v1/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"}), timeout=180) as r:
        text = json.load(r)["choices"][0]["message"]["content"]
    try:
        out = json.loads(text[text.index("{") : text.rindex("}") + 1])
    except ValueError:
        return {"seen": text[-200:], "fits": "unknown", "why": "відповідь не прочитано"}
    return {k: str(out.get(k, ""))[:300] for k in ("seen", "fits", "why")}


def shares(rows: list, key: str) -> dict:
    return {v: sum(r[key]["fits"] == v for r in rows if key in r) for v in ("yes", "partly", "no", "host", "unknown")}


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("folder", type=Path)
    args.add_argument("--only", default="")
    a = args.parse_args()
    model, films = loaded(), []
    for file in sorted(a.folder.glob("??.json")):
        row = json.loads(file.read_text(encoding="utf8"))
        if row.get("parts") and (a.folder / f"{file.stem}.mp4").is_file() and (not a.only or file.stem in a.only.split(",")):
            films.append(row)
    rows = []
    for n, film in enumerate(films):
        other = films[(n + 1) % len(films)]
        kinds = {s["scene"]: s for s in film.get("stage") or []}
        for k, p in enumerate(film["parts"]):
            row = {"id": film["id"], "scene": p["scene"], "type": kinds.get(p["scene"], {}).get("type"), "say": p["say"]}
            # Late in the scene: the drawing of a card has finished by then.
            row["own"] = look(model, frame(a.folder / f"{film['id']}.mp4", p["start"] + (p["end"] - p["start"]) * 0.7), p["say"], film["topic"])
            if len(films) > 1 and k % 2 == 0:
                q = other["parts"][k % len(other["parts"])]
                row["foreign"] = look(model, frame(a.folder / f"{other['id']}.mp4", q["start"] + (q["end"] - q["start"]) * 0.7), p["say"], film["topic"])
            rows.append(row)
            print(film["id"], p["scene"], row["type"], row["own"]["fits"], "|", row["own"]["seen"], "|", row.get("foreign", {}).get("fits", ""), flush=True)
    total = {"model": model, "scenes": len(rows), "own": shares(rows, "own"), "foreign": shares(rows, "foreign")}
    (a.folder / "eyes.json").write_text(json.dumps({"total": total, "scenes": rows}, ensure_ascii=False, indent=1), encoding="utf8")
    print(json.dumps(total, ensure_ascii=False))


if __name__ == "__main__":
    main()
