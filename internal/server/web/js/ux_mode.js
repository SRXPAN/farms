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

  // Phones and a 200 % zoom have no foot of the side panel: there the switch lives in the menu of the brand.
  const narrow = matchMedia('(max-width: 720px)');
  function placeSwitch() {
    const sw = document.getElementById('ux-mode-switch'), home = document.getElementById(narrow.matches ? 'brand-menu' : 'side-foot');
    if (!sw || !home || sw.parentElement === home) return;
    if (narrow.matches) sw.setAttribute('role', 'menuitem');
    else sw.removeAttribute('role');
    home.append(sw);
  }

  function apply(mode, persist = false) {
    if (persist) FW.store.write(KEY, mode);
    document.body.dataset.uxMode = mode;
    const nav = document.getElementById('nav');
    if (nav) {
      const labels = FW.placeNames();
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
        if (narrow.matches) FW.brandMenu?.close(true);
        apply(next, true);
        if (next === 'simple' && FW.mode === 'canvas') FW.go('videos');
        else FW.refresh();
      };
    }
    syncSimpleLinks(mode);
    if (FW.mode) FW.nameView();
  }

  function syncSimpleLinks(mode) {
    const foot = document.getElementById('side-foot');
    if (!foot) return;
    let quick = document.getElementById('ux-simple-create');
    if (mode === 'simple') {
      if (!quick) {
        quick = el('button', { id: 'ux-simple-create', type: 'button', class: 'ux-simple-nav-cta', title: 'Створити відео', 'aria-label': 'Створити відео', onclick: () => FW.openCreationChooser() },
          icon('plus', 18), el('span', {}, 'Створити відео'));
        foot.prepend(quick);
      }
      quick.hidden = false;
      let cal = document.getElementById('ux-simple-cal');
      if (!cal) {
        cal = el('button', { id: 'ux-simple-cal', type: 'button', class: 'ux-simple-nav-link', title: 'Календар', 'aria-label': 'Календар', onclick: () => FW.go('videos/calendar') },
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
    placeSwitch();
    narrow.addEventListener('change', placeSwitch);
    apply(currentMode(), false);
    const canvasLink = document.querySelector('#nav a[data-view="canvas"]');
    canvasLink?.addEventListener('click', e => {
      if (!FW.uxMode.isSimple()) return;
      e.preventDefault();
      // The header of the window names the brand and changes it, also when the page shows the whole farm.
      FW.withBrand(() => FW.openNodeStudio({ type: 'render', brand: FW.brand || D.brands[0].id, part: 'characters' }));
    });
  });
  FW.on('health', () => apply(currentMode(), false));
})();
