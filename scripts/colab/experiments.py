"""Paired offline E7 evaluation. No model calls, raw texts or file paths in the report."""
import argparse
import hashlib
import json
import math
import re
import time
from collections import Counter
from pathlib import Path
from statistics import mean

KINDS = {"vision", "script", "speech"}


def distance(reference, text):
    ref, hyp = reference.casefold().split(), text.casefold().split()
    if not ref:
        raise ValueError("Empty reference")
    row = list(range(len(hyp)+1))
    for i, word in enumerate(ref):
        prev, row = row, [i+1]
        for j, other in enumerate(hyp):
            row.append(min(row[-1]+1, prev[j+1]+1, prev[j]+(word != other)))
    return row[-1], len(ref)


def number(n):
    if type(n) not in (int, float) or not math.isfinite(n) or n < 0:
        raise ValueError("Expected a non-negative measurement")
    return n


def summarize(kind, pairs, arm):
    times, metrics = Counter(), Counter()
    units, boundaries = [], []
    for item in pairs:
        trial = item[arm]
        if not re.fullmatch(r"[a-zA-Z0-9._-]{1,60}", trial["version"]):
            raise ValueError("Use public model labels")
        for k in ("prepare_s", "transfer_s", "compute_s"):
            times[k] += number(trial[k])
        if trial.get("units") is not None:
            units.append(number(trial["units"]))
        if trial.get("error"):
            metrics["failed"] += 1
            continue
        if type(trial["accepted"]) is not bool:
            raise ValueError("Missing decision")
        metrics["accepted"] += trial["accepted"]
        if kind == "vision":
            choice = trial["first"]
            metrics["relevant"] += choice in item["relevant"]
            metrics["false_person"] += choice in item["wrong_person"]
            metrics["false_place"] += choice in item["wrong_place"]
        elif kind == "script":
            if item["winner"] not in ("A", "B", "tie") or {item[a]["blind"] for a in ("local", "candidate")} != {"A", "B"}:
                raise ValueError("Review blinded pairs before revealing the arms")
            metrics["wins"] += item["winner"] == trial["blind"]
            for k in ("unsupported", "repeats", "ending_score"):
                metrics[k] += number(trial[k])
        else:
            errors, words = distance(item["reference"], trial["text"])
            metrics["errors"] += errors
            metrics["words"] += words
            if not item["edges_ms"]:
                raise ValueError("No reference boundaries")
            for x, y in zip(item["edges_ms"], trial["edges_ms"], strict=True):
                boundaries.append(abs(number(x)-number(y)))
    n = len(pairs)
    total = sum(units) if len(units) == n else None
    result = dict(metrics, samples=n, versions=sorted({r[arm]["version"] for r in pairs}),
                  accepted=metrics["accepted"], failed=metrics["failed"], seconds=dict(times),
                  seconds_each=sum(times.values())/n, units=total,
                  units_per_accepted=total/metrics["accepted"] if total is not None and metrics["accepted"] else None)
    if kind == "vision":
        result["top1"] = metrics["relevant"]/n
    elif kind == "speech":
        result["wer"] = metrics["errors"]/metrics["words"] if metrics["words"] else None
        result["boundary_mae_ms"] = mean(boundaries) if boundaries else None
    elif metrics["failed"] < n:
        result["ending_mean"] = metrics["ending_score"]/(n-metrics["failed"])
    return result


def compare(rows):
    result = {}
    if not rows or any(r["kind"] not in KINDS for r in rows):
        raise ValueError("No recognized pairs")
    for kind in sorted(KINDS):
        pairs = [r for r in rows if r["kind"] == kind]
        if not pairs:
            continue
        hashes = {p["input_sha256"] for p in pairs}
        if len(hashes) != len(pairs) or not all(re.fullmatch("[a-f0-9]{64}", h) for h in hashes):
            raise ValueError("Require one unique shared input for each pair")
        enough = len(pairs) == 30
        if kind == "script":
            enough = sorted(Counter(p["group"] for p in pairs).values()) == [2]*6
        if kind == "speech":
            enough = sorted(p["minutes"] for p in pairs) == [12, 45]
        result[kind] = {"sample_complete": enough, **{a: summarize(kind, pairs, a) for a in ("local", "candidate")}}
    return result


def trial(version, work, *, prepare_s=0, transfer_s=0, units=None):
    """Run one candidate and write down its time. A failure is a result too and keeps no text of the error."""
    began = time.perf_counter()
    base = {"version": version, "prepare_s": prepare_s, "transfer_s": transfer_s, "units": units}
    try:
        answer = work()
    except Exception as exc:  # noqa: BLE001 - the experiment goes on with the next item
        return base | {"compute_s": time.perf_counter() - began, "error": type(exc).__name__}
    return base | {"compute_s": time.perf_counter() - began, "accepted": False} | answer


def blind(key, texts, seed="e7"):
    """Two scripts without their authors. The key of the arms is opened only after the editor has chosen."""
    swap = hashlib.sha256(f"{seed}:{key}".encode()).digest()[0] & 1
    arms = ("candidate", "local") if swap else ("local", "candidate")
    return {"A": texts[arms[0]], "B": texts[arms[1]]}, dict(zip(arms, "AB", strict=True))


BETTER = {"vision": ("top1", 1), "script": ("wins", 1), "speech": ("wer", -1)}


def advice(result):
    """Where the cloud is worth its time. A small sample or an unknown price never becomes a recommendation."""
    out = {}
    for kind, r in result.items():
        name, way = BETTER[kind]
        here, there = r["local"], r["candidate"]
        gain = (there.get(name) or 0) * way - (here.get(name) or 0) * way
        worse = kind == "script" and there.get("unsupported", 0) > here.get("unsupported", 0) or \
            kind == "vision" and there.get("false_place", 0) + there.get("false_person", 0) > here.get("false_place", 0) + here.get("false_person", 0)
        if not r["sample_complete"]:
            text = "Вибірка неповна, висновку немає"
        elif not there["accepted"]:
            text = "Придатних результатів немає, вартість невизначена. Лишається локальний шлях"
        elif gain <= 0 or worse:
            text = "Локальний шлях не гірший"
        elif there["units_per_accepted"] is None:
            text = "Якість вища, але одиниці не виміряно"
        else:
            text = f"Якість вища, {there['units_per_accepted']:.2f} одиниці на придатний результат"
        out[kind] = {"text": text, "extra_seconds_each": there["seconds_each"] - here["seconds_each"]}
    return out


def sample():
    """Made-up answers with a known result. They check the counting and say nothing about any model."""
    rows = []
    for kind, size in (("vision", 30), ("script", 12), ("speech", 2)):
        for i in range(size):
            base = {"version": "fixture-1", "prepare_s": 1, "transfer_s": 0, "compute_s": 2, "unsupported": 0, "repeats": 0, "ending_score": 4}
            rows.append({"kind": kind, "input_sha256": hashlib.sha256(f"{kind}{i}".encode()).hexdigest(), "relevant": [1], "wrong_place": [2],
                             "wrong_person": [], "reference": "bus arrives", "edges_ms": [150, 500], "group": i // 2, "minutes": 12 if i == 0 else 45, "winner": "A",
                             "local": dict(base, accepted=True, units=0, first=1, text="bus arrives", edges_ms=[150, 500], blind="A"),
                             "candidate": dict(base, accepted=False, units=None, first=2, text="bus", edges_ms=[110, 520], blind="B")})
    return rows


def table(result):
    """Rows for the notebook and for the console."""
    return [{"дослід": kind, "шлях": {"local": "ПК", "candidate": "Colab"}[arm], "зразків": r[arm]["samples"], "придатних": r[arm]["accepted"],
             "збоїв": r[arm]["failed"], "секунд на зразок": round(r[arm]["seconds_each"], 2),
             "одиниць на придатний": "не виміряно" if r[arm]["units_per_accepted"] is None else round(r[arm]["units_per_accepted"], 3)}
            for kind, r in result.items() for arm in ("local", "candidate")]


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("pairs", type=Path)
    found = compare(json.loads(cli.parse_args().pairs.read_text(encoding="utf-8")))
    print(json.dumps({"result": found, "advice": advice(found)}, indent=2))
