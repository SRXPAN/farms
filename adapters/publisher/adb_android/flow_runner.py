"""Step-by-step Android publishing flow runner with hardware safety & Circuit Breaker."""

from __future__ import annotations

import json
import random
import re
import time
from collections.abc import Callable
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

from adb_client import AdbClient, AdbError, validate_package, validate_serial
from ui_tree import detect_blocker, find_target, parse_ui_tree

_SAFE_PROFILE_RE = re.compile(r"^[a-z0-9_-]{1,64}(\.json)?$")


class HardwarePauseError(RuntimeError):
    """Raised when device battery or temperature exceeds safe limits."""

    def __init__(self, reason: str, battery_pct: int | None, temperature_c: float | None) -> None:
        super().__init__(reason)
        self.reason = reason
        self.battery_pct = battery_pct
        self.temperature_c = temperature_c


class ActionRequiredError(RuntimeError):
    """Raised when Circuit Breaker trips (unexpected screen, captcha, login, timeout)."""

    def __init__(self, reason: str, screenshot: str = "", xml_path: str = "") -> None:
        super().__init__(reason)
        self.reason = reason
        self.screenshot = screenshot
        self.xml_path = xml_path


def load_profile(profiles_dir: Path, platform: str, profile_override: str = "") -> dict[str, Any]:
    override = profile_override.strip()
    if override:
        if not _SAFE_PROFILE_RE.match(override):
            raise ActionRequiredError(f"некоректна назва профілю {override!r}")
        filename = override if override.endswith(".json") else f"{override}.json"
    else:
        filename = f"{platform}_default.json"
    path = profiles_dir / filename
    if not path.is_file():
        raise ActionRequiredError(f"профіль кроків не знайдено: {path.name}")
    return json.loads(path.read_text(encoding="utf-8"))


def _human_delay(step: dict, sleep_fn: Callable[[float], None]) -> None:
    bounds = step.get("delay_ms")
    if not bounds or len(bounds) != 2:
        return
    lo, hi = int(bounds[0]), int(bounds[1])
    if hi < lo:
        lo, hi = hi, lo
    ms = random.randint(max(0, lo), max(0, hi))
    if ms > 0:
        sleep_fn(ms / 1000.0)


def _artifact_paths(logs_dir: Path, serial: str) -> tuple[Path, Path]:
    safe = re.sub(r"[^A-Za-z0-9_-]", "_", serial)[:48] or "device"
    ts = datetime.now(UTC).strftime("%Y%m%d_%H%M%S_%f")
    return logs_dir / f"{safe}_{ts}.png", logs_dir / f"{safe}_{ts}.xml"


def _trip_breaker(
    adb: AdbClient,
    serial: str,
    logs_dir: Path,
    reason: str,
    xml_text: str = "",
) -> ActionRequiredError:
    png_path, xml_path = _artifact_paths(logs_dir, serial)
    saved_png = ""
    saved_xml = ""
    try:
        adb.capture_screenshot(serial, png_path)
        saved_png = str(png_path)
    except AdbError:
        pass
    try:
        if xml_text:
            xml_path.parent.mkdir(parents=True, exist_ok=True)
            xml_path.write_text(xml_text, encoding="utf-8")
            saved_xml = str(xml_path)
        else:
            adb.dump_ui_xml(serial, xml_path)
            saved_xml = str(xml_path)
    except AdbError:
        pass
    return ActionRequiredError(reason, screenshot=saved_png, xml_path=saved_xml)


def dump_ui_calibration(adb: AdbClient, serial: str, logs_dir: Path) -> dict[str, Any]:
    serial = validate_serial(serial)
    bat, temp = adb.get_battery_and_temp(serial)
    png_path, xml_path = _artifact_paths(logs_dir, serial)
    adb.capture_screenshot(serial, png_path)
    adb.dump_ui_xml(serial, xml_path)
    return {
        "status": "OK",
        "serial": serial,
        "battery_pct": bat,
        "temperature_c": temp,
        "screenshot": str(png_path),
        "xml_path": str(xml_path),
    }


def _poll_target(
    adb: AdbClient,
    serial: str,
    logs_dir: Path,
    selector: dict,
    screen_size: tuple[int, int],
    timeout_sec: int,
    *,
    optional: bool,
    step_name: str,
    sleep_fn: Callable[[float], None],
) -> tuple[int, int, str] | None:
    attempts = max(1, min(6, (timeout_sec + 1) // 2))
    last_xml = ""
    for idx in range(attempts):
        try:
            last_xml = adb.dump_ui_xml(serial)
            nodes = parse_ui_tree(last_xml)
        except (AdbError, ValueError) as exc:
            raise _trip_breaker(adb, serial, logs_dir, f"Помилка UI XML на кроці {step_name}: {exc}", last_xml) from exc
        if blocker := detect_blocker(nodes):
            raise _trip_breaker(adb, serial, logs_dir, blocker, last_xml)
        found = find_target(
            nodes,
            selector,
            screen_size,
            allow_fallback=(idx == attempts - 1 and not optional),
        )
        if found is not None:
            return found
        if idx < attempts - 1:
            sleep_fn(1.2)
    if optional:
        return None
    raise _trip_breaker(adb, serial, logs_dir, f"Не знайдено елемент UI: {step_name}", last_xml)


def _check_hardware_limits(
    adb: AdbClient,
    serial: str,
    min_battery: int,
    max_temp: float,
) -> tuple[int | None, float | None]:
    bat, temp = adb.get_battery_and_temp(serial)
    if bat is not None and bat < min_battery:
        raise HardwarePauseError(
            f"Низький заряд пристрою {bat}% (< {min_battery}%) — публікацію відкладено",
            bat,
            temp,
        )
    if temp is not None and temp > max_temp:
        raise HardwarePauseError(
            f"Перегрів пристрою {temp:.1f}°C (> {max_temp:.1f}°C) — безпечна пауза",
            bat,
            temp,
        )
    return bat, temp


def run_publish_flow(
    adb: AdbClient,
    *,
    job_id: str,
    workdir: Path,
    serial: str,
    platform: str,
    app_package: str,
    visibility: str,
    video_path: Path,
    title: str,
    description: str,
    profiles_dir: Path,
    logs_dir: Path,
    profile_override: str = "",
    min_battery_pct: int = 15,
    max_temp_c: float = 43.0,
    emit: Callable[[str, float], None],
    sleep_fn: Callable[[float], None] = time.sleep,
) -> dict[str, Any]:
    serial = validate_serial(serial)
    pkg = validate_package(app_package)
    profile = load_profile(profiles_dir, platform, profile_override)

    emit("Перевірка батареї та температури Android", 10)
    bat, temp = _check_hardware_limits(adb, serial, min_battery_pct, max_temp_c)

    if not video_path.is_file():
        raise ActionRequiredError(f"відео не знайдено: {video_path}")

    emit("Копіювання відео на пристрій (ADB push)", 25)
    screen_size = adb.get_screen_size(serial)
    remote_path = adb.push_video(serial, video_path, f"farm_{job_id}.mp4")

    steps = profile.get("steps") or []
    try:
        total = max(1, len(steps))
        for i, step in enumerate(steps):
            action = step.get("action", "")
            step_name = step.get("name", action)
            pct = round(35 + (i / total) * 55, 1)
            if action == "commit_point":
                emit("publish_commit", pct)
                if not (workdir / "approved").is_file():
                    raise ActionRequiredError("публікацію не підтверджено Go commit point")
                continue

            emit(f"ADB крок: {step_name}", pct)
            _human_delay(step, sleep_fn)
            if action == "wake_device":
                adb.wake_and_unlock(serial)
            elif action == "share_video":
                adb.share_video(serial, remote_path, pkg)
            elif action == "tap":
                sel = (step.get("for_visibility") or {}).get(visibility) or (step.get("for_visibility") or {}).get("default") or step.get("selector") or {}
                found = _poll_target(
                    adb, serial, logs_dir, sel, screen_size, int(step.get("timeout_sec", 10)),
                    optional=bool(step.get("optional", False)), step_name=step_name, sleep_fn=sleep_fn,
                )
                if found:
                    adb.tap(serial, found[0], found[1])
            elif action == "input_text":
                text_val = title if step.get("text_field") == "title" else description
                found = _poll_target(
                    adb, serial, logs_dir, step.get("selector") or {}, screen_size, int(step.get("timeout_sec", 10)),
                    optional=False, step_name=step_name, sleep_fn=sleep_fn,
                )
                if found:
                    adb.tap(serial, found[0], found[1])
                    sleep_fn(0.25)
                    adb.input_text_safe(serial, text_val)
            elif action == "select_visibility":
                vis_sel = (step.get("selectors") or {}).get(visibility)
                if vis_sel is None:
                    continue
                if (menu_sel := step.get("open_menu_selector")) and (
                    menu := _poll_target(adb, serial, logs_dir, menu_sel, screen_size, 8, optional=True, step_name=step_name + "_menu", sleep_fn=sleep_fn)
                ):
                    adb.tap(serial, menu[0], menu[1])
                    sleep_fn(0.4)
                opt = _poll_target(adb, serial, logs_dir, vis_sel, screen_size, 8, optional=True, step_name=step_name, sleep_fn=sleep_fn)
                if opt:
                    adb.tap(serial, opt[0], opt[1])
            elif action == "wait_for":
                _poll_target(
                    adb, serial, logs_dir, step.get("selector") or {}, screen_size, int(step.get("timeout_sec", 10)),
                    optional=bool(step.get("optional", False)), step_name=step_name, sleep_fn=sleep_fn,
                )
            else:
                raise ActionRequiredError(f"невідомий крок профілю {action!r}")

        emit("Публікацію на пристрої завершено", 98)
        return {
            "status": "DRAFT_UPLOADED" if visibility == "draft" else "PUBLISHED",
            "battery_pct": bat,
            "temperature_c": temp,
        }
    except (AdbError, ValueError) as exc:
        raise _trip_breaker(adb, serial, logs_dir, f"Помилка ADB: {exc}") from exc
    finally:
        try:
            adb.cleanup_remote_video(serial, remote_path)
        except AdbError:
            pass
