"""How a scene is shown: a real frame, a refused number, a scheme instead of a shot and a repeat without a new voice."""

import json
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene
from workbench_farm import database
from workbench_maker import open_page
from workbench_script import LINES, VIDEO, saved

WAIT = 60000


def open_scene(page, number: int):
    page.locator(f'[data-stage-scene="{number}"]').click()
    editor = page.locator("dialog.sg-editor")
    expect(editor.locator(".sg-preview img")).to_be_visible(timeout=WAIT)
    return editor


def settled(editor) -> None:
    """The last change has been drawn."""
    editor.page.wait_for_timeout(700)
    expect(editor.locator(".sg-wait")).to_be_hidden(timeout=WAIT)


def check_stage(page, root: Path, errors: list) -> None:
    brand = page.evaluate("FW.data.brands.find(b => b.slug === 'field').id")
    open_page(page, "canvas")
    page.evaluate("brand => { FW.openNodeStudio({ type: 'render', brand }); }", brand)
    scenes = page.locator(".sg-scenes .fr-scene")
    expect(scenes).to_have_count(len(LINES))
    editor = open_scene(page, 2)
    assert_hygiene(page, root, "scene show")
    editor.locator(".ns-card", has_text="Схема").click()
    pick = editor.locator(".sg-graphic .field").first
    pick.locator(".ui-select-btn").click()
    page.locator(".ui-select-opt:visible", has_text="Велике число").click()

    # A number nobody has said is refused with its reason, the draft stays in the window.
    seen = len(errors)
    editor.locator('input[data-key="value"]').fill("47 000")
    settled(editor)
    expect(editor.locator(".sg-note")).to_contain_text("немає")
    editor.get_by_role("button", name="Зберегти").click()
    expect(editor.locator(".sg-problem")).to_contain_text("немає")
    expect(editor.locator('input[data-key="value"]')).to_have_value("47 000")
    assert all("400" in str(e) for e in errors[seen:]), errors[seen:]
    del errors[seen:]

    pick.locator(".ui-select-btn").click()
    page.locator(".ui-select-opt:visible", has_text="Думка").click()
    editor.locator('input[data-key="text"]').fill("A warmer color")
    settled(editor)
    expect(editor.locator(".sg-preview img")).to_be_visible()
    editor.get_by_text("TikTok", exact=True).click()
    expect(editor.locator(".sm-safe.tiktok")).to_be_visible()
    before, _, _ = saved(root)
    narration = next((root / "temp").glob(f"*/{VIDEO}/narration.*"))
    recorded = narration.stat().st_mtime_ns
    editor.get_by_role("button", name="Зберегти").click()
    expect(editor).to_have_count(0)
    expect(scenes.nth(1)).to_contain_text("Схема · Думка")
    after, approved, _ = saved(root)
    assert approved == 1 and [s["narration"] for s in after["scenes"]] == LINES, "another view changed the text"
    assert after["shot_ids"][1] == "" and [s for i, s in enumerate(after["shot_ids"]) if i != 1] == [s for i, s in enumerate(before["shot_ids"]) if i != 1]

    # The choice is still there after a reload, and the repeat makes only the pictures.
    page.reload()
    page.locator(".node").first.wait_for()
    page.evaluate("brand => { FW.openNodeStudio({ type: 'render', brand }); }", brand)
    expect(scenes.nth(1)).to_contain_text("Схема · Думка")
    page.get_by_role("button", name="Змонтувати", exact=True).click()
    expect(scenes.nth(1)).to_contain_text("Схема · Думка", timeout=180000)
    expect(page.get_by_role("button", name="Змонтувати", exact=True)).to_have_count(0, timeout=180000)
    expect(scenes).to_have_count(len(LINES), timeout=180000)
    with database(root) as db:
        status, manifest = db.execute("SELECT status,render_manifest FROM variants WHERE id=?", (VIDEO,)).fetchone()
    stage = json.loads(manifest)["stage"]
    assert status == "REVIEW_BUFFER" and stage[1]["type"] == "scheme" and stage[1]["graphic"] == "title", (status, stage)
    assert narration.stat().st_mtime_ns == recorded, "the voice was made again"
    page.keyboard.press("Escape")
    print("A scene without a shot: frame, refused number, saved view and a repeat with the same voice OK", flush=True)
