"""Non-root device setup using only an explicit list of operator-supplied APKs."""

from __future__ import annotations

import re
from collections.abc import Callable
from pathlib import Path
from typing import TYPE_CHECKING

from adb_client import _ADB_KEYBOARD, AdbClient, AdbError, DeviceRestriction
from apk_info import apk_info
from warmup import readiness

if TYPE_CHECKING:
    from main import Payload

PACKAGES = {
    "ADBKeyboard": "com.android.adbkeyboard",
    "TikTok": "com.zhiliaoapp.musically",
    "YouTube": "com.google.android.youtube",
    "Instagram": "com.instagram.android",
}


def installed_version(client: AdbClient, serial: str, package: str) -> int | None:
    data = client.exec_text(["shell", "dumpsys", "package", package], serial, timeout=10)
    match = re.search(r"(?m)^\s*versionCode=(\d+)\b", data)
    return int(match[1]) if match else None


def install(client: AdbClient, serial: str, package: str, apk: Path) -> tuple[str, str]:
    current = installed_version(client, serial, package)
    if not apk.is_file():
        return ("ok", "present") if current is not None else ("warn", "missing")
    if apk.is_symlink() or apk.parent.is_symlink():
        return "fail", "invalid"
    actual, code = apk_info(apk)
    if actual != package:
        return "fail", "invalid"
    if current is not None and current >= code:
        return "ok", "same" if current == code else "newer"
    output = client.exec_text(["install", "-r", "-g", str(apk)], serial, timeout=100)
    if "Success" not in output.split() or installed_version(client, serial, package) != code:
        return "fail", "install"
    return "ok", "installed"


def setting(client: AdbClient, serial: str, namespace: str, key: str, value: str) -> str:
    args = ["shell", "settings"]
    get = [*args, "get", namespace, key]
    if client.exec_text(get, serial).strip() != value:
        client.exec_text([*args, "put", namespace, key, value], serial)
        if client.exec_text(get, serial).strip() != value:
            return "skipped_oem"
    return "ok"


def keyboard(client: AdbClient, serial: str) -> str:
    # Enable the IME without changing the operator's default keyboard for manual login.
    if _ADB_KEYBOARD not in client.exec_text(["shell", "ime", "list", "-a", "-s"], serial).split():
        return "warn"
    client.exec_text(["shell", "ime", "enable", _ADB_KEYBOARD], serial)
    enabled = client.exec_text(["shell", "ime", "list", "-s"], serial).split()
    return "ok" if _ADB_KEYBOARD in enabled else "skipped_oem"


def provision(client: AdbClient, p: Payload, directory: Path, emit: Callable[[str, float], None]) -> dict:
    result = readiness(client, p, apply_proxy=True)
    if result["status"] != "OK":
        return result
    checks = result["checks"]
    for i, (name, package) in enumerate(PACKAGES.items()):
        emit(f"Перевірка {name}", 15 + i * 18)
        try:
            status, detail = install(client, p.serial, package, directory / f"{name}.apk")
        except DeviceRestriction:
            status, detail = "skipped_oem", ""
        except ValueError:
            status, detail = "fail", "invalid"
        except (AdbError, OSError):
            status, detail = "fail", "install"
        checks.append({"key": name, "status": status, "detail": detail})

    emit("Налаштування екрана і клавіатури", 90)
    for name, run in (
        ("brightness", lambda: setting(client, p.serial, "system", "screen_brightness", "64")),
        ("stay_on", lambda: setting(client, p.serial, "global", "stay_on_while_plugged_in", "3")),
        ("keyboard", lambda: keyboard(client, p.serial)),
    ):
        try:
            status = run()
        except DeviceRestriction:
            status = "skipped_oem"
        except AdbError:
            status = "fail"
        checks.append({"key": name, "status": status})
    for name, args in (
        ("timezone", ["getprop", "persist.sys.timezone"]),
        ("location", ["settings", "get", "secure", "location_mode"]),
    ):
        try:
            actual = client.exec_text(["shell", *args], p.serial, timeout=8).strip()
            if not actual or actual == "null" or "SecurityException" in actual:
                status, detail = "skipped_oem", "manual"
            elif name == "timezone":
                status, detail = ("ok", "") if actual == p.timezone else ("warn", "manual")
            elif actual in ("0", "1", "2", "3"):
                status, detail = "ok", "off" if actual == "0" else "on"
            else:
                status, detail = "warn", "manual"
        except DeviceRestriction:
            status, detail = "skipped_oem", "manual"
        except AdbError:
            status, detail = "fail", ""
        checks.append({"key": name, "status": status, "detail": detail})
    if any(check["status"] == "fail" for check in checks):
        result["status"] = "FAILED"
    return result
