'use strict';
// Inspector panel of a physical Android phone and the scan form.
(() => {
  const { el, row, btn, primary, callout, lines, line, section, data: D } = FW;
  const meta = () => D.devices || {};

  function editForm(d) {
    FW.form(FW.drawer('Телефон'), 'Зберегти', data => FW.send('devices/' + d.id, {
      ...data,
      wifi_proxy_port: Number(data.wifi_proxy_port || 0)
    }, 'Збережено', 'PUT'),
    FW.field('Назва', FW.input('label', d.label || '', { placeholder: 'Pixel-US-1' })),
    FW.field('Регіон', FW.input('geo_tag', d.geo_tag || '', { placeholder: 'US-NY' })),
    FW.field('Стан', FW.select('status', ['ONLINE', 'OFFLINE', 'PAUSED'], d.status, { disabled: d.status === 'BUSY' })),
    FW.advanced(
      FW.field('Профіль кроків', FW.input('profile_override', d.profile_override || '', { placeholder: 'tiktok_default.json' }), 'Файл із config/android_profiles'),
      FW.field('Назва ключа PROXY_…', FW.input('proxy_env_key', d.proxy_env_key || '', { placeholder: 'PROXY_US_1' })),
      FW.fields(
        FW.field('Wi-Fi Proxy Host', FW.input('wifi_proxy_host', d.wifi_proxy_host || '', { placeholder: '192.168.1.10' })),
        FW.field('Wi-Fi Proxy Port', FW.number('wifi_proxy_port', d.wifi_proxy_port || '', 0, 65535, { required: false, placeholder: '10808' })))));
  }
  const scan = async () => {
    const before = new Set((meta().devices || []).map(d => d.id));
    const res = await FW.act('devices/scan', {}, r => 'Телефонів: ' + (r.devices?.length ?? 0));
    return (res.devices || []).find(d => !before.has(d.id))?.id;
  };
  // The cable steps are the only instruction of the UI: without them nothing can be found.
  FW.scanForm = async () => {
    await FW.load('devices');
    const d = FW.drawer('Сканувати телефон');
    const ready = meta().adb_available;
    d.body.append(...[meta().hint && callout(meta().hint, ready ? '' : 'bad'),
      el('ol', { class: 'how-to' }, el('li', {}, 'Увімкніть «Налагодження USB»'), el('li', {}, 'Підключіть кабель'), el('li', {}, 'Дозвольте доступ на телефоні'))].filter(Boolean));
    const go = primary('Сканувати', async () => {
      const id = await scan();
      d.close();
      if (id) FW.openNode('dev:' + id);
    }, 'refresh');
    go.disabled = !ready;
    d.foot.append(btn('Скасувати', d.close), go);
  };

  FW.inspectors.phone = {
    actions: ({ data: d }) => [
      btn('Екран', () => FW.act('devices/' + d.id + '/screen', {}, 'Екран відкрито'), 'phone', 'primary', {
        disabled: !meta().scrcpy_available || d.status === 'OFFLINE', title: meta().scrcpy_available ? 'scrcpy' : 'scrcpy не знайдено' }),
      btn('UI Dump', () => FW.act('devices/' + d.id + '/dump', {}, 'Знімок збережено'), 'image', '', {
        disabled: !meta().adb_available || d.status === 'BUSY', title: meta().adb_available ? 'Знімок екрана та XML' : 'ADB не знайдено' }),
      btn('Сканувати', scan, 'refresh', '', { disabled: !meta().adb_available, title: meta().adb_available ? 'Оновити стан' : 'ADB не знайдено' }),
      FW.ib('Змінити', 'edit', () => editForm(d))],
    ids: ({ data: d }) => [d.serial, d.id],
    body({ data: d, accounts }) {
      const missing = !meta().adb_available ? 'ADB' : !meta().scrcpy_available && 'scrcpy';
      const src = '/media/devices/' + encodeURIComponent(d.id) + '?t=' + encodeURIComponent(d.updated_at || '');
      const hasProxy = Boolean(d.wifi_proxy_host && d.wifi_proxy_port > 0);
      const proxyDisabled = !meta().adb_available || d.status === 'BUSY';
      return [missing && callout(missing + ' не знайдено', 'warn'),
        section('', FW.values({
          Заряд: d.battery_pct == null ? null : d.battery_pct + '%',
          Температура: d.temperature_c == null ? null : Number(d.temperature_c).toFixed(1) + ' °C',
          'На зв’язку': d.last_seen_at && FW.when(d.last_seen_at),
          Android: d.android_version,
          Профіль: d.profile_override,
          'Wi-Fi Proxy': hasProxy ? d.wifi_proxy_host + ':' + d.wifi_proxy_port : null,
          'Проксі ключ': d.proxy_env_key || null
        }), hasProxy && row(
          btn('Проксі ON', () => FW.act('devices/' + d.id + '/proxy', { action: 'apply' }, 'Проксі увімкнено'), null, 'small', { disabled: proxyDisabled }),
          btn('Проксі OFF', () => FW.act('devices/' + d.id + '/proxy', { action: 'clear' }, 'Проксі вимкнено'), null, 'small', { disabled: proxyDisabled }))),
        section('Канали', accounts.length ? lines(accounts.map(a => line(a.platform, a.handle, FW.nextPost([a.id]) && FW.when(FW.nextPost([a.id]).scheduled_at),
          btn('Відкрити', () => FW.openNode('acc:' + a.id), null, 'small')))) : FW.none()),
        d.has_screenshot && section('Екран', el('a', { class: 'phone-shot', href: src, target: '_blank', rel: 'noopener noreferrer' }, el('img', { src, loading: 'lazy', alt: 'Знімок екрана' })))];
    }
  };
})();
