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
    FW.field('Стан', FW.select('status', ['ONLINE', 'OFFLINE', 'PAUSED'], d.status, { why: d.status === 'BUSY' && 'Телефон зараз публікує. Стан можна змінити після завершення' })),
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
    FW.off(go, noADB());
    d.foot.append(btn('Скасувати', d.close), go);
  };

  const noADB = () => meta().adb_available ? '' : 'ADB не знайдено. Вкажіть його в «Налаштування → Компоненти»';

  FW.inspectors.phone = {
    actions: ({ data: d }) => [
      btn('Екран', () => FW.act('devices/' + d.id + '/screen', {}, 'Екран відкрито'), 'phone', 'primary', {
        why: !meta().scrcpy_available ? 'scrcpy не знайдено. Вкажіть його в «Налаштування → Компоненти»' : d.status === 'OFFLINE' && 'Телефон не на зв’язку. Підключіть кабель', title: 'scrcpy' }),
      btn('UI Dump', () => FW.act('devices/' + d.id + '/dump', {}, 'Знімок збережено'), 'image', '', {
        why: noADB() || d.status === 'BUSY' && 'Телефон зараз виконує завдання', title: 'Знімок екрана та XML' }),
      btn('Сканувати', scan, 'refresh', '', { why: noADB(), title: 'Оновити стан' }),
      FW.ib('Змінити', 'edit', () => editForm(d))],
    ids: ({ data: d }) => [d.serial, d.id],
    body({ data: d, accounts }) {
      const missing = !meta().adb_available ? 'ADB' : !meta().scrcpy_available && 'scrcpy';
      const src = '/media/devices/' + encodeURIComponent(d.id) + '?t=' + encodeURIComponent(d.updated_at || '');
      const hasProxy = Boolean(d.wifi_proxy_host && d.wifi_proxy_port > 0);
      const proxyWhy = noADB() || d.status === 'BUSY' && 'Телефон зараз виконує завдання';
      const minBat = 15, maxTemp = 43;
      const lowBat = d.battery_pct != null && d.battery_pct < minBat;
      const hot = d.temperature_c != null && d.temperature_c >= maxTemp;
      const routeHost = FW.box('stack-tight');
      const studioBtn = btn('Маршрут', () => FW.studioNode('dev:' + d.id), 'sliders', 'small');
      FW.get('studio/node?' + new URLSearchParams({ type: 'phone', id: d.id })).then(res => {
        if (!routeHost.isConnected) return;
        const p = res.output?.proxy || {}, caps = res.capabilities || {};
        const gw = p.gateway?.running ? 'Увімкнено' : 'Вимкнено';
        const gwTone = p.gateway?.running ? 'ok' : '';
        routeHost.replaceChildren(
          FW.values({
            'Поріг заряду': '≥ ' + (caps.min_battery_pct ?? minBat) + '%',
            'Поріг темп.': '≤ ' + (caps.max_temp_c ?? maxTemp) + ' °C',
            'Шлюз sing-box': FW.pill(gw, gwTone),
            Маршрут: p.route_ready ? 'Порт ' + p.listen_port : 'Не налаштовано'
          }));
      }).catch(() => {});
      return [
        FW.missionNodes?.phonePanel(accounts),
        missing && callout(missing + ' не знайдено', 'warn'),
        d.last_error && callout(FW.errorText(d.last_error), 'bad'),
        lowBat && callout('Низький заряд (' + d.battery_pct + '%)', 'bad'),
        hot && callout('Перегрів (' + Number(d.temperature_c).toFixed(1) + ' °C)', 'bad'),
        section(FW.box('split', el('h3', {}, 'Стан'), studioBtn), FW.values({
          Заряд: d.battery_pct == null ? null : d.battery_pct + '%',
          Температура: d.temperature_c == null ? null : Number(d.temperature_c).toFixed(1) + ' °C',
          'На зв’язку': d.last_seen_at && FW.when(d.last_seen_at),
          Android: d.android_version,
          Профіль: d.profile_override,
          'Wi-Fi Proxy': hasProxy ? d.wifi_proxy_host + ':' + d.wifi_proxy_port : 'Не задано',
          'Проксі ключ': d.proxy_env_key || null
        }), routeHost, hasProxy && row(
          btn('Проксі ON', () => FW.act('devices/' + d.id + '/proxy', { action: 'apply' }, 'Проксі увімкнено'), null, 'small', { why: proxyWhy }),
          btn('Проксі OFF', () => FW.act('devices/' + d.id + '/proxy', { action: 'clear' }, 'Проксі вимкнено'), null, 'small', { why: proxyWhy }))),
        section('Канали', accounts.length ? lines(accounts.map(a => line(a.platform, a.handle, FW.nextPost([a.id]) && FW.postTime(FW.nextPost([a.id])),
          FW.missionNodes?.lineBadge(a.id), btn('Відкрити', () => FW.openNode('acc:' + a.id), null, 'small')))) : FW.none()),
        d.has_screenshot && section('Екран', el('a', { class: 'phone-shot', href: src, target: '_blank', rel: 'noopener noreferrer' }, el('img', { src, loading: 'lazy', alt: 'Знімок екрана' })))];
    }
  };
})();
