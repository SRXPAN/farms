'use strict';
// Navigation, modes, brand filter and refresh rules. The bar lives in topbar.js, the rail in sidebar.js.
(() => {
  const { el, by, icon, data: D, views } = FW;
  const TITLES = { videos: 'Відео', analytics: 'Аналітика', canvas: 'Схема', system: 'Налаштування' };
  const SIMPLE = { ...TITLES, videos: 'Мої відео', analytics: 'Огляд тижня', canvas: 'Персонажі' };
  // The menu, the heading and the window say one name, which follows the mode.
  FW.placeNames = () => FW.uxMode?.isSimple() ? SIMPLE : TITLES;
  FW.nameView = () => {
    const name = FW.placeNames()[FW.mode], heading = by('view-' + FW.mode)?.querySelector(':scope > .masthead > h1');
    document.title = name + ' · Frankenstein';
    if (heading) heading.textContent = name;
  };
  const OLD = { outbox: 'videos', calendar: 'videos/calendar', 'outbox/calendar': 'videos/calendar',
    topics: 'canvas', registry: 'canvas', pipeline: 'canvas', devices: 'canvas',
    'system/checks': 'system/components', 'system/maintenance': 'system/storage' };

  // ---------- brand filter ----------
  FW.syncBrands = () => {
    const filter = by('brand-filter');
    const list = D.brands || [];
    if (FW.brand && list.length && !list.some(b => b.id === FW.brand)) FW.brand = '';
    filter.replaceChildren(el('option', { value: '' }, 'Уся ферма'), ...list.map(b =>
      el('option', { value: b.id }, b.name + (b.status === 'ACTIVE' ? '' : ' · пауза'))));
    filter.value = FW.brand;
    FW.drawBar();
  };
  // The menu, the palette and chart rows narrow the screen to one brand. The menu may list a brand
  // before the select has it, so the choice does not go through the select.
  FW.setBrand = id => {
    if (FW.brand === (id || '')) return;
    FW.brand = id || '';
    by('brand-filter').value = FW.brand;
    FW.store.write('fastcore.brand', FW.brand || null);
    FW.canvas.filter();
    FW.refresh();
  };
  FW.inBrand = id => !FW.brand || id === FW.brand;
  // Publications carry an account, not a brand.
  FW.ofBrand = (publications = []) => {
    if (!FW.brand) return publications;
    const own = new Set((D.accounts || []).filter(a => a.brand_id === FW.brand).map(a => a.id));
    return publications.filter(p => own.has(p.account_id));
  };

  // ---------- refresh ----------
  let revision = 0;
  async function renderPage(start, quiet) {
    const key = ++revision;
    const host = by('view-' + FW.mode);
    if (start) host.replaceChildren(FW.skeleton(3));
    host.setAttribute('aria-busy', 'true');
    try {
      const page = await views[FW.mode](FW.sub);
      if (revision !== key || quiet && FW.editing(host)) return; // somebody has begun to type while the data was on its way
      const top = by('main').scrollTop;
      host.replaceChildren(FW.box('masthead', el('h1', {}, FW.placeNames()[FW.mode]), page.nav, FW.box('tools', page.tools || [])), page.body);
      host.classList.toggle('entering', Boolean(start));
      if (!start) by('main').scrollTop = top;
    } catch (error) {
      if (revision === key && !(quiet && FW.editing(host))) host.replaceChildren(FW.failure(error, () => renderPage(true)));
    } finally {
      if (revision === key) host.removeAttribute('aria-busy');
    }
  }
  FW.refresh = async () => {
    FW.changed();
    if (FW.mode === 'canvas') await FW.canvas.refresh(true);
    else await renderPage();
    FW.drawBar();
  };
  // Background completions must leave open edits, players and the live journal intact.
  FW.editing = host => Boolean(host.querySelector(
    'input:focus, textarea:focus, select:focus, .editing, details[open] .event-list') ||
    [...host.querySelectorAll('video')].some(v => !v.paused));
  // Nobody waits for it: without the core the next heartbeat shows «offline» and reads everything again.
  FW.backgroundRefresh = () => {
    FW.changed(); // the core has finished something: an answer that is still on its way tells about the time before
    if (FW.mode === 'canvas') return FW.canvas.refresh(true, false).catch(() => {});
    if (['system/logs', 'analytics/reply'].includes(FW.route) || FW.editing(by('view-' + FW.mode))) return;
    return renderPage(false, true).then(FW.drawBar);
  };

  // ---------- modes ----------
  FW.go = route => {
    if (route === location.hash.slice(1)) navigate();
    else location.hash = route;
  };
  // Opens a tab of «Налаштування» and lights up one card there: openSystemTab('integrations', 'stocks:pexels').
  FW.openSystemTab = (tab = '', key = '') => FW.go('system' + (tab ? '/' + tab : '') + (tab && key ? '/' + encodeURIComponent(key) : ''));
  // Opens a node of the canvas from any mode.
  FW.openNode = id => {
    FW.pendingNode = id;
    if (FW.mode === 'canvas') FW.canvas.open(id);
    else FW.go('canvas');
  };
  function navigate() {
    const raw = location.hash.slice(1);
    if (raw === 'main') { by('main').focus(); return; }
    const route = OLD[raw] || raw.replace(/^home\/(?=.)/, 'videos/'); // the maker used to live on the home page
    const [view, sub, anchor] = route.split('/');
    FW.mode = Object.hasOwn(TITLES, view) ? view : 'canvas';
    FW.sub = FW.mode === 'canvas' ? '' : sub || '';
    FW.route = FW.mode + (FW.sub ? '/' + FW.sub : '');
    FW.anchor = anchor ? decodeURIComponent(anchor) : ''; // the card to light up; the page clears it after use
    FW.closeAll();
    document.body.dataset.mode = FW.mode;
    for (const a of nav) {
      const active = a.dataset.view === FW.mode;
      if (active) a.setAttribute('aria-current', 'page');
      else a.removeAttribute('aria-current');
      const host = by('view-' + a.dataset.view);
      host.hidden = !active;
      if (!active && a.dataset.view !== 'canvas') {
        host.removeAttribute('aria-busy');
        host.replaceChildren();
      }
    }
    FW.nameView();
    by('main').scrollTop = 0;
    FW.renderTask();
    if (FW.mode === 'canvas') { revision++; FW.canvas.show(); } else { FW.stopMiniPlayer(); renderPage(true); }
  }

  const nav = [...by('nav').querySelectorAll('a')];
  document.addEventListener('DOMContentLoaded', () => {
    nav.forEach(a => {
      const title = a.textContent;
      a.setAttribute('aria-label', title);
      a.title = title;
      a.replaceChildren(icon(a.dataset.glyph, 20), el('span', {}, title));
      if (a.dataset.view === 'system') a.append(el('i', { id: 'health', class: 'dot' }));
    });
    document.querySelector('.skip').onclick = event => { event.preventDefault(); by('main').focus(); };
    by('main').addEventListener('input', ({ target: field }) => {
      if (field.matches('textarea, input:not([type=search]):not([type=checkbox])')) {
        field.classList.toggle('editing', field.value !== field.defaultValue);
      }
    });
    // The wordmark is the way home: the whole schema, with nothing open over it.
    document.querySelector('.logo').onclick = event => { event.preventDefault(); FW.closeInspector(); FW.go('canvas'); };
    FW.brand = FW.store.read('fastcore.brand', '');
    by('brand-filter').onchange = e => FW.setBrand(e.target.value);
    FW.drawBar();
    window.addEventListener('hashchange', navigate);
    FW.load('brands').then(FW.syncBrands).catch(() => {});
    navigate();
    FW.connect();
    FW.load('info autopilot maintenance zero-touch accounts devices variants publications sources sources/summary script/state activity').then(FW.drawBar).catch(() => FW.offline(true));
    FW.diagnose();
  });
})();
