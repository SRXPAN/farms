"""The check of the finished film in its studio: what was not looked at, a second look, approval and the way back."""

import re
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene
from workbench_farm import database
from workbench_script import VIDEO


def state(root: Path) -> tuple:
    with database(root) as db:
        status = db.execute("SELECT status FROM variants WHERE id=?", (VIDEO,)).fetchone()[0]
        made = db.execute("SELECT id,state,approval FROM video_decisions WHERE variant_id=? ORDER BY id DESC", (VIDEO,)).fetchall()
        return status, made


def open_studio(page, brand: str):
    page.evaluate("([brand, variant]) => { FW.openNodeStudio({ type: 'qc', brand, variant }); }", [brand, VIDEO])
    return page.locator("dialog[open]").last


def check_verdict(page, root: Path) -> None:
    brand = page.evaluate("FW.data.brands.find(b => b.slug === 'field').id")
    status, before = state(root)
    # Nobody has read this film: the farm of the tests has no language model. That is never a success.
    assert status == "REVIEW_BUFFER" and before[0][1:] == ("unchecked", ""), (status, before)
    studio = open_studio(page, brand)
    expect(studio.get_by_text("Перевірено не все")).to_be_visible()
    expect(studio.locator(".fv-marks li")).to_have_count(9)
    expect(studio.locator(".fv-unknown")).to_contain_text("Не перевірялось автоматично")
    reasons = studio.locator(".fv-unknown strong").all_inner_texts()
    assert len(reasons) == len(set(reasons)), reasons
    # The owner's permission is off, and its explanation stands under the name and not on it.
    toggle = studio.locator(".ns-toggle.noted").first
    name, note = toggle.locator(".ns-label").bounding_box(), toggle.locator("small").bounding_box()
    assert name["y"] + name["height"] <= note["y"] + 1, (name, note)
    expect(toggle.locator("button")).to_have_attribute("aria-checked", "false")
    assert_hygiene(page, root, "verdict studio")

    studio.get_by_role("button", name="Звірити знову").click()
    for _ in range(240):
        _, after = state(root)
        if len(after) > len(before):
            break
        page.wait_for_timeout(500)
    assert len(after) == len(before) + 1 and after[0][1] == "unchecked", after
    while page.evaluate("fetch('/api/run').then(r => r.json()).then(r => r.running)"):
        page.wait_for_timeout(300)
    # An answer to the check before this one is refused, so the studio is opened with the new one.
    page.keyboard.press("Escape")
    expect(page.locator("dialog[open]")).to_have_count(0)
    studio = open_studio(page, brand)
    expect(studio.get_by_role("button", name="Звірити знову")).to_be_enabled(timeout=20000)

    # A person may take the responsibility, and may change their mind before anything is planned.
    studio.get_by_role("button", name="Схвалити", exact=True).click()
    keep = studio.get_by_role("button", name="Залишити на перевірці")
    expect(keep).to_be_visible(timeout=20000)
    assert state(root)[0] == "READY" and state(root)[1][0][2] == "manual"
    keep.click()
    # The button is already visible but disabled while the film is approved.
    expect(studio.get_by_role("button", name=re.compile("^Схвалити"))).to_be_enabled(timeout=20000)
    assert state(root)[0] == "REVIEW_BUFFER"
    page.keyboard.press("Escape")
    print("The film is compared with its plan: gaps named once, second look, approval and back OK", flush=True)
