"""Narration line by line: every line has its speaker, tempo and pause, and an unchanged line is not spoken again.

One narration never mixes engines. When an engine fails, the next one speaks all the lines.
"""

from __future__ import annotations

from collections.abc import Callable
from itertools import pairwise
from pathlib import Path
from typing import Any

import edge
import kokoro_tts
import local_tts
import units
import vad_trim
from protocol import AdapterRequest, emit_step
from speech_locale import lang_key
from tokens import regroup, said

Speak = Callable[[str, Path, int], tuple[list[dict[str, Any]], int]]
MODELS = Path(__file__).resolve().parents[3] / "tools" / "models"
RATES = 25  # percent; a larger change of tempo is audible


class Missing(RuntimeError):
    """An engine that cannot speak this dialogue at all, with the reason for a person."""


def checked(raw: Any) -> list[dict[str, Any]]:
    """The plan of the core. Anything else is a broken request, never a silent default."""
    if not isinstance(raw, list) or not raw:
        raise ValueError("порожній план озвучки")
    out = []
    for line in raw:
        tokens = [[str(a), str(b)] for a, b in line["tokens"]]
        if not any(c.isalnum() for c in said(tokens)) or line.get("who", "a") not in ("a", "b") or not units.KEY.fullmatch(str(line.get("key") or "")):
            raise ValueError("пошкоджена репліка плану озвучки")
        out.append({"scene": int(line["scene"]), "who": line.get("who", "a"), "tokens": tokens, "key": str(line["key"]),
                    "rate": max(-RATES, min(RATES, int(line.get("rate_pct") or 0))), "pause": max(60, min(1500, int(line.get("pause_ms") or 200)))})
    if any(b["scene"] - a["scene"] not in (0, 1) for a, b in pairwise(out)):
        raise ValueError("сцени плану озвучки не по порядку")
    return out


def counts(plan: list[dict[str, Any]]) -> list[int]:
    out: dict[int, int] = {}
    for line in plan:
        out[line["scene"]] = out.get(line["scene"], 0) + len(line["tokens"])
    return list(out.values())


def _edge(voice: str) -> Speak:
    def speak(text: str, part: Path, rate: int) -> tuple[list[dict[str, Any]], int]:
        words, _, _ = edge.synthesize_with_pool(text, [voice], f"{rate:+d}%", part, lambda *_: None)
        return words, 0
    return speak


def _engines(p: dict[str, Any], provider: str, both: bool) -> list[tuple[str, dict[str, str], Callable[[str], Speak]]]:
    """The ways to speak this plan, the wanted one first."""
    lang = lang_key(str(p.get("language") or "en"))
    guest = p.get("guest") if isinstance(p.get("guest"), dict) else {}
    out: list[tuple[str, dict[str, str], Callable[[str], Speak]]] = []
    if provider != "local":
        other = str(guest.get("voice") or "")
        for host in edge.voice_candidates(str(p.get("voice") or "").strip(), lang)[:3]:
            if not both or other and other != host:
                out.append(("edge-tts", {"a": host, "b": other}, _edge))
    if provider == "edge":
        return out
    local, other = str(p.get("local_voice") or "").strip(), str(guest.get("local_voice") or "").strip()
    if str(p.get("local_engine") or "").lower() != "piper" and lang in kokoro_tts.PHONEMES and (not local or kokoro_tts.matches_language(local, lang)):
        files = kokoro_tts.model_files(Path(str(p.get("kokoro_models_dir") or MODELS / "kokoro")))
        if files and (not both or kokoro_tts.matches_language(other, lang)):
            engine: list[Any] = []

            def kokoro(voice: str) -> Speak:
                engine[:] = engine or [kokoro_tts.load_engine(*files)]
                return lambda text, part, rate: kokoro_tts.synthesize_kokoro(text, *files, part, voice=voice, rate_pct=rate, engine=engine[0])
            out.append(("kokoro", {"a": kokoro_tts.pick_voice(local, lang, files[1]), "b": other}, kokoro))
    host = "" if kokoro_tts.KOKORO_VOICE_RE.fullmatch(local) else local
    if not both or local_tts.PIPER_VOICE_RE.fullmatch(other):
        voices: dict[Path, Any] = {}

        def piper(voice: str) -> Speak:
            model = local_tts.model_path(Path(str(p.get("local_models_dir") or MODELS / "piper")), lang, voice)
            if model not in voices:
                voices[model] = local_tts._load_voice(model)
            return lambda text, part, rate: local_tts.synthesize_local(text, model, part, rate_pct=rate, voice=voices[model],
                                                                      speaker=local_tts.speaker_of(voices[model], voice))
        out.append(("piper", {"a": host or local_tts.LOCAL_VOICES.get(lang, ""), "b": other}, piper))
    return out


def speak(req: AdapterRequest, plan: list[dict[str, Any]], provider: str, trim: dict[str, Any] | None) -> tuple[list[units.Unit], list[str]]:
    """Every line as a unit, taken from an earlier run when nothing about it has changed."""
    folder, both = Path(req.workdir) / "voice", any(line["who"] == "b" for line in plan)
    ways = _engines(req.payload, provider, both)
    if not ways:
        raise Missing("для діалогу немає другого голосу цієї мови")
    # The voice of the lines that are already recorded finishes the video, even when a preferred one is back.
    ways.sort(key=lambda way: -sum(_ready(folder, line, way[0], way[1]) is not None for line in plan))
    failures: list[str] = []
    for name, voices, build in ways:
        out: list[units.Unit] = []
        try:
            for i, line in enumerate(plan):
                voice = voices[line["who"]]
                old = _ready(folder, line, name, voices)
                if old is None:
                    emit_step(req, "RUNNING", 10 + 80 * i / len(plan), f"озвучка {name}: репліка {i + 1}/{len(plan)}")
                    old = _voice(build(voice), line, folder, name, voice, trim)
                    units.save(folder, line["key"], old)
                out.append(old)
        except Exception as exc:  # noqa: BLE001 — every failure of an engine means "try the next one"
            failures.append(f"{name} {voices['a']}: {type(exc).__name__}: {exc}"[:200])
            emit_step(req, "RUNNING", 10, f"WARN: {name} не впорався ({type(exc).__name__}), пробую інший голос")
            continue
        units.prune(folder, {line["key"] for line in plan})
        return out, failures
    raise RuntimeError("; ".join(failures)[:400])


def _ready(folder: Path, line: dict[str, Any], name: str, voices: dict[str, str]) -> units.Unit | None:
    old = units.load(folder, line["key"])
    return old if old and old.engine == name and old.voice == voices[line["who"]] else None


def _voice(build: Speak, line: dict[str, Any], folder: Path, name: str, voice: str, trim: dict[str, Any] | None) -> units.Unit:
    folder.mkdir(parents=True, exist_ok=True)
    part = folder / f"line.part.{'mp3' if name == 'edge-tts' else 'wav'}"
    cuts: list[list[int]] = []
    try:
        words, ms = build(said(line["tokens"]), part, line["rate"])
        if trim is not None:
            pcm, rate = vad_trim._decode_audio(part)
            words, _, _ = vad_trim.trim_long_pauses(part, words, ms or round(len(pcm) * 1000 / rate), cuts_out=cuts, **trim)
        pcm, rate = vad_trim._decode_audio(part)
    finally:
        part.unlink(missing_ok=True)
    shown, missing = regroup(line["tokens"], words)
    return units.crop(units.Unit(pcm, rate, shown, cuts, missing, name, voice))


def assemble(plan: list[dict[str, Any]], spoken: list[units.Unit]) -> tuple[Any, list[dict[str, Any]], list[list[int]], list[dict[str, Any]]]:
    """The one timeline: audio, words, removed pauses and the bounds of every line."""
    pcm, starts = units.join(spoken, [line["pause"] for line in plan])
    words: list[dict[str, Any]] = []
    cuts: list[list[int]] = []
    report: list[dict[str, Any]] = []
    last = 0
    for line, unit, at in zip(plan, spoken, starts, strict=True):
        for k, w in enumerate(unit.words):
            begin = max(last, round(w["start_ms"] + at))
            item = w | {"start_ms": begin, "end_ms": max(begin + 1, round(w["end_ms"] + at))}
            if k == 0 and words:
                item["break_before"] = True
            words.append(item)
            last = item["end_ms"]
        cuts += [[round(c + at), ms] for c, ms in unit.cuts]
        mine = words[-len(unit.words):]
        report.append({"scene": line["scene"], "who": line["who"], "start_ms": mine[0]["start_ms"], "end_ms": mine[-1]["end_ms"],
                       "rate_pct": line["rate"], "pause_ms": line["pause"], "reused": unit.reused, "missing": unit.missing})
    return pcm, words, cuts, report
