"""Scenes drawn without footage: honest data, the right speaker, no hidden faces and nothing drawn twice."""
import json
import math
import subprocess
import sys
import wave
from pathlib import Path
from types import SimpleNamespace

import cv2
import numpy as np
import pytest

ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import cards
import host
import layout
import main
import mascot
import multi_scene
import pen
import preview
import shapes
import stage

FONTS = ROOT / "data" / "assets" / "fonts"
PACK = ROOT / "config" / "mascots" / "neko"
BARS = {"kind": "bars", "title": "Пасажири за день", "items": [{"label": f"День {k}", "value": str(k * 100), "num": k * 100, "mark": k == 3} for k in range(6)]}
ITEMS = [{"label": "Ратуша", "value": "08:00"}, {"label": "Набережна", "value": "09:00", "mark": True}, {"label": "Вокзал", "value": "12:00"}]
GRAPHICS = [
    {"kind": "fact", "text": "Автобус №7 змінює маршрут 3 травня з 09:00 до 12:00."}, {"kind": "number", "value": "09:00–12:00", "unit": "годин", "text": "Інший маршрут"},
    {"kind": "compare", "items": [{"label": "Було", "value": "18", "num": 18}, {"label": "Стало", "value": "27", "num": 27, "mark": True}]}, BARS,
    {"kind": "timeline", "items": ITEMS}, {"kind": "title", "text": "Що зміниться?"}, {"kind": "quote", "text": "Маршрут змінено", "from": "Міськрада"},
    {"kind": "object", "shape": "bus", "text": "Автобус №7"}, {"kind": "route", "items": ITEMS},
    {"kind": "route", "items": [{"label": "A", "lat": 49.84, "lon": 24.03}, {"label": "B", "lat": 49.83, "lon": 23.99}]},
]


@pytest.mark.parametrize("graphic", GRAPHICS, ids=lambda g: g["kind"])
def test_every_graphic_fits_its_card_and_keeps_its_words(graphic):
    _, _, w, h = layout.card(layout.subtitle_top(28, 68), True, layout.spots("scheme", "left", 45, 1212, True)[0])
    early, late = (np.asarray(cards.draw(graphic, w, h, p, FONTS)) for p in (0.0, 1.0))
    assert late.shape == (h, w, 4) and not np.array_equal(early, late)
    border = late[4:-4, 4:-4][[0, -1]], late[:, 4:-4][:, [0, -1]]
    assert all(b[..., :3].max() < 140 for b in border), "ink touches the edge of the card"


def test_all_shapes_are_drawn_and_a_foreign_one_is_refused():
    for shape in shapes.SHAPES:
        assert np.asarray(cards.draw({"kind": "object", "shape": shape}, 846, 480, 1, FONTS))[..., 2].max() > 200
    for bad in ({"kind": "object", "shape": "../../x.png"}, {"kind": "svg"}, {"kind": "exec", "text": "calc"}):
        with pytest.raises(ValueError):
            cards.draw(bad, 846, 480, 1, FONTS)


def test_unreadable_words_are_refused_not_cut():
    with pytest.raises(pen.Unreadable):
        cards.draw({"kind": "title", "text": "Х" * 200}, 846, 480, 1, FONTS)


def test_map_keeps_directions_and_a_scheme_has_no_distances():
    west_south = shapes._spots([{"lat": 49.84, "lon": 24.03}, {"lat": 49.83, "lon": 23.99}], 0, 0, 800, 400)
    assert west_south[1][0] < west_south[0][0] and west_south[1][1] > west_south[0][1]
    even = [x for x, _ in shapes._spots([{"lat": 49.84, "lon": 24.03}, {"label": "?"}, {"label": "?"}], 0, 0, 900, 400)]
    assert even[1] - even[0] == even[2] - even[1]
    with pytest.raises(ValueError):
        shapes._spots([{"lat": 1.0, "lon": 1.0}] * 2, 0, 0, 800, 400)


@pytest.mark.parametrize("pos,size", [(28, 68), (25, 36), (50, 96)])
def test_nothing_shares_a_place(pos, size):
    top = layout.subtitle_top(pos, size)
    for pct in (20, 38, 45):
        for hook in (False, True):
            for spot in layout.spots("scheme", "left", pct, top, hook) or [None]:
                x, y, w, h = layout.card(top, hook, spot)
                assert spot is None or layout.covered((x, y, w, h), spot.box()) == 0 and spot.feet <= top and h >= layout.CARD
                assert x + w <= layout.RIGHT and y + h <= top
            assert y >= (layout.UNDER_HOOK if hook else layout.TOP)
            for show in ("host", "reaction"):
                big = layout.spots(show, "left", pct, top, hook)[0]
                assert big.feet <= top, "the words never lie on the character"
                assert big.box()[1] >= (layout.UNDER_HOOK if hook else layout.TOP) - 1
            a, b = layout.spots("dialogue", "left", pct, top, hook)
            assert layout.covered(a.box(), b.box()) < 0.05


def act(who="a", **kw):
    spot = layout.spots("dialogue", "left", 38, 1212, False)[0 if who == "a" else 1]
    return host.Act(0, 90, spot, "dialogue", turns=[("a", 0, 30), ("b", 45, 80)], **kw)


def test_only_the_speaker_moves_the_mouth():
    voice = host.Voice(["D"] * 90, np.ones(90, np.float32), [False] * 90)
    a, b = act("a"), act("b")
    assert [host.face(a, voice, f)[2] for f in (10, 40, 60)] == ["D", "X", "X"]
    assert [host.face(b, voice, f)[2] for f in (10, 40, 60)] == ["X", "X", "D"]
    assert host.face(b, voice, 10)[1] == "right" and b.spot.flip, "the listener looks at the speaker"


def test_pauses_close_the_mouth_with_the_mood_of_the_scene():
    voice = host.Voice(["D", "X"] * 45, np.ones(90, np.float32), [False] * 90)
    a = host.Act(0, 90, layout.spots("host", "left", 38, 1212, False)[0], "host", "point", "angry", "sad", hold=30)
    assert host.face(a, voice, 0) == ("point", "angry", "D") and host.face(a, voice, 1)[2] == "sad"
    assert host.face(a, voice, 60)[:2] == ("idle", "angry"), "the arms rest, the look stays"


def test_the_key_of_a_track_follows_only_its_own_scene():
    voice = host.Voice(["D"] * 90, np.ones(90, np.float32), [False] * 90)
    one = host.key_of("pack", act(), voice)
    assert one != host.key_of("pack", act(pose="wave"), voice) and one != host.key_of("other", act(), voice)
    longer = host.Voice(["D"] * 90 + ["A"] * 9, np.ones(99, np.float32), [False] * 99)
    assert one == host.key_of("pack", act(), longer)


def test_pack_without_new_layers_falls_back_and_a_broken_one_is_refused(tmp_path):
    pack = tmp_path / "own"
    pack.mkdir()
    (pack / "mascot.json").write_text((PACK / "mascot.json").read_text(encoding="utf-8"), encoding="utf-8")
    for name in mascot.NEEDED:
        (pack / f"{name}.png").write_bytes((PACK / f"{name}.png").read_bytes())
    who = mascot.Character(pack)
    assert np.array_equal(who.body("think"), who.body("idle")) and who.head("angry", "sad").shape == (760, 640, 4) and who.prop("lens") is None
    (pack / "head.png").unlink()
    with pytest.raises(ValueError, match="немає шару head"):
        mascot.Character(pack)


def sound(tmp_path, seconds):
    n = int(48000 * seconds)
    path = tmp_path / "voice.wav"
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(48000)
        w.writeframes((np.sin(np.arange(n) * 0.03) * 9000).astype("<i2").tobytes())
    words = [{"word": "mama", "start_ms": k * 300, "end_ms": k * 300 + 260} for k in range(int(seconds / 0.3))]
    (tmp_path / "words.json").write_text(json.dumps(words), encoding="utf-8")
    return {"audio_path": str(path), "words_path": str(tmp_path / "words.json")}


def scene(number, show, seconds=1.0, **kw):
    return {"scene": number, "show": show, "shot_path": "", "duration_ms": round(seconds * 1000), "source_ms": 0, "frames": round(seconds * 30)} | kw


def request(tmp_path, scenes, acts, **kw):
    who = {"path": str(PACK), "hue": 0, "size_pct": 38, "side": "left", "hook_ms": 0, "sub_pos_pct": 28, "sub_size": 68, "scenes": acts}
    seconds = sum(s["duration_ms"] for s in scenes) / 1000
    return SimpleNamespace(job_id="t", payload={"mode": "multi_scene", "project_root": str(ROOT), "ffmpeg_encoder": "libx264", "scenes": scenes, "mascot": who,
                                               "sub_style": {"pos_pct": 28, "size": 68}} | sound(tmp_path, seconds) | kw)


HELP = SimpleNamespace(AdapterResult=main.AdapterResult, emit_step=lambda *a, **k: None, atomic_finalize=main.atomic_finalize, probe_input=main.probe_input)


def render(tmp_path, req):
    return multi_scene.render(req, tmp_path, ROOT, ["libx264"], HELP)


@pytest.mark.parametrize("art", [{}, None])
def test_a_library_host_names_its_layers_even_without_a_special_one(tmp_path, art):
    """A small drawn set has no extra layer for a scene. The core refuses a host whose layers are not named."""
    acts = [{"scene": 1, "show": "host", "pose": "think", "art": art}, {"scene": 2, "show": "host", "pose": "idle"}]
    made = render(tmp_path, request(tmp_path, [scene(1, "host"), scene(2, "host")], acts))
    assert made.ok, made.error_reason
    library, own = made.data["stage"]
    assert {"head.png", "body_think.png"} <= set(library["layers"]) and "layers" not in own


def test_video_without_any_footage_and_one_changed_pose(tmp_path):
    scenes = [scene(1, "host", emotion="curious"), scene(2, "scheme", graphic=GRAPHICS[1])]
    acts = [{"scene": 1, "show": "host", "pose": "think", "eyes": "up", "must": True}, {"scene": 2, "show": "scheme", "pose": "point"}]
    first = render(tmp_path, request(tmp_path, scenes, acts))
    assert first.ok, first.error_reason
    assert [(s["scene"], s["host"], s["pose"], s["problem"]) for s in first.data["stage"]] == [(1, True, "think", ""), (2, True, "point", "")]
    assert first.data["duration_sec"] == pytest.approx(2.0, abs=0.1) and first.data["mascot"]
    kept = {p.name for p in (tmp_path / "stage").iterdir()}
    acts[0]["pose"] = "wave"
    second = render(tmp_path, request(tmp_path, scenes, acts))
    assert [s["reused"] for s in second.data["stage"]] == [False, True]
    now = {p.name for p in (tmp_path / "stage").iterdir()}
    assert len(now - kept) == 1 and len(now) == 4, "only the track of the changed scene is drawn again"


def test_lost_character_is_reported_for_its_scenes(tmp_path):
    scenes = [scene(1, "host", 0.5), scene(2, "scheme", 0.5, graphic=GRAPHICS[0])]
    req = request(tmp_path, scenes, [{"scene": 1, "show": "host"}, {"scene": 2, "show": "scheme"}])
    req.payload["mascot"]["path"] = str(ROOT / "config" / "mascots" / "nobody")
    got = render(tmp_path, req)
    assert got.ok and not got.data["mascot"] and got.data["mascot_problem"]
    assert all(not s["host"] and s["problem"] for s in got.data["stage"])
    req.payload["mascot"]["path"] = str(ROOT / "go.mod")  # outside the folders of characters
    assert "поза дозволеними" in render(tmp_path, req).data["mascot_problem"]


def test_commands_and_paths_never_reach_the_layers(tmp_path):
    for bad in ({"pose": "../../secret"}, {"eyes": "open; calc"}, {"prop": "C:/x"}, {"rest": "$(id)"}, {"side": "up"}):
        got = render(tmp_path, request(tmp_path, [scene(1, "host", 0.5)], [{"scene": 1, "show": "host"} | bad]))
        assert not got.ok and got.error_code == "NEEDS_HUMAN" or got.data["stage"][0]["problem"], bad
    got = render(tmp_path, request(tmp_path, [scene(1, "scheme", 0.5, graphic={"kind": "title", "text": "Х" * 200})], []))
    assert not got.ok and got.error_code == "NEEDS_HUMAN" and "не вміщується" in got.error_reason


@pytest.fixture
def photo(tmp_path):
    path = tmp_path / "shot.mp4"
    subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1080x1920:r=30:d=2", "-pix_fmt", "yuv420p", str(path)], check=True)
    return path


def test_host_leaves_a_face_free(tmp_path, photo, monkeypatch):
    left, right = (110.0, 800.0, 260.0, 260.0), (640.0, 800.0, 260.0, 260.0)
    seen = []
    monkeypatch.setattr(stage, "faces_of", lambda *a: seen)
    monkeypatch.setattr(stage.gaze, "map_of", lambda *a: None)  # only faces here: the main thing of a shot is in test_gaze.py
    req = request(tmp_path, [scene(1, "corner", shot_path=str(photo), source_ms=2000)], [{"scene": 1, "show": "corner"}])
    for faces, side, on in (([left], "right", True), ([left, right], "", False)):
        seen[:] = faces
        entry = render(tmp_path, req).data["stage"][0]
        assert entry["host"] is on and entry["side"] == side and bool(entry["problem"]) is not on
    req.payload["mascot"]["scenes"][0]["side"] = "left"  # the author insists, so the picture is shown with a warning
    entry = render(tmp_path, req).data["stage"][0]
    assert entry["host"] and "закриває обличчя" in entry["problem"]


def test_faces_are_mapped_through_the_crop(monkeypatch, photo):
    monkeypatch.setattr(stage, "_detect_face_boxes", lambda *a: [(0.25, 0.5, 0.2, 0.1, 0.35, 0.2, 0.02, 0.9)])
    got = stage.faces_of({"shot_path": str(photo), "frames": 60}, {"mode": "crop", "path": [0.5]}, ROOT)
    assert len(got) == 4 and np.allclose(got[0], (270, 960, 216, 192), atol=1)


def test_stickers_never_cover_a_drawing():
    scenes = [scene(1, "host", 3), scene(2, "corner", 3), scene(3, "scheme", 3), scene(4, "shot", 4)]
    assert multi_scene.free_moment(scenes, 2.0, 2.5) == 3.0
    assert multi_scene.free_moment(scenes, 4.0, 2.5) == 9.0
    assert multi_scene.free_moment(scenes[:1], 0, 1) == -1
    assert multi_scene.camera_of({"camera": "zoom_in"}, "mix") == "zoom_in" and multi_scene.camera_of({"camera": "zoom_in"}, "pan") == "pan"


@pytest.mark.parametrize("show", ["host", "scheme", "reaction", "dialogue", "corner"])
def test_preview_is_the_real_frame_with_words(tmp_path, photo, show):
    s = scene(1, show, 3, emotion="curious", note="Умовна схема")
    if show == "scheme":
        s["graphic"] = GRAPHICS[8]
    if show == "corner":
        s["shot_path"] = str(photo)
    who = {"path": str(PACK), "size_pct": 38, "side": "left", "scenes": [{"pose": "point", "show": show}], "partner": {"path": str(PACK), "hue": 90}}
    req = SimpleNamespace(job_id="t", payload={"mode": "scene_frame", "scene": s, "mascot": who, "text": "Автобус їде інакше", "sub_style": {"pos_pct": 28, "size": 68, "color": "#FFFFFF"}})
    got = preview.render_frame(req, tmp_path, ROOT, HELP)
    assert got.ok, got.error_reason
    img = cv2.imdecode(np.fromfile(got.data["frame_path"], np.uint8), cv2.IMREAD_COLOR)
    assert img.shape[:2] == (960, 540) and got.data["host"] and got.data["motion"] == "full"
    band = img[got.data["subtitle_top"] // 2 + 20: 700]
    assert (band.min(axis=2) > 235).sum() > 200, "the words of the scene are on the frame"
    if show == "scheme":
        assert layout.covered(tuple(got.data["graphic_box"]), tuple(got.data["box"])) == 0


def test_flat_picture_is_honest_about_its_motion(tmp_path):
    art = np.zeros((300, 200, 4), np.uint8)
    cv2.ellipse(art, (100, 150), (80, 130), 0, 0, 360, (40, 90, 200, 255), -1)
    own = ROOT / "data" / "assets" / "mascots"
    made = not own.exists()
    own.mkdir(parents=True, exist_ok=True)
    path = own / "_test_flat.png"
    try:
        cv2.imencode(".png", art)[1].tofile(path)
        req = SimpleNamespace(job_id="t", payload={"mode": "scene_frame", "scene": scene(1, "host"), "mascot": {"path": str(path), "scenes": [{"pose": "wave"}]}})
        assert preview.render_frame(req, tmp_path, ROOT, HELP).data["motion"] == "flat"
        video = request(tmp_path, [scene(1, "host", 0.5)], [{"scene": 1, "show": "host", "pose": "wave"}])
        video.payload["mascot"]["path"] = str(path)
        assert render(tmp_path, video).data["stage"][0]["pose"] == ""
    finally:
        path.unlink(missing_ok=True)
        if made:
            own.rmdir()


def test_drawn_background_is_never_frozen():
    import backdrop
    a, b = (backdrop.background((74, 144, 236), f).astype(float) for f in (0, 30))
    assert np.abs(a - b).mean() / 255 > 10 ** (-50 / 20), "the check for a frozen picture must stay quiet"
    assert math.isclose(backdrop.background((0, 0, 0), 0).std(), 0, abs_tol=8)
