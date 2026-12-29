'use strict';
// Every "add" form. Each one can report the created row, so the canvas shows the new node at once.
(() => {
  const { el, box, btn, data: D } = FW;

  const PLATFORMS = ['youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x'];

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
    FW.brandField().node, FW.fields(FW.field('Платформа', platform), FW.field('Канал', FW.input('handle', '', { required: true, placeholder: '@mychannel' }))),
    ...pub.basic, FW.advanced(...pub.advanced, ...FW.limitFields()));
    FW.enhanceSelects?.(d.body);
  });

  FW.topicForm = (onDone = FW.placed('topic'), name = '', brand = '') => FW.withBrand(async () => {
    FW.form(FW.drawer('Нова тема'), 'Створити', async v => {
      const created = await FW.send('topics', { brand_id: v.brand_id, query: v.query, modifiers: v.modifiers.split('\n').map(s => s.trim()).filter(Boolean) }, 'Тему створено');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Тема', FW.input('query', name, { required: true, maxlength: 120, placeholder: 'Чому потонув «Титанік»' })), FW.field('Бренд', FW.brandSelect(brand)),
    FW.advanced(FW.field('Пошукові фрази', FW.area('modifiers', '', 4), 'По одній у рядку. Без них слова пошуку підбираються до жанру')));
  });

  const PROVIDERS = [['hackernews', 'Hacker News'], ['reddit_json', 'Reddit'], ['google_trends_rss', 'Google Trends'], ['steam_news', 'Новини Steam'], ['gamerpower', 'GamerPower'],
    ['custom_rss', 'Власний RSS або сайт']];
  const TARGETS = { steam_news: 'AppID, напр. 730', reddit_json: 'Сабредіт, напр. artificial', gamerpower: 'pc, steam…', hackernews: 'Ключове слово', custom_rss: 'https://site.com/rss' };
  FW.feedForm = (onDone = FW.placed('feed')) => FW.withBrand(async () => {
    const provider = FW.select('provider', PROVIDERS, 'hackernews', { required: true });
    const target = FW.input('target', '', { maxlength: 64 }), targetField = FW.field('Фільтр', target);
    const sync = () => {
      const own = provider.value === 'custom_rss';
      targetField.querySelector('label').textContent = own ? 'Адреса' : 'Фільтр';
      target.maxLength = own ? 500 : 64;
      FW.off(target, provider.value === 'google_trends_rss' ? 'Google Trends не має фільтра' : '');
      target.required = own || ['steam_news', 'reddit_json'].includes(provider.value);
      if (target.disabled) target.value = '';
      target.placeholder = TARGETS[provider.value] || '';
    };
    provider.addEventListener('change', sync);
    sync();
    FW.form(FW.drawer('Нова стрічка'), 'Додати', async v => {
      const created = await FW.send('feeds', { brand_id: v.brand_id, provider: v.provider, target: v.target || '', geo: v.geo.toUpperCase(),
        auto_draft: v.auto_draft === 'yes' }, 'Стрічку додано');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Джерело', provider), targetField, FW.field('Бренд', FW.brandSelect()),
    FW.advanced(FW.field('Країна', FW.input('geo', 'US', { maxlength: 2, required: true, pattern: '[A-Za-z]{2}' })),
    FW.check('auto_draft', 'Створювати теми автоматично', true)));
  });

  FW.donorForm = (onDone = FW.placed('donor')) => FW.withBrand(async () => {
    FW.form(FW.drawer('Донорський канал'), 'Додати', async v => {
      const created = await FW.send('channels', { brand_id: v.brand_id, url: v.url }, 'Канал додано');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Посилання', FW.input('url', '', { type: 'url', required: true, placeholder: 'https://www.youtube.com/@channel' })), FW.field('Бренд', FW.brandSelect()));
  });

  FW.offerQuickForm = () => FW.withBrand(async () => {
    const d = FW.drawer('Офер');
    FW.form(d, 'Додати офер', async v => {
      await FW.send('brands/' + encodeURIComponent(v.brand_id) + '/offers', {
        title: v.title, url: v.url, badge: v.badge, description: v.description, active: true
      }, 'Офер додано');
      if (v.build_bio === 'yes') {
        await FW.send('brands/' + encodeURIComponent(v.brand_id) + '/biopage/build', {}, 'Bio-сторінку зібрано');
      }
      return { afterClose: () => FW.openNode('brand:' + v.brand_id) };
    },
    FW.brandField().node,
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
      d.foot.append(btn('Закрити', d.close), FW.primary('Налаштування sing-box', () => { d.close(); FW.openSystemTab('storage', 'singbox'); }, 'chain'));
      return;
    }
    const targetSel = FW.select('target', targets, targets[0][0], { required: true });
    const keyInput = FW.input('proxy_env_key', '', { placeholder: 'PROXY_US_1', pattern: 'PROXY_[A-Z0-9_]{1,80}', autocomplete: 'off' });
    const hostInput = FW.input('wifi_proxy_host', '', { placeholder: '192.168.1.10' });
    const portInput = FW.number('wifi_proxy_port', '', 0, 65535, { required: false, placeholder: '10808' });
    const sync = () => {
      const [kind, id] = targetSel.value.split(':');
      const isDev = kind === 'dev';
      for (const input of [hostInput, portInput]) FW.off(input, isDev ? '' : 'Адресу вказують лише для телефона');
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
    FW.field('Проксі', keyInput, 'Назва проксі з «Налаштування → Підключення»'),
    FW.fields(FW.field('Wi-Fi Proxy Host', hostInput), FW.field('Wi-Fi Proxy Port', portInput)),
    canStart && FW.check('start_singbox', 'Запустити sing-box шлюз', true));
    d.foot.prepend(btn('Служби', () => { d.close(); FW.openSystemTab('storage', 'singbox'); }, 'settings', 'ghost'));
    FW.enhanceSelects?.(d.body);
  };

})();
