'use strict';
(() => {
  const { el, box, row, btn, small, badge, pill, data: D } = FW;

  const PROVIDERS = [
    ['gamerpower', 'GamerPower (роздачі ігор)'],
    ['steam_news', 'Steam News (новини гри за AppID)'],
    ['hackernews', 'Hacker News (AI та технології)'],
    ['reddit_json', 'Reddit (сабредіт)'],
    ['google_trends_rss', 'Google Trends RSS (тренди країни)']
  ];

  FW.feedForm = onDone => FW.withBrand(async () => {
    const d = FW.drawer('Нова авто-стрічка новин');
    const brandSel = FW.select('brand_id', D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]), null, { required: true });
    const provSel = FW.select('provider', PROVIDERS, 'hackernews', { required: true });
    const targetInput = FW.input('target', '', { maxlength: 64, placeholder: 'Напр. artificial або 730' });
    const geoInput = FW.input('geo', 'US', { maxlength: 2, required: true, pattern: '[A-Za-z]{2}', placeholder: 'US' });
    const intervalInput = FW.number('poll_interval_min', 180, 15, 10080);

    const syncProvider = () => {
      const p = provSel.value;
      const isTrends = p === 'google_trends_rss';
      targetInput.disabled = isTrends;
      targetInput.required = p === 'steam_news' || p === 'reddit_json';
      if (isTrends) targetInput.value = '';
      targetInput.placeholder = {
        steam_news: 'Числовий Steam AppID, напр. 730',
        reddit_json: 'Назва сабредіту, напр. artificial',
        google_trends_rss: 'Для Google Trends ціль не потрібна',
        gamerpower: 'Необов’язково: pc, steam, epic-games',
        hackernews: 'Необов’язково: ключове слово фільтру'
      }[p] || '';
    };
    provSel.addEventListener('change', syncProvider);
    syncProvider();

    FW.form(d, 'Додати стрічку', async v => {
      const created = await FW.send('feeds', {
        brand_id: v.brand_id,
        provider: v.provider,
        target: targetInput.disabled ? '' : (v.target || ''),
        geo: (v.geo || 'US').toUpperCase(),
        poll_interval_min: Number(v.poll_interval_min) || 180
      }, 'Стрічку новин додано');
      if (onDone) setTimeout(() => onDone(created), 0);
    },
    FW.field('Бренд', brandSel, 'Ідеї зі стрічки створюватимуть теми саме для цього бренду.'),
    FW.field('Джерело новин', provSel),
    FW.field('Ціль або фільтр', targetInput, 'Для Steam — AppID, для Reddit — назва сабредіту, для Google Trends залишайте порожнім.'),
    FW.field('Регіон (GEO)', geoInput, 'Дволітерний код країни: US, UA, PL, DE тощо.'),
    FW.advanced(FW.field('Інтервал опитування (хв)', intervalInput, 'Як часто перевіряти нові події (від 15 хвилин до 7 днів).')));
  });

  FW.channelForm = onDone => FW.withBrand(async () => {
    const d = FW.drawer('Новий канал-донор');
    const brandSel = FW.select('brand_id', D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]), null, { required: true });
    FW.form(d, 'Додати канал', async v => {
      const created = await FW.send('channels', {
        brand_id: v.brand_id,
        url: v.url,
        poll_interval_min: Number(v.poll_interval_min) || 180
      }, 'Канал-донор додано');
      if (onDone) setTimeout(() => onDone(created), 0);
    },
    FW.field('Бренд', brandSel),
    FW.field('HTTPS-адреса каналу', FW.input('url', '', {
      type: 'url', required: true, placeholder: 'https://www.youtube.com/@channel'
    }), 'Посилання на канал YouTube (@handle або /channel/...) чи TikTok (@handle).'),
    FW.advanced(FW.field('Інтервал перевірки (хв)', FW.number('poll_interval_min', 180, 5, 10080),
      'Від 5 хвилин до 7 днів.')));
  });

  function feedRow(f) {
    const active = f.status === 'ACTIVE';
    const title = FW.label(f.provider) + (f.target ? ' · ' + f.target : '') + ' (' + (f.geo || 'US') + ')';
    const meta = [
      FW.brandName(f.brand_id),
      'Кожні ' + (f.poll_interval_min || 180) + ' хв',
      f.last_polled_at ? 'Опитано ' + FW.date(f.last_polled_at) : 'Ще не опитувалась'
    ].join(' · ');

    const toggle = () => FW.act('feeds/' + f.id, { status: active ? 'PAUSED' : 'ACTIVE' },
      active ? 'Стрічку поставлено на паузу' : 'Стрічку відновлено', 'PUT');
    const remove = async () => {
      if (!await FW.confirm('Видалити стрічку?', 'Стрічку «' + title + '» буде видалено зі списку моніторингу.', 'Видалити', true)) return;
      await FW.act('feeds/' + f.id, undefined, 'Стрічку видалено', 'DELETE');
    };

    return box('stack tight',
      box('split',
        box('grow',
          row(el('strong', {}, title), badge(f.status), !f.brand_active && pill('Бренд на паузі', 'warn')),
          small(meta)),
        row(
          btn(active ? 'Пауза' : 'Відновити', toggle, active ? 'pause' : 'play', 'small'),
          btn('Видалити', remove, 'trash', 'small ghost'))),
      f.last_error && FW.callout(FW.errorText(f.last_error), 'bad', 'alert'),
      FW.ids({ Стрічка: f.id, Бренд: f.brand_id }));
  }

  function feedItemRow(it) {
    const titleNode = it.url
      ? (FW.link(it.url, it.title) || el('strong', {}, it.title))
      : el('strong', {}, it.title);
    const meta = [
      FW.label(it.provider),
      FW.brandName(it.brand_id),
      FW.date(it.published_at || it.created_at)
    ].join(' · ');
    const promote = () => FW.act('feeds/items/' + it.id + '/promote', {}, t => 'Створено тему «' + t.query + '»');
    const dismiss = () => FW.act('feeds/items/' + it.id + '/dismiss', {}, 'Подію приховано');

    return box('stack tight',
      box('split',
        box('grow',
          row(titleNode, badge(it.status)),
          small(meta),
          it.summary && el('small', { class: 'clamp' }, it.summary)),
        it.status === 'PROMOTED'
          ? btn('До тем', () => FW.go('topics'), 'bulb', 'small')
          : row(
            btn('У чернетку теми', promote, 'bulb', 'small primary'),
            btn('Сховати', dismiss, 'close', 'small ghost'))),
      FW.ids({ Подія: it.id, Тема: it.topic_id }));
  }

  FW.renderFeeds = async subnav => {
    await FW.load('feeds brands');
    const feeds = D.feeds?.feeds || [];
    const items = (D.feeds?.items || []).slice(0, 25);

    const feedsSection = feeds.length
      ? box('card stack', FW.h('Підключені стрічки', small(feeds.length + ' шт.')), box('list', feeds.map(feedRow)))
      : FW.empty('rss', 'Авто-стрічок ще немає', 'Підключіть безкоштовні джерела новин і трендів, щоб знаходити інфоприводи для нових тем.',
        FW.primary('Додати першу стрічку', () => FW.feedForm()));

    const itemsSection = items.length
      ? box('card stack', FW.h('Свіжі інфоприводи', small('Останні ' + items.length)), box('list', items.map(feedItemRow)))
      : box('card', FW.empty('compass', 'Свіжих подій поки немає', 'Натисніть «Опитати фіди», щоб завантажити актуальні новини.'));

    const poll = async () => {
      const rep = await FW.act('feeds/poll', { auto_draft: false });
      FW.toast('Опитано стрічок: ' + (rep.polled ?? 0) + ', нових подій: ' + (rep.added ?? 0));
    };

    return {
      tools: [btn('Опитати фіди', poll, 'refresh'), FW.primary('Додати стрічку', () => FW.feedForm())],
      body: FW.stack(subnav, feedsSection, itemsSection)
    };
  };

  function channelRow(c) {
    const cleanUrl = String(c.channel_url || '').replace(/^https:\/\/(www\.)?/, '');
    const titleNode = FW.link(c.channel_url, cleanUrl) || el('strong', {}, cleanUrl);
    const meta = [
      FW.brandName(c.brand_id),
      'Кожні ' + (c.poll_interval_min || 180) + ' хв',
      c.last_polled_at ? 'Перевірено ' + FW.date(c.last_polled_at) : 'Ще не перевірявся',
      c.retry_at && 'Повтор ' + FW.date(c.retry_at)
    ].filter(Boolean).join(' · ');

    const toggle = () => FW.act('channels/' + c.id, { status: c.paused ? 'ACTIVE' : 'PAUSED' },
      c.paused ? 'Моніторинг каналу відновлено' : 'Канал поставлено на паузу', 'PUT');
    const remove = async () => {
      if (!await FW.confirm('Видалити канал-донор?', 'Канал ' + cleanUrl + ' буде видалено з моніторингу.', 'Видалити', true)) return;
      await FW.act('channels/' + c.id, undefined, 'Канал видалено', 'DELETE');
    };

    return box('stack tight',
      box('split',
        row(FW.logo(c.platform, 20), box('grow',
          row(titleNode, badge(c.status), !c.brand_active && pill('Бренд на паузі', 'warn'),
            c.poll_failures > 0 && pill('Збоїв: ' + c.poll_failures, 'bad')),
          small(meta))),
        row(
          btn(c.paused ? 'Відновити' : 'Пауза', toggle, c.paused ? 'play' : 'pause', 'small'),
          btn('Видалити', remove, 'trash', 'small ghost'))),
      FW.ids({ Канал: c.id, Бренд: c.brand_id }));
  }

  FW.renderChannels = async subnav => {
    await FW.load('channels brands');
    const channels = D.channels || [];
    const body = channels.length
      ? box('card stack', FW.h('Моніторинг каналів-донорів', small(channels.length + ' шт.')), box('list', channels.map(channelRow)))
      : FW.empty('channels', 'Каналів-донорів ще немає', 'Додайте канал YouTube або TikTok — ферма стежитиме за новими відео для нарізки.',
        FW.primary('Додати перший канал', () => FW.channelForm()));
    return {
      tools: [
        btn('Перевірити канали', () => FW.act('channels/poll', {}, 'Перевірку каналів запущено'), 'refresh'),
        FW.primary('Додати канал', () => FW.channelForm())
      ],
      body: FW.stack(subnav, body)
    };
  };
})();
