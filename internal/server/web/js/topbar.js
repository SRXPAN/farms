'use strict';
// The top bar: health of the connections, the autopilot switch, «Створити» and the menu of brands, theme and expert mode.
(() => {
  const { el, by, icon, data: D } = FW;

  function vitals() {
    const checks = D.doctor?.checks || [];
    const states = ['llm', 'llm:local'].map(n => checks.find(c => c.name === n)?.status).filter(s => s && s !== 'SKIP');
    const llm = states.length ? (states.every(s => s === 'OK') ? ['ok', 'Готово'] : states.includes('OK') || states.includes('WARN') ? ['warn', 'Частково'] : ['bad', 'Не відповідає'])
      : D.info?.llm_provider && (D.info.llm_local || D.info.llm_key_set) ? ['', 'Налаштовано'] : ['', 'Не налаштовано'];
    const gate = D.maintenance?.singbox;
    const proxy = gate?.running ? ['ok', gate.routes ? gate.routes + ' маршр.' : 'Працює'] : gate?.binary_installed && gate.configured ? ['warn', 'Зупинено'] : ['', 'Не налаштовано'];
    const list = D.devices?.devices || [];
    const online = list.filter(d => ['ONLINE', 'BUSY'].includes(d.status)).length;
    const phone = !list.length ? ['', 'Немає телефонів'] : [online === list.length ? 'ok' : 'warn', `${online} з ${list.length} онлайн`];
    return [['LLM', 'Модель тексту', llm, () => FW.openSystemTab('integrations', 'models')], ['Проксі', 'Проксі', proxy, () => FW.openSystemTab('storage', 'singbox')],
      ['Тел.', 'Телефони', phone, () => (list.length ? FW.openNode('dev:' + list[0].id) : FW.openSystemTab('components', 'adb'))]];
  }
  function drawVitals() {
    by('vitals').replaceChildren(...vitals().map(([label, name, [tone, note], run]) => el('button', { type: 'button', title: name + ' · ' + note,
      'aria-label': name + ' · ' + note, onclick: run }, el('i', { class: 'dot ' + tone }), label)));
  }

  FW.pilotOn = () => Boolean(D.autopilot?.online && D.autopilot.enabled);
  FW.pilotNote = () => {
    const a = D.autopilot;
    if (!a?.online) return 'Недоступний';
    if (a.running) return 'Цикл триває';
    return a.enabled && a.next_tick ? 'Цикл о ' + FW.clock(a.next_tick) : '';
  };
  FW.setPilot = async action => {
    if (action === 'on' && !await FW.confirm('Увімкнути автопілот?', 'Заплановані відео публікуватимуться без підтвердження.', 'Увімкнути')) return;
    const message = { on: 'Автопілот увімкнено', off: 'Автопілот вимкнено', tick: 'Цикл запущено' };
    D.autopilot = await FW.send('autopilot', { action }, message[action]);
    FW.drawBar();
    await FW.refresh();
  };
  function drawPilot() {
    const a = D.autopilot, on = FW.pilotOn(), z = D['zero-touch'];
    const switcher = by('pilot');
    switcher.setAttribute('aria-checked', String(on));
    switcher.className = on ? (a.running ? 'on running' : 'on') : '';
    switcher.title = ['Сам робить і публікує відео за розкладом', FW.pilotNote(), z && `Тем: ${z.topics}, без схвалення: ${z.hands_off}`].filter(Boolean).join(' · ');
    if (!switcher.hasAttribute('aria-busy')) switcher.disabled = !a?.online;
    switcher.setAttribute('aria-label', 'Автопілот');
    switcher.replaceChildren(icon(on ? 'pause' : 'play', 16), el('span', {}, on ? 'Пауза' : 'Пуск автопілоту'));
    const tick = by('tick'), ready = on && Boolean(a?.next_tick) && !a.running;
    if (!tick.hasAttribute('aria-busy')) tick.disabled = !ready;
    tick.classList.toggle('is-ready', ready);
  }

  function drawHealth() {
    const m = D.maintenance, doctor = D.doctor;
    const issue = m?.blocked || doctor?.has_failures || D.info?.config_errors?.length;
    // Tuning advice is for the expert mode: the simple one shows only what stops the work.
    const warning = FW.backupDue() || D.doctorFailed || doctor?.checks?.some(c => c.status === 'FAIL' || FW.expert() && c.status === 'WARN');
    const dot = by('health');
    dot.className = 'dot ' + (issue ? 'bad' : warning ? 'warn' : doctor ? 'ok' : '');
    dot.title = issue ? 'Потрібна увага' : warning ? 'Є попередження' : doctor ? 'Усе гаразд' : 'Перевіряємо';
  }
  FW.backupDue = () => {
    const saved = Date.parse(D.maintenance?.last_backup), failure = Date.parse(D.backupFailed);
    return D.maintenance && (!saved || Date.now() - saved > 26 * 3600000 || failure > saved);
  };

  // ---------- account menu: which brand is on screen, its settings, the theme and the expert mode ----------
  const menu = () => by('account-menu');
  let opener = null; // the avatar, or the brand card of the side menu: the menu opens next to it
  const open = (on, from = by('account')) => {
    if (on) opener = from;
    menu().hidden = !on;
    menu().classList.toggle('at-side', on && from !== by('account'));
    by('account').setAttribute('aria-expanded', String(on && from === by('account')));
    if (on) menu().querySelector('[aria-checked="true"]')?.focus();
  };
  FW.accountMenu = from => open(menu().hidden || opener !== from, from);
  function drawAccount() {
    const brand = FW.brandNow(), button = by('account');
    button.replaceChildren(FW.brandAvatar(brand));
    button.title = (brand?.name || 'Уся ферма') + ' · бренд і тема';
    button.setAttribute('aria-label', button.title);
    const rows = [['', 'Уся ферма', null], ...(D.brands || []).map(b => [b.id, b.name + (b.status === 'ACTIVE' ? '' : ' · пауза'), b])];
    menu().querySelector('.account-brands')?.remove();
    menu().prepend(el('div', { class: 'account-brands', role: 'radiogroup', 'aria-label': 'Бренд на екрані' }, rows.map(([id, name, b]) =>
      el('button', { type: 'button', role: 'radio', 'aria-checked': String((FW.brand || '') === id), 'data-brand': id, onclick: () => { open(false); FW.setBrand(id); } },
        FW.brandAvatar(b), el('span', { class: 'ellipsis' }, name), (FW.brand || '') === id && icon('check', 18)))));
  }
  FW.setTheme = name => {
    document.documentElement.dataset.theme = name;
    try { localStorage.setItem('fastcore.theme', name); } catch { /* session only */ }
    drawTheme();
    FW.syncDesktopTheme?.(name);
  };
  function drawTheme() {
    const dark = document.documentElement.dataset.theme !== 'light', title = dark ? 'Світла тема' : 'Темна тема';
    by('theme').replaceChildren(icon(dark ? 'sun' : 'moon', 20), el('span', {}, title));
    by('theme').setAttribute('aria-label', title);
  }

  // The last mark of an entry keeps it for the expert mode.
  const creations = () => FW.addItems().filter(([,,, rare]) => !rare || FW.expert());

  function drawExpert() {
    const button = by('expert');
    button.setAttribute('aria-checked', String(FW.expert()));
    if (!button.childElementCount) button.append(icon('flow', 20), el('span', {}, 'Розширений режим'), el('i', { class: 'menu-switch' }));
  }
  async function switchExpert() {
    const on = !FW.expert();
    // The schema leaves the menu together with the expert mode: do not stay on a page without an entry.
    if (!on && FW.mode === 'canvas') { open(false); FW.setExpert(on); FW.go('home'); } else await FW.setExpert(on);
    FW.drawBar();
  }

  FW.drawBar = () => { drawPilot(); drawHealth(); drawVitals(); drawAccount(); drawExpert(); FW.drawSide(); };

  document.addEventListener('DOMContentLoaded', () => {
    const wire = (id, fn) => by(id).addEventListener('click', e => FW.busy(e.currentTarget, () => fn().finally(FW.drawBar)));
    wire('pilot', () => FW.setPilot(FW.pilotOn() ? 'off' : 'on'));
    wire('tick', () => FW.setPilot('tick'));
    by('tick').append(icon('bolt', 18));
    by('tick').title = 'Тік: запустити цикл автопілоту зараз';
    by('tick').setAttribute('aria-label', 'Тік');
    by('add').append(icon('plus', 18), el('span', {}, 'Створити'));
    by('add').setAttribute('aria-label', 'Створити');
    FW.menu(by('add'), by('add-menu'), creations);
    const gear = by('brand-settings');
    gear.append(icon('sliders', 20), el('span', {}, 'Налаштування бренду'));
    gear.onclick = () => { open(false); FW.openNode(FW.brand ? 'brand:' + FW.brand : 'brands'); };
    by('theme').onclick = () => FW.setTheme(document.documentElement.dataset.theme === 'light' ? 'dark' : 'light');
    drawTheme();
    const account = by('account');
    account.onclick = () => FW.accountMenu(account);
    by('expert').onclick = switchExpert;
    menu().addEventListener('keydown', e => {
      if (e.key === 'Escape') { e.stopPropagation(); open(false); (opener?.isConnected ? opener : account).focus(); return; }
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (!step) return;
      e.preventDefault();
      const list = [...menu().querySelectorAll('button')];
      list.at((list.indexOf(document.activeElement) + step) % list.length).focus();
    });
    document.addEventListener('pointerdown', e => { if (!menu().hidden && !menu().contains(e.target) && !opener?.contains(e.target)) open(false); });
  });
  FW.on('health', FW.drawBar);
  FW.on('run', FW.drawBar);
})();
