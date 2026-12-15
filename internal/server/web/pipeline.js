'use strict';
(function () {
  const { el, api } = FW;
  const MAX_LOG = 400;
  let pollTimer = null;
  function passport(src) {
    try { return JSON.parse(src.triage_json || '{}'); } catch (_) { return {}; }
  }

  function appendLog(text, level, time) {
    const log = document.getElementById('event-log');
    if (!log) return;
    const stick = log.scrollTop + log.clientHeight >= log.scrollHeight - 20;
    log.append(el('li', { class: level || '' }, el('span', { class: 't', text: time || '' }), text));
    while (log.children.length > MAX_LOG) log.firstChild.remove();
    if (stick) log.scrollTop = log.scrollHeight;
  }

  FW.on('pipeline', (ev) => {
    const t = FW.fmtClock(ev.created_at);
    const who = ev.entity_type ? ev.entity_type + '/' + ev.entity_id : ev.job_id;
    const lvl = ev.status === 'FAILED' || ev.status === 'NEEDS_HUMAN' ? 'error' : '';
    appendLog('[' + ev.stage + '] ' + who + ' ' + ev.status + ' ' + Math.round(ev.progress_pct) + '% ' + ev.step_label, lvl, t);
  });
  FW.on('log', (it) => appendLog(it.message, it.level === 'info' ? '' : it.level, FW.fmtClock(it.at)));

  FW.on('run', (run) => {
    const out = document.getElementById('run-summary');
    const btns = ['run-btn', 'dry-run-btn'].map((id) => document.getElementById(id));
    btns.forEach((b) => { if (b) b.disabled = run.running; });
    if (!out) return;
    if (run.running !== FW.wasRunningPipeline) schedulePoll(run.running);
    FW.wasRunningPipeline = run.running;
    const kind = run.kind || (run.dry_run ? 'Dry-Run' : 'Run');
    if (run.running) { out.textContent = kind + ' виконується з ' + FW.fmtTime(run.started_at) + '…'; return; }
    if (!run.finished_at) { out.textContent = 'Конвеєр ще не запускався в цій сесії UI.'; return; }
    const warns = ((run.summary || {}).warnings || []).length;
    out.textContent = (run.error ? '✗ ' + run.error + ' · ' : '✓ ') + 'остання задача ' + kind + ' (' +
      FW.fmtTime(run.finished_at) + '): ' + (run.message || '') + (warns ? ', попереджень: ' + warns : '');
  });

  function schedulePoll(running) {
    clearInterval(pollTimer);
    if (running) pollTimer = setInterval(() => FW.current === 'pipeline' && show(), 5000);
  }

  async function startRun(btn, dryRun) {
    await FW.busy(btn, async () => {
      FW.track(await api('POST', '/api/run', { dry_run: dryRun }));
    });
  }

  async function show() {
    FW.channels();
    try {
      const [sources, clips, variants] = await Promise.all([
        api('GET', '/api/sources'), api('GET', '/api/clips'), api('GET', '/api/variants'),
      ]);
      FW.mount('sources-table', FW.table([
        { label: 'ID', render: (s) => el('span', { class: 'mono', text: s.id }) },
        { label: 'Назва', render: (s) => s.title || el('a', { href: s.url, target: '_blank', rel: 'noopener', text: s.url }) },
        { label: 'Статус', render: (s) => FW.badge(s.status) },
        { label: 'Тип', render: (s) => s.source_type },
        { label: 'Тривалість', render: (s) => (s.duration_sec ? Math.round(s.duration_sec / 60 * 10) / 10 + ' хв' : '') },
        { label: 'Мова / слів·хв', render: (s) => { const p = passport(s); return p.language ? p.language + ' / ' + Math.round(p.words_per_min || 0) : ''; } },
        { label: 'Помилка', cls: 'err', render: (s) => FW.errText(s.error_code, s.error_reason) },
        { label: '', render: (s) => FW.retryCell('source', s) },
      ], sources, 'Додайте URL донора вище (подкаст/інтерв\'ю > 2 хв мовою ваших брендів).'));
      FW.mount('clips-table', FW.table([
        { label: 'ID', render: (c) => el('span', { class: 'mono', text: c.id }) },
        { label: 'Донор', render: (c) => el('span', { class: 'mono', text: c.source_id }) },
        { label: 'Вікно', render: (c) => FW.fmtMs(c.start_ms) + ' → ' + FW.fmtMs(c.end_ms) + ' (' + ((c.end_ms - c.start_ms) / 1000).toFixed(1) + ' с)' },
        { label: 'Hook score', render: (c) => (c.hook_score == null ? '' : c.hook_score.toFixed(2)) },
        { label: 'Статус', render: (c) => FW.badge(c.status) },
        { label: 'Помилка', cls: 'err', render: (c) => FW.errText(c.error_code, c.error_reason) },
        { label: '', render: (c) => FW.retryCell('clip', c) },
      ], clips, 'Кліпів ще немає.'));
      FW.mount('variants-table', FW.table([
        { label: 'ID', render: (v) => el('span', { class: 'mono', text: v.id }) },
        { label: 'Бренд', render: (v) => v.brand_name },
        { label: 'Статус', render: (v) => FW.badge(v.storyboard_hold ? 'Чернетка' : v.status) },
        { label: 'QC / CTA', render: (v) => el('div', { class: 'row wrap' }, FW.qualityBadges(v)) },
        { label: 'Тривалість', render: (v) => FW.fmtSec(v.duration_sec) },
        { label: 'Публікація', render: (v) => (v.publication_status ? FW.badge(v.publication_status) : '') },
        { label: 'Помилка', cls: 'err', render: (v) => FW.errText(v.error_code, v.error_reason) },
        { label: '', render: (v) => el('div', { class: 'row wrap' }, FW.editButton(v), FW.retryCell('variant', v)) },
      ], variants, 'Варіантів ще немає.'));
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  document.addEventListener('DOMContentLoaded', () => {
    const form = document.getElementById('source-form');
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const input = document.getElementById('source-url');
      FW.busy(form.querySelector('button[type=submit]'), async () => {
        const res = await api('POST', '/api/sources', { url: input.value.trim() });
        FW.toast(res.existed ? 'Донор уже є: ' + res.source.id : 'Додано донора ' + res.source.id, 'ok');
        input.value = '';
        show();
      });
    });
    document.getElementById('run-btn').addEventListener('click', (e) => startRun(e.target, false));
    document.getElementById('dry-run-btn').addEventListener('click', (e) => startRun(e.target, true));
    document.getElementById('log-clear').addEventListener('click', () => document.getElementById('event-log').replaceChildren());
  });
  FW.registerTab('pipeline', show);
})();
