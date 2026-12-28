"""A new host from the cloud, only with buttons: key, reference, trials, choice, consent, set, library, revision and stop.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_cloud_art.py [folder for pictures] [part ...]

A simulator stands for fal.ai. The check of the layers is the real one, on this computer. Nothing is paid."""

import json
import time
from pathlib import Path

from cloud_service import KEY, RENDERER, Cloud, drawings
from playwright.sync_api import expect
from workbench_connections import blank, main
from workbench_dom import assert_hygiene
from workbench_farm import HEADERS, poster
from workbench_service import WRONG, Scene, farm, nowhere

LOOK = "a friendly violet robot with round ears and a screen face"
LIBRARY = "dialog.art-library:not(.art-order)"


def ready(root: Path) -> Cloud:
    blank(root)
    target = root / "adapters/renderer/ffmpeg_stable_ts"
    (target / ".venv").mkdir(parents=True)
    manifest = json.loads((RENDERER / "adapter.json").read_text(encoding="utf8"))
    manifest["entry_command"] = [str(RENDERER / ".venv/Scripts/python.exe"), str(RENDERER / "main.py")]
    (target / "adapter.json").write_text(json.dumps(manifest), encoding="utf8")
    return Cloud(drawings(root / "shots"))


class Room:
    """The window of the order."""

    def __init__(self, scene: Scene, root: Path):
        self.scene, self.page, self.root = scene, scene.page, root
        self.dialog = scene.page.locator("dialog.art-order")

    def open(self, url: str, brand: str) -> None:
        self.brand = brand
        self.page.goto(url)
        self.page.locator("#nav").wait_for()
        expect(self.page.locator(".skeleton")).to_have_count(0)
        self.page.evaluate("brand => { FW.openNodeStudio({ type: 'render', brand }); }", brand)
        self.page.locator(f'[data-art-library="{brand}"]').click()
        self.press("Намалювати новий набір", self.page.locator(LIBRARY))
        expect(self.dialog.locator(".art-steps")).to_be_visible()

    def press(self, name: str, where=None) -> None:
        (where or self.dialog).get_by_role("button", name=name).first.click()

    def step(self, name: str, seconds: float = 40) -> None:
        expect(self.dialog.locator(".art-steps [aria-current=step]")).to_contain_text(name, timeout=seconds * 1000)

    def says(self, text: str) -> None:
        expect(self.dialog.get_by_role("status")).to_contain_text(text)

    def choose(self, field: str, text: str) -> None:
        self.dialog.locator(".field", has=self.page.get_by_text(field, exact=True)).locator(".ui-select-btn").click()
        self.page.locator(".ui-select-opt:visible", has_text=text).first.click()

    def look(self, name: str) -> None:
        """The window in both themes and on a phone, without a scroll to the side."""
        for theme, size in (("light", (1440, 900)), ("dark", (768, 1024)), ("light", (390, 844))):
            self.page.evaluate("t => { document.documentElement.dataset.theme = t; }", theme)
            self.page.set_viewport_size({"width": size[0], "height": size[1]})
            assert self.dialog.evaluate("e => [e, ...e.querySelectorAll('.drawer-body, .art-choice, .art-card')].every(x => x.scrollWidth <= x.clientWidth + 1)"), (name, size)
            if self.scene.out:
                self.page.wait_for_timeout(250)
                self.page.screenshot(path=self.scene.out / f"{name}-{size[0]}.png")
        self.page.set_viewport_size({"width": 1440, "height": 900})
        assert_hygiene(self.page, self.root, name)

    def order(self) -> dict:
        items = self.page.evaluate("b => fetch('/api/studio/art/orders?brand=' + b).then(r => r.json())", self.brand)["items"]
        return self.page.evaluate("id => fetch('/api/studio/art/orders/' + id).then(r => r.json())", items[0]["id"])


def brand_of(page, url: str) -> str:
    return poster(page.request, url)("brands", name="Ліхтар", slug="lamp", market_country="UA", niche="Пояснення", language="uk-UA")


def approve(library) -> None:
    library.get_by_placeholder("Наприклад, договір").fill("Умови fal.ai, запис 07")
    library.get_by_text("Усі платформи", exact=True).click()
    library.get_by_role("button", name="Схвалити для бренду").click()
    expect(library.locator(".badge", has_text="Схвалено")).to_be_visible()


def wear(page, name: str) -> str:
    """The choice of the owner in the studio, saved like any other setting."""
    library, studio = page.locator(LIBRARY), page.locator("dialog.node-studio")
    library.get_by_role("button", name=name).click()
    expect(library).to_have_count(0)
    with page.expect_response(lambda r: r.url.endswith("/api/studio/host") and r.request.method == "PUT") as saved:
        studio.get_by_role("button", name="Зберегти", exact=True).click()
    assert saved.value.ok, saved.value.text()
    return json.loads(saved.value.request.post_data)["settings"]["mascot"]


def part_order(root: Path, scene: Scene, _, texts: list) -> None:
    cloud = ready(root)
    page, room = scene.page, Room(scene, root)
    with farm(root, FAL_API_URL=cloud.address) as (url, lines):
        brand = brand_of(page, url)
        # 1. Without a key the window says what is missing and leads to the form.
        room.open(url, brand)
        expect(room.dialog).to_contain_text("потрібен ключ fal.ai")
        room.look("art-no-key")
        room.dialog.locator("[name=name]").fill("Іскра")
        room.press("Підключити fal.ai")
        form = page.locator("dialog.connection[open]")
        for key, answer in ((WRONG, "ключ"), (KEY, "")):
            form.locator("[name=FAL_API_KEY]").fill(key)
            form.locator("button[type=submit]").click()
            if answer:
                expect(form).to_contain_text(answer)
        expect(form).to_contain_text("fal.ai приймає ключ")
        page.keyboard.press("Escape")
        expect(form).to_have_count(0)
        expect(room.dialog).not_to_contain_text("потрібен ключ fal.ai")
        expect(room.dialog.locator("[name=name]")).to_have_value("Іскра")
        assert not cloud.taken, "a check of the key has cost money"

        # 2. The reference and the trials. The consent about the rights stands before the first byte.
        room.dialog.locator("[name=look]").fill(LOOK)
        room.dialog.locator("input[type=file]").set_input_files(root / "config/mascots/bolt/preview.png")
        expect(room.dialog.locator(".art-ref img")).to_be_visible()
        room.choose("Скільки варіантів", "3")
        room.press("Порахувати вартість")
        expect(room.dialog.locator(".art-consent").first).to_contain_text("до 3")
        room.look("art-consent")
        room.press("Намалювати · до")
        room.says("Підтвердьте права")
        assert not cloud.taken and not cloud.files, "sent before the consent"
        room.dialog.locator("[name=rights]").check()
        room.press("Намалювати · до")
        room.step("Вибір")
        expect(room.dialog.locator("button.art-card img")).to_have_count(3)
        assert cloud.parts() == ["trial"] * 3
        room.look("art-trials")
        room.dialog.locator("button.art-card").nth(1).click()

        # 3. The set. One answer is lost, one drawing is bad, and the program is closed in the middle.
        room.step("Оцінка й згода")
        expect(room.dialog.locator(".art-card[aria-pressed=true]")).to_have_count(1)
        room.dialog.locator("[name=outfit]").first.fill("червоний шарф")
        room.press("Порахувати вартість")
        expect(room.dialog.locator(".art-consent").first).to_contain_text("запасних для браку")
        room.look("art-set")
        cloud.lose, cloud.hold, cloud.spoil = 1, True, {"eyes_happy"}
        room.press("Намалювати · до")
        room.step("Партія")
        limit = room.order()["max_calls"]
        deadline = time.monotonic() + 20
        while cloud.active() < 2 and time.monotonic() < deadline:
            time.sleep(0.1)
        room.look("art-batch")
    texts.append("".join(lines))
    before = cloud.parts()[3:]
    cloud.hold = False
    with farm(root, FAL_API_URL=cloud.address) as (url, lines):
        room.open(url, brand)
        room.step("Бібліотека", 90)
        done = cloud.parts()[3:]
        assert len(before) >= 2 and done[: len(before)] == before, (before, done)
        twice = sorted(p for p in set(done) if done.count(p) > 1)
        assert twice == ["eyes_happy"] and done.count("eyes_happy") == 2, done  # the bad one only, the lost answer was found by its number
        assert len(cloud.taken) <= limit and room.order()["used_calls"] == len(cloud.taken), (limit, len(cloud.taken))
        good = room.dialog.locator(".art-card", has_text="Підходить")
        expect(good).to_have_count(len(set(done)))
        room.look("art-review")
        texts.append(json.dumps(room.order()))
    texts.append("".join(lines))
    assert not cloud.strange, cloud.strange
    nowhere(root, texts, WRONG, KEY)


def reviewed(page, url: str, brand: str) -> None:
    """A small set up to the review, with the same requests the window sends."""
    def ask(path: str, method: str = "POST", **data) -> dict:
        reply = page.request.fetch(url + "api/studio/art/orders" + path, method=method, headers=HEADERS, data=data or None)
        assert reply.ok, reply.text()
        return reply.json()

    def draw(**wish) -> dict:
        quote = ask(f"/{key}/quote", **wish)
        ask(f"/{key}/agree", **wish, calls=quote["calls"], micro=quote["most_micro"])
        deadline = time.monotonic() + 60
        while (order := ask("/" + key, "GET"))["state"] not in ("PICK", "REVIEW"):
            assert time.monotonic() < deadline, order
            time.sleep(0.2)
        return order

    key = ask("", brand_id=brand, name="Іскра", look=LOOK)["id"]
    ask(f"/{key}/pick", call=draw(stage="trial", count=1)["calls"][0]["id"])
    draw(stage="batch", parts=["eyes_closed", "mouth_D", "mouth_E", "body_wave"], outfits=[])


def part_library(root: Path, scene: Scene, _, texts: list) -> None:
    """One more drawing of a gesture, one left out, the line of the neck, the library, the next revision and the way back."""
    cloud = ready(root)
    page, room = scene.page, Room(scene, root)
    with farm(root, FAL_API_URL=cloud.address, FAL_API_KEY=KEY) as (url, lines):
        brand = brand_of(page, url)
        reviewed(page, url, brand)
        room.open(url, brand)
        room.dialog.locator("[data-part=body_wave] input").check()
        room.press("Порахувати вартість", room.dialog.locator(".art-consent").first)
        room.press("Намалювати · до")
        room.step("Партія")
        room.step("Бібліотека", 60)
        expect(room.dialog.locator("[data-part=body_wave]")).to_contain_text("Підходить")
        assert cloud.parts().count("body_wave") == 2 and len(cloud.taken) == 6
        room.press("Не брати", room.dialog.locator("[data-part=mouth_E]"))
        expect(room.dialog.locator("[data-part=mouth_E]")).to_contain_text("Не беремо", timeout=60000)
        room.dialog.get_by_text("Лінія між головою й тілом").click()
        room.look("art-neck")
        slider, found = room.dialog.locator("[name=neck]"), room.order()["neck_y"]
        assert int(slider.input_value()) == found > 300
        slider.fill("150")  # above the face
        room.press("Скласти з цією лінією")
        expect(room.dialog).to_contain_text("Голова замала", timeout=20000)
        room.dialog.get_by_text("Лінія між головою й тілом").click()
        slider.fill(str(found - 12))
        room.press("Скласти з цією лінією")
        room.step("Партія")
        room.step("Бібліотека", 30)
        order = room.order()
        assert order["neck"] == order["neck_y"] == found - 12 and not order["note"] and order["used_calls"] == 6, order
        room.press("Додати в бібліотеку")
        library = page.locator(LIBRARY)
        expect(library).to_contain_text("Іскра")
        expect(library).to_contain_text("На перевірці")
        expect(library.get_by_role("button", name="Обрати для нових відео")).to_have_count(0)
        approve(library)
        if scene.out:
            page.screenshot(path=scene.out / "art-library.png")
        first = wear(page, "Обрати для нових відео")

        # The next revision with the mouth back, and the way back to the first one.
        paid = len(cloud.taken)
        room.open(url, brand)
        page.locator("dialog.art-order .ui-select-btn").first.click()
        page.locator(".ui-select-opt:visible", has_text="Іскра").click()
        room.step("Бібліотека")
        room.press("Повернути", room.dialog.locator("[data-part=mouth_E]"))
        expect(room.dialog.locator("[data-part=mouth_E]")).to_contain_text("Підходить", timeout=20000)
        room.press("Додати нову версію")
        expect(library).to_contain_text("версія 2")
        approve(library)
        assert wear(page, "Обрати для нових відео") != first
        page.locator(f'[data-art-library="{brand}"]').click()
        library.locator(".ui-select-btn").first.click()
        page.locator(".ui-select-opt:visible", has_text="версія 1").click()
        assert wear(page, "Повернути цю версію") == first and len(cloud.taken) == paid
        texts.append(json.dumps(room.order()))
    texts.append("".join(lines))
    assert not cloud.strange, cloud.strange
    nowhere(root, texts, KEY)


def part_stop(root: Path, scene: Scene, _, texts: list) -> None:
    """Stop, a key taken away in the middle and an empty farm of drafts after a deletion."""
    cloud = ready(root)
    page, room = scene.page, Room(scene, root)
    cloud.hold = True
    with farm(root, FAL_API_URL=cloud.address, FAL_API_KEY=KEY) as (url, lines):
        brand = brand_of(page, url)
        room.open(url, brand)
        room.dialog.locator("[name=name]").fill("Іскра")
        room.dialog.locator("[name=look]").fill(LOOK)
        room.press("Далі")
        room.choose("Скільки варіантів", "4")
        room.press("Порахувати вартість")
        expect(room.dialog.locator(".art-consent").first).to_contain_text("Не більше")
        cloud.price = 0.05  # the price grows while the owner reads
        room.press("Намалювати · до")
        room.says("Оцінка змінилася")
        assert not cloud.taken
        room.press("Змінити")
        room.press("Порахувати вартість")
        room.press("Намалювати · до")
        room.step("Пробні варіанти")
        room.press("Зупинити")
        page.locator("dialog[open]").last.get_by_role("button", name="Скасувати").click()
        assert room.order()["state"] == "TRIAL"
        deadline = time.monotonic() + 15
        while not cloud.active() and time.monotonic() < deadline:
            time.sleep(0.1)
        room.press("Зупинити")
        page.locator("dialog[open]").last.get_by_role("button", name="Зупинити", exact=True).click()
        expect(room.dialog).to_contain_text("активних запитів немає", timeout=40000)
        order = room.order()
        assert order["state"] == "STOPPED" and order["closed_at"] and cloud.active() == 0 and cloud.cancels == len(cloud.taken) <= 2, order
        assert order["used_calls"] == len(cloud.taken)  # a stopped request still counts
        room.look("art-stopped")
        room.dialog.get_by_text("Витрати й межі").click()
        expect(room.dialog).to_contain_text("Хмара вільна з")
        texts.append(json.dumps(order))
    texts.append("".join(lines))
    nowhere(root, texts, KEY)


PARTS = {"order": part_order, "library": part_library, "stop": part_stop}

if __name__ == "__main__":
    main(PARTS, __file__)
