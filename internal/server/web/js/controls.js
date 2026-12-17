'use strict';
(() => {
  const { el, box, row, icon, by } = FW;
  const panels = [];
  const top = () => panels.at(-1)?.dialog || document.body;

  FW.toast = (message, tone = 'ok') => {
    const host = by('toasts');
    top().append(host);
    const item = box('toast ' + tone, icon(tone === 'ok' ? 'good' : 'alert'), el('span', {}, message));
    item.append(FW.ib('Закрити сповіщення', 'close', () => item.remove()));
    host.append(item);
    if (host.children.length > 4) host.firstElementChild.remove();
    setTimeout(() => item.remove(), tone === 'bad' ? 8500 : 4000);
  };
  FW.busy = async (button, fn) => {
    if (button.disabled) return;
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
    try { return await fn(button); }
    catch (error) { FW.toast(FW.errorText(error), 'bad'); }
    finally {
      button.disabled = false;
      button.removeAttribute('aria-busy');
    }
  };
  FW.btn = (title, fn, glyph, style = '', attrs = {}) =>
    el('button', { type: 'button', class: ('btn ' + style).trim(), ...attrs,
      onclick: e => FW.busy(e.currentTarget, fn) }, glyph && icon(glyph, 17), title);
  FW.ib = (title, glyph, fn) => FW.btn(null, fn, glyph, 'icon-only ghost', { title, 'aria-label': title });
  FW.primary = (text, fn, glyph = 'plus') => FW.btn(text, fn, glyph, 'primary');
  FW.pill = (text, tone = '', dot = false, attrs = {}) => el('span', { ...attrs, class: ('badge ' + tone).trim() }, dot && el('i', { class: 'dot' }), text);
  FW.badge = (state, title, attrs = {}) => FW.pill(title || FW.label(state), FW.tone(state), true, attrs);
  FW.avatar = title => el('span', { class: 'avatar', 'aria-hidden': 'true' }, Array.from(title?.trim() || '•')[0].toUpperCase());
  FW.logo = (name, size = 20) => el('span', { class: 'platform-logo', title: FW.label(name), 'aria-label': FW.label(name) }, icon(name, size));
  FW.callout = (text, tone = 'blue', glyph = 'info') => box('callout ' + tone, icon(glyph), el('span', {}, text));
  FW.empty = (glyph, title, lead, action) => box('empty card', box('stamp', icon(glyph, 26)),
    el('h3', {}, title), lead && el('p', {}, lead), action);
  FW.failure = (error, retry) => FW.empty('alert', 'Не вдалося завантажити', FW.errorText(error),
    FW.btn('Спробувати ще', retry, 'refresh'));
  FW.skeleton = (n = 3) => box('skeleton', el('span', { class: 'sr-only', role: 'status' }, 'Завантаження'),
    Array.from({ length: n }, () => el('i')));

  FW.subnav = (root, current, items) => el('nav', { class: 'subnav', 'aria-label': 'Вигляд' },
    items.map(([route, label, glyph]) => el('a', { href: '#' + root + (route && '/' + route),
      'aria-current': route === current ? 'page' : null }, glyph && icon(glyph, 16), label)));
  FW.detail = (summary, ...kids) => el('details', { class: 'details' },
    el('summary', {}, summary, icon('down', 16)), box('detail-body stack', kids));
  FW.values = entries => el('dl', { class: 'values' }, Object.entries(entries)
    .filter(([,v]) => v !== null && v !== undefined && v !== '')
    .map(([k,v]) => [el('dt', {}, k), el('dd', {}, v)]));
  FW.copy = async value => {
    await navigator.clipboard.writeText(value);
    FW.toast('Скопійовано');
  };
  FW.ids = entries => {
    const list = Object.entries(entries).filter(([,v]) => v);
    return list.length ? FW.detail('Ідентифікатори', list.map(([name, value]) =>
      box('copy-line', FW.small(name), el('code', {}, value), FW.ib('Скопіювати', 'copy', () => FW.copy(value))))) : null;
  };
  FW.switcher = (name, on, fn, disabled = false) => FW.btn(null, async button => {
    const changed = await fn(!on);
    if (changed !== false) {
      on = !on;
      button.setAttribute('aria-checked', String(on));
    }
  }, null, 'switch', { role: 'switch', 'aria-label': name, 'aria-checked': String(!!on), disabled });
  FW.drawer = (title, style = '') => {
    const dialog = el('dialog', { class: 'drawer ' + style, 'aria-label': title });
    const body = box('drawer-body stack');
    const foot = el('footer', { class: 'drawer-footer' });
    const cleanups = [];
    const panel = {
      dialog, body, foot,
      cleanup: fn => cleanups.push(fn),
      close: () => {
        if (!dialog.open) return;
        while (panels.at(-1) !== panel) panels.at(-1).close();
        panels.pop();
        dialog.close();
        top().append(by('toasts'));
        dialog.remove();
        cleanups.forEach(fn => fn());
      }
    };
    panels.push(panel);
    const close = FW.ib('Закрити', 'close', panel.close);
    dialog.append(el('header', { class: 'drawer-head' }, el('h2', {}, title), close), body, foot);
    dialog.addEventListener('cancel', e => { e.preventDefault(); panel.close(); });
    let outside = false;
    const beyond = e => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    dialog.addEventListener('pointerdown', e => { outside = beyond(e); });
    dialog.addEventListener('click', e => { if (outside && beyond(e)) panel.close(); });
    document.body.append(dialog);
    dialog.showModal();
    dialog.append(by('toasts'));
    return panel;
  };
  FW.closeAll = () => { while (panels.length) panels.at(-1).close(); };
  FW.confirm = (title, text, accept, danger = false) => new Promise(resolve => {
    const d = FW.drawer(title, 'confirm');
    d.body.append(el('p', {}, text));
    const cancel = FW.btn('Скасувати', d.close);
    d.foot.append(cancel, FW.btn(accept, () => { resolve(true); d.close(); }, null, danger ? 'danger solid' : 'primary'));
    d.cleanup(() => resolve(false));
    cancel.focus();
  });
  FW.readDrawer = async (panel, render) => {
    panel.body.replaceChildren(FW.skeleton());
    try {
      const content = await render();
      if (panel.dialog.open && content) panel.body.replaceChildren(content);
    } catch (error) {
      if (panel.dialog.open) panel.body.replaceChildren(FW.failure(error, () => FW.readDrawer(panel, render)));
    }
  };
  FW.choice = (glyph, name, about, fn) => FW.btn(
    [box('stamp', icon(glyph, 20)), box('choice-copy', el('strong', {}, name), FW.small(about)), icon('right', 16)],
    fn, null, 'choice');
  FW.choose = (title, items) => {
    const d = FW.drawer(title, 'compact');
    for (const [glyph, name, about, fn] of items) {
      d.body.append(FW.choice(glyph, name, about, () => { d.close(); return fn(); }));
    }
  };
  // One popup at a time. Escape, an outside press and a choice all close it.
  FW.menu = (button, host, items) => {
    const toggle = open => {
      host.hidden = !open;
      button.setAttribute('aria-expanded', String(open));
    };
    host.replaceChildren(...items.map(([glyph, title, note, fn]) => el('button', { type: 'button', role: 'menuitem',
      onclick: () => { toggle(false); FW.busy(button, fn); } }, icon(glyph, 18), el('span', {}, title, FW.small(note)))));
    button.addEventListener('click', () => {
      toggle(host.hidden);
      if (!host.hidden) host.firstElementChild.focus();
    });
    host.addEventListener('keydown', e => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (e.key === 'Escape') { e.stopPropagation(); toggle(false); button.focus(); }
      if (!step) return;
      e.preventDefault();
      const list = [...host.children];
      list.at((list.indexOf(document.activeElement) + step) % list.length).focus();
    });
    document.addEventListener('pointerdown', e => {
      if (!host.hidden && !host.contains(e.target) && !button.contains(e.target)) toggle(false);
    });
  };
  FW.kpi = (glyph, title, value, note, extra) => box('card kpi',
    box('split', row(icon(glyph, 17), title), extra), el('strong', {}, value), FW.small(note));
})();
