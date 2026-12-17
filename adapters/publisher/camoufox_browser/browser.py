"""One visible persistent context. Only the owner completes sign-in challenges."""

from __future__ import annotations

import base64
import random
import re
import socket
import ssl
import time
from pathlib import Path
from urllib.parse import unquote, urlsplit

from studio.selectors import CHALLENGE

SITES = {"youtube": "https://studio.youtube.com/?hl=en", "tiktok": "https://www.tiktok.com/tiktokstudio/upload"}


class ActionRequired(Exception):
    def __init__(self, code="SELECTOR_CHANGED"):
        super().__init__(code)
        self.code = code


def failure(exc):
    if isinstance(exc, ActionRequired):
        return exc.code
    if any(x in str(exc).upper() for x in ("PROXY", "TUNNEL_CONNECTION_FAILED", "SOCKS")):
        return "PROXY_ERROR"
    return "SELECTOR_CHANGED" if type(exc).__name__ == "TimeoutError" else "ADAPTER_ERROR"


def proxy_options(raw: str) -> dict:
    if not raw:
        return {}
    try:
        u = urlsplit(raw)
        port = u.port
    except ValueError:
        raise ActionRequired("PROXY_ERROR") from None
    if u.scheme not in {"http", "https", "socks5"} or not u.hostname or not port:
        raise ActionRequired("PROXY_ERROR")
    proxy = {"server": f"{u.scheme}://{u.netloc.rsplit('@', 1)[-1]}"}
    if u.username is not None:
        proxy.update(username=unquote(u.username), password=unquote(u.password or ""))
    return {"proxy": proxy}


def _recv_until(sock, marker: bytes, limit: int = 4096) -> bytes:
    buf = bytearray()
    while marker not in buf and len(buf) < limit:
        chunk = sock.recv(min(1024, limit - len(buf)))
        if not chunk:
            break
        buf.extend(chunk)
    return bytes(buf)


def _recv_exact(sock, size: int) -> bytes:
    buf = bytearray()
    while len(buf) < size:
        chunk = sock.recv(size - len(buf))
        if not chunk:
            break
        buf.extend(chunk)
    return bytes(buf)


def _check_http_connect(sock, opts: dict) -> None:
    lines = ["CONNECT studio.youtube.com:443 HTTP/1.1", "Host: studio.youtube.com:443"]
    if "username" in opts:
        creds = f"{opts['username']}:{opts.get('password', '')}".encode()
        lines.append(f"Proxy-Authorization: Basic {base64.b64encode(creds).decode('ascii')}")
    sock.sendall(("\r\n".join(lines) + "\r\n\r\n").encode("ascii"))
    status_line = _recv_until(sock, b"\r\n").split(b"\r\n", 1)[0]
    if not re.match(rb"^HTTP/1\.[01]\s+200(?:\s|$)", status_line):
        raise ActionRequired("PROXY_ERROR")


def _check_socks5(sock, opts: dict) -> None:
    greeting = b"\x05\x01\x02" if opts.get("username") else b"\x05\x01\x00"
    sock.sendall(greeting)
    reply = _recv_exact(sock, 2)
    if len(reply) != 2 or reply[0] != 5 or reply[1] == 0xFF:
        raise ActionRequired("PROXY_ERROR")


def preflight_proxy(raw: str, timeout: float = 5.0) -> None:
    if not raw:
        return
    opts = proxy_options(raw)["proxy"]
    u = urlsplit(raw)
    try:
        with socket.create_connection((u.hostname, u.port), timeout=timeout) as sock:
            if u.scheme == "https":
                with ssl.create_default_context().wrap_socket(sock, server_hostname=u.hostname) as tls:
                    _check_http_connect(tls, opts)
            elif u.scheme == "http":
                _check_http_connect(sock, opts)
            else:
                _check_socks5(sock, opts)
    except (OSError, ValueError):
        raise ActionRequired("PROXY_ERROR") from None


def installed() -> str:
    from camoufox.pkgman import camoufox_path, installed_verstr, launch_path
    from camoufox.sync_api import Camoufox

    if not Camoufox or not Path(launch_path(camoufox_path(download_if_missing=False))).is_file():
        raise ActionRequired
    return str(installed_verstr())


def launch(profile: str, proxy: str):
    from camoufox.sync_api import Camoufox

    installed()
    return Camoufox(
        persistent_context=True,
        user_data_dir=profile,
        headless=False,
        firefox_user_prefs={
            "signon.rememberSignons": False,
            "media.peerconnection.enabled": False,
            "network.proxy.socks_remote_dns": True,
        },
        **proxy_options(proxy),
    )


class Studio:
    def __init__(self, page, platform, event, workdir):
        self.page = page
        self.platform = platform
        self.event = event
        self.workdir = workdir
        self.last = time.monotonic()
        self.page.set_default_timeout(12000)

    def check(self):
        url = urlsplit(self.page.url)
        if self.page.locator('[id*="captcha" i]:visible, iframe[src*="captcha" i]:visible').first.is_visible():
            raise ActionRequired("CAPTCHA")
        if (
            url.scheme != "https"
            or url.hostname != urlsplit(SITES[self.platform]).hostname
            or any(x in url.path.lower() for x in ("/login", "/signin", "/challenge", "/verify"))
            or self.page.locator(CHALLENGE).first.is_visible()
        ):
            raise ActionRequired("AUTH_EXPIRED")
        lang = self.page.locator("html").get_attribute("lang") or ""
        if lang and not re.match(r"^en(?:-|$)", lang, re.IGNORECASE):
            raise ActionRequired("LOCALE_MISMATCH")

    def verify_account(self, expected):
        self.check()
        expected = expected.strip()
        if not expected:
            raise ActionRequired("IDENTITY_UNVERIFIED")
        if self.platform == "youtube" and re.fullmatch(r"UC[\w-]{22}", expected):
            path = urlsplit(self.page.url).path.split("/")
            if path[1:3] != ["channel", expected]:
                raise ActionRequired("ACCOUNT_MISMATCH")
            self.channel_id = expected
            return

        # Inspect only the active user menu, never video text or the account switcher.
        if self.platform == "youtube":
            avatar = "#avatar-btn:visible, ytcp-header #avatar:visible"
            identity = "ytd-active-account-header-renderer #channel-handle:visible, ytcp-account-menu #channel-handle:visible"
        else:
            avatar = '[data-e2e="profile-icon"]:visible, [data-e2e="nav-profile"]:visible'
            identity = '[data-e2e="profile-username"]:visible, [data-e2e="profile-menu"] a[href^="/@"]:visible'
        if not self.visible(identity):
            self.click(avatar)
        loc = self.find(identity, 8)
        if self.page.locator(identity).count() != 1:
            raise ActionRequired("IDENTITY_UNVERIFIED")
        href = loc.get_attribute("href") or ""
        actual = urlsplit(href).path.strip("/") if href else loc.inner_text().strip()
        if not actual.startswith("@") or actual.casefold() != ("@" + expected.removeprefix("@")).casefold():
            raise ActionRequired("ACCOUNT_MISMATCH")
        self.page.keyboard.press("Escape")
        self.check()

    def wait(self, test, seconds=30, login=False):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if not login:
                self.check()
            result = test()
            if result:
                return result
            if time.monotonic() - self.last > 12:
                self.event("Очікування входу власника" if login else "Обробка у Studio", 15 if login else 60)
                self.last = time.monotonic()
            self.page.wait_for_timeout(450)
        if login:
            self.check()
            raise ActionRequired("AUTH_EXPIRED")
        raise ActionRequired

    def open(self, session, login):
        self.page.goto(SITES[self.platform], wait_until="domcontentloaded", timeout=60000)

        def ready():
            if urlsplit(self.page.url).hostname != urlsplit(SITES[self.platform]).hostname:
                return False
            if self.page.locator(CHALLENGE).first.is_visible():
                return False
            return self.visible(session) or (
                self.platform == "tiktok" and self.page.locator("input[type=file]").count()
            )

        self.wait(ready, 1200 if login else 35, login=login)
        self.check()

    def visible(self, selector):
        return self.page.locator(selector).first.is_visible()

    def find(self, selector, timeout=30):
        loc = self.page.locator(selector).first
        self.wait(loc.is_visible, timeout)
        return loc

    def click(self, selector):
        loc = self.find(selector)
        self.page.wait_for_timeout(random.randint(180, 400))
        self.check()
        loc.click()

    def file(self, selector, path):
        loc = self.page.locator(selector).first
        self.wait(loc.count)
        self.check()
        if hasattr(self, "channel_id") and urlsplit(self.page.url).path.split("/")[1:3] != ["channel", self.channel_id]:
            raise ActionRequired("ACCOUNT_MISMATCH")
        loc.set_input_files(path, timeout=60000)

    def type_text(self, selector, text):
        loc = self.find(selector)
        loc.fill("")
        for i in range(0, len(text), 80):
            self.check()
            chunk = text[i : i + 80]
            loc.press_sequentially(chunk, delay=random.randint(40, 85))
            if i % 240 == 0:
                self.event("Заповнення метаданих", 40)

    def submit(self, selector, verify):
        button = self.find(selector)
        self.wait(lambda: button.is_enabled() and button.get_attribute("aria-disabled") != "true", 600)
        verify()
        self.event("publish_commit", 85)
        # Go checks account/window/quota and persists commit_point_reached before acknowledging.
        self.wait((self.workdir / "approved").is_file, 10)
        self.check()
        verify()
        button.click(timeout=10000)
