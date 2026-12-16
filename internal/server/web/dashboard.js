'use strict';
(() => {
  const { el, box, row, by, btn, data: D, icon, small, num, kpi, svg } = FW;
  const online = () => D.autopilot?.online && D.autopilot?.enabled;
  const isActive = a => a.account_status === 'ACTIVE' && (D.brands || []).some(b => b.id === a.brand_id && b.status === 'ACTIVE');
  async function change(action) {
    if (action === 'on' && !await FW.confirm('Увімкнути автопілот?',
      'Ферма запускатиме цикли й публікуватиме заплановані відео автоматично. Цей вибір збережеться після перезапуску.', 'Увімкнути')) return false;
    const message = { on: 'Автопілот увімкнено', off: 'Автопілот на паузі', tick: 'Цикл запущено' };
    D.autopilot = await FW.send('autopilot', { action }, message[action]);
    FW.sidebar();
    FW.refresh();
    return true;
  }
  function waves() {
    return svg('svg', { viewBox: '0 0 300 112', fill: 'none', class: 'waves', 'aria-hidden': 'true', preserveAspectRatio: 'none' },
      ...Array.from({ length: 14 }, (_, i) => svg('path', {
        d: `M0 ${76 + i * 1.6} C64 ${85 - i * 3} 74 ${3 + i * 5} 140 ${32 + i * 3.6} S224 ${118 - i * 5} 300 ${28 - i * 1.9}`,
        stroke: 'currentColor', 'stroke-width': 1
      })));
  }
  function hero() {
    const a = D.autopilot || {};
    const status = !a.online ? 'Автопілот недоступний' : online() ? 'Ферма на автопілоті' : 'Ферма на паузі';
    const note = !a.online ? 'Перегляньте стан системи' : a.running ?
      (a.enabled ? 'Цикл триває' : 'Завершуємо поточний цикл') : a.enabled ?
        (a.next_tick ? 'Наступний цикл о ' + FW.clock(a.next_tick) : 'Готуємо наступний цикл') : 'Увімкніть автопілот для запуску циклів';
    const z = D['zero-touch'] || {};
    const hint = 'Тем на автопілоті — ' + (z.topics ?? 0) + ', без ручного схвалення — ' + (z.hands_off ?? 0) +
      '. ' + (z.next_digest ? 'Звіт у Telegram ' + FW.date(z.next_digest) : 'Щоденний звіт вимкнено.');
    const tick = btn('Запустити цикл зараз', () => change('tick'), 'play', '', {
      disabled: !online() || !a.next_tick || a.running, title: online() ? 'Почати цикл поза розкладом' : note
    });
    return box('hero card' + (online() ? ' enabled' : ''), box('pilot-icon', icon(online() ? 'signal' : 'pause', 26)),
      box('hero-copy', row(el('h2', {}, status), FW.switcher('Автопілот', online(), on => change(on ? 'on' : 'off'), !a.online)),
        row(icon('clock', 15), small(note), FW.hint(hint))), waves(), a.online ? tick : btn('Діагностика', () => FW.go('system'), 'settings'));
  }
  function guide() {
    const topic = (D.topics?.topics || []).length > 0;
    const variants = D.variants || [];
    const pubs = D.publications || [];
    const brands = D.brands || [];
    const accounts = D.accounts || [];
    const created = variants.some(v => v.has_video || ['READY','REVIEW_BUFFER'].includes(v.status)) || pubs.length > 0;
    const steps = [
      ['Створіть бренд і виберіть нішу', brands.length > 0, () => FW.brandForm?.()],
      ['Підключіть YouTube або TikTok', accounts.some(a => ['youtube','tiktok'].includes(a.platform)),
        () => FW.accountForm?.()],
      ['Додайте тему або стрічку новин', topic || !!(D.feeds?.feeds?.length), () => FW.choose('Звідки брати ідеї?', [
        ['bulb','Тема','Задайте тему самостійно', () => FW.topicForm?.()],
        ['rss','Стрічка новин','Отримуйте ідеї з новин', () => FW.feedForm?.()]])],
      [created && !online() ? 'Увімкніть автопілот' : 'Створіть відео й увімкніть автопілот', created && online(),
        !created ? () => FW.newVideo?.() : D.autopilot?.online ? () => change('on') : () => FW.go('system')]
    ];
    const done = steps.filter(s => s[1]).length;
    if (done === 4) return null;
    return box('guide card stack', box('split', row(el('h2', {}, 'Перші кроки'), small(done + ' з 4')),
      el('progress', { max: 4, value: done, 'aria-label': 'Перші кроки' })),
    box('guide-steps', steps.map(([name, ready, fn], i) => {
      const prefix = el('span', {}, ready ? icon('check', 14) : i + 1);
      return ready ? box('complete', prefix, name) : btn([prefix, name], fn, null, 'guide-step');
    })));
  }
  function metrics() {
    const count = D.status?.report?.counts?.publications?.PUBLISHED || 0;
    const vids = D.analytics?.videos || [];
    const known = vids.filter(v => v.views != null);
    const clicks = vids.filter(v => v.clicks_known);
    const profit = FW.finances?.(D.economics)?.profit ?? null;
    const accounts = D.accounts || [];
    const channels = accounts.filter(a => isActive(a) && !FW.shielded?.(a) && !FW.needsLogin?.(a)).length;
    const views = known.length || !vids.length ? num(FW.sum(known, 'views')) : '—';
    const cash = profit != null ? FW.money(profit) : clicks.length ? num(FW.sum(clicks, 'clicks')) : '—';
    const note = profit != null ? 'За поточний місяць' : clicks.length ? 'Переходи за посиланнями' : 'Ще немає даних';
    return box('metrics',
      kpi('videos', 'Опубліковано', num(count), count + ' / 20 публічних', FW.hint('Орієнтир для першої серії. Робота ферми від нього не залежить.')),
      kpi('eye', 'Перегляди', views, known.length < vids.length ? 'Виміряно ' + known.length + ' із ' + vids.length : 'Усі публічні відео'),
      kpi('wallet', profit == null ? 'Кліки / Дохід' : 'Прибуток', cash, note),
      kpi('channels', 'Активні канали', num(channels), 'Усього підключено ' + accounts.length));
  }
  function issues() {
    const list = [];
    const add = (title, detail, action, fn) => list.push({ title, detail, action, fn });
    const m = D.maintenance || {};
    if (m.blocked) add('Закінчується місце на диску', 'Вільно ' + num(m.free_gb) + ' ГБ. Нові задачі на паузі.', 'Очистити', () => FW.clean?.());
    if (!m.last_backup || Date.now() - Date.parse(m.last_backup) > 26 * 3600000 || D.backupFailed) {
      add('Потрібна резервна копія', m.last_backup ? 'Остання копія · ' + FW.date(m.last_backup) : 'Збережіть стан ферми на диску.', 'Зробити бекап', () => FW.backup?.());
    }
    const seen = new Set();
    for (const p of D.publications || []) {
      if (p.status !== 'ACTION_REQUIRED') continue;
      seen.add(p.id);
      add('Перевірте публікацію · ' + p.handle, FW.label(p.error_code, 'З’ясуйте, чи вийшло відео, щоб уникнути дубля.'),
        'Перевірити', () => FW.studio?.(p.variant_id, p.id));
    }
    for (const a of (D.accounts || []).filter(isActive)) {
      if (FW.needsLogin?.(a)) add('Потрібен вхід · ' + a.handle, FW.label(a.platform) + ' очікує підтвердження.',
        a.publish_mode === 'camoufox' ? 'Увійти в акаунт' : 'Перевірити', () => FW.login?.(a));
      if (FW.shielded?.(a)) add('Захисна пауза · ' + a.handle, 'Перевірте охоплення каналу перед відновленням.',
        'Переглянути', () => FW.go('analytics/health'));
    }
    for (const v of D.variants || []) {
      if (v.qc_status !== 'FAILED' || v.status !== 'REVIEW_BUFFER') continue;
      seen.add(v.id);
      add('Перевірте якість · ' + v.brand_name, FW.videoName?.(v) || 'Відео', 'Переглянути', () => FW.studio?.(v.id));
    }
    for (const p of D.status?.report?.problems || []) {
      if (seen.has(p.id)) continue;
      if (p.status === 'ACTION_REQUIRED') {
        add('Перевірте публікацію', 'Потрібна ваша дія', 'Переглянути', () => FW.go('outbox'));
      } else {
        add(FW.label(p.entity) + ' · ' + FW.label(p.status), FW.errorText(p.error_reason),
          'Розібратися', () => FW.problem?.(p));
      }
    }
    if (D.doctor?.has_failures || D.info?.config_errors?.length || !D.autopilot?.online) {
      add('Перевірте налаштування ферми', 'Для роботи потрібні деякі зміни.', 'Діагностика', () => FW.go('system'));
    }
    return list;
  }
  function attention() {
    const items = issues();
    const card = box('attention card');
    card.id = 'attention';
    if (!items.length) {
      card.append(icon('good', 20), el('strong', {}, 'Усе працює штатно. Втручання не потрібне'));
      return card;
    }
    const line = item => box('item', box('grow', el('strong', {}, item.title), el('small', { class: 'clamp' }, item.detail)),
      btn(item.action, item.fn, null, 'small'));
    function more() {
      const d = FW.drawer('Потребує уваги');
      d.body.append(box('list', items.map(it => line({ ...it, fn: () => { d.close(); return it.fn(); } }))));
    }
    card.classList.add('alerts');
    card.append(row(icon('alert', 18), el('strong', {}, 'Потребує уваги'), FW.pill(items.length, 'warn'),
      items.length > 1 && btn('Показати всі', more, null, 'link')), line(items[0]));
    return card;
  }
  FW.updateAttention = () => {
    if (by('attention')) by('attention').replaceWith(attention());
  };
  function recent() {
    const list = FW.newest ? FW.newest(D.variants || []) : (D.variants || []);
    const videos = list.filter(v => v.has_video || v.has_cover).slice(0, 5);
    return box('recent stack', FW.h('Останні відео', el('a', { class: 'text-link', href: '#outbox' }, 'Усі відео', icon('arrow', 16))),
      videos.length ? box('strip', videos.map(v => FW.videoCard ? FW.videoCard(v, true) : box('card stack', el('strong', {}, v.brand_name || 'Відео'), FW.badge(v.status)))) :
        FW.empty('videos', 'Тут з’являться ваші відео', 'Виберіть тему або додайте інтерв’ю, щоб створити перший ролик.',
          FW.primary('Створити перше відео', () => FW.newVideo?.())));
  }
  FW.tabs.dashboard = async () => {
    await FW.load('status autopilot zero-touch maintenance brands accounts topics feeds variants publications analytics economics');
    const date = FW.date(new Date(), { weekday: 'long', day: 'numeric', month: 'long' });
    return { tools: [box('today', icon('calendar', 16), date), FW.primary('Створити', FW.create)],
      body: box('dashboard stack', hero(), metrics(), attention(), guide(), recent()) };
  };
})();
