"""Unit tests for ADB Wi-Fi proxy validation and action dispatch."""

from __future__ import annotations

import sys
from pathlib import Path

import pytest

ADAPTER_DIR = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ADAPTER_DIR))

import adb_client
from adb_client import (
    AdbClient,
    AdbError,
    CommandResult,
    clear_wifi_proxy,
    set_wifi_proxy,
    validate_host_port,
)
from main import Payload, Request, execute


class SpyAdbRunner:
    def __init__(self) -> None:
        self.calls: list[list[str]] = []

    def run(self, argv: list[str], timeout: int) -> CommandResult:
        self.calls.append(argv)
        return CommandResult(0, b"", b"")


@pytest.mark.parametrize("valid", ["127.0.0.1:18100", "192.168.1.50:8080", "proxy-box.local:1", "10.0.0.2:65535"])
def test_validate_host_port_accepts_valid_values(valid: str) -> None:
    assert validate_host_port(valid) == valid


@pytest.mark.parametrize(
    "bad",
    [
        "",
        "127.0.0.1",
        "127.0.0.1:0",
        "127.0.0.1:65536",
        "127.0.0.1:99999",
        "-evil.local:8080",
        "127.0.0.1:18100;reboot",
        "127.0.0.1:18100 && id",
        "127.0.0.1:18100\n",
        "127.0.0.1:abc",
        "http://127.0.0.1:18100",
    ],
)
def test_validate_host_port_rejects_invalid_and_injection(bad: str) -> None:
    with pytest.raises(AdbError):
        validate_host_port(bad)


def test_set_and_clear_wifi_proxy_use_shell_argv() -> None:
    spy = SpyAdbRunner()
    client = AdbClient("adb", run_fn=spy.run)

    set_wifi_proxy("SER123", "192.168.0.10:18100", client=client)
    clear_wifi_proxy("SER123", client=client)

    assert spy.calls == [
        ["adb", "-s", "SER123", "shell", "settings put global http_proxy 192.168.0.10:18100"],
        ["adb", "-s", "SER123", "shell", "settings put global http_proxy :0"],
    ]


def test_module_level_set_proxy_validates_before_spawning() -> None:
    with pytest.raises(AdbError):
        adb_client.set_wifi_proxy("SER123", "127.0.0.1:70000", adb_bin="nonexistent-adb")
    with pytest.raises(AdbError):
        adb_client.set_wifi_proxy("--bad-serial", "127.0.0.1:18100", adb_bin="nonexistent-adb")


def test_execute_dispatches_set_proxy_and_clear_proxy() -> None:
    spy = SpyAdbRunner()
    client = AdbClient("adb", run_fn=spy.run)
    events: list[dict] = []

    res_set = execute(
        Request(
            job_id="set_proxy_1",
            stage="publisher",
            schema_version="1.1",
            workdir=ADAPTER_DIR,
            payload=Payload(action="set_proxy", serial="R58M123", host_port="192.168.1.2:18101"),
        ),
        events.append,
        adb=client,
    )
    res_clear = execute(
        Request(
            job_id="clear_proxy_1",
            stage="publisher",
            schema_version="1.1",
            workdir=ADAPTER_DIR,
            payload=Payload(action="clear_proxy", serial="R58M123"),
        ),
        events.append,
        adb=client,
    )

    assert res_set == {"status": "OK", "serial": "R58M123", "host_port": "192.168.1.2:18101"}
    assert res_clear == {"status": "OK", "serial": "R58M123"}
    assert len(events) == 2
    assert spy.calls == [
        ["adb", "-s", "R58M123", "shell", "settings put global http_proxy 192.168.1.2:18101"],
        ["adb", "-s", "R58M123", "shell", "settings put global http_proxy :0"],
    ]


def test_execute_set_proxy_rejects_bad_serial_or_host_port() -> None:
    spy = SpyAdbRunner()
    client = AdbClient("adb", run_fn=spy.run)

    with pytest.raises(AdbError):
        execute(
            Request(
                job_id="set_proxy_bad",
                stage="publisher",
                schema_version="1.1",
                workdir=ADAPTER_DIR,
                payload=Payload(action="set_proxy", serial="", host_port="127.0.0.1:18100"),
            ),
            lambda _: None,
            adb=client,
        )
    with pytest.raises(AdbError):
        execute(
            Request(
                job_id="set_proxy_bad2",
                stage="publisher",
                schema_version="1.1",
                workdir=ADAPTER_DIR,
                payload=Payload(action="set_proxy", serial="R58M123", host_port="127.0.0.1:0"),
            ),
            lambda _: None,
            adb=client,
        )
    assert spy.calls == []
