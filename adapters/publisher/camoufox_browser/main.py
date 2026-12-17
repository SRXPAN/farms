"""Publisher JSON stdin / JSONL stdout. Never serialize browser exceptions or credentials."""

from __future__ import annotations

import contextlib
import json
import os
import sys
from datetime import UTC, datetime
from pathlib import Path
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

import browser
import tiktok
import youtube
from studio.selectors import TT, YT


class Payload(BaseModel):
    model_config = ConfigDict(extra="forbid")
    expected_handle: str = Field(min_length=1, max_length=128)
    action: Literal["login", "publish"]
    platform: Literal["youtube", "tiktok"]
    profile: str
    proxy: str = Field(default="", repr=False)
    screenshot: str
    video: str = ""
    title: str = ""
    description: str = ""
    visibility: Literal["private", "unlisted", "draft", "public"] = "private"


class Request(BaseModel):
    job_id: str = Field(pattern=r"^[a-z0-9_-]{1,64}$")
    stage: Literal["publisher"]
    schema_version: Literal["1.1"]
    workdir: Path
    dry_run: bool = False
    payload: Payload | None = None


def screenshot(page, path: Path):
    part = path.with_suffix(".png.part")
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        page.screenshot(
            path=str(part),
            type="png",
            timeout=6000,
            mask=[page.locator('input, textarea, [autocomplete="one-time-code"]')],
        )
        os.replace(part, path)
        return str(path)
    except Exception:  # noqa: BLE001 - never expose browser credentials
        return ""


def execute(req: Request, emit):
    if req.dry_run:
        return {"status": "OK", "version": browser.installed()}
    p = req.payload
    if not p:
        raise browser.ActionRequired
    if p.action == "publish":
        if (p.platform == "youtube" and p.visibility == "draft") or (
            p.platform == "tiktok" and p.visibility == "unlisted"
        ):
            raise browser.ActionRequired
        if not Path(p.video).is_file() or Path(p.video).suffix.lower() != ".mp4":
            raise browser.ActionRequired

    def event(label, pct):
        emit(
            {
                "type": "event",
                "job_id": req.job_id,
                "stage": "publisher",
                "status": "RUNNING",
                "progress_pct": pct,
                "step_label": label,
                "timestamp": datetime.now(UTC).isoformat(),
            }
        )

    event("Camoufox", 5)
    try:
        if p.proxy:
            browser.preflight_proxy(p.proxy)
    except browser.ActionRequired as exc:
        return {"status": "ACTION_REQUIRED", "error_code": exc.code, "screenshot": ""}
    with browser.launch(p.profile, p.proxy) as ctx:
        page = ctx.new_page()
        try:
            ui = browser.Studio(page, p.platform, event, req.workdir)
            ui.open((YT if p.platform == "youtube" else TT)["session"], p.action == "login")
            if p.action == "login":
                ui.verify_account(p.expected_handle)
                return {"status": "ACTIVE"}
            return (youtube if p.platform == "youtube" else tiktok).upload(ui, p)
        except Exception as exc:  # noqa: BLE001 - never expose browser credentials
            code = browser.failure(exc)
            shot = "" if p.action == "login" or code in {"AUTH_EXPIRED", "CAPTCHA", "ACCOUNT_MISMATCH"} else screenshot(page, Path(p.screenshot))
            return {"status": "ACTION_REQUIRED", "error_code": code, "screenshot": shot}


def main():
    stream = sys.stdout
    stream.reconfigure(encoding="utf-8")
    sys.stdin.reconfigure(encoding="utf-8")

    def emit(obj):
        print(json.dumps(obj, ensure_ascii=False), file=stream, flush=True)

    try:
        with contextlib.redirect_stdout(sys.stderr):
            data = execute(Request.model_validate_json(sys.stdin.read()), emit)
    except Exception as exc:  # noqa: BLE001 - never expose browser credentials
        data = {"status": "ACTION_REQUIRED", "error_code": browser.failure(exc)}
    ok = data["status"] != "ACTION_REQUIRED"
    result = {"type": "result", "ok": ok, "data": data}
    if not ok:
        result.update(error_code="NEEDS_HUMAN", error_reason="ACTION_REQUIRED")
    emit(result)
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
