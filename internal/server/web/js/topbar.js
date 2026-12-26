'use strict';
// The top bar: health of the connections, the autopilot switch, «Створити» and the look of the interface.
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

  // ---------- look of the interface: the theme, the expert mode and the shortcuts ----------
  FW.setTheme = name => {
    document.documentElement.dataset.theme = name;
    try { localStorage.setItem('fastcore.theme', name); } catch { /* session only */ }
    drawTheme();
    FW.syncDesktopTheme?.(name);
  };
  function drawTheme() {
    by('theme').setAttribute('aria-checked', String(document.documentElement.dataset.theme !== 'light'));
  }

  // The last mark of an entry keeps it for the expert mode.
  const creations = () => FW.addItems().filter(([,,, rare]) => !rare || FW.expert());

  let look = null;
  function drawExpert() {
    by('expert').setAttribute('aria-checked', String(FW.expert()));
  }
  async function switchExpert() {
    const on = !FW.expert();
    // The schema leaves the menu together with the expert mode: do not stay on a page without an entry.
    if (!on && FW.mode === 'canvas') { look.close(true); FW.setExpert(on); FW.go('home'); } else await FW.setExpert(on);
    FW.drawBar();
  }

  FW.drawBar = () => { drawPilot(); drawHealth(); drawVitals(); drawExpert(); FW.drawSide(); };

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
    const account = by('account');
    account.append(icon('sliders', 20));
    account.title = 'Вигляд інтерфейсу';
    account.setAttribute('aria-label', account.title);
    look = FW.popup(account, by('account-menu'));
    by('theme').append(icon('moon', 20), el('span', {}, 'Темна тема'), el('i', { class: 'menu-switch' }));
    by('theme').onclick = () => FW.setTheme(document.documentElement.dataset.theme === 'light' ? 'dark' : 'light');
    drawTheme();
    by('expert').append(icon('flow', 20), el('span', {}, 'Розширений режим'), el('i', { class: 'menu-switch' }));
    by('expert').onclick = switchExpert;
    by('hotkeys').append(icon('keyboard', 20), el('span', {}, 'Гарячі клавіші'), el('kbd', { 'aria-hidden': 'true' }, '?'));
    by('hotkeys').onclick = () => { look.close(true); FW.hotkeys(); };
  });
  FW.on('health', FW.drawBar);
  FW.on('run', FW.drawBar);
})();
