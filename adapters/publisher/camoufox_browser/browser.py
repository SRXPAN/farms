"""One visible persistent context. Only the owner completes sign-in challenges."""

from __future__ import annotations

import random
import time
from pathlib import Path
from urllib.parse import unquote, urlsplit

from studio.selectors import CHALLENGE

SITES = {"youtube": "https://studio.youtube.com/?hl=en", "tiktok": "https://www.tiktok.com/tiktokstudio/upload"}


class ActionRequired(Exception):
    pass


def proxy_options(raw: str) -> dict:
    if not raw:
        return {}
    u = urlsplit(raw)
    if u.scheme not in {"http", "https", "socks5"} or not u.hostname or not u.port:
        raise ActionRequired
    proxy = {"server": f"{u.scheme}://{u.netloc.rsplit('@', 1)[-1]}"}
    if u.username is not None:
        proxy.update(username=unquote(u.username), password=unquote(u.password or ""))
    return {"proxy": proxy}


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
        firefox_user_prefs={"signon.rememberSignons": False},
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
        if (
            url.scheme != "https"
            or url.hostname != urlsplit(SITES[self.platform]).hostname
            or any(x in url.path.lower() for x in ("/login", "/signin", "/challenge", "/verify"))
            or self.page.locator(CHALLENGE).first.is_visible()
        ):
            raise ActionRequired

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
