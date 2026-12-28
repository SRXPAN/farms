"""The window of an installed copy takes an update, takes a bad one back and survives a cut in the middle.

  update_window.py <folder made by update_kit.py with a test build of Frankenstein.exe> [folder for screenshots]

The test build has another identifier, so the program of the person at this PC is neither seen nor touched:
  cargo tauri build --no-bundle --config '{"identifier":"com.frankenstein.r7test","bundle":{"active":false}}'
"""

import json
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import update_release as release
from playwright.sync_api import Error, expect, sync_playwright
from update_kit import BAD_BASE, BAD_START, FIRST, NEXT
from workbench_dom import assert_layout

PORT = 9377


def processes(home: Path) -> list:
    """The programs of this test: by the folder they run from, never by a name."""
    ask = "Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*' + $env:R7_HOME + '*' -and $_.ProcessId -ne $PID } | ForEach-Object { \"$($_.ProcessId)|$($_.Name)\" }"
    done = subprocess.run(["powershell", "-NoProfile", "-Command", ask], capture_output=True, encoding="utf8", env=os.environ | {"R7_HOME": home.name}, check=False)
    return [(int(p), n) for p, _, n in (line.partition("|") for line in done.stdout.split()) if int(p) != os.getpid() and not n.startswith("python")]


def kill(home: Path) -> None:
    for pid, _ in processes(home):
        subprocess.run(["taskkill", "/F", "/PID", str(pid)], capture_output=True, check=False)


class Window:
    def __init__(self, buyer, play, home: Path, out: Path | None):
        self.b, self.play, self.home, self.out = buyer, play, home, out

    def open(self) -> None:
        # FRANKENSTEIN_ROOT of a developer's PC would open the working farm instead of the copy.
        env = {k: v for k, v in os.environ.items() if not k.upper().startswith(("FRANKENSTEIN_", "FACTORY_"))}
        env |= {"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS": f"--remote-debugging-port={PORT}", "HTTPS_PROXY": "http://127.0.0.1:9",
                            "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": "127.0.0.1,localhost"}
        subprocess.Popen([self.b.program / "Frankenstein.exe"], env=env, cwd=self.home)
        self.attach()

    def attach(self, limit: int = 60) -> None:
        """Finds the page of the Workbench in the window that is open now."""
        until, foreign = time.time() + limit, ""
        while time.time() < until:
            try:
                browser = self.play.chromium.connect_over_cdp(f"http://127.0.0.1:{PORT}", timeout=3000)
                page = next((p for c in browser.contexts for p in c.pages if p.url.startswith("http://127.0.0.1:")), None)
                root = page and page.evaluate("fetch('/api/info').then((r) => r.json()).then((v) => v.root || '')")
                if root and Path(root).resolve() != self.b.root.resolve():
                    foreign = root
                    break
                if root and page.evaluate("Boolean(window.FW?.updates)"):
                    self.page = page
                    page.set_default_timeout(20000)
                    page.evaluate("location.hash = '#system/build'")
                    self.card = page.locator(".update-card")
                    expect(self.card).to_be_visible()
                    return
                browser.close()
            except (Error, AssertionError):  # the window is still opening
                time.sleep(0.5)
                continue
            time.sleep(0.5)
        assert not foreign, f"the window opened another farm: {foreign}"
        raise AssertionError(f"no window: {self.story()} {processes(self.home)}")

    def press(self, name: str) -> None:
        self.card.get_by_role("button", name=name).click()

    def agree(self, name: str) -> None:
        self.page.get_by_role("dialog").get_by_role("button", name=name, exact=True).click()

    def shot(self, name: str) -> None:
        assert_layout(self.page, name)
        if self.out:
            self.page.screenshot(path=self.out / f"update_{name}.png")

    def story(self) -> dict:
        try:
            return json.loads((self.b.root / "updates/journal.json").read_text(encoding="utf8"))
        except (OSError, ValueError):
            return {}

    def until(self, *phases: str, limit: int = 90) -> dict:
        end = time.time() + limit
        while (s := self.story()).get("phase") not in phases:
            assert time.time() < end, s
            time.sleep(0.05)
        return s

    def take(self, version: str) -> None:
        kit = next((self.b.kits / "feed" / version).glob("Frankenstein-Update-*.zip"))
        self.card.locator("input[type=file]").set_input_files(kit)
        expect(self.card.get_by_role("heading")).to_have_text(f"Доступна версія {version}")
        self.press("Перевірити на копії ферми")


def scenario(w: Window) -> None:
    b = w.b
    w.open()
    was, work = release.rows(b.db), b.work()
    # The published address: a check, the changes and the size, the trial on a copy, then the switch.
    w.press("Перевірити оновлення")
    expect(w.card.get_by_role("heading")).to_have_text(f"Доступна версія {NEXT}")
    expect(w.card).to_contain_text(f"Зміни версії {NEXT}")
    expect(w.card.get_by_text("Триває")).to_have_count(0)
    w.shot("offer")
    w.press("Завантажити й перевірити")
    expect(w.card.get_by_role("heading")).to_have_text(f"Можна встановити версію {NEXT}", timeout=60000)
    w.shot("ready")
    w.press("Встановити")
    w.agree("Скасувати")
    assert w.story()["phase"] == "ready"
    w.press("Встановити")
    w.agree("Встановити")
    w.until("done")
    w.attach()
    expect(w.card).to_contain_text(f"Оновлено до версії {NEXT}")
    assert (b.program / "Frankenstein.exe").read_bytes().endswith(NEXT.encode())
    assert release.schema(b.db).endswith("_r7_next.sql") and not release.lost(was, release.rows(b.db)) and b.work() == work
    assert sum(n == "Frankenstein.exe" for _, n in processes(w.home)) == 1, processes(w.home)
    w.shot("done")
    print("вікно: оновлення", FIRST, "->", NEXT)

    # A version whose migration does not fit is stopped by the copy.
    w.take(BAD_BASE)
    expect(w.card).to_contain_text("нічого не змінено", timeout=60000)
    w.shot("refused")

    # The power goes off while files are new and nothing is proved. The next start brings the working pair back.
    w.press(f"Повернути версію {FIRST}")
    w.agree("Перевірити")
    expect(w.card.get_by_role("heading")).to_have_text(f"Можна повернути версію {FIRST}", timeout=60000)
    w.press("Повернути")
    w.agree("Повернути")
    w.until("verify")
    kill(w.home)
    assert w.story()["phase"] == "verify", w.story()
    w.open()
    assert w.until("returned")["to"] == FIRST
    assert (b.program / "Frankenstein.exe").read_bytes().endswith(NEXT.encode()) and not release.lost(was, release.rows(b.db))
    expect(w.card).to_contain_text(f"Версія {FIRST} не запрацювала")
    print("вікно: після обриву живлення працює", NEXT)

    # A version that works on the copy and fails on the farm is taken back.
    w.take(BAD_START)
    expect(w.card.get_by_role("heading")).to_have_text(f"Можна встановити версію {BAD_START}", timeout=60000)
    w.press("Встановити")
    w.agree("Встановити")
    began = time.time()
    s = w.until("returned")
    assert "бракує бібліотеки" in s["reason"], s
    w.attach()
    expect(w.card).to_contain_text(f"Версія {BAD_START} не запрацювала")
    assert (b.program / "Frankenstein.exe").read_bytes().endswith(NEXT.encode()) and not release.lost(was, release.rows(b.db))
    expect(w.card.get_by_role("heading")).to_have_text(f"Версія {NEXT}")  # the used file is not offered again
    w.shot("returned")
    print(f"вікно: невдалий запуск відкочено за {time.time() - began:.0f} с")


if __name__ == "__main__":
    kits, out = Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else None
    with sync_playwright() as play, tempfile.TemporaryDirectory(prefix="r7w-", ignore_cleanup_errors=True) as tmp:
        release.play, home = play, Path(tmp).resolve()
        buyer = release.Buyer(kits, home, FIRST)
        with release.feed(kits / "feed" / NEXT) as server:
            buyer.address(f"http://127.0.0.1:{server.server_address[1]}")
            window = Window(buyer, play, home, out)
            try:
                scenario(window)
            finally:
                kill(home)
