"""TikTok Studio upload. Never substitute Post for an unavailable draft action."""

import re

from browser import ActionRequired
from studio.selectors import TT, TT_OPTION, UPLOAD


def upload(ui, p):
    ui.verify_account(p.expected_handle)
    ui.file(UPLOAD, p.video)
    ui.type_text(TT["caption"], p.description[:2200])
    ui.find(TT["uploaded"], 900)
    ui.wait(lambda: not ui.visible(TT["busy"]), 300)
    if p.visibility == "draft":
        ui.submit(TT["draft"], lambda: ui.check())
        ui.find(TT["draft_saved"], 120)
        return {"status": "DRAFT_UPLOADED"}

    label = {"private": "Only you", "public": "Everyone"}[p.visibility]
    ui.click(TT["privacy"])
    ui.click(TT_OPTION.format(label=label))

    def verify():
        if ui.find(TT["privacy"]).inner_text().strip() != label:
            raise ActionRequired

    ui.submit(TT["post"], verify)
    ui.find(TT["success"], 180)
    url = ui.find(TT["link"]).get_attribute("href") or ""
    if not re.fullmatch(r"https://www\.tiktok\.com/@[\w.]+/video/\d+(?:\?.*)?", url):
        raise ActionRequired
    if url.split("/")[3].casefold() != ("@" + p.expected_handle.removeprefix("@")).casefold():
        raise ActionRequired("ACCOUNT_MISMATCH")
    return {"status": "PUBLISHED", "published_url": url.split("?")[0]}
