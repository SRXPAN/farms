"""The small findings of the independent audit of 29.12.2026: each one is pressed here and its effect is read.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_small.py [check ...]

The farm is the temporary one of workbench_ux_actions.py: two brands, four finished videos, nothing leaves this computer.
"""

import json
import sys

from playwright.sync_api import expect
from workbench_ux_actions import PHRASES, Farm, main

CHECKS = []
CONTRAST = """q => { const n = document.querySelector(q), rgb = v => v.match(/[\\d.]+/g).slice(0, 3).map(Number);
  const light = c => { const [r, g, b] = c.map(v => { v /= 255; return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4; }); return .2126 * r + .7152 * g + .0722 * b; };
  let back = n; while (back && /, 0\\)$|transparent/.test(getComputedStyle(back).backgroundColor)) back = back.parentElement;
  const a = light(rgb(getComputedStyle(n).fill)), b = light(rgb(getComputedStyle(back || document.body).backgroundColor));
  return (Math.max(a, b) + .05) / (Math.min(a, b) + .05); }"""


def check(fn):
    CHECKS.append(fn)
    return fn


@check
def the_wave_is_visible_in_both_themes(f: Farm) -> None:
    d = f.review("var_a1")
    d.locator(".vr-wave[data-wave=ready]").wait_for()
    for theme in ("dark", "light"):
        f.page.evaluate("t => { document.documentElement.dataset.theme = t; }", theme)
        for part in (".vr-bars:not(.past)", ".vr-bars.past"):
            got = f.page.evaluate(CONTRAST, "dialog[open] " + part)
            assert got >= 3, (theme, part, got)
    f.page.evaluate("() => { document.documentElement.dataset.theme = 'dark'; }")


@check
def the_keyboard_stays_on_the_phrase(f: Farm) -> None:
    d = f.review("var_a1")
    where = "() => document.activeElement.getAttribute('aria-label') || document.activeElement.textContent"
    button = d.get_by_role("button", name="Редагувати фразу 0:02")
    button.focus()
    f.page.keyboard.press("Enter")
    f.dialog("Виправити субтитри").locator("textarea").fill("Нова друга фраза")
    f.dialog("Виправити субтитри").get_by_role("button", name="Застосувати").press("Enter")
    expect(d).to_contain_text("Нова друга фраза")
    assert f.page.evaluate(where) == "Редагувати фразу 0:02", f.page.evaluate(where)
    f.page.keyboard.press("Tab")
    f.page.keyboard.press("Enter")
    assert f.page.evaluate(where) == "Прибрати позначку 0:02", f.page.evaluate(where)
    d.get_by_role("button", name="Позначки 1").press("Enter")
    d.get_by_role("button", name="Прибрати позначку 0:02").press("Enter")  # the list has no phrase any more
    assert f.page.evaluate(where).startswith("Позначки"), f.page.evaluate(where)


@check
def the_size_is_read_from_the_file(f: Farm) -> None:
    d = f.review("var_a1")
    expect(d.locator(".vr-info")).to_contain_text("540 × 960")  # the seeded film is small on purpose
    expect(d.locator(".vr-info")).not_to_contain_text("1080")


@check
def the_newest_video_is_measured_for_the_whole_farm(f: Farm) -> None:
    f.open("canvas")
    f.page.evaluate("FW.setBrand('')")
    asked = []
    f.page.on("response", lambda r: asked.append((r.status, r.request.post_data_json)) if r.url.endswith("/studio/qc-check") else None)
    with f.page.expect_response("**/api/studio/qc-check", timeout=60000):
        f.page.evaluate("() => { FW.checkNewest(); }")
    f.page.wait_for_timeout(300)
    newest = f.page.evaluate("FW.data.variants.find(v => v.has_video).id")
    assert asked == [(200, {"variant_id": newest, "brand_id": f.one("SELECT brand_id FROM variants WHERE id=?", newest)})], asked
    expect(f.page.locator(".toast").last).to_contain_text("Перевірено:")


@check
def the_mode_is_changed_on_a_narrow_screen(f: Farm) -> None:
    for size in ((390, 844), (683, 384)):  # a phone and a laptop at 200 %
        f.page.set_viewport_size({"width": size[0], "height": size[1]})
        f.open("videos")
        for name, left in (("Простий режим", "simple"), ("Професійний режим", "pro")):
            f.page.locator("#side-brand button").click()
            item = f.page.get_by_role("menuitem", name=name)
            item.scroll_into_view_if_needed()
            expect(item.locator("span")).to_be_visible()
            item.press("Enter")
            expect(f.page.locator("body")).to_have_attribute("data-ux-mode", left)
            expect(f.page.locator("#brand-menu")).to_be_hidden()
    f.page.set_viewport_size({"width": 1440, "height": 900})
    expect(f.page.locator("#side-foot #ux-mode-switch")).to_be_visible()
    assert f.page.locator("#side-foot #ux-mode-switch").get_attribute("role") is None


@check
def a_second_window_does_not_write_over_the_notes(f: Farm) -> None:
    first = f.review("var_b1")
    url = f.url + "api/variants/var_b1/notes"
    seen = f.page.request.get(url).json()
    f.edit(first, "Слова першого вікна")
    f.dialog("Виправити субтитри").get_by_role("button", name="Застосувати").click()
    expect(first.locator(".vr-saved")).to_have_attribute("data-state", "saved")
    headers = {"X-Factory-UI": "1", "Content-Type": "application/json"}
    body = {"revision": seen["revision"], "cues": [{"start": 0, "end": 2, "text": "Чуже"}], "bookmarks": [], "checks": []}
    assert f.page.request.put(url, headers=headers, data=json.dumps(body)).status == 400, "a save without a version was taken"
    assert f.page.request.put(url, headers=headers, data=json.dumps({**body, "base": ""})).status == 409
    assert f.saved_cues("var_b1") == f"Слова першого вікна | {PHRASES[1]}", f.saved_cues("var_b1")


@check
def a_post_says_whose_clock_it_is(f: Farm) -> None:
    f.open("videos")
    texts = f.page.evaluate("""() => { const here = Intl.DateTimeFormat().resolvedOptions().timeZone, at = '2027-03-01T10:00:00Z', kept = FW.data.brands;
      FW.data.brands = [{ id: 'same', target_timezone: here }, { id: 'far', target_timezone: here === 'Asia/Tokyo' ? 'America/Lima' : 'Asia/Tokyo' }];
      const out = ['same', 'far'].map(brand_id => FW.postTime({ brand_id, scheduled_at: at }));
      FW.data.brands = kept; return out; }""")
    assert "час ПК" not in texts[0] and texts[1] == texts[0] + ", час ПК", texts


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:], CHECKS))
