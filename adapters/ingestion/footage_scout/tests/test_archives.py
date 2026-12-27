from __future__ import annotations

import sys
import urllib.parse
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from test_footage_scout import _ffmpeg_on_path

import archives
import main as adapter
import shots
import stocks


def page(n: int, licence: str = "CC BY 4.0", **info: object) -> dict:
    meta = {"LicenseShortName": licence, "LicenseUrl": "https://creativecommons.org/licenses/by/4.0/",
            "Artist": '<a href="//x">Ann &amp; Co</a>', "DateTimeOriginal": "1912-04-02"}
    meta.update(info.pop("meta", {}))  # type: ignore[arg-type]
    base = {"url": f"https://upload.wikimedia.org/{n}.webm", "size": 5000, "duration": 12.0, "width": 1920, "mime": "image/jpeg",
            "descriptionurl": f"https://commons.wikimedia.org/wiki/File:{n}.webm", "extmetadata": {k: {"value": v} for k, v in meta.items()}}
    return {"pageid": n, "index": n, "title": f"File:Ship {n}.webm", "videoinfo": [{**base, **info}]}


def answer(*pages: dict):
    return lambda _url: {"query": {"pages": list(pages)}}


def test_every_file_is_checked_by_its_own_terms() -> None:
    pages = [page(1), page(2, "CC BY-NC 4.0"), page(3, "CC BY-ND 2.0"), page(4, "Fair use"), page(5, ""), page(6, "Public domain"),
             page(7, meta={"Restrictions": "personality"}), page(8, url="https://evil.example/8.webm"), page(9, duration=5000.0), page(10, "CC BY-SA 4.0")]
    got = archives.search("Titanic 1912", 10, 1080, {"https://commons.wikimedia.org/wiki/File:6.webm"}, fetch=answer(*pages))
    assert [c["id"] for c in got] == ["commons_1", "commons_10"]  # BY-SA is reported as it is, the core decides
    assert got[0]["author"] == "Ann & Co" and got[0]["taken_at"] == "1912-04-02" and got[0]["title"] == "Ship 1"
    assert got[0]["license_terms"] == "CC BY 4.0 · https://creativecommons.org/licenses/by/4.0/"


def test_a_ready_version_is_taken_before_a_huge_original() -> None:
    ready = [{"src": "https://upload.wikimedia.org/t/720.webm", "height": 720, "type": "video/webm"},
             {"src": "https://upload.wikimedia.org/t/2160.webm", "height": 2160, "type": "video/webm"},
             {"src": "http://upload.wikimedia.org/t/1080.webm", "height": 1080, "type": "video/webm"}]
    got = archives.search("ship", 1, 1080, set(), fetch=answer(page(1, size=9 << 30, derivatives=ready)))
    assert got[0]["download_url"].endswith("/720.webm")
    assert archives.search("ship", 1, 1080, set(), fetch=answer(page(1, size=9 << 30))) == []


def test_each_picture_gets_a_turn_and_one_broken_source_stops_nobody(monkeypatch: pytest.MonkeyPatch) -> None:
    asked: list[tuple[str, str]] = []

    def commons(query: str, _n: int, _h: int, seen: set[str], still: bool = False) -> list[dict]:
        asked.append(("still" if still else "video", query))
        url = f"https://commons.wikimedia.org/{query}"
        return [] if still or query == "lost" or url in seen else [{"url": url, "source": "commons"}]

    def broken(*_args: object) -> list[dict]:
        asked.append(("pexels", ""))
        raise OSError("key px-1 leaked")

    monkeypatch.setattr(archives, "search", commons)
    monkeypatch.setattr(stocks, "search_pexels", broken)
    payload = {"sources": ["commons", "pexels", "pixabay"], "pexels_api_key": "px-1"}
    got, warnings = archives.targeted(payload, ["bridge", "lost", "notice"], 1080, set(), 5)
    assert [c["query"] for c in got] == ["bridge", "notice"] and warnings == ["pexels: OSError"]
    assert asked.count(("pexels", "")) == 1  # nobody waits for a dead source again
    assert archives.targeted(payload, ["a", "b", "c"], 1080, set(), 2)[0][-1]["query"] == "b"


def test_scenes_never_reach_the_video_site_without_permission(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    monkeypatch.setattr(stocks, "_fetch_json", answer())
    monkeypatch.setattr(adapter.scout, "run_ytdlp", lambda *_a, **_k: pytest.fail("searched the video site"))
    req = adapter.AdapterRequest(job_id="t", stage="ingestion", schema_version="1.1", workdir=str(tmp_path / "w"),
                                 payload={"query": "Titanic", "targets": ["ocean liner"], "sources": ["commons"],
                                          "shots_dir": str(tmp_path / "s"), "project_root": str(tmp_path)})
    res = adapter.process_request(req)
    assert not res.ok and res.error_code == "INVALID_MEDIA"


def test_photo_becomes_a_moving_shot(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    if not _ffmpeg_on_path(monkeypatch):
        pytest.skip("no ffmpeg")
    photo = tmp_path / "p.img"
    assert shots.ffmpeg(["-f", "lavfi", "-i", "testsrc=s=1200x900", "-frames:v", "1", "-f", "image2", "-c:v", "mjpeg", str(photo)]).returncode == 0
    clip = tmp_path / "raw.mp4"
    assert shots.still_clip(photo, 2.4, clip) and abs(shots.probe_duration(clip) - 2.4) < 0.1


def test_search_words_cannot_change_the_request() -> None:
    urls: list[str] = []
    archives.search('ship" | insource:/x/', 1, 1080, set(), fetch=lambda u: urls.append(u) or {})
    query = urllib.parse.parse_qs(urllib.parse.urlsplit(urls[0]).query)
    assert query["gsrsearch"] == ["ship insource x filetype:video"]
