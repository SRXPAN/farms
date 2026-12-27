"""Tie the spoken words back to the words on the screen.

The core sends pairs [what the viewer reads, what the voice says]: ["2024", "дві тисячі двадцять четвертому"].
Every engine splits and joins words its own way, so the pairs are matched by letters, not by counting.
"""

from __future__ import annotations

import re
from bisect import bisect_right
from difflib import SequenceMatcher
from typing import Any

SENTENCE_END = re.compile(r"[.!?…][\"”’»)]*$")
_EDGE = re.compile(r"^\W+|\W+$")
SAME = 0.7


def letters(text: str) -> str:
    return "".join(c for c in text.casefold() if c.isalnum())


def said(tokens: list[list[str]]) -> str:
    return " ".join(say for _, say in tokens)


def regroup(tokens: list[list[str]], words: list[dict[str, Any]]) -> tuple[list[dict[str, Any]], list[str]]:
    """One timed word per written word, and the written words the voice has skipped."""
    expected, actual = [letters(say) for _, say in tokens], [letters(w["word"]) for w in words]
    starts, ends = [0], [0]
    for a in actual:
        starts.append(starts[-1] + len(a))
    for e in expected:
        ends.append(ends[-1] + len(e))
    matcher = SequenceMatcher(None, "".join(expected), "".join(actual), autojunk=False)
    if not words or matcher.ratio() < SAME:
        raise ValueError("Incomplete or unrelated TTS word stream")
    codes = matcher.get_opcodes()

    def when(at: float, close: bool) -> float:
        """The time of a letter: the start of it, or the end of the one before."""
        i = bisect_right(starts, at - 1e-6 if close else at) - 1
        i = max(0, min(len(words) - 1, i))
        while not close and i + 1 < len(words) and not actual[i]:
            i += 1
        w, size = words[i], max(1, len(actual[i]))
        return w["start_ms"] + (w["end_ms"] - w["start_ms"]) * min(1.0, max(0.0, (at - starts[i]) / size))

    out: list[dict[str, Any]] = []
    missing: list[str] = []
    last = 0
    for (screen, say), a, b in zip(tokens, ends, ends[1:], strict=False):
        parts = [(x + (max(a, i) - i) * (y - x) / (j - i), x + (min(b, j) - i) * (y - x) / (j - i))
                 for tag, i, j, x, y in codes if tag in ("equal", "replace") and i < b and a < j]
        if not parts:
            missing.append(screen)
        begin = max(last, round(when(parts[0][0], False))) if parts else last
        end = max(begin + 1, round(when(parts[-1][1], True))) if parts else begin + 1
        item: dict[str, Any] = {"start_ms": begin, "end_ms": end, "word": _EDGE.sub("", screen) or screen, "shown": screen}
        if letters(say) != letters(screen):
            item["say"] = _EDGE.sub("", say)
        if out and SENTENCE_END.search(tokens[len(out) - 1][1]):
            item["break_before"] = True
        out.append(item)
        last = end
    return out, missing
