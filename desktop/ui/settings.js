// Emergency recovery & settings page of the desktop shell. Drives update jobs over Tauri IPC.
// All dynamic data and SVG elements go through textContent / createElementNS only.
(() => {
  'use strict';

  const SVG_NS = 'http://www.w3.org/2000/svg';
  const core = window.__TAURI__ && window.__TAURI__.core;
  const tauri = core && typeof core.invoke === 'function' ? core : null;
  const $ = (id) => document.getElementById(id);
  const STATE_TEXT = { pending: 'очікує', active: 'триває', done: 'готово', failed: 'помилка' };
  const KIND_TEXT = { core: 'Оновлення програми', rollback: 'Повернення версії', shell: 'Збірка інсталятора' };
  const rtf = new Intl.RelativeTimeFormat('uk', { numeric: 'auto' });

  let info = null;
  let wasRunning = false;
  let adaptersTouched = false;
  let confirmTimer = 0;
  let pollTimer = 0;

  function ago(unix) {
    if (!unix) return '';
    const diff = Math.round(unix - Date.now() / 1000);
    const units = [['year', 31536000], ['month', 2592000], ['day', 86400], ['hour', 3600], ['minute', 60]];
    for (const [unit, size] of units) {
      if (Math.abs(diff) >= size) return rtf.format(Math.round(diff / size), unit);
    }
    return rtf.format(diff, 'second');
  }

  function text(id, value) { $(id).textContent = value || '—'; }

  function badge(id, label, tone) {
    const el = $(id);
    el.textContent = label || '';
    el.className = 'badge' + (tone ? ' ' + tone : '');
  }

  function callout(message) {
    $('reason').hidden = !message;
    $('reason').textContent = message || '';
  }

  function syncThemeButton() {
    const btn = $('theme-toggle');
    const label = $('theme-label');
    if (!btn || !label) return;
    const isLight = (window.FrankensteinTheme ? window.FrankensteinTheme.get() : document.documentElement.dataset.theme) === 'light';
    label.textContent = isLight ? 'Темна' : 'Світла';
    btn.setAttribute('aria-label', isLight ? 'Перемкнути на темну тему' : 'Перемкнути на світлу тему');
    btn.title = isLight ? 'Увімкнути темну тему' : 'Увімкнути світлу тему';
  }

  function wireThemeToggle() {
    const btn = $('theme-toggle');
    syncThemeButton();
    window.addEventListener('frankenstein-theme-change', syncThemeButton);
    if (!btn) return;
    btn.addEventListener('click', () => {
      const api = window.FrankensteinTheme;
      const current = api ? api.get() : (document.documentElement.dataset.theme || 'dark');
      const next = current === 'light' ? 'dark' : 'light';
      if (api) api.set(next);
      else document.documentElement.dataset.theme = next;
      syncThemeButton();
    });
  }

  function createStepIcon() {
    const svg = document.createElementNS(SVG_NS, 'svg');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('focusable', 'false');
    const check = document.createElementNS(SVG_NS, 'path');
    check.setAttribute('class', 'i-check');
    check.setAttribute('d', 'M4 8.5l2.5 2.5L12 5.5');
    const cross = document.createElementNS(SVG_NS, 'path');
    cross.setAttribute('class', 'i-cross');
    cross.setAttribute('d', 'M5.5 5.5l5 5M10.5 5.5l-5 5');
    svg.append(check, cross);
    return svg;
  }

  function renderInfo(i) {
    const running = Boolean(wasRunning);
    const coreLabel = [i.core_version, i.core_commit].filter(Boolean).join(' · ');
    text('core', i.phase === 'ready' ? [coreLabel, i.core_built && 'зібрано ' + ago(i.core_built)].filter(Boolean).join(', ') : 'ядро запускається');
    const git = i.git;
    text('code', git ? [git.head + ' · ' + git.subject, git.dirty && 'незакомічених файлів: ' + git.dirty].filter(Boolean).join(', ') : (i.source ? 'Git недоступний' : ''));
    text('changed', i.code_changed ? i.code_file + ', ' + ago(i.code_changed) : (i.source ? 'Після збірки змін немає' : ''));

    const commits = Array.isArray(i.recent_commits) ? i.recent_commits : [];
    $('changelog-wrap').hidden = !commits.length;
    $('changelog').replaceChildren(...commits.map((c) => {
      const li = document.createElement('li');
      li.className = 'changelog-item';
      const hash = document.createElement('code');
      hash.className = 'changelog-hash';
      hash.textContent = c.hash || '';
      const subject = document.createElement('span');
      subject.className = 'changelog-subject';
      subject.textContent = c.subject || '';
      subject.title = c.subject || '';
      const date = document.createElement('span');
      date.className = 'changelog-date';
      date.textContent = c.date || '';
      li.append(hash, subject, date);
      return li;
    }));

    if (!i.source) badge('state', 'Без вихідного коду', '');
    else if (i.code_changed) badge('state', 'Є нові зміни коду', 'warn');
    else if (i.build_newer) badge('state', 'Є нова збірка ядра', 'warn');
    else badge('state', 'Актуально', 'ok');

    if (!i.source) callout('Оновлення працює для ферми з вихідним кодом (go.mod). Задайте FRANKENSTEIN_ROOT на папку репозиторію й перезапустіть програму.');
    else if (!i.owns_core) callout('Ядро запущене поза програмою. Зупиніть його там, де запускали, і перезапустіть Frankenstein.');
    else callout('');

    const stale = (i.adapters || []).filter((a) => a.stale);
    $('opt-adapters-label').textContent = stale.length ? 'Оновити середовища адаптерів (' + stale.length + ')' : 'Середовища адаптерів актуальні';
    $('opt-adapters').disabled = !stale.length || running;
    if (!adaptersTouched) $('opt-adapters').checked = stale.length > 0;
    $('opt-adapters').title = stale.map((a) => a.name).join(', ');

    const canUpdate = Boolean(i.source && i.owns_core);
    $('update').disabled = !canUpdate || running;
    $('opt-tests').disabled = !canUpdate || running;
    $('rollback').hidden = !i.prev || !canUpdate;
    $('rollback').disabled = running;

    text('shell-version', i.shell_version);
    text('shell-changed', i.shell_changed ? i.shell_file + ', ' + ago(i.shell_changed) : (i.source ? 'Після збірки змін немає' : ''));
    badge('shell-state', i.shell_changed ? 'Є зміни' : (i.source ? 'Актуальна' : ''), i.shell_changed ? 'warn' : 'ok');
    text('installer-info', i.installer ? 'зібрано ' + ago(i.installer_built) : 'ще не зібрано');
    $('installer').hidden = !i.installer;
    $('shell-build').disabled = !i.source || running;

    text('root', i.root);
    text('core-path', i.core_path);
    $('autostart').checked = Boolean(i.autostart);
  }

  function stepItem(step) {
    const li = document.createElement('li');
    li.className = 'step is-' + step.state;
    const icon = document.createElement('span');
    icon.className = 'step-icon';
    icon.setAttribute('aria-hidden', 'true');
    icon.append(createStepIcon());
    const label = document.createElement('span');
    label.className = 'step-label';
    label.textContent = step.name;
    const state = document.createElement('span');
    state.className = 'sr-only';
    state.textContent = STATE_TEXT[step.state] || '';
    li.append(icon, label, state);
    return li;
  }

  function renderJob(job) {
    $('job').hidden = !job.kind;
    if (!job.kind) return;
    $('job-title').textContent = KIND_TEXT[job.kind] || 'Оновлення';
    if (job.running) badge('job-state', 'Виконується', 'warn');
    else if (job.error) badge('job-state', 'Помилка', 'bad');
    else badge('job-state', 'Готово', 'ok');
    $('job-steps').replaceChildren(...(job.steps || []).map(stepItem));
    const result = $('job-result');
    result.textContent = job.error || job.done || '';
    result.className = 'result' + (job.error ? ' bad' : job.done ? ' ok' : '');
    const details = $('job-log-details');
    const log = $('job-log');
    const content = Array.isArray(job.log) ? job.log.join('\n') : '';
    details.hidden = content === '';
    const atBottom = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    if (log.textContent !== content) {
      log.textContent = content;
      if (details.open && (atBottom || job.running)) log.scrollTop = log.scrollHeight;
    }
  }

  async function refreshInfo() {
    try {
      info = await tauri.invoke('settings_info');
      renderInfo(info);
    } catch (err) {
      callout(String(err));
    }
  }

  function schedulePoll(ms) {
    window.clearTimeout(pollTimer);
    if (document.hidden) return;
    pollTimer = window.setTimeout(poll, ms);
  }

  async function poll() {
    if (document.hidden) return;
    let running = false;
    try {
      const job = await tauri.invoke('update_job');
      running = Boolean(job && job.running);
      renderJob(job || {});
      if (wasRunning !== running) {
        wasRunning = running;
        await refreshInfo();
      }
    } catch (_err) {
      running = false;
    } finally {
      schedulePoll(running ? 700 : 3000);
    }
  }

  async function act(command, args) {
    try {
      await tauri.invoke(command, args);
      wasRunning = true;
      if (info) renderInfo(info);
      schedulePoll(200);
    } catch (err) {
      callout(String(err));
    }
  }

  function wire() {
    $('back').addEventListener('click', () => tauri.invoke('open_workbench').catch((err) => callout(String(err))));
    $('update').addEventListener('click', () => act('update_core', {
      options: { tests: $('opt-tests').checked, adapters: $('opt-adapters').checked },
    }));
    $('opt-adapters').addEventListener('change', () => { adaptersTouched = true; });
    $('rollback').addEventListener('click', () => {
      const button = $('rollback');
      if (!button.classList.contains('confirm')) {
        button.classList.add('confirm');
        button.textContent = 'Підтвердити повернення';
        confirmTimer = window.setTimeout(() => {
          button.classList.remove('confirm');
          button.textContent = 'Повернути попередню';
        }, 4000);
        return;
      }
      window.clearTimeout(confirmTimer);
      button.classList.remove('confirm');
      button.textContent = 'Повернути попередню';
      act('update_rollback');
    });
    $('shell-build').addEventListener('click', () => act('update_shell'));
    $('installer').addEventListener('click', () => tauri.invoke('open_installer').catch((err) => callout(String(err))));
    $('open-logs').addEventListener('click', () => tauri.invoke('open_folder', { which: 'logs' }).catch((err) => callout(String(err))));
    $('open-root').addEventListener('click', () => tauri.invoke('open_folder', { which: 'root' }).catch((err) => callout(String(err))));
    $('autostart').addEventListener('change', async (event) => {
      try {
        event.target.checked = await tauri.invoke('set_autostart', { on: event.target.checked });
      } catch (err) {
        event.target.checked = !event.target.checked;
        callout(String(err));
      }
    });
  }

  wireThemeToggle();
  if (!tauri) {
    $('offline').hidden = false;
    document.querySelectorAll('button:not(#theme-toggle), input').forEach((el) => { el.disabled = true; });
    return;
  }
  wire();
  refreshInfo();
  poll();
  // Each refresh walks the source tree and asks git, so a window hidden in the tray stays quiet.
  window.setInterval(() => { if (!wasRunning && !document.hidden) refreshInfo(); }, 15000);
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      window.clearTimeout(pollTimer);
      return;
    }
    if (!wasRunning) refreshInfo();
    poll();
  });
})();
