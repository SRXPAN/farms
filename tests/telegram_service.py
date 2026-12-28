"""A Telegram Bot API server on this computer: bots, queues of messages, people who press buttons, and faults."""

import contextlib
import json
import select
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

FARM, OTHER, HOOKED = (f"{n}:mark{word}-{'k3' * 14}" for n, word in ((111, "FARM"), (222, "OTHER"), (333, "HOOKED")))


def hung_up(connection) -> bool:
    try:
        ready, _, _ = select.select([connection], [], [], 0)
        return bool(ready) and connection.recv(1, socket.MSG_PEEK) == b""
    except (OSError, ValueError):
        return True


class Telegram(ThreadingHTTPServer):
    def __init__(self):
        super().__init__(("127.0.0.1", 0), Answer)
        self.lock = threading.Lock()
        self.bots = {FARM: "my_farm_bot", OTHER: "second_farm_bot", HOOKED: "shop_bot"}
        self.queue, self.sent, self.asked = {}, [], []
        self.refuse = {}  # method -> (status, description), or "drop" to swallow the answer
        self.number, self.reading, self.most = 500, {}, 0
        self.address = f"http://127.0.0.1:{self.server_address[1]}"
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def push(self, token: str, update: dict) -> None:
        with self.lock:
            self.number += 1
            self.queue.setdefault(token, []).append({"update_id": self.number, **update})

    def write(self, token: str, who: int, text: str, name: str = "Оля") -> None:
        self.push(token, {"message": {"message_id": self.number, "chat": {"id": who, "type": "private"},
                                      "from": {"id": who, "first_name": name, "username": f"user{who}"}, "text": text}})

    def press(self, token: str, who: int, data: str) -> None:
        self.push(token, {"callback_query": {"id": "1", "from": {"id": who, "first_name": "Оля"}, "data": data,
                                             "message": {"message_id": 7, "chat": {"id": who, "type": "private"}}}})

    def take(self) -> list:
        with self.lock:
            sent, self.sent = self.sent, []
        return sent

    def wait(self, words: str, seconds: float = 12) -> dict:
        """The first message with these words. The rest is kept for the next question."""
        for _ in range(int(seconds * 20)):
            with self.lock:
                for i, message in enumerate(self.sent):
                    if words in message["text"]:
                        return self.sent.pop(i)
            time.sleep(0.05)
        raise AssertionError(f"no message with {words!r}: {self.sent}")


class Answer(BaseHTTPRequestHandler):
    def reply(self, status: int, body: dict) -> None:
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_POST(self):
        tg = self.server
        token, _, method = self.path.removeprefix("/bot").partition("/")
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        with tg.lock:
            tg.asked.append((token, method))
            refused = tg.refuse.get(method)
            if method in ("sendMessage", "editMessageText") and (not refused or refused == "drop"):
                rows = (body.get("reply_markup") or {}).get("inline_keyboard") or [[]]
                tg.sent.append({"bot": token, "chat": int(body["chat_id"]), "text": body["text"], "buttons": rows[0]})
        if refused == "drop":
            self.close_connection = True
            return self.connection.close()
        if refused:
            return self.reply(refused[0], {"ok": False, "description": refused[1]})
        if token not in tg.bots:
            return self.reply(401, {"ok": False, "description": "Unauthorized " + token})
        if method == "getUpdates":
            return self.updates(tg, token, body.get("offset", 0))
        number = int(token.split(":")[0])
        return self.reply(200, {"ok": True, "result": {
            "getMe": {"id": number, "is_bot": True, "username": tg.bots[token], "first_name": "Ферма"},
            "getWebhookInfo": {"url": "https://shop.example.com/hook" if token == HOOKED else ""},
            "getChat": {"id": body.get("chat_id")},
        }.get(method, {"message_id": 7})})

    def updates(self, tg, token: str, offset: int) -> None:
        with tg.lock:  # a reader that has hung up is not a second one
            waiting = [c for c in tg.reading.get(token, []) if not hung_up(c)]
            tg.reading[token] = [*waiting, self.connection]
            tg.most = max(tg.most, len(waiting) + 1)
        for _ in range(20):
            with tg.lock:
                tg.queue[token] = [u for u in tg.queue.get(token, []) if u["update_id"] >= offset]
                found = list(tg.queue[token])
            if found or hung_up(self.connection):
                break
            time.sleep(0.02)
        with tg.lock:
            tg.reading[token] = [c for c in tg.reading[token] if c is not self.connection]
        with contextlib.suppress(OSError):  # the reader has stopped waiting
            self.reply(200, {"ok": True, "result": found})

    def log_message(self, *args):
        pass
