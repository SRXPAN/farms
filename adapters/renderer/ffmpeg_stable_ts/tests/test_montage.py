"""Offline filter checks use only FFmpeg's test pattern and non-musical noise."""
import hashlib
import json
import shutil
import subprocess
import sys
from pathlib import Path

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
