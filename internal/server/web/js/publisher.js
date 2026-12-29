'use strict';
(() => {
  const { el, row, data: D } = FW;

  const MODES = ['manual_outbox', 'camoufox', 'adb_android', 'official_api'];
  const VISIBILITIES = ['private', 'unlisted', 'draft', 'public'];
  const DEFAULT_PACKAGES = {
    tiktok: 'com.zhiliaoapp.musically',
    youtube: 'com.google.android.youtube',
    instagram: 'com.instagram.android'
  };

  // Ways the installed program does not have: no list offers them, the server refuses them as well.
  FW.absent = way => (D.info?.absent || []).includes(way);

  FW.needsLogin = a => Boolean(
    a && ['camoufox', 'adb_android'].includes(a.publish_mode) &&
    a.session_status && !['ACTIVE', 'VALID', 'PAUSED'].includes(a.session_status)
  );

  FW.shielded = a => Boolean(a && a.health_status && a.health_status !== 'HEALTHY');

  FW.login = async account => {
    if (!account) return;
    if (account.publish_mode !== 'camoufox') return FW.publisherForm(account);
    await FW.act('accounts/' + account.id + '/login', {}, 'Увійдіть у вікні браузера');
  };

  FW.publisherFields = (values = {}, getPlatform = () => 'youtube') => {
    const devices = D.devices?.devices || [];
    const modeSel = FW.select('publish_mode', MODES.filter(m => !FW.absent(m)).map(m => [m, FW.label(m)]), values.publish_mode || 'manual_outbox');
    const visSel = FW.select('default_visibility', VISIBILITIES.map(v => [v, FW.label(v)]), values.default_visibility || 'private');
    const proxyKeys = [...new Set([
      ...(D.accounts || []).map(a => a.proxy_env_key),
      ...devices.map(d => d.proxy_env_key)
    ].filter(Boolean))];
    const proxyListId = proxyKeys.length ? 'proxy-keys-' + Math.random().toString(36).slice(2, 7) : null;
    const keyInput = FW.input('proxy_env_key', values.proxy_env_key || '', {
      placeholder: 'PROXY_YT_1', pattern: 'PROXY_[A-Z0-9_]{1,80}', autocomplete: 'off', list: proxyListId
    });
    const proxyDatalist = proxyListId ? el('datalist', { id: proxyListId }, proxyKeys.map(k => el('option', { value: k }))) : null;
    const devChoices = [
      ['', devices.length ? 'Оберіть телефон' : 'Немає телефонів'],
      ...devices.map(d => [d.id, (d.label || d.serial) + ' · ' + FW.label(d.status)])
    ];
    const devSel = FW.select('device_id', devChoices, values.device_id || '');
    const pkgInput = FW.input('app_package', values.app_package || '', { placeholder: 'com.zhiliaoapp.musically' });
    const manualHint = el('small', { class: 'pub-manual-hint' }, 'Програма складе готове відео в папку, а ви опублікуєте його самі');

    const visField = FW.field('Видимість', visSel), phoneField = FW.field('Телефон', devSel);

    const allow = (opt, on) => FW.off(opt, on ? '' : 'На цій платформі недоступно');
    const sync = () => {
      const platform = getPlatform();
      for (const opt of modeSel.options) {
        if (opt.value === 'camoufox') allow(opt, ['youtube', 'tiktok'].includes(platform));
        else if (opt.value === 'adb_android') allow(opt, ['youtube', 'tiktok', 'instagram'].includes(platform));
        else if (opt.value === 'official_api') allow(opt, ['instagram', 'threads'].includes(platform));
      }
      if (modeSel.selectedOptions[0]?.disabled) modeSel.value = 'manual_outbox';

      const mode = modeSel.value;
      manualHint.hidden = mode !== 'manual_outbox';
      FW.off(keyInput, mode === 'camoufox' ? '' : 'Потрібен лише для входу через браузер');
      if (mode !== 'camoufox') keyInput.value = '';

      const isAdb = mode === 'adb_android';
      for (const x of [devSel, pkgInput]) FW.off(x, isAdb ? '' : 'Потрібно лише для публікації з телефону');
      devSel.required = isAdb;
      phoneField.hidden = !isAdb;
      visField.hidden = mode === 'manual_outbox';
      if (!isAdb) {
        devSel.value = '';
        pkgInput.value = '';
      } else if (!pkgInput.value || Object.values(DEFAULT_PACKAGES).includes(pkgInput.value)) {
        pkgInput.value = DEFAULT_PACKAGES[platform] || '';
      }

      FW.off(visSel, mode === 'manual_outbox' ? 'Видимість ви виберете самі під час публікації' : mode === 'official_api' ? 'Через цей спосіб відео завжди виходить відкрито' : '');
      for (const opt of visSel.options) {
        allow(opt, !(opt.value === 'unlisted' && platform !== 'youtube' || opt.value === 'draft' && !['tiktok', 'instagram'].includes(platform)));
      }
      if (mode === 'manual_outbox' || visSel.selectedOptions[0]?.disabled) visSel.value = 'private';
      // The Graph API publishes openly, there is nothing to choose.
      if (mode === 'official_api') visSel.value = 'public';
    };

    modeSel.addEventListener('change', sync);
    sync();

    return {
      basic: [
        FW.field('Спосіб', modeSel),
        manualHint,
        visField,
        phoneField
      ],
      advanced: [
        FW.field('Проксі', keyInput, 'Назва проксі з «Налаштування → Підключення», не сама адреса'),
        proxyDatalist,
        FW.field('Android-пакет', pkgInput)
      ],
      sync,
      read: () => ({
        publish_mode: modeSel.value,
        proxy_env_key: keyInput.disabled ? '' : keyInput.value.trim(),
        default_visibility: modeSel.value === 'official_api' ? 'public' : visSel.disabled ? 'private' : visSel.value,
        device_id: devSel.disabled ? '' : devSel.value,
        app_package: pkgInput.disabled ? '' : pkgInput.value.trim()
      })
    };
  };

  const CTA_MODES = ['bio_link', 'search_phrase', 'dm_keyword', 'pinned_comment', 'link_sticker', 'none'];
  // Shared by the create form and the settings of an existing channel.
  FW.limitFields = (a = {}) => [
    FW.fields(
      FW.field('Постів на день', FW.number('max_posts_per_day', a.max_posts_per_day || 2, 1, 20)),
      FW.field('Заклик', FW.select('cta_mode', CTA_MODES, a.cta_mode || 'bio_link'))),
    FW.fields(
      FW.field('З', FW.input('posting_window_start', a.posting_window_start || '09:00', { type: 'time', required: true })),
      FW.field('До', FW.input('posting_window_end', a.posting_window_end || '21:00', { type: 'time', required: true })))
  ];
  FW.readLimits = v => ({ max_posts_per_day: Number(v.max_posts_per_day) || 2, posting_window_start: v.posting_window_start || '09:00',
    posting_window_end: v.posting_window_end || '21:00', cta_mode: v.cta_mode || 'bio_link' });

  // Pause, resume and ban. The inspector shows them next to the channel queue.
  FW.accountActions = a => {
    const change = async (action, text) => {
      if (action === 'ban' && !await FW.confirm('Позначити як заблокований?', 'Публікації каналу стануть на паузу й чекатимуть на новий акаунт. Замінити проксі й акаунт — «Змінити / Після бану» у студії каналу.', 'Заблокувати', true)) return;
      await FW.act('accounts/' + a.id + '/action', { action }, text);
    };
    const status = a.account_status;
    return row(
      ['ACTIVE', 'WARMING_UP'].includes(status) && FW.btn('Пауза', () => change('pause', 'Канал на паузі'), 'pause'),
      ['NEW', 'COOLDOWN', 'NEEDS_HUMAN'].includes(status) && FW.btn('Увімкнути', () => change('resume', 'Канал увімкнено'), 'play'),
      status !== 'BANNED' && FW.btn('Заблокований', () => change('ban', 'Позначено як заблокований'), null, 'danger ghost'));
  };

  FW.publisherForm = async (account, onDone = null) => {
    await FW.load('devices accounts');
    const d = FW.drawer(account.handle);
    const pub = FW.publisherFields(account, () => account.platform);
    const before = JSON.stringify(pub.read());
    const limits = JSON.stringify(FW.readLimits(account));
    FW.form(d, 'Зберегти', async values => {
      const settings = pub.read(), next = FW.readLimits(values);
      // Publisher settings need an idle factory. Limits can be changed at any time.
      if (JSON.stringify(next) !== limits) await FW.send('accounts/' + account.id + '/limits', next, null, 'PUT');
      if (JSON.stringify(settings) !== before) await FW.send('accounts/' + account.id + '/publisher', settings);
      FW.toast('Збережено');
      if (typeof onDone === 'function') return { afterClose: () => onDone(account) };
    },
    ...pub.basic, ...FW.limitFields(account), FW.advanced(...pub.advanced));
    FW.enhanceSelects?.(d.body);
  };
})();
