"""Spelling for letter-based Piper voices (Ukrainian).

Such a voice knows only lowercase Cyrillic letters and silently skips everything else: the first
letter of each sentence, numbers and Latin names. One written word stays one spoken word, so the
word timestamps still match the text.
"""

from __future__ import annotations

import re

_ONES = [
    "нуль", "один", "два", "три", "чотири", "п'ять", "шість", "сім", "вісім", "дев'ять", "десять", "одинадцять",
    "дванадцять", "тринадцять", "чотирнадцять", "п'ятнадцять", "шістнадцять", "сімнадцять", "вісімнадцять",
    "дев'ятнадцять",
]
_TENS = [
    "двадцять", "тридцять", "сорок", "п'ятдесят", "шістдесят", "сімдесят", "вісімдесят", "дев'яносто",
]
_HUNDREDS = [
    "сто", "двісті", "триста", "чотириста", "п'ятсот", "шістсот", "сімсот", "вісімсот", "дев'ятсот",
]
_SCALES = (
    (10**9, ("мільярд", "мільярди", "мільярдів")),
    (10**6, ("мільйон", "мільйони", "мільйонів")),
    (10**3, ("тисяча", "тисячі", "тисяч")),
)
_LATIN = {
    "sch": "ш", "tch": "ч", "sh": "ш", "ch": "ч", "th": "т", "ph": "ф", "ck": "к", "oo": "у", "ee": "і",
    "a": "а", "b": "б", "c": "к", "d": "д", "e": "е", "f": "ф", "g": "г", "h": "х", "i": "і", "j": "дж", "k": "к",
    "l": "л", "m": "м", "n": "н", "o": "о", "p": "п", "q": "к", "r": "р", "s": "с", "t": "т", "u": "у", "v": "в",
    "w": "в", "x": "кс", "y": "і", "z": "з",
}
_LETTER_NAMES = dict(zip(
    "abcdefghijklmnopqrstuvwxyz",
    [
        "ей", "бі", "сі", "ді", "і", "еф", "джі", "ейч", "ай", "джей", "кей", "ел", "ем", "ен", "оу", "пі",
        "к'ю", "ар", "ес", "ті", "ю", "ві", "дабл'ю", "екс", "вай", "зет",
    ],
    strict=True,
))
_LATIN_RE = re.compile("|".join(sorted(_LATIN, key=len, reverse=True)))
_SIGNS = {"%": "відсотків", "$": "доларів", "€": "євро", "№": "номер", "&": "і", "+": "плюс"}


def _below_thousand(n: int, feminine: bool) -> list[str]:
    out = [_HUNDREDS[n // 100 - 1]] if n >= 100 else []
    n %= 100
    if n >= 20:
        out.append(_TENS[n // 10 - 2])
        n %= 10
    if n:
        out.append({1: "одна", 2: "дві"}.get(n, _ONES[n]) if feminine else _ONES[n])
    return out


def number_words(n: int) -> list[str]:
    """Nominative cardinal: 1996 -> тисяча дев'ятсот дев'яносто шість."""
    if n == 0:
        return [_ONES[0]]
    out: list[str] = []
    for size, (one, few, many) in _SCALES:
        count, n = divmod(n, size)
        if not count:
            continue
        if count > 1:
            out += _below_thousand(count, feminine=size == 1000)
        tail = 0 if count % 100 in range(11, 15) else count % 10
        out.append(one if tail == 1 else few if tail in (2, 3, 4) else many)
    return out + _below_thousand(n, feminine=False)


def _digits(match: re.Match[str]) -> str:
    raw = match.group()
    # Phone-like strings and leading zeros are read digit by digit.
    parts = [_ONES[int(d)] for d in raw] if len(raw) > 12 or (raw[0] == "0" and len(raw) > 1) else number_words(int(raw))
    return "-" + "-".join(parts) + "-"


def _latin(match: re.Match[str]) -> str:
    raw = match.group()
    if raw.isupper() and 1 < len(raw) <= 3:  # GTA, USA, FBI
        return "-".join(_LETTER_NAMES[c.lower()] for c in raw)
    return _LATIN_RE.sub(lambda m: _LATIN[m.group()], raw.lower())


def speakable(text: str) -> str:
    """Rewrite text with the characters a letter-based Ukrainian voice can pronounce."""
    text = re.sub(r"[’ʼ`‘]", "'", text).replace("–", "—").replace("…", ".")
    text = re.sub(r"(?<=\d)[ \u00a0](?=\d{3}\b)", "", text)
    text = re.sub(r"(?<=\d)[.,](?=\d)", "-кома-", text)
    text = re.sub(r"([$€])(\d+)", r"\2\1", text)
    text = re.sub(r"[A-Za-z]+", _latin, text)
    text = re.sub(r"\d+", _digits, text)
    for sign, word in _SIGNS.items():
        text = text.replace(sign, f"-{word}-")
    text = re.sub(r"-{2,}", "-", text)
    text = re.sub(r"(?<!\S)-(?=\w)|(?<=\w)-(?!\w)", "", text)
    return re.sub(r"[«»\"“”„()\[\]]", "", text).lower()
