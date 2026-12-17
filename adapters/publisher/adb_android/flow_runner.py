"""Step-by-step Android publishing flow with hardware safety and a Circuit Breaker."""

from __future__ import annotations

import json
import random
import re
import time
from collections.abc import Callable
from pathlib import Path
from typing import Any

from adb_client import AdbClient, AdbError, validate_package, validate_serial
from screen import ActionRequiredError, Screen, artifact_paths, is_sensitive

_SAFE_PROFILE_RE = re.compile(r"^[a-z0-9_-]{1,64}(\.json)?$")


class HardwarePauseError(RuntimeError):
    """Battery or temperature is outside the safe limits, or the phone does not report them."""

    def __init__(self, reason: str, battery_pct: int | None, temperature_c: float | None) -> None:
        super().__init__(reason)
        self.reason = reason
        self.battery_pct = battery_pct
        self.temperature_c = temperature_c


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
    lo, hi = sorted((int(bounds[0]), int(bounds[1])))
    ms = random.randint(max(0, lo), max(0, hi))
    if ms > 0:
        sleep_fn(ms / 1000.0)


def dump_ui_calibration(adb: AdbClient, serial: str, logs_dir: Path) -> dict[str, Any]:
    serial = validate_serial(serial)
    bat, temp = adb.get_battery_and_temp(serial)
    png_path, xml_path = artifact_paths(logs_dir, serial)
    xml_text = adb.dump_ui_xml(serial)
    if is_sensitive(xml_text):
        raise ActionRequiredError("Закрийте екран входу або перевірки перед калібруванням")
    adb.capture_screenshot(serial, png_path)
    xml_path.write_text(xml_text, encoding="utf-8")
    return {
        "status": "OK",
        "serial": serial,
        "battery_pct": bat,
        "temperature_c": temp,
        "screenshot": str(png_path),
        "xml_path": str(xml_path),
    }


def _check_hardware_limits(adb: AdbClient, serial: str, min_battery: int, max_temp: float) -> tuple[int, float]:
    bat, temp = adb.get_battery_and_temp(serial)
    if bat is None or temp is None:
        raise HardwarePauseError("Телефон не передав заряд або температуру — публікацію відкладено", bat, temp)
    if bat < min_battery:
        raise HardwarePauseError(f"Низький заряд пристрою {bat}% (< {min_battery}%) — публікацію відкладено", bat, temp)
    if temp > max_temp:
        raise HardwarePauseError(f"Перегрів пристрою {temp:.1f}°C (> {max_temp:.1f}°C) — безпечна пауза", bat, temp)
    return bat, temp


def wait_for_approval(workdir: Path, timeout: float = 10.0) -> None:
    """Go reads the event, stores the commit point in SQLite and only then creates the file."""
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if (workdir / "approved").is_file():
            return
        time.sleep(0.05)
    raise ActionRequiredError("публікацію не підтверджено Go commit point")


class _Flow:
    """State of one upload. Every flag only moves towards the result, never back."""

    def __init__(self, adb: AdbClient, screen: Screen, *, workdir: Path, package: str, visibility: str, remote: str,
                 title: str, description: str, require_profile: bool, emit: Callable[[str, float], None]) -> None:
        self.adb, self.screen, self.workdir, self.package = adb, screen, workdir, package
        self.visibility, self.remote, self.title, self.description = visibility, remote, title, description
        self.require_profile, self.emit = require_profile, emit
        self.audience_ok = visibility == "draft"
        self.approved = self.submitted = self.confirmed = False

    def commit(self, pct: float) -> None:
        if self.approved or not self.audience_ok or (self.workdir / "approved").exists():
            raise ActionRequiredError("небезпечний стан commit point")
        if self.require_profile and not self.screen.profile_seen:
            raise self.screen.stop("На телефоні кілька каналів, активний профіль не підтверджено")
        self.emit("publish_commit", pct)
        wait_for_approval(self.workdir)
        self.approved = True

    def run(self, step: dict) -> None:
        action, name, serial = step.get("action", ""), step.get("name", step.get("action", "")), self.screen.serial
        timeout = int(step.get("timeout_sec", 10))
        if action == "wake_device":
            self.adb.wake_and_unlock(serial)
        elif action == "share_video":
            self.adb.share_video(serial, self.remote, self.package)
        elif action == "tap":
            self._tap(step, name, timeout)
        elif action == "input_text":
            text = self.title if step.get("text_field") == "title" else self.description
            x, y, _ = self.screen.find(step.get("selector") or {}, name, timeout)
            self.adb.tap(serial, x, y)
            self.screen.sleep(0.25)
            if text.strip():
                self.adb.input_text_safe(serial, text)
                self.screen.confirm_text(text, name)
        elif action == "select_visibility":
            self._select_visibility(step, name)
        elif action == "wait_for":
            selector = step.get("draft_selector" if self.visibility == "draft" else "selector")
            if self.submitted and (not selector or step.get("optional")):
                raise ActionRequiredError("потрібне підтвердження результату")
            self.screen.find(selector or {}, name, timeout)
            self.confirmed = self.submitted
        else:
            raise ActionRequiredError(f"невідомий крок профілю {action!r}")

    def _tap(self, step: dict, name: str, timeout: int) -> None:
        choices = step.get("for_visibility") or {}
        if choices and not self.approved:
            raise ActionRequiredError("відсутній commit point")
        selector = step.get("selector") or {}
        if self.approved:
            selector = choices.get(self.visibility) or (choices.get("default") if self.visibility != "draft" else None)
            if self.submitted or not selector or step.get("optional"):
                raise ActionRequiredError("некоректний профіль підтвердження")
        found = self.screen.find(selector, name, timeout, critical=self.approved, optional=bool(step.get("optional", False)))
        if found:
            self.submitted = self.approved  # set before the tap: a failed command may still have pressed the button
            self.adb.tap(self.screen.serial, found[0], found[1])

    def _select_visibility(self, step: dict, name: str) -> None:
        if self.visibility == "draft":
            return
        selectors = step.get("selectors") or {}
        option = selectors.get(self.visibility)
        if not option or step.get("optional") or self.approved:
            raise ActionRequiredError("обов'язковий вибір видимості")
        if menu := step.get("open_menu_selector"):
            x, y, _ = self.screen.find(menu, name + "_menu", 8, critical=True)
            self.adb.tap(self.screen.serial, x, y)
            self.screen.sleep(0.4)
        x, y, _ = self.screen.find(option, name, 8, critical=True)
        self.adb.tap(self.screen.serial, x, y)
        self.screen.sleep(0.4)
        self.screen.confirm_visibility(step.get("confirm_selectors") or {}, self.visibility, name)
        self.audience_ok = True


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
    expected_handle: str = "",
    require_profile: bool = False,
    profile_override: str = "",
    min_battery_pct: int = 15,
    max_temp_c: float = 43.0,
    emit: Callable[[str, float], None],
    sleep_fn: Callable[[float], None] = time.sleep,
) -> dict[str, Any]:
    serial, package = validate_serial(serial), validate_package(app_package)
    steps = load_profile(profiles_dir, platform, profile_override).get("steps") or []

    emit("Перевірка батареї та температури Android", 10)
    bat, temp = _check_hardware_limits(adb, serial, min_battery_pct, max_temp_c)
    if not video_path.is_file():
        raise ActionRequiredError(f"відео не знайдено: {video_path}")

    emit("Копіювання відео на пристрій (ADB push)", 25)
    screen = Screen(adb, serial, logs_dir, adb.get_screen_size(serial), sleep_fn, handle=expected_handle, own_text=f"{title} {description}")
    remote = adb.push_video(serial, video_path, f"farm_{job_id}.mp4")
    flow = _Flow(adb, screen, workdir=workdir, package=package, visibility=visibility, remote=remote, title=title,
                 description=description, require_profile=require_profile, emit=emit)
    try:
        for i, step in enumerate(steps):
            pct = round(35 + (i / max(1, len(steps))) * 55, 1)
            if step.get("action") == "commit_point":
                flow.commit(pct)
                continue
            emit(f"ADB крок: {step.get('name', step.get('action', ''))}", pct)
            _human_delay(step, sleep_fn)
            flow.run(step)
        if not flow.confirmed:
            raise ActionRequiredError("не отримано підтвердження")
        if visibility != "draft":
            # No app returns the post URL. Success without it would be a guess.
            raise screen.stop("Перевірте результат на пристрої та підтвердьте URL вручну")
        emit("Чернетку збережено", 98)
        return {"status": "DRAFT_UPLOADED", "battery_pct": bat, "temperature_c": temp}
    except (AdbError, ValueError) as exc:
        raise screen.stop(f"Помилка ADB: {exc}") from exc
    finally:
        # An app may still read the file after the final tap. It stays until the next upload then.
        if flow.confirmed or not flow.submitted:
            try:
                adb.cleanup_remote_video(serial, remote)
            except AdbError:
                pass
