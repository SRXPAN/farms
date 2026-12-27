"""Line by line narration with a fake engine: reuse, two speakers, one engine per narration, honest stops."""

from __future__ import annotations

import hashlib
import json
import sys
import wave
from itertools import pairwise
from pathlib import Path

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import lines
import main as adapter
import units
from tokens import regroup

RATE = 16000


def _line(scene, who, text, rate=0, pause=200):
    tokens = [t.split("|") if "|" in t else [t, t] for t in text.split()]
    tokens = [[a, b.replace("_", " ")] for a, b in tokens]
    return {"scene": scene, "who": who, "tokens": tokens, "rate_pct": rate, "pause_ms": pause,
            "key": hashlib.sha256(json.dumps([text, who, rate]).encode()).hexdigest()}


class Farm:
    """Engines that say one letter in 40 ms, a little faster or slower by the tempo."""

    def __init__(self, monkeypatch, broken=(), guest=True):
        self.calls: list[tuple[str, str, str]] = []

        def build(name):
            def of(voice):
                def speak(text, part, rate):
                    self.calls.append((name, voice, text))
                    if name in broken:
                        raise RuntimeError("service is away")
                    at, words, unit = 100, [], 40 * 100 / (100 + rate)
                    for w in text.split():
                        words.append({"start_ms": int(at), "end_ms": round(at + unit * len(w)), "word": w})
                        at += unit * len(w) + 20
                    pcm = np.zeros(round((at + 200) * RATE / 1000), np.float32)
                    for w in words:
                        a, b = w["start_ms"] * RATE // 1000, w["end_ms"] * RATE // 1000
                        pcm[a:b] = (0.3 if voice.endswith("a") else 0.1) * np.sin(np.arange(b - a) / 6)
                    with wave.open(str(part), "wb") as f:
                        f.setnchannels(1)
                        f.setsampwidth(2)
                        f.setframerate(RATE)
                        f.writeframes((pcm * 32767).astype("<i2").tobytes())
                    return words, round(at + 200)
                return speak
            return of
        monkeypatch.setattr(lines, "_engines", lambda p, provider, both: [] if both and not guest else [
            (name, {"a": f"{name}_a", "b": f"{name}_b"}, build(name)) for name in ("edge-wav", "piper")])

    def run(self, tmp_path, plan, **extra):
        self.calls.clear()
        res = adapter.process_request(adapter.AdapterRequest(job_id="v", stage="mutator", schema_version="1.1", workdir=str(tmp_path),
                                                             payload={"provider": "auto", "language": "en", "vad_trim": False, "lines": plan, **extra}))
        words = json.loads((tmp_path / "words.json").read_text(encoding="utf-8")) if res.ok else []
        return res, words


STORY = [_line(1, "a", "Bus №7|number_seven leaves at 09:00.|nine_o'clock.", 5, 150), _line(2, "a", "Why?"), _line(2, "b", "The bridge is closed."), _line(3, "a", "Come later.", -2, 400)]


def test_one_changed_line_keeps_the_other_tracks(monkeypatch, tmp_path):
    farm = Farm(monkeypatch)
    first, before = farm.run(tmp_path, STORY)
    assert first.ok and first.data["synthesized"] == 4 == len(farm.calls) and first.data["scene_word_counts"] == [5, 5, 2]
    assert farm.run(tmp_path, STORY)[0].data["synthesized"] == 0 == len(farm.calls)

    changed = [*STORY[:2], _line(2, "b", "The bridge is closed until noon today."), STORY[3]]
    res, after = farm.run(tmp_path, changed)
    assert [c[2] for c in farm.calls] == ["The bridge is closed until noon today."]
    assert [x["reused"] for x in res.data["lines"]] == [True, True, False, True]
    assert after[:6] == before[:6], "the lines before the change moved"
    longer = res.data["duration_ms"] - first.data["duration_ms"]
    assert longer > 300 and after[-1]["end_ms"] - before[-1]["end_ms"] == pytest.approx(longer, abs=2)
    assert all(a["end_ms"] <= b["start_ms"] for a, b in pairwise(after)) and after[-1]["end_ms"] < res.data["duration_ms"]

    # Another colour of the captions, another shot or another pause never call the engine.
    quieter = [*changed[:3], changed[3] | {"pause_ms": 900}]
    assert farm.run(tmp_path, quieter)[0].data["duration_ms"] == res.data["duration_ms"] + 500 and not farm.calls
    # Another tempo is another recording.
    farm.run(tmp_path, [*changed[:3], _line(3, "a", "Come later.", -9, 400)])
    assert len(farm.calls) == 1


def test_words_on_the_screen_stay_short(monkeypatch, tmp_path):
    res, words = Farm(monkeypatch).run(tmp_path, STORY)
    bus = words[1]
    assert (bus["word"], bus["shown"], bus["say"]) == ("7", "№7", "number seven") and "say" not in words[0]
    assert [w["shown"] for w in words if w.get("break_before")] == ["Why?", "The", "Come"]
    pause = words[5]["start_ms"] - words[4]["end_ms"]
    assert 60 <= pause <= 190, pause
    assert res.data["duration_ms"] - words[-1]["end_ms"] >= 390, "the end is cut"


def test_two_speakers_have_one_loudness(monkeypatch, tmp_path):
    res, _ = Farm(monkeypatch).run(tmp_path, STORY)
    pcm, rate = adapter.vad_trim._decode_audio(tmp_path / "narration.wav")
    parts = [units.level(pcm[x["start_ms"] * rate // 1000:x["end_ms"] * rate // 1000]) for x in res.data["lines"]]
    assert max(parts) / min(parts) < 1.9, parts  # the engine gave 3 to 1
    assert np.abs(pcm).max() < 0.99


def test_a_failed_engine_is_replaced_for_every_line(monkeypatch, tmp_path):
    farm = Farm(monkeypatch, broken=("edge-wav",))
    res, _ = farm.run(tmp_path, STORY)
    assert res.ok and res.data["engine"] == "piper" and len(res.data["fallbacks"]) == 1
    assert {c[1] for c in farm.calls if c[0] == "piper"} == {"piper_a", "piper_b"}
    both = Farm(monkeypatch, broken=("edge-wav", "piper")).run(tmp_path / "x", STORY)[0]
    assert not both.ok and both.error_code == "TRANSIENT_ERROR"


def test_ready_lines_choose_the_voice_of_a_repeat(monkeypatch, tmp_path):
    Farm(monkeypatch, broken=("edge-wav",)).run(tmp_path, STORY)
    back = Farm(monkeypatch)  # the preferred voice works again
    res, _ = back.run(tmp_path, [_line(1, "a", "Bus seven is late."), *STORY[1:]])
    assert res.data["engine"] == "piper" and [c[0] for c in back.calls] == ["piper"], back.calls


def test_a_stopped_run_continues_and_a_damaged_file_is_made_again(monkeypatch, tmp_path):
    farm = Farm(monkeypatch)
    farm.run(tmp_path, STORY[:2])
    (tmp_path / "words.json").unlink()
    assert farm.run(tmp_path, STORY)[0].data["synthesized"] == 2
    (tmp_path / "voice" / f"{STORY[0]['key']}.wav").write_bytes(b"RIFF")
    assert farm.run(tmp_path, STORY)[0].data["synthesized"] == 1


def test_a_dialogue_without_a_second_voice_waits_for_a_person(monkeypatch, tmp_path):
    res, _ = Farm(monkeypatch, guest=False).run(tmp_path, STORY)
    assert res.error_code == "NEEDS_HUMAN" and "другого голосу" in res.error_reason


def test_broken_plans_are_refused(monkeypatch, tmp_path):
    farm = Farm(monkeypatch)
    for bad in ([], [STORY[0] | {"key": "../x"}], [STORY[0] | {"who": "c"}], [STORY[0], STORY[3]], [{"scene": 1}]):
        assert farm.run(tmp_path, bad)[0].error_code == "INVALID_MEDIA", bad


def test_regroup_survives_other_borders_and_finds_missing_words():
    tokens = [["№7", "number seven"], ["at", "at"], ["09:00", "nine o'clock"]]
    joined = [{"word": "number", "start_ms": 0, "end_ms": 200}, {"word": "seven at", "start_ms": 200, "end_ms": 550}, {"word": "nine", "start_ms": 600, "end_ms": 800},
              {"word": "o'clock", "start_ms": 800, "end_ms": 1100}]
    words, missing = regroup(tokens, joined)
    assert [(w["start_ms"], w["end_ms"]) for w in words] == [(0, 450), (450, 550), (600, 1100)] and not missing
    tokens = [["one", "one"], ["lonely", "lonely"], ["word", "word"], ["was", "was"], ["here", "here"], ["today", "today"]]
    heard = [{"word": w, "start_ms": i * 100, "end_ms": i * 100 + 90} for i, w in enumerate(["one", "word", "was", "here", "today"])]
    words, missing = regroup(tokens, heard)
    assert missing == ["lonely"] and len(words) == 6
    with pytest.raises(ValueError):
        regroup(tokens, [{"word": "xyz", "start_ms": 0, "end_ms": 9}])


def test_whole_narration_gets_longer_pauses_between_scenes():
    pcm = np.full(1000, 0.2, np.float32)
    words = [{"start_ms": 0, "end_ms": 400}, {"start_ms": 500, "end_ms": 900}]
    out = units.stretch(pcm, 1000, words, [(1, 350)], 400)
    assert words[1] == {"start_ms": 750, "end_ms": 1150} and len(out) == 1550 and not out[450:690].any()
