"""YouTube Studio video upload. Require selected privacy and a final confirmation."""

import re

from browser import ActionRequired
from studio.selectors import UPLOAD, YT, YT_RADIO


def upload(ui, p):
    ui.verify_account(p.expected_handle)
    ui.click(YT["create"])
    ui.click(YT["upload"])
    ui.file(UPLOAD, p.video)
    ui.type_text(YT["title"], p.title[:100])
    ui.type_text(YT["description"], p.description[:5000])
    ui.click(YT["audience"])
    if ui.find(YT["audience"]).get_attribute("aria-checked") != "true":
        raise ActionRequired
    ui.click(YT["next"])
    ui.click(YT["next"])
    ui.find(YT["checks"], 900)
    ui.click(YT["next"])
    name = {"private": "PRIVATE", "unlisted": "UNLISTED", "public": "PUBLIC"}[p.visibility]
    radio = YT_RADIO.format(name=name)
    ui.click(radio)

    def verify():
        if ui.find(radio).get_attribute("aria-checked") != "true":
            raise ActionRequired

    link = ui.find(YT["link"]).get_attribute("href") or ""
    match = re.match(r"https://(?:youtu\.be/|(?:www\.)?youtube\.com/(?:watch\?v=|shorts/))([\w-]{11})(?:[?&#]|$)", link)
    if not match:
        raise ActionRequired
    ui.submit(YT["done"], verify)
    ui.find(YT["success"], 120)
    return {"status": "PUBLISHED", "published_url": "https://www.youtube.com/shorts/" + match[1]}
