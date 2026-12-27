"""Draw the built-in mascots as SVG and rasterize their layers into config/mascots/<id>/.

Only needed after changing the art. Uses the Playwright of the publisher adapter and system Edge:
  adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 scripts/build_mascots.py
Every shape is drawn here, so the pictures carry no third-party rights.
"""

from __future__ import annotations

import json
import sys
from pathlib import Path

W, H = 640, 760
INK = "#1d1633"
MOUTHS = "XABCDEF"  # Hanna-Barbera set: X rest, A m/b/p, B k/s/t, C e, D a, E o, F u/w
RESTS = ("flat", "sad")  # a closed mouth that does not smile
EYES = ("open", "closed", "happy", "wide", "left", "right", "up", "squint", "sad", "angry")
POSES = ("idle", "point", "wave", "cheer", "think", "shrug", "hold")
DROP = 42  # the head sits this much lower than it is drawn, overlapping the collar


def limb(d: str, fill: str, width: int = 54) -> str:
    return (f'<path d="{d}" fill="none" stroke="{INK}" stroke-width="{width + 14}" stroke-linecap="round" stroke-linejoin="round"/>'
            f'<path d="{d}" fill="none" stroke="{fill}" stroke-width="{width}" stroke-linecap="round" stroke-linejoin="round"/>')


def hand(x: int, y: int, fill: str, r: int = 36) -> str:
    return f'<circle cx="{x}" cy="{y}" r="{r}" fill="{fill}" stroke="{INK}" stroke-width="7"/>'


def pointing(x: int, y: int, fill: str) -> str:
    return limb(f"M{x} {y} L{x + 34} {y - 46}", fill, 20) + hand(x, y, fill, 34)


def arms(pose: str, fill: str, glove: str) -> str:
    left_down = limb("M232 560 Q168 610 190 672", fill) + hand(192, 684, glove)
    right_down = limb("M408 560 Q472 610 450 672", fill) + hand(448, 684, glove)
    return {
        "idle": left_down + right_down,
        "point": left_down + limb("M408 560 Q500 590 552 510", fill) + pointing(560, 498, glove),
        "wave": left_down + limb("M408 560 Q520 580 562 470", fill) + hand(566, 456, glove, 42)
        + f'<path d="M604 404 q22 20 20 50 M580 386 q-2 -6 -8 -10" fill="none" stroke="{INK}" stroke-width="7" stroke-linecap="round"/>',
        "cheer": limb("M232 560 Q120 580 78 470", fill) + hand(74, 456, glove, 42)
        + limb("M408 560 Q520 580 562 470", fill) + hand(566, 456, glove, 42),
        "think": left_down + limb("M412 566 Q548 640 500 540", fill) + limb("M492 530 L470 498", glove, 20) + hand(498, 532, glove, 38),
        "shrug": limb("M232 560 Q150 640 92 566", fill) + hand(84, 552, glove, 40)
        + limb("M408 560 Q490 640 548 566", fill) + hand(556, 552, glove, 40),
        "hold": left_down + limb("M408 560 Q490 620 536 566", fill) + hand(544, 556, glove, 38),
    }[pose]


def props() -> dict[str, str]:
    """Things in the raised hand of the «hold» pose. The fingers close over them."""
    fingers = "".join(f'<path d="M{x} {y} q18 -8 30 4" fill="none" stroke="{INK}" stroke-width="7" stroke-linecap="round"/>' for x, y in ((520, 546), (522, 564)))
    return {
        "card": f'<g transform="rotate(8 548 470)"><rect x="470" y="380" width="152" height="170" rx="18" fill="#fff" stroke="{INK}" stroke-width="8"/>'
                f'<rect x="492" y="404" width="108" height="16" rx="8" fill="#2f7bff"/><path d="M494 446 H598 M494 474 H598 M494 502 H560" stroke="{INK}" stroke-width="9" '
                f'stroke-linecap="round" opacity=".55"/></g>{fingers}',
        "lens": f'<path d="M548 552 L548 486" stroke="{INK}" stroke-width="34" stroke-linecap="round"/><path d="M548 552 L548 486" stroke="#ffb020" stroke-width="20" stroke-linecap="round"/>'
                f'<circle cx="548" cy="420" r="66" fill="#bfe6ff" fill-opacity=".45" stroke="{INK}" stroke-width="30"/><circle cx="548" cy="420" r="66" fill="none" stroke="#ffb020" stroke-width="16"/>'
                f'<path d="M514 402 Q526 376 552 374" fill="none" stroke="#fff" stroke-width="10" stroke-linecap="round"/>{fingers}',
    }


def torso(c: dict) -> str:
    legs = "".join(f'<ellipse cx="{x}" cy="722" rx="56" ry="28" fill="{c["glove"]}" stroke="{INK}" stroke-width="7"/>' for x in (268, 372))
    return (f'{legs}<path d="M320 470 C420 470 446 560 440 640 Q434 712 320 712 Q206 712 200 640 C194 560 220 470 320 470Z" '
            f'fill="url(#body)" stroke="{INK}" stroke-width="8"/>{c["chest"]}')


def head_round(c: dict) -> str:
    return (f'{c["ears"]}<path d="M320 96 C468 96 528 184 528 282 C528 398 432 452 320 452 C208 452 112 398 112 282 C112 184 172 96 320 96Z" '
            f'fill="url(#head)" stroke="{INK}" stroke-width="8"/>{c["face"]}')


def headphones(cup: str) -> str:
    return (f'<path d="M122 270 C116 20 524 20 518 270" fill="none" stroke="{INK}" stroke-width="40" stroke-linecap="round"/>'
            f'<path d="M122 270 C116 20 524 20 518 270" fill="none" stroke="{cup}" stroke-width="24" stroke-linecap="round"/>'
            + "".join(f'<rect x="{x}" y="222" width="62" height="122" rx="28" fill="{cup}" stroke="{INK}" stroke-width="8"/>'
                      f'<rect x="{x + 17}" y="250" width="28" height="66" rx="14" fill="#fff" opacity=".45"/>' for x in (84, 494)))


CAT_EARS = "".join(
    f'<path d="{outer}" fill="url(#head)" stroke="{INK}" stroke-width="8" stroke-linejoin="round"/><path d="{inner}" fill="#ff9fb6"/>'
    for outer, inner in (("M146 206 L140 34 Q142 18 158 28 L286 112Z", "M168 160 L166 74 L230 116Z"),
                         ("M494 206 L500 34 Q498 18 482 28 L354 112Z", "M472 160 L474 74 L410 116Z")))
WHISKERS = f'<path d="M92 330 L150 336 M96 372 L152 366 M548 330 L490 336 M544 372 L488 366" stroke="{INK}" stroke-width="6" stroke-linecap="round"/>'
CHEEKS = '<ellipse cx="182" cy="346" rx="30" ry="19" fill="#ff7d9d" opacity=".55"/><ellipse cx="458" cy="346" rx="30" ry="19" fill="#ff7d9d" opacity=".55"/>'
SHINE = '<path d="M196 160 Q236 124 296 120" fill="none" stroke="#fff" stroke-width="16" stroke-linecap="round" opacity=".5"/>'

PACKS = {
    "neko": {
        "name": "Неко", "head": ("#8f7bff", "#5b45d6"), "body": ("#7a64f2", "#4a36b8"), "arm": "#6b55e4", "glove": "#ffffff",
        "ears": CAT_EARS, "iris": "#19b8b0", "screen": False,
        "face": f'<ellipse cx="320" cy="368" rx="112" ry="66" fill="#fff" opacity=".92"/>{CHEEKS}{SHINE}{WHISKERS}'
                f'<path d="M300 316 h40 q8 0 3 8 l-16 17 q-7 7 -14 0 l-16 -17 q-5 -8 3 -8z" fill="#ff7d9d" stroke="{INK}" stroke-width="5"/>'
                + headphones("#22c7bd"),
        "chest": f'<path d="M320 520 q70 0 74 82 q0 76 -74 76 q-74 0 -74 -76 q4 -82 74 -82z" fill="#fff" opacity=".9"/>'
                 f'<path d="M334 552 l-38 58 h26 l-12 46 46 -64 h-28 l20 -40z" fill="#22c7bd" stroke="{INK}" stroke-width="5" stroke-linejoin="round"/>',
        "host": "a witty cartoon cat with headphones, quick and curious",
    },
    "bolt": {
        "name": "Болт", "head": ("#f3f7ff", "#a9bbdc"), "body": ("#e6eefc", "#93a7cc"), "arm": "#b7c6e2", "glove": "#2f7bff",
        "iris": "#4df3ff", "screen": True,
        "ears": f'<path d="M320 100 V44" stroke="{INK}" stroke-width="14"/><circle cx="320" cy="34" r="24" fill="#ffb020" stroke="{INK}" stroke-width="8"/>'
                + "".join(f'<rect x="{x}" y="222" width="58" height="112" rx="22" fill="#2f7bff" stroke="{INK}" stroke-width="8"/>' for x in (74, 508)),
        "face": f'<rect x="160" y="156" width="320" height="250" rx="92" fill="#101a3a" stroke="{INK}" stroke-width="8"/>'
                '<path d="M200 206 Q232 176 292 176" fill="none" stroke="#fff" stroke-width="12" stroke-linecap="round" opacity=".28"/>' + SHINE.replace("160", "146").replace("124", "118"),
        "chest": f'<rect x="256" y="536" width="128" height="86" rx="24" fill="#101a3a" stroke="{INK}" stroke-width="7"/>'
                 '<path d="M274 580 h22 l12 -24 18 44 14 -20 h28" fill="none" stroke="#4df3ff" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/>',
        "host": "a friendly robot reporter, precise and a little cheeky",
    },
    "foxy": {
        "name": "Фоксі", "head": ("#ffa24a", "#ef6a1f"), "body": ("#ff9440", "#dc5a14"), "arm": "#f47a2c", "glove": "#3a2540",
        "iris": "#2f9e44", "screen": False,
        "ears": CAT_EARS.replace("#ff9fb6", "#3a2540"),
        "face": f'<path d="M320 300 C390 232 500 250 520 312 C504 404 420 446 320 446 C220 446 136 404 120 312 C140 250 250 232 320 300Z" fill="#fff6ea"/>{CHEEKS}{SHINE}'
                f'<ellipse cx="320" cy="326" rx="27" ry="19" fill="{INK}"/><ellipse cx="312" cy="319" rx="9" ry="5" fill="#fff" opacity=".6"/>',
        "chest": f'<path d="M206 498 Q320 556 434 498 L426 548 Q320 602 214 548Z" fill="#22c7bd" stroke="{INK}" stroke-width="7" stroke-linejoin="round"/>'
                 f'<path d="M362 560 l52 74 -44 14 -36 -78z" fill="#1aa79e" stroke="{INK}" stroke-width="7" stroke-linejoin="round"/>',
        "host": "a sly fox storyteller, warm and playful",
    },
}


LOOKS = {"left": (-20, 0), "right": (12, 0), "up": (0, -22)}


def brows(kind: str, colour: str) -> str:
    d = {"sad": "M182 206 Q214 172 270 162 M458 206 Q426 172 370 162", "angry": "M182 156 Q226 166 276 200 M458 156 Q414 166 364 200",
         "squint": "M186 192 Q232 182 280 196 M360 168 Q406 142 456 160"}[kind]
    return f'<path d="{d}" fill="none" stroke="{colour}" stroke-width="13" stroke-linecap="round"/>'


def eyes(kind: str, c: dict) -> str:
    out = []
    glow = c["screen"]
    if kind in LOOKS or kind in ("squint", "sad", "angry"):
        dx, dy = LOOKS.get(kind, (0, 6))
        for x in (236, 404):
            lid = 26 if kind == "squint" else 48
            if glow:
                out.append(f'<ellipse cx="{x + dx}" cy="{264 + dy * .7:g}" rx="34" ry="{min(lid, 44)}" fill="{c["iris"]}"/>')
            else:
                out.append(f'<ellipse cx="{x}" cy="262" rx="46" ry="{lid}" fill="#fff" stroke="{INK}" stroke-width="7"/>'
                           f'<circle cx="{x + 4 + dx}" cy="{264 + dy}" r="{min(lid - 4, 28)}" fill="{c["iris"]}"/><circle cx="{x + 4 + dx}" cy="{264 + dy}" r="15" fill="{INK}"/>'
                           f'<circle cx="{x + 13 + dx}" cy="{252 + dy}" r="8" fill="#fff"/>')
        if kind not in LOOKS:
            inside = f'<g transform="translate(64 62) scale(.8)">{brows(kind, c["iris"])}</g>'  # the brows of a robot glow on its screen
            out.append(inside if glow else brows(kind, INK))
        return "".join(out)
    for x in (236, 404):
        if kind in ("closed", "happy"):
            d = f"M{x - 38} 262 Q{x} 292 {x + 38} 262" if kind == "closed" else f"M{x - 38} 276 Q{x} 214 {x + 38} 276"
            out.append(f'<path d="{d}" fill="none" stroke="{c["iris"] if glow else INK}" stroke-width="15" stroke-linecap="round"/>')
        elif glow:
            ry = 46 if kind == "open" else 56
            out.append(f'<ellipse cx="{x}" cy="258" rx="34" ry="{ry}" fill="{c["iris"]}"/><circle cx="{x + 11}" cy="238" r="11" fill="#fff"/>')
        else:
            ry, iris = (54, 32) if kind == "open" else (64, 26)
            out.append(f'<ellipse cx="{x}" cy="254" rx="46" ry="{ry}" fill="#fff" stroke="{INK}" stroke-width="7"/>'
                       f'<circle cx="{x + 4}" cy="258" r="{iris}" fill="{c["iris"]}"/><circle cx="{x + 4}" cy="258" r="{iris - 13}" fill="{INK}"/>'
                       f'<circle cx="{x + 15}" cy="242" r="11" fill="#fff"/><circle cx="{x - 9}" cy="274" r="6" fill="#fff"/>')
    if kind == "wide" and not glow:
        out.append(f'<path d="M190 170 Q232 146 272 168 M368 168 Q408 146 450 170" fill="none" stroke="{INK}" stroke-width="12" stroke-linecap="round"/>')
    return "".join(out)


def mouth(shape: str, c: dict) -> str:
    y, inner = 384 if not c["screen"] else 350, "#7a1230"
    if shape in RESTS:
        d = f"M282 {y} H358" if shape == "flat" else f"M280 {y + 14} Q320 {y - 20} 360 {y + 14}"
        return f'<path d="{d}" fill="none" stroke="{c["iris"] if c["screen"] else INK}" stroke-width="{13 if c["screen"] else 9}" stroke-linecap="round"/>'
    if c["screen"]:
        rx, ry = {"X": (0, 0), "A": (0, 0), "B": (44, 10), "C": (44, 19), "D": (48, 31), "E": (31, 27), "F": (18, 17)}[shape]
        if not rx:
            d = f"M276 {y - 6} Q320 {y + 26} 364 {y - 6}" if shape == "X" else f"M284 {y + 4} H356"
            return f'<path d="{d}" fill="none" stroke="{c["iris"]}" stroke-width="13" stroke-linecap="round"/>'
        return f'<rect x="{320 - rx}" y="{y - ry}" width="{2 * rx}" height="{2 * ry}" rx="{min(rx, ry)}" fill="{c["iris"]}"/>'
    line = f'fill="none" stroke="{INK}" stroke-width="9" stroke-linecap="round"'
    if shape == "X":
        return f'<path d="M272 {y - 12} Q296 {y + 16} 320 {y - 8} Q344 {y + 16} 368 {y - 12}" {line}/>'
    if shape == "A":
        return f'<path d="M282 {y} Q320 {y + 8} 358 {y}" {line}/>'
    if shape == "B":
        return (f'<rect x="276" y="{y - 14}" width="88" height="28" rx="14" fill="#fff" stroke="{INK}" stroke-width="8"/>'
                f'<path d="M282 {y} H358" stroke="{INK}" stroke-width="4"/>')
    if shape in "CD":
        depth, half = (34, 46) if shape == "C" else (62, 54)
        clip = f"M{320 - half} {y - 14} Q320 {y - 22} {320 + half} {y - 14} Q{320 + half - 4} {y + depth} 320 {y + depth} Q{320 - half + 4} {y + depth} {320 - half} {y - 14}Z"
        return (f'<clipPath id="m"><path d="{clip}"/></clipPath><path d="{clip}" fill="{inner}"/><g clip-path="url(#m)">'
                f'<rect x="250" y="{y - 26}" width="140" height="20" fill="#fff"/><ellipse cx="320" cy="{y + depth}" rx="36" ry="{depth // 2}" fill="#ff6f8f"/></g>'
                f'<path d="{clip}" fill="none" stroke="{INK}" stroke-width="8" stroke-linejoin="round"/>')
    rx, ry = (31, 33) if shape == "E" else (19, 21)
    return (f'<ellipse cx="320" cy="{y + 8}" rx="{rx}" ry="{ry}" fill="{inner}" stroke="{INK}" stroke-width="9"/>')


def svg(c: dict, content: str) -> str:
    grads = "".join(f'<linearGradient id="{k}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{c[k][0]}"/>'
                    f'<stop offset="1" stop-color="{c[k][1]}"/></linearGradient>' for k in ("head", "body"))
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}"><defs>{grads}</defs>{content}</svg>'


def low(content: str) -> str:
    return f'<g transform="translate(0 {DROP})">{content}</g>'


def layers(c: dict) -> dict[str, str]:
    out = {f"body_{p}": svg(c, arms(p, c["arm"], c["glove"]) + torso(c)) for p in POSES}
    out["head"] = svg(c, low(head_round(c)))
    out |= {f"eyes_{k}": svg(c, low(eyes(k, c))) for k in EYES}
    out |= {f"mouth_{m}": svg(c, low(mouth(m, c))) for m in (*MOUTHS, *RESTS)}
    out |= {f"prop_{k}": svg(c, code) for k, code in props().items()}
    out["preview"] = svg(c, arms("wave", c["arm"], c["glove"]) + torso(c) + low(head_round(c) + eyes("open", c) + mouth("C", c)))
    return out


def main() -> int:
    from playwright.sync_api import sync_playwright

    root = Path(__file__).resolve().parents[1] / "config" / "mascots"
    with sync_playwright() as p:
        browser = p.chromium.launch(channel="msedge", headless=True)
        page = browser.new_page(viewport={"width": W, "height": H})
        for pack, c in PACKS.items():
            folder = root / pack
            folder.mkdir(parents=True, exist_ok=True)
            for name, code in layers(c).items():
                page.set_content(f'<body style="margin:0;background:transparent">{code}</body>')
                target = folder / f"{name}.png"
                page.screenshot(path=str(target), omit_background=True)
            meta = {"id": pack, "name": c["name"], "host": c["host"], "width": W, "height": H, "neck": [320, 452 + DROP], "motion": "full"}
            (folder / "mascot.json").write_text(json.dumps(meta, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        browser.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
