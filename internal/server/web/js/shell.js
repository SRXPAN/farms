'use strict';
// Navigation, toolbar, modes, brand filter, theme and refresh rules.
(() => {
  const { el, by, icon, data: D, views } = FW;
  const TITLES = { home: 'Головна', videos: 'Відео', analytics: 'Статистика', canvas: 'Схема', system: 'Налаштування' };
  const OLD = { dashboard: 'home', outbox: 'videos', calendar: 'videos/calendar', 'outbox/calendar': 'videos/calendar',
    topics: 'canvas', registry: 'canvas', pipeline: 'canvas', devices: 'canvas' };

  FW.setTheme = name => {
    document.documentElement.dataset.theme = name;
    try { localStorage.setItem('fastcore.theme', name); } catch { /* session only */ }
    theme();
  };
  function theme() {
    const dark = document.documentElement.dataset.theme === 'dark';
    const title = dark ? 'Світла тема' : 'Темна тема';
    by('theme').replaceChildren(icon(dark ? 'sun' : 'moon', 16));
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
    if (!a?.online) return 'Недоступний';
    if (a.running) return 'Цикл триває';
    return a.enabled && a.next_tick ? 'Цикл о ' + FW.clock(a.next_tick) : '';
  };
  async function pilot(action) {
    if (action === 'on' && !await FW.confirm('Увімкнути автопілот?', 'Заплановані відео публікуватимуться без підтвердження.', 'Увімкнути')) return;
    const message = { on: 'Автопілот увімкнено', off: 'Автопілот вимкнено', tick: 'Цикл запущено' };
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
    switcher.className = on ? (a.running ? 'on running' : 'on') : '';
    const z = D['zero-touch'];
    switcher.title = ['Сам робить і публікує відео за розкладом', FW.pilotNote(), z && `Тем: ${z.topics}, без схвалення: ${z.hands_off}`].filter(Boolean).join(' · ');
    if (!switcher.hasAttribute('aria-busy')) switcher.disabled = !a?.online;
    switcher.setAttribute('aria-label', 'Автопілот');
    switcher.replaceChildren(el('span', {}, 'Автопілот'), el('i'));

    const tick = by('tick');
    const canTick = on && Boolean(a?.next_tick) && !a.running;
    if (!tick.hasAttribute('aria-busy')) tick.disabled = !canTick;
    tick.classList.toggle('is-ready', canTick);

    const runPass = by('run-pass');
    if (runPass && !runPass.hasAttribute('aria-busy')) runPass.disabled = Boolean(FW.run?.running);

    const issue = m?.blocked || doctor?.has_failures || D.info?.config_errors?.length;
    // Tuning advice is for the expert mode: the simple one shows only what stops the work.
    const warning = FW.backupDue() || D.doctorFailed || doctor?.checks?.some(c => c.status === 'FAIL' || FW.expert() && c.status === 'WARN');
    const dot = by('health');
    dot.className = 'dot ' + (issue ? 'bad' : warning ? 'warn' : doctor ? 'ok' : '');
    dot.title = issue ? 'Потрібна увага' : warning ? 'Є попередження' : doctor ? 'Усе гаразд' : 'Перевіряємо';
  }
  FW.on('health', status);
  FW.on('run', status);

  // ---------- brand filter ----------
  FW.syncBrands = () => {
    const filter = by('brand-filter');
    const list = D.brands || [];
    if (FW.brand && list.length && !list.some(b => b.id === FW.brand)) FW.brand = '';
    filter.replaceChildren(el('option', { value: '' }, 'Усі бренди'), ...list.map(b =>
      el('option', { value: b.id }, b.name + (b.status === 'ACTIVE' ? '' : ' · пауза'))));
    filter.value = FW.brand;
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
      host.replaceChildren(el('h1', { class: 'sr-only' }, TITLES[FW.mode]), FW.box('masthead', page.nav, FW.box('tools', page.tools || [])), page.body);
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
    status();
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
  // Newcomers see the short version of every screen. The schema and the rare settings wait for this switch.
  FW.expert = () => Boolean(FW.store.read('fastcore.expert', false));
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
      if (kind === 'brands') return FW.go('system');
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
    const [view, sub] = route.split('/');
    FW.mode = Object.hasOwn(TITLES, view) ? view : 'home';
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
    by('page-title').textContent = TITLES[FW.mode];
    document.title = TITLES[FW.mode] + ' · Frankenstein';
    by('main').scrollTop = 0;
    FW.renderTask();
    if (FW.mode === 'canvas') { revision++; FW.canvas.show(); } else { FW.stopMiniPlayer(); renderPage(true); }
  }

  const nav = [...by('nav').querySelectorAll('a')];
  function wire(id, fn) { by(id).addEventListener('click', e => FW.busy(e.currentTarget, fn)); }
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
    theme();
    by('theme').onclick = () => FW.setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');
    document.body.dataset.expert = String(FW.expert());
    const area = by('pilot-area');
    wire('pilot', () => pilot(FW.pilotOn() ? 'off' : 'on').finally(status));
    by('tick').append(icon('bolt', 16), el('span', {}, 'Цикл зараз'));
    by('tick').title = 'Запустити цикл автопілоту зараз';
    wire('tick', () => pilot('tick').finally(status));
    const runPass = FW.btn(el('span', {}, 'Запустити'), () => FW.act('run', { dry_run: false }, 'Обробку запущено').finally(status),
      'play', 'primary', { id: 'run-pass', title: 'Запустити обробку черги' });
    area.insertBefore(runPass, by('pilot'));
    by('add').append(icon('plus', 16), el('span', {}, 'Додати'));
    by('add').setAttribute('aria-label', 'Додати');
    by('add').title = 'Додати';
    FW.menu(by('add'), by('add-menu'), () => FW.addItems().filter(([,,, rare]) => !rare || FW.expert()));
    const gear = by('brand-settings');
    gear.append(icon('sliders', 16));
    gear.title = 'Бренди';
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
    FW.load('info autopilot maintenance zero-touch accounts devices variants publications sources').then(status).catch(() => FW.offline(true));
    FW.diagnose();
  });
})();
