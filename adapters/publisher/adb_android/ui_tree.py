"""Android UIAutomator XML parser, selector matcher, and Circuit Breaker detector."""

from __future__ import annotations

import re
import xml.etree.ElementTree as ET
from dataclasses import dataclass

_BOUNDS_RE = re.compile(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]")

_CAPTCHA_RE = re.compile(
    r"(?i)(captcha|verify you are human|security check|drag the slider|complete the puzzle|"
    r"перевірте,\s*що\s*ви\s*людина|підтвердіть,\s*що\s*ви\s*не\s*робот)"
)
_LOGIN_RE = re.compile(
    r"(?i)^(log in|sign in|create account|use phone or email|choose an account|forgot password|"
    r"увійти|створити акаунт|войти)$"
)
_BANNED_RE = re.compile(
    r"(?i)(account suspended|permanently banned|account has been banned|your account was disabled|"
    r"акаунт заблоковано|дію акаунта призупинено)"
)
_CRASH_RE = re.compile(r"(?i)(keeps stopping|isn't responding|has stopped|не відповідає)")


@dataclass(frozen=True)
class UiNode:
    resource_id: str
    content_desc: str
    text: str
    cls: str
    package: str
    clickable: bool
    enabled: bool
    center_x: int
    center_y: int


def parse_bounds(bounds: str) -> tuple[int, int] | None:
    m = _BOUNDS_RE.search(bounds or "")
    if not m:
        return None
    x1, y1, x2, y2 = (int(m.group(i)) for i in range(1, 5))
    return ((x1 + x2) // 2, (y1 + y2) // 2)


def parse_ui_tree(xml_text: str) -> list[UiNode]:
    stripped = (xml_text or "").strip()
    if not stripped:
        return []
    upper = stripped.upper()
    if "<!DOCTYPE" in upper or "<!ENTITY" in upper:
        raise ValueError("заборонені DTD/ENTITY декларації в UIAutomator XML")
    root = ET.fromstring(stripped)
    nodes: list[UiNode] = []
    for elem in root.iter("node"):
        coords = parse_bounds(elem.attrib.get("bounds", ""))
        if coords is None:
            continue
        nodes.append(
            UiNode(
                resource_id=elem.attrib.get("resource-id", ""),
                content_desc=elem.attrib.get("content-desc", ""),
                text=elem.attrib.get("text", ""),
                cls=elem.attrib.get("class", ""),
                package=elem.attrib.get("package", ""),
                clickable=elem.attrib.get("clickable", "false") == "true",
                enabled=elem.attrib.get("enabled", "true") == "true",
                center_x=coords[0],
                center_y=coords[1],
            )
        )
    return nodes


def detect_blocker(nodes: list[UiNode]) -> str | None:
    """Detect captcha, logged-out prompts, bans, or Android crash dialogs."""
    for node in nodes:
        for val in (node.text, node.content_desc, node.resource_id):
            if not val:
                continue
            s = val.strip()
            if _CAPTCHA_RE.search(s):
                return f"Виявлено капчу або перевірку безпеки ({s[:60]})"
            if _BANNED_RE.search(s):
                return f"Виявлено обмеження акаунта ({s[:60]})"
            if _CRASH_RE.search(s):
                return f"Збій мобільного додатку ({s[:60]})"
            if _LOGIN_RE.match(s) or "captcha" in node.resource_id.lower() or "login_btn" in node.resource_id.lower():
                return f"Акаунт не авторизовано у додатку ({s[:60]})"
    return None


def _matches_criterion(node: UiNode, crit: dict) -> bool:
    if not node.enabled:
        return False
    if "resource_id" in crit and node.resource_id != crit["resource_id"]:
        return False
    if "resource_id_regex" in crit and not re.search(crit["resource_id_regex"], node.resource_id):
        return False
    if "content_desc" in crit and node.content_desc != crit["content_desc"]:
        return False
    if "content_desc_regex" in crit and not re.search(crit["content_desc_regex"], node.content_desc):
        return False
    if "text" in crit and node.text != crit["text"]:
        return False
    if "text_regex" in crit and not re.search(crit["text_regex"], node.text):
        return False
    return bool(
        set(crit.keys())
        & {"resource_id", "resource_id_regex", "content_desc", "content_desc_regex", "text", "text_regex"}
    )


def find_target(
    nodes: list[UiNode],
    selector: dict,
    screen_size: tuple[int, int],
    *,
    allow_fallback: bool = True,
) -> tuple[int, int, str] | None:
    """Locate a node using `any_of` criteria with optional relative `%` screen fallback."""
    criteria = selector.get("any_of") or []
    for crit in criteria:
        for node in nodes:
            if _matches_criterion(node, crit):
                label = node.text or node.content_desc or node.resource_id or "node"
                return (node.center_x, node.center_y, label)
    if allow_fallback and (fb := selector.get("fallback_pct")):
        w, h = screen_size
        x = max(1, min(w - 1, int(w * float(fb["x_pct"]) / 100.0)))
        y = max(1, min(h - 1, int(h * float(fb["y_pct"]) / 100.0)))
        return (x, y, f"fallback_pct({fb['x_pct']}%,{fb['y_pct']}%)")
    return None
