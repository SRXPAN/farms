"""fal.ai as the program sees it, on this computer. Every request that would cost money is counted, none leaves the machine."""

import json
import subprocess
import threading
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from workbench_farm import BASE

KEY = "fal_control_" + "7c1d" * 6
RENDERER = BASE / "adapters/renderer/ffmpeg_stable_ts"
# Words of a request and the drawing a good model returns for them. The rest of the request is the same for all.
ASKS = {"Front view": "trial", "eyes are closed": "eyes_closed", "happy smiling arcs": "eyes_happy", "wide open in surprise": "eyes_wide",
        "mouth is wide open": "mouth_D", "half open": "mouth_C", "round open O": "mouth_E", "waves": "body_wave", "points to the side": "body_point", "wears": "outfit_1"}
DRAW = """import sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from art_shots import parts, shot
out = Path(sys.argv[2])
for i in range(4):
    shot(out / f"trial{i}.png", shift=(3 * i, 0))
shot(out / "bad.png", eyes="happy", zoom=0.6)
parts(out)
"""


def drawings(folder: Path) -> dict:
    """The mascot of the program redrawn like the output of a model, in the environment that has the libraries."""
    folder.mkdir(parents=True)
    subprocess.run([RENDERER / ".venv/Scripts/python.exe", "-X", "utf8", "-c", DRAW, RENDERER / "tests", folder], check=True)
    return {p.stem: p.read_bytes() for p in folder.glob("*.png")}


class Cloud(ThreadingHTTPServer):
    """hold keeps requests in the queue, lose breaks that many answers, spoil returns a wrong drawing once for a part."""

    daemon_threads = True

    def __init__(self, shots: dict):
        super().__init__(("127.0.0.1", 0), Answer)
        self.shots, self.taken, self.files, self.strange = shots, [], {}, []
        self.hold, self.lose, self.spoil, self.price, self.cancels = False, 0, set(), 0.01, 0
        self.lock = threading.RLock()
        self.address = f"http://127.0.0.1:{self.server_address[1]}"
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def active(self) -> int:
        return sum(not r["over"] for r in self.taken)

    def parts(self) -> list:
        return [r["part"] for r in self.taken]

    def add(self, model: str, ask: dict) -> dict:
        part = next(name for words, name in ASKS.items() if words in ask["prompt"])
        shot = f"trial{self.parts().count(part) % 4}" if part == "trial" else part
        if part in self.spoil:
            self.spoil.discard(part)
            shot = "bad"
        row = {"id": str(uuid.uuid4()), "model": model, "in": ask, "part": part, "over": "", "polls": 0}
        self.files[f"/files/{row['id']}.png"] = self.shots[shot]
        self.taken.append(row)
        return row


class Answer(BaseHTTPRequestHandler):
    def reply(self, status: int, body) -> None:
        raw = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "image/png" if isinstance(body, bytes) else "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def handle_all(self) -> None:
        cloud, url = self.server, urlsplit(self.path)
        _, host, path = url.path.split("/", 2)
        body, key = self.rfile.read(int(self.headers.get("Content-Length") or 0)), self.headers.get("Authorization", "")
        with cloud.lock:
            if host.endswith("fal.media"):
                if key:
                    cloud.strange.append("the key went to a file host")
                if self.command == "PUT":
                    cloud.files["/" + path] = body
                    return self.reply(200, {})
                return self.reply(200, cloud.files["/" + path]) if "/" + path in cloud.files else self.reply(404, {})
            if key != "Key " + KEY:
                return self.reply(401, {"error": {"type": "authorization_error"}})
            if host == "rest.fal.ai":
                link = f"https://v3b.fal.media/files/in/{uuid.uuid4()}.png"
                return self.reply(200, {"upload_url": link, "file_url": link})
            query = parse_qs(url.query)
            if host == "api.fal.ai" and path.endswith("/pricing"):
                return self.reply(200, {"prices": [{"endpoint_id": e, "unit_price": cloud.price, "unit": "megapixels", "currency": "USD"}
                                                   for e in query["endpoint_id"][0].split(",")]})
            if host == "api.fal.ai":
                return self.reply(200, {"items": [self.found(r) for r in cloud.taken if not cloud.hold and r["model"] == query["endpoint_id"][0]]})
            return self.queue(path, body)

    def output(self, row: dict) -> dict:
        return {"images": [{"url": f"https://v3b.fal.media/files/{row['id']}.png"}], "seed": row["in"]["seed"], "has_nsfw_concepts": [False]}

    def found(self, row: dict) -> dict:
        row["over"] = "done"
        return {"request_id": row["id"], "status_code": 200, "json_input": row["in"], "json_output": self.output(row)}

    def queue(self, path: str, body: bytes) -> None:
        cloud = self.server
        if self.command == "POST":
            row = cloud.add(path, json.loads(body))
            if cloud.lose:
                cloud.lose -= 1
                self.connection.close()
                return None
            base = "https://queue.fal.run/fal-ai/flux-2/requests/" + row["id"]
            return self.reply(200, {"request_id": row["id"], "status_url": base + "/status", "response_url": base, "cancel_url": base + "/cancel"})
        name, _, what = path.split("/requests/")[1].partition("/")
        row = next(r for r in cloud.taken if r["id"] == name)
        if what == "cancel":
            cloud.cancels += 1
            if row["over"]:
                return self.reply(400, {"status": "ALREADY_COMPLETED"})
            row["over"] = "client_cancelled"
            return self.reply(202, {"status": "CANCELLATION_REQUESTED"})
        if what != "status":
            return self.reply(200, self.output(row))
        if not row["over"] and not cloud.hold:
            row["over"] = "done"
        if not row["over"]:
            return self.reply(202, {"status": "IN_PROGRESS"})
        return self.reply(200, {"status": "COMPLETED"} | ({} if row["over"] == "done" else {"error": "stopped", "error_type": row["over"]}))

    do_GET = do_POST = do_PUT = handle_all

    def log_message(self, *args) -> None:
        pass
