'use strict';
// Unified dark/light custom dropdown matching .menu, while keeping an accessible backing <select>
// for FormData, existing JS event handlers, MutationObservers, and Playwright select_option().
(() => {
  const { el, icon } = FW;
  let openMenu = null;

  const hostLayer = anchor => anchor.closest('dialog[open]') || document.body;

  function labelFor(sel) {
    const opt = sel.selectedOptions?.[0] || sel.options?.[sel.selectedIndex] || sel.options?.[0];
    return opt ? opt.textContent : '—';
  }

  function closeOpen(restoreFocus = false) {
    if (!openMenu) return;
    const { menu, btn, cleanup } = openMenu;
    openMenu = null;
    cleanup();
    menu.remove();
    btn.setAttribute('aria-expanded', 'false');
    btn.closest('.ui-select')?.classList.remove('open');
    if (restoreFocus && btn.isConnected) btn.focus({ preventScroll: true });
  }

  function positionMenu(menu, btn) {
    const r = btn.getBoundingClientRect();
    const vw = window.innerWidth, vh = window.innerHeight;
    const minW = Math.max(140, Math.round(r.width));
    menu.style.minWidth = minW + 'px';
    menu.style.maxWidth = Math.min(360, vw - 16) + 'px';
    // Measured, not guessed: a long label must neither leave the window nor hide under its edge.
    const mh = Math.min(320, menu.scrollHeight + 2);
    const below = vh - r.bottom - 12, above = r.top - 12;
    const up = below < mh && above > below;
    const height = Math.max(96, Math.min(mh, up ? above : below));
    menu.style.maxHeight = Math.round(height) + 'px';
    const top = up ? r.top - height - 4 : r.bottom + 4;
    menu.style.top = Math.round(Math.max(8, Math.min(vh - height - 8, top))) + 'px';
    menu.style.left = Math.round(Math.max(8, Math.min(vw - menu.offsetWidth - 8, r.left))) + 'px';
  }

  function toggleMenu(sel, btn) {
    if (sel.disabled) return;
    if (openMenu?.btn === btn) { closeOpen(true); return; }
    closeOpen(false);
    const opts = Array.from(sel.options).map((o, idx) => ({ value: o.value, label: o.textContent, disabled: o.disabled, why: o.why, idx }));
    if (!opts.length) return;

    const menu = el('div', { class: 'ui-select-menu', role: 'listbox', 'aria-label': sel.getAttribute('aria-label') || 'Список' });
    const pick = item => {
      if (item.disabled) return;
      closeOpen(true); // first the focus on the button, then the change: its handler may move the focus further
      if (sel.value !== item.value || sel.selectedIndex !== item.idx) {
        sel.value = item.value;
        sel.selectedIndex = item.idx;
        sel.dispatchEvent(new Event('change', { bubbles: true }));
      }
    };

    const items = opts.map(opt => {
      const selected = sel.selectedIndex === opt.idx;
      const b = el('button', {
        type: 'button', role: 'option', class: 'ui-select-opt' + (selected ? ' is-selected' : '') + (opt.value.startsWith('+') ? ' is-action' : ''), // «+…» adds a thing: it stays in sight
        'aria-selected': String(selected), disabled: opt.disabled || null, why: opt.why,
        onclick: () => pick(opt)
      }, el('span', { class: 'ellipsis' }, opt.label), selected && icon('check', 18));
      b.dataset.idx = String(opt.idx);
      return b;
    });
    menu.replaceChildren(...items);
    hostLayer(btn).append(menu);
    positionMenu(menu, btn);
    btn.setAttribute('aria-expanded', 'true');
    btn.closest('.ui-select')?.classList.add('open');

    const focusIdx = idx => {
      const enabled = items.filter(x => !x.disabled);
      if (!enabled.length) return;
      const clamped = Math.max(0, Math.min(enabled.length - 1, idx));
      enabled[clamped].focus({ preventScroll: true });
      enabled[clamped].scrollIntoView({ block: 'nearest' });
    };

    let typed = '', typedAt = 0;
    const typeAhead = key => {
      typed = Date.now() - typedAt > 700 ? key : typed + key;
      typedAt = Date.now();
      const hit = items.filter(x => !x.disabled).findIndex(x => x.textContent.trim().toLowerCase().startsWith(typed.toLowerCase()));
      if (hit >= 0) focusIdx(hit);
    };
    const onDocDown = e => { if (!menu.contains(e.target) && !btn.contains(e.target)) closeOpen(false); };
    const onKey = e => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeOpen(true); return; }
      const enabled = items.filter(x => !x.disabled);
      const cur = enabled.indexOf(document.activeElement);
      if (e.key === 'ArrowDown') { e.preventDefault(); focusIdx(cur < 0 ? 0 : cur + 1); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); focusIdx(cur <= 0 ? enabled.length - 1 : cur - 1); }
      else if (e.key === 'Home') { e.preventDefault(); focusIdx(0); }
      else if (e.key === 'End') { e.preventDefault(); focusIdx(enabled.length - 1); }
      else if (e.key === 'Tab') { e.preventDefault(); closeOpen(true); }
      else if (e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); typeAhead(e.key); }
    };
    // A page that is still settling moves the button: the menu follows it, and closes only once it is out of sight.
    const onScroll = e => {
      if (menu.contains(e.target)) return;
      const r = btn.getBoundingClientRect(), clip = btn.closest('.ns-col-body, .drawer-body')?.getBoundingClientRect();
      if (r.bottom < (clip?.top ?? 0) || r.top > (clip?.bottom ?? window.innerHeight)) closeOpen(false);
      else positionMenu(menu, btn);
    };
    const onResize = () => closeOpen(false);
    document.addEventListener('pointerdown', onDocDown, true);
    document.addEventListener('keydown', onKey, true);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('resize', onResize);

    openMenu = {
      menu, btn,
      cleanup: () => {
        document.removeEventListener('pointerdown', onDocDown, true);
        document.removeEventListener('keydown', onKey, true);
        window.removeEventListener('scroll', onScroll, true);
        window.removeEventListener('resize', onResize);
      }
    };
    const active = items.find(x => x.classList.contains('is-selected') && !x.disabled) || items.find(x => !x.disabled);
    requestAnimationFrame(() => active?.focus({ preventScroll: true }));
  }

  FW.enhanceSelect = sel => {
    if (!sel || sel.tagName !== 'SELECT' || sel.multiple || sel.dataset.uiEnhanced === '1' || sel.closest('.ui-select')) return sel;
    // A select built off-page is usually appended somewhere else by its caller (FW.field, K.group), which would
    // pull it out of the wrapper and leave it invisible. The page observer enhances it once it is inserted.
    if (!sel.isConnected) return sel;
    sel.dataset.uiEnhanced = '1';
    const text = el('span', { class: 'ellipsis' }, labelFor(sel));
    const btn = el('button', {
      type: 'button', class: 'ui-select-btn', 'aria-haspopup': 'listbox', 'aria-expanded': 'false',
      disabled: sel.disabled || null, title: sel.title || null,
      'aria-label': sel.getAttribute('aria-label') || null,
      onclick: () => toggleMenu(sel, btn),
      onkeydown: e => {
        if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key)) { e.preventDefault(); toggleMenu(sel, btn); }
      }
    }, text, icon('down', 18));

    btn.why = sel.why;

    const wrap = el('div', { class: 'ui-select' + (sel.className ? ' ' + sel.className : '') });
    if (sel.hidden) wrap.hidden = true;
    const parent = sel.parentNode;
    if (parent) parent.insertBefore(wrap, sel);
    sel.classList.add('ui-select-native');
    sel.tabIndex = -1;
    wrap.append(sel, btn);

    const sync = () => {
      text.textContent = labelFor(sel);
      btn.disabled = Boolean(sel.disabled);
      btn.why = sel.why;
      wrap.hidden = Boolean(sel.hidden);
      btn.title = sel.title || text.textContent;
      if (openMenu?.btn === btn) closeOpen(false);
    };
    sel.addEventListener('change', sync);
    sel.addEventListener('focus', () => btn.focus({ preventScroll: true }));
    new MutationObserver(sync).observe(sel, { childList: true, subtree: true, attributes: true, attributeFilter: ['disabled', 'hidden', 'class', 'title'] });
    // Intercept direct .value = ... assignments so text syncs even when callers mutate sel.value without change event.
    const protoDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
    if (protoDesc?.get && protoDesc?.set) {
      Object.defineProperty(sel, 'value', {
        configurable: true,
        get() { return protoDesc.get.call(this); },
        set(v) { protoDesc.set.call(this, v); sync(); }
      });
    }
    sync();
    return sel;
  };

  FW.enhanceSelects = (root = document) => {
    for (const s of root.querySelectorAll('select:not([multiple]):not([data-ui-enhanced])')) FW.enhanceSelect(s);
  };

  const mo = new MutationObserver(muts => {
    for (const m of muts) {
      for (const n of m.addedNodes) {
        if (n.nodeType !== 1) continue;
        if (n.tagName === 'SELECT') FW.enhanceSelect(n);
        else if (n.querySelectorAll) FW.enhanceSelects(n);
      }
    }
  });
  if (document.body) {
    FW.enhanceSelects(document);
    mo.observe(document.body, { childList: true, subtree: true });
  } else {
    document.addEventListener('DOMContentLoaded', () => {
      FW.enhanceSelects(document);
      mo.observe(document.body, { childList: true, subtree: true });
    });
  }
})();
