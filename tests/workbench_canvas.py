"""The live farm canvas: geometry, navigation, dragging, inspectors and animated wires."""

import re
import sqlite3
from contextlib import closing
from datetime import UTC, datetime
from pathlib import Path

from playwright.sync_api import expect
from workbench_layout import assert_layout, assert_ui_hygiene, open_mode

STAGES = ("scout", "import", "script", "voice", "render", "qc", "analytics")
WIRES = ("scout>script", "import>script", "script>voice", "voice>render", "render>qc", "analytics>script")


def node(page, key: str):
    return page.locator(f".node[data-node='{key}']")


def open_node(page, key: str):
    """A real click on the card, as the operator does it."""
    if page.locator("#inspector").is_visible():
        page.locator("#inspector button[aria-label='Закрити інспектор']").click()
    page.locator(".canvas-controls button[aria-label='Вмістити все']").click()
    page.wait_for_timeout(350)
    node(page, key).locator(".node-name").first.click()
    panel = page.locator("#inspector")
    expect(panel).to_be_visible()
    panel.locator(".inspector-body > :not(.skeleton)").first.wait_for()
    return panel


def scale(page) -> int:
    return int(page.locator(".canvas-controls > button:not(.btn)").inner_text().rstrip("%"))


def check_geometry(page) -> None:
    boxes = page.locator(".node").evaluate_all(
        "list => list.map(n => { const r = n.getBoundingClientRect(); return [n.dataset.node, r.x, r.y, r.width, r.height]; })"
    )
    assert {b[0] for b in boxes} >= set(STAGES), boxes
    for key, x, y, w, h in boxes:
        assert w > 60 and h > 60 and x >= 0 and y >= 56 and x + w <= page.viewport_size["width"], (key, x, y, w, h)
    for i, a in enumerate(boxes):
        for b in boxes[i + 1 :]:
            apart = a[1] + a[3] <= b[1] or b[1] + b[3] <= a[1] or a[2] + a[4] <= b[2] or b[2] + b[4] <= a[2]
            assert apart, ("cards overlap", a, b)
    wires = dict(
        page.locator(".wires g[data-wire]").evaluate_all(
            "list => list.map(g => [g.dataset.wire, [g.firstChild.getAttribute('d'), g.firstChild.getTotalLength()]])"
        )
    )
    assert set(wires) >= set(WIRES), wires.keys()
    assert any(k.startswith("topic:") and k.endswith(">scout") for k in wires), "topic is not wired"
    assert any(k.startswith("qc>") for k in wires), "distribution is not wired"
    for key, (path, length) in wires.items():
        assert "NaN" not in path and length > 12, (key, path, length)
    print(f"{len(boxes)} nodes and {len(wires)} wires at {page.viewport_size} OK", flush=True)


def check_navigation(page) -> None:
    view = page.locator(".canvas")
    area = view.bounding_box()
    cx, cy = area["x"] + area["width"] / 2, area["y"] + area["height"] - 60
    start = scale(page)
    page.mouse.move(cx, cy)
    page.mouse.wheel(0, -400)
    page.wait_for_timeout(80)
    assert scale(page) > start, "wheel must zoom in"
    for _ in range(14):
        page.mouse.wheel(0, 900)
    page.wait_for_timeout(80)
    assert scale(page) == 40, scale(page)
    for _ in range(22):
        page.mouse.wheel(0, -900)
    page.wait_for_timeout(80)
    assert scale(page) == 180, scale(page)
    page.get_by_role("button", name="Вмістити все").click()
    page.wait_for_timeout(350)
    assert scale(page) == start
    before = node(page, "script").bounding_box()
    page.mouse.move(cx, cy)
    page.mouse.down()
    page.mouse.move(cx - 90, cy - 40, steps=5)
    page.mouse.up()
    after = node(page, "script").bounding_box()
    assert round(after["x"] - before["x"]) == -90 and round(after["y"] - before["y"]) == -40, (before, after)
    page.get_by_role("button", name="Збільшити").click()
    page.wait_for_timeout(350)
    assert scale(page) > start
    page.get_by_role("button", name="Вмістити все").click()
    page.wait_for_timeout(350)
    print(f"Zoom 40–180%, pan and fit ({start}%) OK", flush=True)


def check_dragging(page) -> None:
    wire = page.locator("g[data-wire='script>voice'] .wire-base")
    home, path = node(page, "voice").bounding_box(), wire.get_attribute("d")
    x, y = home["x"] + home["width"] / 2, home["y"] + home["height"] - 14
    page.mouse.move(x, y)
    page.mouse.down()
    page.mouse.move(x + 30, y + 120, steps=6)
    assert wire.get_attribute("d") != path, "the wire must follow the card while it is dragged"
    page.mouse.up()
    expect(page.locator("#inspector")).to_be_hidden()
    moved = page.evaluate("JSON.parse(localStorage.getItem('fastcore.canvas.positions'))")
    assert list(moved) == ["voice"], moved
    path = wire.get_attribute("d")
    page.reload()
    node(page, "voice").wait_for()
    assert wire.get_attribute("d") == path, "the position must survive a reload"
    page.get_by_role("button", name="Скинути розкладку").click()
    page.wait_for_timeout(350)
    assert page.evaluate("localStorage.getItem('fastcore.canvas.positions')") is None
    expect(page.locator("#reset-layout")).to_be_hidden()
    back = node(page, "voice").bounding_box()
    assert abs(back["x"] - home["x"]) < 2 and abs(back["y"] - home["y"]) < 2, (home, back)
    print("Drag, live wires, saved positions and reset OK", flush=True)


def add_event(root: Path, job: str, stage: str, status: str, pct: int, label: str) -> None:
    now = datetime.now(UTC).isoformat(timespec="milliseconds").replace("+00:00", "Z")
    with closing(sqlite3.connect(root / "data/factory.db", timeout=10)) as db, db:
        db.execute(
            "INSERT INTO pipeline_events(job_id,node_id,item_id,entity_type,entity_id,stage,status,progress_pct,step_label,"
            "created_at) VALUES(?,'','','','',?,?,?,?,?)",
            (job, stage, status, pct, label, now),
        )


def check_live_flow(page, root: Path) -> None:
    """An adapter event lights up the stage, its incoming wire and the open inspector."""
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        topic = db.execute("SELECT id FROM topics").fetchone()[0]
    panel = open_node(page, "scout")
    add_event(root, topic, "ingestion", "RUNNING", 62, "завантаження відео без звуку 4/6")
    card = node(page, "scout")
    expect(card).to_have_class(re.compile("working"))
    expect(card.locator("progress")).to_have_js_property("value", 62)
    expect(card).to_contain_text("City walks")
    expect(panel.locator(".inspector-now")).to_contain_text("62%")
    expect(panel.locator(".event-list")).to_contain_text("завантаження відео без звуку 4/6")
    wire = page.locator(f"g[data-wire='topic:{topic}>scout']")
    expect(wire).to_have_class(re.compile(r"\bflow\b"))
    assert wire.locator(".wire-flow").evaluate("e => getComputedStyle(e).animationName") == "flow"
    add_event(root, topic, "ingestion", "DONE", 100, "готово")
    expect(card).not_to_have_class(re.compile("working"))
    expect(wire).not_to_have_class(re.compile(r"\bflow\b"))
    expect(panel.locator(".event-list .event")).to_have_count(2)
    print("SSE event, pulsing wire, progress and node journal OK", flush=True)


def check_pilot(page) -> None:
    """The pill reflects the loop state. Enabling always asks first, cancel changes nothing."""
    pilot = page.locator("#pilot")
    expect(pilot).to_have_attribute("aria-checked", "false")
    expect(pilot).to_contain_text("OFF")
    expect(pilot).to_have_attribute("title", re.compile("Тем на автопілоті — 0"))
    expect(page.locator("#tick")).to_be_disabled()
    pilot.click()
    dialog = page.locator("dialog.drawer.confirm[open]")
    expect(dialog).to_contain_text("Увімкнути автопілот")
    dialog.get_by_role("button", name="Скасувати").click()
    expect(dialog).to_be_hidden()
    expect(pilot).to_have_attribute("aria-checked", "false")
    expect(pilot).to_be_enabled()


def check_errors_visible(page) -> None:
    """The seeded channel has an unresolved post and a Shield pause."""
    card = page.locator(".node.channel, .node.outbox").first
    expect(card).to_have_class(re.compile("tone-bad"))
    expect(card.locator(".node-alert")).to_be_visible()
    expect(page.locator(f"g[data-wire='qc>{card.get_attribute('data-node')}']")).to_have_class(re.compile("error"))
    page.locator("#attention").click()
    drawer = page.locator("dialog[open]")
    expect(drawer).to_contain_text("Перевірте публікацію")
    page.keyboard.press("Escape")
    expect(drawer).to_be_hidden()


def check_inspectors(page, root: Path) -> None:
    for key in page.locator(".node:not(.ghost)").evaluate_all("list => list.map(n => n.dataset.node)"):
        panel = open_node(page, key)
        assert panel.bounding_box()["width"] == 420, key
        expect(panel.locator(".inspector-now h3")).to_have_text("Зараз")
        expect(panel.locator(".event-list")).to_have_count(1)
        assert panel.locator(".inspector-actions button").count(), (key, "no actions")
        expect(node(page, key)).to_have_class(re.compile("selected"))
        assert_layout(page, key)
        assert_ui_hygiene(page, root, key)
    page.keyboard.press("Escape")
    page.locator("#inspector button[aria-label='Закрити інспектор']").click()
    expect(page.locator("#inspector")).to_be_hidden()
    node(page, "qc").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#inspector")).to_contain_text("Контроль якості")
    page.locator(".canvas").click(position={"x": 400, "y": 780})
    expect(page.locator("#inspector")).to_be_hidden()
    print("Every node opens its live inspector OK", flush=True)


def check_canvas(page, root: Path) -> None:
    open_mode(page, "canvas")
    for w, h in ((1280, 800), (1440, 900)):
        page.set_viewport_size({"width": w, "height": h})
        page.wait_for_timeout(150)
        check_geometry(page)
    check_navigation(page)
    check_dragging(page)
    check_pilot(page)
    check_errors_visible(page)
    check_inspectors(page, root)
    check_live_flow(page, root)
