'use strict';
// Desktop Tauri IPC bridge for «Налаштування → Збірка та оновлення».
(() => {
  const core = () => (window.__TAURI__ && typeof window.__TAURI__.core?.invoke === 'function') ? window.__TAURI__.core : null;
  const evApi = () => (window.__TAURI__ && typeof window.__TAURI__.event?.listen === 'function') ? window.__TAURI__.event : null;

  let info = null;
  let job = null;
  let updating = false;
  let wasRunning = false;
  let listening = false;
  let pollTimer = 0;
  let polling = false;
  let restarting = false;

  const WAIT = 8000;
  const failed = new Map(); // command -> why its last call failed; a successful call clears it

  const emit = () => FW.emit('desktop', { info, job, updating });

  function applyJob(next) {
    if (!next || typeof next !== 'object') return job;
    const prevRunning = wasRunning;
    job = next;
    updating = Boolean(next.running);
    wasRunning = updating;
    emit();
    if (prevRunning && !updating) refreshInfo();
    return job;
  }

  // Tauri rejects with a plain string. A shell older than the page has no right or no code for a new command.
  function explain(cmd, error) {
    const reason = String(error?.message || error || 'невідома помилка');
    const old = /not allowed by ACL|not allowed\. |command \S+ not found/i.test(reason);
    return { cmd, reason, old, text: (old ? 'Оновіть оболонку: цей Frankenstein.exe старіший за сторінку. ' : 'Оболонка не відповідає. ') + reason };
  }

  // Every call ends: with an answer, with the refusal of the shell or after eight seconds.
  async function invoke(cmd, args) {
    const api = core();
    if (!api) throw Error('Доступно у вікні Frankenstein.exe');
    let timer = 0;
    try {
      const reply = await Promise.race([
        api.invoke(cmd, args),
        new Promise((_, reject) => { timer = setTimeout(() => reject(Error(cmd + ': немає відповіді за ' + WAIT / 1000 + ' с')), WAIT); })
      ]);
      failed.delete(cmd);
      return reply;
    } catch (error) {
      const why = explain(cmd, error);
      failed.set(cmd, why);
      throw Error(why.old ? why.text : why.reason);
    } finally {
      clearTimeout(timer);
    }
  }

  // The state of the shell is read in the background: a failure is shown by the page, not thrown at it.
  async function read(cmd, accept) {
    if (!core()) return null;
    ensureListeners();
    try {
      const next = await invoke(cmd);
      if (!next || typeof next !== 'object') throw Error(cmd + ': порожня відповідь');
      return accept(next);
    } catch (error) {
      if (!failed.has(cmd)) failed.set(cmd, explain(cmd, error));
      emit();
      return null;
    }
  }
  const refreshInfo = () => read('settings_info', next => { info = next; emit(); return info; });
  const refreshJob = () => read('update_job', applyJob);

  async function act(cmd, args) {
    await invoke(cmd, args);
    updating = true;
    wasRunning = true;
    emit();
    refreshJob();
    schedulePoll(1200);
  }

  const hasPending = () => Boolean(FW.updates?.pending()) || Boolean(
    info && (info.code_changed || info.build_newer || info.shell_changed || (info.adapters || []).some(a => a.stale))
  );

  async function onCoreRestarted() {
    if (restarting) return;
    restarting = true;
    try {
      FW.offline(false);
      await Promise.allSettled([
        FW.load('info'),
        FW.load('system/changelog'),
        FW.load('autopilot'),
        FW.load('maintenance'),
        refreshInfo()
      ]);
      FW.diagnose?.();
      emit();
    } finally {
      restarting = false;
    }
  }

  function ensureListeners() {
    if (listening) return;
    const api = evApi();
    if (!api) return;
    listening = true;
    Promise.all([
      api.listen('open-system-build', () => FW.openSystemTab('build')),
      api.listen('desktop-update-job', ev => applyJob(ev && typeof ev === 'object' && 'payload' in ev ? ev.payload : ev)),
      api.listen('core-restarted', () => { onCoreRestarted(); })
    ]).catch(() => {
      listening = false;
    });
  }

  function schedulePoll(ms) {
    clearTimeout(pollTimer);
    pollTimer = setTimeout(pollLoop, ms);
  }

  async function pollLoop() {
    if (document.hidden || !core() || polling) {
      schedulePoll(3500);
      return;
    }
    if (updating) {
      polling = true;
      await refreshJob();
      polling = false;
      schedulePoll(updating ? 1200 : 3500);
      return;
    }
    if (FW.route === 'system/build') {
      polling = true;
      await Promise.all([refreshJob(), refreshInfo()]);
      polling = false;
    }
    schedulePoll(3500);
  }

  FW.desktop = {
    available: () => Boolean(core()),
    get updating() { return updating; },
    get info() { return info; },
    get job() { return job; },
    get problem() { return failed.get('settings_info') || failed.get('update_job') || null; },
    invoke,
    refreshInfo,
    refreshJob,
    act,
    hasPending
  };

  FW.syncDesktopTheme = theme => {
    const api = core();
    if (!api) return;
    invoke('set_ui_theme', { theme }).catch(() => {});
  };

  document.addEventListener('DOMContentLoaded', () => {
    if (core()) {
      ensureListeners();
      FW.syncDesktopTheme(document.documentElement.dataset.theme || 'dark');
      Promise.allSettled([refreshInfo(), refreshJob()]);
    }
    schedulePoll(3500);
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden || !core()) return;
    ensureListeners();
    if (updating || FW.route === 'system/build') {
      Promise.allSettled([refreshJob(), refreshInfo()]);
      schedulePoll(updating ? 1200 : 3500);
    }
  });
})();
