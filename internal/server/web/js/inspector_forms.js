'use strict';
// Every "add" form. Each one can report the created row, so the canvas shows the new node at once.
(() => {
  const { data: D } = FW;

  const LANGS = ['en-US', 'en-GB', 'de-DE', 'fr-FR', 'es-ES', 'pl-PL', 'uk-UA', 'pt-BR'];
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

  const MARKETS = { 'en-US': ['US', 'America/New_York'], 'en-GB': ['UK', 'Europe/London'], 'fr-FR': ['FR', 'Europe/Paris'], 'uk-UA': ['UA', 'Europe/Kyiv'], 'pl-PL': ['PL', 'Europe/Warsaw'],
    'es-ES': ['ES', 'Europe/Madrid'], 'de-DE': ['DE', 'Europe/Berlin'], 'pt-BR': ['BR', 'America/Sao_Paulo'] };

  FW.brandForm = (onDone = b => FW.openNode('brand:' + b.id)) => {
    const name = FW.input('name', '', { required: true, placeholder: 'Field Notes' });
    const slug = FW.input('slug', '', { required: true, pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'field_notes' });
    let typed = false;
    slug.addEventListener('input', () => { typed = true; });
    name.addEventListener('input', () => { if (!typed) slug.value = slugFrom(name.value); });
    const language = FW.select('language', LANGS, 'en-US');
    const country = FW.input('market_country', 'US', { required: true, maxlength: 2, pattern: '[A-Za-z]{2}' });
    const zone = FW.input('target_timezone', 'America/New_York', { required: true });
    let market = true;
    [country, zone].forEach(input => input.addEventListener('input', () => { market = false; }));
    language.addEventListener('change', () => { if (market) [country.value, zone.value] = MARKETS[language.value]; });

    FW.form(FW.drawer('Новий бренд'), 'Створити', async v => {
      const created = await FW.send('brands', { ...v, market_country: v.market_country.toUpperCase(), auto_approve: v.auto_approve_policy === 'qc_pass' }, 'Бренд створено');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Назва', name), FW.fields(FW.field('Ніша', FW.input('niche', '', { required: true, placeholder: 'Подорожі' })), FW.field('Мова', language)),
    ...FW.policyFields({ target_duration_preset: 'short_40s', cta_rotation_mode: 'ratio_80_20', auto_approve_policy: 'manual' }),
    FW.advanced(FW.field('Код', slug, 'Для папок і посилань: латиниця, цифри, _ і -'), FW.fields(FW.field('Країна', country), FW.field('Часовий пояс', zone)),
      FW.field('Стиль сценарію', FW.area('persona_prompt', '', 2, { placeholder: 'Лаконічний оглядач' })),
      FW.fields(FW.field('Текст заклику', FW.input('cta_text')), FW.field('Посилання', FW.input('offer_url', '', { type: 'url', placeholder: 'https://…' })))));
  };

  FW.accountForm = (onDone = FW.placed('account')) => FW.withBrand(async () => {
    await FW.load('devices');
    const platform = FW.select('platform', PLATFORMS.map(p => [p, FW.label(p)]), 'youtube', { required: true });
    const pub = FW.publisherFields({}, () => platform.value);
    platform.addEventListener('change', pub.sync);
    FW.form(FW.drawer('Новий канал'), 'Додати', async v => {
      const created = await FW.send('accounts', { brand_id: v.brand_id, platform: v.platform, handle: v.handle, ...FW.readLimits(v), ...pub.read() }, 'Канал додано');
      return { afterClose: () => onDone(created) };
    },
    FW.fields(FW.field('Бренд', FW.brandSelect()), FW.field('Платформа', platform)), FW.field('Канал', FW.input('handle', '', { required: true, placeholder: '@mychannel' })),
    ...pub.basic, FW.advanced(...pub.advanced, ...FW.limitFields()));
  });

  FW.topicForm = (onDone = FW.placed('topic')) => FW.withBrand(async () => {
    if (!D.topics?.default_modifiers) await FW.load('topics');
    FW.form(FW.drawer('Нова тема'), 'Створити', async v => {
      const created = await FW.send('topics', { brand_id: v.brand_id, query: v.query, modifiers: v.modifiers.split('\n').map(s => s.trim()).filter(Boolean) }, 'Тему створено');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Тема', FW.input('query', '', { required: true, maxlength: 120, placeholder: 'GTA 6' })), FW.field('Бренд', FW.brandSelect()),
    FW.advanced(FW.field('Пошукові фрази', FW.area('modifiers', (D.topics?.default_modifiers || []).join('\n'), 4), 'По одній у рядку')));
  });

  const PROVIDERS = [['hackernews', 'Hacker News'], ['reddit_json', 'Reddit'], ['google_trends_rss', 'Google Trends'], ['steam_news', 'Новини Steam'], ['gamerpower', 'GamerPower']];
  const TARGETS = { steam_news: 'AppID, напр. 730', reddit_json: 'Сабредіт, напр. artificial', gamerpower: 'pc, steam…', hackernews: 'Ключове слово' };
  FW.feedForm = (onDone = FW.placed('feed')) => FW.withBrand(async () => {
    const provider = FW.select('provider', PROVIDERS, 'hackernews', { required: true });
    const target = FW.input('target', '', { maxlength: 64 });
    const sync = () => {
      target.disabled = provider.value === 'google_trends_rss';
      target.required = ['steam_news', 'reddit_json'].includes(provider.value);
      if (target.disabled) target.value = '';
      target.placeholder = TARGETS[provider.value] || '';
    };
    provider.addEventListener('change', sync);
    sync();
    FW.form(FW.drawer('Нова стрічка'), 'Додати', async v => {
      const created = await FW.send('feeds', { brand_id: v.brand_id, provider: v.provider, target: v.target || '', geo: v.geo.toUpperCase(),
        poll_interval_min: Number(v.poll_interval_min), auto_draft: v.auto_draft === 'yes' }, 'Стрічку додано');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Джерело', provider), FW.field('Фільтр', target), FW.field('Бренд', FW.brandSelect()),
    FW.advanced(FW.fields(FW.field('Країна', FW.input('geo', 'US', { maxlength: 2, required: true, pattern: '[A-Za-z]{2}' })),
      FW.field('Інтервал, хв', FW.number('poll_interval_min', 180, 15, 10080))),
    FW.check('auto_draft', 'Створювати теми автоматично', true)));
  });

  FW.donorForm = (onDone = FW.placed('donor')) => FW.withBrand(async () => {
    FW.form(FW.drawer('Донорський канал'), 'Додати', async v => {
      const created = await FW.send('channels', { brand_id: v.brand_id, url: v.url, poll_interval_min: Number(v.poll_interval_min) }, 'Канал додано');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Посилання', FW.input('url', '', { type: 'url', required: true, placeholder: 'https://www.youtube.com/@channel' })), FW.field('Бренд', FW.brandSelect()),
    FW.advanced(FW.field('Інтервал, хв', FW.number('poll_interval_min', 180, 5, 10080))));
  });

  // New nodes appear on the canvas right after saving.
  FW.addItems = () => [
    ['bulb', 'Тема', () => FW.topicForm()], ['rss', 'Стрічка', () => FW.feedForm()], ['film', 'Донорський канал', () => FW.donorForm()], ['download', 'Відео за посиланням', () => FW.sourceForm()],
    ['layers', 'Бренд', () => FW.brandForm()], ['channels', 'Канал', () => FW.accountForm()], ['phone', 'Телефон', () => FW.scanForm()]
  ];
})();
