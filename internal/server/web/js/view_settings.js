'use strict';
// The first settings page: plain rows, each with one action. Nothing here waits for the slow check of the program.
(() => {
  const { el, box, btn, num, icon, data: D } = FW;
  const LINKS = [
    ['llm', 'Модель, яка пише текст', 'Без неї програма не напише сценарій'],
    ['stocks:pexels', 'Відео з Pexels', 'Безкоштовні кадри для ваших тем'],
    ['stocks:pixabay', 'Відео з Pixabay', 'Ще одне джерело безкоштовних кадрів'],
    ['telegram', 'Сповіщення в Telegram', 'Повідомить, коли відео готове або потрібна допомога']
  ];

  const card = (title, note, ...rows) => el('section', { class: 'set-card' }, el('header', {}, el('h2', {}, title), note && el('p', {}, note)), rows);
  const row = (glyph, title, note, ...end) => box('set-row', typeof glyph === 'string' ? icon(glyph, 20) : glyph,
    box('grow', el('strong', {}, title), note && el('small', {}, note)), end.length > 0 && box('set-end', end));

  // ---------- parts that depend on the slow check ----------
  function health() {
    const checks = D.doctor?.checks || [], bad = checks.filter(c => c.status === 'FAIL');
    const [glyph, tone, title, note] = !D.doctor ? ['refresh', '', 'Перевіряємо програму', 'Це триває кілька секунд']
      : D.doctorFailed ? ['alert', 'bad', 'Перевірка не вдалася', 'Спробуйте ще раз']
        : bad.length ? ['alert', 'bad', 'Потрібна увага', FW.count(bad.length, 'проблема', 'проблеми', 'проблем') + ' заважає роботі']
          : ['good', 'ok', 'Програма працює справно', 'Усі потрібні частини на місці'];
    return box('set-health ' + tone, icon(glyph, 28), box('grow', el('strong', {}, title), el('small', {}, note)),
      btn(bad.length ? 'Що не так?' : 'Докладно', () => FW.go('system/checks')));
  }
  function linkState(name) {
    const check = D.doctor?.checks?.find(c => c.name === name);
    if (!check) return FW.pill(D.doctor ? 'Немає даних' : 'Перевіряємо');
    return check.status === 'OK' ? FW.pill('Підключено', 'ok') : check.status === 'SKIP' ? FW.pill('Не підключено') : FW.pill('Не працює', check.status === 'FAIL' ? 'bad' : 'warn');
  }

  // ---------- page ----------
  const toggle = (label, on, fn) => el('button', { type: 'button', class: 'btn switch', role: 'switch', 'aria-checked': String(on), 'aria-label': label, onclick: fn });

  FW.settingsPage = async openConfig => {
    await Promise.all([FW.load('brands accounts'), FW.load('maintenance').catch(() => {})]);
    const m = D.maintenance, usable = m?.total_gb > 0;
    const status = box('set-late', health());
    const links = LINKS.filter(([name]) => name !== 'llm' || !D.info?.llm_local).map(([name, title, note]) => {
      const state = box('set-late', linkState(name));
      state.dataset.link = name;
      return row({ llm: 'script', telegram: 'send' }[name] || 'film', title, note, state,
        btn('Налаштувати', () => openConfig({ name, title, detail: '' }), null, '', { 'aria-label': 'Налаштувати: ' + title }));
    });
    const brands = (D.brands || []).map(b => row(FW.brandAvatar(b), b.name, [b.niche, b.status !== 'ACTIVE' && 'на паузі'].filter(Boolean).join(' · '),
      btn('Змінити', () => FW.brandPanel(b.id), null, '', { 'aria-label': 'Змінити бренд ' + b.name })));
    const accounts = (D.accounts || []).map(a => row(a.platform, a.handle, [FW.label(a.platform), FW.brandName(a.brand_id)].join(' · '),
      FW.needsLogin(a) && FW.pill('Потрібен вхід', 'warn'), btn('Змінити', () => FW.studioNode('acc:' + a.id), null, '', { 'aria-label': 'Змінити канал ' + a.handle })));
    const last = Date.parse(m?.last_backup);
    const page = box('settings', status,
      card('Вигляд', '',
        row('sun', 'Тема', 'Світла або темна', FW.studioKit.segmented('Тема', [['light', 'Світла'], ['dark', 'Темна']], document.documentElement.dataset.theme, FW.setTheme)),
        row('sliders', 'Розширений режим', 'Схема роботи й усі тонкі налаштування', toggle('Розширений режим', FW.expert(), () => FW.setExpert(!FW.expert())))),
      card('Бренди', 'У кожного бренду свій голос, ведучий і теми.', brands, box('set-add', btn('Новий бренд', () => FW.brandForm(() => FW.refresh()), 'plus'))),
      card('Канали', 'Сюди виходять готові відео.', accounts, box('set-add', btn('Новий канал', () => FW.accountForm(() => FW.refresh()), 'plus', '', { disabled: !brands.length }))),
      card('Підключення', 'Ключі зберігаються лише на цьому комп’ютері.', links),
      card('Копії та місце на диску', '',
        row('download', 'Резервна копія', last ? 'Остання: ' + FW.when(m.last_backup) : 'Ще немає жодної', btn('Створити копію', FW.backup)),
        row('folder', 'Місце на диску', usable ? 'Вільно ' + num(m.free_gb) + ' ГБ з ' + num(m.total_gb) + ' ГБ' : 'Немає даних', btn('Прибрати зайве', FW.clean))));
    page.dataset.settings = '';
    return page;
  };

  FW.on('health', () => {
    const page = document.querySelector('#view-system [data-settings]');
    if (!page) return;
    page.querySelector(':scope > .set-late').replaceChildren(health());
    page.querySelectorAll('[data-link]').forEach(host => host.replaceChildren(linkState(host.dataset.link)));
  });
})();
