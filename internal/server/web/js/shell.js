'use strict';
// Navigation, modes, brand filter and refresh rules. The bar lives in topbar.js, the rail in sidebar.js.
(() => {
  const { el, by, icon, data: D, views } = FW;
  const TITLES = { home: 'Головна', videos: 'Відео', analytics: 'Аналітика', canvas: 'Схема', system: 'Система' };
  const OLD = { dashboard: 'home', outbox: 'videos', calendar: 'videos/calendar', 'outbox/calendar': 'videos/calendar',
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
  // The same path as the select: the palette and chart rows narrow the screen to one brand.
  FW.setBrand = id => {
    const filter = by('brand-filter');
    if (filter.value === (id || '')) return;
    filter.value = id || '';
    filter.dispatchEvent(new Event('change'));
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
  async function renderPage(start) {
    const key = ++revision;
    const host = by('view-' + FW.mode);
    if (start) host.replaceChildren(FW.skeleton(3));
    host.setAttribute('aria-busy', 'true');
    try {
      const page = await views[FW.mode](FW.sub);
      if (revision !== key) return;
      const top = by('main').scrollTop;
      host.replaceChildren(FW.box('masthead', el('h1', {}, TITLES[FW.mode]), page.nav, FW.box('tools', page.tools || [])), page.body);
      host.classList.toggle('entering', Boolean(start));
      if (!start) by('main').scrollTop = top;
    } catch (error) {
      if (revision === key) host.replaceChildren(FW.failure(error, () => renderPage(true)));
    } finally {
      if (revision === key) host.removeAttribute('aria-busy');
    }
  }
  FW.refresh = async () => {
    if (FW.mode === 'canvas') await FW.canvas.refresh(true);
    else await renderPage();
    FW.drawBar();
  };
  // Background completions must leave open edits, players and the live journal intact.
  FW.editing = host => Boolean(host.querySelector(
    'input:focus, textarea:focus, select:focus, .editing, details[open] .event-list') ||
    [...host.querySelectorAll('video')].some(v => !v.paused));
  FW.backgroundRefresh = () => {
    if (FW.mode === 'canvas') return FW.canvas.refresh(true, false);
    if (['system/logs', 'analytics/reply'].includes(FW.route) || FW.editing(by('view-' + FW.mode))) return;
    return FW.refresh();
  };

  // ---------- modes ----------
  FW.go = route => {
    if (route === location.hash.slice(1)) navigate();
    else location.hash = route;
  };
  // Opens a tab of «Система» and lights up one card there: openSystemTab('integrations', 'stocks:pexels').
  FW.openSystemTab = (tab = '', key = '') => FW.go('system' + (tab ? '/' + tab : '') + (tab && key ? '/' + encodeURIComponent(key) : ''));
  // Without the expert mode every screen is short: the maker replaces the schema, rare settings are out of sight.
  FW.expert = () => Boolean(FW.store.read('fastcore.expert', true));
  FW.setExpert = on => {
    FW.store.write('fastcore.expert', on);
    document.body.dataset.expert = String(on);
    return FW.refresh();
  };
  // Opens a node of the canvas from any mode. Without the schema its studio opens right here.
  FW.openNode = id => {
    if (!FW.expert() && FW.mode !== 'canvas') {
      const [kind, key] = id.split(':');
      if (kind === 'brand') return FW.brandPanel(key);
      if (kind === 'brands') return FW.brandsPanel();
      if (FW.studioNode(id === 'import' ? { type: 'sources', brand: FW.brand || '', donor: true } : id)) return;
    }
    FW.pendingNode = id;
    if (FW.mode === 'canvas') FW.canvas.open(id);
    else FW.go('canvas');
  };
  function navigate() {
    const raw = location.hash.slice(1);
    if (raw === 'main') { by('main').focus(); return; }
    const route = OLD[raw] || raw;
    const [view, sub, anchor] = route.split('/');
    FW.mode = Object.hasOwn(TITLES, view) ? view : FW.expert() ? 'canvas' : 'home';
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
    document.title = TITLES[FW.mode] + ' · Frankenstein';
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
    document.body.dataset.expert = String(FW.expert());
    FW.brand = FW.store.read('fastcore.brand', '');
    by('brand-filter').onchange = e => {
      FW.brand = e.target.value;
      FW.store.write('fastcore.brand', FW.brand || null);
      FW.canvas.filter();
      FW.refresh();
    };
    FW.drawBar();
    window.addEventListener('hashchange', navigate);
    FW.load('brands').then(FW.syncBrands).catch(() => {});
    navigate();
    FW.connect();
    FW.load('info autopilot maintenance zero-touch accounts devices variants publications sources activity').then(FW.drawBar).catch(() => FW.offline(true));
    FW.diagnose();
  });
})();
