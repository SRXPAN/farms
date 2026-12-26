"""Visual audit of a busy farm: geometry, transitions and themes at 1440x900 and 1280x800.

Run with the publisher adapter's Python and installed Edge. Screenshots go to temp/ui_audit (ignored by Git).
"""

import tempfile
from datetime import UTC, datetime, timedelta
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_dom import assert_canvas, assert_hygiene, assert_layout
from workbench_farm import (
    BASE,
    HEADERS,
    database,
    poster,
    running,
    seed_full,
    stamp,
    watch,
)

OUT = BASE / "temp/ui_audit"
SIZES = ((1440, 900), (1280, 800))
MODES = {
    "videos": ["", "calendar"],
    "analytics": ["", "money", "health", "reply"],
    "system": ["", "integrations", "components", "storage", "logs", "build"],
}


def settle(page) -> None:
    """Waits for images, transitions and the first paint of the inspector."""
    page.evaluate("""() => Promise.all(document.getAnimations()
        .filter(a => Number.isFinite(a.effect.getComputedTiming().endTime)).map(a => a.finished.catch(() => null)).concat(null)).then(() => null)""")
    page.wait_for_timeout(120)


def theme(page, name: str) -> None:
    if page.evaluate("document.documentElement.dataset.theme || 'light'") != name:
        page.locator("#account").click()
        page.locator("#theme").click()
        page.keyboard.press("Escape")


def fit(page) -> None:
    page.locator(".canvas-controls button[aria-label='Вмістити все']").click()
    settle(page)


def close(page) -> None:
    if page.locator("#inspector.open").count():
        page.locator("#inspector button[aria-label='Закрити']").click()
        settle(page)


def check_motion(page, label: str) -> None:
    """Wires stay on their ports through zoom, pan, drag and reset."""
    area = page.locator(".canvas").bounding_box()
    x, y = area["x"] + area["width"] / 2, area["y"] + area["height"] - 40
    page.mouse.move(x, y)
    for delta in (-500, 900, 900, -300):
        page.mouse.wheel(0, delta)
        page.wait_for_timeout(60)
        assert_canvas(page, f"{label} zoom {delta}")
    page.mouse.down()
    for step in ((-160, -60), (120, -20), (40, 0)):
        page.mouse.move(x + step[0], y + step[1], steps=4)
        assert_canvas(page, f"{label} pan {step}")
    page.mouse.up()
    fit(page)
    card = page.locator(".node[data-node='voice']")
    box = card.bounding_box()
    page.mouse.move(box["x"] + 20, box["y"] + 20)
    page.mouse.down()
    page.mouse.move(box["x"] + 40, box["y"] + 150, steps=6)
    # While a card is in the hand it may pass over others, its wires follow anyway.
    ends = page.evaluate("() => { const p = document.querySelector(`g[data-wire='script>voice'] .wire-base`); return p.getTotalLength(); }")
    assert ends > 60, (label, "wire does not follow the card")
    page.mouse.up()
    settle(page)
    assert_canvas(page, label + " drop")
    # Dropping on top of another card moves it to the nearest free place.
    start, target = card.bounding_box(), page.locator(".node[data-node='render']").bounding_box()
    page.mouse.move(start["x"] + 20, start["y"] + 20)
    page.mouse.down()
    page.mouse.move(target["x"] + 24, target["y"] + 24, steps=6)
    page.mouse.up()
    settle(page)
    assert_canvas(page, label + " drop on a card")
    page.get_by_role("button", name="Скинути розкладку").click()
    settle(page)
    assert_canvas(page, label + " reset", tidy=True)


def check_inspectors(page, root: Path, label: str) -> None:
    """The panel slides over the canvas: no card moves, the panel never overflows."""
    for key in page.locator(".node:not(.ghost)").evaluate_all("list => list.map(n => n.dataset.node)"):
        close(page)
        fit(page)
        before = assert_canvas(page, key)["nodes"]
        page.locator(f".node[data-node='{key}'] strong").click()
        panel = page.locator("#inspector.open")
        expect(panel).to_be_visible()
        panel.locator(".inspector-body > :not(.skeleton)").first.wait_for()
        settle(page)
        assert assert_canvas(page, key)["nodes"] == before, (label, key, "the canvas moved")
        assert round(panel.bounding_box()["width"]) == 420, key
        assert_layout(page, f"{label} {key}")
        assert_hygiene(page, root, f"{label} {key}")
    close(page)


def check_publish(page) -> None:
    """The main button of a channel asks for the audience first. Cancel sends nothing."""
    fit(page)
    page.locator(".node.channel:not(.failed) strong").first.click()
    page.locator("#inspector.open").get_by_role("button", name="Опублікувати").click()
    dialog = page.locator("dialog.drawer.confirm[open]")
    expect(dialog.locator("select[name=visibility]")).to_have_value("private")
    dialog.get_by_role("button", name="Скасувати").click()
    expect(dialog).to_be_hidden()
    close(page)


def check_modes(page, root: Path, label: str) -> None:
    for mode, subs in MODES.items():
        page.locator(".logo" if mode == "home" else f"#nav a[data-view='{mode}']").click()
        for sub in subs:
            page.evaluate("route => { location.hash = route; }", mode + (f"/{sub}" if sub else ""))
            page.locator(f"#view-{mode}:not([aria-busy]) "
                + ("" if mode == "home" else f" .subnav a[aria-current='page'][href='#{mode}{'/' + sub if sub else ''}']")).wait_for()
            settle(page)
            assert_layout(page, f"{label} {mode}/{sub}")
            assert_hygiene(page, root, f"{label} {mode}/{sub}")
    page.locator("#nav a[data-view='canvas']").click()
    page.locator(".node").first.wait_for()


def shoot(page) -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    page.set_viewport_size({"width": 1440, "height": 900})
    page.mouse.move(700, 880)
    for name in ("dark", "light"):
        theme(page, name)
        fit(page)
        page.screenshot(path=OUT / f"canvas_{name}.png")
    theme(page, "dark")
    for name, key in (("channel", ".node.channel:not(.failed)"), ("device", ".node.phone:not(.failed)")):
        page.locator(key).first.locator("strong").click()
        page.locator("#inspector.open .section").first.wait_for()
        page.wait_for_timeout(500)
        page.screenshot(path=OUT / f"inspector_{name}.png")
        close(page)
    page.locator("#nav a[data-view='videos']").click()
    page.locator(".video-card img").first.wait_for()
    page.wait_for_timeout(400)
    page.screenshot(path=OUT / "videos_view.png")


def seed_scale_accounts(root: Path, client, url: str) -> tuple[str, str]:
    """Adds two extra browser accounts on the same (brand_id, platform), one WARMING_UP."""
    brands = client.get(url + "api/brands", headers=HEADERS).json()
    brand_id = brands[0]["id"]
    post = poster(client, url)
    acc_active = post("accounts", brand_id=brand_id, platform="youtube", handle="@field.notes.extra")
    acc_warm = post("accounts", brand_id=brand_id, platform="youtube", handle="@field.notes.warm")
    started = stamp(datetime.now(UTC) - timedelta(days=1))
    with database(root) as db:
        db.execute(
            "UPDATE platform_accounts SET publish_mode='camoufox',session_status='ACTIVE',account_status='ACTIVE' WHERE id=?",
            (acc_active,),
        )
        db.execute(
            "UPDATE platform_accounts SET publish_mode='camoufox',session_status='ACTIVE',"
            "account_status='WARMING_UP',warmup_started_at=?,warmup_days=4 WHERE id=?",
            (started, acc_warm),
        )
    return acc_active, acc_warm


def audit(browser, extra: int = 0) -> None:
    with tempfile.TemporaryDirectory(dir=BASE / ".cache", ignore_cleanup_errors=True) as tmp:
        root = Path(tmp)
        with running(root) as url:
            page = browser.new_page(viewport={"width": 1440, "height": 900})
            errors = watch(page, url)
            seed_full(root, page.request, url, extra)
            scale_accounts = seed_scale_accounts(root, page.request, url) if extra else ()
            page.goto(url + "#canvas")
            page.locator(".node").first.wait_for()
            for w, h in SIZES:
                page.set_viewport_size({"width": w, "height": h})
                for name in ("light", "dark"):
                    theme(page, name)
                    settle(page)
                    label = f"{w}x{h} {name} +{extra}"
                    found = assert_canvas(page, label, tidy=True)
                    if extra:
                        node_ids = {n["id"] for n in found["nodes"]}
                        acc_active, acc_warm = scale_accounts
                        assert {f"acc:{acc_active}", f"acc:{acc_warm}"}.issubset(node_ids), (label, node_ids)
                        warm_line = page.locator(f".node[data-node='acc:{acc_warm}'] .node-line").inner_text()
                        assert "Прогрів" in warm_line, (label, warm_line)
                        assert_hygiene(page, root, label)
                        continue
                    if name == "light":
                        check_motion(page, label)
                    check_inspectors(page, root, label)
                    check_publish(page)
                    check_modes(page, root, label)
                print(f"{w}x{h}: {len(found['nodes'])} nodes, {len(found['wires'])} wires, every transition OK", flush=True)
            if not extra:
                shoot(page)
            page.close()
            print("Console errors and failed requests:", errors, flush=True)
            assert not errors


if __name__ == "__main__":
    (BASE / ".cache").mkdir(exist_ok=True)
    with sync_playwright() as pw:
        edge = pw.chromium.launch(channel="msedge", headless=True)
        audit(edge)
        audit(edge, extra=9)
        edge.close()
