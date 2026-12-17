'use strict';
// Inspector panel of a physical Android phone and the scan form.
(() => {
  const { el, box, btn, primary, icon, badge, callout, small, ids, data: D } = FW;
  const meta = () => D.devices || {};

  function editForm(d) {
    const panel = FW.drawer('Налаштування телефону');
    FW.form(panel, 'Зберегти', data => FW.send('devices/' + d.id, data, 'Налаштування пристрою збережено', 'PUT'),
      FW.field('Назва', FW.input('label', d.label || '', { placeholder: 'Pixel-US-1' }), 'Допомагає впізнати телефон на схемі.'),
      FW.field('Країна або місто', FW.input('geo_tag', d.geo_tag || '', { placeholder: 'US-NY' }), 'Мітка регіону, у якому працює телефон.'),
      FW.field('Стан', FW.select('status', ['ONLINE', 'OFFLINE', 'PAUSED'], d.status, { disabled: d.status === 'BUSY' }),
        'Оберіть «На паузі», щоб тимчасово не відправляти відео на телефон.'),
      FW.advanced(FW.field('Профіль кроків', FW.input('profile_override', d.profile_override || '', { placeholder: 'tiktok_default.json' }),
        'Назва файлу зі сценарієм натискань. Порожнє поле — стандартний профіль.')),
      ids({ 'Серійний номер': d.serial, Пристрій: d.id }));
  }

  FW.scanPhones = async () => {
    const before = new Set((meta().devices || []).map(d => d.id));
    const res = await FW.act('devices/scan', {}, r => 'Сканування завершено · телефонів ' + (r.devices?.length ?? 0));
    const found = (res.devices || []).find(d => !before.has(d.id));
    return found?.id || null;
  };
  // Opened from the "add" menu: explains the cable steps and shows why scanning may be unavailable.
  FW.scanForm = async () => {
    await FW.load('devices');
    const d = FW.drawer('Сканувати телефон', 'compact');
    const ready = meta().adb_available;
    d.body.append(meta().hint ? callout(meta().hint, ready ? 'blue' : 'warn', 'info') : '',
      el('ol', { class: 'how-to' }, el('li', {}, 'Увімкніть на телефоні режим розробника та «Налагодження USB».'),
        el('li', {}, 'Підключіть телефон кабелем і дозвольте доступ цьому комп’ютеру.'), el('li', {}, 'Натисніть «Сканувати». Телефон з’явиться на схемі.')));
    d.foot.append(btn('Скасувати', d.close), primary('Сканувати', async () => {
      const id = await FW.scanPhones();
      d.close();
      if (id) FW.openNode('dev:' + id);
      else if (FW.mode === 'canvas') FW.canvas.refresh(true);
    }, 'refresh'));
    d.foot.lastElementChild.disabled = !ready;
  };

  FW.inspectors.phone = {
    idle: n => ({ ONLINE: 'Телефон готовий до роботи.', OFFLINE: 'Немає зв’язку. Перевірте кабель.', PAUSED: 'Телефон на паузі, відео сюди не надходять.' })[n.data.status] || 'Стан оновлюється.',
    actions: ({ data: d }) => [
      btn('Відкрити екран', () => FW.act('devices/' + d.id + '/screen', {}, 'Екран телефону відкрито (scrcpy)'), 'phone', 'primary', {
        disabled: !meta().scrcpy_available || d.status === 'OFFLINE', title: meta().scrcpy_available ? 'Показати екран телефону на цьому ПК (scrcpy)' : 'scrcpy не знайдено. Вкажіть SCRCPY_PATH у .env' }),
      btn('Зняти UI Dump', () => FW.act('devices/' + d.id + '/dump', {}, 'Знімок екрана та UI Dump збережено'), 'image', '', {
        disabled: !meta().adb_available || d.status === 'BUSY', title: meta().adb_available ? 'Зберегти знімок екрана та дерево кнопок' : 'ADB не встановлено на цьому ПК' }),
      btn('Сканувати ADB', FW.scanPhones, 'refresh', '', { disabled: !meta().adb_available, title: meta().adb_available ? 'Оновити список і стан телефонів' : 'ADB не знайдено в PATH або ADB_PATH' }),
      btn('Змінити', () => editForm(d), 'edit')],
    body({ data: d, accounts }) {
      const src = '/media/devices/' + encodeURIComponent(d.id) + '?t=' + encodeURIComponent(d.updated_at || '');
      const gauge = (name, value, extra) => box('gauge', small(name), el('strong', {}, extra, value));
      return [
        box('gauges', gauge('Батарея', d.battery_pct == null ? '—' : d.battery_pct + '%', d.battery_pct != null && FW.battery(d.battery_pct)),
          gauge('Температура', d.temperature_c == null ? '—' : Number(d.temperature_c).toFixed(1) + ' °C', icon('temperature', 16)),
          gauge('Зв’язок', d.last_seen_at ? FW.when(d.last_seen_at) : '—')),
        meta().hint && callout(meta().hint, 'warn', 'info'),
        FW.section('Останній знімок екрана', d.has_screenshot
          ? el('a', { class: 'phone-shot', href: src, target: '_blank', rel: 'noopener noreferrer', title: 'Відкрити знімок у новій вкладці' },
            el('img', { src, loading: 'lazy', alt: 'Останній знімок екрана телефону' }))
          : small('Натисніть «Зняти UI Dump», щоб побачити екран.')),
        FW.section('Канали на цьому телефоні', accounts.length ? box('lines', accounts.map(a => {
          const next = FW.nextPost([a.id]);
          return FW.rowLine(FW.logo(a.platform, 18), a.handle, next ? 'Пост ' + FW.when(next.scheduled_at) : FW.brandName(a.brand_id),
            btn('Відкрити', () => FW.openNode('acc:' + a.id), 'arrow', 'small'));
        })) : small('Прив’яжіть канал: відкрийте його налаштування й оберіть «Смартфон Android».')),
        FW.section('Параметри', FW.values({ Модель: d.model, Android: d.android_version, Регіон: d.geo_tag, 'Профіль кроків': d.profile_override || 'Стандартний' }),
          badge(d.status)),
        ids({ 'Серійний номер': d.serial, Пристрій: d.id })];
    }
  };
})();
