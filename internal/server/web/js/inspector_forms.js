'use strict';
// Every "add" form. Each one can report the created row, so the canvas shows the new node at once.
(() => {
  const { el, box, btn, data: D } = FW;

  const LANGS = ['en-US', 'en-GB', 'de-DE', 'fr-FR', 'es-ES', 'pl-PL', 'uk-UA', 'pt-BR'];
  const PLATFORMS = ['youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x'];
  const GEO_PRESETS = [
    { code: 'US', lang: 'en-US', country: 'US', zone: 'America/New_York' },
    { code: 'UK', lang: 'en-GB', country: 'UK', zone: 'Europe/London' },
    { code: 'DE', lang: 'de-DE', country: 'DE', zone: 'Europe/Berlin' },
    { code: 'FR', lang: 'fr-FR', country: 'FR', zone: 'Europe/Paris' }
  ];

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
    const presetButtons = GEO_PRESETS.map(p => el('button', {
      type: 'button',
      class: 'btn small geo-chip',
      title: `${p.country} · ${p.lang} · ${p.zone}`,
      onclick: () => {
        language.value = p.lang;
        country.value = p.country;
        zone.value = p.zone;
        market = true;
        syncPresets();
      }
    }, p.code));
    const syncPresets = () => {
      const c = country.value.trim().toUpperCase();
      presetButtons.forEach((b, i) => {
        const p = GEO_PRESETS[i];
        b.setAttribute('aria-pressed', String(language.value === p.lang && c === p.country && zone.value.trim() === p.zone));
      });
    };
    [country, zone].forEach(input => input.addEventListener('input', () => { market = false; syncPresets(); }));
    language.addEventListener('change', () => {
      if (market && MARKETS[language.value]) [country.value, zone.value] = MARKETS[language.value];
      syncPresets();
    });
    syncPresets();

    const policy = FW.policyFields({ target_duration_preset: 'short_40s', cta_rotation_mode: 'ratio_80_20', auto_approve_policy: 'manual' });
    const d = FW.drawer('Новий бренд');
    FW.form(d, 'Створити', async v => {
      const created = await FW.send('brands', { ...v, market_country: v.market_country.toUpperCase(), auto_approve: v.auto_approve_policy === 'qc_pass' }, 'Бренд створено');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Назва', name),
    box('geo-presets', el('small', {}, 'Для глядачів з:'), ...presetButtons),
    FW.fields(FW.field('Про що відео', FW.input('niche', '', { required: true, placeholder: 'Подорожі' })), FW.field('Мова', language)),
    ...(FW.expert() ? policy : []),
    FW.advanced(...(FW.expert() ? [] : policy), FW.field('Код', slug, 'Для папок і посилань: латиниця, цифри, _ і -'), FW.fields(FW.field('Країна', country), FW.field('Часовий пояс', zone)),
      FW.field('Стиль сценарію', FW.area('persona_prompt', '', 2, { placeholder: 'Лаконічний оглядач' })),
      FW.fields(FW.field('Текст заклику', FW.input('cta_text')), FW.field('Посилання', FW.input('offer_url', '', { type: 'url', placeholder: 'https://…' })))));
    FW.enhanceSelects?.(d.body);
  };

  FW.accountForm = (onDone = FW.placed('account')) => FW.withBrand(async () => {
    await FW.load('devices accounts');
    const platform = FW.select('platform', PLATFORMS.map(p => [p, FW.label(p)]), 'youtube', { required: true });
    const pub = FW.publisherFields({}, () => platform.value);
    platform.addEventListener('change', pub.sync);
    const d = FW.drawer('Новий канал');
    FW.form(d, 'Додати', async v => {
      const created = await FW.send('accounts', { brand_id: v.brand_id, platform: v.platform, handle: v.handle, ...FW.readLimits(v), ...pub.read() }, 'Канал додано');
      return { afterClose: () => onDone(created) };
    },
    FW.fields(FW.field('Бренд', FW.brandSelect()), FW.field('Платформа', platform)), FW.field('Канал', FW.input('handle', '', { required: true, placeholder: '@mychannel' })),
    ...pub.basic, FW.advanced(...pub.advanced, ...FW.limitFields()));
    FW.enhanceSelects?.(d.body);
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

  FW.offerQuickForm = () => FW.withBrand(async () => {
    const d = FW.drawer('Офер / BioPage');
    FW.form(d, 'Додати офер', async v => {
      await FW.send('brands/' + encodeURIComponent(v.brand_id) + '/offers', {
        title: v.title, url: v.url, badge: v.badge, description: v.description, active: true
      }, 'Офер додано');
      if (v.build_bio === 'yes') {
        await FW.send('brands/' + encodeURIComponent(v.brand_id) + '/biopage/build', {}, 'Bio-сторінку зібрано');
      }
      return { afterClose: () => FW.openNode('brand:' + v.brand_id) };
    },
    FW.field('Бренд', FW.brandSelect()),
    FW.field('Назва', FW.input('title', '', { required: true, maxlength: 80, placeholder: 'VPN зі знижкою' })),
    FW.field('Посилання', FW.input('url', '', { type: 'url', required: true, pattern: 'https://.+', placeholder: 'https://…' }), 'Лише HTTPS'),
    FW.fields(
      FW.field('Мітка', FW.input('badge', '', { maxlength: 24, placeholder: 'ТОП' })),
      FW.field('Опис', FW.input('description', '', { maxlength: 160 }))),
    FW.check('build_bio', 'Зібрати Bio-сторінку після збереження', true));
    FW.enhanceSelects?.(d.body);
  });

  FW.proxyQuickForm = async () => {
    await FW.load('devices accounts maintenance');
    const devices = D.devices?.devices || [];
    const accounts = (D.accounts || []).filter(a => a.publish_mode === 'camoufox' && a.account_status !== 'BANNED');
    const targets = [
      ...devices.map(dev => ['dev:' + dev.id, 'Телефон · ' + (dev.label || dev.model || dev.serial)]),
      ...accounts.map(acc => ['acc:' + acc.id, 'Канал · ' + acc.handle + ' (' + FW.label(acc.platform) + ')'])
    ];
    const d = FW.drawer('Маршрут проксі');
    if (!targets.length) {
      d.body.append(FW.callout('Спочатку додайте Android-телефон або браузерний канал для прив’язки проксі.', 'warn'));
      d.foot.append(btn('Закрити', d.close), FW.primary('Налаштування sing-box', () => { d.close(); FW.go('system/maintenance'); }, 'chain'));
      return;
    }
    const targetSel = FW.select('target', targets, targets[0][0], { required: true });
    const keyInput = FW.input('proxy_env_key', '', { placeholder: 'PROXY_US_1', pattern: 'PROXY_[A-Z0-9_]{1,80}', autocomplete: 'off' });
    const hostInput = FW.input('wifi_proxy_host', '', { placeholder: '192.168.1.10' });
    const portInput = FW.number('wifi_proxy_port', '', 0, 65535, { required: false, placeholder: '10808' });
    const sync = () => {
      const [kind, id] = targetSel.value.split(':');
      const isDev = kind === 'dev';
      hostInput.disabled = portInput.disabled = !isDev;
      if (isDev) {
        const dev = devices.find(x => x.id === id);
        keyInput.value = dev?.proxy_env_key || '';
        hostInput.value = dev?.wifi_proxy_host || '';
        portInput.value = dev?.wifi_proxy_port || '';
      } else {
        const acc = accounts.find(x => x.id === id);
        keyInput.value = acc?.proxy_env_key || '';
        hostInput.value = '';
        portInput.value = '';
      }
    };
    targetSel.addEventListener('change', sync);
    sync();
    const canStart = Boolean(D.maintenance?.singbox?.binary_installed && !D.maintenance?.singbox?.running);
    FW.form(d, 'Зберегти маршрут', async v => {
      const [kind, id] = v.target.split(':');
      if (kind === 'dev') {
        const dev = devices.find(x => x.id === id) || {};
        await FW.send('devices/' + encodeURIComponent(id), {
          label: dev.label || '', geo_tag: dev.geo_tag || '', status: dev.status || 'ONLINE',
          profile_override: dev.profile_override || '', proxy_env_key: v.proxy_env_key,
          wifi_proxy_host: v.wifi_proxy_host, wifi_proxy_port: Number(v.wifi_proxy_port || 0)
        }, 'Проксі телефону збережено', 'PUT');
        if (v.start_singbox === 'yes') await FW.send('maintenance/singbox', { action: 'start' }, 'Шлюз sing-box запущено');
      } else {
        const acc = accounts.find(x => x.id === id) || {};
        await FW.send('accounts/' + encodeURIComponent(id) + '/publisher', {
          publish_mode: acc.publish_mode || 'camoufox',
          default_visibility: acc.default_visibility || 'private',
          proxy_env_key: v.proxy_env_key
        }, 'Проксі каналу збережено');
      }
      return { afterClose: () => FW.openNode(v.target) };
    },
    FW.field('Пристрій або канал', targetSel),
    FW.field('Ключ проксі (.env)', keyInput, 'Назва змінної PROXY_… у .env'),
    FW.fields(FW.field('Wi-Fi Proxy Host', hostInput), FW.field('Wi-Fi Proxy Port', portInput)),
    canStart && FW.check('start_singbox', 'Запустити sing-box шлюз', true));
    d.foot.prepend(btn('Служби', () => { d.close(); FW.go('system/maintenance'); }, 'settings', 'ghost'));
    FW.enhanceSelects?.(d.body);
  };

  // New nodes appear on the canvas right after saving.
  FW.addItems = () => [
    ['bulb', 'Тема', () => FW.topicForm()], ['rss', 'Стрічка', () => FW.feedForm(), true], ['film', 'Донорський канал', () => FW.donorForm(), true], ['download', 'Відео за посиланням', () => FW.sourceForm()],
    ['layers', 'Бренд', () => FW.brandForm()], ['channels', 'Канал', () => FW.accountForm()], ['phone', 'Телефон', () => FW.scanForm(), true],
    ['globe', 'Офер / BioPage', () => FW.offerQuickForm(), true], ['chain', 'Проксі', () => FW.proxyQuickForm(), true]
  ];
})();
