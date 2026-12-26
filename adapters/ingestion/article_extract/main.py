"""article_extract adapter: safe HTML fetch + trafilatura extraction + prompt-injection sanitization.

stdin: AdapterRequest JSON (or direct flat payload JSON).
stdout: JSONL PipelineEvents (when job_id is given) + final AdapterResult.
"""

from __future__ import annotations

import json
import re
import sys
import urllib.error
import urllib.request
from collections.abc import Callable
from datetime import UTC, datetime
from html import unescape
from typing import Any, Literal
from urllib.parse import urljoin, urlparse

import trafilatura
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from sanitize import (
    DEFAULT_TIMEOUT_SEC,
    HEADLINE_ONLY_RULE,
    MAX_BODY_BYTES,
    MAX_REDIRECTS,
    MIN_EXTRACTED_CHARS,
    format_data_envelope,
    is_safe_public_url,
    strip_html_dangerous_tags,
    strip_prompt_injection,
    verify_dns_public,
)

AdapterErrorCode = Literal["INVALID_MEDIA", "NEEDS_HUMAN", "PROXY_DOWN", "EXTRACTOR_OUTDATED", "TRANSIENT_ERROR"]
Status = Literal["IDLE", "RUNNING", "DONE", "NEEDS_HUMAN", "FAILED"]
REDIRECT_STATUSES = {301, 302, 303, 307, 308}
USER_AGENT = "FarmOrchestrator/1.0 (+primary-source-article-extract)"


class PipelineEvent(BaseModel):
    model_config = ConfigDict(extra="forbid")
    type: Literal["event"] = "event"
    job_id: str
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"] = "ingestion"
    brand_id: str | None = None
    status: Status
    progress_pct: float = Field(ge=0, le=100)
    step_label: str
    artifact_path: str | None = None
    timestamp: str = Field(default_factory=lambda: datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%S.000Z"))


class AdapterResult(BaseModel):
    model_config = ConfigDict(extra="forbid")
    type: Literal["result"] = "result"
    ok: bool
    data: dict[str, Any] | None = None
    error_code: AdapterErrorCode | None = None
    error_reason: str | None = None


class ExtractInput(BaseModel):
    model_config = ConfigDict(extra="ignore")
    html: str = ""
    url: str = ""
    allowed_domains: list[str] = Field(default_factory=list)
    fallback_title: str = ""
    max_bytes: int = Field(default=MAX_BODY_BYTES, ge=1)
    max_redirects: int = Field(default=MAX_REDIRECTS, ge=0)
    timeout_sec: float = Field(default=DEFAULT_TIMEOUT_SEC, gt=0)


class _NoRedirectHandler(urllib.request.HTTPRedirectHandler):
    """Disable urllib automatic redirects so every hop is security-validated explicitly."""

    def redirect_request(self, req: Any, fp: Any, code: int, msg: str, headers: Any, newurl: str) -> None:
        return None


def force_utf8_stdio() -> None:
    """Windows pipes default to the ANSI code page; the Go core speaks UTF-8 JSON."""
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")


def emit(model: BaseModel) -> None:
    print(model.model_dump_json(exclude_none=True), flush=True)


def _clamp_limits(max_bytes: int, max_redirects: int, timeout_sec: float) -> tuple[int, int, float]:
    return (
        min(max(1, max_bytes), MAX_BODY_BYTES),
        min(max(0, max_redirects), MAX_REDIRECTS),
        min(max(0.1, timeout_sec), float(DEFAULT_TIMEOUT_SEC)),
    )


def _default_open(url: str, timeout_sec: float, max_bytes: int) -> tuple[int, dict[str, str], bytes]:
    parsed = urlparse(url)
    host = (parsed.hostname or "").rstrip(".")
    port = parsed.port or (443 if parsed.scheme.lower() == "https" else 80)
    verify_dns_public(host, port)

    opener = urllib.request.build_opener(_NoRedirectHandler())
    req = urllib.request.Request(
        url,
        headers={
            "User-Agent": USER_AGENT,
            "Accept": "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1",
        },
        method="GET",
    )
    try:
        resp = opener.open(req, timeout=timeout_sec)
        status = int(getattr(resp, "status", 200))
        headers = {k.lower(): v for k, v in resp.headers.items()}
        body = resp.read(max_bytes + 1)
        resp.close()
        return status, headers, body
    except urllib.error.HTTPError as exc:
        status = int(exc.code)
        headers = {k.lower(): v for k, v in exc.headers.items()} if exc.headers else {}
        exc.close()
        return status, headers, b""


FetchFn = Callable[[str, float, int], tuple[int, dict[str, str], bytes]]


def fetch_html_safe(
    url: str,
    allowed_domains: list[str],
    max_bytes: int = MAX_BODY_BYTES,
    max_redirects: int = MAX_REDIRECTS,
    timeout_sec: float = DEFAULT_TIMEOUT_SEC,
    fetch_fn: FetchFn | None = None,
) -> tuple[str, str]:
    """Fetch HTML enforcing URL allowlist on every redirect hop, max 3 redirects, max 1.5 MB, and 10 s timeout."""
    max_bytes, max_redirects, timeout_sec = _clamp_limits(max_bytes, max_redirects, timeout_sec)
    current = url.strip()
    ok, reason = is_safe_public_url(current, allowed_domains)
    if not ok:
        raise ValueError(f"blocked URL: {reason}")

    sender = fetch_fn or _default_open
    redirects = 0
    while True:
        status, headers, body = sender(current, timeout_sec, max_bytes)
        if status in REDIRECT_STATUSES:
            location = (headers.get("location") or "").strip()
            if not location:
                raise ValueError("redirect response missing Location header")
            redirects += 1
            if redirects > max_redirects:
                raise ValueError(f"redirect limit exceeded ({max_redirects})")
            next_url = urljoin(current, location)
            ok, reason = is_safe_public_url(next_url, allowed_domains)
            if not ok:
                raise ValueError(f"blocked redirect target: {reason}")
            current = next_url
            continue

        if status < 200 or status >= 300:
            raise ValueError(f"HTTP {status}")
        if len(body) > max_bytes:
            raise ValueError(f"response body exceeds limit ({max_bytes} bytes)")
        return body.decode("utf-8", errors="replace"), current


_META_TAG_RE = re.compile(r"<meta\b[^>]*>", re.IGNORECASE)
_META_AUTHOR_RE = re.compile(r"""\bname\s*=\s*["']?author["'\s]""", re.IGNORECASE)
_META_CONTENT_RE = re.compile(r"""\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)')""", re.IGNORECASE)


def read_metadata(html: str, source_url: str = "") -> dict[str, str]:
    """Read author and date from the original page, JSON-LD included; values are untrusted text."""
    author = date = ""
    if html.strip():
        try:
            doc = trafilatura.extract_metadata(html, default_url=source_url or None)
        except Exception:  # noqa: BLE001 — broken markup only costs the metadata
            doc = None
        if doc is not None:
            author, date = str(doc.author or ""), str(doc.date or "")
    if not author:  # trafilatura ignores one-word authors such as "Reuters"
        for tag in _META_TAG_RE.findall(html):
            content = _META_CONTENT_RE.search(tag)
            if content and _META_AUTHOR_RE.search(tag):
                author = unescape(content.group(1) or content.group(2) or "").strip()
                break
    return {"author": " ".join(author.split())[:200], "date": date[:40]}


def extract_article_facts(
    html: str,
    source_url: str = "",
    fallback_title: str = "",
) -> dict[str, Any]:
    """Extract clean article facts with trafilatura and wrap in a data-only envelope."""
    cleaned_html = strip_html_dangerous_tags(html)
    title = ""
    author = ""
    published_date = ""
    text = ""

    raw_json = trafilatura.extract(
        cleaned_html,
        url=source_url or None,
        output_format="json",
        with_metadata=True,
        include_comments=False,
        include_tables=False,
        favor_precision=True,
    )
    if raw_json:
        try:
            parsed = json.loads(raw_json)
        except json.JSONDecodeError:
            parsed = {}
        if isinstance(parsed, dict):
            title = str(parsed.get("title") or "")
            author = str(parsed.get("author") or "")
            published_date = str(parsed.get("date") or "")
            text = str(parsed.get("text") or "")

    # The cleaned HTML has no <script>, so the author and date of JSON-LD pages come from the original.
    meta = read_metadata(html, source_url)
    author = author or meta["author"]
    published_date = published_date or meta["date"]

    title = strip_prompt_injection(title or fallback_title)
    author = strip_prompt_injection(author)
    published_date = strip_prompt_injection(published_date)
    text = strip_prompt_injection(text)
    headline_only = len(text) < MIN_EXTRACTED_CHARS
    if headline_only:
        text = ""

    domain = (urlparse(source_url).hostname or "").strip().lower().rstrip(".") if source_url else ""
    envelope = format_data_envelope(title, author, published_date, text, headline_only)
    result: dict[str, Any] = {
        "source_url": source_url,
        "domain": domain,
        "title": title,
        "author": author,
        "published_date": published_date,
        "extracted_text": text,
        "headline_only": headline_only,
        "data_envelope": envelope,
    }
    if headline_only:
        result["anti_hallucination_rule"] = HEADLINE_ONLY_RULE
    return result


def process_payload(payload: dict[str, Any], fetch_fn: FetchFn | None = None) -> AdapterResult:
    try:
        inp = ExtractInput.model_validate(payload)
    except ValidationError as exc:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc))

    source_url = inp.url.strip()
    html = inp.html
    if not html.strip():
        if not source_url:
            if inp.fallback_title.strip():
                facts = extract_article_facts("", source_url="", fallback_title=inp.fallback_title)
                return AdapterResult(ok=True, data=facts)
            return AdapterResult(
                ok=False,
                error_code="INVALID_MEDIA",
                error_reason="either html or url must be provided",
            )
        try:
            html, source_url = fetch_html_safe(
                source_url,
                inp.allowed_domains,
                max_bytes=inp.max_bytes,
                max_redirects=inp.max_redirects,
                timeout_sec=inp.timeout_sec,
                fetch_fn=fetch_fn,
            )
        except ValueError as exc:
            return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc))
        except Exception as exc:  # noqa: BLE001 — network/timeout errors map to TRANSIENT_ERROR
            return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc))
    elif source_url and inp.allowed_domains:
        ok, reason = is_safe_public_url(source_url, inp.allowed_domains)
        if not ok:
            return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"blocked URL: {reason}")

    facts = extract_article_facts(html, source_url=source_url, fallback_title=inp.fallback_title)
    return AdapterResult(ok=True, data=facts)


def main() -> int:
    force_utf8_stdio()
    raw = sys.stdin.read()
    if not raw.strip():
        emit(AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="empty stdin"))
        return 1
    try:
        envelope = json.loads(raw)
    except json.JSONDecodeError as exc:
        emit(AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"invalid JSON: {exc}"))
        return 1
    if not isinstance(envelope, dict):
        emit(AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="request must be a JSON object"))
        return 1

    job_id = str(envelope.get("job_id") or "")
    brand_id = envelope.get("brand_id")
    if envelope.get("dry_run"):
        if job_id:
            emit(PipelineEvent(job_id=job_id, brand_id=brand_id, status="DONE", progress_pct=100, step_label="dry-run"))
        emit(AdapterResult(ok=True, data={"dry_run": True}))
        return 0

    payload = envelope.get("payload") if isinstance(envelope.get("payload"), dict) else envelope
    if job_id:
        emit(
            PipelineEvent(
                job_id=job_id,
                brand_id=brand_id,
                status="RUNNING",
                progress_pct=15,
                step_label="extracting primary-source article facts",
            )
        )
    res = process_payload(payload)
    if job_id and res.ok:
        emit(
            PipelineEvent(
                job_id=job_id,
                brand_id=brand_id,
                status="DONE",
                progress_pct=100,
                step_label="article facts extracted",
            )
        )
    emit(res)
    return 0 if res.ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
