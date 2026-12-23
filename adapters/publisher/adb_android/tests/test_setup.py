"""Exercise the actual ADB argv with a fake phone and an in-memory AXML fixture."""

import sys
from pathlib import Path
from struct import pack
from zipfile import ZipFile

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from adb_client import AdbClient, CommandResult
from apk_info import apk_info
from main import Payload, Request, execute
from provision import PACKAGES, provision


def make_apk(path: Path, package: str, utf8: bool = True):
    strings = ["manifest", "package", "versionCode", package]
    data, offsets = b"", b""
    for s in strings:
        offsets += pack("<I", len(data))
        if utf8:
            data += pack("<BB", len(s), len(s)) + s.encode() + b"\0"
        else:
            data += pack("<H", len(s)) + s.encode("utf-16-le") + b"\0\0"
    start = 28 + len(offsets)
    pool = pack("<HHIIIIII", 1, 28, start + len(data), 4, 0, 0x100 if utf8 else 0, start, 0) + offsets + data
    none = 0xFFFFFFFF
    element = pack("<HHIII", 0x102, 16, 76, 1, none) + pack("<IIHHHHHH", none, 0, 20, 20, 2, 0, 0, 0)
    element += pack("<IIIHBBI", none, 1, 3, 8, 0, 3, 3)
    element += pack("<IIIHBBI", 0, 2, none, 8, 0, 16, 42)
    with ZipFile(path, "w") as archive:
        archive.writestr("AndroidManifest.xml", pack("<HHI", 3, 8, 8 + len(pool + element)) + pool + element)


class Phone:
    def __init__(self):
        self.calls = []
        self.versions = {PACKAGES["ADBKeyboard"]: 42, PACKAGES["YouTube"]: 43}
        self.responses = {
            "get-serialno": "SER123",
            "shell getprop ro.product.model": "Pixel 8",
            "shell dumpsys battery": "level: 55\ntemperature: 279",
            "shell settings get global http_proxy": "127.0.0.1:18100",
            "shell settings get global stay_on_while_plugged_in": "3",
            "shell ime list -a -s": "com.android.adbkeyboard/.AdbIME",
            "shell ime list -s": "com.android.adbkeyboard/.AdbIME",
            "shell getprop persist.sys.timezone": "Europe/Warsaw",
            "shell settings get secure location_mode": "3",
            "handshake": "\x05\x00",
        }
        self.adb = AdbClient("adb", run_fn=self.run)

    def run(self, argv: list[str], timeout: int) -> CommandResult:
        assert argv[:3] == ["adb", "-s", "SER123"] and 0 < timeout <= 100
        cmd = " ".join(argv[3:])
        self.calls.append(cmd)
        answer = self.responses.get(cmd, "")
        if "toybox nc" in cmd:
            assert cmd.endswith("toybox nc -w 4 127.0.0.1 18100")
            answer = self.responses["handshake"]
        if cmd.startswith("shell dumpsys package "):
            package = argv[-1]
            if package in self.versions:
                answer = f"  versionCode={self.versions[package]} minSdk=22\n"
        if cmd.startswith("install "):
            assert argv[4:6] == ["-r", "-g"]
            self.versions[PACKAGES[Path(argv[-1]).stem]] = 42
            answer = "Success\n"
        if cmd.startswith("shell settings put system screen_brightness"):
            return CommandResult(1, b"", b"SecurityException secret")
        return CommandResult(0, answer.encode(), b"")


def payload(action="provision"):
    return Payload(
        action=action,
        serial="SER123",
        model="Pixel_8",
        host_port="127.0.0.1:18100",
        timezone="America/New_York",
    )


def test_provision_versions_restrictions_and_privacy(tmp_path):
    phone = Phone()
    for name in ("ADBKeyboard", "TikTok", "YouTube"):
        path = tmp_path / f"{name}.apk"
        make_apk(path, PACKAGES[name], utf8=name != "TikTok")
        assert apk_info(path) == (PACKAGES[name], 42)
    result = provision(phone.adb, payload(), tmp_path, lambda *_: None)
    checks = {row["key"]: row for row in result["checks"]}
    assert result["status"] == "OK"
    assert checks["ADBKeyboard"]["detail"] == "same"
    assert checks["TikTok"]["detail"] == "installed"
    assert checks["YouTube"]["detail"] == "newer"
    assert checks["Instagram"]["status"] == "warn"
    assert checks["brightness"]["status"] == "skipped_oem"
    assert checks["timezone"]["status"] == "warn"
    assert checks["location"]["detail"] == "on"
    assert "secret" not in str(result)
    assert "reverse tcp:18100 tcp:18100" in phone.calls
    assert "shell ime enable com.android.adbkeyboard/.AdbIME" in phone.calls
    assert not any(
        term in " ".join(phone.calls)
        for term in ["ime set", "input ", "shell am ", "root", "setprop", "put secure"]
    )
    provision(phone.adb, payload(), tmp_path, lambda *_: None)
    assert len([cmd for cmd in phone.calls if cmd.startswith("install ")]) == 1


def test_wrong_package_and_corrupt_file(tmp_path):
    phone = Phone()
    make_apk(tmp_path / "TikTok.apk", PACKAGES["Instagram"])
    (tmp_path / "YouTube.apk").write_bytes(b"bad")
    result = provision(phone.adb, payload(), tmp_path, lambda *_: None)
    assert result["status"] == "FAILED"
    assert [row["key"] for row in result["checks"] if row["status"] == "fail"] == ["TikTok", "YouTube"]
    assert not any(cmd.startswith("install ") for cmd in phone.calls)


@pytest.mark.parametrize(
    ("cmd", "reply", "failure"),
    [
        ("get-serialno", "different", "identity"),
        ("shell getprop ro.product.model", "Other", "identity"),
        ("shell dumpsys battery", "level: 15", "battery"),
        ("shell dumpsys battery", "level: 12\ntemperature: 251", "battery"),
        ("shell dumpsys battery", "level: 55\ntemperature: 470", "battery"),
        ("shell settings get global http_proxy", "secret", "wifi_proxy"),
        ("handshake", "\x05\xff", "route"),
        ("handshake", "\x05\x00", None),
    ],
)
def test_warmup_readiness_only(tmp_path, cmd, reply, failure):
    phone = Phone()
    phone.responses[cmd] = reply
    req = Request(
        job_id="warmup_test",
        stage="publisher",
        schema_version="1.1",
        workdir=tmp_path,
        payload=payload("warmup"),
    )
    result = execute(req, lambda _: None, phone.adb)
    if failure:
        assert result["status"] == "FAILED" and result["checks"][-1] == {"key": failure, "status": "fail"}
    else:
        assert result["status"] == "OK" and "reverse tcp:18100 tcp:18100" in phone.calls
    assert "secret" not in str(result)
    assert not any(
        term in " ".join(phone.calls)
        for term in ["install ", "settings put", "shell input", "shell am", "uiautomator", "screencap"]
    )
