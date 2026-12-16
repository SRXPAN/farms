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
      ['', devices.length ? '— оберіть пристрій —' : 'Немає пристроїв (перевірте розділ «Система і Пристрої»)'],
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
          'Ручний експорт готує файли на диску. Camoufox працює на YouTube і TikTok; Android — на YouTube, TikTok та Instagram.'),
        FW.field('Видимість за замовчуванням', visSel,
          'Для ручного експорту завжди використовується «Приватне». «За посиланням» доступне для YouTube, «Чернетка» — для TikTok та Instagram.')
      ],
      advanced: [
        FW.field('Ключ проксі в .env', keyInput,
          'Лише назва змінної з файлу .env (напр. PROXY_YT_1), без самого URL і пароля. Доступно лише для Camoufox.'),
        FW.field('Android-пристрій', devSel,
          'Смартфон із підрозділу «Система і Пристрої → Android-пристрої». Обов’язково для режиму Android.'),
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

  FW.publisherForm = async (account, onDone = null) => {
    await FW.load('devices');
    const d = FW.drawer('Публікація · ' + account.handle);
    const pub = FW.publisherFields(account, () => account.platform);
    const header = box('split',
      row(FW.logo(account.platform, 22), el('strong', {}, account.handle), FW.small(FW.label(account.platform))),
      ['camoufox', 'adb_android'].includes(account.publish_mode) && FW.badge(account.session_status));
    const shot = account.last_error_screenshot
      ? FW.detail('Останній скріншот помилки',
        el('img', { class: 'shot-preview-img', src: '/media/publisher/' + encodeURIComponent(account.id),
          alt: 'Останній скріншот помилки публікації', loading: 'lazy' }))
      : null;

    FW.form(d, 'Зберегти налаштування', async () => {
      const saved = await FW.send('accounts/' + account.id + '/publisher', pub.read(), 'Налаштування публікації збережено');
      if (onDone) setTimeout(() => onDone(saved), 0);
    },
    header,
    ...pub.basic,
    FW.advanced(...pub.advanced),
    shot);
  };
})();
