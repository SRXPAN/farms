'use strict';
// Simple vs Professional mode switch (UX2): packaged newcomers start in Simple mode; working copies & operators stay in Pro.
(() => {
  const { el, icon, data: D } = FW;
  const KEY = 'fastcore.ux.mode';

  function hasOperatorSetup() {
    const accounts = (D.accounts || []).length;
    const donors = (D.channels || []).length;
    const feeds = (D.feeds?.feeds || []).length;
    const devices = (D.devices?.devices || []).length;
    const topics = (D.topics?.topics || []).filter(t => t.autopilot_enabled).length;
    return Boolean(accounts || donors || feeds || devices || topics || D.autopilot?.enabled);
  }

  function currentMode() {
    const saved = FW.store.read(KEY, '');
    if (saved === 'simple' || saved === 'pro') return saved;
    if (D.setup?.managed && !hasOperatorSetup()) return 'simple';
    return 'pro';
  }

  function apply(mode, persist = false) {
    if (persist) FW.store.write(KEY, mode);
    document.body.dataset.uxMode = mode;
    const nav = document.getElementById('nav');
    if (nav) {
      const labels = mode === 'simple'
        ? { canvas: 'Персонажі', videos: 'Мої відео', analytics: 'Огляд тижня', system: 'Налаштування' }
        : { canvas: 'Схема', videos: 'Відео', analytics: 'Аналітика', system: 'Налаштування' };
      for (const a of nav.querySelectorAll('a[data-view]')) {
        const text = labels[a.dataset.view];
        const span = a.querySelector('span');
        if (text && span && span.textContent !== text) {
          span.textContent = text;
          a.title = text;
          a.setAttribute('aria-label', text);
        }
      }
    }
    const sw = document.getElementById('ux-mode-switch');
    if (sw) {
      const next = mode === 'simple' ? 'pro' : 'simple';
      const label = next === 'pro' ? 'Професійний режим' : 'Простий режим';
      sw.replaceChildren(icon(next === 'pro' ? 'flow' : 'play', 18), el('span', {}, label));
      sw.title = label;
      sw.setAttribute('aria-label', label);
      sw.onclick = () => {
        apply(next, true);
        if (next === 'simple' && FW.mode === 'canvas') FW.go('videos');
        else FW.refresh();
      };
    }
    syncSimpleLinks(mode);
  }

  function syncSimpleLinks(mode) {
    const foot = document.getElementById('side-foot');
    if (!foot) return;
    let quick = document.getElementById('ux-simple-create');
    if (mode === 'simple') {
      if (!quick) {
        quick = el('button', { id: 'ux-simple-create', type: 'button', class: 'ux-simple-nav-cta', onclick: () => FW.openCreationChooser?.() || FW.go('videos/start') },
          icon('plus', 18), el('span', {}, 'Створити відео'));
        foot.prepend(quick);
      }
      quick.hidden = false;
      let cal = document.getElementById('ux-simple-cal');
      if (!cal) {
        cal = el('button', { id: 'ux-simple-cal', type: 'button', class: 'ux-simple-nav-link', onclick: () => FW.go('videos/calendar') },
          icon('calendar', 18), el('span', {}, 'Календар'));
        quick.after(cal);
      }
      cal.hidden = false;
    } else {
      if (quick) quick.hidden = true;
      const cal = document.getElementById('ux-simple-cal');
      if (cal) cal.hidden = true;
    }
  }

  FW.uxMode = {
    get: currentMode,
    isSimple: () => currentMode() === 'simple',
    set: mode => apply(mode, true),
    sync: () => apply(currentMode(), false)
  };

  document.addEventListener('DOMContentLoaded', () => {
    const foot = document.getElementById('side-foot');
    if (foot && !document.getElementById('ux-mode-switch')) {
      foot.append(el('button', { id: 'ux-mode-switch', type: 'button', class: 'ux-mode-switch' }));
    }
    apply(currentMode(), false);
    const canvasLink = document.querySelector('#nav a[data-view="canvas"]');
    canvasLink?.addEventListener('click', e => {
      if (!FW.uxMode.isSimple()) return;
      e.preventDefault();
      const brand = FW.brand || (D.brands || [])[0]?.id || '';
      if (brand) FW.openNodeStudio({ type: 'render', brand });
      else FW.go('videos/start');
    });
  });
  FW.on('health', () => apply(currentMode(), false));
})();
