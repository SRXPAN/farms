"""What the phone shows right now: element search, confirmations and the Circuit Breaker."""

from __future__ import annotations

import re
import unicodedata
from collections.abc import Callable
from dataclasses import dataclass, field
from datetime import UTC, datetime
from pathlib import Path

from adb_client import AdbClient, AdbError
from ui_tree import UiNode, detect_blocker, find_target, parse_ui_tree

_HANDLE_RE = re.compile(r"(?<![\w.])@([A-Za-z0-9._-]{2,64})")
_SECRET_RE = re.compile(r'password="true"|one.time.code|verification.code|two.factor|access_token|api_key', re.IGNORECASE)


class ActionRequiredError(RuntimeError):
    """The operator has to look at the phone: unexpected screen, captcha, login or an unclear result."""

    def __init__(self, reason: str, screenshot: str = "", xml_path: str = "") -> None:
        super().__init__(reason)
        self.reason = reason
        self.screenshot = screenshot
        self.xml_path = xml_path


def artifact_paths(logs_dir: Path, serial: str) -> tuple[Path, Path]:
    safe = re.sub(r"[^A-Za-z0-9_-]", "_", serial)[:48] or "device"
    ts = datetime.now(UTC).strftime("%Y%m%d_%H%M%S_%f")
    return logs_dir / f"{safe}_{ts}.png", logs_dir / f"{safe}_{ts}.xml"


def is_sensitive(xml_text: str) -> bool:
    """Login, captcha and code screens are never written to disk."""
    return bool(not xml_text or detect_blocker(parse_ui_tree(xml_text)) or _SECRET_RE.search(xml_text))


def flat(text: str) -> str:
    return " ".join(unicodedata.normalize("NFC", text).split()).casefold()


@dataclass
class Screen:
    adb: AdbClient
    serial: str
    logs_dir: Path
    size: tuple[int, int]
    sleep: Callable[[float], None]
    handle: str = ""
    own_text: str = ""
    profile_seen: bool = False
    _xml: str = field(default="", repr=False)

    def stop(self, reason: str) -> ActionRequiredError:
        """Build the error with a screenshot, unless the screen may show something private."""
        png_path, xml_path = artifact_paths(self.logs_dir, self.serial)
        try:
            xml_text = self._xml or self.adb.dump_ui_xml(self.serial)
            if is_sensitive(xml_text):
                return ActionRequiredError(reason)
            xml_path.parent.mkdir(parents=True, exist_ok=True)
            xml_path.write_text(xml_text, encoding="utf-8")
            self.adb.capture_screenshot(self.serial, png_path)
        except (AdbError, OSError, ValueError):
            return ActionRequiredError(reason)
        return ActionRequiredError(reason, screenshot=str(png_path), xml_path=str(xml_path))

    def read(self, step: str) -> list[UiNode]:
        self._xml = ""
        try:
            self._xml = self.adb.dump_ui_xml(self.serial)
            nodes = parse_ui_tree(self._xml)
        except (AdbError, ValueError) as exc:
            raise self.stop(f"Помилка UI XML на кроці {step}: {exc}") from exc
        if blocker := detect_blocker(nodes):
            raise self.stop(blocker)
        self._check_profile(nodes)
        return nodes

    def _check_profile(self, nodes: list[UiNode]) -> None:
        want = self.handle.strip().lstrip("@").lower()
        if not want:
            return
        # Mentions typed by the farm itself say nothing about the signed-in account.
        own = {h.lower() for h in _HANDLE_RE.findall(self.own_text)} - {want}
        seen = [h.lower() for n in nodes for text in (n.text, n.content_desc) for h in _HANDLE_RE.findall(text or "")]
        seen = [h for h in seen if h not in own]
        if want in seen:
            self.profile_seen = True
        elif seen:
            raise self.stop(f"активний профіль на пристрої ({seen[0]}) не збігається з @{want}")

    def find(self, selector: dict, step: str, timeout_sec: int, *, critical: bool = False, optional: bool = False) -> tuple[int, int, str] | None:
        attempts = max(1, min(6, (timeout_sec + 1) // 2))
        for idx in range(attempts):
            if found := find_target(self.read(step), selector, self.size, critical=critical):
                return found
            if idx < attempts - 1:
                self.sleep(1.2)
        if optional:
            return None
        raise self.stop(f"Не знайдено елемент UI: {step}")

    def confirm_text(self, expected: str, step: str) -> None:
        """The field must really contain the text: keyboards and clipboards fail silently."""
        want = flat(expected)[:60]
        for idx in range(3):
            if any(want in flat(node.text) for node in self.read(step)):
                return
            if idx < 2:
                self.sleep(0.8)
        raise self.stop(f"Текст не з'явився на екрані: {step}")

    def confirm_visibility(self, selectors: dict, visibility: str, step: str) -> None:
        """Continue only when the form shows the chosen audience and no other one."""
        mine = selectors.get(visibility)
        if not mine:
            raise ActionRequiredError("профіль не описує перевірку видимості")
        others = [sel for name, sel in selectors.items() if name != visibility and sel]
        for idx in range(3):
            nodes = self.read(step)
            chosen = find_target(nodes, mine, self.size)
            if chosen and not any(find_target(nodes, sel, self.size) for sel in others):
                return
            if idx < 2:
                self.sleep(0.8)
        raise self.stop("Аудиторію поста не підтверджено на екрані")
