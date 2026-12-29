'use strict';
// The top bar: health of the connections, the autopilot switch, «Створити» and the theme.
(() => {
  const { el, by, icon, data: D } = FW;

  function vitals() {
    const checks = D.doctor?.checks || [];
    const states = ['llm', 'llm:local'].filter(n => !FW.modelCheck(n)).map(n => checks.find(c => c.name === n)?.status).filter(s => s && s !== 'SKIP');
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
    if (!switcher.hasAttribute('aria-busy')) FW.off(switcher, a?.online ? '' : 'Автопілот зараз недоступний. Перезапустіть програму');
    switcher.setAttribute('aria-label', 'Автопілот');
    switcher.replaceChildren(icon(on ? 'pause' : 'play', 16), el('span', {}, on ? 'Пауза' : 'Пуск автопілоту'));
    const tick = by('tick'), ready = on && Boolean(a?.next_tick) && !a.running;
    if (!tick.hasAttribute('aria-busy')) FW.off(tick, ready ? '' : !on ? 'Спершу увімкніть автопілот' : a?.running ? 'Цикл уже триває' : 'Автопілот ще не призначив наступний цикл');
    tick.classList.toggle('is-ready', ready);
  }

  // Videos of a ready text need no text model: without one its two checks say nothing about a fault.
  FW.modelCheck = name => Boolean(D.info?.model_off) && (name === 'llm' || name === 'config');
  const failed = () => (D.doctor?.checks || []).filter(c => c.status === 'FAIL' && !FW.modelCheck(c.name));
  FW.brokenChecks = () => [...new Set(failed().map(c => FW.sys.label(c.name)))].slice(0, 4);
  FW.settingsBroken = () => Boolean(D.info?.config_errors?.length || D.doctorFailed || failed().length);

  function drawHealth() {
    const m = D.maintenance, doctor = D.doctor;
    const issue = m?.blocked || FW.settingsBroken();
    const warning = FW.backupDue() || D.doctorFailed || doctor?.checks?.some(c => (c.status === 'FAIL' || c.status === 'WARN') && !FW.modelCheck(c.name));
    const dot = by('health');
    dot.className = 'dot ' + (issue ? 'bad' : warning ? 'warn' : doctor ? 'ok' : '');
    dot.title = issue ? 'Потрібна увага' : warning ? 'Є попередження' : doctor ? 'Усе гаразд' : 'Перевіряємо';
  }
  FW.backupDue = () => {
    const saved = Date.parse(D.maintenance?.last_backup), failure = Date.parse(D.backupFailed);
    return D.maintenance && (!saved || Date.now() - saved > ((D.maintenance.backup_every_hours || 24) + 2) * 3600000 || failure > saved);
  };

  // ---------- the theme ----------
  FW.setTheme = name => {
    document.documentElement.dataset.theme = name;
    try { localStorage.setItem('fastcore.theme', name); } catch { /* session only */ }
    drawTheme();
    FW.syncDesktopTheme?.(name);
  };
  // The button shows and names the theme it switches to.
  const nextTheme = () => (document.documentElement.dataset.theme === 'light' ? ['dark', 'moon', 'Темна тема'] : ['light', 'sun', 'Світла тема']);
  function drawTheme() {
    const [, glyph, title] = nextTheme(), button = by('theme');
    button.replaceChildren(icon(glyph, 20));
    button.title = title;
    button.setAttribute('aria-label', title);
  }
  FW.toggleTheme = () => FW.setTheme(nextTheme()[0]);

  FW.drawBar = () => { drawPilot(); drawHealth(); drawVitals(); FW.drawSide(); };

  document.addEventListener('DOMContentLoaded', () => {
    const wire = (id, fn) => by(id).addEventListener('click', e => FW.busy(e.currentTarget, () => fn().finally(FW.drawBar)));
    wire('pilot', () => FW.setPilot(FW.pilotOn() ? 'off' : 'on'));
    wire('tick', () => FW.setPilot('tick'));
    by('tick').append(icon('bolt', 18));
    by('tick').title = 'Тік: запустити цикл автопілоту зараз';
    by('tick').setAttribute('aria-label', 'Тік');
    by('add').append(icon('plus', 18), el('span', {}, 'Створити'));
    by('add').setAttribute('aria-label', 'Створити');
    FW.createMenu = FW.menu(by('add'), by('add-menu'), FW.createItems);
    by('theme').onclick = FW.toggleTheme;
    drawTheme();
  });
  FW.on('health', FW.drawBar);
  FW.on('run', FW.drawBar);
})();
