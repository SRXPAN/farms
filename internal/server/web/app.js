'use strict';
// Core helpers shared by all Workbench tabs. Data from the DB is always inserted with
// textContent (never innerHTML), so donor titles or LLM output cannot inject markup.
const FW = (window.FW = { handlers: {}, tabs: {} });

FW.api = async function (method, path, body) {
  const opts = { method, headers: { 'X-Factory-UI': '1' } };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (_) { data = { error: text }; }
  if (!res.ok && !(data && data.ok === false)) {
    throw new Error((data && data.error) || 'HTTP ' + res.status);
  }
  return data;
};

FW.el = function (tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'text') node.textContent = v;
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
    else node.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return node;
};

FW.on = function (evt, fn) { (FW.handlers[evt] = FW.handlers[evt] || []).push(fn); };
FW.emit = function (evt, data) { (FW.handlers[evt] || []).forEach((fn) => fn(data)); };

FW.toast = function (msg, kind) {
  const t = FW.el('div', { class: 'toast ' + (kind || ''), text: msg });
  document.getElementById('toasts').append(t);
  setTimeout(() => t.remove(), kind === 'error' ? 9000 : 4500);
};

FW.statusClass = function (s) {
  s = String(s || '');
  if (/^(FAILED|QUARANTINE|NEEDS_HUMAN|BANNED|ACTION_REQUIRED|SHADOWBAN_SUSPECTED|FAIL)$/.test(s)) return 'bad';
  if (/ING$|^RUNNING$|^BUSY$/.test(s)) return 'run';
  if (/^(PENDING|SCHEDULED|REVIEW_BUFFER|NEW|PAUSED|WARMING_UP|COOLDOWN|CANCELLED|UNKNOWN|WARN|OFFLINE)$/.test(s)) return 'wait';
  if (s) return 'ok';
  return '';
};
FW.badge = (s) => FW.el('span', { class: 'badge ' + FW.statusClass(s), text: s || '—' });

FW.fmtTime = function (iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  return isNaN(d) ? iso : d.toLocaleString();
};
// fmtClock renders any ISO/RFC3339 timestamp (Go events and adapter events alike, both UTC on the
// wire) as local browser time HH:MM:SS, so the live log has one time zone.
FW.fmtClock = function (iso) {
  const d = new Date(iso);
  if (!iso || isNaN(d)) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
};
// errText joins error_code and error_reason without repeating the code ("CODE: CODE: …").
FW.errText = function (code, reason) {
  code = code || '';
  reason = (reason || '').trim();
  if (!code) return reason;
  if (!reason) return code;
  return reason.startsWith(code) ? reason : code + ': ' + reason;
};
FW.fmtMs = function (ms) {
  ms = Number(ms) || 0;
  const s = ms / 1000;
  return Math.floor(s / 60) + ':' + (s % 60).toFixed(1).padStart(4, '0');
};
FW.fmtSec = (sec) => (sec === null || sec === undefined ? '—' : Number(sec).toFixed(2) + ' с');

// busy disables a button while an async action runs and reports errors as toasts.
FW.busy = async function (btn, fn) {
  if (btn) btn.disabled = true;
  try { return await fn(); } catch (e) { FW.toast(e.message, 'error'); return null; } finally { if (btn) btn.disabled = false; }
};

// table renders rows with columns [{label, render(row) -> Node|string}].
FW.table = function (columns, rows, emptyText) {
  if (!rows || rows.length === 0) return FW.el('p', { class: 'empty', text: emptyText || 'Порожньо' });
  const head = FW.el('tr', {}, columns.map((c) => FW.el('th', { text: c.label })));
  const body = rows.map((r) => FW.el('tr', {}, columns.map((c) => {
    const v = c.render(r);
    return FW.el('td', { class: c.cls || '' }, v === undefined || v === null || v === '' ? '—' : v);
  })));
  return FW.el('div', { class: 'table-wrap' }, FW.el('table', {}, FW.el('thead', {}, head), FW.el('tbody', {}, body)));
};
FW.mount = function (id, node) {
  const host = document.getElementById(id);
  host.replaceChildren(node);
};

FW.retryButton = (entity, id) =>
  FW.el('button', {
    class: 'btn small', text: 'Retry',
    onclick: (e) => FW.busy(e.target, async () => {
      const r = await FW.api('POST', '/api/retry', { entity, id, force: false });
      FW.toast('Retry ' + entity + '/' + id + ' → ' + r.status, 'ok');
      FW.emit('refresh');
    }),
  });

// Due variants remain individually runnable without starting a full pass.
FW.retryCell = function (entity, row) {
  if (/^(FAILED|QUARANTINE|NEEDS_HUMAN)$/.test(row.status)) return FW.retryButton(entity, row.id);
  const next = row.next_retry_at ? new Date(row.next_retry_at) : null;
  if (!next || isNaN(next)) return '';
  const due = next <= new Date();
  if (entity === 'variant' ? !/^(PENDING|MUTATED|RENDERED)$/.test(row.status) : due) return '';
  return FW.el('div', { class: 'row wrap' },
    FW.el('span', { class: 'muted small', text: due ? 'готово до повтору' : 'спроба о ' + FW.fmtClock(row.next_retry_at) }),
    FW.el('button', {
      class: 'btn small primary', text: 'Retry now',
      title: entity === 'variant' ? 'Повторити лише цей варіант' : 'Зняти backoff і запустити загальну чергу',
      onclick: (e) => FW.busy(e.target, async () => {
        await FW.api('POST', '/api/retry-now', { entity, id: row.id });
        FW.toast('Запит на повтор прийнято — ' + entity + '/' + row.id, 'ok');
        FW.emit('refresh');
      }),
    }));
};

FW.registerTab = function (name, onShow) { FW.tabs[name] = onShow; };
FW.showTab = function (name) {
  if (!FW.tabs[name]) name = 'dashboard';
  document.querySelectorAll('.tabs button').forEach((b) => b.setAttribute('aria-selected', String(b.dataset.tab === name)));
  document.querySelectorAll('.tab-panel').forEach((p) => { p.hidden = p.id !== 'tab-' + name; });
  FW.current = name;
  FW.tabs[name]();
};

function connectEvents() {
  const es = new EventSource('/api/events/stream');
  let disconnected = false;
  es.onerror = () => {
    if (disconnected) return;
    disconnected = true;
    const pill = document.getElementById('run-pill');
    pill.textContent = 'Немає зв’язку · запустіть start_factory.bat';
    pill.classList.remove('running');
    pill.classList.add('offline');
  };
  es.onopen = () => {
    if (!disconnected) return;
    disconnected = false;
    document.getElementById('run-pill').classList.remove('offline');
    loadInfo();
    FW.emit('refresh');
  };
  es.addEventListener('pipeline', (e) => FW.emit('pipeline', JSON.parse(e.data)));
  es.addEventListener('log', (e) => FW.emit('log', JSON.parse(e.data)));
  es.addEventListener('run', (e) => {
    const run = JSON.parse(e.data);
    const pill = document.getElementById('run-pill');
    pill.textContent = run.running ? 'Задача: ' + (run.kind || 'Run') + '…' : 'Конвеєр: idle';
    pill.classList.toggle('running', run.running);
    if (!run.running && run.finished_at && FW.pendingJob === run.started_at) {
      FW.pendingJob = null;
      FW.toast(run.error || run.message || 'Готово', run.error ? 'error' : 'ok');
      FW.emit('refresh');
    } else if (FW.lastRunning && !run.running) FW.emit('refresh');
    FW.lastRunning = run.running;
    FW.emit('run', run);
  });
}

async function loadInfo() {
  try {
    const info = await FW.api('GET', '/api/info');
    FW.info = info;
    document.getElementById('version').textContent = 'v' + info.version + ' · ' + info.root;
    const where = info.llm_local ? 'локально' : 'хмара';
    document.getElementById('llm-pill').textContent = info.llm_routing_mode === 'hybrid'
      ? 'LLM hybrid: ' + (info.llm_model || '?') + ' + ' + (info.local_llm_model || '?')
      : 'LLM: ' + (info.llm_provider || '?') + ' · ' + (info.llm_model || '?') + ' (' + where + ')';
    FW.emit('info', info);
  } catch (e) { FW.toast(e.message, 'error'); }
}

document.addEventListener('DOMContentLoaded', () => {
  document.querySelectorAll('.tabs button').forEach((b) => b.addEventListener('click', () => { location.hash = b.dataset.tab; }));
  window.addEventListener('hashchange', () => FW.showTab(location.hash.slice(1)));
  FW.on('refresh', () => FW.current && FW.tabs[FW.current]());
  loadInfo();
  connectEvents();
  FW.showTab(location.hash.slice(1) || 'dashboard');
});
