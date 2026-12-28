"""The finished film is compared with its plan: a good one passes, and every sabotage of the film alone is found."""
import copy
import json
import subprocess
import sys
import wave
from pathlib import Path

import numpy as np
import pytest

ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import finalcheck
import main

CARD = {"kind": "timeline", "title": "Коли діє зміна", "items": [{"label": "зміна діє", "value": "09:00", "mark": True}, {"label": "повернеться", "value": "12:00"}]}
SCENES = [{"scene": 1, "show": "scheme", "emotion": "thinking", "graphic": CARD}, {"scene": 2, "show": "shot"}, {"scene": 3, "show": "shot"}]
LINES = [{"scene": 1, "start_ms": 0, "end_ms": 2900}, {"scene": 2, "start_ms": 3100, "end_ms": 5900}, {"scene": 3, "start_ms": 6100, "end_ms": 8700}]


def ffmpeg(*args):
    subprocess.run(["ffmpeg", "-v", "error", "-y", *map(str, args)], check=True, capture_output=True)


def picture(path, seed):
    """Three seconds of a slow move over one still: spots of many sizes, like a street or a wood."""
    rng = np.random.default_rng(seed)
    img = sum(np.kron(rng.integers(0, 255, (1024 // n, 1024 // n)), np.ones((n, n))) for n in (128, 64, 32)) / 3
    still = path.with_suffix(".pgm")
    still.write_bytes(b"P5 1024 1024 255\n" + img.astype(np.uint8).tobytes())
    ffmpeg("-loop", "1", "-i", still, "-t", "3.2", "-vf", "gblur=sigma=3,crop=540:960:x=40+8*t:y=20,fps=30", "-c:v", "libx264", "-pix_fmt", "yuv420p", path)


def narration(path):
    """Speech-like noise: every syllable has its own sound, so a line can be told from another one."""
    rng, rate, parts = np.random.default_rng(7), 16000, []
    for _ in range(36):
        t = np.arange(rate // 4) / rate
        parts.append(sum(np.sin(2 * np.pi * f * t) for f in rng.uniform(120, 1800, 6)) * np.hanning(len(t)))
    pcm = np.concatenate(parts)
    with wave.open(str(path), "wb") as w:
        w.setparams((1, 2, rate, len(pcm), "NONE", ""))
        w.writeframes((pcm / np.abs(pcm).max() * 20000).astype("<i2").tobytes())


def render(folder, scenes, tag):
    work = folder / tag
    work.mkdir()
    payload = {"mode": "multi_scene", "scenes": scenes, "audio_path": str(folder / "voice.wav"), "words_path": str(folder / "words.json"), "hook_text": "",
               "project_root": str(ROOT), "ffmpeg_encoder": "libx264", "language": "uk", "sub_style": {"pos_pct": 28, "size": 64}, "pace_sec": 0}
    answer = main.process_request(main.AdapterRequest(job_id=f"final_{tag}", stage="renderer", schema_version="1.1", workdir=str(work), payload=payload))
    assert answer.ok, answer.error_reason
    return work, answer.data


@pytest.fixture(scope="module")
def film(tmp_path_factory):
    folder = tmp_path_factory.mktemp("film")
    narration(folder / "voice.wav")
    words = [{"start_ms": 300 * i, "end_ms": 300 * i + 250, "word": w} for i, w in enumerate(["автобус", "сьомий", "чекає", "людей"] * 7)]
    (folder / "words.json").write_text(json.dumps(words), encoding="utf-8")
    scenes = [{**s, "duration_ms": 3000, "frames": 90} for s in copy.deepcopy(SCENES)]
    for n in (2, 3):
        picture(folder / f"shot{n}.mp4", n)
        scenes[n - 1] |= {"shot_path": str(folder / f"shot{n}.mp4"), "source_ms": 3200}
    work, data = render(folder, scenes, "good")
    late = copy.deepcopy(scenes)
    late[0]["graphic"]["items"][0]["value"] = "08:00"
    bad, _ = render(folder, late, "bad")
    drawn = {s["scene"]: s for s in data["stage"]}
    cuts = [{"scene": s["scene"], "first": 90 * i, "end": 90 * (i + 1), "show": s["show"], "emotion": s.get("emotion", ""), "graphic": s.get("graphic"),
             "shot_path": s.get("shot_path"), **{k: drawn.get(s["scene"], {}).get(k) for k in ("graphic_box", "boxes", "floor")}} for i, s in enumerate(scenes)]
    plan = {"video_path": str(work / "video.mp4"), "subs_path": str(work / "subs.ass"), "audio_path": str(folder / "voice.wav"), "cuts": cuts, "lines": LINES}
    return folder, plan, bad


def faults(film, tag, *edit, **change):
    folder, plan, _ = film
    if edit:
        out = folder / f"{tag}.mp4"
        ffmpeg("-i", plan["video_path"], *edit, "-preset", "veryfast", "-crf", "21", out)
        change["video_path"] = str(out)
    answer = finalcheck.inspect(json.loads(json.dumps(plan | change)), folder, ROOT, tag)
    return {(x["scene"], x["what"]) for x in answer["looks"] if x["state"] == "bad"} | {(x["scene"], "line") for x in answer["lines"] if x["state"] == "bad"}


def test_a_good_film_has_no_faults(film):
    folder, plan, _ = film
    answer = finalcheck.inspect(json.loads(json.dumps(plan)), folder, ROOT, "good")
    assert [x for x in answer["looks"] + answer["lines"] if x["state"] != "ok"] == []
    assert {x["what"] for x in answer["looks"]} == {"end", "words", "card", "scene", "shot"} and answer["jumps"] == []


def test_another_hour_only_in_the_picture_is_found(film):
    assert faults(film, "hour", video_path=str(film[2] / "video.mp4")) == {(1, "card")}


@pytest.mark.parametrize("tag, edit, want", [
    ("webcam", ["-filter_complex", "testsrc2=s=300x220:r=30:d=9[c];[0:v][c]overlay=x=700:y=300:enable='between(t,3,6)'[v]", "-map", "[v]", "-map", "0:a"], (2, "shot")),
    ("webcam_drawn", ["-filter_complex", "testsrc2=s=300x220:r=30:d=9[c];[0:v][c]overlay=x=60:y=1600:enable='lt(t,3)'[v]", "-map", "[v]", "-map", "0:a"], (1, "scene")),
    ("splash", ["-vf", "drawbox=c=blue:t=fill:enable='gte(t,8.6)'", "-c:a", "copy"], (3, "shot")),
    ("tail", ["-vf", "tpad=stop_mode=add:stop_duration=1", "-c:a", "copy"], (3, "end")),
    ("words", ["-vf", "drawbox=x=100:y=1240:w=880:h=240:c=gray:t=fill:enable='lt(t,3)'", "-c:a", "copy"], (1, "words")),
    ("line", ["-af", "volume=0:enable='between(t,4,5)'", "-c:v", "copy"], (2, "line")),
], ids=lambda x: x if isinstance(x, str) else "")
def test_a_sabotaged_film_is_found(film, tag, edit, want):
    assert want in faults(film, tag, *edit)


@pytest.mark.parametrize("level, music, want", [("8dB", False, {"noisy"}), ("-14dB", True, {"ok"})], ids=["tone", "bed"])
def test_a_sound_as_loud_as_the_voice_is_found(film, level, music, want):
    """A tone of 1 kHz over one line left the words measurable, so the film was called ready. Quiet music is no fault."""
    folder, plan, _ = film
    out, when = folder / f"sound{level}.mp4", "1" if music else "between(t,3.1,5.9)"
    ffmpeg("-i", plan["video_path"], "-filter_complex", f"sine=1000:r=48000:d=9,volume={level},volume=0:enable='not({when})'[t];[0:a][t]amix=inputs=2:duration=first:normalize=0[a]",
           "-map", "0:v", "-map", "[a]", "-c:v", "copy", out)
    answer = finalcheck.inspect(json.loads(json.dumps(plan | {"video_path": str(out)})), folder, ROOT, "sound")
    assert {x["state"] for x in answer["lines"] if x["scene"] == 2} == want
    assert {x["state"] for x in answer["lines"] if x["scene"] != 2} == {"ok"}


def test_another_shot_than_the_chosen_one_is_found(film):
    cuts = copy.deepcopy(film[1]["cuts"])
    cuts[1]["shot_path"] = cuts[2]["shot_path"]
    assert faults(film, "other", cuts=cuts) == {(2, "shot")}


def test_what_cannot_be_measured_is_unknown(film):
    folder, plan, _ = film
    cuts = copy.deepcopy(plan["cuts"])
    cuts[1]["shot_path"] = str(folder / "gone.mp4")
    answer = finalcheck.inspect(json.loads(json.dumps(plan | {"cuts": cuts, "audio_path": ""})), folder, ROOT, "unknown")
    assert {x["state"] for x in answer["looks"] if (x["scene"], x["what"]) == (2, "shot")} == {"unknown"}
    assert {x["state"] for x in answer["lines"]} == {"unknown"}
    bad = main.process_request(main.AdapterRequest(job_id="final_none", stage="renderer", schema_version="1.1", workdir=str(folder),
                                                   payload={"mode": "final_check", "project_root": str(ROOT), "video_path": str(folder / "none.mp4"), "subs_path": plan["subs_path"], "cuts": plan["cuts"]}))
    assert not bad.ok and bad.error_code == "TRANSIENT_ERROR"
