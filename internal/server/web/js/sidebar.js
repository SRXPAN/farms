'use strict';
// The left rail: its width, the brand on screen, the queue and the shortcut to updates.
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

  FW.brandAvatar = brand => brand
    ? el('span', { class: 'avatar', 'aria-hidden': 'true' }, brand.name.trim().split(/\s+/).slice(0, 2).map(w => [...w][0]).join('').toUpperCase())
    : el('span', { class: 'avatar', 'aria-hidden': 'true' }, icon('layers', 18));
  FW.brandNow = () => (D.brands || []).find(b => b.id === FW.brand);

  function brandCard() {
    const brand = FW.brandNow();
    const own = (D.accounts || []).filter(a => !brand || a.brand_id === brand.id).length;
    const channels = `${own} ${FW.plural(own, 'канал', 'канали', 'каналів')}`;
    const note = brand ? [brand.market_country || brand.language, channels].filter(Boolean).join(' · ') : channels;
    // The card shows the brand on screen and opens the same menu as the avatar of the top bar.
    let card = by('side-brand').firstElementChild;
    if (!card) by('side-brand').append(card = el('button', { type: 'button', 'aria-haspopup': 'dialog', onclick: () => FW.accountMenu(card) }));
    card.title = (brand?.name || 'Уся ферма') + ' · бренд і режим';
    card.replaceChildren(FW.brandAvatar(brand), box('side-brand-text', el('strong', { class: 'ellipsis' }, brand?.name || 'Уся ферма'), el('small', { class: 'ellipsis' }, note),
      el('small', { class: 'side-pilot' + (FW.pilotOn() ? ' on' : '') }, 'Автопілот ' + (FW.pilotOn() ? 'працює' : 'на паузі'))));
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
  FW.drawSide = () => { brandCard(); foot(); updateNav(); };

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
    const update = by('side-update');
    update.replaceChildren(icon('refresh', 20), el('span', {}, 'Оновлення'), el('i', { class: 'dot side-update-dot', hidden: true, 'aria-hidden': 'true' }));
    update.onclick = () => FW.openSystemTab('build');
    updateNav();
    small.addEventListener('change', draw);
    window.addEventListener('hashchange', updateNav);
    FW.on('desktop', updateNav);
    draw();
  });
})();
