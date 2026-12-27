from __future__ import annotations

from typing import Any

HOOK_DURATION_MS = 3500

# Montage studio fonts -> (ASS family as libass reads it from data/assets/fonts, bold flag).
FONTS = {
    "Montserrat-Bold": ("Montserrat", -1),
    "Montserrat-ExtraBold": ("Montserrat ExtraBold", 0),
    "Oswald-Bold": ("Oswald", -1),
}
# Platform buttons and captions cover the lowest quarter of a 9:16 frame (CLAUDE.md UI Safe Zones).
SAFE_BOTTOM_PCT = 25
# Small, above the opening line and below the platform buttons.
NOTE_STYLE = ("Style: Note,{font},34,&H00FFFFFF,&H00FFFFFF,&H00000000,&H80000000,"
              "-1,0,0,0,100,100,0,0,1,3,1,7,70,70,215,1")


def _ass_colour(value: Any, default: str) -> str:
    """#RRGGBB -> &H00BBGGRR, the byte order ASS expects."""
    raw = str(value or "")
    if len(raw) != 7 or raw[0] != "#":
        return default
    try:
        int(raw[1:], 16)
    except ValueError:
        return default
    return f"&H00{raw[5:7]}{raw[3:5]}{raw[1:3]}".upper()


def _bounded(value: Any, default: int, low: int, high: int) -> int:
    try:
        return max(low, min(high, int(value)))
    except (TypeError, ValueError):
        return default


def subtitle_styles(font_family: str, style: dict[str, Any] | None) -> tuple[str, str]:
    """Default and Hook style lines. Without a studio style the output is the long-standing look."""
    if not style:
        return (
            (f"Style: Default,{font_family},68,&H0000FFFF,&H00FFFFFF,&H00000000,&H80000000,"
             "-1,0,0,0,100,100,0,0,1,4,2,2,120,170,500,1"),
            (f"Style: Hook,{font_family},60,&H00FFFFFF,&H00FFFFFF,&H00000000,&H80000000,"
             "-1,0,0,0,100,100,0,0,1,5,2,8,120,170,300,1"),
        )
    name, bold = FONTS.get(str(style.get("font") or ""), (font_family, -1))
    size = _bounded(style.get("size"), 68, 36, 96)
    colour = _ass_colour(style.get("color"), "&H0000FFFF")
    outline = _bounded(style.get("outline"), 4, 0, 8)
    margin = round(1920 * _bounded(style.get("pos_pct"), 26, SAFE_BOTTOM_PCT, 50) / 100)
    return (
        (f"Style: Default,{name},{size},{colour},&H00FFFFFF,&H00000000,&H80000000,"
         f"{bold},0,0,0,100,100,0,0,1,{outline},2,2,120,170,{margin},1"),
        (f"Style: Hook,{name},{round(size * 60 / 68)},&H00FFFFFF,&H00FFFFFF,&H00000000,&H80000000,"
         f"{bold},0,0,0,100,100,0,0,1,{outline + 1},2,8,120,170,300,1"),
    )


def _fmt_ass_time(ms: int) -> str:
    ms = max(0, ms)
    cs = (ms // 10) % 100
    total_sec = ms // 1000
    sec = total_sec % 60
    minutes = (total_sec // 60) % 60
    hours = total_sec // 3600
    return f"{hours}:{minutes:02d}:{sec:02d}.{cs:02d}"


def _escape_ass_text(text: str) -> str:
    return text.replace("\\", "/").replace("{", "(").replace("}", ")").replace("\n", " ").strip()


def _extract_words(transcript: dict[str, Any], offset_ms: int, limit_ms: int) -> list[tuple[int, int, str]]:
    words: list[tuple[int, int, str]] = []
    for seg in transcript.get("segments") or []:
        if not isinstance(seg, dict):
            continue
        seg_words = seg.get("words") or []
        if seg_words:
            for w in seg_words:
                txt = _escape_ass_text(str(w.get("word") or ""))
                if not txt:
                    continue
                ws = int(w.get("start_ms", 0)) - offset_ms
                we = int(w.get("end_ms", 0)) - offset_ms
                if we <= 0 or ws >= limit_ms:
                    continue
                ws = max(0, ws)
                we = min(limit_ms, max(ws + 80, we))
                words.append((ws, we, txt))
            continue

        seg_text = _escape_ass_text(str(seg.get("text") or ""))
        tokens = [t for t in seg_text.split() if t]
        if not tokens:
            continue
        ss = int(seg.get("start_ms", 0)) - offset_ms
        se = int(seg.get("end_ms", 0)) - offset_ms
        if se <= 0 or ss >= limit_ms:
            continue
        ss = max(0, ss)
        se = min(limit_ms, max(ss + 150, se))
        step = max(80, (se - ss) // len(tokens))
        for i, tok in enumerate(tokens):
            ws = ss + i * step
            we = min(se, ws + step) if i < len(tokens) - 1 else se
            if we > ws:
                words.append((ws, we, tok))
    return words


def _is_key(token: str, keys: set[str]) -> bool:
    """Numbers and the words the script marked as important get their own colour."""
    return any(ch.isdigit() for ch in token) or _bare(token) in keys


def _bare(token: str) -> str:
    return "".join(ch for ch in token.lower() if ch.isalnum())


def _caption_chunks(words: list[tuple[int, int, str]], breaks: set[int]):
    """Keep sentence and scene boundaries, avoiding a final one-word flash."""
    start = 0
    for stop, (_, end_ms, text) in enumerate(words, 1):
        terminal = text.rstrip('"”’»)').endswith((".", "!", "?", "…"))
        if stop < len(words) and not terminal:
            next_ms = words[stop][0]
            if next_ms not in breaks and next_ms - end_ms < 500:
                continue
        while start < stop:
            # A five-word tail reads better as 3+2 than 4+1.
            size = 3 if stop - start == 5 else 4
            cut = min(stop, start + size)
            yield words[start:cut]
            start = cut


def build_ass(
    transcript: dict[str, Any],
    clip_offset_ms: int,
    clip_duration_sec: float,
    hook_text: str = "",
    font_family: str = "Montserrat",
    style: dict[str, Any] | None = None,
    keywords: list[str] | None = None,
    notes: list[tuple[int, int, str]] | None = None,
) -> str:
    limit_ms = max(1000, round(clip_duration_sec * 1000))
    default_style, hook_style = subtitle_styles(font_family, style)
    head_lines = [
        "[Script Info]",
        "ScriptType: v4.00+",
        "PlayResX: 1080",
        "PlayResY: 1920",
        "WrapStyle: 0",
        "ScaledBorderAndShadow: yes",
        "",
        "[V4+ Styles]",
        (
            "Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, "
            "Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, "
            "Alignment, MarginL, MarginR, MarginV, Encoding"
        ),
        default_style,
        hook_style,
        *([NOTE_STYLE.format(font=font_family)] if notes else []),
        "",
        "[Events]",
        "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
    ]
    header = "\n".join(head_lines)

    events: list[str] = []
    clean_hook = _escape_ass_text(hook_text)
    if clean_hook:
        hook_end = min(limit_ms, HOOK_DURATION_MS)
        events.append(f"Dialogue: 1,{_fmt_ass_time(0)},{_fmt_ass_time(hook_end)},Hook,,0,0,0,,{clean_hook}")

    for start, end, text in notes or []:  # an honest label of a picture that is not the event itself
        clean, until = _escape_ass_text(text), min(limit_ms, end)
        if clean and until > start:
            events.append(f"Dialogue: 2,{_fmt_ass_time(start)},{_fmt_ass_time(until)},Note,,0,0,0,,{clean}")

    base = _ass_colour((style or {}).get("color"), "&H0000FFFF")
    accent = _ass_colour((style or {}).get("key_color"), "")
    keys = {_bare(part) for phrase in keywords or [] for part in str(phrase).split()} - {""}
    # A short pop at the start of every caption pulls the eye without moving the reading position.
    pop = "{\\fscx88\\fscy88\\t(0,110,\\fscx100\\fscy100)}" if accent else ""

    words = _extract_words(transcript, clip_offset_ms, limit_ms)
    breaks = {
        int(w["start_ms"]) - clip_offset_ms
        for seg in transcript.get("segments") or [] if isinstance(seg, dict)
        for w in seg.get("words") or [] if w.get("break_before")
    }
    for chunk in _caption_chunks(words, breaks):
        start_ms = chunk[0][0]
        end_ms = max(start_ms + 150, chunk[-1][1])
        parts = []
        for i, (ws, we, tok) in enumerate(chunk):
            # ASS karaoke durations accumulate. Include short inter-word
            # gaps and quantize absolute boundaries exactly as _fmt_ass_time.
            until = chunk[i + 1][0] if i + 1 < len(chunk) else we
            cs = max(1, until // 10 - ws // 10)
            if accent and _is_key(tok, keys):
                parts.append(f"{{\\1c{accent}&\\kf{cs}}}{tok}{{\\1c{base}&}}")
            else:
                parts.append(f"{{\\kf{cs}}}{tok}")
        line_text = pop + " ".join(parts)
        events.append(f"Dialogue: 0,{_fmt_ass_time(start_ms)},{_fmt_ass_time(end_ms)},Default,,0,0,0,,{line_text}")

    return header + "\n" + "\n".join(events) + "\n"
