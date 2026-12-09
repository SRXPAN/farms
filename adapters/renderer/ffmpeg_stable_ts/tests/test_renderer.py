from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import ass_builder
import main as adapter


def test_ass_safe_zones_and_karaoke() -> None:
    transcript = {
        "segments": [
            {
                "start_ms": 10000,
                "end_ms": 12500,
                "text": "Тестовий {рядок}",
                "words": [
                    {"start_ms": 10000, "end_ms": 11000, "word": "Тестовий"},
                    {"start_ms": 11000, "end_ms": 12500, "word": "{рядок}"},
                ],
            }
        ]
    }
    ass = ass_builder.build_ass(transcript, clip_offset_ms=10000, clip_duration_sec=16.0, hook_text="Головний хук")
    assert "PlayResX: 1080" in ass and "PlayResY: 1920" in ass
    assert ",120,170,500,1" in ass  # Safe Zone bottom >= 25% (480) and right >= 15% (162)
    assert ",120,170,300,1" in ass  # Safe Zone top >= 15% (288)
    assert r"{\kf100}Тестовий" in ass
    assert "(рядок)" in ass
    assert "Hook,,0,0,0,,Головний хук" in ass


def test_rejects_hdr_bt2020_input(monkeypatch, tmp_path: Path) -> None:
    vid = tmp_path / "hdr.mp4"
    vid.write_bytes(b"stub")

    def fake_run(cmd, **kw):
        if cmd[0] == "ffprobe":
            return subprocess.CompletedProcess(
                cmd,
                0,
                stdout=json.dumps({
                    "streams": [
                        {"codec_type": "video", "color_transfer": "smpte2084", "color_primaries": "bt2020"},
                        {"codec_type": "audio"},
                    ],
                    "format": {"duration": "20.0"},
                }),
                stderr="",
            )
        return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(adapter.AdapterRequest(
        job_id="var_hdr",
        stage="renderer",
        schema_version="1.1",
        workdir=str(tmp_path / "out"),
        payload={"input_video": str(vid)},
    ))
    assert res.ok is False and res.error_code == "INVALID_MEDIA"
    assert "HDR" in (res.error_reason or "")


def test_encoder_auto_fallback_to_libx264(monkeypatch, tmp_path: Path) -> None:
    vid = tmp_path / "in.mp4"
    vid.write_bytes(b"stub")
    calls: list[list[str]] = []

    def fake_run(cmd, **kw):
        calls.append(cmd)
        if cmd[0] == "ffprobe":
            return subprocess.CompletedProcess(
                cmd,
                0,
                stdout=json.dumps({
                    "streams": [{"codec_type": "video"}, {"codec_type": "audio"}],
                    "format": {"duration": "18.0"},
                }),
                stderr="",
            )
        if cmd[0] == "ffmpeg" and "-c:v" in cmd:
            enc = cmd[cmd.index("-c:v") + 1]
            if enc == "h264_nvenc":
                return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="nvenc unavailable")
            Path(cmd[-1]).write_bytes(b"rendered-mp4")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")
        if cmd[0] == "ffmpeg" and "-frames:v" in cmd:
            Path(cmd[-1]).write_bytes(b"jpg-bytes")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(adapter.AdapterRequest(
        job_id="var_fb",
        stage="renderer",
        schema_version="1.1",
        workdir=str(tmp_path / "out"),
        payload={"input_video": str(vid), "ffmpeg_encoder": "auto", "detected_encoder": "h264_nvenc"},
    ))
    assert res.ok is True and res.data is not None
    assert res.data["encoder_used"] == "libx264"
    assert Path(res.data["video_path"]).exists()
    assert Path(res.data["cover_path"]).exists()


def test_real_ffmpeg_libass_9x16_render(monkeypatch, tmp_path: Path) -> None:
    project_root = Path(__file__).resolve().parents[4]
    bundled_ffmpeg = project_root / "tools" / "ffmpeg" / "ffmpeg.exe"
    if bundled_ffmpeg.is_file():
        monkeypatch.setenv("PATH", str(bundled_ffmpeg.parent) + os.pathsep + os.environ.get("PATH", ""))
    if not shutil.which("ffmpeg") or not shutil.which("ffprobe"):
        return

    src_vid = tmp_path / "donor_16x9.mp4"
    synth = subprocess.run(
        [
            "ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
            "-f", "lavfi", "-i", "testsrc=size=1280x720:rate=30",
            "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
            "-t", "16", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
            "-c:a", "aac", str(src_vid),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert synth.returncode == 0, synth.stderr

    out_dir = tmp_path / "render_out"
    res = adapter.process_request(adapter.AdapterRequest(
        job_id="var_real_render",
        stage="renderer",
        schema_version="1.1",
        workdir=str(out_dir),
        payload={
            "input_video": str(src_vid),
            "project_root": str(project_root),
            "ffmpeg_encoder": "libx264",
            "hook_text": "Тестовий хук у Safe Zone",
            "transcript": {
                "segments": [
                    {
                        "start_ms": 500,
                        "end_ms": 4000,
                        "text": "Це реальний тест рендеру субтитрів",
                        "words": [
                            {"start_ms": 500, "end_ms": 1200, "word": "Це"},
                            {"start_ms": 1200, "end_ms": 2200, "word": "реальний"},
                            {"start_ms": 2200, "end_ms": 3100, "word": "тест"},
                            {"start_ms": 3100, "end_ms": 4000, "word": "рендеру"},
                        ],
                    }
                ]
            },
        },
    ))
    assert res.ok is True, res.error_reason
    video_mp4 = Path(res.data["video_path"])
    assert video_mp4.is_file() and video_mp4.stat().st_size > 10_000
    assert Path(res.data["cover_path"]).is_file()

    probe = subprocess.run(
        ["ffprobe", "-v", "quiet", "-print_format", "json", "-show_streams", str(video_mp4)],
        capture_output=True,
        text=True,
        check=True,
    )
    streams = json.loads(probe.stdout)["streams"]
    v = next(s for s in streams if s["codec_type"] == "video")
    a = next(s for s in streams if s["codec_type"] == "audio")
    assert v["width"] == 1080 and v["height"] == 1920
    assert a["codec_name"] == "aac"
