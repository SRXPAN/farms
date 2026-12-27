"""Measure the absolute limit of picture matching on labelled local pairs. No network, no paid calls.

    python evaluate.py <pairs.json> [--root <project>] [--floor 0.22]

A pair says whether a person sees the described thing in a shot. The limit is chosen on the calibration
sources only and judged on the control sources, so two cuts of one video never sit on both sides.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path
from typing import Any

from shot_match import scores

Pair = dict[str, Any]


def expand(doc: dict[str, Any]) -> list[Pair]:
    """Every description against every shot. `fits` are the right ones, `skip` are debatable."""
    known = {s["id"] for s in doc["shots"]}
    pairs = []
    for row in doc["pictures"]:
        fits, skip = set(row.get("fits", [])), set(row.get("skip", []))
        if fits & skip or not (fits | skip) <= known:
            raise ValueError(f"check the labels of: {row['text']}")
        pairs += [{"text": row["text"], "shot": s["id"], "source": s["source"], "fits": s["id"] in fits}
                  for s in doc["shots"] if s["id"] not in skip]
    return pairs


def measure(pairs: list[Pair], limit: float) -> dict[str, Any]:
    good = [p["score"] for p in pairs if p["fits"]]
    bad = [p["score"] for p in pairs if not p["fits"]]
    missed, accepted = sum(s < limit for s in good), sum(s >= limit for s in bad)
    return {"pairs": len(pairs), "good": len(good), "bad": len(bad), "missed": missed, "false_accepts": accepted,
            "missed_pct": round(100 * missed / max(1, len(good)), 1),
            "false_accept_pct": round(100 * accepted / max(1, len(bad)), 1)}


def choose(pairs: list[Pair]) -> float:
    """The limit with the smallest sum of both error rates; of equal ones the strictest."""
    steps = [n / 1000 for n in range(100, 400, 5)]
    return min(steps, key=lambda x: (measure(pairs, x)["missed_pct"] + measure(pairs, x)["false_accept_pct"], -x))


def report(pairs: list[Pair], calibration: set[str], floor: float | None = None) -> dict[str, Any]:
    ours = [p for p in pairs if p["source"] in calibration]
    control = [p for p in pairs if p["source"] not in calibration]
    if not any(p["fits"] for p in ours) or not any(p["fits"] for p in control):
        raise ValueError("both sets need labelled good pairs")
    limit = choose(ours) if floor is None else floor
    return {"limit": limit, "calibration": measure(ours, limit), "control": measure(control, limit),
            "sources": {"calibration": len(calibration & {p["source"] for p in pairs}),
                        "control": len({p["source"] for p in control})}}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("pairs", type=Path)
    ap.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[3])
    ap.add_argument("--floor", type=float)
    ap.add_argument("--show", action="store_true")
    args = ap.parse_args()
    doc = json.loads(args.pairs.read_text("utf8"))
    images, owner = [], []
    for shot in doc["shots"]:
        middle = args.root / shot["thumb"]
        for path in (middle.with_suffix(".first.jpg"), middle, middle.with_suffix(".last.jpg")):
            if path.is_file():
                images.append(str(path))
                owner.append(shot["id"])
    if missing := {s["id"] for s in doc["shots"]} - set(owner):
        raise SystemExit(f"no local stills for {len(missing)} shots")
    texts = [row["text"] for row in doc["pictures"]]
    table = scores(texts, images, args.root / "tools" / "models" / "clip")
    worst: dict[tuple[str, str], float] = {}
    for text, row in zip(texts, table, strict=True):
        for shot, value in zip(owner, row, strict=True):
            worst[text, shot] = min(worst.get((text, shot), 1.0), value or 0.0)
    pairs = [{**p, "score": worst[p["text"], p["shot"]]} for p in expand(doc)]
    if args.show:
        for p in sorted(pairs, key=lambda x: -x["score"]):
            if p["fits"] or p["score"] > 0.2:
                print("+" if p["fits"] else "-", p["score"], p["shot"], "|", p["text"])
    print(json.dumps(report(pairs, set(doc["calibration"]), args.floor), ensure_ascii=False, indent=1))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
