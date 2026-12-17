'use strict';
// Inspector panels of browser channels, the manual outbox and brands.
(() => {
  const { el, box, row, btn, primary, badge, small, pill, ids, data: D } = FW;
  const ORDER = ['ACTION_REQUIRED', 'NEEDS_HUMAN', 'FAILED', 'PUBLISHING', 'EXPORTED', 'SCHEDULED'];

  function queueOf(accounts, withAccount) {
    const own = new Set(accounts.map(a => a.id));
    const all = (D.publications || []).filter(p => own.has(p.account_id));
    const open = all.filter(p => ORDER.includes(p.status)).sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || a.scheduled_at.localeCompare(b.scheduled_at));
    const done = all.filter(p => ['PUBLISHED', 'DRAFT_UPLOADED'].includes(p.status)).reverse().slice(0, 5);
    const names = new Map((D.variants || []).map(v => [v.id, FW.videoName(v)]));
    const card = p => box('idea', box('split', el('strong', { class: 'clamp' }, names.get(p.variant_id) || 'Відео'), badge(p.status)),
      small([withAccount && p.handle, FW.when(p.scheduled_at), FW.label(p.studio_visibility || p.default_visibility, '')].filter(Boolean).join(' · ')),
      (p.error_code || p.error_reason) && small(FW.label(p.error_code, FW.human(p.error_reason))),
      row(btn('Відео', () => FW.studio(p.variant_id, p.id), 'play', 'small ghost'), FW.pubControl(p)));
    return [FW.section(box('split', el('h3', {}, 'Черга публікацій'), pill(FW.num(open.length))),
      open.length ? box('ideas', open.slice(0, 20).map(card)) : small('Запланованих постів немає. Схваліть відео й додайте їх до розкладу.')),
    done.length > 0 && FW.detail('Нещодавно опубліковано · ' + done.length, box('ideas', done.map(card)))];
  }

  function limits(a) {
    return FW.section(box('split', el('h3', {}, 'Ліміти й публікація'), btn('Змінити', () => FW.publisherForm(a), 'edit', 'link')),
      FW.values({ Спосіб: FW.label(a.publish_mode), Видимість: a.publish_mode === 'manual_outbox' ? 'Обираєте під час завантаження' : FW.label(a.default_visibility),
        'Публікацій на день': a.max_posts_per_day, 'Години публікації': a.posting_window_start + ' – ' + a.posting_window_end, 'Де заклик': FW.label(a.cta_mode),
        Проксі: a.publish_mode !== 'camoufox' ? null : a.proxy_env_key ? 'Увімкнено · ' + a.proxy_env_key.replace('PROXY_', '') : 'Без проксі, IP цього ПК' }));
  }
  function brandRules(brandID) {
    const brand = (D.brands || []).find(b => b.id === brandID);
    return brand && FW.detail('Правила бренду · тривалість, заклик, схвалення', FW.policyEditor('brands', brand));
  }
  function warmup(a) {
    if (a.account_status !== 'WARMING_UP') return null;
    const total = a.warmup_days || 4;
    const day = a.warmup_started_at ? Math.min(total, Math.max(1, Math.floor((Date.now() - Date.parse(a.warmup_started_at)) / 86400000) + 1)) : 0;
    return box('stack tight', box('split', small('Прогрів каналу'), small('День ' + day + ' із ' + total)), el('progress', { max: total, value: day, 'aria-label': 'Прогрів каналу' }));
  }
  function shield(a) {
    const h = (D.analytics?.accounts || []).find(x => x.id === a.id) || {};
    return FW.section(box('split', el('h3', {}, 'Захист Shield'), badge(a.health_status)),
      FW.values({ 'Низькі перегляди поспіль': h.zero_view_streak, Причина: FW.shielded(a) ? FW.label(h.reason, 'Падіння охоплення') : null,
        'Пауза до': h.cooldown_until && FW.date(h.cooldown_until), 'Звичне охоплення': h.baseline == null ? null : FW.num(h.baseline) }),
      FW.shielded(a) && btn('Зняти паузу', () => FW.resetShield(a), 'shield', 'small'));
  }
  // The closest post of the channel goes out immediately.
  async function publishNow(a) {
    const next = FW.nextPost([a.id]);
    if (!next) return FW.toast('У черзі немає запланованих постів', 'bad');
    const visibility = FW.visibilityChoices(a.platform, a.publish_mode).includes(a.default_visibility) ? a.default_visibility : 'private';
    if (!await FW.confirm('Опублікувати зараз?', `Найближчий пост каналу ${a.handle} вийде поза розкладом. Видимість: «${FW.label(visibility)}».`, 'Опублікувати')) return;
    await FW.act('publications/' + encodeURIComponent(next.id) + '/publish', { visibility }, 'Публікацію запущено');
  }

  FW.inspectors.channel = {
    idle: ({ data: a }) => {
      const next = FW.nextPost([a.id]);
      return next ? 'Наступний пост ' + FW.when(next.scheduled_at) + '.' : 'Запланованих постів немає.';
    },
    actions: ({ data: a }) => [
      a.publish_mode === 'camoufox' && btn('Увійти (Camoufox)', () => FW.login(a), 'signIn', FW.needsLogin(a) ? 'primary' : ''),
      a.publish_mode !== 'manual_outbox' && btn('Опублікувати зараз', () => publishNow(a), 'send', FW.needsLogin(a) ? '' : 'primary', { disabled: !FW.nextPost([a.id]) || FW.needsLogin(a) }),
      btn('Налаштувати', () => FW.publisherForm(a), 'sliders')],
    body: ({ data: a }) => {
      const device = FW.deviceOf(a);
      return [a.publish_mode !== 'manual_outbox' && FW.section('Сесія', FW.values({ Вхід: FW.label(a.session_status), Акаунт: FW.label(a.account_status) }), warmup(a)),
        a.last_error_screenshot && FW.section('Останній знімок помилки', el('img', { class: 'shot-preview', loading: 'lazy', alt: 'Знімок екрана під час помилки публікації',
          src: '/media/publisher/' + encodeURIComponent(a.id) + '?t=' + encodeURIComponent(a.updated_at) })),
        device && a.publish_mode === 'adb_android' && FW.rowLine(FW.icon('phone'), device.label || device.model, FW.label(device.status), btn('До телефону', () => FW.openNode('dev:' + device.id), 'arrow', 'small')),
        ...queueOf([a]), limits(a), brandRules(a.brand_id), shield(a), FW.accountActions(a), ids({ Канал: a.id, Бренд: a.brand_id })];
    }
  };

  FW.inspectors.outbox = {
    idle: n => n.tone === 'warn' ? 'Пакети готові. Завантажте відео й підтвердьте публікацію.' : 'Готових пакетів немає.',
    actions: () => [primary('Запланувати й експортувати', FW.exportAll, 'download'), btn('Календар', () => FW.go('videos/calendar'), 'calendar')],
    body: n => [...queueOf(n.accounts, true),
      FW.section('Канали', box('lines', n.accounts.map(a => FW.rowLine(FW.logo(a.platform, 18), a.handle, FW.brandName(a.brand_id),
        btn('Налаштувати', () => FW.openNode('acc:' + a.id), 'sliders', 'small')))))]
  };

  // ---------- brands ----------
  const toggleBrand = b => {
    const active = b.status === 'ACTIVE';
    return FW.act('brands/' + b.id + '/status', { status: active ? 'PAUSED' : 'ACTIVE' }, active ? 'Бренд на паузі' : 'Бренд активовано');
  };
  FW.inspectors.brand = {
    log: false,
    idle: ({ data: b }) => b.status === 'ACTIVE' ? 'Бренд бере участь у роботі ферми.' : 'Теми й канали бренду не працюють, доки триває пауза.',
    actions: ({ data: b }) => [btn(b.status === 'ACTIVE' ? 'Призупинити бренд' : 'Відновити бренд', () => toggleBrand(b), b.status === 'ACTIVE' ? 'pause' : 'play'),
      btn('Додати канал', () => FW.accountForm(b.id), 'plus')],
    body({ data: b }) {
      const accounts = (D.accounts || []).filter(a => a.brand_id === b.id);
      const topics = (D.topics?.topics || []).filter(t => t.brand_id === b.id);
      return [FW.section('Правила відео', FW.policyEditor('brands', b)),
        FW.section('Канали · ' + accounts.length, accounts.length ? box('lines', accounts.map(a => FW.rowLine(FW.logo(a.platform, 18), a.handle, FW.label(a.publish_mode),
          btn('Відкрити', () => FW.openNode('acc:' + a.id), 'arrow', 'small')))) : small('Каналів ще немає.')),
        FW.section('Теми · ' + topics.length, topics.length ? box('lines', topics.map(t => FW.rowLine(FW.icon('bulb'), t.query, FW.count(t.shots_clean, 'чистий кадр', 'чисті кадри', 'чистих кадрів'),
          btn('Відкрити', () => FW.openNode('topic:' + t.id), 'arrow', 'small')))) : small('Тем ще немає.')),
        FW.detail('Про бренд', FW.values({ Країна: b.market_country, 'Часовий пояс': b.target_timezone, 'Стиль сценарію': b.persona_prompt, Заклик: b.cta_text,
          Посилання: b.offer_url && FW.link(b.offer_url, 'Переглянути') }), small('Ці дані задано під час створення бренду.'), ids({ Бренд: b.id, 'Коротка назва': b.slug }))];
    }
  };
  FW.inspectors.brands = {
    log: false,
    idle: () => 'Оберіть бренд, щоб змінити його правила.',
    actions: () => [primary('Новий бренд', () => FW.brandForm(), 'plus')],
    body: () => [(D.brands || []).length ? box('lines', D.brands.map(b => FW.rowLine(FW.avatar(b.name), b.name, [b.niche, FW.label(b.language)].join(' · '),
      row(b.status !== 'ACTIVE' && badge('PAUSED'), btn('Відкрити', () => FW.openNode('brand:' + b.id), 'arrow', 'small'))))) : small('Створіть перший бренд: задайте мову, нішу й формат відео.')]
  };
})();
