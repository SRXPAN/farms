// Splash of the desktop shell: polls backend_status over Tauri IPC and renders the launch steps.
// Backend text (message, log lines) goes through textContent only.
(() => {
  'use strict';

  const POLL_MS = 400;
  const MAX_FAILURES = 3;
  const ORDER = ['starting', 'database', 'ready'];
  const PHASES = new Set([...ORDER, 'error', 'stopping', 'updating']);
  const DEFAULT_TEXT = {
    starting: 'Запускаю ядро…',
    database: 'Перевіряю базу даних…',
    ready: 'Відкриваю робочий простір…',
    stopping: 'Зупинка ядра…',
    updating: 'Оновлюю програму…',
    error: 'Невідома помилка',
  };
  const STATE_TEXT = { pending: 'очікує', active: 'триває', done: 'готово', failed: 'помилка' };

  const byId = (id) => document.getElementById(id);
  const root = byId('splash');
  const steps = Array.from(document.querySelectorAll('.step'));
  const messageEl = byId('message');
  const card = byId('error');
  const errorMessage = byId('error-message');
  const attemptEl = byId('attempt');
  const log = byId('log');
  const retryBtn = byId('retry');
  const logsBtn = byId('logs');

  const core = window.__TAURI__ && window.__TAURI__.core;
  const tauri = core && typeof core.invoke === 'function' ? core : null;

  let lastPhase = '';
  let lastProgress = 'starting'; // last phase of ORDER that was reached, to mark where it failed
  let lastAttempt = 0;
  let lastLog = null;
  let retryPending = false;
  let failures = 0;
  let pollTimer = 0;

  function setStep(li, state) {
    li.className = 'step is-' + state;
    if (state === 'active') li.setAttribute('aria-current', 'step');
    else li.removeAttribute('aria-current');
    li.querySelector('.step-state').textContent = STATE_TEXT[state];
  }

  function renderSteps(phase) {
    const current = ORDER.indexOf(phase);
    const failedAt = phase === 'error' ? Math.max(0, ORDER.indexOf(lastProgress)) : -1;
    steps.forEach((li, i) => {
      let state;
      if (phase === 'ready') state = 'done';
      else if (failedAt >= 0) state = i < failedAt ? 'done' : i === failedAt ? 'failed' : 'pending';
      else state = i < current ? 'done' : i === current ? 'active' : 'pending';
      setStep(li, state);
    });
  }

  function renderLog(lines) {
    const text = lines.map((line) => String(line)).join('\n');
    log.hidden = text === '';
    if (text === lastLog) return; // keep the user's scroll position while nothing changes
    lastLog = text;
    log.textContent = text;
    log.scrollTop = log.scrollHeight;
  }

  function render(status) {
    const phase = PHASES.has(status.phase) ? status.phase : 'starting';
    const attempt = Number(status.attempt) || 0;
    const isError = phase === 'error';
    const raw = typeof status.message === 'string' ? status.message.trim() : '';
    const aside = phase === 'stopping' || phase === 'updating'; // the steps of a start say nothing here
    const text = phase === 'stopping' ? DEFAULT_TEXT.stopping : raw || DEFAULT_TEXT[phase];

    if (!aside) renderSteps(phase);
    if (ORDER.includes(phase)) lastProgress = phase;

    root.dataset.phase = phase;
    root.classList.toggle('is-error', isError);
    root.classList.toggle('is-stopping', phase === 'stopping');
    root.classList.toggle('is-updating', phase === 'updating');
    root.setAttribute('aria-busy', String(phase === 'starting' || phase === 'database' || phase === 'updating'));

    messageEl.hidden = isError;
    if (!isError) messageEl.textContent = text;

    // The retry button stays disabled until the backend moves on (new phase or new attempt).
    if (!isError || attempt !== lastAttempt) retryPending = false;

    card.hidden = !isError;
    if (isError) {
      errorMessage.textContent = text;
      attemptEl.hidden = attempt <= 1;
      attemptEl.textContent = 'Спроба ' + attempt;
      renderLog(Array.isArray(status.log_tail) ? status.log_tail : []);
      retryBtn.disabled = !tauri || retryPending;
      logsBtn.disabled = !tauri;
      if (lastPhase !== 'error' && !retryBtn.disabled) retryBtn.focus({ preventScroll: true });
    }

    lastPhase = phase;
    lastAttempt = attempt;
  }

  function schedulePoll() {
    window.clearTimeout(pollTimer);
    if (document.hidden) return;
    pollTimer = window.setTimeout(poll, POLL_MS);
  }

  async function poll() {
    if (document.hidden) return;
    try {
      const status = await tauri.invoke('backend_status');
      failures = 0;
      render(status || {});
    } catch (_err) {
      failures += 1;
      if (failures >= MAX_FAILURES) {
        render({ phase: 'error', message: 'Немає відповіді від оболонки', log_tail: [], attempt: lastAttempt });
      }
    } finally {
      schedulePoll();
    }
  }

  retryBtn.addEventListener('click', async () => {
    if (!tauri || retryPending) return;
    retryPending = true;
    retryBtn.disabled = true;
    try {
      await tauri.invoke('retry_backend');
    } catch (_err) {
      retryPending = false;
      retryBtn.disabled = false;
    }
  });

  logsBtn.addEventListener('click', () => {
    if (!tauri) return;
    tauri.invoke('open_logs').catch(() => {});
  });

  if (!tauri) {
    render({ phase: 'error', message: 'Відкрийте через Frankenstein.exe', log_tail: [], attempt: 0 });
    return;
  }
  poll();
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      window.clearTimeout(pollTimer);
      return;
    }
    poll();
  });
})();
