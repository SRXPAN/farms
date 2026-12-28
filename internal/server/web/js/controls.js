'use strict';
// Buttons, dialogs, lists and other building blocks without any knowledge of the farm.
(() => {
  const { el, box, row, icon, by } = FW;
  const panels = [];
  const top = () => panels.at(-1)?.dialog || document.body;

  const notices = new Map();
  // action: a button inside the notice. It closes the notice.
  FW.toast = (message, tone = 'ok', action = null) => {
    const host = by('toasts');
    const text = String(message ?? '').trim().replace(/\s+/g, ' ');
    if (!text) return;
    if (host.parentElement !== top()) top().append(host);
    const key = tone + ':' + text;
    let entry = notices.get(key);
    if (!entry || !entry.item.isConnected) {
      if (entry) entry.close();
      if (notices.size === 4) notices.values().next().value.close();
      const badge = el('b', { class: 'toast-count', hidden: true });
      const item = box('toast ' + tone, icon(tone === 'ok' ? 'good' : 'alert', 16), el('span', {}, text), badge);
      const close = () => {
        clearTimeout(entry.timer);
        notices.delete(key);
        item.remove();
      };
      entry = { item, badge, close, count: 1 };
      notices.set(key, entry);
      if (action) {
        action.addEventListener('click', close);
        item.append(action);
      }
      item.append(FW.ib('Закрити', 'close', close, 'small'));
      host.append(item);
    } else {
      entry.badge.hidden = false;
      entry.badge.textContent = '×' + ++entry.count;
      clearTimeout(entry.timer);
    }
    entry.timer = setTimeout(entry.close, tone === 'bad' ? 8500 : 4000);
  };
  FW.busy = async (button, fn) => {
    if (button.disabled) return;
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
    try { return await fn(button); }
    catch (error) { FW.toast(FW.errorText(error), 'bad', FW.connections?.fixButton(error)); }
    finally {
      button.disabled = false;
      button.removeAttribute('aria-busy');
    }
  };
  FW.btn = (title, fn, glyph, style = '', attrs = {}) =>
    el('button', { type: 'button', class: ('btn ' + style).trim(), ...attrs,
      onclick: e => FW.busy(e.currentTarget, fn) }, glyph && icon(glyph, 16), title);
  FW.ib = (title, glyph, fn, style = '') => FW.btn(null, fn, glyph, ('icon-only ghost ' + style).trim(), { title, 'aria-label': title });
  FW.primary = (text, fn, glyph = null) => FW.btn(text, fn, glyph, 'primary');
  FW.pill = (text, tone = '', attrs = {}) => el('span', { ...attrs, class: ('badge ' + tone).trim() }, el('i', { class: 'dot ' + tone }), text);
  FW.badge = (state, title, attrs = {}) => FW.pill(title || FW.label(state), FW.tone(state), attrs);
  FW.callout = (text, tone = '', glyph = 'alert') => box('callout ' + tone, icon(glyph, 16), el('span', {}, text));
  FW.empty = (title, action) => box('empty', el('span', {}, title), action);
  FW.failure = (error, retry) => FW.empty(FW.errorText(error), FW.btn('Повторити', retry, 'refresh'));
  FW.skeleton = (n = 3, note = '') => box('skeleton', el('span', { class: note ? '' : 'sr-only', role: 'status' }, note || 'Завантаження'),
    Array.from({ length: n }, () => el('i')));
  FW.subnav = (root, current, items) => el('nav', { class: 'subnav', 'aria-label': 'Розділ' },
    items.map(([route, label]) => el('a', { href: '#' + root + (route && '/' + route), 'aria-current': route === current ? 'page' : null }, label)));
  FW.detail = (summary, ...kids) => el('details', { class: 'details' },
    el('summary', {}, icon('down', 16), summary), box('detail-body', kids));
  FW.values = entries => el('dl', { class: 'values' }, Object.entries(entries)
    .filter(([, v]) => v !== null && v !== undefined && v !== '')
    .map(([k, v]) => [el('dt', {}, k), el('dd', {}, v)]));
  FW.line = (glyph, title, note, ...end) => box('line', typeof glyph === 'string' ? icon(glyph, 16) : glyph,
    box('grow', typeof title === 'string' ? el('strong', { class: 'ellipsis', title }, title) : title,
      note && (typeof note === 'string' ? el('small', { class: 'ellipsis' }, note) : note)), end.some(Boolean) && row(end));
  FW.lines = (...items) => box('lines', items);
  FW.copy = async value => {
    await navigator.clipboard.writeText(value);
    FW.toast('Скопійовано');
  };
  // Database keys: one quiet monospace line at the very end of a panel.
  FW.ids = (...values) => box('ids', values.filter(Boolean).map(value =>
    el('button', { type: 'button', title: 'Скопіювати', onclick: () => FW.copy(value) }, value)));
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
    dialog.append(el('header', { class: 'drawer-head' }, el('h2', { class: 'ellipsis' }, title), FW.ib('Закрити', 'close', panel.close)), body, foot);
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
    if (text) d.body.append(el('p', {}, text));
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
  // One popup at a time. Escape, an outside press and a choice all close it.
  FW.menu = (button, host, items) => {
    const toggle = open => {
      host.hidden = !open;
      button.setAttribute('aria-expanded', String(open));
    };
    const draw = () => host.replaceChildren(...items().map(([glyph, title, fn]) => el('button', { type: 'button', role: 'menuitem',
      onclick: () => { toggle(false); FW.busy(button, fn); } }, icon(glyph, 16), title)));
    button.addEventListener('click', () => {
      if (host.hidden) draw();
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
    // Opens the menu with one entry in focus: the way there from other screens.
    return { open: title => {
      draw();
      toggle(true);
      ([...host.children].find(b => b.textContent === title) || host.firstElementChild).focus();
    } };
  };
})();
