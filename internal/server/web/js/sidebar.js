'use strict';
// The left rail: its width, the brand on screen and its menu, the queue and the shortcut to updates.
(() => {
  const { el, box, by, icon, data: D } = FW;
  const KEY = 'fastcore.side';
  const root = document.documentElement;
  const small = matchMedia('(max-width: 1199px)');

  // Without a choice of its own the rail follows the window: names on a wide one, icons on a small one.
  const wide = () => {
    const saved = FW.store.read(KEY);
    return saved ? saved === 'wide' : !small.matches;
  };
  function draw() {
    const open = wide();
    root.dataset.side = open ? 'wide' : 'rail';
    const button = by('side-toggle');
    button.setAttribute('aria-expanded', String(open));
    button.title = open ? 'Згорнути меню' : 'Розгорнути меню';
    button.setAttribute('aria-label', button.title);
  }
  FW.toggleSide = () => {
    FW.store.write(KEY, wide() ? 'rail' : 'wide');
    draw();
  };

  // A menu of the frame. Returns { open(item), close(back) }; item is the entry that gets the focus.
  let shown = null;
  FW.popup = (button, menu, place) => {
    // The settings of a row stand beside its entry: right and left arrows, never one more stop on the way down.
    const items = () => [...menu.querySelectorAll('button:not(.menu-side)')].filter(b => !b.hidden);
    const popup = {
      open(item) {
        if (!by('add-menu').hidden) by('add').click();
        shown = popup;
        place?.();
        menu.hidden = false;
        button.setAttribute('aria-expanded', 'true');
        (item || menu.querySelector('[role=menuitemradio][aria-checked=true]') || items()[0]).focus();
      },
      close(back) {
        if (menu.hidden) return;
        shown = null;
        menu.hidden = true;
        button.setAttribute('aria-expanded', 'false');
        if (back) button.focus();
      }
    };
    button.addEventListener('click', () => {
      if (menu.hidden) popup.open();
      else popup.close();
    });
    menu.addEventListener('keydown', e => {
      const pair = document.activeElement.closest('.menu-row'), main = pair?.firstElementChild, side = pair?.querySelector('.menu-side');
      const list = items(), at = list.indexOf(side === document.activeElement ? main : document.activeElement), last = list.length - 1;
      const next = { ArrowDown: at < last ? at + 1 : 0, ArrowUp: at > 0 ? at - 1 : last, Home: 0, End: last }[e.key];
      if (next !== undefined) { e.preventDefault(); list[next].focus(); }
      else if (side && ['ArrowRight', 'ArrowLeft'].includes(e.key)) { e.preventDefault(); (e.key === 'ArrowRight' ? side : main).focus(); }
      else if (e.key === 'Tab' && menu.getAttribute('role') === 'menu') popup.close(true); // Tab goes on from the button
    });
    menu.addEventListener('focusout', ({ relatedTarget: to }) => { if (to && to !== button && !menu.contains(to)) popup.close(); });
    document.addEventListener('pointerdown', e => { if (!menu.contains(e.target) && !button.contains(e.target)) popup.close(); });
    return popup;
  };
  // Escape works even after a press on an empty spot of the menu, and never reaches the page below.
  document.addEventListener('keydown', e => {
    if (e.key !== 'Escape' || !shown) return;
    e.preventDefault();
    e.stopPropagation();
    shown.close(true);
  }, true);

  FW.brandAvatar = brand => brand
    ? el('span', { class: 'avatar', 'aria-hidden': 'true' }, brand.name.trim().split(/\s+/).slice(0, 2).map(w => [...w][0]).join('').toUpperCase())
    : el('span', { class: 'avatar', 'aria-hidden': 'true' }, icon('layers', 18));
  FW.brandNow = () => (D.brands || []).find(b => b.id === FW.brand);

  function brandCard() {
    const brand = FW.brandNow();
    const own = (D.accounts || []).filter(a => !brand || a.brand_id === brand.id).length;
    const channels = `${own} ${FW.plural(own, 'канал', 'канали', 'каналів')}`;
    const note = brand ? [brand.market_country || brand.language, channels].filter(Boolean).join(' · ') : channels;
    const card = by('side-brand').firstElementChild;
    card.title = (brand?.name || 'Уся ферма') + ' · змінити бренд';
    card.replaceChildren(FW.brandAvatar(brand), box('side-brand-text', el('strong', { class: 'ellipsis' }, brand?.name || 'Уся ферма'), el('small', { class: 'ellipsis' }, note),
      el('small', { class: 'side-pilot' + (FW.pilotOn() ? ' on' : '') }, 'Автопілот ' + (FW.pilotOn() ? 'працює' : 'на паузі'))));
  }

  let context = null, drawn = '';
  const settingsOf = brand => 'Налаштування · ' + brand.name;
  // Without a brand on screen there is nothing to set up here: every brand of the list has settings of its own.
  function brandSettings() {
    const brand = FW.brandNow(), button = by('brand-settings');
    if (!brand && button === document.activeElement) by('brand-new').focus();
    button.hidden = !brand;
    if (!brand) return;
    button.title = settingsOf(brand);
    button.querySelector('span').textContent = button.title;
  }
  // Under the card of the wide menu, beside it in the narrow rail. Phones place it with CSS.
  function placeBrands() {
    const card = by('side-brand').firstElementChild.getBoundingClientRect(), rail = root.dataset.side === 'rail';
    by('brand-menu').style.setProperty('--menu-x', (rail ? card.right + 8 : card.left) + 'px');
    by('brand-menu').style.setProperty('--menu-y', (rail ? card.top : card.bottom + 4) + 'px');
  }
  function brandList() {
    const now = FW.brand || '', list = by('brand-list');
    const rows = [['', 'Уся ферма', null], ...(D.brands || []).map(b => [b.id, b.name + (b.status === 'ACTIVE' ? '' : ' · пауза'), b])];
    // Live updates redraw the bar all the time: an open list keeps its focus and scroll.
    const state = JSON.stringify([now, rows.map(([id, name]) => [id, name])]);
    if (state === drawn) return;
    drawn = state;
    const held = list.contains(document.activeElement) ? document.activeElement : null;
    list.replaceChildren(...rows.map(([id, name, b]) => el('div', { class: 'menu-row', role: 'none' },
      el('button', { type: 'button', role: 'menuitemradio', 'aria-checked': String(now === id), 'data-brand': id, title: name,
        onclick: () => { context.close(true); FW.setBrand(id); } }, FW.brandAvatar(b), el('span', { class: 'ellipsis' }, name), now === id && icon('check', 18)),
      b && el('button', { type: 'button', class: 'menu-side', role: 'menuitem', 'data-settings': id, title: settingsOf(b), 'aria-label': settingsOf(b),
        onclick: () => { context.close(true); FW.openNode('brand:' + id); } }, icon('settings', 18)))));
    if (held) [...list.querySelectorAll('button')].find(b => b.dataset.brand === held.dataset.brand && b.dataset.settings === held.dataset.settings)?.focus();
  }

  const queued = () => (D.activity?.queued ? D.activity.queued.total : (D.variants || []).filter(v => FW.inBrand(v.brand_id) && v.status === 'MUTATING').length);
  function foot() {
    const n = queued();
    const queue = by('side-queue');
    queue.replaceChildren(icon('inbox', 20), el('span', {}, 'Черга'), el('b', { hidden: !n }, FW.num(n)));
    queue.title = 'Черга · ' + n;
    queue.setAttribute('aria-label', queue.title);
  }
  function updateNav() {
    const update = by('side-update');
    if (!update) return;
    if (FW.route === 'system/build') update.setAttribute('aria-current', 'page');
    else update.removeAttribute('aria-current');
    let dot = update.querySelector('.side-update-dot');
    if (!dot) {
      dot = el('i', { class: 'dot side-update-dot', 'aria-hidden': 'true' });
      update.append(dot);
    }
    const updating = Boolean(FW.desktop?.updating);
    const pending = !updating && Boolean(FW.desktop?.hasPending?.());
    dot.hidden = !updating && !pending;
    dot.className = 'dot side-update-dot' + (updating ? ' blue pulse' : pending ? ' warn' : '');
    const title = updating ? 'Оновлення програми · триває' : pending ? 'Оновлення програми · є зміни' : 'Оновлення програми';
    update.title = title;
    update.setAttribute('aria-label', title);
  }
  FW.drawSide = () => { brandCard(); brandList(); brandSettings(); foot(); updateNav(); };

  // The queue lives at the bottom of the schema: open it there.
  async function openQueue() {
    FW.store.write('fastcore.schema.console', true);
    if (FW.mode !== 'canvas') FW.go('canvas');
    FW.canvasConsole.open?.();
  }

  document.addEventListener('DOMContentLoaded', () => {
    by('side-toggle').append(icon('menu', 20));
    by('side-toggle').onclick = FW.toggleSide;
    by('side-queue').onclick = openQueue;
    context = FW.brandMenu = FW.popup(by('side-brand').firstElementChild, by('brand-menu'), placeBrands);
    window.addEventListener('resize', () => { if (shown === context) placeBrands(); });
    const wire = (id, glyph, title, run) => {
      by(id).append(icon(glyph, 20), el('span', { class: 'ellipsis' }, title));
      by(id).onclick = () => { context.close(true); run(); };
    };
    wire('brand-settings', 'settings', '', () => FW.openNode('brand:' + FW.brand));
    wire('brand-new', 'plus', 'Новий бренд', () => FW.brandForm());
    const update = by('side-update');
    update.replaceChildren(icon('refresh', 20), el('span', {}, 'Оновлення'), el('i', { class: 'dot side-update-dot', hidden: true, 'aria-hidden': 'true' }));
    update.onclick = () => FW.openSystemTab('build');
    updateNav();
    brandSettings();
    small.addEventListener('change', draw);
    window.addEventListener('hashchange', updateNav);
    FW.on('desktop', updateNav);
    draw();
  });
})();
