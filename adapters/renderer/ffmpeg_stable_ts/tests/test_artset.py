"""Layers from flat drawings: position, edges, the face, gestures, clothes and every reason to refuse a drawing."""
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest
from art_shots import BOLT, GREEN, parts, scarf, shot
from PIL import Image, ImageDraw

import artcut
import artset
import main as adapter
import mascot


@pytest.fixture(scope="module")
def made(tmp_path_factory):
    folder = tmp_path_factory.mktemp("order")
    out = folder / "out"
    out.mkdir()
    return SimpleNamespace(folder=folder, out=out, got=artset.build({"base": shot(folder / "base.png"), "parts": parts(folder)}, out))


def alpha(path: Path) -> np.ndarray:
    return np.asarray(Image.open(path).convert("RGBA"))[..., 3] > 127


def test_every_part_becomes_a_layer(made):
    assert all(v["ok"] for v in made.got["parts"].values()) and len(made.got["files"]) == 4 + 15
    for name in made.got["files"]:
        with Image.open(made.out / name) as img:
            a = np.asarray(img)[..., 3]
            assert img.size == (640, 760) and img.mode == "RGBA" and a.min() == 0 and a.max() == 255
    assert len(list(made.out.glob("look_*.jpg"))) == 16 and not list(made.out.glob("*.part"))
    assert made.got["parts"]["outfit_1"]["poses"][0] == "idle"


def test_the_layers_fit_each_other_and_the_original(made):
    """Head and body lie where they lay in the drawing, whatever small move the model made in every edit."""
    head, body = alpha(made.out / "head.png"), alpha(made.out / "body_idle.png")
    true = np.zeros((760, 640), bool)
    for name in ("head", "body_idle"):
        true |= alpha(BOLT / f"{name}.png")
    k = made.got["neck"][1]
    whole = head | body
    ys, xs = np.nonzero(whole)
    ty, tx = np.nonzero(true)
    ratio, wanted = (np.ptp(xs) / np.ptp(ys)), (np.ptp(tx) / np.ptp(ty))
    assert abs(ratio - wanted) < 0.02 and ys.max() > 745 and abs((xs.min() + xs.max()) / 2 - 320) < 3
    assert not head[k + 2:].any() and (head & body).sum() < 0.12 * body.sum()
    for pose in ("wave", "point", "cheer", "think", "shrug", "hold"):
        other = alpha(made.out / f"body_{pose}.png")
        assert abs(int(np.nonzero(other)[0].max()) - int(np.nonzero(body)[0].max())) <= 3
        assert (other & head).sum() < 0.15 * head.sum()
    # No green of the background is left on an edge.
    img = np.asarray(Image.open(made.out / "body_wave.png")).astype(int)
    seen = img[img[..., 3] > 40]
    assert np.mean(np.abs(seen[:, :3] - np.array(GREEN[:3])).max(axis=1) < 60) < 0.001


def test_eyes_and_mouth_do_not_touch(made):
    eyes = np.logical_or.reduce([alpha(made.out / f"eyes_{n}.png") for n in ("open", "closed", "happy", "wide", "sad", "squint")])
    mouth = np.logical_or.reduce([alpha(made.out / f"mouth_{n}.png") for n in ("X", "D", "C", "E")])
    assert not (eyes & mouth).any() and np.nonzero(eyes)[0].max() < np.nonzero(mouth)[0].min()
    # A closed eye covers the open one completely: the picture with it equals the drawing it came from.
    who = Image.new("RGBA", (640, 760), "white")
    for n in ("body_idle", "head", "eyes_open", "eyes_closed", "mouth_X"):
        who.alpha_composite(Image.open(made.out / f"{n}.png"))
    clean = Image.new("RGBA", (640, 760), "white")
    for n in ("body_idle", "head", "eyes_closed", "mouth_X"):
        clean.alpha_composite(Image.open(made.out / f"{n}.png"))
    gap = np.abs(np.asarray(who).astype(int) - np.asarray(clean).astype(int)).max(axis=2)
    assert (gap > 60).sum() < 30


@pytest.mark.parametrize("name", ["neko", "foxy"])
def test_other_shapes_of_a_head(tmp_path, name):
    """Ears, light eyes and a muzzle: the measures are not fitted to one robot."""
    who = BOLT.parent / name
    todo = parts(tmp_path, eyes=("closed", "happy"), mouths=("D", "C"), poses=("wave", "cheer"), outfit=False, who=who)
    got = artset.build({"base": shot(tmp_path / "base.png", who=who), "parts": todo}, tmp_path)
    assert all(v["ok"] for v in got["parts"].values()), got["parts"]
    head, body = alpha(tmp_path / "head.png"), alpha(tmp_path / "body_idle.png")
    assert 0.35 < head.sum() / body.sum() < 3 and np.nonzero(head)[0].min() < np.nonzero(body)[0].min() - 60


def test_the_renderer_takes_the_set(made):
    import json

    (made.out / "mascot.json").write_text(json.dumps({"width": 640, "height": 760, "neck": made.got["neck"]}), encoding="utf-8")
    who = mascot.Character(made.out)
    assert who.head("closed", "D").shape == who.body("wave").shape == (760, 640, 4)


@pytest.mark.parametrize(("name", "kind", "draw", "why"), [
    ("eyes_closed", "eyes", {}, "не відрізняється"),
    ("eyes_closed", "eyes", {"eyes": "closed", "mouth": "D"}, "змінився рот"),
    ("body_wave", "body", {}, "не відрізняється"),
    ("body_wave", "body", {"body": "wave", "shift": (330, 0)}, "вибраний|інакше|краю|голови"),
    ("body_wave", "body", {"body": "wave", "who": BOLT.parent / "neko"}, "вибраний|змінився|обличчя"),
    ("body_wave", "body", {"body": "wave", "cover": True}, "закриває|вибраний|інакше"),
    ("outfit_1", "outfit", {}, "не видно"),
])
def test_a_bad_drawing_is_named_and_left_out(tmp_path, name, kind, draw, why):
    draw = dict(draw)
    if draw.pop("cover", False):
        draw["extra"] = Image.new("RGBA", (640, 760), (0, 0, 0, 0))
        ImageDraw.Draw(draw["extra"]).ellipse((210, 180, 400, 370), fill=(47, 124, 255, 255))
    todo = [{"name": "mouth_D", "kind": "mouth", "path": shot(tmp_path / "m.png", mouth="D")}] if kind == "eyes" else []
    got = artset.build({"base": shot(tmp_path / "base.png"), "parts": [*todo, {"name": name, "kind": kind, "path": shot(tmp_path / "x.png", **draw)}]}, tmp_path)
    assert not got["parts"][name]["ok"] and f"{name}.png" not in got["files"]
    assert any(w in got["parts"][name]["why"] for w in why.split("|")), got["parts"][name]
    assert not (tmp_path / f"look_{name}.jpg").exists()


def test_a_bad_first_drawing_stops_at_once(tmp_path):
    with pytest.raises(artcut.Defect, match="обрізаний|торкається"):
        artset.Set(shot(tmp_path / "big.png", zoom=1.7), tmp_path)
    noise = np.random.default_rng(1).integers(0, 255, (912, 768, 3), dtype=np.uint8)
    Image.fromarray(noise).save(tmp_path / "noise.png")
    with pytest.raises(artcut.Defect, match="Тло"):
        artset.Set(str(tmp_path / "noise.png"), tmp_path)
    Image.new("RGB", (768, 912), GREEN[:3]).save(tmp_path / "empty.png")
    with pytest.raises(artcut.Defect):
        artset.Set(str(tmp_path / "empty.png"), tmp_path)
    Image.new("RGB", (900, 900), GREEN[:3]).save(tmp_path / "square.png")
    with pytest.raises(artcut.Defect, match="пропорції"):
        artcut.read(tmp_path / "square.png")


def test_the_owner_may_move_the_neck(tmp_path):
    base = shot(tmp_path / "base.png")
    first = artset.Set(base, tmp_path)
    assert artset.Set(base, tmp_path, first.neck[1] + 15).neck[1] == first.neck[1] + 15


def test_the_adapter_reads_only_the_order(tmp_path):
    work, other = tmp_path / "order", tmp_path / "other"
    work.mkdir()
    other.mkdir()
    base, stranger = shot(work / "base.png"), shot(other / "x.png", eyes="closed")

    def ask(**payload):
        req = adapter.AdapterRequest(job_id="art", stage="renderer", schema_version="1.1", workdir=str(work / "out"),
                                     payload={"mode": "art_set", "folder": str(work), "base": base, **payload})
        return adapter.process_request(req)

    got = ask(parts=[{"name": "outfit_1", "kind": "outfit", "path": shot(work / "o.png", extra=scarf())}])
    assert got.ok and got.data["parts"]["outfit_1"]["ok"] and got.data["files"][:2] == ["head.png", "body_idle.png"]
    bad = ask(parts=[{"name": "eyes_closed", "kind": "eyes", "path": stranger}])
    assert not bad.ok and "поза текою" in bad.error_reason
    gone = ask(base=str(work / "none.png"))
    assert not gone.ok and str(tmp_path) not in gone.error_reason


def test_clothes_suit_the_gestures_a_small_set_shows_with_a_simpler_body(tmp_path):
    todo = parts(tmp_path, eyes=("closed",), mouths=("D",), poses=("point",))
    got = artset.build({"base": shot(tmp_path / "base.png"), "parts": todo}, tmp_path)
    assert got["parts"]["outfit_1"]["poses"] == ["idle", "wave", "point", "cheer", "think", "shrug", "hold"]
