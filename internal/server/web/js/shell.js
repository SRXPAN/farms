'use strict';
// Toolbar, modes, brand filter, theme and refresh rules.
(() => {
  const { el, by, btn, icon, data: D, views } = FW;
  const TITLES = { canvas: 'Схема ферми', videos: 'Відео (9:16)', analytics: 'Аналітика', system: 'Система' };
  const OLD = { dashboard: 'canvas', outbox: 'videos', calendar: 'videos/calendar', 'outbox/calendar': 'videos/calendar',
    topics: 'canvas', registry: 'canvas', pipeline: 'canvas', devices: 'canvas' };

  function theme() {
    const dark = document.documentElement.dataset.theme === 'dark';
    const title = dark ? 'Світла тема' : 'Темна тема';
    by('theme').replaceChildren(icon(dark ? 'sun' : 'moon'));
    by('theme').title = title;
    by('theme').setAttribute('aria-label', title);
  }

  FW.backupDue = () => {
    const saved = Date.parse(D.maintenance?.last_backup);
    const failure = Date.parse(D.backupFailed);
    return D.maintenance && (!saved || Date.now() - saved > 26 * 3600000 || failure > saved);
  };
  FW.pilotOn = () => Boolean(D.autopilot?.online && D.autopilot.enabled);
  FW.pilotNote = () => {
    const a = D.autopilot;
    if (!a) return 'Очікуємо стан автопілота';
    if (!a.online) return 'Автопілот недоступний. Перевірте розділ «Система»';
    if (a.running) return a.enabled ? 'Цикл триває' : 'Завершуємо поточний цикл';
    if (!a.enabled) return 'Автопілот на паузі';
    return a.next_tick ? 'Наступний цикл о ' + FW.clock(a.next_tick) : 'Готуємо наступний цикл';
  };
  async function pilot(action) {
    if (action === 'on' && !await FW.confirm('Увімкнути автопілот?',
      'Ферма запускатиме цикли й публікуватиме заплановані відео автоматично. Цей вибір збережеться після перезапуску.', 'Увімкнути')) return;
    const message = { on: 'Автопілот увімкнено', off: 'Автопілот на паузі', tick: 'Цикл запущено' };
    D.autopilot = await FW.send('autopilot', { action }, message[action]);
    status();
    await FW.refresh();
  }
  FW.setPilot = pilot;

  function status() {
    const a = D.autopilot, m = D.maintenance, doctor = D.doctor;
    const on = FW.pilotOn();
    const switcher = by('pilot');
    switcher.setAttribute('aria-checked', String(on));
    switcher.className = on ? a.running ? 'on running' : 'on' : '';
    const z = D['zero-touch'];
    switcher.title = FW.pilotNote() + (z ? `. Тем на автопілоті — ${z.topics}, без ручного схвалення — ${z.hands_off}` : '');
    if (!switcher.hasAttribute('aria-busy')) switcher.disabled = !a?.online;
    switcher.replaceChildren(el('i', { class: 'dot' }), el('span', {}, 'Автопілот'), el('b', {}, on ? 'ON' : 'OFF'));
    const tick = by('tick');
    if (!tick.hasAttribute('aria-busy')) tick.disabled = !on || !a.next_tick || a.running;
    tick.title = on ? 'Почати цикл поза розкладом. ' + FW.pilotNote() : 'Спочатку увімкніть автопілот';
    const issue = m?.blocked || doctor?.has_failures || D.info?.config_errors?.length;
    const warning = FW.backupDue() || D.doctorFailed || doctor?.checks?.some(c => ['WARN', 'FAIL'].includes(c.status));
    const dot = by('health');
    dot.className = 'dot ' + (issue ? 'bad' : warning ? 'warn' : doctor ? 'ok' : '');
    dot.title = issue ? 'Потрібна увага' : warning ? 'Є попередження' : doctor ? 'Усе гаразд' : 'Перевіряємо';
  }
  FW.on('health', status);

  // ---------- brand filter ----------
  FW.syncBrands = () => {
    const filter = by('brand-filter');
    const list = D.brands || [];
    if (FW.brand && list.length && !list.some(b => b.id === FW.brand)) FW.brand = '';
    filter.replaceChildren(el('option', { value: '' }, 'Уся ферма'), ...list.map(b =>
      el('option', { value: b.id }, b.name + (b.status === 'ACTIVE' ? '' : ' · на паузі'))));
    filter.value = FW.brand;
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
    if (start) host.replaceChildren(FW.skeleton());
    host.setAttribute('aria-busy', 'true');
    try {
      const page = await views[FW.mode](FW.sub);
      if (revision !== key) return;
      const top = by('main').scrollTop;
      host.replaceChildren(FW.box('masthead', el('h1', {}, TITLES[FW.mode]), FW.box('tools row', page.tools || [])), page.body);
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
    status();
  };
  // Background completions must leave open edits, players and the live journal intact.
  FW.editing = host => Boolean(host.querySelector(
    'input:focus, textarea:focus, select:focus, .editing, details[open] .event-list') ||
    [...host.querySelectorAll('video')].some(v => !v.paused));
  FW.backgroundRefresh = () => {
    if (FW.mode === 'canvas') return FW.canvas.refresh(true, false);
    if (['system/logs', 'analytics/reply', 'analytics/money'].includes(FW.route) || FW.editing(by('view-' + FW.mode))) return;
    return FW.refresh();
  };

  // ---------- modes ----------
  FW.go = route => {
    if (route === location.hash.slice(1)) navigate();
    else location.hash = route;
  };
  // Opens a node of the canvas from any mode.
  FW.openNode = id => {
    FW.pendingNode = id;
    if (FW.mode === 'canvas') FW.canvas.open(id);
    else FW.go('canvas');
  };
  function navigate() {
    const raw = location.hash.slice(1);
    if (raw === 'main') { by('main').focus(); return; }
    const route = OLD[raw] || raw;
    const [view, sub] = route.split('/');
    FW.mode = Object.hasOwn(TITLES, view) ? view : 'canvas';
    FW.sub = FW.mode === 'canvas' ? '' : sub || '';
    FW.route = FW.mode + (FW.sub ? '/' + FW.sub : '');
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
    document.title = TITLES[FW.mode] + ' · Farm Workbench';
    by('main').scrollTop = 0;
    FW.renderTask();
    if (FW.mode === 'canvas') { revision++; FW.canvas.show(); } else { FW.canvas.hide(); renderPage(true); }
  }

  const nav = [...by('nav').querySelectorAll('a')];
  function wire(id, fn) { by(id).addEventListener('click', e => FW.busy(e.currentTarget, fn)); }
  document.addEventListener('DOMContentLoaded', () => {
    nav.forEach(a => {
      const title = a.textContent;
      a.setAttribute('aria-label', title);
      a.title = title;
      a.replaceChildren(icon(a.dataset.glyph, 17), el('span', {}, title));
      if (a.dataset.view === 'system') a.append(el('i', { id: 'health', class: 'dot' }));
    });
    document.querySelector('.skip').onclick = event => { event.preventDefault(); by('main').focus(); };
    by('main').addEventListener('input', ({ target: field }) => {
      if (field.matches('textarea, input:not([type=search]):not([type=checkbox])')) {
        field.classList.toggle('editing', field.value !== field.defaultValue);
      }
    });
    theme();
    by('theme').onclick = () => {
      const root = document.documentElement;
      root.dataset.theme = root.dataset.theme === 'dark' ? 'light' : 'dark';
      try { localStorage.setItem('fastcore.theme', root.dataset.theme); } catch { /* session only */ }
      theme();
    };
    wire('pilot', () => pilot(FW.pilotOn() ? 'off' : 'on').finally(status));
    by('tick').append(icon('bolt', 16), el('span', {}, 'Запустити тік'));
    wire('tick', () => pilot('tick').finally(status));
    by('add').append(icon('plus', 17), el('span', {}, 'Додати'));
    FW.menu(by('add'), by('add-menu'), FW.addItems());
    const gear = by('brand-settings');
    gear.append(icon('sliders', 17));
    gear.title = 'Налаштування брендів';
    gear.setAttribute('aria-label', gear.title);
    gear.onclick = () => FW.openNode(FW.brand ? 'brand:' + FW.brand : 'brands');
    FW.brand = FW.store.read('fastcore.brand', '');
    by('brand-filter').onchange = e => {
      FW.brand = e.target.value;
      FW.store.write('fastcore.brand', FW.brand || null);
      FW.canvas.filter();
      FW.refresh();
    };
    status();
    window.addEventListener('hashchange', navigate);
    FW.load('brands').then(FW.syncBrands).catch(() => {});
    navigate();
    FW.connect();
    FW.load('info autopilot maintenance zero-touch').then(status).catch(() => FW.offline(true));
    FW.diagnose();
  });
})();
