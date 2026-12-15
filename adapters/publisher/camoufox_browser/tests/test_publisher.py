import json
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import MagicMock

import pytest

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

import browser
import main
import tiktok
import youtube
from studio.selectors import TT, YT


@pytest.mark.parametrize("visibility", ["private", "unlisted", "public"])
def test_youtube(visibility):
    ui = MagicMock()
    ui.find.return_value.get_attribute.side_effect = lambda name: (
        "true" if name == "aria-checked" else "https://youtu.be/abcd1234XYZ"
    )
    ui.submit.side_effect = lambda _, verify: verify()
    p = SimpleNamespace(expected_handle="@demo", video="a.mp4", title="Example", description="#shorts", visibility=visibility)
    assert youtube.upload(ui, p)["published_url"].endswith("/shorts/abcd1234XYZ")
    ui.click.assert_any_call(YT["audience"])
    assert visibility.upper() in ui.click.call_args.args[0]
    assert ui.submit.call_args.args[0] == YT["done"]
    ui.find.return_value.get_attribute.side_effect = ["true", "https://youtu.be/abcd1234XYZ", "false"]
    with pytest.raises(browser.ActionRequired):
        youtube.upload(ui, p)


@pytest.mark.parametrize("visibility", ["private", "draft", "public"])
def test_tiktok(visibility):
    ui = MagicMock()
    ui.submit.side_effect = lambda _, verify: verify()
    ui.find.return_value.inner_text.return_value = "Everyone" if visibility == "public" else "Only you"
    ui.find.return_value.get_attribute.return_value = "https://www.tiktok.com/@demo/video/123?x=1"
    p = SimpleNamespace(expected_handle="@demo", video="a.mp4", description="Test #short", visibility=visibility)
    result = tiktok.upload(ui, p)
    ui.submit.assert_called_once()
    if visibility == "draft":
        assert result == {"status": "DRAFT_UPLOADED"}
        assert ui.submit.call_args.args[0] == TT["draft"]
    else:
        assert result == {"status": "PUBLISHED", "published_url": "https://www.tiktok.com/@demo/video/123"}
        assert ui.submit.call_args.args[0] == TT["post"]
        ui.find.return_value.inner_text.return_value = "Unknown"
        with pytest.raises(browser.ActionRequired):
            tiktok.upload(ui, p)


@pytest.mark.parametrize(
    "url,challenge", [("https://accounts.google.com/login", False), ("https://studio.youtube.com/", True)]
)
def test_breaker(tmp_path, monkeypatch, url, challenge):
    launch = MagicMock()
    page = launch.return_value.__enter__.return_value.new_page.return_value
    page.url = url
    page.locator.return_value.first.is_visible.return_value = challenge
    page.screenshot.side_effect = lambda **kw: Path(kw["path"]).write_bytes(b"png")
    monkeypatch.setattr(browser, "launch", launch)
    shot = tmp_path / "pub.png"
    video = tmp_path / "a.mp4"
    video.touch()
    req = main.Request(
        job_id="pub_1",
        stage="publisher",
        schema_version="1.1",
        workdir=tmp_path,
        payload=main.Payload(
            expected_handle="@demo", action="publish", platform="youtube", profile=str(tmp_path), video=str(video), screenshot=str(shot)
        ),
    )
    events = []
    assert main.execute(req, events.append) == {
        "status": "ACTION_REQUIRED", "screenshot": "",
        "error_code": "CAPTCHA" if challenge else "AUTH_EXPIRED",
    }
    assert not shot.exists()  # Never persist a login form or a challenge.
    assert not list(tmp_path.glob("*.part"))
    launch.return_value.__exit__.assert_called_once()
    assert [e["step_label"] for e in events] == ["Camoufox"]


@pytest.mark.parametrize("module,platform", [(tiktok, "tiktok"), (youtube, "youtube")])
def test_wrong_profile_never_receives_file(module, platform, tmp_path):
    page = MagicMock()
    page.url = browser.SITES[platform]
    page.locator.return_value.first.is_visible.return_value = True
    page.locator.return_value.count.return_value = 1
    ui = browser.Studio(page, platform, MagicMock(), tmp_path)
    ui.check = MagicMock()
    identity = page.locator.return_value.first
    identity.get_attribute.return_value = ""
    identity.inner_text.return_value = "@another"
    with pytest.raises(browser.ActionRequired, match="ACCOUNT_MISMATCH"):
        module.upload(ui, SimpleNamespace(expected_handle="@demo", video="test.mp4"))
    identity.set_input_files.assert_not_called()
    identity.inner_text.return_value = "@Demo"
    ui.verify_account("@demo")


def test_failure_codes(tmp_path):
    page = MagicMock()
    page.url = browser.SITES["youtube"]
    page.locator.return_value.first.is_visible.return_value = False
    page.locator.return_value.get_attribute.return_value = "de-DE"
    with pytest.raises(browser.ActionRequired, match="LOCALE_MISMATCH"):
        browser.Studio(page, "youtube", None, tmp_path).check()
    assert browser.failure(Exception("ERR_PROXY_CONNECTION_FAILED with credentials")) == "PROXY_ERROR"
    assert browser.failure(browser.ActionRequired()) == "SELECTOR_CHANGED"


def test_proxy_and_jsonl():
    proxy = "http://test:p%40ss@host:8080"
    assert browser.proxy_options(proxy) == {
        "proxy": {"server": "http://host:8080", "username": "test", "password": "p@ss"}
    }
    p = subprocess.run(
        [sys.executable, str(ROOT / "main.py")],
        input=json.dumps({"payload": {"proxy": proxy}}),
        text=True,
        capture_output=True,
        check=False,
    )
    assert p.returncode == 1
    assert "p%40ss" not in p.stdout + p.stderr
    assert json.loads(p.stdout)["error_reason"] == "ACTION_REQUIRED"


def test_submit_waits_for_commit(tmp_path):
    page = MagicMock()
    page.url = "https://studio.youtube.com/channel/UC1234567890123456789012"
    page.locator.return_value.first.is_visible.return_value = False
    page.locator.return_value.get_attribute.return_value = "en"

    def emit(label, pct):
        assert label == "publish_commit"
        page.locator.return_value.first.click.assert_not_called()
        (tmp_path / "approved").touch()

    ui = browser.Studio(page, "youtube", emit, tmp_path)
    button = MagicMock()
    ui.find = MagicMock(return_value=button)
    verify = MagicMock()
    ui.submit("submit", verify)
    assert verify.call_count == 2
    button.click.assert_called_once()


def test_manual_login(tmp_path, monkeypatch):
    launch = MagicMock()
    page = launch.return_value.__enter__.return_value.new_page.return_value
    page.url = "https://studio.youtube.com/channel/UC1234567890123456789012"
    page.locator.side_effect = lambda selector: SimpleNamespace(
        first=SimpleNamespace(is_visible=lambda: selector == YT["session"]), get_attribute=lambda _: "en"
    )
    monkeypatch.setattr(browser, "launch", launch)
    req = main.Request(
        job_id="acc_1",
        stage="publisher",
        schema_version="1.1",
        workdir=tmp_path,
        payload=main.Payload(
            expected_handle="UC1234567890123456789012", action="login", platform="youtube", profile=str(tmp_path), screenshot=str(tmp_path / "shot.png")
        ),
    )
    assert main.execute(req, lambda _: None) == {"status": "ACTIVE"}
    launch.assert_called_once_with(str(tmp_path), "")
    launch.return_value.__exit__.assert_called_once()
