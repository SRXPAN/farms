"""The library of the host in the montage studio: a refused file, the decision of the owner, a new edition and the way back."""

import hashlib
import json
import struct
import zipfile
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene
from workbench_farm import BASE
from workbench_stage import open_scene, settled

BOLT = BASE / "config/mascots/bolt"
BASIC = ("head", "body_idle", "body_hold", "eyes_open", "eyes_closed", "mouth_X", "mouth_D")
EXTRA = {"smile_wide.png": ("eyes_happy", {"role": "expression", "tags": ["delight"]}), "point_board.png": ("body_point", {"role": "pose", "poses": ["point"]}),
         "headset.png": ("mouth_A", {"role": "outfit", "poses": ["idle"]}), "robot.png": ("preview", {"role": "illustration", "tags": ["robot"]})}


def pack(path: Path, revision: int, spoil: bool = False) -> Path:
    """Our own robot as an artist would send it. The spoiled file differs from its description by one byte."""
    files, data = [], {}
    for name, (source, about) in ({f"{n}.png": (n, {"role": "base"}) for n in BASIC} | EXTRA).items():
        raw = (BOLT / f"{source}.png").read_bytes()
        width, height = struct.unpack(">II", raw[16:24])
        files.append(about | {"name": name, "width": width, "height": height, "size": len(raw), "sha256": hashlib.sha256(raw).hexdigest()})
        data[name] = raw
    if spoil:
        data["head.png"] = data["head.png"][:-1] + b"?"
    origin = {"author": "Factory", "date": "2026-12-27", "method": "drawn", "terms": "Local QA only", "proof": "Fixture 07"}
    doc = {"format": 1, "id": "bolt_ui", "name": "Болт зі студії", "revision": revision, "width": 640, "height": 760, "neck": [320, 494], "origin": origin, "files": files}
    with zipfile.ZipFile(path, "w") as z:
        z.writestr("pack.json", json.dumps(doc))
        for name, raw in data.items():
            z.writestr(name, raw)
    return path


def check_scene(page) -> None:
    """The window of a scene offers the drawings of the set. The frame is a real one, nothing is saved here."""
    editor = open_scene(page, 1)
    editor.locator(".ns-card:has(input[value=\"host\"])").click()
    settled(editor)
    plain = editor.locator(".sg-preview img").get_attribute("src")
    pick = editor.locator(".field", has_text="Жест із набору")
    pick.locator(".ui-select-btn").click()
    page.locator(".ui-select-opt:visible", has_text="point board").click()
    settled(editor)
    expect(editor.locator(".sg-problem")).to_be_empty()
    assert editor.locator(".sg-preview img").get_attribute("src") != plain, "the gesture is not on the frame"
    expect(editor.get_by_role("button", name="Зберегти")).to_be_enabled()
    editor.get_by_role("button", name="Скасувати").click()
    expect(editor).to_have_count(0)


def check_library(page, root: Path, errors: list, scenes: bool = False) -> None:
    brand = page.evaluate("FW.data.brands.find(b => b.slug === 'field').id")
    page.evaluate("brand => { FW.openNodeStudio({ type: 'render', brand }); }", brand)
    studio = page.locator("dialog[open]").last
    opener = studio.locator(f'[data-art-library="{brand}"]')
    opener.click()
    room = page.locator("dialog.art-library")
    expect(room).to_contain_text("Імпортуйте перший набір")
    choose = room.locator("input[type=file]")

    seen = len(errors)
    choose.set_input_files(pack(root / "bad.zip", 1, spoil=True))
    expect(room.get_by_role("status")).to_contain_text("head.png пошкоджене")
    assert all("400" in str(e) for e in errors[seen:]), errors[seen:]
    del errors[seen:]
    choose.set_input_files(pack(root / "one.zip", 1))
    expect(room).to_contain_text("На перевірці")
    expect(room.locator(".art-coverage")).to_contain_text("Вирази 1 із 20–30 · Жести 1 із 30–50 · Одяг 1 із 10–15")
    expect(room.get_by_role("button", name="Обрати для нових відео")).to_have_count(0)  # nothing to use before a decision
    assert_hygiene(page, root, "host library")

    # The trial scene: a gesture takes away the clothes that were not drawn for it.
    room.locator(".art-filters button", has_text="Одяг").click()
    room.locator(".art-file", has_text="headset").click()
    expect(room.locator('.art-scene img[alt="headset.png"]')).to_have_count(1)
    room.locator(".art-filters button", has_text="Усі").click()
    room.locator(".art-file", has_text="point board").click()
    expect(room.locator('.art-scene img[alt="headset.png"]')).to_have_count(0)
    expect(room.locator(".art-file", has_text="headset")).to_be_disabled()

    def approve() -> None:
        room.get_by_placeholder("Наприклад, договір").fill("Власний малюнок 07")
        room.get_by_text("Усі платформи", exact=True).click()
        room.get_by_role("button", name="Схвалити для бренду").click()
        expect(room.locator(".badge", has_text="Схвалено")).to_be_visible()

    def wear(name: str) -> None:
        room.get_by_role("button", name=name).click()
        expect(room).to_have_count(0)
        save()

    def save() -> None:
        with page.expect_response(lambda r: r.url.endswith("/api/studio/host") and r.request.method == "PUT") as saved:
            studio.get_by_role("button", name="Зберегти", exact=True).click()
        assert saved.value.ok, saved.value.text()

    approve()
    wear("Обрати для нових відео")
    first = page.evaluate("b => fetch('/api/studio/host?brand=' + b).then(r => r.json()).then(v => v.settings.mascot)", brand)
    assert first.startswith("art_")
    if scenes:
        check_scene(page)
    opener.click()
    choose.set_input_files(pack(root / "two.zip", 2))
    expect(room).to_contain_text("версія 2")
    approve()
    wear("Обрати для нових відео")
    opener.click()
    room.locator(".ui-select-btn").first.click()
    page.locator(".ui-select-opt:visible", has_text="версія 1").click()
    wear("Повернути цю версію")
    assert page.evaluate("b => fetch('/api/studio/host?brand=' + b).then(r => r.json()).then(v => v.settings.mascot)", brand) == first
    opener.click()
    expect(room.get_by_role("button", name="Обрано для бренду")).to_be_disabled()
    room.get_by_role("button", name="Відкликати права").click()
    page.locator("dialog[open]").last.get_by_role("button", name="Відкликати", exact=True).click()
    expect(room.locator(".badge", has_text="Відкликано")).to_be_visible()
    expect(room.locator(".art-scene")).to_have_count(0)
    page.keyboard.press("Escape")
    expect(room).to_have_count(0)
    # The brand is not left without a host in silence: the studio asks for another one.
    expect(studio.get_by_text("Права на обраний набір відкликано")).to_be_visible()
    studio.locator('[data-mascot="auto"]').click()
    save()
    expect(studio.get_by_text("Права на обраний набір відкликано")).to_have_count(0)
    page.keyboard.press("Escape")
    expect(page.locator("dialog[open]")).to_have_count(0)
    print("Host library: refused file, decision, trial scene, new edition, way back and withdrawn rights OK", flush=True)
