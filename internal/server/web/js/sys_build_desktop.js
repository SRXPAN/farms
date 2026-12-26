'use strict';
// Desktop Tauri IPC bridge for «Система → Збірка та оновлення».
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

  const emit = () => FW.emit('desktop', { info, job, updating });

  function applyJob(next) {
    if (!next || typeof next !== 'object') return job;
    const prevRunning = wasRunning;
    job = next;
    updating = Boolean(next.running);
    wasRunning = updating;
    emit();
    if (prevRunning && !updating) refreshInfo().catch(() => {});
    return job;
  }

  async function invoke(cmd, args) {
    const api = core();
    if (!api) throw Error('Доступно у вікні Frankenstein.exe');
    return api.invoke(cmd, args);
  }

  async function refreshInfo() {
    if (!core()) return null;
    ensureListeners();
    const next = await invoke('settings_info');
    if (next && typeof next === 'object') {
      info = next;
      emit();
    }
    return info;
  }

  async function refreshJob() {
    if (!core()) return null;
    ensureListeners();
    const next = await invoke('update_job');
    return applyJob(next);
  }

  async function act(cmd, args) {
    await invoke(cmd, args);
    updating = true;
    wasRunning = true;
    emit();
    refreshJob().catch(() => {});
    schedulePoll(1200);
  }

  const hasPending = () => Boolean(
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
      try { await refreshJob(); } catch { /* ignore transient IPC error */ }
      finally { polling = false; }
      schedulePoll(updating ? 1200 : 3500);
      return;
    }
    if (FW.route === 'system/build') {
      polling = true;
      try { await Promise.allSettled([refreshJob(), refreshInfo()]); }
      finally { polling = false; }
    }
    schedulePoll(3500);
  }

  FW.desktop = {
    available: () => Boolean(core()),
    get updating() { return updating; },
    get info() { return info; },
    get job() { return job; },
    invoke,
    refreshInfo,
    refreshJob,
    act,
    hasPending
  };

  FW.syncDesktopTheme = theme => {
    const api = core();
    if (!api) return;
    api.invoke('set_ui_theme', { theme }).catch(() => {});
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
