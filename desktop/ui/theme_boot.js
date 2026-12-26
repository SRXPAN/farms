// Runs synchronously in <head> before stylesheets to apply the saved theme without flashing.
(() => {
  'use strict';

  const KEY = 'fastcore.theme';
  const VALID = new Set(['light', 'dark', 'system']);
  const media = typeof window.matchMedia === 'function' ? window.matchMedia('(prefers-color-scheme: light)') : null;
  let stored = 'dark';

  const normalize = (v) => (typeof v === 'string' && VALID.has(v) ? v : null);
  const resolve = (v) => {
    const mode = normalize(v) || 'dark';
    return mode === 'system' ? (media && media.matches ? 'light' : 'dark') : mode;
  };
  const persist = (mode) => {
    try { window.localStorage.setItem(KEY, mode); } catch (_err) { /* storage unavailable */ }
  };

  function apply(value) {
    const mode = normalize(value) || 'dark';
    const resolved = resolve(mode);
    stored = mode;
    document.documentElement.dataset.theme = resolved;
    let meta = document.querySelector('meta[name="color-scheme"]');
    if (!meta && document.head) {
      meta = document.createElement('meta');
      meta.setAttribute('name', 'color-scheme');
      document.head.appendChild(meta);
    }
    if (meta) meta.setAttribute('content', resolved);
    window.dispatchEvent(new CustomEvent('frankenstein-theme-change', { detail: { theme: mode, resolved } }));
    return resolved;
  }

  function syncFromShell(value) {
    const mode = normalize(value);
    if (!mode) return resolve(stored);
    persist(mode);
    return apply(mode);
  }

  function set(value) {
    const mode = normalize(value) || 'dark';
    persist(mode);
    const resolved = apply(mode);
    const core = window.__TAURI__ && window.__TAURI__.core;
    if (core && typeof core.invoke === 'function') core.invoke('set_ui_theme', { theme: mode }).catch(() => {});
    return resolved;
  }

  function initialTheme() {
    try {
      const q = normalize(new URLSearchParams(window.location.search).get('theme'));
      if (q) return q;
    } catch (_err) { /* malformed query */ }
    try {
      const s = normalize(window.localStorage.getItem(KEY));
      if (s) return s;
    } catch (_err) { /* storage unavailable */ }
    return 'dark';
  }

  apply(initialTheme());
  window.FrankensteinTheme = { get: () => document.documentElement.dataset.theme || resolve(stored), set, resolve, syncFromShell };

  if (media && typeof media.addEventListener === 'function') {
    media.addEventListener('change', () => { if (stored === 'system') apply('system'); });
  }

  document.addEventListener('DOMContentLoaded', () => {
    const tauri = window.__TAURI__;
    if (tauri && tauri.core && typeof tauri.core.invoke === 'function') {
      tauri.core.invoke('get_ui_theme').then(syncFromShell).catch(() => {});
    }
    if (tauri && tauri.event && typeof tauri.event.listen === 'function') {
      tauri.event.listen('ui-theme-changed', (ev) => syncFromShell(ev && ev.payload)).catch(() => {});
    }
  });
})();
