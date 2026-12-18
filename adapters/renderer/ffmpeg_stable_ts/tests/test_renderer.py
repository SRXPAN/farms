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


def test_render_window_for_padded_cut_section() -> None:
    """Regression (audit B2): a yt-dlp cut file starts pad_ms before the clip on the source timeline."""
    import timeline

    payload = {"start_ms": 30_000, "end_ms": 60_000, "input_offset_ms": 29_000, "clip_offset_ms": 30_000}
    trim, sub_offset, dur = timeline.compute_render_window(payload, probed_dur=32.0)
    assert trim == ["-ss", "1.000", "-t", "30.000"]  # skip the 1 s pad, never render it
    assert sub_offset == 30_000  # subtitles are relative to the clip start, not the padded file
    assert dur == 30.0  # exact clip length -> a 60 s clip can no longer become 62 s

    full = timeline.compute_render_window({"start_ms": 30_000, "end_ms": 45_000}, probed_dur=600.0)
    assert full == (["-ss", "30.000", "-t", "15.000"], 30_000, 15.0)  # full donor: offset 0

    clamped = timeline.compute_render_window(
        {"start_ms": 400, "end_ms": 20_400, "input_offset_ms": 0}, probed_dur=21.4
    )
    assert clamped[0] == ["-ss", "0.400", "-t", "20.000"]


def test_padded_cut_section_subtitles_align_with_speech() -> None:
    """A word spoken at source 30.5 s must be shown at 0.5 s in the output, not 1.5 s or -0.5 s."""
    transcript = {
        "segments": [
            {
                "start_ms": 30_500,
                "end_ms": 31_500,
                "text": "Привіт",
                "words": [{"start_ms": 30_500, "end_ms": 31_500, "word": "Привіт"}],
            }
        ]
    }
    ass = ass_builder.build_ass(transcript, clip_offset_ms=30_000, clip_duration_sec=30.0)
    assert "Dialogue: 0,0:00:00.50,0:00:01.50,Default" in ass


def test_real_ffmpeg_padded_cut_section_has_exact_duration(monkeypatch, tmp_path: Path) -> None:
    project_root = Path(__file__).resolve().parents[4]
    bundled_ffmpeg = project_root / "tools" / "ffmpeg" / "ffmpeg.exe"
    if bundled_ffmpeg.is_file():
        monkeypatch.setenv("PATH", str(bundled_ffmpeg.parent) + os.pathsep + os.environ.get("PATH", ""))
    if not shutil.which("ffmpeg") or not shutil.which("ffprobe"):
        return

    # Simulates yt-dlp cut_section output for clip [30 s..50 s] with pad 1 s: source [29 s..51 s].
    cut_vid = tmp_path / "clip.mp4"
    synth = subprocess.run(
        [
            "ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
            "-f", "lavfi", "-i", "testsrc=size=1280x720:rate=30",
            "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
            "-t", "22", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
            "-c:a", "aac", str(cut_vid),
        ],
        capture_output=True,
        text=True,
        check=False,
    )  # fmt: skip
    assert synth.returncode == 0, synth.stderr

    res = adapter.process_request(
        adapter.AdapterRequest(
            job_id="var_cut_section",
            stage="renderer",
            schema_version="1.1",
            workdir=str(tmp_path / "render_out"),
            payload={
                "input_video": str(cut_vid),
                "project_root": str(project_root),
                "ffmpeg_encoder": "libx264",
                "start_ms": 30_000,
                "end_ms": 50_000,
                "input_offset_ms": 29_000,
                "clip_offset_ms": 30_000,
                "transcript": {"segments": [{"start_ms": 30_500, "end_ms": 32_000, "text": "Привіт світ"}]},
            },
        )
    )
    assert res.ok is True, res.error_reason
    assert abs(float(res.data["duration_sec"]) - 20.0) < 0.15  # not 22 s (padded) and <= validator 60 s cap
    subs = Path(res.data["subs_path"]).read_text(encoding="utf-8")
    assert "Dialogue: 0,0:00:00.50," in subs


def test_multi_scene_command_maps_only_narration_audio() -> None:
    import multi_scene

    scenes = [{"shot_path": "a.mp4", "duration_ms": 3000}, {"shot_path": "b.mp4", "duration_ms": 2500}]
    cmd = multi_scene.build_command(scenes, "narration.mp3", None, "temp/x/subs.ass", "libx264", Path("out.mp4"))
    graph = cmd[cmd.index("-filter_complex") + 1]
    assert cmd.count("-stream_loop") == 2 and "concat=n=2:v=1:a=0[vcat]" in graph
    assert "[2:a]loudnorm" in graph and "sidechaincompress" not in graph
    maps = [cmd[i + 1] for i, x in enumerate(cmd) if x == "-map"]
    assert maps == ["[vout]", "[aout]"], "footage audio must never be mapped"
    assert "trim=end_frame=90" in graph and "zoompan" in graph and "tmix=frames=3" in graph
    with_music = multi_scene.build_command(scenes, "n.mp3", "bg.mp3", "s.ass", "h264_amf", Path("o.mp4"))
    g2 = with_music[with_music.index("-filter_complex") + 1]
    assert "sidechaincompress" in g2 and "[3:a]volume=0.22[bg]" in g2 and "-b:v" in with_music
    quiet = multi_scene.build_command(scenes, "n.mp3", "bg.mp3", "s.ass", "libx264", Path("o.mp4"),
                                      music_volume=0.1, ducking=False)
    g3 = quiet[quiet.index("-filter_complex") + 1]
    assert "[3:a]volume=0.10[bg]" in g3 and "sidechaincompress" not in g3 and "[2:a][bg]amix=inputs=2" in g3
    assert multi_scene._music_volume({"music_volume": 2}) == 0.6 and multi_scene._music_volume({}) == 0.22


def test_real_ffmpeg_multi_scene_montage(monkeypatch, tmp_path: Path) -> None:
    project_root = Path(__file__).resolve().parents[4]
    bundled_ffmpeg = project_root / "tools" / "ffmpeg" / "ffmpeg.exe"
    if bundled_ffmpeg.is_file():
        monkeypatch.setenv("PATH", str(bundled_ffmpeg.parent) + os.pathsep + os.environ.get("PATH", ""))
    if not shutil.which("ffmpeg") or not shutil.which("ffprobe"):
        return
    shots = []
    for i, color in enumerate(["red", "blue", "green"]):
        shot = tmp_path / f"shot{i}.mp4"
        subprocess.run(["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
                        f"color=c={color}:s=1920x1080:r=30:d=2", "-c:v", "libx264", "-preset", "ultrafast",
                        "-pix_fmt", "yuv420p", str(shot)], check=True)
        shots.append(shot)
    narration = tmp_path / "narration.mp3"
    subprocess.run(["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
                    "sine=frequency=300:duration=6.5", "-c:a", "libmp3lame", str(narration)], check=True)
    words = [{"start_ms": 200 + i * 700, "end_ms": 800 + i * 700, "word": f"слово{i}"} for i in range(8)]
    words_path = tmp_path / "words.json"
    words_path.write_text(json.dumps(words, ensure_ascii=False), encoding="utf-8")
    scenes = [{"shot_path": str(shots[0]), "duration_ms": 2500}, {"shot_path": str(shots[1]), "duration_ms": 1500},
              {"shot_path": str(shots[2]), "duration_ms": 2500}]  # 2.5 s > 2 s shot -> must loop, not freeze
    res = adapter.process_request(adapter.AdapterRequest(
        job_id="top_x", stage="renderer", schema_version="1.1", workdir=str(tmp_path / "out"),
        payload={"mode": "multi_scene", "scenes": scenes, "audio_path": str(narration), "words_path": str(words_path),
                 "hook_text": "Хук теми", "project_root": str(project_root), "ffmpeg_encoder": "libx264"}))
    assert res.ok is True, res.error_reason
    assert abs(float(res.data["duration_sec"]) - 6.5) < 0.2
    probe = subprocess.run(["ffprobe", "-v", "quiet", "-print_format", "json", "-show_streams", res.data["video_path"]],
                           capture_output=True, text=True, check=True)
    streams = json.loads(probe.stdout)["streams"]
    v = next(s for s in streams if s["codec_type"] == "video")
    assert v["width"] == 1080 and v["height"] == 1920
    assert any(s["codec_type"] == "audio" for s in streams)
    assert "Dialogue: 0,0:00:00.20" in Path(res.data["subs_path"]).read_text(encoding="utf-8")


def test_multi_scene_sentence_chunks():
    from multi_scene import words_transcript

    tokens = ["luxury", "vacation", "destination", "The", "brochures", "When", "the", "sun", "sets!", "Next"]
    words = [
        {"word": tok, "start_ms": i * 300, "end_ms": i * 300 + 250, "break_before": i in (3, 5)}
        for i, tok in enumerate(tokens)
    ]
    ass = ass_builder.build_ass(words_transcript(words), 0, 4)
    lines = [line for line in ass.splitlines() if line.startswith("Dialogue: 0,")]
    assert len(lines) == 4
    for line, expected in zip(lines, [tokens[:3], tokens[3:5], tokens[5:9], tokens[9:]], strict=True):
        assert line.count("}") == len(expected)
        assert all("}" + tok in line for tok in expected)
