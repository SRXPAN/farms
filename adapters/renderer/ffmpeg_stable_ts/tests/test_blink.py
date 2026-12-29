"""The host stays on the screen in every frame where two scenes meet, and a lost frame of it is found."""
import subprocess

import pytest
from test_stage import render, request, scene

import finalcheck

LENGTHS = [31, 41, 29, 37]


@pytest.fixture(scope="module")
def talk(tmp_path_factory):
    folder = tmp_path_factory.mktemp("talk")
    scenes, at = [], 0
    for n, count in enumerate(LENGTHS, 1):
        scenes.append(scene(n, "host") | {"frames": count, "duration_ms": round((at + count) * 1000 / 30) - round(at * 1000 / 30)})
        at += count
    data = render(folder, request(folder, scenes, [{"pose": p} for p in ("wave", "idle", "point", "idle")])).data
    drawn = {s["scene"]: s["boxes"] for s in data["stage"]}
    cuts = [{"scene": n, "first": sum(LENGTHS[:n - 1]), "end": sum(LENGTHS[:n]), "boxes": drawn[n]} for n in range(1, 5)]
    return folder, str(data["video_path"]), cuts


def test_host_never_blinks_between_scenes(talk):
    folder, video, cuts = talk
    tiny = finalcheck.film(video, folder)
    assert len(tiny) == sum(LENGTHS) and finalcheck.blinks(tiny, cuts) == [] and finalcheck.covered(tiny, cuts) == []


@pytest.mark.parametrize("frame, number", [(30, 1), (31, 2), (71, 2), (72, 3), (137, 4)])
def test_one_lost_frame_of_the_host_is_found(talk, frame, number):
    folder, video, cuts = talk
    out = folder / f"lost{frame}.mp4"
    x, y, w, h = cuts[0]["boxes"][0]
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", video, "-vf", f"drawbox=x={x}:y={y}:w={w}:h={h}:c=0x141c28:t=fill:enable='eq(n,{frame})'", "-an", str(out)], check=True)
    found = finalcheck.blinks(finalcheck.film(str(out), folder), cuts)
    assert [(f["scene"], f["what"], f["state"]) for f in found] == [(number, "blink", "bad")]


def test_a_foreign_picture_over_the_host_is_found(talk):
    folder, video, cuts = talk
    x, y, w, h = cuts[1]["boxes"][0]
    out = folder / "covered.mp4"
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", video, "-f", "lavfi", "-t", "5", "-i", f"testsrc2=size={w // 2 * 2}x{h * 2 // 6 * 2}:rate=30", "-filter_complex",
                    f"[0:v][1:v]overlay={x}:{y}:enable='between(n,50,60)'[v]", "-map", "[v]", str(out)], check=True)
    found = finalcheck.covered(finalcheck.film(str(out), folder), cuts)
    assert [(f["scene"], f["what"], f["state"]) for f in found] == [(2, "scene", "bad")]
