"""A layered character from a chosen drawing and its edits. No model runs here and nothing leaves the computer.

The first drawing gives the head, the calm body, the open eyes and the closed mouth. Every other drawing changes one
thing, so only the changed place becomes a layer. What does not fit is named and left out."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import cv2
import numpy as np

import mascot
from artcut import Defect, Figure, align, cutout, disk, ground, head_of, neck_of, place, read, run_at, seat
from mascot import H, W

CHANGED = 34.0  # distance in colour that is a new line and not the grain of a model
GESTURES = ("wave", "point", "cheer", "think", "shrug", "hold")
STRIP = 30  # rows of the neck that the body keeps under the head


def soft(mask: np.ndarray, blur: float = 1.6) -> np.ndarray:
    return cv2.GaussianBlur(mask.astype(np.float32), (0, 0), blur)


def changes(a: np.ndarray, b: np.ndarray, where: np.ndarray, least: int = 24) -> np.ndarray:
    gap = np.linalg.norm(cv2.GaussianBlur(a.astype(np.float32), (5, 5), 0) - cv2.GaussianBlur(b.astype(np.float32), (5, 5), 0), axis=2)
    spots = cv2.morphologyEx(((gap > CHANGED) & where).astype(np.uint8), cv2.MORPH_OPEN, disk(1))
    count, marks, stats, _ = cv2.connectedComponentsWithStats(spots, connectivity=8)
    return np.isin(marks, [i for i in range(1, count) if stats[i][cv2.CC_STAT_AREA] >= least])


def between(eyes: list[np.ndarray], mouths: list[np.ndarray]) -> int:
    """The row that leaves the fewest points of eyes under it and of mouths over it."""
    under = sum(m.sum(axis=1) / m.sum() for m in eyes) / len(eyes)
    over = sum(m.sum(axis=1) / m.sum() for m in mouths) / len(mouths)
    cost = (under.sum() - np.cumsum(under)) + np.cumsum(over)
    best = np.nonzero(cost <= cost.min() + 1e-6)[0]
    return int(best[len(best) // 2]) + 1


class Set:
    def __init__(self, base: str, out: Path, neck: int | None = None):
        rgb = read(base)
        self.back = ground(rgb)
        self.to, self.out = seat(rgb, self.back), out
        self.flat = place(rgb, self.to, self.back)
        self.body = cutout(self.flat, self.back)
        self.wanted, self.files, self.report = neck, [], {}
        self.split()
        self.eyes = self.mouth = np.zeros((H, W), bool)

    def split(self, below: int = 0) -> None:
        self.neck = neck_of(self.body.solid, below)
        if self.wanted:
            left, right = run_at(self.body.solid[self.wanted], self.neck[0])
            self.neck = ((left + right) // 2, self.wanted)
        self.head = head_of(self.body.solid, self.neck)

    def bring(self, path: str) -> np.ndarray:
        rgb = read(path)
        flat = place(rgb, self.to, ground(rgb))
        near = cv2.dilate(self.head.astype(np.uint8), disk(12)).astype(bool)
        return align(self.flat, flat, near)[0]

    def spot(self, path: str, kind: str) -> tuple[np.ndarray, np.ndarray]:
        """The changed place of a face. The rest of the head has to stay the same."""
        flat = self.bring(path)
        inner = cv2.erode(self.head.astype(np.uint8), disk(4)).astype(bool)
        mask = changes(self.flat, flat, inner)
        share = mask.sum() / self.head.sum()
        if share < 0.0012:
            raise Defect("Малюнок не відрізняється від основного")
        if share > 0.30:
            raise Defect("Змінилося все обличчя, а не лише " + ("очі" if kind == "eyes" else "рот"))
        return flat, mask

    def face(self, parts: list[dict[str, Any]]) -> None:
        found: dict[str, tuple[np.ndarray, np.ndarray]] = {}
        for p in parts:
            try:
                found[p["name"]] = self.spot(p["path"], p["kind"])
            except Defect as why:
                self.report[p["name"]] = {"ok": False, "why": str(why)}
        kinds = {p["name"]: p["kind"] for p in parts}
        middle = {k: np.mean([np.nonzero(m)[0].mean() for n, (_, m) in found.items() if kinds[n] == k] or [0.0]) for k in ("eyes", "mouth")}
        line = None
        if middle["eyes"] and middle["mouth"]:
            if middle["eyes"] >= middle["mouth"]:
                raise Defect("Очі й рот не розрізнено. Перемалюйте обличчя")
            line = between([m for n, (_, m) in found.items() if kinds[n] == "eyes"], [m for n, (_, m) in found.items() if kinds[n] == "mouth"])
        places = {}
        for name, (flat, mask) in found.items():
            stray = np.zeros_like(mask)
            if line:
                stray[line:] = kinds[name] == "eyes"
                stray[:line] = kinds[name] == "mouth"
            if (mask & stray).sum() > 0.12 * mask.sum():
                self.report[name] = {"ok": False, "why": "Разом з " + ("очима змінився рот" if kinds[name] == "eyes" else "ротом змінилися очі")}
                continue
            places[name] = (flat, mask & ~stray)
        # The place of the open eyes is where something changes when they close. Every look has to cover it.
        for kind, first in (("eyes", "eyes_closed"), ("mouth", "mouth_D")):
            own = [m for n, (_, m) in places.items() if kinds[n] == kind]
            if first in places:
                setattr(self, kind, places[first][1])
            elif own:
                setattr(self, kind, np.logical_or.reduce(own))
        if self.mouth.any():
            self.split(int(np.nonzero(self.mouth)[0].max()))
        for kind, calm in (("eyes", "eyes_open"), ("mouth", "mouth_X")):
            area = getattr(self, kind)
            if area.any():
                self.patch(calm, self.flat, area, line, kind)
        for name, (flat, mask) in places.items():
            self.patch(name, flat, mask | getattr(self, kinds[name]), line, kinds[name])
            self.report[name] = {"ok": True}

    def patch(self, name: str, flat: np.ndarray, area: np.ndarray, line: int | None, kind: str) -> None:
        grown = cv2.dilate(cv2.morphologyEx(area.astype(np.uint8), cv2.MORPH_CLOSE, disk(9)), disk(7)).astype(bool)
        if line:
            grown[line:] &= kind != "eyes"
            grown[:line] &= kind != "mouth"
        grown &= cv2.erode(self.head.astype(np.uint8), disk(3)).astype(bool)
        img = Figure(flat.astype(np.float32), soft(grown))
        self.save(name, img.rgba())

    def trunk(self) -> np.ndarray:
        """The body of the first drawing with a piece of the neck that shows when the head nods."""
        x, y = self.neck
        keep = self.body.solid & ~self.head
        left, right = run_at(self.body.solid[min(H - 1, y)], x)
        edge = (right - left) // 10
        keep[max(0, y - STRIP):y, left + edge:right - edge + 1] |= self.head[max(0, y - STRIP):y, left + edge:right - edge + 1]
        keep[y:] = True
        return keep

    def calm(self) -> None:
        head = cv2.dilate(self.head.astype(np.uint8), disk(2)).astype(np.float32)
        head[self.neck[1] + 1:] = 0
        self.save("head", self.body.rgba(head))
        self.save("body_idle", self.body.rgba(self.free(self.trunk())))

    def free(self, keep: np.ndarray) -> np.ndarray:
        """No halo of the head is left on the body."""
        rim = cv2.dilate(self.head.astype(np.uint8), disk(3)).astype(bool) & ~self.head
        rim[self.neck[1]:] = False
        return (keep & ~rim).astype(np.float32)

    def pose(self, name: str, path: str) -> None:
        flat = self.bring(path)
        back = np.median(np.concatenate([flat[:4].reshape(-1, 3), flat[:, :4].reshape(-1, 3)]), axis=0)
        fig = cutout(flat, back)
        ring = fig.solid[:, :2].any() or fig.solid[:, -2:].any() or fig.solid[:2].any()
        if ring:
            raise Defect("Рука або хвіст виходить за край полотна")
        inner = cv2.erode(self.head.astype(np.uint8), disk(5)).astype(bool)
        if changes(self.flat, flat, inner).sum() > 0.10 * self.head.sum():
            raise Defect("Змінилося обличчя або рука закриває голову")
        keep = self.free(self.trunk() | (fig.solid & ~self.head)).astype(bool)
        keep[self.neck[1]:] = True
        solid = fig.solid & keep
        count, marks, stats, _ = cv2.connectedComponentsWithStats(solid.astype(np.uint8), connectivity=8)
        main = 1 + int(np.argmax(stats[1:, cv2.CC_STAT_AREA])) if count > 1 else 0
        loose = np.isin(marks, [i for i in range(1, count) if i != main and stats[i][cv2.CC_STAT_AREA] < 160])
        mine, calm = solid & ~loose, self.body.solid & self.trunk()
        if (mine ^ calm).sum() < 0.03 * calm.sum():
            raise Defect("Жест не відрізняється від спокійної пози")
        if not 0.45 < mine.sum() / calm.sum() < 2.2 or abs(int(np.nonzero(mine)[0].max()) - int(np.nonzero(calm)[0].max())) > 60:
            raise Defect("Тіло має інший розмір, ніж у вибраного персонажа")
        self.save(name, fig.rgba((keep & ~cv2.dilate(loose.astype(np.uint8), disk(2)).astype(bool)).astype(np.float32)))
        self.report[name] = {"ok": True}

    def outfit(self, name: str, path: str) -> None:
        flat = self.bring(path)
        fig = cutout(flat, self.back)
        below = np.zeros((H, W), bool)
        below[self.neck[1] - 6:] = True
        mask = changes(self.flat, flat, below & (fig.solid | self.body.solid), 80)
        if mask.sum() < 0.03 * (self.body.solid & below).sum():
            raise Defect("Одягу не видно")
        if (self.body.solid & below & ~fig.solid).sum() > 0.06 * (self.body.solid & below).sum():
            raise Defect("Одяг змінив форму тіла, шар не накриє персонажа")
        mask = cv2.dilate(cv2.morphologyEx(mask.astype(np.uint8), cv2.MORPH_CLOSE, disk(7)), disk(2)).astype(np.float32)
        self.save(name, fig.rgba(soft(mask * below, 0.8)))
        self.report[name] = {"ok": True, "poses": ["idle", *self.suits(mask > 0)]}

    def suits(self, area: np.ndarray) -> list[str]:
        """Gestures under which the same clothes lie on the same place of the body. One that is not drawn is shown by a simpler one."""
        calm, out = self.layer("body_idle"), []
        for pose in GESTURES:
            shown = f"body_{pose}"
            while f"{shown}.png" not in self.files:
                shown = mascot.INSTEAD[shown]
            gap = np.abs(self.layer(shown).astype(np.int16) - calm.astype(np.int16)).max(axis=2) > 60
            if gap[area].mean() < 0.06:
                out.append(pose)
        return out

    def layer(self, name: str) -> np.ndarray:
        return cv2.imdecode(np.fromfile(self.out / f"{name}.png", dtype=np.uint8), cv2.IMREAD_UNCHANGED)

    def save(self, name: str, rgba: np.ndarray, keep: bool = True) -> None:
        part = self.out / f"{name}.png.part"
        cv2.imencode(".png", cv2.cvtColor(rgba, cv2.COLOR_RGBA2BGRA))[1].tofile(part)
        part.replace(self.out / f"{name}.png")
        if keep and f"{name}.png" not in self.files:
            self.files.append(f"{name}.png")

    def looks(self) -> None:
        """How every ready part looks on the whole character, for the eyes of the owner."""
        def stack(*names: str) -> np.ndarray:
            page = np.full((H, W, 3), 238, np.float32)
            for n in names:
                if f"{n}.png" in self.files:
                    img = self.layer(n).astype(np.float32)
                    a = img[..., 3:] / 255
                    page = img[..., :3] * a + page * (1 - a)
            return page

        for name in ["base", *[f[:-4] for f in self.files if self.report.get(f[:-4], {}).get("ok")]]:
            kind = name.split("_")[0]
            page = stack(name if kind == "body" else "body_idle", *([name] if kind == "outfit" else []), "head",
                         name if kind == "eyes" else "eyes_open", name if kind == "mouth" else "mouth_X")
            cv2.imencode(".jpg", cv2.resize(page, (W // 2, H // 2), interpolation=cv2.INTER_AREA).astype(np.uint8), [cv2.IMWRITE_JPEG_QUALITY, 88])[1].tofile(self.out / f"look_{name}.jpg")


def build(payload: dict[str, Any], out: Path) -> dict[str, Any]:
    s = Set(str(payload["base"]), out, payload.get("neck"))
    parts = list(payload.get("parts") or [])
    s.face([p for p in parts if p["kind"] in ("eyes", "mouth")])
    s.calm()
    for kind, work in (("body", s.pose), ("outfit", s.outfit)):
        for p in parts:
            if p["kind"] == kind:
                try:
                    work(p["name"], str(p["path"]))
                except Defect as why:
                    s.report[p["name"]] = {"ok": False, "why": str(why)}
    s.looks()
    return {"neck": [int(v) for v in s.neck], "files": s.files, "parts": s.report}


def make(req: Any, workdir: Path, result: Any) -> Any:
    """Entry of the adapter: only files of the work folder of the order are read."""
    p = req.payload
    root = Path(str(p.get("folder") or "")).resolve()
    try:
        for path in (p["base"], *[x["path"] for x in p.get("parts") or []]):
            if not Path(str(path)).resolve(strict=True).is_relative_to(root):
                raise Defect("Малюнок поза текою замовлення")
        data = build(p, workdir)
    except Defect as why:
        return result(ok=False, error_code="INVALID_MEDIA", error_reason=str(why))
    except (OSError, KeyError, TypeError, ValueError, cv2.error) as exc:
        return result(ok=False, error_code="INVALID_MEDIA", error_reason=f"Шари не складено: {type(exc).__name__}")
    return result(ok=True, data=json.loads(json.dumps(data)))
