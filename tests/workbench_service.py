"""A local model service that writes down keys, and the program started the way a buyer starts it."""

import json
import re
import subprocess
import threading
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from workbench_dom import assert_layout
from workbench_farm import BASE, HEADERS, environment

WRONG, FIRST, SECOND, THIRD = (f"mark{n}er-{'x7' * 12}" for n in ("WRONG", "FIRST", "SECOND", "THIRD"))
MODEL = "test-model"


class Service(ThreadingHTTPServer):
    """An OpenAI-compatible server. known holds the keys it accepts, seen every key that reached it."""

    def __init__(self):
        super().__init__(("127.0.0.1", 0), Answer)
        self.known, self.seen, self.down = {FIRST, SECOND, THIRD}, [], False
        self.address = f"http://127.0.0.1:{self.server_address[1]}/v1"
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def take(self) -> list:
        seen, self.seen = self.seen, []
        return seen


class Answer(BaseHTTPRequestHandler):
    def reply(self, status: int, body: dict) -> None:
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def answer(self, body: dict) -> None:
        key = self.headers.get("Authorization", "").removeprefix("Bearer ")
        self.server.seen.append((self.path.rsplit("/", 1)[-1], key))
        if self.server.down:
            self.reply(503, {"error": {"message": "down"}})
        elif key not in self.server.known:
            self.reply(401, {"error": {"message": "bad key " + key}})  # a careless service repeats the key
        else:
            self.reply(200, body)

    def do_GET(self):
        self.answer({"data": [{"id": MODEL}]})

    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        self.answer({"choices": [{"message": {"content": '{"ok": true}'}, "finish_reason": "stop"}],
                     "usage": {"prompt_tokens": 1, "completion_tokens": 1}})

    def log_message(self, *args):
        pass


@contextmanager
def farm(root: Path, **extra: str):
    """The program as a buyer starts it: no variable of Windows decides for the form."""
    env = {k: v for k, v in environment().items() if not k.startswith(("LLM_", "TELEGRAM_", "TTS_", "PROXY_", "HARDWARE_", "DISK_"))}
    # A closed door instead of the internet: no request of a test can reach a real service.
    env |= {"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": "127.0.0.1,localhost"} | extra
    proc = subprocess.Popen([BASE / "bin/factory.exe", "ui", "--addr", "127.0.0.1:0", "--no-browser"], cwd=root, env=env,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf8")
    lines = []
    try:
        while not (url := re.search(r"http://127\.0\.0\.1:\d+/", line := proc.stdout.readline())):
            assert line, "the program did not start"
            lines.append(line)
        threading.Thread(target=lambda: lines.extend(proc.stdout), daemon=True).start()
        yield url.group(), lines
    finally:
        proc.terminate()
        proc.wait(timeout=10)


def nowhere(root: Path, texts: list, *keys: str) -> None:
    """No key in any file of the farm and in no text the program has ever sent."""
    for path in root.rglob("*"):
        if path.is_file():
            raw = path.read_bytes()
            for key in keys:
                assert key.encode() not in raw and key.encode("utf-16-le") not in raw, path.name
    for text in texts:
        assert not any(key in text for key in keys), text[:200]


class Scene:
    def __init__(self, page, url: str, out: Path | None):
        self.page, self.url, self.out = page, url, out
        self.view, self.window = page.locator("#view-system"), page.locator("dialog.connection[open]")

    def open(self, url: str | None = None) -> None:
        self.url = url or self.url
        self.page.goto(self.url + "#system/integrations")
        self.view.locator("[data-check='stocks:pexels'] .check-state", has_text="Не підключено").wait_for()

    def shot(self, name: str, studio: bool = False) -> None:
        if studio:  # its columns keep their own rule, the same one as in workbench_maker.py
            for col in self.page.locator("dialog.node-studio[open] .ns-col-body").all():
                assert col.evaluate("e => e.scrollWidth <= e.clientWidth + 1"), name
        else:
            assert_layout(self.page, name)
        if self.out:
            self.page.screenshot(path=self.out / f"{name}.png")

    def card(self, name: str = "llm"):
        return self.view.locator(f"[data-check='{name}']")

    def enter(self, key: str) -> None:
        self.window.locator("[name=LLM_API_KEY]").fill(key)
        self.window.locator("button[type=submit]").click()

    def test_model(self) -> None:
        """One real request of the farm itself, not a check of the form."""
        reply = self.page.request.post(self.url + "api/llm/test", data={"target": "primary"}, headers=HEADERS)
        return reply.ok
