"""One immutable layer selection per scene. Keep E4's blinks, visemes and motion."""
from __future__ import annotations

import hashlib
import json
import re
from typing import Any

import mascot
from host import Act, Voice, face


class Dressed(mascot.Character):
    def __init__(self, base: mascot.Character, art: dict[str, str], act: Act):
        super().__init__(base.source, base.hue)
        self.art, self.act = art, act
        for key in ("outfit", "pose", "expression", "prop"):
            if name := art.get(key):
                if not re.fullmatch(r"[a-z][a-zA-Z0-9_-]{0,60}\.png", name):
                    raise ValueError("Недопустима назва шару")
                self.layer(name[:-4])

    def actual(self, name: str) -> str:
        while not (self.source / f"{name}.png").is_file() and name in mascot.INSTEAD:
            name = mascot.INSTEAD[name]
        return name

    def body_name(self, pose: str) -> str:
        if self.art.get("pose") and pose == ("hold" if self.act.prop else self.act.pose):
            return self.art["pose"][:-4]
        return self.actual(f"body_{pose}")

    def body(self, pose):
        key = ("dressed", pose, "body")
        if key not in self.cache:
            layer = self.layer(self.body_name(pose))
            if outfit := self.art.get("outfit"):
                layer = mascot.over(layer, self.layer(outfit[:-4]))
            self.cache[key] = layer
        return self.cache[key]

    def eyes_name(self, eyes: str) -> str:
        if self.art.get("expression") and eyes not in ("closed", "right", "left"):
            return self.art["expression"][:-4]
        return self.actual(f"eyes_{eyes}")

    def head(self, eyes, mouth):
        key = (eyes, mouth)
        if key not in self.cache:
            top = mascot.over(self.layer("head"), self.layer(self.eyes_name(eyes)))
            self.cache[key] = mascot.over(top, self.layer(f"mouth_{mouth}"))
        return self.cache[key]

    def prop(self, name):
        if custom := self.art.get("prop"):
            return self.layer(custom[:-4])
        return super().prop(name)


def dress(base: mascot.Character, mark: str, art: dict[str, str], act: Act, voice: Voice,
          record: dict[str, Any]) -> tuple[Dressed, str]:
    who = Dressed(base, art, act)
    names = {"head"}
    for frame in range(act.first, act.last):
        pose, eyes, mouth = face(act, voice, frame)
        names.update((who.body_name(pose), who.eyes_name(eyes), who.actual(f"mouth_{mouth}")))
    files = {f"{name}.png" for name in names}
    if outfit := art.get("outfit"):
        files.add(outfit)
    if act.prop and who.prop(act.prop) is not None:
        files.add(art.get("prop") or f"prop_{act.prop}.png")
    record["layers"] = sorted(files)
    record["fallback"] = art.get("fallback", "")
    return who, hashlib.sha256((mark + json.dumps(art, sort_keys=True)).encode()).hexdigest()
