"""Isolated ADB CLI client with strict timeouts and zero shell=True usage."""

from __future__ import annotations

import base64
import os
import re
import shlex
import subprocess
import time
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path

_SAFE_SERIAL_RE = re.compile(r"^[A-Za-z0-9._:-]{1,64}$")
_SAFE_PACKAGE_RE = re.compile(r"^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$")
_REMOTE_FARM_DIR = "/sdcard/Movies/Farm"
_ADB_KEYBOARD = "com.android.adbkeyboard/.AdbIME"
_IME_RE = re.compile(r"^[A-Za-z0-9_.]+/[A-Za-z0-9_.]+$")
HOST_PORT_RE = re.compile(r"^[A-Za-z0-9._-]{1,253}:[0-9]{1,5}$")


class AdbError(RuntimeError):
    """Raised when an adb invocation fails or returns invalid output."""


class DeviceRestriction(AdbError):
    """The device refused an operation under its current policy."""


@dataclass(frozen=True)
class CommandResult:
    returncode: int
    stdout: bytes
    stderr: bytes


RunFn = Callable[[list[str], int], CommandResult]


def validate_serial(serial: str) -> str:
    s = serial.strip()
    if not s or s.startswith("-") or not _SAFE_SERIAL_RE.match(s):
        raise AdbError(f"некоректний ADB serial: {serial!r}")
    return s


def validate_package(package: str) -> str:
    p = package.strip()
    if not p or not _SAFE_PACKAGE_RE.match(p):
        raise AdbError(f"некоректний Android package: {package!r}")
    return p


def validate_host_port(host_port: str) -> str:
    if not HOST_PORT_RE.fullmatch(host_port):
        raise AdbError(f"некоректний host:port проксі: {host_port!r}")
    host, port_str = host_port.rsplit(":", 1)
    port = int(port_str)
    if host.startswith("-") or not (1 <= port <= 65535):
        raise AdbError(f"некоректний порт проксі: {host_port!r}")
    return host_port


def _default_run(argv: list[str], timeout: int) -> CommandResult:
    try:
        proc = subprocess.run(
            argv,
            check=False,
            capture_output=True,
            timeout=timeout,
            stdin=subprocess.DEVNULL,
            shell=False,
        )
        return CommandResult(proc.returncode, proc.stdout, proc.stderr)
    except FileNotFoundError as exc:
        raise AdbError(f"adb не знайдено: {argv[0]}") from exc
    except subprocess.TimeoutExpired as exc:
        raise AdbError(f"тайм-аут команди adb ({timeout}s)") from exc


def parse_devices_output(raw: str) -> list[dict[str, str]]:
    out: list[dict[str, str]] = []
    for line in raw.splitlines():
        line = line.strip()
        if not line or line.startswith(("List of devices attached", "*")):
            continue
        parts = line.split()
        if len(parts) < 2:
            continue
        serial, state = parts[0], parts[1]
        model = ""
        for token in parts[2:]:
            if token.startswith("model:"):
                model = token.split(":", 1)[1].strip()
        out.append({"serial": serial, "state": state, "model": model})
    return out


def parse_dumpsys_battery(raw: str) -> tuple[int | None, float | None]:
    level: int | None = None
    temp_c: float | None = None
    for line in raw.splitlines():
        s = line.strip()
        if s.startswith("level:"):
            try:
                val = int(s.split(":", 1)[1].strip())
                if 0 <= val <= 100:
                    level = val
            except ValueError:
                pass
        elif s.startswith("temperature:"):
            try:
                tenths = int(s.split(":", 1)[1].strip())
                temp_c = round(tenths / 10.0, 1)
            except ValueError:
                pass
    return level, temp_c


def parse_wm_size(raw: str) -> tuple[int, int]:
    matches = re.findall(r"(\d{3,4})x(\d{3,4})", raw)
    if not matches:
        return (1080, 1920)
    w, h = int(matches[-1][0]), int(matches[-1][1])
    if w <= 0 or h <= 0:
        return (1080, 1920)
    return (w, h)


class AdbClient:
    """Thin process wrapper around `adb` with strict per-command timeouts."""

    def __init__(self, adb_bin: str = "adb", run_fn: RunFn | None = None, sleep_fn: Callable[[float], None] = time.sleep) -> None:
        self.adb_bin = adb_bin or "adb"
        self._run = run_fn or _default_run
        self._sleep = sleep_fn

    def _exec(self, args: list[str], serial: str | None = None, timeout: int = 20) -> CommandResult:
        cmd = [self.adb_bin]
        if serial is not None:
            cmd.extend(["-s", validate_serial(serial)])
        cmd.extend(args)
        res = self._run(cmd, timeout)
        if res.returncode != 0:
            diagnostic = (res.stdout + res.stderr).lower()
            if any(code in diagnostic for code in (b"securityexception", b"permission denial",
                                                    b"install_failed_user_restricted")):
                raise DeviceRestriction("Android обмежив цю операцію")
            raise AdbError(f"adb завершився з кодом {res.returncode}")
        return res

    def exec_text(self, args: list[str], serial: str | None = None, timeout: int = 20) -> str:
        return self._exec(args, serial=serial, timeout=timeout).stdout.decode("utf-8", errors="replace")

    def list_devices(self) -> list[dict]:
        rows = parse_devices_output(self.exec_text(["devices", "-l"], timeout=10))
        enriched: list[dict] = []
        for row in rows:
            serial = row["serial"]
            state = row["state"]
            entry: dict = {
                "serial": serial,
                "state": state,
                "model": row.get("model", ""),
                "android_version": "",
                "battery_pct": None,
                "temperature_c": None,
                "error": "",
            }
            if state == "device":
                try:
                    model = self.exec_text(["shell", "getprop", "ro.product.model"], serial, timeout=8).strip()
                    if model:
                        entry["model"] = model
                    entry["android_version"] = self.exec_text(
                        ["shell", "getprop", "ro.build.version.release"], serial, timeout=8
                    ).strip()
                    bat, temp = self.get_battery_and_temp(serial)
                    entry["battery_pct"] = bat
                    entry["temperature_c"] = temp
                except AdbError as exc:
                    entry["error"] = str(exc)
            else:
                entry["error"] = f"ADB стан: {state}"
            enriched.append(entry)
        return enriched

    def get_battery_and_temp(self, serial: str) -> tuple[int | None, float | None]:
        out = self.exec_text(["shell", "dumpsys", "battery"], serial, timeout=10)
        return parse_dumpsys_battery(out)

    def get_screen_size(self, serial: str) -> tuple[int, int]:
        out = self.exec_text(["shell", "wm", "size"], serial, timeout=8)
        return parse_wm_size(out)

    def wake_and_unlock(self, serial: str) -> None:
        power = self.exec_text(["shell", "dumpsys", "power"], serial, timeout=8)
        if "mWakefulness=Awake" not in power and "Display Power: state=ON" not in power:
            self.exec_text(["shell", "input", "keyevent", "KEYCODE_WAKEUP"], serial, timeout=8)
            w, h = self.get_screen_size(serial)
            self.swipe(serial, w // 2, int(h * 0.8), w // 2, int(h * 0.25), 280)

    def tap(self, serial: str, x: int, y: int) -> None:
        self.exec_text(["shell", "input", "tap", str(int(x)), str(int(y))], serial, timeout=8)

    def swipe(self, serial: str, x1: int, y1: int, x2: int, y2: int, duration_ms: int = 300) -> None:
        self.exec_text(
            ["shell", "input", "swipe", str(int(x1)), str(int(y1)), str(int(x2)), str(int(y2)), str(int(duration_ms))],
            serial,
            timeout=10,
        )

    def keyevent(self, serial: str, code: str) -> None:
        self.exec_text(["shell", "input", "keyevent", str(code)], serial, timeout=8)

    def push_video(self, serial: str, local_path: Path, remote_name: str) -> str:
        safe_name = re.sub(r"[^A-Za-z0-9._-]", "_", remote_name)
        if not safe_name.lower().endswith(".mp4"):
            safe_name += ".mp4"
        remote_path = f"{_REMOTE_FARM_DIR}/{safe_name}"
        self.exec_text(["shell", "mkdir", "-p", _REMOTE_FARM_DIR], serial, timeout=10)
        # Files of uploads that ended without a confirmation.
        self.exec_text(["shell", "rm", "-f", f"{_REMOTE_FARM_DIR}/farm_*.mp4"], serial, timeout=15)
        self.exec_text(["push", str(local_path), remote_path], serial, timeout=120)
        self.exec_text(
            ["shell", "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE", "-d", f"file://{remote_path}"],
            serial,
            timeout=15,
        )
        return remote_path

    def cleanup_remote_video(self, serial: str, remote_path: str) -> None:
        if not remote_path.startswith(_REMOTE_FARM_DIR + "/"):
            raise AdbError(f"небезпечний шлях на пристрої: {remote_path!r}")
        self.exec_text(["shell", "rm", "-f", remote_path], serial, timeout=15)
        self.exec_text(
            ["shell", "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE", "-d", f"file://{remote_path}"],
            serial,
            timeout=15,
        )

    def share_video(self, serial: str, remote_path: str, app_package: str) -> None:
        pkg = validate_package(app_package)
        args = [
            "shell", "am", "start",
            "-a", "android.intent.action.SEND",
            "-t", "video/mp4",
            "--eu", "android.intent.extra.STREAM", f"file://{remote_path}",
            "--grant-read-uri-permission",
            "-p", pkg,
        ]
        self.exec_text(args, serial, timeout=15)

    def _shell(self, serial: str, *args: str, timeout: int = 10) -> str:
        """`adb shell` joins its arguments and lets the phone's sh parse them again, so quote each one."""
        return self.exec_text(["shell", " ".join(shlex.quote(a) for a in args)], serial, timeout=timeout)

    def input_text_safe(self, serial: str, text: str) -> None:
        """Type text into the focused field. The caller checks on the screen that it has arrived."""
        cleaned = " ".join(text.split())
        if not cleaned:
            return
        # `input text` knows ASCII only and turns %s into a space.
        if cleaned.isascii() and cleaned.isprintable() and "%s" not in cleaned:
            self._shell(serial, "input", "text", cleaned.replace(" ", "%s"), timeout=15)
            return
        if self._type_with_adb_keyboard(serial, cleaned) or self._paste(serial, cleaned):
            return
        raise AdbError("пристрій не підтримує UTF-8/кирилицю: встановіть ADBKeyboard")

    def _type_with_adb_keyboard(self, serial: str, text: str) -> bool:
        try:
            if _ADB_KEYBOARD not in self._shell(serial, "ime", "list", "-a", "-s").split():
                return False
            previous = self._shell(serial, "settings", "get", "secure", "default_input_method").strip()
            self._shell(serial, "ime", "enable", _ADB_KEYBOARD)
            self._shell(serial, "ime", "set", _ADB_KEYBOARD)
        except AdbError:
            return False
        try:
            self._sleep(0.6)
            # The broadcast reports result=0 even when the text was typed, so its output proves nothing.
            encoded = base64.b64encode(text.encode("utf-8")).decode("ascii")
            self._shell(serial, "am", "broadcast", "-a", "ADB_INPUT_B64", "--es", "msg", encoded)
            self._sleep(0.6)
        finally:
            if previous != _ADB_KEYBOARD and _IME_RE.match(previous):
                self._shell(serial, "ime", "set", previous)
        return True

    def _paste(self, serial: str, text: str) -> bool:
        """Clipboard helpers exist on some builds only. A refusal may still exit with code 0."""
        for args, ready in (
            (("cmd", "clipboard", "set", "text", text), lambda out: "implementation" not in out.lower() and "unknown" not in out.lower()),
            (("am", "broadcast", "-a", "clipper.set", "-e", "text", text), lambda out: "result=-1" in out),
        ):
            try:
                if ready(self._shell(serial, *args)):
                    self.keyevent(serial, "279")
                    return True
            except AdbError:
                continue
        return False

    def capture_screenshot(self, serial: str, dest_png: Path) -> Path:
        raw = self._exec(["exec-out", "screencap", "-p"], serial=serial, timeout=20).stdout
        if not raw:
            raise AdbError("порожній скріншот ADB")
        dest_png.parent.mkdir(parents=True, exist_ok=True)
        part = dest_png.with_suffix(".png.part")
        part.write_bytes(raw)
        os.replace(part, dest_png)
        return dest_png

    def dump_ui_xml(self, serial: str, dest_xml: Path | None = None) -> str:
        remote_xml = "/sdcard/farm_uidump.xml"
        self.exec_text(["shell", "uiautomator", "dump", remote_xml], serial, timeout=20)
        xml_text = self.exec_text(["exec-out", "cat", remote_xml], serial, timeout=15)
        try:
            self.exec_text(["shell", "rm", "-f", remote_xml], serial, timeout=10)
        except AdbError:
            pass
        if dest_xml is not None:
            dest_xml.parent.mkdir(parents=True, exist_ok=True)
            part = dest_xml.with_suffix(".xml.part")
            part.write_text(xml_text, encoding="utf-8")
            os.replace(part, dest_xml)
        return xml_text

    def proxy_matches(self, serial: str, host_port: str) -> bool:
        # Never pass the actual setting to logs or to the browser.
        return bool(host_port) and self._shell(serial, "settings", "get", "global", "http_proxy").strip() == host_port

    def restore_tunnel(self, serial: str, host_port: str) -> None:
        host, port = validate_host_port(host_port).rsplit(":", 1)
        if host.lower() in ("127.0.0.1", "localhost"):
            self.exec_text(["reverse", f"tcp:{port}", f"tcp:{port}"], serial, timeout=10)

    def set_wifi_proxy(self, serial: str, host_port: str) -> None:
        hp = validate_host_port(host_port)
        self.restore_tunnel(serial, hp)
        self._shell(serial, "settings", "put", "global", "http_proxy", hp)

    def clear_wifi_proxy(self, serial: str) -> None:
        self._shell(serial, "settings", "put", "global", "http_proxy", ":0")


def set_wifi_proxy(
    serial: str,
    host_port: str,
    adb_bin: str = "adb",
    *,
    client: AdbClient | None = None,
) -> None:
    (client or AdbClient(adb_bin)).set_wifi_proxy(serial, host_port)


def clear_wifi_proxy(
    serial: str,
    adb_bin: str = "adb",
    *,
    client: AdbClient | None = None,
) -> None:
    (client or AdbClient(adb_bin)).clear_wifi_proxy(serial)
