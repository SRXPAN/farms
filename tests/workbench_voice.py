"""The voice and the montage of a finished video: one corrected word records only its lines, the rest is reused."""

import json
import re
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene
from workbench_farm import database
from workbench_script import LINES, VIDEO

WAIT = 180000


def made(root: Path) -> dict:
    with database(root) as db:
        status, manifest = db.execute("SELECT status,render_manifest FROM variants WHERE id=?", (VIDEO,)).fetchone()
        calls = db.execute("SELECT count(*) FROM llm_usage").fetchone()[0]
    return {"status": status, "calls": calls, **(json.loads(manifest) if manifest else {})}


def open_studio(page, kind: str, brand: str) -> None:
    page.evaluate("([kind, brand]) => { FW.openNodeStudio({ type: kind, brand }); }", [kind, brand])


def check_voice(page, root: Path) -> None:
    brand = page.evaluate("FW.data.brands.find(b => b.slug === 'field').id")
    before = made(root)
    assert before["speech"]["mode"] == "lines" and before["captions"]["overlaps"] == 0, before["speech"]
    files = {p.name: p.stat().st_mtime_ns for p in (root / "temp").glob(f"*/{VIDEO}/voice/*.wav")}
    assert len(files) == len(LINES), files

    open_studio(page, "voice", brand)
    cards = page.locator(".vl-host .sm-scene-card")
    expect(cards).to_have_count(len(LINES))
    expect(page.locator(".vl-cost")).to_contain_text("Озвучка готова")
    assert_hygiene(page, root, "voice lines")

    # The dictionary changes only the lines with the word, and says so before anything is recorded.
    page.get_by_role("button", name="Додати слово").click()
    page.get_by_label("Слово 1").fill("lamps")
    page.get_by_label("Вимова 1").fill("lemps")
    touched = [i for i, line in enumerate(LINES) if "lamps" in line.lower()]
    expect(page.locator(".vl-state.fresh")).to_have_count(len(touched))
    expect(page.locator(".vl-cost")).to_contain_text(f"Озвучаться заново {len(touched)} з {len(LINES)}")
    expect(cards.nth(touched[0])).to_contain_text(re.compile("lamps → lemps", re.IGNORECASE))
    page.get_by_role("button", name="Змонтувати знову").click()
    page.locator("dialog.drawer.confirm[open] footer button").last.click()
    expect(page.locator(".vl-cost")).to_contain_text("Озвучка готова", timeout=WAIT)
    expect(cards).to_have_count(len(LINES), timeout=WAIT)
    for _ in range(WAIT // 500):
        after = made(root)
        if after["status"] == "REVIEW_BUFFER":
            break
        page.wait_for_timeout(500)
    kept = [name for name, at in files.items() if (p := next((root / "temp").glob(f"*/{VIDEO}/voice/{name}"), None)) and p.stat().st_mtime_ns == at]
    assert after["status"] == "REVIEW_BUFFER" and after["speech"]["spoken"] == len(touched), after["speech"]
    # Nobody writes the text again. The one call is the reviewer who reads the new film.
    assert len(kept) == len(files) and after["calls"] == before["calls"] + 1, (kept, before["calls"], after["calls"])
    page.keyboard.press("Escape")

    # The montage opens the video at a scene and measures another style without saving it.
    open_studio(page, "render", brand)
    page.get_by_text("Дивитися зі сцени", exact=True).wait_for()
    assert_hygiene(page, root, "montage check")
    page.locator(".mc-scenes button").nth(2).click()
    start = after["cuts"][2]["start_ms"] / 1000
    for _ in range(40):
        at = page.evaluate("Math.max(0, ...[...document.querySelectorAll('dialog[open] video')].map(v => v.currentTime))")
        if start <= at + 0.05:
            break
        page.wait_for_timeout(200)
    assert start - 0.05 <= at < start + 9, (start, at)
    page.get_by_role("button", name="Виміряти з новим стилем").click()
    expect(page.locator(".mc-report + .u2-actions")).to_contain_text("Зараз", timeout=60000)
    page.keyboard.press("Escape")
    print(f"One word corrected: {len(touched)} of {len(LINES)} lines recorded, the text is not written again; montage from a scene and measured captions OK", flush=True)
