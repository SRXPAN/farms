"""The stand-in for the language model of the pilot: a local server that answers with the prepared texts.

It proves the pipeline, not a model: the texts of tests/fixtures/pilot are written by hand, so the quality of
a real model stays unmeasured. Nobody here has watched the video either: the final reviewer is out unless a test of the
mechanics asks for its prepared "no problems" with vouch=True. Such an answer is never a proof of good content.
"""

import json
import re
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

FACT = re.compile(r'^\["(F\d+)","(\w+)","((?:[^"\\]|\\.)*)"', re.MULTILINE)


def visual(line: list) -> str:
    return line[4].split("|", 1)[1] if len(line) > 4 and line[4] else "the drawn narrator explains it"


def concept(topic: dict, facts: list) -> dict:
    used = [i for i, text in facts for line in topic["lines"] if len(line) > 3 and line[3] and line[3].lower() in text.lower()]
    return {
        "genre": topic["genre"], "title": topic["title"], "hook": topic["lines"][0][2], "promise": topic["promise"],
        "answer": topic["answer"], "facts": sorted(set(used)), "benefit": "зрозуміти це за пів хвилини", "fit": 3,
    }


def script(topic: dict, facts: list) -> dict:
    scenes = []
    for line in topic["lines"]:
        key = line[3].lower() if len(line) > 3 else ""
        shown = len(line) > 4 and bool(line[4])
        scene = {
            "role": line[0], "stance": line[1], "narration": line[2], "link": "веде думку далі", "visual": visual(line),
            "facts": [i for i, text in facts if key and key in text.lower()][:1], "mood": "calm", "keywords": [],
            "need": {"kind": "illustration" if shown else "host", "objects": [], "similar": True},
        }
        if len(line) > 6 and line[6]:
            turns = [{"who": who, "text": text} for who, text in line[6]]
            scene["show"] = {"type": "dialogue", "emotion": "humor", "turns": turns, "guest": topic.get("guest", "")}
        elif len(line) > 5 and line[5]:
            scene["show"] = {"type": "scheme", "emotion": "neutral", "graphic": line[5]}
            scene["need"]["kind"] = "scheme"
        scenes.append(scene)
    return {"hook_text": topic["hook"], "caption_text": topic["caption"], "hashtags": ["#пілот"], "scenes": scenes}


class Model:
    """Counts every call by its kind, so a repeated montage can prove that it asked nobody."""

    def __init__(self, topics: list, journal=None, vouch: bool = False):
        self.vouch = vouch
        self.topics, self.calls, self.lock, self.journal = topics, {}, threading.Lock(), journal
        model = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                self.reply({"data": [{"id": "prepared"}]})

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                content = body["messages"][-1]["content"]
                prompt = content if isinstance(content, str) else content[0].get("text", "")
                got = model.answer(prompt)
                if got is None:
                    return self.reply({"error": {"message": "nobody has watched this video"}}, 503)
                answer = json.dumps(got, ensure_ascii=False)
                usage = {"prompt_tokens": len(prompt) // 4, "completion_tokens": len(answer) // 4}
                self.reply({"choices": [{"message": {"content": answer}}], "usage": usage})

            def reply(self, data, status=200):
                raw = json.dumps(data).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(raw)))
                self.end_headers()
                self.wfile.write(raw)

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self.server.server_port}/v1"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def count(self, kind: str) -> None:
        with self.lock:
            self.calls[kind] = self.calls.get(kind, 0) + 1

    def answer(self, prompt: str) -> dict | None:
        topic = next((t for t in self.topics if t["topic"] in prompt or t["lines"][0][2] in prompt or t["lines"][-1][2] in prompt), None)
        kind, out = "other", {}
        facts = [(i, json.loads(f'"{text}"')) for i, status, text in FACT.findall(prompt) if status != "conflict"]
        if prompt.startswith("You plan short vertical videos") and topic:
            kind, out = "concept", {"concepts": [concept(topic, facts)]}
        elif prompt.startswith("You write one short vertical video") and topic:
            kind, out = "script", script(topic, facts)
        elif prompt.startswith("You are a strict, independent editor"):
            kind, out = "editor", {"problems": []}
        elif prompt.startswith("You are the final reviewer"):
            kind, out = "final", {"problems": []} if self.vouch else None
        elif prompt.startswith("You fix marked parts"):
            kind = "fix"  # nothing is prepared: a text that breaks a rule waits for its author
        self.count(kind)
        if self.journal:
            with self.lock, self.journal.open("a", encoding="utf8") as f:
                f.write(json.dumps({"kind": kind, "topic": topic and topic["id"], "prompt": prompt, "answer": out}, ensure_ascii=False) + "\n")
        return out
