"""Tests for pysubs2 SRT/VTT editor subtitle export."""

from __future__ import annotations

import sys
from pathlib import Path

import pysubs2

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from ass_builder import build_ass
from sub_export import export_editor_subs


def _sample_ass(path: Path) -> Path:
    transcript = {
        "segments": [
            {
                "start_ms": 500,
                "end_ms": 2200,
                "text": "Hello world today",
                "words": [
                    {"word": "Hello", "start_ms": 500, "end_ms": 1000},
                    {"word": "world", "start_ms": 1050, "end_ms": 1600},
                    {"word": "today", "start_ms": 1650, "end_ms": 2200},
                ],
            },
            {
                "start_ms": 2900,
                "end_ms": 4600,
                "text": "Next caption line",
                "words": [
                    {"word": "Next", "start_ms": 2900, "end_ms": 3400},
                    {"word": "caption", "start_ms": 3450, "end_ms": 4000},
                    {"word": "line", "start_ms": 4050, "end_ms": 4600},
                ],
            },
        ]
    }
    ass_text = build_ass(transcript, 0, 5.0, hook_text="BIG HOOK TITLE")
    path.write_text(ass_text, encoding="utf-8")
    return path


def test_export_matches_spoken_lines_strips_hook_and_karaoke(tmp_path: Path):
    ass_path = _sample_ass(tmp_path / "subs.ass")
    out = export_editor_subs(ass_path)
    srt_path, vtt_path = Path(out["srt"]), Path(out["vtt"])
    assert srt_path.name == "subs.srt" and srt_path.is_file()
    assert vtt_path.name == "subs.vtt" and vtt_path.is_file()
    assert not list(tmp_path.glob("*.part"))

    srt_raw = srt_path.read_text(encoding="utf-8")
    vtt_raw = vtt_path.read_text(encoding="utf-8")
    assert vtt_raw.startswith("WEBVTT")
    for raw in (srt_raw, vtt_raw):
        assert "BIG HOOK TITLE" not in raw
        assert r"\kf" not in raw
        assert "{" not in raw and "}" not in raw

    srt = pysubs2.load(str(srt_path), encoding="utf-8")
    vtt = pysubs2.load(str(vtt_path), encoding="utf-8")
    assert [e.text for e in srt.events] == ["Hello world today", "Next caption line"]
    assert [e.text for e in vtt.events] == ["Hello world today", "Next caption line"]
    assert srt.events[0].start == 500 and srt.events[-1].end == 4600
    assert vtt.events[0].start == 500 and vtt.events[-1].end == 4600


def test_export_clamps_overlaps_and_preserves_custom_out_dir(tmp_path: Path):
    ass_path = tmp_path / "subs.ass"
    ass_path.write_text(
        "[Script Info]\n"
        "ScriptType: v4.00+\n\n"
        "[V4+ Styles]\n"
        "Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, "
        "Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, "
        "Alignment, MarginL, MarginR, MarginV, Encoding\n"
        "Style: Default,Montserrat,68,&H0000FFFF,&H00FFFFFF,&H00000000,&H80000000,"
        "-1,0,0,0,100,100,0,0,1,4,2,2,120,170,500,1\n"
        "Style: Hook,Montserrat,60,&H00FFFFFF,&H00FFFFFF,&H00000000,&H80000000,"
        "-1,0,0,0,100,100,0,0,1,5,2,8,120,170,300,1\n\n"
        "[Events]\n"
        "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
        "Comment: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,ignored comment\n"
        "Dialogue: 1,0:00:00.00,0:00:03.50,Hook,,0,0,0,,ON SCREEN HOOK\n"
        r"Dialogue: 0,0:00:00.50,0:00:02.00,Default,,0,0,0,,{\kf50}First\N{\kf50}cue" + "\n"
        r"Dialogue: 0,0:00:01.50,0:00:03.00,Default,,0,0,0,,{\kf60}Second {\kf40}cue" + "\n"
        r"Dialogue: 0,0:00:02.80,0:00:04.20,Default,,0,0,0,,{\k40}Third cue" + "\n"
        "Dialogue: 0,0:00:04.50,0:00:04.50,Default,,0,0,0,,Zero length\n",
        encoding="utf-8",
    )
    out_dir = tmp_path / "editor"
    out = export_editor_subs(ass_path, out_dir=out_dir)
    assert Path(out["srt"]).parent == out_dir
    assert Path(out["vtt"]).parent == out_dir

    srt = pysubs2.load(out["srt"], encoding="utf-8")
    vtt = pysubs2.load(out["vtt"], encoding="utf-8")
    assert [e.text for e in srt.events] == ["First cue", "Second cue", "Third cue"]
    assert [e.text for e in vtt.events] == ["First cue", "Second cue", "Third cue"]
    for i in range(len(srt.events) - 1):
        assert srt.events[i].end <= srt.events[i + 1].start
        assert vtt.events[i].end <= vtt.events[i + 1].start
    assert srt.events[0].start == 500 and srt.events[-1].end == 4200
    assert vtt.events[0].start == 500 and vtt.events[-1].end == 4200
