'use strict';
// Every "add" form. Each one can report the created row, so the canvas shows the new node at once.
(() => {
  const { el, box, data: D } = FW;

  const LANGS = ['en-US', 'uk-UA', 'pl-PL', 'es-ES', 'de-DE', 'pt-BR'];
  const PLATFORMS = ['youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x'];

  function slugFrom(name) {
    const letters = 'абвгґдеєжзиіїйклмнопрстуфхцчшщьюя';
    const latin = 'a b v h g d e ye zh z y i yi y k l m n o p r s t u f kh ts ch sh shch  yu ya'.split(' ');
    const midWord = { є: 'ie', ї: 'i', й: 'i', ю: 'iu', я: 'ia' };
    const source = name.toLowerCase().replace(/['’ʼ]/g, '').replace(/зг/g, 'зgh');
    return source.replace(/[а-яіїєґ]/g, (c, i) => {
      if (midWord[c] && i && /[а-яіїєґ]/.test(source[i - 1])) return midWord[c];
      return latin[letters.indexOf(c)] ?? c;
    })
      .normalize('NFKD').replace(/\p{M}/gu, '').replace(/[^a-z0-9_-]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 64);
  }

  FW.brandForm = (brand = null, onDone = null) => {
    const d = FW.drawer('Новий бренд');
    const nameInput = FW.input('name', brand?.name || '', { required: true, placeholder: 'Напр. Field Notes' });
    const slugInput = FW.input('slug', brand?.slug || '', {
      required: true, pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'field_notes'
    });
    let slugTouched = Boolean(brand?.slug);
    slugInput.addEventListener('input', () => { slugTouched = true; });
    nameInput.addEventListener('input', () => {
      if (slugTouched) return;
      slugInput.value = slugFrom(nameInput.value);
    });

    const language = FW.select('language', LANGS, brand?.language || 'en-US');
    const country = FW.input('market_country', brand?.market_country || 'US', {
      required: true, maxlength: 2, pattern: '[A-Za-z]{2}'
    });
    const zone = FW.input('target_timezone', brand?.target_timezone || 'America/New_York', { required: true });
    const defaults = ['America/New_York', 'Europe/Kyiv', 'Europe/Warsaw', 'Europe/Madrid', 'Europe/Berlin', 'America/Sao_Paulo'];
    let marketChanged = false;
    [country, zone].forEach(field => field.addEventListener('input', () => { marketChanged = true; }));
    language.addEventListener('change', () => {
      if (marketChanged) return;
      country.value = language.value.split('-')[1];
      zone.value = defaults[LANGS.indexOf(language.value)];
    });
    const basic = FW.stack(el('h3', {}, 'Основне'), FW.field('Назва бренду', nameInput),
      FW.fields(FW.field('Ніша', FW.input('niche', brand?.niche || '', { required: true, placeholder: 'Наприклад, подорожі' })),
        FW.field('Мова відео', language, 'Ферма шукає матеріали й озвучує сценарії цією мовою.')));

    const policyDefaults = {
      target_duration_preset: brand?.target_duration_preset || 'short_40s',
      cta_rotation_mode: brand?.cta_rotation_mode || 'ratio_80_20',
      auto_approve_policy: brand?.auto_approve_policy || 'manual'
    };

    FW.form(d, 'Створити бренд', async v => {
      const created = await FW.send('brands', {
        slug: v.slug,
        name: v.name,
        niche: v.niche,
        language: v.language,
        market_country: (v.market_country || 'US').toUpperCase(),
        target_timezone: v.target_timezone || 'UTC',
        persona_prompt: v.persona_prompt,
        cta_text: v.cta_text,
        offer_url: v.offer_url,
        target_duration_preset: v.target_duration_preset,
        cta_rotation_mode: v.cta_rotation_mode,
        auto_approve_policy: v.auto_approve_policy,
        auto_approve: v.auto_approve_policy === 'qc_pass'
      }, b => 'Бренд «' + b.name + '» створено');
      if (typeof onDone === 'function') return { afterClose: () => onDone(created) };
    },
    basic,
    ...FW.policyFields(policyDefaults),
    FW.advanced(
      FW.field('Коротка назва', slugInput,
        'Для папок і посилань. До 64 латинських літер, цифр, дефісів або підкреслень.'),
      FW.fields(FW.field('Код країни', country, 'Дві літери, наприклад UA для України.'),
        FW.field('Часовий пояс', zone, 'За місцевим часом бренду ферма планує вихід відео. Наприклад, Europe/Kyiv.')),
      FW.field('Персона / стиль сценаріїв', FW.area('persona_prompt', brand?.persona_prompt || '', 2, {
        placeholder: 'Лаконічний та практичний оглядач'
      }), 'Тон голосу та подача для ШІ-сценариста.'),
      FW.fields(
        FW.field('Текст заклику (CTA)', FW.input('cta_text', brand?.cta_text || '', { placeholder: 'Посилання у профілі' })),
        FW.field('Партнерське посилання', FW.input('offer_url', brand?.offer_url || '', { type: 'url', placeholder: 'https://…' }))
      )
    ));
  };

  FW.accountForm = (brandId = null, onDone = FW.placed('account')) => FW.withBrand(async () => {
    await FW.load('devices');
    const d = FW.drawer('Новий канал');
    const platSel = FW.select('platform', PLATFORMS.map(p => [p, FW.label(p)]), 'youtube', { required: true });
    const pub = FW.publisherFields({}, () => platSel.value);
    platSel.addEventListener('change', pub.sync);
    FW.form(d, 'Підключити канал', async v => {
      const created = await FW.send('accounts', { brand_id: v.brand_id, platform: v.platform, handle: v.handle,
        ...FW.readLimits(v), ...pub.read() }, a => 'Канал ' + a.handle + ' підключено');
      if (typeof onDone === 'function') return { afterClose: () => onDone(created) };
    },
    FW.fields(FW.field('Бренд', FW.brandSelect(brandId)), FW.field('Платформа', platSel)),
    FW.field('Ім’я каналу на платформі', FW.input('handle', '', { required: true, placeholder: '@mychannel' })),
    ...pub.basic,
    FW.advanced(...pub.advanced, ...FW.limitFields()));
  });

  FW.topicForm = (onDone = FW.placed('topic')) => FW.withBrand(async () => {
    if (!D.topics?.default_modifiers) await FW.load('topics');
    const d = FW.drawer('Нова тема');
    const mods = (D.topics?.default_modifiers || []).join('\n');
    const brands = D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]);
    FW.form(d, 'Створити тему', async v => {
      const created = await FW.send('topics', { brand_id: v.brand_id, query: v.query,
        modifiers: v.modifiers.split('\n').map(s => s.trim()).filter(Boolean) }, t => 'Тему «' + t.query + '» створено');
      if (typeof onDone === 'function') return { afterClose: () => onDone(created) };
    },
    FW.field('Бренд', FW.select('brand_id', brands, FW.brand, { required: true }), 'Мова озвучки та пошуку кадрів береться з налаштувань бренду.'),
    FW.field('Назва теми', FW.input('query', '', { required: true, maxlength: 120, placeholder: 'Напр. GTA 6 або ШІ-агенти' }),
      'Короткий пошуковий запит для збору футажу та ідей відео.'),
    FW.advanced(FW.field('Модифікатори пошуку', FW.area('modifiers', mods, 4),
      'По одному в рядку. Додаються до запиту, щоб знаходити чисті кадри без логотипів і тексту.')));
  });

  const PROVIDERS = [
    ['gamerpower', 'GamerPower (роздачі ігор)'],
    ['steam_news', 'Steam News (новини гри за AppID)'],
    ['hackernews', 'Hacker News (AI та технології)'],
    ['reddit_json', 'Reddit (сабредіт)'],
    ['google_trends_rss', 'Google Trends RSS (тренди країни)']
  ];

  FW.feedForm = (onDone = FW.placed('feed')) => FW.withBrand(async () => {
    const d = FW.drawer('Нова авто-стрічка новин');
    const brandSel = FW.select('brand_id', D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]), FW.brand, { required: true });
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
      if (typeof onDone === 'function') return { afterClose: () => onDone(created) };
    },
    FW.field('Бренд', brandSel, 'Ідеї зі стрічки створюватимуть теми саме для цього бренду.'),
    FW.field('Джерело новин', provSel),
    FW.field('Ціль або фільтр', targetInput, 'Для Steam — AppID, для Reddit — назва сабредіту, для Google Trends залишайте порожнім.'),
    FW.field('Регіон (GEO)', geoInput, 'Дволітерний код країни: US, UA, PL, DE тощо.'),
    FW.advanced(FW.field('Інтервал опитування (хв)', intervalInput, 'Як часто перевіряти нові події (від 15 хвилин до 7 днів).')));
  });

  FW.donorForm = (onDone = FW.placed('donor')) => FW.withBrand(async () => {
    const d = FW.drawer('Новий канал-донор');
    const brandSel = FW.select('brand_id', D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]), FW.brand, { required: true });
    FW.form(d, 'Додати канал', async v => {
      const created = await FW.send('channels', {
        brand_id: v.brand_id,
        url: v.url,
        poll_interval_min: Number(v.poll_interval_min) || 180
      }, 'Канал-донор додано');
      if (typeof onDone === 'function') return { afterClose: () => onDone(created) };
    },
    FW.field('Бренд', brandSel),
    FW.field('HTTPS-адреса каналу', FW.input('url', '', {
      type: 'url', required: true, placeholder: 'https://www.youtube.com/@channel'
    }), 'Посилання на канал YouTube (@handle або /channel/...) чи TikTok (@handle).'),
    FW.advanced(FW.field('Інтервал перевірки (хв)', FW.number('poll_interval_min', 180, 5, 10080),
      'Від 5 хвилин до 7 днів.')));
  });


  // The "+ Додати" menu of the toolbar. New nodes appear on the canvas right after saving.
  FW.addItems = () => [
    ['bulb', 'Нова тема', 'Про що знімати відео', () => FW.topicForm()],
    ['layers', 'Новий бренд', 'Мова, ніша, стиль і правила', () => FW.brandForm()],
    ['channels', 'Новий канал', 'YouTube, TikTok, Instagram та інші', () => FW.accountForm(FW.brand || null)],
    ['film', 'Донорський канал', 'Стежити за новими інтерв’ю', () => FW.donorForm()],
    ['rss', 'Стрічка новин', 'Ідеї для тем із новин і трендів', () => FW.feedForm()],
    ['download', 'Відео за посиланням', 'Нарізати одне інтерв’ю або подкаст', () => FW.sourceForm()],
    ['phone', 'Сканувати телефон', 'Підключити Android кабелем USB', () => FW.scanForm()]
  ];
})();
