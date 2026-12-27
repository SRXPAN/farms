"""TTS adapter: narration text -> audio + word-level timestamps (words.json). No GPU.

provider (payload, from TTS_PROVIDER in .env):
  edge  — edge-tts (Microsoft service) with a per-language voice pool;
  local — compatible Kokoro voice when installed, otherwise Piper, entirely on CPU;
  auto  — edge-tts first, then the local chain when the voice pool is exhausted.
stdin: AdapterRequest JSON {text, voice?, language?, rate?, provider?, local_models_dir?, kokoro_models_dir?, local_voice?,
       local_engine? ("piper" skips Kokoro), vad_trim?, vad_max_pause_ms? (200..500)}.
"""

from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path
from typing import Any

from pydantic import ValidationError

import edge
import kokoro_tts
import lines
import local_tts
import units
import vad_trim
from protocol import AdapterRequest, AdapterResult, atomic_finalize, emit, emit_step, force_utf8_stdio
from speech_locale import lang_key
from text_clean import clean_text, mark_sentences, scene_counts, spoken_tokens
from tokens import regroup, said

PROVIDERS = {"auto", "edge", "local"}


def pick_voice(payload: dict[str, Any]) -> str:
    """First edge-tts voice to try (brand voice_id, else the language's default)."""
    return edge.voice_candidates(str(payload.get("voice") or "").strip(), str(payload.get("language") or "en"))[0]


def probe_ms(path: Path) -> int:
    proc = subprocess.run(
        ["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", str(path)],
        timeout=8,
        capture_output=True,
        text=True,
        check=False,
    )
    try:
        return round(float(proc.stdout.strip()) * 1000)
    except ValueError:
        return 0


def validate_words(words, duration_ms):
    last = 0
    if not words or duration_ms <= 0:
        raise ValueError("TTS: missing audio or timestamps")
    for item in words:
        if not item["word"].strip() or not last <= item["start_ms"] < item["end_ms"] <= duration_ms:
            raise ValueError(f"TTS: invalid timestamp {item} for {duration_ms} ms")
        last = item["end_ms"]


def _pause_ms(payload: dict[str, Any]) -> int:
    """Longest pause kept as is, set per brand in the Node Studio (200..500 ms)."""
    try:
        value = int(payload.get("vad_max_pause_ms") or 300)
    except (TypeError, ValueError):
        return 300
    return max(200, min(500, value))


def _keep_ms(payload: dict[str, Any], max_pause: int) -> int:
    """Silence left inside a trimmed pause, set per brand in the voice studio (80..200 ms)."""
    try:
        value = int(payload.get("vad_keep_pause_ms") or 120)
    except (TypeError, ValueError):
        value = 120
    return max(80, min(200, max_pause - 20, value))


def _finish(
    req: AdapterRequest,
    audio_part: Path,
    final_name: str,
    words: list[dict[str, Any]],
    duration_ms: int,
    engine: str,
    voice: str,
    failures: list[str],
) -> AdapterResult:
    trimmed_ms = 0
    cuts: list[list[int]] = []
    if (trim := _trim(req.payload)) is not None:
        try:
            words, duration_ms, trimmed_ms = vad_trim.trim_long_pauses(audio_part, words, duration_ms, cuts_out=cuts, **trim)
        except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as exc:
            emit_step(req, "RUNNING", 95, f"WARN: VAD trim пропущено ({type(exc).__name__})")
            trimmed_ms, cuts = 0, []
    validate_words(words, duration_ms)
    extra: dict[str, Any] = {}
    if plan := req.payload.get("lines"):
        words, duration_ms, extra = _whole(audio_part, plan, words)
        validate_words(words, duration_ms)
        counts = lines.counts(plan)
    else:
        counts = scene_counts(req.payload.get("scenes", []), words)
        scenes = req.payload.get("scenes") or [clean_text(str(req.payload.get("text") or ""))]
        mark_sentences(scenes, counts or [len(words)], words)
    return _store(req, audio_part, final_name, words, duration_ms, engine, voice, failures, counts, cuts, trimmed_ms, extra)


def _trim(payload: dict[str, Any]) -> dict[str, Any] | None:
    """Settings of the pause trimmer, None when the brand has switched it off."""
    if not bool(payload.get("vad_trim", True)):
        return None
    folder = Path(str(payload.get("silero_models_dir") or Path(__file__).resolve().parents[3] / "tools/models/silero"))
    return {"silero_dir": folder, "max_pause_ms": _pause_ms(payload), "keep_pause_ms": _keep_ms(payload, _pause_ms(payload))}


def _whole(audio: Path, plan: list[dict[str, Any]], words: list[dict[str, Any]]) -> tuple[list[dict[str, Any]], int, dict[str, Any]]:
    """The words of the screen on a narration spoken in one piece, with the planned pauses between its scenes."""
    shown, missing = regroup([t for line in plan for t in line["tokens"]], words)
    firsts, at = [], 0
    for line in plan:
        firsts.append(at)
        at += len(line["tokens"])
    pcm, rate = vad_trim._decode_audio(audio)
    joints = [(i, before["pause"]) for i, before in zip(firsts[1:], plan, strict=False)]
    for i in firsts[1:]:
        shown[i]["break_before"] = True
    pcm = units.stretch(pcm, rate, shown, joints, plan[-1]["pause"])
    vad_trim._write_atomic(audio, pcm, rate)
    report = [{"scene": line["scene"], "who": "a", "start_ms": shown[a]["start_ms"], "end_ms": shown[a + len(line["tokens"]) - 1]["end_ms"],
               "rate_pct": 0, "pause_ms": line["pause"], "reused": False} for line, a in zip(plan, firsts, strict=True)]
    return shown, round(len(pcm) * 1000 / rate), {"mode": "whole", "lines": report, "missing": missing}


def run_lines(req: AdapterRequest, plan: list[dict[str, Any]], provider: str) -> AdapterResult:
    """Line by line. A dialogue without a second voice needs a person, not another try."""
    try:
        spoken, failures = lines.speak(req, plan, provider, _trim(req.payload))
    except lines.Missing as exc:
        return AdapterResult(ok=False, error_code="NEEDS_HUMAN", error_reason=str(exc))
    except RuntimeError as exc:
        return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc)[:400])
    pcm, words, cuts, report = lines.assemble(plan, spoken)
    rate, part = spoken[0].rate, Path(req.workdir) / "narration.part.wav"
    vad_trim._write_atomic(part, pcm, rate)
    duration = round(len(pcm) * 1000 / rate)
    validate_words(words, duration)
    host = next((u for u, line in zip(spoken, plan, strict=True) if line["who"] == "a"), spoken[0])
    guest = next((u.voice for u, line in zip(spoken, plan, strict=True) if line["who"] == "b"), "")
    extra = {"mode": "lines", "lines": report, "missing": [m for u in spoken for m in u.missing], "guest_voice": guest,
             "synthesized": sum(not u.reused for u in spoken)}
    return _store(req, part, "narration.wav", words, duration, host.engine, host.voice, failures, lines.counts(plan), cuts,
                  sum(ms for _, ms in cuts), extra)


def _store(req: AdapterRequest, audio_part: Path, final_name: str, words: list[dict[str, Any]], duration_ms: int, engine: str,
           voice: str, failures: list[str], counts: list[int], cuts: list[list[int]], trimmed_ms: int, extra: dict[str, Any]) -> AdapterResult:
    workdir = Path(req.workdir)
    audio = atomic_finalize(audio_part, workdir / final_name)
    for old in ("narration.mp3", "narration.wav"):  # the narration of another engine is not the current one
        if old != final_name:
            (workdir / old).unlink(missing_ok=True)
    words_part = workdir / "words.part.json"
    words_part.write_text(json.dumps(words, ensure_ascii=False), encoding="utf-8")
    words_path = atomic_finalize(words_part, workdir / "words.json")
    emit_step(
        req,
        "DONE",
        100,
        f"озвучено {engine}/{voice}: {len(words)} слів, {duration_ms / 1000:.1f} с",
        artifact=str(audio),
    )
    return AdapterResult(
        ok=True,
        data={
            "audio_path": str(audio),
            "words_path": str(words_path),
            "duration_ms": duration_ms,
            "vad_trimmed_ms": trimmed_ms,
            "vad_cuts": cuts,
            "voice": voice,
            "engine": engine,
            "word_count": len(words),
            "scene_word_counts": counts,
            "fallbacks": failures,
            **extra,
        },
    )


def _dry_result(req: AdapterRequest, provider: str, voice: str) -> AdapterResult:
    emit_step(req, "DONE", 100, f"dry-run TTS ({provider}, {voice})")
    return AdapterResult(ok=True, data={"dry_run": True, "voice": voice, "provider": provider})


def run_local(req: AdapterRequest, text: str, failures: list[str]) -> AdapterResult:
    p = req.payload
    lang = lang_key(str(p.get("language") or "en"))
    local_override = str(p.get("local_voice") or "").strip()
    rate_pct = local_tts.rate_percent(str(p.get("rate") or "+0%"))
    part = Path(req.workdir) / "narration.part.wav"

    # The two engines have separate voice namespaces. Never pass af_heart to Piper.
    kokoro_voice = kokoro_tts.matches_language(local_override, lang)
    kokoro_failure = ""
    piper_only = str(p.get("local_engine") or "").lower() == "piper"
    if lang in kokoro_tts.PHONEMES and not piper_only and (not local_override or kokoro_voice):
        kokoro_dir = Path(
            str(p.get("kokoro_models_dir") or Path(__file__).resolve().parents[3] / "tools/models/kokoro")
        )
        if files := kokoro_tts.model_files(kokoro_dir):
            try:
                kvoice = kokoro_tts.pick_voice(local_override, lang, files[1])
                if req.dry_run:
                    return _dry_result(req, "local", kvoice)
                emit_step(req, "RUNNING", 50, f"локальна озвучка Kokoro-ONNX на CPU ({kvoice})")
                words, dur = kokoro_tts.synthesize_kokoro(
                    text,
                    files[0],
                    files[1],
                    part,
                    voice=kvoice,
                    rate_pct=rate_pct,
                    scenes=p.get("scenes"),
                    on_sentence=lambda i, n: emit_step(req, "RUNNING", 50 + 45 * i / n, f"Kokoro: речення {i}/{n}"),
                )
                validate_words(words, dur)
            except Exception as exc:  # noqa: BLE001 — fall back to Piper CPU
                part.unlink(missing_ok=True)
                kokoro_failure = type(exc).__name__
            else:
                return _finish(req, part, "narration.wav", words, dur, "kokoro", kvoice, failures)
        elif kokoro_voice:
            kokoro_failure = "missing model files"
        if kokoro_failure:
            failures = [*failures, f"Kokoro: {kokoro_failure}"]
            emit_step(req, "RUNNING", 50, "WARN: Kokoro недоступний, пробую Piper на CPU")

    piper_voice = "" if kokoro_voice else local_override
    if req.dry_run:
        return _dry_result(req, "local", piper_voice or local_tts.LOCAL_VOICES.get(lang, ""))
    models_dir = Path(str(p.get("local_models_dir") or Path(__file__).resolve().parents[3] / "tools/models/piper"))
    try:
        model = local_tts.model_path(models_dir, lang, piper_voice)
    except FileNotFoundError as exc:
        return AdapterResult(
            ok=False, error_code="TRANSIENT_ERROR", error_reason="; ".join([str(exc), *failures])[:400]
        )
    emit_step(req, "RUNNING", 50, f"локальна озвучка Piper на CPU ({model.stem})")
    try:
        words, dur = local_tts.synthesize_local(
            text,
            model,
            part,
            scenes=p.get("scenes"),
            rate_pct=rate_pct,
            on_sentence=lambda i, n: emit_step(req, "RUNNING", 50 + 45 * i / n, f"Piper: речення {i}/{n}"),
        )
        validate_words(words, dur)
    except Exception as exc:  # noqa: BLE001 — surface any engine failure as a transient adapter error
        part.unlink(missing_ok=True)
        return AdapterResult(
            ok=False, error_code="TRANSIENT_ERROR", error_reason="; ".join([f"Piper: {exc}", *failures])[:400]
        )
    result = _finish(req, part, "narration.wav", words, dur, "piper", model.stem, failures)
    if kokoro_failure and result.data is not None:
        result.data["kokoro_fallback"] = True
    return result


def resolve_voices(payload: dict[str, Any], provider: str) -> tuple[str, list[str]]:
    """Studio may send a selected local ID in both voice fields. Keep Edge and CPU IDs separate."""
    lang = lang_key(str(payload.get("language") or "en"))
    voice = str(payload.get("voice") or "").strip()
    local = str(payload.get("local_voice") or "").strip()
    if kokoro_tts.KOKORO_VOICE_RE.fullmatch(voice) or local_tts.PIPER_VOICE_RE.fullmatch(voice):
        if provider == "edge" or (local and local != voice):
            raise ValueError("голос не відповідає вибраному рушію")
        provider, local, voice = "local", voice, ""
        payload["local_voice"] = local
    elif voice == local and edge.EDGE_VOICE_RE.fullmatch(voice):
        local = ""
        payload.pop("local_voice", None)
    if local.lower().startswith("en_gb-alan-"):
        raise ValueError("Alan не має комерційної ліцензії. Оберіть Cori або Kokoro")
    piper = local_tts.PIPER_VOICE_RE.fullmatch(local) and lang_key(local) == lang
    if local and not piper and not kokoro_tts.matches_language(local, lang):
        raise ValueError("невідповідна мова локального голосу")
    if local and not piper and str(payload.get("local_engine") or "").lower() == "piper":
        raise ValueError("голос не відповідає вибраному рушію Piper")
    return provider, edge.voice_candidates(voice, lang)


def process_request(req: AdapterRequest) -> AdapterResult:
    p = req.payload
    text = clean_text(str(p.get("text") or ""))
    if "lines" in p:  # the plan of the core: spoken and written words side by side
        try:
            p["lines"] = lines.checked(p["lines"])
        except (ValueError, KeyError, TypeError) as exc:
            return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc)[:200])
        scenes: dict[int, list[str]] = {}
        for line in p["lines"]:
            scenes.setdefault(line["scene"], []).append(said(line["tokens"]))
        p["scenes"] = [" ".join(s) for s in scenes.values()]
    if "scenes" in p:
        if not isinstance(p["scenes"], list) or not all(isinstance(s, str) for s in p["scenes"]):
            return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="invalid scenes")
        p["scenes"] = [clean_text(s) for s in p["scenes"]]
        text = " ".join(p["scenes"])
    if not spoken_tokens(text) or any(not spoken_tokens(s) for s in p.get("scenes", [])):
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="порожній текст для озвучки")
    provider = str(p.get("provider") or "auto").lower()
    if provider not in PROVIDERS:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"невідомий TTS provider {provider!r}")
    Path(req.workdir).mkdir(parents=True, exist_ok=True)
    try:
        provider, voices = resolve_voices(p, provider)
    except ValueError as exc:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc))
    if p.get("lines") and p.get("voice_mode") != "whole" and not req.dry_run:
        return run_lines(req, p["lines"], provider)
    if provider == "local":
        return run_local(req, text, [])
    if req.dry_run:
        return _dry_result(req, provider, voices[0])

    emit_step(req, "RUNNING", 10, f"озвучка edge-tts ({voices[0]})")
    part = Path(req.workdir) / "narration.part.mp3"

    duration = 0

    def validate_audio(path, words):
        nonlocal duration
        duration = probe_ms(path)
        validate_words(words, duration)
        if p.get("scenes"):
            scene_counts(p["scenes"], words)

    def on_skip(voice: str, exc: Exception) -> None:
        emit_step(req, "RUNNING", 20, f"edge-tts: голос {voice} не відповів ({type(exc).__name__}) — пробую наступний")

    try:
        words, voice, failures = edge.synthesize_with_pool(
            text, voices, str(p.get("rate") or "+0%"), part, on_skip, validate_audio
        )
    except RuntimeError as exc:
        if provider == "edge":
            return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc)[:400])
        emit_step(req, "RUNNING", 45, "WARN: edge-tts недоступний — перемикаюсь на локальну озвучку (CPU)")
        return run_local(req, text, [str(exc)[:300]])
    return _finish(req, part, "narration.mp3", words, duration, "edge-tts", voice, failures)


def main() -> int:
    force_utf8_stdio()
    try:
        req = AdapterRequest.model_validate_json(sys.stdin.read())
        res = process_request(req)
        emit(res)
        return 0 if res.ok else 1
    except (ValidationError, OSError, ValueError, RuntimeError) as exc:
        emit(AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc)))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
