"""Every control of the nine studios can be pressed in a narrow window, also where the columns stand one under another.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_studios.py [861x700 850x600 390x844]

FACTORY_TEST_EXE picks the build. The farm is the temporary one of workbench_studio_farm.py.
"""

import os
import socket
import sys
import threading
from pathlib import Path

from playwright.sync_api import TimeoutError as Late
from playwright.sync_api import sync_playwright
from workbench_farm import BASE
from workbench_studio_farm import serve

STUDIOS = {"scout", "sources", "script", "voice", "render", "qc", "channel", "phone", "analytics"}
NODES = ".world .node:not(.ghost)"
# A hidden radio and a slider with two handles are pressed by their label and their track.
COVERED = """() => {
  const studio = document.querySelector('dialog.node-studio[open]'), bad = [];
  for (const e of studio.querySelectorAll('button, input:not([type=radio], [type=range]), a[href], summary, textarea')) {
    if (e.disabled || !e.checkVisibility() || !e.getBoundingClientRect().width) continue;
    e.scrollIntoView({block: 'center', inline: 'center'});
    const r = e.getBoundingClientRect(), top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
    const column = e.closest('.ns-col-body')?.getBoundingClientRect();
    if (e.matches('.btn') && column && r.right > column.right + 1) { bad.push(`${e.textContent.trim().slice(0, 40)} is cut off`); continue; }
    if (top && (e.contains(top) || [...e.labels || []].some(l => l.contains(top)))) continue;
    bad.push(`${(e.getAttribute('aria-label') || e.textContent).trim().slice(0, 40)} < ${top ? top.className : 'outside'}`);
  }
  return [studio.dataset.studio, bad];
}"""


class Gate:
    """serve() asks for the stop file only when the farm is seeded and answers."""

    def __init__(self) -> None:
        self.ready, self.done = threading.Event(), False

    def exists(self) -> bool:
        self.ready.set()
        return self.done


def look(page, url: str, width: int, height: int) -> list[str]:
    page.set_viewport_size({"width": width, "height": height})
    page.goto(url + "#canvas")
    page.evaluate("FW.uxMode.set('pro')")
    page.reload()
    page.locator(NODES).first.wait_for()
    page.wait_for_timeout(800)
    seen, found = set(), []
    for i in range(page.locator(NODES).count()):
        page.evaluate("([q, i]) => { const n = document.querySelectorAll(q)[i]; (n.querySelector('.node-gear') || n).click() }", [NODES, i])
        try:
            page.locator("dialog.node-studio[open]").wait_for(timeout=2500)
        except Late:  # this node has only an inspector
            page.keyboard.press("Escape")
            continue
        page.locator("dialog.node-studio[open] .ns-grid").wait_for()
        page.wait_for_timeout(400)
        studio, bad = page.evaluate(COVERED)
        if studio not in seen:
            seen.add(studio)
            print(f"{width}x{height} {studio}: {len(bad)} covered", flush=True)
            found += [f"{width}x{height} {studio}: {b}" for b in bad]
        page.keyboard.press("Escape")
        page.locator("dialog.node-studio[open]").wait_for(state="detached")
    return found + [f"{width}x{height} {s}: the studio did not open" for s in sorted(STUDIOS - seen)]


def main(sizes: list[str]) -> int:
    exe, gate = Path(os.environ.get("FACTORY_TEST_EXE") or BASE / "bin/factory.exe"), Gate()
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = str(s.getsockname()[1])
    farm = threading.Thread(target=serve, args=(exe, port), kwargs={"stop": gate})
    farm.start()
    found = []
    try:
        while not gate.ready.wait(1):
            if not farm.is_alive():
                raise RuntimeError("the farm did not start")
        with sync_playwright() as p:
            browser = p.chromium.launch(channel="msedge", headless=True)
            page = browser.new_page()
            for size in sizes or ["861x700", "850x600", "390x844"]:
                found += look(page, f"http://127.0.0.1:{port}/", *map(int, size.split("x")))
            browser.close()
    finally:
        gate.done = True
        farm.join()
    print("\n".join(found[:20]) or "Studios in narrow windows OK")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
