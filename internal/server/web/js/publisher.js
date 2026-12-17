'use strict';
(() => {
  const { el, box, row, data: D } = FW;

  const MODES = ['manual_outbox', 'camoufox', 'adb_android'];
  const VISIBILITIES = ['private', 'unlisted', 'draft', 'public'];
  const DEFAULT_PACKAGES = {
    tiktok: 'com.zhiliaoapp.musically',
    youtube: 'com.google.android.youtube',
    instagram: 'com.instagram.android'
  };

  FW.needsLogin = a => Boolean(
    a && ['camoufox', 'adb_android'].includes(a.publish_mode) &&
    a.session_status && !['ACTIVE', 'VALID', 'PAUSED'].includes(a.session_status)
  );

  FW.shielded = a => Boolean(a && a.health_status && a.health_status !== 'HEALTHY');

  FW.login = async account => {
    if (!account) return;
    if (account.publish_mode !== 'camoufox') return FW.publisherForm(account);
    await FW.act('accounts/' + account.id + '/login', {}, 'Увійдіть вручну у вікні браузера на ПК');
  };

  FW.publisherFields = (values = {}, getPlatform = () => 'youtube') => {
    const devices = D.devices?.devices || [];
    const modeSel = FW.select('publish_mode', MODES.map(m => [m, FW.label(m)]), values.publish_mode || 'manual_outbox');
    const visSel = FW.select('default_visibility', VISIBILITIES.map(v => [v, FW.label(v)]), values.default_visibility || 'private');
    const keyInput = FW.input('proxy_env_key', values.proxy_env_key || '', {
      placeholder: 'PROXY_YT_1', pattern: 'PROXY_[A-Z0-9_]{1,80}', autocomplete: 'off'
    });
    const devChoices = [
      ['', devices.length ? '— оберіть пристрій —' : 'Немає пристроїв (натисніть «Додати → Сканувати телефон»)'],
      ...devices.map(d => [d.id, (d.label || d.serial) + ' · ' + FW.label(d.status)])
    ];
    const devSel = FW.select('device_id', devChoices, values.device_id || '');
    const pkgInput = FW.input('app_package', values.app_package || '', { placeholder: 'com.zhiliaoapp.musically' });

    const sync = () => {
      const platform = getPlatform();
      for (const opt of modeSel.options) {
        if (opt.value === 'camoufox') opt.disabled = !['youtube', 'tiktok'].includes(platform);
        else if (opt.value === 'adb_android') opt.disabled = !['youtube', 'tiktok', 'instagram'].includes(platform);
      }
      if (modeSel.selectedOptions[0]?.disabled) modeSel.value = 'manual_outbox';

      const mode = modeSel.value;
      keyInput.disabled = mode !== 'camoufox';
      if (mode !== 'camoufox') keyInput.value = '';

      const isAdb = mode === 'adb_android';
      devSel.disabled = pkgInput.disabled = !isAdb;
      devSel.required = isAdb;
      if (!isAdb) {
        devSel.value = '';
        pkgInput.value = '';
      } else if (!pkgInput.value || Object.values(DEFAULT_PACKAGES).includes(pkgInput.value)) {
        pkgInput.value = DEFAULT_PACKAGES[platform] || '';
      }

      visSel.disabled = mode === 'manual_outbox';
      for (const opt of visSel.options) {
        opt.disabled = (opt.value === 'unlisted' && platform !== 'youtube') ||
          (opt.value === 'draft' && !['tiktok', 'instagram'].includes(platform));
      }
      if (mode === 'manual_outbox' || visSel.selectedOptions[0]?.disabled) visSel.value = 'private';
    };

    modeSel.addEventListener('change', sync);
    sync();

    return {
      basic: [
        FW.field('Спосіб публікації', modeSel,
          'Ручний експорт готує файли на диску. Браузер підтримує YouTube і TikTok, а смартфон також Instagram.'),
        FW.field('Видимість за замовчуванням', visSel,
          'Для ручного експорту завжди використовується «Приватне». «За посиланням» доступне для YouTube, «Чернетка» — для TikTok та Instagram.'),
        FW.field('Android-пристрій', devSel,
          'Виберіть телефон зі схеми ферми. Для публікації зі смартфона це поле обов’язкове.')
      ],
      advanced: [
        FW.field('Ключ проксі в .env', keyInput,
          'Лише назва змінної з файлу .env (напр. PROXY_YT_1), без самого URL і пароля. Доступно лише для Camoufox.'),
        FW.field('Android-пакет застосунку', pkgInput,
          'Ідентифікатор застосунку, наприклад com.google.android.youtube або com.zhiliaoapp.musically.')
      ],
      sync,
      read: () => ({
        publish_mode: modeSel.value,
        proxy_env_key: keyInput.disabled ? '' : keyInput.value.trim(),
        default_visibility: visSel.disabled ? 'private' : visSel.value,
        device_id: devSel.disabled ? '' : devSel.value,
        app_package: pkgInput.disabled ? '' : pkgInput.value.trim()
      })
    };
  };

  const CTA_MODES = ['bio_link', 'search_phrase', 'dm_keyword', 'pinned_comment', 'link_sticker', 'none'];
  // Shared by the create form and the settings of an existing channel.
  FW.limitFields = (a = {}) => [
    FW.fields(
      FW.field('Публікацій на день', FW.number('max_posts_per_day', a.max_posts_per_day || 2, 1, 20), 'Від 1 до 20 на добу. Ліміт діє для одного каналу.'),
      FW.field('Де розмістити заклик', FW.select('cta_mode', CTA_MODES, a.cta_mode || 'bio_link'), 'Куди спрямувати глядача після перегляду ролика.')),
    FW.fields(
      FW.field('Публікувати з', FW.input('posting_window_start', a.posting_window_start || '09:00', { type: 'time', required: true })),
      FW.field('Публікувати до', FW.input('posting_window_end', a.posting_window_end || '21:00', { type: 'time', required: true })))
  ];
  FW.readLimits = v => ({ max_posts_per_day: Number(v.max_posts_per_day) || 2, posting_window_start: v.posting_window_start || '09:00',
    posting_window_end: v.posting_window_end || '21:00', cta_mode: v.cta_mode || 'bio_link' });

  // Pause, resume and ban. The inspector shows them next to the channel queue.
  FW.accountActions = a => {
    const change = async (action, text) => {
      if (action === 'ban' && !await FW.confirm('Позначити канал як заблокований?',
        'Ферма спробує перенести заплановані публікації на інший активний канал бренду. Скасувати блокування тут не можна.',
        'Заблокувати', true)) return;
      await FW.act('accounts/' + a.id + '/action', { action }, text);
    };
    const status = a.account_status;
    return row(
      ['ACTIVE', 'WARMING_UP'].includes(status) && FW.btn('Призупинити', () => change('pause', 'Канал на паузі'), 'pause', 'small'),
      ['NEW', 'COOLDOWN', 'NEEDS_HUMAN'].includes(status) && FW.btn('Відновити канал', () => change('resume', 'Канал активовано'), 'play', 'small primary'),
      status !== 'BANNED' && FW.btn('Заблокувати', () => change('ban', 'Канал позначено як заблокований'), 'alert', 'small danger ghost'));
  };

  FW.publisherForm = async (account, onDone = null) => {
    await FW.load('devices');
    const d = FW.drawer('Налаштування каналу · ' + account.handle);
    const pub = FW.publisherFields(account, () => account.platform);
    const before = JSON.stringify(pub.read());
    const limits = JSON.stringify(FW.readLimits(account));
    FW.form(d, 'Зберегти налаштування', async values => {
      const settings = pub.read(), next = FW.readLimits(values);
      // Publisher settings need an idle factory. Limits can be changed at any time.
      if (JSON.stringify(next) !== limits) await FW.send('accounts/' + account.id + '/limits', next, null, 'PUT');
      if (JSON.stringify(settings) !== before) await FW.send('accounts/' + account.id + '/publisher', settings);
      FW.toast('Налаштування публікації збережено');
      if (typeof onDone === 'function') return { afterClose: () => onDone(account) };
    },
    box('split', row(FW.logo(account.platform, 22), el('strong', {}, account.handle), FW.small(FW.label(account.platform))),
      ['camoufox', 'adb_android'].includes(account.publish_mode) && FW.badge(account.session_status)),
    ...pub.basic, el('h3', {}, 'Ліміти та розклад'), ...FW.limitFields(account),
    FW.small('Нові межі діють для наступних слотів. Уже заплановані публікації зберігають свій час.'),
    FW.advanced(...pub.advanced, FW.ids({ Канал: account.id, Бренд: account.brand_id, Пристрій: account.device_id })));
  };
})();
