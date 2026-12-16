'use strict';
(() => {
  const { el, box, row, stack, small, btn, primary, icon, badge, logo, callout, empty, drawer, form, field, input, select, ids, date, send, get } = FW;

  function openScreenshotDrawer(d) {
    const src = '/media/devices/' + d.id + '?t=' + Date.now();
    const panel = drawer('Скріншот · ' + (d.label || 'Android-пристрій'), 'wide');
    panel.body.append(
      el('img', { class: 'device-shot', src, alt: 'Скріншот екрана пристрою' })
    );
    panel.foot.append(
      el('a', { class: 'btn', href: src, target: '_blank', rel: 'noopener noreferrer' }, icon('external', 16), 'Відкрити PNG'),
      btn('Закрити', panel.close, null, 'primary')
    );
  }

  function openEditDrawer(d) {
    const panel = drawer('Налаштування пристрою · ' + (d.label || 'Android-пристрій'));
    form(panel, 'Зберегти', async data => {
      await send('devices/' + d.id, data, 'Налаштування пристрою збережено', 'PUT');
    },
    field('Назва пристрою', input('label', d.label || '', { placeholder: 'Pixel-US-1' }),
      'Зручна назва для орієнтування в списку каналів та пристроїв.'),
    field('Геолокація', input('geo_tag', d.geo_tag || '', { placeholder: 'US-NY' }),
      'Мітка регіону або проксі, у якому працює пристрій.'),
    field('Профіль автоматизації', input('profile_override', d.profile_override || '', { placeholder: 'tiktok_default.json' }),
      'Опціональне ім’я JSON-файлу профілю у налаштуваннях адаптера.'),
    field('Стан', select('status', ['ONLINE', 'OFFLINE', 'PAUSED'], d.status, { disabled: d.status === 'BUSY' }),
      'Призупиніть пристрій («На паузі»), якщо не хочете відправляти на нього публікації.'),
    ids({ 'Серійний номер': d.serial, 'ID пристрою': d.id }));
  }

  function deviceCard(d, meta) {
    const subtitle = [d.model, d.android_version && 'Android ' + d.android_version, d.geo_tag].filter(Boolean).join(' · ');
    const battery = d.battery_pct == null ? '—' : d.battery_pct + '%';
    const temp = d.temperature_c == null ? '—' : Number(d.temperature_c).toFixed(1) + ' °C';
    const seen = d.last_seen_at ? date(d.last_seen_at) : '—';

    const accountsBlock = d.accounts?.length
      ? box('stack tight',
        small('Прив’язані акаунти'),
        d.accounts.map(a => row(
          logo(a.platform, 26),
          stack(el('strong', {}, a.handle), small(`${FW.label(a.platform)} · ${a.brand_name}`))
        ))
      )
      : small('Прив’язані акаунти відсутні.');

    const actions = row(
      btn('UI Dump', async () => {
        await send('devices/' + d.id + '/dump', {}, 'Знімок екрана та UI Dump збережено');
        FW.refresh();
      }, 'image', 'small', {
        disabled: !meta.adb_available || d.status === 'BUSY',
        title: !meta.adb_available ? 'ADB не встановлено на хості' : 'Зняти скріншот та дерево інтерфейсу'
      }),
      btn('Екран', async () => {
        await send('devices/' + d.id + '/screen', {}, 'Екран пристрою відкрито (scrcpy)');
      }, 'external', 'small', {
        disabled: !meta.scrcpy_available || d.status === 'OFFLINE',
        title: !meta.scrcpy_available ? 'scrcpy не знайдено — вкажіть SCRCPY_PATH у .env' : 'Відкрити екран смартфона на ПК'
      }),
      d.has_screenshot && btn('Скріншот', () => openScreenshotDrawer(d), 'eye', 'small'),
      btn('Редагувати', () => openEditDrawer(d), 'edit', 'small')
    );

    const boundPackages = (d.accounts || []).reduce((acc, a, idx) => {
      if (a.app_package) acc[`Пакет ${idx + 1} (${a.handle})`] = a.app_package;
      return acc;
    }, {});

    return box('card stack',
      box('split',
        row(box('stamp', icon('phone', 20)), stack(el('strong', {}, d.label || 'Android-пристрій'), small(subtitle || 'Параметри не задані'))),
        badge(d.status)
      ),
      d.last_error && callout(FW.human(d.last_error), 'bad', 'alert'),
      box('telemetry-row',
        box('perf-stat', small('Батарея'), el('strong', {}, battery)),
        box('perf-stat', small('Температура'), el('strong', {}, temp)),
        box('perf-stat', small('Останній зв’язок'), el('strong', {}, seen))
      ),
      accountsBlock,
      actions,
      ids({ 'Серійний номер': d.serial, 'ID пристрою': d.id, Профіль: d.profile_override, ...boundPackages })
    );
  }

  FW.renderDevices = async host => {
    const data = await get('devices');
    const devices = data.devices || [];

    const scanAction = async () => {
      const res = await send('devices/scan', {}, r => 'Сканування завершено · пристроїв: ' + (r.devices?.length ?? 0));
      if (host) await FW.renderDevices(host);
      else FW.refresh();
      return res;
    };

    const makeScanBtn = () => btn('Сканувати', scanAction, 'refresh', 'primary', {
      disabled: !data.adb_available,
      title: data.adb_available ? 'Оновити список підключених ADB-пристроїв' : 'ADB не знайдено в PATH або ADB_PATH'
    });
    const scanBtn = makeScanBtn();

    const body = stack(
      data.hint && callout(FW.human(data.hint), 'warn', 'info'),
      devices.length
        ? box('device-grid', devices.map(d => deviceCard(d, data)))
        : box('card', empty('phone', 'Пристрої Android не підключені',
          'Увімкніть USB Debugging на смартфоні, підключіть кабель і натисніть «Сканувати».',
          makeScanBtn()))
    );

    if (host) host.replaceChildren(body);
    return { tools: [scanBtn], body };
  };
})();
