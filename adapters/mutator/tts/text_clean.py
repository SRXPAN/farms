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
    t = _URL.sub(" ", t)
    t = _BULLET.sub(" ", t)
    t = _MARKDOWN.sub(" ", t)
    t = _VARIATION.sub("", t)
    t = "".join(ch if ch in "\n\t" or unicodedata.category(ch) not in _DROP_CATEGORIES else " " for ch in t)
    t = re.sub(r"\s+", " ", t).strip()
    return re.sub(r"\s+([,.!?;:…])", r"\1", t)


def spoken_tokens(text: str) -> list[str]:
    """Tokens that are actually spoken (contain a letter or digit) — same rule as the Go core."""
    return [tok for tok in text.split() if any(ch.isalnum() for ch in tok)]
