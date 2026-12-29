"""A brand with two channels of one platform: a video goes to each of them once, by the buttons of its own card.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_channels.py

The farm, the videos and the report are those of workbench_ux_actions.py.
"""

import sys

import workbench_ux_actions as ux
from playwright.sync_api import expect

ux.CHECKS.clear()


def plan(f: ux.Farm, video: str, button: str, handle: str) -> None:
    f.open()
    card = f.page.locator(".video-tile", has=f.page.locator(f"[data-video={video}]"))
    card.hover()
    card.get_by_role("button", name=button, exact=True).click()
    d = f.dialog("Запланувати це відео")
    d.locator("[name=when]").first.wait_for()
    for row in d.get_by_role("checkbox").all():
        row.set_checked(handle in (row.get_attribute("aria-label") or row.locator("xpath=ancestor::label").inner_text()))
    d.get_by_role("button", name="Запланувати").click()
    expect(d).to_have_count(0)


@ux.check
def a_video_goes_to_the_other_channel_too(f: ux.Farm) -> None:
    brand = f.one("SELECT brand_id FROM variants WHERE id='var_a1'")
    reply = f.page.request.post(f.url + "api/accounts", headers=ux.HEADERS, data={"brand_id": brand, "platform": "youtube", "handle": "@second",
                                "publish_mode": "manual_outbox", "max_posts_per_day": 3})
    assert reply.ok, reply.text()
    with ux.database(f.root) as db:
        db.execute("UPDATE platform_accounts SET account_status='ACTIVE',warmup_started_at=NULL")
    where = lambda video: f.one("SELECT group_concat(handle) FROM (SELECT a.handle FROM publications p JOIN platform_accounts a ON a.id=p.account_id WHERE p.variant_id=? ORDER BY 1)", video)
    plan(f, "var_a1", "Запланувати", "@second")
    assert where("var_a1") == "@second", where("var_a1")
    plan(f, "var_a1", "Запланувати в інший канал", "@a")
    assert where("var_a1") == "@a,@second", where("var_a1")
    f.open()
    expect(f.page.locator("[data-video=var_a1]").first).to_be_visible()
    expect(f.page.get_by_role("button", name="Запланувати в інший канал")).to_have_count(0)  # both are taken
    assert [f.posts(v) for v in ("var_a2", "var_b1", "var_b2")] == [0, 0, 0], "a neighbour is planned"


@ux.check
def the_end_of_a_work_beats_an_old_answer(f: ux.Farm) -> None:
    f.open()
    held = []
    f.page.route("**/api/variants", lambda route: held.append((route, route.fetch())) if not held else route.continue_())
    f.page.evaluate("void FW.refresh()")
    for _ in range(100):
        if held:
            break
        f.page.wait_for_timeout(50)
    with ux.database(f.root) as db:
        db.execute("UPDATE variants SET status='QUARANTINE' WHERE id='var_b1'")
    f.page.evaluate("void FW.backgroundRefresh()")  # what the page does when the core has finished
    f.page.wait_for_timeout(300)
    route, old = held[0]
    route.fulfill(response=old)
    card = f.page.locator(".video-tile", has=f.page.locator("[data-video=var_b1]"))
    expect(card.locator(".video-state")).to_contain_text("Відхилене")
    f.page.unroute("**/api/variants")


@ux.check
def a_cancelled_plan_does_not_lock_the_text(f: ux.Farm) -> None:
    with ux.database(f.root) as db:
        db.execute("UPDATE publications SET status='CANCELLED' WHERE variant_id='var_a1'")
    held = lambda: next(v for v in f.page.request.get(f.url + "api/variants").json() if v["id"] == "var_a1")["post_held"]
    assert held() is False
    with ux.database(f.root) as db:
        db.execute("UPDATE publications SET commit_point_reached=1 WHERE variant_id='var_a1'")
    assert held() is True
    reply = f.page.request.post(f.url + "api/variants/var_a1/reject", headers=ux.HEADERS, data={})
    assert not reply.ok and "могло вже вийти" in reply.text(), reply.text()
    for work in ("recheck", "remount"):
        reply = f.page.request.post(f.url + "api/studio/" + work, headers=ux.HEADERS, data={"variant_id": "var_a1", "revision": "x"})
        assert reply.status == 409 and "міг вийти" in reply.text(), reply.text()
    f.open()  # and no button offers what the core refuses
    card = f.page.locator(".video-tile", has=f.page.locator("[data-video=var_a1]"))
    card.hover()
    for name in ("У брак", "Видалити"):
        expect(card.get_by_role("button", name=name, exact=True)).to_have_count(0)
    f.page.evaluate("brand => FW.openNodeStudio({type: 'qc', brand, variant: 'var_a1'})", f.one("SELECT brand_id FROM variants WHERE id='var_a1'"))
    back = f.page.locator(".u3-qc-verdict-actions").get_by_role("button", name="На переробку")
    expect(back).to_be_disabled()
    expect(back).to_have_attribute("title", "Допис цього відео заплановано або він уже міг вийти")


@ux.check
def a_brand_is_chosen_before_the_page_is_ready(f: ux.Farm) -> None:
    """The menu lists the brands a moment before the hidden select has them."""
    f.open()
    f.page.evaluate("() => document.getElementById('brand-filter').replaceChildren()")
    f.page.locator("#side-brand button").click()
    f.page.locator("#brand-menu [role=menuitemradio]", has_text="Night Walks").click()
    expect(f.page.locator("#side-brand strong")).to_have_text("Night Walks")
    f.page.reload()
    expect(f.page.locator("#side-brand strong")).to_have_text("Night Walks")
    f.page.locator("#side-brand button").click()
    f.page.locator("#brand-menu [role=menuitemradio]", has_text="Уся ферма").click()
    expect(f.page.locator("#side-brand strong")).to_have_text("Уся ферма")


if __name__ == "__main__":
    sys.exit(ux.main(sys.argv[1:]))
