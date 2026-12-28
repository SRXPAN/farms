"""The live farm canvas: navigation, dragging, inspectors, animated wires. Geometry is in workbench_dom.py."""

import re
from datetime import UTC, datetime
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_canvas, assert_hygiene, assert_layout
from workbench_farm import database, insert, stamp
from workbench_layout import open_mode
from workbench_maker import check_first_brand

STAGES = {"scout", "import", "script", "voice", "render", "qc", "analytics"}
WIRES = {"scout>script", "import>script", "script>voice", "voice>render", "render>qc", "analytics>script"}
KEY = "fastcore.canvas.v2"


def node(page, key: str):
    return page.locator(f".node[data-node='{key}']")


def close_inspector(page) -> None:
    if page.locator("#inspector.open").count():
        page.locator("#inspector button[aria-label='Закрити']").click()
    expect(page.locator("#inspector")).to_be_hidden()


def fit(page) -> None:
    page.locator(".canvas-controls button[aria-label='Вмістити все']").click()
    page.wait_for_timeout(350)


def open_node(page, key: str):
    """A real click on the card, as the operator does it."""
    close_inspector(page)
    fit(page)
    node(page, key).locator("strong").click()
    panel = page.locator("#inspector.open")
    expect(panel).to_be_visible()
    panel.locator(".inspector-body > :not(.skeleton)").first.wait_for()
    return panel


def free_spot(page) -> None:
    """Clicks the board itself: not a card, a wire, the toolbar or the open panel."""
    point = page.evaluate("""() => {
      const area = document.querySelector('.canvas'), r = area.getBoundingClientRect();
      for (let y = r.bottom - 8; y > r.top; y -= 8) for (let x = r.left + 8; x < r.right; x += 8) {
        const hit = document.elementFromPoint(x, y);
        if (hit && area.contains(hit) && !hit.closest('.node, .wire, button, a, #inspector, .canvas-dock, .canvas-top')) return [x, y];
      }
    }""")
    assert point, "the board must keep a free spot"
    page.mouse.click(*point)


def scale(page) -> int:
    return int(page.locator(".canvas-controls > button:not(.btn)").inner_text().rstrip("%"))


def check_graph(page) -> None:
    found = assert_canvas(page, f"graph {page.viewport_size}", tidy=True)
    wires = {w["id"] for w in found["wires"]}
    assert {n["id"] for n in found["nodes"]} >= STAGES
    assert wires >= WIRES
    assert any(k.startswith("topic:") and k.endswith(">scout") for k in wires), "topic is not wired"
    assert any(k.startswith("qc>") for k in wires), "distribution is not wired"
    for item in found["nodes"]:
        x, y, w, _ = item["box"]
        assert x >= 0 and y >= 56 and x + w <= page.viewport_size["width"], ("fit to view", item)
    print(f"{len(found['nodes'])} nodes and {len(wires)} wires at {page.viewport_size} OK", flush=True)


def check_navigation(page) -> None:
    # Asked for again while it still loads, the board is built once and is not empty.
    page.reload(wait_until="domcontentloaded")
    page.evaluate("FW.go('canvas'); FW.go('canvas')")
    node(page, "voice").wait_for(timeout=10000)
    area = page.locator(".canvas").bounding_box()
    cx, cy = area["x"] + area["width"] / 2, area["y"] + area["height"] - 60
    start = scale(page)
    page.mouse.move(cx, cy)
    page.mouse.wheel(0, -400)
    page.wait_for_timeout(80)
    assert scale(page) > start, "wheel must zoom in"
    for delta, limit in ((900, 40), (-900, 180)):
        for _ in range(22):
            page.mouse.wheel(0, delta)
        page.wait_for_timeout(80)
        assert scale(page) == limit, scale(page)
    fit(page)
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
    fit(page)
    print(f"Zoom 40–180%, pan and fit ({start}%) OK", flush=True)


def wire_paths(page) -> dict:
    return page.locator("g[data-wire]").evaluate_all(
        "list => Object.fromEntries(list.map(g => [g.dataset.wire, g.querySelector('.wire-base').getAttribute('d')]))"
    )


def check_directions(page, key: str = "voice") -> None:
    """A real pointer carries the card four ways. It keeps up with the hand, only its own wires are redrawn."""
    card, at = node(page, key), page.locator(".canvas").bounding_box()
    for dx, dy in ((-90, 0), (90, 0), (0, 70), (0, -70)):
        home, paths = card.bounding_box(), wire_paths(page)
        x, y = home["x"] + 20, home["y"] + 20
        page.mouse.move(x, y)
        page.mouse.down()
        page.mouse.move(x + dx, y + dy, steps=12)
        expect(card).to_have_class(re.compile("dragging"))
        held, live = card.bounding_box(), wire_paths(page)
        assert abs(held["x"] - home["x"] - dx) < 2 and abs(held["y"] - home["y"] - dy) < 2, ((dx, dy), home, held)
        moved = {wire for wire in paths if paths[wire] != live[wire]}
        assert moved == {wire for wire in paths if key in wire.split(">")}, ((dx, dy), moved)
        page.mouse.up()
        expect(card).not_to_have_class(re.compile("dragging"))
        page.wait_for_timeout(300)
        assert_canvas(page, f"drop {dx}:{dy}")
        saved = page.evaluate(f"JSON.parse(localStorage.getItem('{KEY}'))")[key]
        assert all(v % 16 == 0 for v in saved), ("the drop must land on the 16px grid", saved)
    assert at == page.locator(".canvas").bounding_box()
    expect(page.locator("#inspector")).to_be_hidden()


def check_dragging(page) -> None:
    wire = page.locator("g[data-wire='script>voice'] .wire-base")
    start = node(page, "voice").bounding_box()
    check_directions(page)
    home, path = node(page, "voice").bounding_box(), wire.get_attribute("d")
    x, y = home["x"] + home["width"] / 2, home["y"] + home["height"] - 14
    page.mouse.move(x, y)
    page.mouse.down()
    page.mouse.move(x + 30, y + 120, steps=6)
    assert wire.get_attribute("d") != path, "the wire must follow the card while it is dragged"
    page.mouse.up()
    expect(page.locator("#inspector")).to_be_hidden()
    assert list(page.evaluate(f"JSON.parse(localStorage.getItem('{KEY}'))")) == ["voice"]
    paths = wire_paths(page)
    page.reload()
    node(page, "voice").wait_for()
    assert wire_paths(page) == paths, "the position must survive a reload"
    assert_canvas(page, "saved position")
    page.get_by_role("button", name="Скинути розкладку").click()
    page.wait_for_timeout(350)
    assert page.evaluate(f"localStorage.getItem('{KEY}')") is None
    expect(page.locator("#reset-layout")).to_be_hidden()
    back = node(page, "voice").bounding_box()
    assert abs(back["x"] - start["x"]) < 2 and abs(back["y"] - start["y"]) < 2, (start, back)
    print("Drag in four directions, live wires, saved positions and reset OK", flush=True)


def check_console(page) -> None:
    """The strip under the schema opens from code and by hand, remembers its state and never covers the toolbar."""
    strip, toggle = page.locator(".schema-console"), page.locator(".schema-console-toggle")
    expect(toggle).to_have_attribute("aria-expanded", "false")
    page.evaluate("FW.canvasConsole.open()")
    expect(toggle).to_have_attribute("aria-expanded", "true")
    expect(strip.locator(".schema-console-head").last).to_have_text("Останні події")
    page.wait_for_timeout(350)
    top = strip.bounding_box()["y"]
    for part in page.locator(".canvas-controls, #onboarding, .node").all():
        if part.is_visible():
            box = part.bounding_box()
            assert box["y"] + box["height"] <= top + 1, (part.get_attribute("class"), box, top)
    page.reload()
    node(page, "voice").wait_for()
    expect(toggle).to_have_attribute("aria-expanded", "true")
    toggle.click()
    expect(toggle).to_have_attribute("aria-expanded", "false")
    page.wait_for_timeout(350)
    fit(page)
    print("Queue console: opened from code, remembered, clear of the toolbar OK", flush=True)


def check_scout_node(page) -> None:
    """The card and the panel of «Кадри» show the counts of /api/topics, a stock row opens the studio on its topic."""
    topics = page.evaluate("FW.data.topics.topics.filter(t => FW.inBrand(t.brand_id))")
    clean, bad, untagged, scanned, text = (sum(t["shots_" + k] for t in topics) for k in ("clean", "rejected", "untagged", "scanned", "text"))
    total, card = clean + bad + untagged, node(page, "scout")
    line = f"PP-OCR: {scanned}/{total}" if scanned != total else re.compile(r"^\d+ тем[аи]?" + (" · PP-OCR OK$" if total else "$"))
    expect(card.locator(".node-line")).to_have_text(line)
    assert card.locator(".node-line span").evaluate("e => e.scrollWidth <= e.clientWidth"), "the state must fit"
    expect(card.locator(".node-run")).to_have_attribute("title", "Шукати кадри")
    counts = card.locator(".scout-counts")
    expect(counts).to_contain_text(f"{clean} прийнято")
    for number, label in ((bad, "брак"), (text, "з текстом"), (untagged, "без оцінки")):
        assert re.findall(rf"(\d+) {label}", counts.inner_text()) == [str(number)] * bool(number), label
    panel = open_node(page, "scout")
    expect(panel.locator(".inspector-actions .btn")).to_have_text(["Шукати кадри", "Скан тексту"])
    expect(panel.locator(".inspector-body h3")).to_have_text(["Останні кадри", "Запас кадрів"])
    for topic in topics:
        row = panel.locator(f".stock-row[data-key='stock:{topic['id']}']")
        expect(row.locator(".stock-count")).to_have_text(f"{topic['shots_clean']} / {topic['min_clean_shots'] or 8}")
    shown = next(t for t in topics if t["id"] == page.evaluate("FW.studioAim.target.topic"))
    expect(panel.locator(".scout-summary")).to_contain_text(f"{shown['shots_clean']} прийнято")
    # An open journal must not hold back the counts, and a redraw must not close it.
    journal = panel.locator(".node-journal")
    journal.locator("summary").click()
    page.evaluate("id => { FW.data.topics.topics.find(t => t.id === id).shots_text += 7; return FW.refreshInspector(); }", shown["id"])
    expect(panel.locator(".scout-summary")).to_contain_text(f"{shown['shots_text'] + 7} з текстом")
    expect(journal).to_have_attribute("open", "")
    expect(journal.locator("summary")).to_have_text(re.compile(r"^Події · \d+$"))
    page.evaluate("FW.canvas.refresh(true)")
    last = topics[-1]
    panel.locator(f".stock-row[data-key='stock:{last['id']}']").click()
    studio = page.locator("dialog.node-studio[open]")
    expect(studio.locator(".ns-col")).to_have_count(3)
    assert page.evaluate("FW.studioActive().data.topic_id") == last["id"]
    page.keyboard.press("Escape")
    print("Counts of the shots node, its journal and the studio of a topic OK", flush=True)


def add_event(root: Path, job: str, stage: str, status: str, pct: int, label: str) -> None:
    with database(root) as db:
        insert(
            db, "pipeline_events", job_id=job, node_id="", item_id="", entity_type="", entity_id="", stage=stage,
            status=status, progress_pct=pct, step_label=label, created_at=stamp(datetime.now(UTC)),
        )


def check_live_flow(page, root: Path) -> None:
    """An adapter event lights up the stage, its incoming wire and the open inspector."""
    with database(root) as db:
        topic = db.execute("SELECT id FROM topics").fetchone()[0]
    panel = open_node(page, "scout")
    add_event(root, topic, "ingestion", "RUNNING", 62, "завантаження 4/6")
    card = node(page, "scout")
    expect(card).to_have_class(re.compile("working"))
    expect(card.locator("progress")).to_have_js_property("value", 62)
    expect(card).to_contain_text("62%")
    expect(card).to_have_attribute("title", re.compile("City walks"))
    expect(panel.locator(".inspector-live")).to_contain_text("62%")
    expect(panel.locator(".event-list")).to_contain_text("завантаження 4/6")
    wire = page.locator(f"g[data-wire='topic:{topic}>scout']")
    expect(wire).to_have_class(re.compile(r"\bflow\b"))
    assert wire.locator(".wire-flow").evaluate("e => getComputedStyle(e).animationName") == "flow"
    assert_canvas(page, "live flow")
    add_event(root, topic, "ingestion", "DONE", 100, "готово")
    expect(card).not_to_have_class(re.compile("working"))
    expect(wire).not_to_have_class(re.compile(r"\bflow\b"))
    expect(panel.locator(".event-list .event")).to_have_count(2)
    expect(panel.locator(".node-journal summary")).to_have_text("Події · 2")
    print("SSE event, pulsing wire, progress and node journal OK", flush=True)


def check_pilot(page) -> None:
    """The switch reflects the loop state. Enabling always asks first, cancel changes nothing."""
    pilot = page.locator("#pilot")
    expect(pilot).to_have_attribute("aria-checked", "false")
    expect(pilot).to_contain_text("автопілот", ignore_case=True)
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
    expect(card).to_have_class(re.compile("failed"))
    expect(card.locator(".node-line.bad")).to_have_text("Перевірте пост")
    expect(page.locator(f"g[data-wire='qc>{card.get_attribute('data-node')}']")).to_have_class(re.compile("error"))
    page.locator("#attention").click()
    drawer = page.locator("dialog[open]")
    expect(drawer).to_contain_text("Перевірте пост · @field")
    page.keyboard.press("Escape")
    expect(drawer).to_be_hidden()


def check_inspectors(page, root: Path) -> None:
    for key in page.locator(".node:not(.ghost)").evaluate_all("list => list.map(n => n.dataset.node)"):
        panel = open_node(page, key)
        # The panel slides in. Its box is fractional until the transition ends.
        panel.evaluate("p => Promise.all(p.getAnimations().map(a => a.finished.catch(() => null)))")
        assert round(panel.bounding_box()["width"]) == 420, key
        assert panel.locator(".inspector-body > *").count(), (key, "empty panel")
        expect(node(page, key)).to_have_class(re.compile("selected"))
        assert_layout(page, key)
        assert_hygiene(page, root, key)
    close_inspector(page)
    node(page, "qc").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#inspector h2")).to_have_text("Якість")
    free_spot(page)
    expect(page.locator("#inspector")).to_be_hidden()
    print("Every node opens its live inspector OK", flush=True)


def check_covered_cards(page) -> None:
    """The open panel covers cards without moving them. The chip fits the farm beside it, closing restores the view."""
    world, gliding = page.locator(".world"), re.compile("gliding")
    page.get_by_role("button", name="Вмістити все").last.click()
    expect(world).not_to_have_class(gliding)
    home = world.get_attribute("style")
    open_node(page, "script")
    assert world.get_attribute("style") == home, "a click never moves the canvas"
    chip = page.locator("#covered")
    expect(chip).to_contain_text("під панеллю")
    chip.click()
    expect(chip).to_be_hidden()
    expect(world).not_to_have_class(gliding)
    edge = page.locator("#inspector").bounding_box()["x"]
    for card in page.locator(".node").all():
        box = card.bounding_box()
        assert box["x"] + box["width"] <= edge + 1, (card.get_attribute("data-node"), box, edge)
    page.keyboard.press("Escape")
    expect(page.locator("#inspector")).to_be_hidden()
    expect(world).to_have_attribute("style", home)
    # A viewpoint chosen by the operator comes back as well, not the automatic one.
    page.get_by_role("button", name="Збільшити").click()
    expect(world).not_to_have_class(gliding)
    zoomed = page.locator(".canvas-controls button[title='Вмістити все']").first.inner_text()
    node(page, "script").locator("strong").click()  # open_node would fit the farm first
    chip.click()
    expect(chip).to_be_hidden()
    close_inspector(page)
    expect(page.locator(".canvas-controls button[title='Вмістити все']").first).to_have_text(zoomed)
    page.get_by_role("button", name="Вмістити все").last.click()
    expect(page.locator("#inspector select, #inspector button")).to_have_count(0)
    print("Cards under the panel, fit beside it and restored view OK", flush=True)


def check_studio_results(page) -> None:
    """A caught renderer exception shows a callout even when the console stays clean."""
    close_inspector(page)
    fit(page)
    for key in ("import", "scout", "script", "voice", "render", "qc"):
        node(page, key).dblclick(delay=45)
        studio = page.locator("dialog.node-studio[open]")
        expect(studio.locator(".ns-col")).to_have_count(3)
        expect(studio.locator(".ns-col-body > .callout.bad")).to_have_count(0)
        if key == "import":
            expect(studio.get_by_label("Посилання YouTube")).to_be_visible()
        for col in studio.locator(".ns-col-body").all():
            assert col.evaluate("el => el.childElementCount > 0 && el.scrollWidth <= el.clientWidth + 1"), key
        page.keyboard.press("Escape")
        expect(studio).to_have_count(0)
    print("All production studio columns and import without feeds OK", flush=True)


def check_empty_canvas(page, url: str) -> None:
    """An invitation must not run ADB or create anything on an empty farm."""
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method == "POST" else None)
    page.goto(url)
    expect(page.locator("#view-canvas")).to_be_visible()
    for kind in ("topic", "phone"):
        expect(node(page, "add:" + kind)).to_be_visible()
    expect(node(page, "add:channel")).to_have_count(0)
    check_first_brand(page)
    expect(page.locator("#tracker")).to_be_hidden()
    expect(page.locator(".wire.used, .topic-collage img")).to_have_count(0)
    node(page, "add:phone").click()
    dialog = page.get_by_role("dialog", name="Сканувати телефон")
    expect(dialog).to_be_visible()
    scan = dialog.get_by_role("button", name="Сканувати", exact=True)
    if page.evaluate("FW.data.devices.adb_available"):
        expect(scan).to_be_enabled()
    else:
        expect(scan).to_be_disabled()
        expect(dialog).to_contain_text("Налаштування → Компоненти і TTS")
    page.keyboard.press("Escape")
    expect(dialog).to_have_count(0)
    assert not writes, writes
    print("Empty farm, phone preflight without automatic ADB scan OK", flush=True)


def check_canvas(page, root: Path) -> None:
    open_mode(page, "canvas")
    for w, h in ((1280, 800), (1440, 900)):
        page.set_viewport_size({"width": w, "height": h})
        page.wait_for_timeout(150)
        check_graph(page)
    check_navigation(page)
    check_dragging(page)
    check_console(page)
    check_covered_cards(page)
    check_studio_results(page)
    check_pilot(page)
    check_errors_visible(page)
    check_scout_node(page)
    check_inspectors(page, root)
    check_live_flow(page, root)
    close_inspector(page)
