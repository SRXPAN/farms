"""Offline filter checks use only FFmpeg's test pattern and non-musical noise."""
import hashlib
import json
import shutil
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import multi_scene as ms


def test_replaced_asset_is_not_mixed(tmp_path):
    src = tmp_path / "data/assets/sfx/file.wav"
    src.parent.mkdir(parents=True)
    src.write_bytes(b"fixture")
    p = {"sfx_path": str(src), "sfx_sha256": hashlib.sha256(src.read_bytes()).hexdigest()}
    assert Path(ms.checked_copy(p, "sfx", tmp_path, tmp_path)).read_bytes() == b"fixture"
    src.write_bytes(b"changed")
    folder = tmp_path / "now"
    folder.mkdir()
    with pytest.raises(ValueError):
        ms.checked_copy(p, "sfx", tmp_path, folder)


@pytest.mark.skipif(not shutil.which("ffmpeg"), reason="ffmpeg required")
def test_mixed_montage_does_not_drop_frames(tmp_path):
    def run(*cmd):
        return subprocess.run(cmd, check=True, cwd=tmp_path, capture_output=True, timeout=60).stdout

    run("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=1", "-an", "input.mp4")
    run("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anoisesrc=d=2:a=0.1:r=48000", "test.wav")
    (tmp_path / "test.ass").write_text(ms.build_ass({"segments": []}, 0, 2), encoding="utf-8")
    scenes = [{"shot_path": "input.mp4", "duration_ms": 500, "frames": 15} for _ in range(4)]
    cmd = ms.build_command(scenes, "test.wav", "test.wav", "test.ass", "libx264", Path("test.mp4"), "test.wav")
    graph = cmd[cmd.index("-filter_complex") + 1]
    assert "adelay=500" in graph and "sidechaincompress" in graph and "zoompan=z='1.08-" in graph
    run(*cmd)
    streams = json.loads(run("ffprobe", "-v", "error", "-show_streams", "-of", "json", "test.mp4"))["streams"]
    assert len(streams) == 2 and int(streams[0]["nb_frames"]) == 60
    assert abs(float(streams[1]["duration"]) - 2) < 0.06


def test_subtitles_of_another_drive_are_staged_inside_the_project(monkeypatch, tmp_path):
    project, work = tmp_path / "project", tmp_path / "work"
    for folder in (project, work):
        folder.mkdir()
    subs = work / "subs.ass"
    subs.write_text("[Script Info]", encoding="utf-8")
    assert ms.relative_subs(subs, "", tmp_path, "job") == ("work/subs.ass", None)

    def other_drive(*_):
        raise ValueError("path is on mount 'D:', start on mount 'C:'")

    monkeypatch.setattr(ms.os.path, "relpath", other_drive)
    rel, staged = ms.relative_subs(subs, "Субтитри", project, "src_top_1")
    assert staged is not None and (project / rel) == staged and ":" not in rel and "\\" not in rel
    assert staged.read_text(encoding="utf-8") == "Субтитри"


@pytest.mark.parametrize("fails", [False, True])
def test_staged_subtitles_are_removed_after_the_render(monkeypatch, tmp_path, fails):
    staged = tmp_path / "temp" / "_subs_x.ass"
    staged.parent.mkdir()
    staged.write_text("x", encoding="utf-8")
    for name in ("shot.mp4", "voice.wav"):
        (tmp_path / name).write_bytes(b"x")
    (tmp_path / "words.json").write_text("[]", encoding="utf-8")
    monkeypatch.setattr(ms, "relative_subs", lambda *a: ("temp/_subs_x.ass", staged))

    def montage(*args):
        assert staged.exists() and args[-2] == "temp/_subs_x.ass" and args[-1][0]["count"] == 0
        if fails:
            raise RuntimeError("ffmpeg")
        return "done"

    monkeypatch.setattr(ms, "_montage", montage)
    req = SimpleNamespace(job_id="x", payload={"scenes": [{"shot_path": str(tmp_path / "shot.mp4"), "duration_ms": 1000}],
                                               "audio_path": str(tmp_path / "voice.wav"), "words_path": str(tmp_path / "words.json")})
    helpers = SimpleNamespace(atomic_finalize=lambda part, final: part.replace(final))
    if fails:
        with pytest.raises(RuntimeError):
            ms.render(req, tmp_path, tmp_path, ["libx264"], helpers)
    else:
        assert ms.render(req, tmp_path, tmp_path, ["libx264"], helpers) == "done"
    assert not staged.exists()


def test_labels_follow_the_scenes():
    scenes = [{"duration_ms": 2000, "note": "Ілюстрація"}, {"duration_ms": 1000, "note": "Ілюстрація"},
              {"duration_ms": 1000}, {"duration_ms": 1500, "note": "Архів, 1912"}]
    notes = ms.scene_notes(scenes)
    assert notes == [(0, 3000, "Ілюстрація"), (4000, 5500, "Архів, 1912")]
    ass = ms.build_ass({"segments": []}, 0, 5.5, notes=notes)
    assert "Style: Note," in ass and "Dialogue: 2,0:00:04.00,0:00:05.50,Note,,0,0,0,,Архів, 1912" in ass
    assert "Note" not in ms.build_ass({"segments": []}, 0, 5.5)
