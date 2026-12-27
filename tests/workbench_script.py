"""A text written before its footage: read, stopped by a wrong edit, restored, approved and given shots."""

import json
import os
from datetime import UTC, datetime
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene
from workbench_farm import database, insert, stamp
from workbench_maker import open_page, screens

VIDEO = "var_text"
LINES = [
    "Why does the old harbor in this city glow brighter after midnight than at noon?",
    "Street lamps along the water switch to a warmer color once the last ferry leaves.",
    "Fishermen hang mirrors on their boats, so every small wave throws light back at houses.",
    "Those sparks climb the hill, hit the glass towers and fall onto the market square.",
    "Even the rain helps, turning each wet asphalt crossing into a long silver ribbon.",
    "So the harbor glows after midnight thanks to lamps, mirrors and wet asphalt together.",
]
ROLES = ["riddle", "fact", "fact", "fact", "fact", "why"]


def add_text(root: Path) -> None:
    ts = stamp(datetime.now(UTC))
    with database(root) as db:
        brand, source, old = db.execute(
            "SELECT v.brand_id,c.source_id,v.script_json FROM variants v JOIN source_clips c ON c.id=v.clip_id WHERE v.id='var_5'"
        ).fetchone()
        story = {
            "topic_id": json.loads(old)["topic_id"],
            "genre": "facts",
            "angle_title": "The night harbor",
            "hook_summary": "why the harbor glows",
            "hook_text": "The harbor glows after midnight",
            "caption_text": "Lamps, mirrors and wet asphalt: why the harbor glows at night.",
            "promise": "Why does the harbor glow at night?",
            "answer": "Lamps, mirrors and wet asphalt",
            "scenes": [
                {
                    "id": f"s{i + 1}",
                    "role": ROLES[i],
                    "narration": line,
                    "stance": "fact" if i else "question",
                    "visual": "night harbor",
                }
                for i, line in enumerate(LINES)
            ],
        }
        review = {
            "problems": [
                {
                    "code": "unnatural",
                    "scene": "s2",
                    "why": "Речення звучить офіційно",
                    "fix": "Скажи простіше",
                    "level": "note",
                    "by": "critic",
                }
            ],
            "fixes": [],
            "critic": "mock-critic",
        }
        insert(db, "source_clips", id=VIDEO, source_id=source, start_ms=70, end_ms=71, status="READY", created_at=ts, updated_at=ts)
        insert(
            db,
            "variants",
            id=VIDEO,
            clip_id=VIDEO,
            brand_id=brand,
            recipe_id="topic_autopilot",
            language="en-US",
            script_json=json.dumps(story),
            status="MUTATED",
            storyboard_hold=1,
            created_at=ts,
            updated_at=ts,
        )
        insert(db, "variant_editorial", variant_id=VIDEO, order_key="ui_check", review=json.dumps(review))
        # The library of the topic is permitted and tagged, one donor is not. No search may leave this computer.
        topic = story["topic_id"]
        db.execute(
            "INSERT INTO studio_brand_settings(brand_id,stock_search,updated_at) VALUES(?,0,?) "
            "ON CONFLICT(brand_id) DO UPDATE SET stock_search=0",
            (brand, ts),
        )
        shots = [row[0] for row in db.execute("SELECT id FROM topic_shots WHERE topic_id=? ORDER BY id", (topic,))]
        for i, shot in enumerate(shots):
            page = "https://youtu.be/pier1234567" if i == 0 else f"https://commons.wikimedia.org/wiki/File:Harbor_{i}.webm"
            db.execute(
                "UPDATE topic_shots SET source_url=?,license_terms=?,source_title=?,visual_tags=? WHERE id=?",
                (page, "" if i == 0 else "CC0", f"Harbor {i}", '["night","harbor"]', shot),
            )


def add_footage(root: Path) -> None:
    """Six scenes need more seconds than the eight short shots of the common farm have."""
    with database(root) as db:
        file, thumb, topic, ts = db.execute("SELECT file_path,thumb_path,topic_id,created_at FROM topic_shots WHERE id='shot_1'").fetchone()
        for i in range(8):
            copy = Path(file).with_name(f"spare_{i}.mp4")
            os.link(file, copy)
            insert(
                db, "topic_shots", id=f"shot_spare_{i}", topic_id=topic, file_path=str(copy), thumb_path=thumb, duration_ms=3000,
                is_clean=1, created_at=ts, source_url=f"https://commons.wikimedia.org/wiki/File:Spare_{i}.webm", license_terms="CC0",
                source_title=f"Spare {i}", visual_tags='["night","harbor"]',
            )


def saved(root: Path) -> tuple[dict, int, str]:
    with database(root) as db:
        script, approved, previous = db.execute(
            "SELECT v.script_json,e.approved,e.previous FROM variants v JOIN variant_editorial e ON e.variant_id=v.id WHERE v.id=?", (VIDEO,)
        ).fetchone()
    return json.loads(script), approved, previous


def check_scene(page, root: Path, studio, scenes) -> None:
    """The window of one scene: why a shot is closed, who allowed it, and a choice that keeps the text."""
    scenes.nth(2).get_by_role("button", name="Кадр сцени").click()
    scene = page.locator(".fr-inspector")
    expect(scene).to_contain_text(LINES[2])
    assert_hygiene(page, root, "scene footage")
    unknown = scene.get_by_role("button", name="Права невідомі")
    expect(unknown).to_have_count(1)
    unknown.click()
    form = page.get_by_role("dialog", name="Права на кадри")
    form.get_by_text("Письмовий дозвіл").click()
    form.get_by_label("Доказ").fill("Лист від автора №7")
    form.get_by_role("button", name="Зберегти").click()
    expect(form).to_have_count(0)
    allowed = scene.locator(".fr-choice", has=page.get_by_role("button", name="Письмовий дозвіл"))
    allowed.get_by_role("button", name="Взяти").click()
    expect(scene.locator('.fr-choice[aria-current="true"]')).to_contain_text("Harbor 0")
    page.keyboard.press("Escape")
    expect(scene).to_have_count(0)
    expect(scenes.nth(2).locator(".fr-line")).to_contain_text("обрано вручну")
    story, _, _ = saved(root)
    assert [s["narration"] for s in story["scenes"]] == LINES, "a shot changed the text"
    assert story["scenes"][2]["pick"]["shot"] == "shot_0", story["scenes"][2]["pick"]


def check_text_draft(page, root: Path) -> None:
    add_text(root)
    page.evaluate("FW.refresh()")
    brand = page.evaluate("FW.data.brands.find(b => b.slug === 'field').id")
    page.evaluate("brand => { FW.openNodeStudio({ type: 'script', brand }); }", brand)
    studio = page.locator(".node-studio")
    studio.get_by_text("The harbor glows after midnight").first.click()
    head, scenes = studio.locator(".tx-head"), studio.locator(".st-scene")
    expect(head).to_contain_text("Why does the harbor glow at night?")
    expect(scenes).to_have_count(6)
    expect(scenes.nth(1)).to_contain_text("Речення звучить офіційно")
    # Without a shot the words take the whole column.
    assert scenes.first.locator(".st-beat-body").bounding_box()["width"] > scenes.first.bounding_box()["width"] * 0.9
    assert_hygiene(page, root, "script text")

    # An edit that sells in a video without a call stops the approval, the version before it comes back.
    scenes.nth(1).locator("button.st-beat-text").click()
    scenes.nth(1).locator("textarea").fill("Street lamps along the water switch to a warmer color, see the link in bio now.")
    scenes.nth(1).get_by_role("button", name="Зберегти").click()
    approve = studio.get_by_role("button", name="Схвалити → Кадри")
    back = studio.get_by_role("button", name="Повернути попередню")
    expect(back).to_be_visible()
    expect(approve).to_be_disabled()
    assert saved(root)[2], "the version before the edit is lost"
    back.click()
    expect(approve).to_be_enabled()
    expect(scenes.nth(1)).to_contain_text(LINES[1])
    page.keyboard.press("Escape")
    expect(studio).to_have_count(0)
    open_page(page, "videos/" + VIDEO)
    maker = page.locator(".create")
    expect(maker.locator(".cr-bare textarea")).to_have_count(6)
    screens(page, "maker text without footage")

    open_page(page, "canvas")
    page.evaluate("brand => { FW.openNodeStudio({ type: 'script', brand }); }", brand)
    studio.get_by_text("The harbor glows after midnight").first.click()
    check_scene(page, root, studio, scenes)
    add_footage(root)
    page.keyboard.press("Escape")
    expect(studio).to_have_count(0)
    open_page(page, "videos/" + VIDEO)
    expect(maker.locator(".cr-scene textarea")).to_have_count(6)
    maker.get_by_role("button", name="Далі: голос").click()
    maker.get_by_role("button", name="Зробити відео").click()
    expect(maker.get_by_role("button", name="Схвалити")).to_be_visible(timeout=180000)
    story, approved, _ = saved(root)
    assert [s["narration"] for s in story["scenes"]] == LINES, "the search for footage changed the text"
    assert approved == 1 and len(set(story["shot_ids"])) == 6, story["shot_ids"]
    assert story["shot_ids"][2] == "shot_0", "the choice of the author was replaced"
    print("A text before its footage: remark, blocked edit, restore, shots and video OK", flush=True)
