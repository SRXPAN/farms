"""Groups spoken words into captions: by meaning, by the measured width of the font and by reading speed.

The timing of the voice never changes. A caption that would only flash takes a neighbour in or stays into the
free pause after it. What still flashes or runs too fast is counted, not hidden.
"""

from __future__ import annotations

import re
from dataclasses import dataclass, replace
from functools import lru_cache
from itertools import pairwise
from pathlib import Path
from typing import Any

from PIL import ImageFont

FONT_DIR = Path(__file__).resolve().parents[3] / "data" / "assets" / "fonts"
FILES = {"Montserrat": "Montserrat-Bold.ttf", "Montserrat ExtraBold": "Montserrat-ExtraBold.ttf", "Oswald": "Oswald-Bold.ttf"}
ROOM = 780  # px between the side margins of the subtitles, with a little spare for the outline
FLASH_MS = 500  # a caption seen for less is not read
GAP_MS = 500  # silence that always ends a caption
WISH, MOST = 4, 7  # words in a caption
SPEED = {"en": 20.0, "de": 18.0, "uk": 17.0, "pl": 17.0, "es": 18.0, "fr": 18.0}  # signs per second people read


def _set(words: str) -> frozenset[str]:
    return frozenset(words.split())


# Words that belong to the next one.
LEAN = _set(
    "в у на з із зі до від по за під над про при для без через між біля о об і й та а але чи що як це не ні ж би бо коли якщо щоб хто цей ця це ці який яка яке які "
    "a an the of in on at to for from with by and or but as is are was were not no my your his her its our their because if when that this these some than so "
    "der die das den dem des ein eine einen einem einer im am zum zur mit von vom bei nach aus auf für über unter und oder "
    "w z ze na do od po za pod nad przy dla bez i o u "
    "el la los las un una de del al en con por para sin y "
    "le les des du au aux et dans sur avec pour sans")
UNITS = _set(
    "% ° °c € $ £ ₴ км м см мм кг г т л год хв с сек грн млн млрд тис тисяч мільйонів мільярдів років роки рік року градусів метрів кілометрів "
    "гривень доларів євро годин хвилин секунд відсотків km m cm mm kg g l h min sec s mph percent million billion thousand years year "
    "meters metres miles degrees dollars euros hours minutes seconds pounds uhr jahre jahren stunden minuten sekunden prozent millionen "
    "milliarden grad meter kilometer lat godzin minut sekund procent kilometrów złotych años horas minutos segundos por ciento ans heures")
MONTHS = _set(
    "січня лютого березня квітня травня червня липня серпня вересня жовтня листопада грудня january february march april may june july "
    "august september october november december januar februar märz mai juni juli oktober dezember stycznia lutego marca kwietnia maja "
    "czerwca lipca sierpnia września października listopada grudnia enero febrero marzo abril mayo junio julio agosto septiembre octubre "
    "noviembre diciembre janvier février mars avril juin juillet août septembre octobre novembre décembre")
TITLES = _set("dr prof mr mrs ms st nr no hr fr ing св ім вул пл просп див акад гр")  # the point after them ends nothing
ONSETS = ("sch", "ch", "ph", "th", "qu", "sz", "cz", "rz", "дз", "дж")  # signs of one sound stay together
VOWELS = "aeiouyäöüáéíóúàèìòùâêîôûаеиіоуяюєї"


@dataclass
class Word:
    start: int
    end: int
    text: str  # as the viewer reads it
    stop: bool = False  # the word before this one belongs to another scene, speaker or sentence of the plan


@dataclass
class Caption:
    words: list[Word]
    rows: list[list[int]]  # words of every line
    end: int
    last: Word  # with the point it is shown without

    @property
    def start(self) -> int:
        return self.words[0].start

    @property
    def text(self) -> str:
        return " ".join(w.text for w in self.words)


@lru_cache(maxsize=16)
def _font(family: str, size: int) -> tuple[Any, float]:
    """libass takes the size as the height of the whole line, so the letters are smaller than the number says."""
    try:
        path = str(FONT_DIR / FILES.get(family, FILES["Montserrat"]))
        up, down = ImageFont.truetype(path, 1000).getmetrics()
        return ImageFont.truetype(path, 200), size * 1000 / (up + down) / 200
    except OSError:
        return None, size * 0.55


@lru_cache(maxsize=4096)
def width(text: str, family: str, size: int) -> float:
    font, scale = _font(family, size)
    return len(text) * scale if font is None else font.getlength(text) * scale


def bare(token: str) -> str:
    return "".join(ch for ch in token.lower() if ch.isalnum() or ch in "%°€$£₴")


def shortened(a: Word, b: Word | None) -> bool:
    """A point inside «z. B.», «т. д.» or after «Dr.» is not the end of a sentence."""
    x = a.text.lower().strip("\"“”«»()")
    if not x.endswith(".") or b is None:
        return False
    after = b.text.lower().strip("\"“”«»(),;:!?")
    return bare(x) in TITLES or len(bare(x)) == 1 and bare(x).isalpha() and after.endswith(".") and bare(after).isalpha() and len(bare(after)) <= 2


def tie(a: Word, b: Word) -> int:
    """How much a break between two words hurts the meaning."""
    x, y = bare(a.text), bare(b.text)
    if shortened(a, b):
        return 70
    closed = a.text.rstrip("\"”’»)")[-1:] in ".!?…,;:—–"
    if x[-1:].isdigit() and y in MONTHS or x in MONTHS and y[:1].isdigit():
        return 60
    if closed:
        return 0
    if x[-1:].isdigit() and y in UNITS or x in ("№", "no", "nr") or x[:1].isdigit() and y in UNITS:
        return 60
    if x in LEAN:
        return 40
    first = [t.text.lstrip("\"“«(")[:1] for t in (a, b)]
    if all(c.isupper() for c in first) and len(x) > 1:
        return 45
    return 3


def exclaims(words: list[Word]) -> bool:
    """A short cry may flash: the picture and the voice say the same."""
    return len(words) <= 2 and words[-1].text.rstrip("\"”’»)").endswith(("!", "?!"))


def _rows(words: list[Word], family: str, size: int) -> tuple[list[list[int]], float] | None:
    """One or two balanced lines that fit between the margins, with the price of the break."""
    sizes = [width(w.text, family, size) for w in words]
    space = width(" ", family, size)

    def line(a: int, b: int) -> float:
        return sum(sizes[a:b]) + space * (b - a - 1)

    n = len(words)
    if line(0, n) <= ROOM:
        return [list(range(n))], 0.0
    best = None
    for k in range(1, n):
        top, low = line(0, k), line(k, n)
        if max(top, low) <= ROOM:
            price = tie(words[k - 1], words[k]) * 0.6 + abs(top - low) / ROOM * 4
            if best is None or price < best[1]:
                best = [list(range(k)), list(range(k, n))], price
    return best


def _until(words: list[Word], following: int, speed: float) -> int:
    """How long a caption stays: as long as its words sound, longer when the pause after them is free."""
    start, end = words[0].start, words[-1].end
    signs = sum(len(w.text) for w in words) + len(words) - 1
    need = max(FLASH_MS + 100, round(signs * 1000 / speed))
    end = max(end, min(start + need, following))
    return following if 0 < following - end < 200 else end  # no flicker between neighbours


def compose(words: list[Word], limit: int, lang: str = "", family: str = "Montserrat", size: int = 68) -> list[Caption]:
    speed = SPEED.get(lang[:2].lower(), 18.0)
    words = [part for w in words for part in _fit(w, family, size)]
    out: list[Caption] = []
    begin = 0
    for stop in range(1, len(words) + 1):
        if stop < len(words) and not words[stop].stop and words[stop].start - words[stop - 1].end < GAP_MS:
            continue
        out += _run(words, begin, stop, limit, speed, family, size)
        begin = stop
    return out


def _run(words: list[Word], begin: int, stop: int, limit: int, speed: float, family: str, size: int) -> list[Caption]:
    """The cheapest way to cut words between two hard borders."""
    best: dict[int, tuple[float, list[Caption]]] = {begin: (0.0, [])}
    for b in range(begin + 1, stop + 1):
        for a in range(max(begin, b - MOST), b):
            part = words[a:b]
            fits = _rows(part, family, size)
            if fits is None and b - a > 1:
                continue
            rows, price = fits or ([[0]], 0.0)
            following = words[b].start if b < len(words) else limit
            end = min(limit, _until(part, following, speed))
            n, ms = b - a, end - part[0].start
            price += 2.0 + (abs(n - WISH) ** 2) * 1.5
            if ms < FLASH_MS and not exclaims(part):
                price += 60 + (FLASH_MS - ms) / 5
            over = sum(len(w.text) for w in part) + n - 1 - speed * ms / 1000
            price += max(0.0, over) * 0.8
            if b < stop:
                price += tie(words[b - 1], words[b])
            price += sum(22 for w, after in pairwise(part) if w.text.rstrip("\"”’»)").endswith((".", "!", "?", "…")) and not shortened(w, after))
            total = best[a][0] + price
            if b not in best or total < best[b][0]:
                best[b] = total, [*best[a][1], Caption([*part[:-1], _last(part)], rows, end, part[-1])]
    return best[stop][1]


def _last(part: list[Word]) -> Word:
    """The point of «z. B.» stays, the point of a sentence goes."""
    last = part[-1]
    kept = len(part) > 1 and shortened(part[-2], last) and len(bare(last.text)) <= 2
    return replace(last, text=last.text.rstrip(",;:") if kept else clean(last.text))


def _syllables(text: str) -> list[int]:
    """Where a word may be cut: after its own hyphen or before the consonant that opens a syllable."""
    low, cuts = text.lower(), []
    for k in range(3, len(low) - 3):
        if low[k - 1] == "-":
            cuts.append(k)
        elif low[k] in VOWELS and low[k - 1] not in VOWELS and low[k - 1].isalpha():
            cuts.append(k - next((len(o) for o in ONSETS if low.endswith(o, 0, k)), 1))
    return [k for k in cuts if k >= 2 and any(c in VOWELS for c in low[:k])]


def _fit(word: Word, family: str, size: int) -> list[Word]:
    """A word wider than the frame is written with a hyphen, never squeezed. Its time is shared by the signs."""
    if width(word.text, family, size) <= ROOM:
        return [word]
    parts, rest = [], word.text
    while width(rest, family, size) > ROOM:
        cuts = _syllables(rest)
        fits = [k for k in cuts if width(rest[:k] + "-", family, size) <= ROOM]
        half = len(rest) / 2 if width(rest, family, size) < 1.8 * ROOM else len(rest)
        at = min(fits, key=lambda k: abs(k - half)) if fits else max(1, int(len(rest) * ROOM / width(rest, family, size) * 0.9))
        parts.append(rest[:at].rstrip("-") + "-")
        rest = rest[at:]
    parts.append(rest)
    signs, at, out = sum(map(len, parts)), word.start, []
    for k, text in enumerate(parts):
        end = word.end if k == len(parts) - 1 else at + (word.end - word.start) * len(text) // signs
        out.append(Word(at, max(at + 1, end), text, word.stop and k == 0))
        at = end
    return out


def report(captions: list[Caption], lang: str, family: str, size: int, limit: int) -> dict[str, Any]:
    """What a person has to look at. Every number is counted on the finished blocks."""
    speed = SPEED.get(lang[:2].lower(), 18.0)
    short, cries, fast, bad = [], 0, [], []
    peak = widest = 0.0
    longest = ""
    for i, c in enumerate(captions):
        ms = c.end - c.start
        if ms < FLASH_MS and exclaims(c.words):
            cries += 1
        elif ms < FLASH_MS:
            short.append({"at_ms": c.start, "ms": ms, "text": c.text})
        cps = len(c.text) * 1000 / max(1, ms)
        peak = max(peak, cps)
        if cps > speed * 1.15:
            fast.append({"at_ms": c.start, "cps": round(cps, 1), "text": c.text})
        for row in c.rows:
            line = width(" ".join(c.words[k].text for k in row), family, size)
            widest = max(widest, line)
        longest = max(longest, c.text, key=len)
        after = captions[i + 1].words[0] if i + 1 < len(captions) else None
        if after and not after.stop and after.start - c.last.end < GAP_MS and tie(c.last, after) >= 40:
            bad.append({"at_ms": c.end, "text": f"{c.last.text} / {after.text}"})
    return {"count": len(captions), "flashes": short[:20], "exceptions": cries, "fast": fast[:20], "splits": bad[:20],
            "overlaps": sum(b.start < a.end for a, b in pairwise(captions)), "late": sum(c.end > limit for c in captions),
            "max_cps": round(peak, 1), "limit_cps": speed, "widest_px": round(widest), "room_px": ROOM,
            "rows": max((len(c.rows) for c in captions), default=0), "longest": longest}


def clean(text: str) -> str:
    """The last word of a caption without the point the pause already shows. A question or a cry keeps its mark."""
    return re.sub(r"[.,;:]+([\"”’»)]*)$", r"\1", text) or text
