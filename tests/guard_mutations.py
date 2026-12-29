"""Removes one guard at a time and expects the tests to notice. The tree itself is not touched: Go builds with an overlay.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/guard_mutations.py [tag ...]

A guard that nobody misses (SURVIVED) is a line that the next change may lose. NOT APPLIED means that the code has moved:
the entry here has to follow it.
"""

import json
import os
import re
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DB, SERVER, PIPE, CLOUD, PUB, BOX, LLM = (f"./internal/{n}" for n in ("db", "server", "pipeline", "cloudart", "publisher", "outbox", "llm"))
HELD, PAID, REV = "internal/db/restore_held.go", "internal/db/restore_paid.go", "internal/db/revisions.go"
FILES, PLAN, GATE = "internal/server/revision_files.go", "internal/db/schedule_choice.go", "internal/db/delivery_gate.go"
CLAIM, SEEN, ART = "internal/db/resolution.go", "internal/db/video_decisions.go", "internal/db/cloud_art.go"
RESTORE = [(DB, "Restore")]
VERSION = [(DB, "AnotherVersion|Revision"), (SERVER, "Version|Revision")]
CHOICE = [(DB, "APlanIs|OnlyAWaiting|APostKeeps|AnotherVersion")]
SEND = [(DB, "Deliver|Approval|Clicked|Decision|Person"), (PUB, ".")]

# tag: file, what is removed, what stands there instead, where the tests are
GUARDS = {
    "restore-failed": (HELD, "(status IN ('FAILED','QUARANTINE','ACTION_REQUIRED','NEEDS_HUMAN') OR status='EXPORTED' AND", "(status='EXPORTED' AND", RESTORE),
    "restore-pair": (HELD, "(k.id=publications.id OR k.variant_id=publications.variant_id AND k.account_id=publications.account_id)", "(k.id=publications.id)", RESTORE),
    "restore-commit": (HELD, "\n commit_point_reached=1,worker_boot_id=NULL", "\n worker_boot_id=NULL", RESTORE),
    "restore-cancelled": (HELD, "'NEEDS_HUMAN','CANCELLED','ACTION_REQUIRED') AND EXISTS", "'NEEDS_HUMAN','ACTION_REQUIRED') AND EXISTS", RESTORE),
    "restore-missing": (HELD, "INSERT INTO main.publications SELECT * FROM temp.restore_sent;", "", RESTORE),
    "restore-sent": (HELD, "ctx, keepSent, FormatTime(now)", "ctx, \"SELECT ?1\", FormatTime(now)", RESTORE),
    "restore-autopilot": (HELD, "VALUES('autopilot_enabled','false',?1)", "VALUES('autopilot_enabled','true',?1)", RESTORE),
    "restore-consent": (PAID, "UPDATE main.cloud_orders SET until_at=?1 WHERE until_at>?1;", "", [(DB, "Restore"), (CLOUD, "Restore")]),
    "restore-calls": (PAID, "state='UNKNOWN',spent=1,reserve_micro=?,sent_at=?", "state='UNKNOWN',spent=0,reserve_micro=?,sent_at=?", [(DB, "Restore"), (CLOUD, "Restore")]),
    "restore-budget": (PAID, "unknown = used && !follows", "unknown = false", RESTORE),
    "version-time": (REV, "WHERE id=? AND updated_at=? AND script_json=?", "WHERE id=? AND updated_at>=? AND script_json=?", VERSION),
    "version-worker": (REV, " AND worker_boot_id IS NULL\n", "\n", VERSION),
    "version-planned": (REV, "\n AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND `+takenPost+`)`,", "`,", VERSION),
    "version-mark": (REV, "qc_report='{\"returned\":true}'", "qc_report='{}'", VERSION + [(PIPE, "Returned")]),
    "version-approval": (REV, "SET approval='' WHERE id=", "SET approval=approval WHERE id=", VERSION),
    "version-failed-post": (REV, "if err := dropFailed(ctx, c, id, at); err != nil {", "if err := error(nil); err != nil {", VERSION),
    "copy-changed": (FILES, "if after.UpdatedAt != row.UpdatedAt || after.Script != row.Script || after.Video != row.Video || after.Cover != row.Cover {", "if false && after.Held {", VERSION),
    "copy-names": (FILES, "!slices.Contains(revisionNames, f.Name) || err != nil", "!slices.Contains([]string{f.Name}, f.Name) || err != nil", VERSION),
    "copy-owner": (FILES, "if rec.ID != rev || rec.VariantID != id {", "if false {", VERSION),
    "file-plain": (GATE, "return sameFile(d.VideoPath, sum)", "return nil", SEND),
    "file-decided": (GATE, "return sameFile(d.VideoPath, last.Video)", "return nil", SEND),
    "approval-texts": (GATE, "if last.Approval == \"\" || last.Script != script || last.Evidence != evidence {", "_, _ = script, evidence\n\tif last.Approval == \"\" {", SEND),
    "approval-seen": (SEEN, "|| seen != d.ID {", "|| seen != 0 && seen != d.ID {", [(DB, "Decision|Person"), (SERVER, "Verdict|Review")]),
    "plan-doubt": (PLAN, "\t\t\t\treturn ErrMaybeOnline", "\t\t\t\treturn ErrAlreadyScheduled", CHOICE),
    "plan-taken": (PLAN, "NOT (status IN ('CANCELLED','FAILED','QUARANTINE') AND commit_point_reached=0)`\n", "NOT (status IN ('CANCELLED','FAILED','QUARANTINE'))`\n", CHOICE),
    "plan-time": (PLAN, "AND v.updated_at=? AND v.script_json=?", "AND v.updated_at>=? AND v.script_json=?", CHOICE),
    "cancel-sent": (PLAN, "AND commit_point_reached=0 AND worker_boot_id IS NULL`, FormatTime(now), id, expectedAt", "AND worker_boot_id IS NULL`, FormatTime(now), id, expectedAt", CHOICE),
    "cancel-worker": (PLAN, "AND commit_point_reached=0 AND worker_boot_id IS NULL`, FormatTime(now), id, expectedAt", "AND commit_point_reached=0`, FormatTime(now), id, expectedAt", CHOICE),
    "cancel-time": (PLAN, "WHERE id=? AND scheduled_at=? AND status IN ('SCHEDULED','EXPORTED')", "WHERE id=? AND ?<>'' AND status IN ('SCHEDULED','EXPORTED')", CHOICE),
    "claim-commit": (CLAIM, "AND commit_point_reached=0 AND (next_retry_at", "AND (next_retry_at", SEND),
    "claim-plan": (CLAIM, "AND scheduled_at=? AND caption_text=? AND", "AND ?<>'' AND ? IS NOT NULL AND", SEND),
    "last-look": ("internal/publisher/publish.go", "if err = s.Store.CheckDelivery(ctx, db.Delivery{VariantID: p.VariantID, VideoPath: video, Platform: p.Platform}, s.now()); err != nil {", "if _ = video; err != nil {", SEND),
    "lease": ("internal/db/lease.go", "if owner != \"\" && owner != boot {", "if false {", [(DB, "Late")]),
    "export-plan": ("internal/db/outbox.go", "AND status='SCHEDULED' AND scheduled_at=? AND caption_text=?", "AND status='SCHEDULED' AND ?<>'' AND ? IS NOT NULL", [(BOX, "Folder|Export")]),
    "rebuild-returned": ("internal/db/qc_retry.go", " AND NOT `+returnedByHand+`", "", [(DB, "QC|Return"), (PIPE, "Return")]),
    "rebuild-owner": ("internal/db/qc_retry.go", "WHERE id=? AND status='VALIDATING' AND worker_boot_id=? AND locked_at IS NOT NULL\n AND coalesce", "WHERE id=? AND status='VALIDATING' AND ?<>'' AND locked_at IS NOT NULL\n AND coalesce", [(DB, "QC|Return")]),
    "repeat-banned": ("internal/db/ops.go", "if accStatus == \"BANNED\" && commitPoint == 1 {", "if false {", [(DB, "Banned")]),
    "repeat-channel": ("internal/db/ops.go", "\n AND NOT EXISTS (SELECT 1 FROM publications WHERE variant_id = ? AND account_id = a.id AND status <> 'SUPERSEDED') LIMIT 1`,\n\t\t\t\t\tbrandID, platform, variantID,", " AND ?<>'' LIMIT 1`,\n\t\t\t\t\tbrandID, platform, variantID,", [(DB, "Banned")]),
    "cover": ("internal/db/cover_choice.go", "AND coalesce(video_path,'')=? AND coalesce(cover_path,'')=?", "AND ?=? ", [(SERVER, "Cover"), (DB, "Cover")]),
    "pay-time": (ART, "case !when(until).After(now):", "case false:", [(DB, "Consent")]),
    "pay-limit": (ART, "case used >= calls || micro+reserve > most || reserve <= 0:", "case reserve <= 0:", [(CLOUD, "Limit")]),
    "offer-free": ("internal/db/slot_rules.go", "if self != \"\" && t.ID == self {", "if t.ID == self {", [(DB, "Offer")]),
    "notes-seen": ("internal/db/review_note_save.go", "if base != saved {", "if false {", [(SERVER, "Notes")]),
    "notes-version": ("internal/server/api_review_notes.go", "if body.Revision == \"\" || body.Base == nil {", "if body.Base == nil {", [(SERVER, "Notes")]),
    "brand-name": ("internal/db/brand_slug.go", "|| utf8.RuneCountInString(name) > MaxBrandName {", "{", [(DB, "BrandName")]),
    "copy-limit": (FILES, "range kept[min(maxRevisions, len(kept)):] {", "range kept[len(kept):] {", [(SERVER, "LastVersions")]),
    "pay-month": ("internal/db/token_limits.go", "for _, m := range money {", "for _, m := range money[:0] {", [(DB, "Dollar")]),
}


def check(tag: str, work: Path) -> str:
    path, old, new, tests = GUARDS[tag]
    source = ROOT / path
    text = source.read_bytes().decode("utf8")
    if text.count(old) != 1:
        return f"NOT APPLIED, matches {text.count(old)}"
    copy = work / f"{tag}_{source.name}"
    copy.write_bytes(text.replace(old, new).encode("utf8"))
    overlay = work / f"{tag}.json"
    overlay.write_text(json.dumps({"Replace": {str(source): str(copy)}}), encoding="utf8")
    for package, names in tests:
        r = subprocess.run(["go", "test", "-overlay", str(overlay), package, "-run", names, "-count=1"], check=False, cwd=ROOT, capture_output=True, text=True, encoding="utf8", errors="replace")
        out = r.stdout + r.stderr
        found = re.findall(r"^--- FAIL: (\S+)", out, re.MULTILINE)
        if found:
            return "noticed by " + ", ".join(found[:3])
        if r.returncode:
            return "BROKEN BUILD " + out[-400:]
    return "SURVIVED"


def sound(tags: list[str]) -> list[str]:
    """A test that fails without any change proves nothing about a guard."""
    groups: dict[str, set[str]] = {}
    for tag in tags:
        for package, names in GUARDS[tag][3]:
            groups.setdefault(package, set()).add(names)
    bad = []
    for package, names in groups.items():
        r = subprocess.run(["go", "test", package, "-run", "|".join(sorted(names)), "-count=1"], check=False, cwd=ROOT, capture_output=True, text=True, encoding="utf8", errors="replace")
        if r.returncode:
            bad.append(package + "\n" + (r.stdout + r.stderr)[-1500:])
    return bad


def main(tags: list[str]) -> int:
    tags = tags or list(GUARDS)
    if bad := sound(tags):
        print("The tests fail without any change, nothing is measured:\n" + "\n".join(bad))
        return 1
    with tempfile.TemporaryDirectory(dir=ROOT / ".cache") as tmp, ThreadPoolExecutor(min(3, os.cpu_count() or 1)) as pool:
        bad = 0
        for tag, said in zip(tags, pool.map(lambda t: check(t, Path(tmp)), tags)):
            bad += not said.startswith("noticed")
            print(f"{'ok  ' if said.startswith('noticed') else 'FAIL'} {tag}: {said}", flush=True)
    print(f"guards: {len(tags)}, unnoticed: {bad}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
