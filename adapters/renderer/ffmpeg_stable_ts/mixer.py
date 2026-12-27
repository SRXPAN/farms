"""The sound of a montage: the voice, music under it, transition hits and the final loudness."""

from __future__ import annotations

from itertools import pairwise
from typing import Any

RAMP = 0.8  # seconds the music takes to its next level
LOUDNORM = "loudnorm=I=-14:TP=-1.0:LRA=11"


def loudnorm(lufs: Any = None) -> str:
    """Final mix target from the voice studio (-18..-10 LUFS); -14 when not set."""
    try:
        target = max(-18.0, min(-10.0, float(lufs)))
    except (TypeError, ValueError):
        return LOUDNORM
    return f"loudnorm=I={target:g}:TP=-1.0:LRA=11"


def duck_ratio(duck_db: Any) -> float:
    """Compressor ratio for a target music drop under the voice. Loudnormed speech sits about 20 dB
    over the sidechain threshold, so a drop of D dB needs ratio 1 / (1 - D/20). None keeps 8:1."""
    if duck_db is None:
        return 8.0
    try:
        depth = min(19.0, max(1.0, abs(float(duck_db))))
    except (TypeError, ValueError):
        return 8.0
    return round(1 / (1 - depth / 20), 2)


def sfx_cuts(cuts: list[float], pct: Any = None) -> list[float]:
    """Cuts that get a transition hit: every third (at most three) by default, or pct% of all cuts
    spread evenly as set in the montage studio."""
    if pct is None:
        return cuts[::3][:3]
    try:
        share = max(0.0, min(100.0, float(pct)))
    except (TypeError, ValueError):
        return cuts[::3][:3]
    count = round(len(cuts) * share / 100)
    if count <= 0:
        return []
    step = len(cuts) / count
    return [cuts[min(len(cuts) - 1, int(i * step))] for i in range(count)]


def envelope(volume: float, levels: list[tuple[float, float]], total: float) -> str:
    """One volume, or a line through the levels of the story with soft ramps between them."""
    if not levels:
        return f"volume={volume:.2f}"
    expr = f"{volume * levels[0][1]:.4f}"
    for (_, before), (at, level) in pairwise(levels):
        expr += f"+{volume * (level - before):.4f}*clip((t-{max(0.0, at - RAMP / 2):.3f})/{RAMP},0,1)"
    fade = min(1.2, total / 4)
    end = f",afade=t=out:st={total - fade:.3f}:d={fade:.3f}" if total else ""
    return f"volume='{expr}':eval=frame{end}"


def mix_audio(cmd: list[str], graph: list[str], n: int, music: str | None,
              sfx: str | None, cuts: list[float], volume: float = 0.22, ducking: bool = True,
              duck_db: Any = None, sfx_pct: Any = None, lufs: Any = None, music_skip: float = 0.0,
              levels: list[tuple[float, float]] | None = None, total: float = 0.0) -> None:
    """levels follow the plot. A planned story also ends its music softly instead of cutting it."""
    layers = [f"[{n}:a]"]
    if music:
        cmd += ["-stream_loop", "-1", "-i", music]
        # The filter cuts the start once; a seek on a looped input would repeat it.
        skip = f"atrim=start={music_skip:.2f},asetpts=PTS-STARTPTS," if music_skip > 0 else ""
        graph.append(f"[{n + 1}:a]{skip}{envelope(max(0.0, min(0.6, volume)), levels or [], total)}[bg]")
        if ducking:  # the voice keys a compressor on the music
            graph.append(f"[{n}:a]asplit=2[voice][key]")
            graph.append(f"[bg][key]sidechaincompress=threshold=0.04:ratio={duck_ratio(duck_db)}:attack=20:release=300[duck]")
            layers = ["[voice]", "[duck]"]
        else:
            layers = [f"[{n}:a]", "[bg]"]
    selected = sfx_cuts(cuts, sfx_pct)
    if sfx and selected:
        cmd += ["-i", sfx]
        labels = "".join(f"[fx{i}]" for i in range(len(selected)))
        graph.append(f"[{n + 1 + bool(music)}:a]atrim=duration=0.55,asetpts=PTS-STARTPTS,"
                     f"afade=t=out:st=0.4:d=0.15,volume=0.13,asplit={len(selected)}{labels}")
        for i, t in enumerate(selected):
            graph.append(f"[fx{i}]adelay={round(t * 1000)}:all=1[hit{i}]")
            layers.append(f"[hit{i}]")
    mix = f"amix=inputs={len(layers)}:duration=first:normalize=0," if len(layers) > 1 else ""
    graph.append(f"{''.join(layers)}{mix}{loudnorm(lufs)},aresample=48000[aout]")


def _music_volume(p: dict[str, Any]) -> float:
    """Music level set per brand in the Node Studio, 0..0.6 of the voice."""
    try:
        return max(0.0, min(0.6, float(p.get("music_volume", 0.22))))
    except (TypeError, ValueError):
        return 0.22
