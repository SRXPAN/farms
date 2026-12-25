'use strict';
// Toolbar, modes, brand filter, theme and refresh rules.
(() => {
  const { el, by, icon, data: D, views } = FW;
  const TITLES = { canvas: 'Схема', videos: 'Відео', analytics: 'Аналітика', system: 'Система' };
  const OLD = { dashboard: 'canvas', outbox: 'videos', calendar: 'videos/calendar', 'outbox/calendar': 'videos/calendar',
    topics: 'canvas', registry: 'canvas', pipeline: 'canvas', devices: 'canvas' };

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

  function queuedCount() {
    const vars = (D.variants || []).filter(v => ['MUTATED', 'RENDERING', 'VALIDATING'].includes(v.status)).length;
    const pubs = (D.publications || []).filter(p => ['SCHEDULED', 'PUBLISHING'].includes(p.status)).length;
    const srcs = (D.sources || []).filter(s => ['PENDING', 'DOWNLOADING', 'TRANSCRIBING'].includes(s.status)).length;
    return vars + pubs + srcs;
  }

  function readiness() {
    const checks = D.doctor?.checks || [];
    const accounts = (D.accounts || []).filter(a => a.account_status !== 'BANNED');
    const devs = D.devices?.devices || [];

    const llmStates = ['llm', 'llm:local'].map(n => checks.find(c => c.name === n)?.status).filter(Boolean);
    let llmTone = '', llmNote = 'Не налаштовано';
    if (llmStates.length) {
      if (llmStates.includes('OK') && !llmStates.includes('FAIL') && !llmStates.includes('WARN')) { llmTone = 'ok'; llmNote = 'Готово'; }
      else if (llmStates.includes('OK') || llmStates.includes('WARN')) { llmTone = 'warn'; llmNote = 'Частково'; }
      else if (llmStates.includes('FAIL')) { llmTone = 'warn'; llmNote = 'Потребує уваги'; }
    } else if (D.info?.llm_provider && (D.info.llm_local || D.info.llm_key_set)) {
      llmTone = D.info.config_errors?.length ? 'warn' : 'ok';
      llmNote = 'Налаштовано';
    }

    const singbox = checks.find(c => c.name === 'singbox');
    const camoufox = accounts.filter(a => a.publish_mode === 'camoufox');
    const proxiedAcc = accounts.filter(a => Boolean(a.proxy_env_key));
    const proxiedDev = devs.filter(d => Boolean(d.proxy_env_key || d.wifi_proxy_host));
    const anyProxy = proxiedAcc.length > 0 || proxiedDev.length > 0;
    let proxyTone = '', proxyNote = 'Вимкнено';
    if ((singbox?.status === 'OK' || (anyProxy && singbox?.status !== 'FAIL')) && (camoufox.length === 0 || proxiedAcc.length === camoufox.length)) {
      proxyTone = 'ok'; proxyNote = 'Готово';
    } else if (singbox?.status === 'WARN' || singbox?.status === 'FAIL' || anyProxy || camoufox.length > 0) {
      proxyTone = 'warn'; proxyNote = 'Частково';
    }

    const adb = checks.find(c => c.name === 'adb');
    const online = devs.filter(d => d.status === 'ONLINE' || d.status === 'BUSY');
    let phoneTone = '', phoneNote = 'Немає пристроїв';
    if (devs.length > 0 && online.length === devs.length) {
      phoneTone = 'ok'; phoneNote = online.length + ' онлайн';
    } else if (online.length > 0 || devs.length > 0 || adb?.status === 'WARN') {
      phoneTone = 'warn'; phoneNote = devs.length ? `${online.length}/${devs.length} онлайн` : 'Перевірте ADB';
    }

    return [
      { id: 'llm', label: 'LLM', tone: llmTone, note: llmNote, go: () => FW.go('system') },
      { id: 'proxy', label: 'Проксі', tone: proxyTone, note: proxyNote, go: () => FW.go('system') },
      { id: 'phone', label: 'Тел.', tone: phoneTone, note: phoneNote, go: () => (devs.length ? FW.openNode('dev:' + devs[0].id) : FW.go('system')) }
    ];
  }

  function status() {
    const a = D.autopilot, m = D.maintenance, doctor = D.doctor;
    const on = FW.pilotOn();
    const busy = Boolean(a?.running || FW.run?.running);
    const queued = queuedCount();
    const switcher = by('pilot');
    switcher.setAttribute('aria-checked', String(on));
    switcher.className = on ? (a.running ? 'on running' : 'on') : '';
    const z = D['zero-touch'];
    switcher.title = [FW.pilotNote(), z && `Тем: ${z.topics}, без схвалення: ${z.hands_off}`].filter(Boolean).join(' · ');
    if (!switcher.hasAttribute('aria-busy')) switcher.disabled = !a?.online;
    switcher.replaceChildren(el('i', { class: 'dot' }), el('span', {}, 'Автопілот'), el('b', {}, on ? 'ON' : 'OFF'));

    const stateEl = by('pilot-status');
    if (stateEl) {
      let text = 'Зупинено', stateTone = 'off';
      if (a && !a.online) { text = 'Інший процес'; stateTone = 'warn'; }
      else if (busy || (on && queued > 0)) { text = queued > 0 ? `Працює · ${queued} в черзі` : 'Працює'; stateTone = 'ok'; }
      else if (on) { text = 'Очікує'; stateTone = 'ok'; }
      stateEl.textContent = text;
      stateEl.dataset.state = stateTone;
      stateEl.title = FW.pilotNote() || text;
    }

    const strip = by('cockpit-ready');
    if (strip) {
      const pills = readiness();
      const firstDev = D.devices?.devices?.[0]?.id || '';
      const key = firstDev + '|' + pills.map(p => `${p.id}:${p.tone}:${p.note}`).join('|');
      if (strip.dataset.key !== key) {
        strip.dataset.key = key;
        strip.replaceChildren(...pills.map(p => el('button', {
          type: 'button',
          class: 'btn small cockpit-pill',
          title: `${p.label} · ${p.note}`,
          'aria-label': `${p.label} · ${p.note}`,
          onclick: p.go
        }, el('i', { class: 'dot ' + p.tone }), el('span', {}, p.label))));
      }
    }

    const tick = by('tick');
    const canTick = on && Boolean(a?.next_tick) && !a.running;
    if (!tick.hasAttribute('aria-busy')) tick.disabled = !canTick;
    tick.classList.toggle('is-ready', canTick);

    const runPass = by('run-pass');
    if (runPass && !runPass.hasAttribute('aria-busy')) runPass.disabled = Boolean(FW.run?.running);

    const issue = m?.blocked || doctor?.has_failures || D.info?.config_errors?.length;
    const warning = FW.backupDue() || D.doctorFailed || doctor?.checks?.some(c => ['WARN', 'FAIL'].includes(c.status));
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
    filter.replaceChildren(el('option', { value: '' }, 'Уся ферма'), ...list.map(b =>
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
    if (start) host.replaceChildren(FW.skeleton());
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
    if (FW.mode === 'canvas') { revision++; FW.canvas.show(); } else { FW.stopMiniPlayer(); renderPage(true); }
  }

  const nav = [...by('nav').querySelectorAll('a')];
  function wire(id, fn) { by(id).addEventListener('click', e => FW.busy(e.currentTarget, fn)); }
  document.addEventListener('DOMContentLoaded', () => {
    nav.forEach(a => {
      const title = a.textContent;
      a.setAttribute('aria-label', title);
      a.title = title;
      a.replaceChildren(icon(a.dataset.glyph, 16), el('span', {}, title));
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
    const area = by('pilot-area');
    area.prepend(
      el('div', { id: 'cockpit-ready', role: 'group', 'aria-label': 'Готовність' }),
      el('span', { id: 'pilot-status', class: 'cockpit-status' })
    );
    wire('pilot', () => pilot(FW.pilotOn() ? 'off' : 'on').finally(status));
    by('tick').append(icon('bolt', 16), el('span', {}, 'Тік'));
    by('tick').title = 'Запустити цикл автопілоту зараз';
    wire('tick', () => pilot('tick').finally(status));
    const runPass = FW.btn(el('span', {}, 'Пуск'), () => FW.act('run', { dry_run: false }, 'Обробку запущено').finally(status),
      'play', 'primary', { id: 'run-pass', title: 'Запустити обробку черги' });
    area.insertBefore(runPass, by('theme'));
    by('add').append(icon('plus', 16), el('span', {}, 'Додати'));
    FW.menu(by('add'), by('add-menu'), FW.addItems());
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
