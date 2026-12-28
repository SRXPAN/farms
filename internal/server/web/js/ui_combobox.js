'use strict';
// Combobox: a list to choose from and a name of one's own in the same field. The focus stays in the field,
// the list opens in the top layer of its dialog, the same as the menu of ui_select.js.
(() => {
  const { el, box, icon } = FW;
  let seq = 0;
  // Two names that differ only in case and spaces are the same name, exactly as in the core.
  const norm = text => text.trim().replace(/\s+/g, ' ').toLowerCase();

  // options: [{ id, label, note }]. create(text) names the last row, which offers a name that is not in the list.
  // Without a word for an empty list the field is a plain one until set() brings the options.
  FW.combobox = ({ name, label, options = [], value = '', create, empty = 'Нічого не знайдено', onChange, ...attrs }) => {
    const id = 'combo-' + ++seq;
    let items = options, rows = [], menu = null, at = -1, filter = false;
    const input = el('input', { ...attrs, id, name, value, type: 'text', role: 'combobox', autocomplete: 'off', spellcheck: 'false',
      'aria-autocomplete': 'list', 'aria-haspopup': 'listbox', 'aria-expanded': 'false', 'aria-controls': id + '-list' });
    const toggle = el('button', { type: 'button', class: 'combo-toggle', tabindex: '-1', 'aria-hidden': 'true' }, icon('down', 18));
    const node = box('combo', input, toggle);
    const plain = () => !empty && !items.length;
    toggle.hidden = plain();
    const picked = () => items.find(o => norm(o.label) === norm(input.value));

    function place() {
      const r = node.getBoundingClientRect(), vw = window.innerWidth, vh = window.innerHeight;
      menu.style.width = Math.round(Math.min(r.width, vw - 16)) + 'px';
      menu.style.maxHeight = 'none';
      const need = Math.min(320, menu.scrollHeight + 2), below = vh - r.bottom - 12, above = r.top - 12;
      const up = below < need && above > below, height = Math.max(96, Math.min(need, up ? above : below));
      menu.style.maxHeight = Math.round(height) + 'px';
      menu.style.top = Math.round(up ? r.top - Math.min(need, height) - 4 : r.bottom + 4) + 'px';
      menu.style.left = Math.round(Math.max(8, Math.min(vw - menu.offsetWidth - 8, r.left))) + 'px';
    }
    function point(next) {
      at = next;
      rows.forEach((row, i) => row.node.toggleAttribute('data-active', i === at));
      if (rows[at]) {
        input.setAttribute('aria-activedescendant', rows[at].node.id);
        rows[at].node.scrollIntoView({ block: 'nearest' });
      } else input.removeAttribute('aria-activedescendant');
    }
    function pick(row) {
      const before = input.value;
      input.value = row.label;
      close();
      input.focus({ preventScroll: true });
      if (before !== input.value || row.fresh) onChange?.(picked());
    }
    function draw() {
      const text = input.value.trim().replace(/\s+/g, ' '), key = norm(text), now = picked();
      const shown = filter && key ? items.filter(o => norm(o.label).includes(key)) : items;
      rows = shown.map(o => ({ label: o.label, note: o.note, on: o === now }));
      if (create && text && !now) rows.push({ label: text, fresh: true });
      rows.forEach((row, i) => {
        // Not a button: the focus must never leave the field.
        row.node = el('div', { id: `${id}-${i}`, role: 'option', 'aria-selected': String(Boolean(row.on)), title: row.fresh ? null : row.label,
          class: 'ui-select-opt' + (row.on ? ' is-selected' : '') + (row.fresh ? ' combo-new' : ''), onclick: () => pick(row) },
        el('span', { class: row.fresh ? '' : 'ellipsis' }, row.fresh ? create(row.label) : row.label), row.note && el('small', {}, row.note));
      });
      menu.replaceChildren(...rows.map(row => row.node));
      if (!rows.length) menu.append(el('p', { class: 'combo-empty' }, empty));
      place();
      point(rows.findIndex(row => row.on));
    }

    const outside = e => { if (!menu.contains(e.target) && !node.contains(e.target)) close(); };
    const moved = e => {
      if (menu.contains(e.target)) return;
      const r = node.getBoundingClientRect(), clip = node.closest('.ns-col-body, .drawer-body')?.getBoundingClientRect();
      if (r.bottom < (clip?.top ?? 0) || r.top > (clip?.bottom ?? window.innerHeight)) close();
      else place();
    };
    function open(all) {
      if (input.disabled) return;
      if (plain()) return void close();
      filter = !all;
      if (!menu) {
        menu = el('div', { id: id + '-list', class: 'ui-select-menu combo-menu', role: 'listbox', 'aria-label': label });
        menu.addEventListener('pointerdown', e => e.preventDefault());
        menu.addEventListener('mousedown', e => e.preventDefault());
        (node.closest('dialog[open]') || document.body).append(menu);
        node.classList.add('open');
        input.setAttribute('aria-expanded', 'true');
        document.addEventListener('pointerdown', outside, true);
        window.addEventListener('scroll', moved, true);
        window.addEventListener('resize', close);
      }
      draw();
    }
    function close() {
      if (!menu) return;
      menu.remove();
      menu = null;
      node.classList.remove('open');
      input.setAttribute('aria-expanded', 'false');
      input.removeAttribute('aria-activedescendant');
      document.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('scroll', moved, true);
      window.removeEventListener('resize', close);
    }

    input.addEventListener('click', () => {
      if (menu) return;
      input.select();
      open(true);
    });
    toggle.addEventListener('click', () => {
      if (menu) return close();
      input.focus({ preventScroll: true });
      return open(true);
    });
    input.addEventListener('input', () => { open(false); onChange?.(picked()); });
    input.addEventListener('blur', close);
    input.addEventListener('keydown', e => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (step) {
        e.preventDefault();
        if (!menu) open(true);
        else if (rows.length) point(at < 0 ? (step > 0 ? 0 : rows.length - 1) : (at + step + rows.length) % rows.length);
      } else if (menu && e.key === 'Enter') {
        // The first press takes the name, the next one sends the form.
        e.preventDefault();
        if (rows[at]) pick(rows[at]);
        else close();
      } else if (menu && e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        close();
      }
    });
    return { node, input, close, get picked() { return picked(); },
      set: (next, text = '') => { items = next; input.value = text; toggle.hidden = plain(); close(); } };
  };
})();
