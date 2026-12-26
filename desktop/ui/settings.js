// Settings page of the desktop shell: shows what changed since the running build and drives the
// update jobs over Tauri IPC. Data from the shell goes into the page through textContent only.
(() => {
  'use strict';

  const core = window.__TAURI__ && window.__TAURI__.core;
  const tauri = core && typeof core.invoke === 'function' ? core : null;
  const $ = (id) => document.getElementById(id);
  const STEP_ICON = '<svg viewBox="0 0 16 16" focusable="false"><path class="i-check" d="M4 8.5l2.5 2.5L12 5.5"/><path class="i-cross" d="M5.5 5.5l5 5M10.5 5.5l-5 5"/></svg>';
  const STATE_TEXT = { pending: 'очікує', active: 'триває', done: 'готово', failed: 'помилка' };
  const KIND_TEXT = { core: 'Оновлення програми', rollback: 'Повернення версії', shell: 'Збірка інсталятора' };
  const rtf = new Intl.RelativeTimeFormat('uk', { numeric: 'auto' });

  let info = null;
  let wasRunning = false;
  let adaptersTouched = false;
  let confirmTimer = 0;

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
    icon.innerHTML = STEP_ICON; // static markup, no data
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
    $('job-steps').replaceChildren(...job.steps.map(stepItem));
    const result = $('job-result');
    result.textContent = job.error || job.done || '';
    result.className = 'result' + (job.error ? ' bad' : job.done ? ' ok' : '');
    const log = $('job-log');
    const atBottom = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    const content = job.log.join('\n');
    if (log.textContent !== content) {
      log.textContent = content;
      if (atBottom || job.running) log.scrollTop = log.scrollHeight;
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

  async function poll() {
    let running = false;
    try {
      const job = await tauri.invoke('update_job');
      running = job.running;
      renderJob(job);
      if (wasRunning !== running) {
        wasRunning = running;
        await refreshInfo();
      }
    } finally {
      window.setTimeout(poll, running ? 700 : 3000);
    }
  }

  async function act(command, args) {
    try {
      await tauri.invoke(command, args);
      wasRunning = true;
      if (info) renderInfo(info);
    } catch (err) {
      callout(String(err));
    }
  }

  function wire() {
    $('back').addEventListener('click', () => tauri.invoke('open_workbench'));
    $('update').addEventListener('click', () => act('update_core', {
      options: { tests: $('opt-tests').checked, adapters: $('opt-adapters').checked },
    }));
    $('opt-adapters').addEventListener('change', () => { adaptersTouched = true; });
    $('rollback').addEventListener('click', () => {
      const button = $('rollback');
      if (!button.classList.contains('confirm')) {
        button.classList.add('confirm');
        button.textContent = 'Підтвердити повернення';
        confirmTimer = window.setTimeout(() => { button.classList.remove('confirm'); button.textContent = 'Повернути попередню'; }, 4000);
        return;
      }
      window.clearTimeout(confirmTimer);
      button.classList.remove('confirm');
      button.textContent = 'Повернути попередню';
      act('update_rollback');
    });
    $('shell-build').addEventListener('click', () => act('update_shell'));
    $('installer').addEventListener('click', () => tauri.invoke('open_installer').catch((err) => callout(String(err))));
    $('open-logs').addEventListener('click', () => tauri.invoke('open_folder', { which: 'logs' }));
    $('open-root').addEventListener('click', () => tauri.invoke('open_folder', { which: 'root' }));
    $('autostart').addEventListener('change', async (event) => {
      event.target.checked = await tauri.invoke('set_autostart', { on: event.target.checked });
    });
  }

  if (!tauri) {
    $('offline').hidden = false;
    document.querySelectorAll('button, input').forEach((el) => { el.disabled = true; });
    return;
  }
  wire();
  refreshInfo();
  poll();
  // Each refresh walks the source tree and asks git, so a window hidden in the tray stays quiet.
  window.setInterval(() => { if (!wasRunning && !document.hidden) refreshInfo(); }, 15000);
  document.addEventListener('visibilitychange', () => { if (!document.hidden && !wasRunning) refreshInfo(); });
})();
