"""ADB Android publisher adapter: JSON stdin -> JSONL PipelineEvents -> AdapterResult."""

from __future__ import annotations

import contextlib
import json
import os
import shutil
import sys
from datetime import UTC, datetime
from pathlib import Path
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

import adb_client
from adb_client import AdbClient, AdbError, validate_serial
from flow_runner import HardwarePauseError, dump_ui_calibration, run_publish_flow
from provision import provision
from screen import ActionRequiredError
from warmup import warmup


def force_utf8_stdio() -> None:
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")


class Payload(BaseModel):
    model_config = ConfigDict(extra="forbid")
    action: Literal["scan", "health", "dump_ui", "publish", "set_proxy", "clear_proxy", "provision", "warmup"]
    model: str = ""
    timezone: str = ""
    serial: str = ""
    host_port: str = ""
    platform: Literal["youtube", "tiktok", "instagram", ""] = ""
    app_package: str = ""
    visibility: Literal["private", "unlisted", "draft", "public"] = "private"
    video: str = ""
    title: str = ""
    description: str = ""
    expected_handle: str = ""
    require_profile: bool = False
    profile_override: str = ""
    profiles_dir: str = ""
    logs_dir: str = ""
    adb_bin: str = ""
    min_battery_pct: int = Field(default=15, ge=1, le=95)
    max_temp_c: float = Field(default=43.0, ge=25.0, le=65.0)


class Request(BaseModel):
    job_id: str = Field(pattern=r"^[a-z0-9_-]{1,64}$")
    stage: Literal["publisher"]
    schema_version: Literal["1.1"]
    workdir: Path
    dry_run: bool = False
    payload: Payload | None = None


def resolve_adb_bin(explicit: str) -> str:
    if explicit.strip():
        return explicit.strip()
    if found := shutil.which("adb"):
        return found
    return os.environ.get("ADB_PATH", "").strip() or "adb"


def execute(req: Request, emit, adb: AdbClient | None = None) -> dict:
    if req.dry_run:
        adb_bin = resolve_adb_bin(req.payload.adb_bin if req.payload else "")
        return {
            "status": "OK",
            "adb_bin": adb_bin,
            "adb_available": bool(shutil.which(adb_bin) or Path(adb_bin).is_file()),
        }
    p = req.payload
    if not p:
        raise ActionRequiredError("відсутній payload запиту")

    client = adb or AdbClient(resolve_adb_bin(p.adb_bin))
    adapter_root = Path(__file__).resolve().parent
    repo_root = adapter_root.parents[2]
    profiles_dir = Path(p.profiles_dir) if p.profiles_dir else (repo_root / "config" / "android_profiles")
    logs_dir = Path(p.logs_dir) if p.logs_dir else (repo_root / "logs" / "devices")

    def event(label: str, pct: float) -> None:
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

    if p.action == "scan":
        event("Сканування підключених ADB-пристроїв", 50)
        return {"status": "OK", "devices": client.list_devices()}

    if p.action == "health":
        bat, temp = client.get_battery_and_temp(p.serial)
        return {"status": "OK", "serial": p.serial, "battery_pct": bat, "temperature_c": temp,
                "proxy_matches": client.proxy_matches(p.serial, p.host_port) if p.host_port else False}

    if p.action in ("provision", "warmup"):
        event("Перевірка телефона й локального шлюзу", 5)
        if p.action == "provision":
            return provision(client, p, repo_root / "tools" / "apks", event)
        return warmup(client, p)

    if p.action == "dump_ui":
        event("Зняття скріншота та UIAutomator XML", 50)
        return dump_ui_calibration(client, p.serial, logs_dir)

    if p.action == "set_proxy":
        serial = validate_serial(p.serial)
        event("Налаштування Wi-Fi проксі на пристрої", 50)
        adb_client.set_wifi_proxy(serial, p.host_port, client.adb_bin, client=client)
        return {"status": "OK", "serial": serial, "host_port": p.host_port}

    if p.action == "clear_proxy":
        serial = validate_serial(p.serial)
        event("Скидання Wi-Fi проксі на пристрої", 50)
        adb_client.clear_wifi_proxy(serial, client.adb_bin, client=client)
        return {"status": "OK", "serial": serial}

    if p.action == "publish":
        if not p.platform or not p.app_package:
            raise ActionRequiredError("не вказано platform або app_package")
        return run_publish_flow(
            client,
            job_id=req.job_id,
            workdir=req.workdir,
            serial=p.serial,
            platform=p.platform,
            app_package=p.app_package,
            visibility=p.visibility,
            video_path=Path(p.video),
            title=p.title,
            description=p.description,
            expected_handle=p.expected_handle,
            require_profile=p.require_profile,
            profiles_dir=profiles_dir,
            logs_dir=logs_dir,
            profile_override=p.profile_override,
            min_battery_pct=p.min_battery_pct,
            max_temp_c=p.max_temp_c,
            emit=event,
        )

    raise ActionRequiredError(f"невідома дія {p.action!r}")


def main() -> int:
    force_utf8_stdio()
    stream = sys.stdout

    def emit(obj: dict) -> None:
        print(json.dumps(obj, ensure_ascii=False), file=stream, flush=True)

    result: dict
    exit_code = 0
    try:
        with contextlib.redirect_stdout(sys.stderr):
            req = Request.model_validate_json(sys.stdin.read())
            data = execute(req, emit)
        result = {"type": "result", "ok": True, "data": data}
    except HardwarePauseError as exc:
        result = {
            "type": "result",
            "ok": False,
            "error_code": "TRANSIENT_ERROR",
            "error_reason": exc.reason,
            "data": {
                "status": "HARDWARE_PAUSED",
                "battery_pct": exc.battery_pct,
                "temperature_c": exc.temperature_c,
                "reason": exc.reason,
            },
        }
        exit_code = 1
    except ActionRequiredError as exc:
        result = {
            "type": "result",
            "ok": False,
            "error_code": "NEEDS_HUMAN",
            "error_reason": exc.reason,
            "data": {
                "status": "ACTION_REQUIRED",
                "screenshot": exc.screenshot,
                "xml_path": exc.xml_path,
                "reason": exc.reason,
            },
        }
        exit_code = 1
    except AdbError as exc:
        result = {
            "type": "result",
            "ok": False,
            "error_code": "TRANSIENT_ERROR",
            "error_reason": str(exc),
            "data": {"status": "OFFLINE", "reason": str(exc)},
        }
        exit_code = 1
    except Exception:  # noqa: BLE001
        result = {
            "type": "result",
            "ok": False,
            "error_code": "NEEDS_HUMAN",
            "error_reason": "Помилка адаптера Android",
            "data": {"status": "ACTION_REQUIRED", "reason": "Перевірте профіль та підключення пристрою"},
        }
        exit_code = 1

    emit(result)
    return exit_code


if __name__ == "__main__":
    raise SystemExit(main())
