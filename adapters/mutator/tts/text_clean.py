"""Make LLM storyboard text speakable: no markdown, URLs, emojis, control chars or stray newlines."""

from __future__ import annotations

import re
import unicodedata

_URL = re.compile(r"https?://\S+|www\.\S+", re.IGNORECASE)
_MARKDOWN = re.compile(r"[*_`#>|~\[\]{}<>^=+\\]+")
_BULLET = re.compile(r"(?m)^\s*(?:[-•–—]|\d+[.)])\s+")
_DROP_CATEGORIES = {"So", "Sk", "Cs", "Co", "Cn", "Cc", "Cf"}  # symbols/emoji, surrogates, control, format
_VARIATION = re.compile("[︀-️‍]")  # emoji presentation selectors, zero-width joiner


def clean_text(text: str) -> str:
    """Return single-line speakable text; keeps letters, digits and normal punctuation (.,!?;:'"-…)."""
    t = unicodedata.normalize("NFC", text or "")
    t = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", t)
    t = re.sub(r"<[^<>]+>", " ", t)
    t = re.sub(r"[#*0-9]\ufe0f?\u20e3", " ", t)
    t = _URL.sub(" ", t)
    t = _BULLET.sub(" ", t)
    t = _MARKDOWN.sub(" ", t)
    t = _VARIATION.sub("", t)
    t = "".join(ch if ch in "\n\t" or unicodedata.category(ch) not in _DROP_CATEGORIES else " " for ch in t)
    t = re.sub(r"[^\w\s.,!?;:'’“”«»…%\"–—-]", " ", t)
    t = re.sub(r"\s+", " ", t).strip()
    return re.sub(r"\s+([,.!?;:…])", r"\1", t)


def spoken_tokens(text: str) -> list[str]:
    """Tokens that are actually spoken (contain a letter or digit) — same rule as the Go core."""
    return [tok for tok in text.split() if any(ch.isalnum() for ch in tok)]


def scene_counts(scenes: list[str], words: list[dict]) -> list[int]:
    """Align cleaned text with service boundaries, including split contractions and numbers."""
    from difflib import SequenceMatcher
    from itertools import pairwise

    if not scenes:
        return []
    if len(words) < len(scenes):
        raise ValueError("Too few TTS words for the storyboard")

    def key(text):
        return "".join(c for c in text.casefold() if c.isalnum())

    expected = [key(s) for s in scenes]
    actual = [key(w["word"]) for w in words]
    offsets = [0]
    for token in actual:
        offsets.append(offsets[-1] + len(token))
    matcher = SequenceMatcher(None, "".join(expected), "".join(actual), autojunk=False)
    if matcher.ratio() < 0.7:
        raise ValueError("Incomplete or unrelated TTS word stream")
    cuts = [0]
    pos = 0
    for i, scene in enumerate(expected[:-1]):
        pos += len(scene)
        for _, a, b, x, y in matcher.get_opcodes():
            if a <= pos < b:
                target = x + (pos - a) * (y - x) / (b - a)
                candidates = range(cuts[-1] + 1, len(words) - len(scenes) + i + 2)
                cuts.append(min(candidates, key=lambda j: abs(offsets[j] - target)))
                break
    cuts.append(len(words))
    return [b - a for a, b in pairwise(cuts)]


def mark_sentences(scenes: list[str], counts: list[int], words: list[dict]) -> None:
    """Preserve text boundaries even when the TTS service omits punctuation."""
    start = 0
    for scene, count in zip(scenes, counts, strict=True):
        if start:
            words[start]["break_before"] = True
        phrases = [s for s in re.split(r'(?<=[.!?…])["”’»]*\s+', scene) if spoken_tokens(s)]
        if len(phrases) > 1:
            try:
                sizes = scene_counts(phrases, words[start:start + count])
            except ValueError:
                # A service may collapse several tokens into one. Keep the scene boundary.
                sizes = []
            cursor = start
            for size in sizes[:-1]:
                cursor += size
                words[cursor]["break_before"] = True
        start += count
