"""Offline unit tests for the adb_android adapter using mocked ADB & real XML trees."""

from __future__ import annotations

import json
import shlex
import subprocess
import sys
from pathlib import Path

import pytest

ADAPTER_DIR = Path(__file__).resolve().parents[1]
REPO_ROOT = ADAPTER_DIR.parents[2]
sys.path.insert(0, str(ADAPTER_DIR))

from adb_client import AdbClient, AdbError, CommandResult, validate_serial
from flow_runner import HardwarePauseError, run_publish_flow, wait_for_approval
from main import Payload, Request, execute
from screen import ActionRequiredError, Screen
from ui_tree import detect_blocker, find_target, parse_ui_tree

TIKTOK_EDITOR_XML = """<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" class="android.widget.FrameLayout" package="com.zhiliaoapp.musically" enabled="true" bounds="[0,0][1080,2400]">
    <node index="1" resource-id="com.zhiliaoapp.musically:id/btn_next" text="Next" clickable="true" enabled="true" bounds="[760,2100][1020,2240]" />
  </node>
</hierarchy>"""

TIKTOK_POST_XML = """<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" class="android.widget.FrameLayout" package="com.zhiliaoapp.musically" enabled="true" bounds="[0,0][1080,2400]">
    <node index="1" resource-id="com.zhiliaoapp.musically:id/et_desc" text="Describe your post" clickable="true" enabled="true" bounds="[40,380][760,640]" />
    <node index="2" resource-id="com.zhiliaoapp.musically:id/privacy_btn" text="Everyone can view this post" clickable="true" enabled="true" bounds="[40,900][980,980]" />
    <node index="3" text="Everyone" clickable="true" enabled="true" bounds="[40,1040][500,1110]" />
    <node index="4" resource-id="com.zhiliaoapp.musically:id/btn_draft" text="Drafts" clickable="true" enabled="true" bounds="[80,2100][460,2240]" />
    <node index="5" resource-id="com.zhiliaoapp.musically:id/btn_post" text="Post" clickable="true" enabled="true" bounds="[560,2100][1000,2240]" />
  </node>
</hierarchy>"""

CAPTCHA_XML = """<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" class="android.widget.FrameLayout" package="com.zhiliaoapp.musically" enabled="true" bounds="[0,0][1080,2400]">
    <node index="1" resource-id="com.zhiliaoapp.musically:id/captcha_title" text="Verify you are human" enabled="true" bounds="[120,600][960,720]" />
  </node>
</hierarchy>"""

LOGIN_XML = """<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" class="android.widget.FrameLayout" package="com.google.android.youtube" enabled="true" bounds="[0,0][1080,2400]">
    <node index="1" resource-id="com.google.android.youtube:id/login_btn" text="Sign in" enabled="true" bounds="[100,900][980,1020]" />
  </node>
</hierarchy>"""


class FakeAdbEnv:
    def __init__(self, battery: int = 80, temp_tenths: int = 340, xml_queue: list[str] | None = None) -> None:
        self.battery = battery
        self.temp_tenths = temp_tenths
        self.xml_queue = list(xml_queue or [TIKTOK_EDITOR_XML, TIKTOK_POST_XML, TIKTOK_POST_XML, TIKTOK_POST_XML])
        self.calls: list[list[str]] = []

    def run(self, argv: list[str], timeout: int) -> CommandResult:
        self.calls.append(argv)
        args = argv[3:] if len(argv) >= 3 and argv[1] == "-s" else argv[1:]
        joined = " ".join(args)

        if args[:2] == ["devices", "-l"]:
            out = "List of devices attached\nR58M123 device product:panther model:Pixel_7\nEMU5554 unauthorized\n"
            return CommandResult(0, out.encode(), b"")
        if args == ["shell", "getprop", "ro.product.model"]:
            return CommandResult(0, b"Pixel_7\n", b"")
        if args == ["shell", "getprop", "ro.build.version.release"]:
            return CommandResult(0, b"14\n", b"")
        if args == ["shell", "dumpsys", "battery"]:
            level = f"  level: {self.battery}\n" if self.battery >= 0 else ""
            return CommandResult(0, f"{level}  temperature: {self.temp_tenths}\n".encode(), b"")
        if args == ["shell", "dumpsys", "power"]:
            return CommandResult(0, b"mWakefulness=Awake\n", b"")
        if args == ["shell", "wm", "size"]:
            return CommandResult(0, b"Physical size: 1080x2400\n", b"")
        if args[:2] == ["exec-out", "screencap"]:
            return CommandResult(0, b"\x89PNG\r\n\x1a\nFAKEPNG", b"")
        if args[:2] == ["exec-out", "cat"]:
            xml = self.xml_queue.pop(0) if len(self.xml_queue) > 1 else self.xml_queue[0]
            return CommandResult(0, xml.encode("utf-8"), b"")
        if args[:1] == ["shell"] and "ime list" in joined:
            return CommandResult(0, b"com.google.android.inputmethod.latin/.LatinIME\ncom.android.adbkeyboard/.AdbIME\n", b"")
        if "default_input_method" in joined:
            return CommandResult(0, b"com.google.android.inputmethod.latin/.LatinIME\n", b"")
        if "ADB_INPUT_B64" in joined:  # the real keyboard reports result=0 as well
            return CommandResult(0, b"Broadcasting: Intent { act=ADB_INPUT_B64 }\nBroadcast completed: result=0\n", b"")
        return CommandResult(0, b"OK\n", b"")


def test_scan_devices_and_serial_validation():
    fake = FakeAdbEnv(battery=76, temp_tenths=325)
    client = AdbClient("adb", run_fn=fake.run)
    res = execute(
        Request(job_id="scan_1", stage="publisher", schema_version="1.1", workdir=ADAPTER_DIR, payload=Payload(action="scan")),
        lambda _: None,
        adb=client,
    )
    devs = res["devices"]
    assert len(devs) == 2
    assert devs[0]["serial"] == "R58M123"
    assert devs[0]["battery_pct"] == 76
    assert devs[0]["temperature_c"] == 32.5
    assert devs[1]["state"] == "unauthorized"
    with pytest.raises(AdbError):
        validate_serial("--help")


@pytest.mark.parametrize("battery,temp_tenths,frag", [(12, 330, "Низький заряд"), (85, 445, "Перегрів"), (-1, 330, "не передав")])
def test_hardware_guard_blocks_before_push(tmp_path: Path, battery: int, temp_tenths: int, frag: str):
    vid = tmp_path / "clip.mp4"
    vid.write_bytes(b"mp4bytes")
    fake = FakeAdbEnv(battery=battery, temp_tenths=temp_tenths)
    client = AdbClient("adb", run_fn=fake.run)

    with pytest.raises(HardwarePauseError) as exc:
        run_publish_flow(
            client,
            job_id="pub_1",
            workdir=tmp_path,
            serial="R58M123",
            platform="tiktok",
            app_package="com.zhiliaoapp.musically",
            visibility="draft",
            video_path=vid,
            title="Hook",
            description="Cap",
            profiles_dir=REPO_ROOT / "config" / "android_profiles",
            logs_dir=tmp_path / "logs",
            emit=lambda *_: None,
            sleep_fn=lambda *_: None,
        )
    assert frag in exc.value.reason
    assert not any("push" in c for c in fake.calls)


def test_ui_tree_matching_cyrillic_and_dtd_guard():
    with pytest.raises(ValueError):
        parse_ui_tree("<!DOCTYPE foo><hierarchy/>")
    nodes = parse_ui_tree(TIKTOK_POST_XML)
    assert detect_blocker(nodes) is None
    assert find_target(nodes, {"any_of": [{"resource_id_regex": "btn_post"}]}, (1080, 2400))[:2] == (780, 2170)
    selector = {"any_of": [{"text": "Nope"}], "fallback_pct": {"x_pct": 50, "y_pct": 50}}
    assert find_target(nodes, selector, (1080, 2400), critical=True) is None
    selector = {"any_of": [{"text": "Post"}]}
    assert find_target(nodes + nodes, selector, (1080, 2400), critical=True) is None

    fake = FakeAdbEnv()
    client = AdbClient("adb", run_fn=fake.run, sleep_fn=lambda _: None)
    client.input_text_safe("R58M123", "Привіт світ 🔥 #тест")
    sent = [" ".join(c) for c in fake.calls]
    assert sum("ADB_INPUT_B64" in c for c in sent) == 1 and not any("clipboard" in c for c in sent)
    assert sent[-1].endswith("ime set com.google.android.inputmethod.latin/.LatinIME")


@pytest.mark.parametrize("text", ["#shorts don't; $(reboot)", "a & b | c > d `e`", 'say "hi"'])
def test_ascii_text_stays_one_shell_argument(text: str):
    fake = FakeAdbEnv()
    AdbClient("adb", run_fn=fake.run).input_text_safe("R58M123", text)
    assert shlex.split(fake.calls[-1][-1]) == ["input", "text", text.replace(" ", "%s")]


def test_approval_times_out(tmp_path):
    with pytest.raises(ActionRequiredError, match="commit point"):
        wait_for_approval(tmp_path, 0.1)


def test_publish_tiktok_draft_push_media_scan_and_cleanup(tmp_path: Path):
    vid = tmp_path / "video.mp4"
    vid.write_bytes(b"mp4data")
    saved = TIKTOK_POST_XML.replace('text="Drafts"', 'text="Saved to drafts"')
    typed = TIKTOK_POST_XML.replace("Describe your post", "Привіт #shorts")
    fake = FakeAdbEnv(xml_queue=[TIKTOK_EDITOR_XML, TIKTOK_POST_XML, typed, typed, saved])
    client = AdbClient("adb", run_fn=fake.run, sleep_fn=lambda _: None)
    events: list[str] = []
    children = []

    def on_emit(label: str, pct: float) -> None:
        events.append(label)
        if label == "publish_commit":
            # A separate process acknowledges only after the event, as the Go parent does.
            children.append(subprocess.Popen(
                [sys.executable, "-c", "import time, pathlib; time.sleep(.25); pathlib.Path('approved').touch()"],
                cwd=tmp_path,
            ))

    res = run_publish_flow(
        client,
        job_id="pub_ok",
        workdir=tmp_path,
        serial="R58M123",
        platform="tiktok",
        app_package="com.zhiliaoapp.musically",
        visibility="draft",
        video_path=vid,
        title="Test Hook",
        description="Привіт #shorts",
        profiles_dir=REPO_ROOT / "config" / "android_profiles",
        logs_dir=tmp_path / "logs",
        emit=on_emit,
        sleep_fn=lambda *_: None,
    )
    assert res["status"] == "DRAFT_UPLOADED"
    assert "publish_commit" in events
    assert len(children) == 1 and children[0].wait(timeout=5) == 0
    joined = [" ".join(c) for c in fake.calls]
    assert any("push " in s and "/sdcard/Movies/Farm/farm_pub_ok.mp4" in s for s in joined)
    assert sum("MEDIA_SCANNER_SCAN_FILE" in s for s in joined) == 2
    assert any("rm -f /sdcard/Movies/Farm/farm_pub_ok.mp4" in s for s in joined)


@pytest.mark.parametrize("bad_xml", [CAPTCHA_XML, LOGIN_XML])
def test_circuit_breaker_skips_sensitive_artifacts_and_cleans_phone(tmp_path: Path, bad_xml: str):
    vid = tmp_path / "video.mp4"
    vid.write_bytes(b"mp4data")
    fake = FakeAdbEnv(xml_queue=[bad_xml])
    client = AdbClient("adb", run_fn=fake.run)

    with pytest.raises(ActionRequiredError) as exc:
        run_publish_flow(
            client,
            job_id="pub_blk",
            workdir=tmp_path,
            serial="R58M123",
            platform="tiktok",
            app_package="com.zhiliaoapp.musically",
            visibility="public",
            video_path=vid,
            title="Hook",
            description="Cap",
            profiles_dir=REPO_ROOT / "config" / "android_profiles",
            logs_dir=tmp_path / "logs" / "devices",
            emit=lambda *_: None,
            sleep_fn=lambda *_: None,
        )
    assert not exc.value.screenshot and not exc.value.xml_path
    assert not list(tmp_path.rglob("*.png")) and not list(tmp_path.rglob("*.xml"))
    assert any("rm -f /sdcard/Movies/Farm/farm_pub_blk.mp4" in " ".join(c) for c in fake.calls)


@pytest.mark.parametrize("visibility", ["public", "private"])
def test_missing_visibility_never_commits(tmp_path, visibility):
    vid = tmp_path / "clip.mp4"
    vid.touch()
    xml = TIKTOK_POST_XML.replace('text="Everyone"', 'text="Other"').replace("Describe your post", "Describe your post. Test")
    fake = FakeAdbEnv(xml_queue=[TIKTOK_EDITOR_XML, xml])
    events = []
    with pytest.raises(ActionRequiredError, match="visibility"):
        run_publish_flow(
            AdbClient("adb", run_fn=fake.run), job_id="pub_missing", workdir=tmp_path, serial="R58M123",
            platform="tiktok", app_package="com.zhiliaoapp.musically", visibility=visibility, video_path=vid,
            title="Demo", description="Test", profiles_dir=REPO_ROOT / "config" / "android_profiles",
            logs_dir=tmp_path / "logs", emit=lambda step, _: events.append(step), sleep_fn=lambda _: None,
        )
    assert "publish_commit" not in events
    assert not any("tap 780 2170" in " ".join(c) for c in fake.calls)


def test_dump_ui_calibration_and_profile_json_files(tmp_path: Path):
    fake = FakeAdbEnv()
    client = AdbClient("adb", run_fn=fake.run)
    logs_dir = tmp_path / "logs" / "devices"
    res = execute(
        Request(
            job_id="dump_1",
            stage="publisher",
            schema_version="1.1",
            workdir=tmp_path,
            payload=Payload(action="dump_ui", serial="R58M123", logs_dir=str(logs_dir)),
        ),
        lambda _: None,
        adb=client,
    )
    assert res["status"] == "OK"
    assert Path(res["screenshot"]).is_file()
    assert Path(res["xml_path"]).is_file()
    for p in ("tiktok", "youtube", "instagram"):
        data = json.loads((REPO_ROOT / "config" / "android_profiles" / f"{p}_default.json").read_text(encoding="utf-8"))
        assert data["platform"] == p and len(data["steps"]) >= 6
        assert "fallback_pct" not in json.dumps(data)
        for step in data["steps"]:
            if step["action"] in {"select_visibility", "wait_for"} or "for_visibility" in step:
                assert not step.get("optional")
            if step["action"] == "select_visibility":
                assert {k for k, v in step["selectors"].items() if v} == set(step["confirm_selectors"])


def test_cyrillic_input_refuses_silent_ascii_drop():
    def failing_utf8(cmd: list[str], _timeout: int) -> CommandResult:
        joined = " ".join(cmd)
        if "clipper.set" in joined:
            return CommandResult(0, b"Broadcast completed: result=0", b"")
        if "clipboard" in joined:
            return CommandResult(0, b"No shell command implementation.", b"")
        return CommandResult(1, b"", b"unsupported")

    client = AdbClient("adb", run_fn=failing_utf8)
    with pytest.raises(AdbError, match="UTF-8"):
        client.input_text_safe("R58M123", "Привіт світ")


def test_own_mentions_do_not_count_as_another_profile(tmp_path: Path):
    xml = TIKTOK_POST_XML.replace("Describe your post", "thanks @friend")
    adb = AdbClient("adb", run_fn=FakeAdbEnv(xml_queue=[xml]).run)
    screen = Screen(adb, "R58M123", tmp_path, (1080, 2400), lambda _: None, handle="@owner", own_text="thanks @friend")
    screen.read("caption")
    assert not screen.profile_seen
    screen.own_text = ""
    with pytest.raises(ActionRequiredError, match="friend"):
        screen.read("caption")


def test_active_profile_mismatch_trips_breaker_before_commit(tmp_path: Path):
    vid = tmp_path / "clip.mp4"
    vid.write_bytes(b"mp4")
    wrong_profile_xml = TIKTOK_EDITOR_XML.replace('text="Next"', 'text="Next" content-desc="@other_account"')
    fake = FakeAdbEnv(xml_queue=[wrong_profile_xml])
    events: list[str] = []
    with pytest.raises(ActionRequiredError, match="other_account"):
        run_publish_flow(
            AdbClient("adb", run_fn=fake.run),
            job_id="pub_mismatch",
            workdir=tmp_path,
            serial="R58M123",
            platform="tiktok",
            app_package="com.zhiliaoapp.musically",
            visibility="draft",
            video_path=vid,
            title="Hook",
            description="Cap",
            expected_handle="@expected_owner",
            profiles_dir=REPO_ROOT / "config" / "android_profiles",
            logs_dir=tmp_path / "logs",
            emit=lambda step, _: events.append(step),
            sleep_fn=lambda _: None,
        )
    assert "publish_commit" not in events
