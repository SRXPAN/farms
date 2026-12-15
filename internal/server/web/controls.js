'use strict';
(function () {
  const { api, el, busy } = FW;
  FW.action = (text, fn, style = '') => el('button', {
    class: 'btn small ' + style, type: 'button', text,
    onclick: e => busy(e.currentTarget, fn)
  });
  FW.track = run => {
    if (run.running) {
      FW.pendingJob = run.started_at;
      FW.toast(run.kind + ' · запущено');
    } else {
      FW.toast(run.error || run.message, run.error ? 'error' : 'ok');
      FW.emit('refresh');
    }
  };

  let last = '';
  FW.autopilot = async () => {
    try {
      const [s, zero] = await Promise.all([api('GET', '/api/autopilot'), api('GET', '/api/zero-touch')]);
      const seen = JSON.stringify([s, zero]);
      if (last === seen) return;
      last = seen;
      const command = async action => {
        if (action === 'on' && !confirm('Увімкнути цикл до перезапуску? Це дозволяє автоматичну публікацію SCHEDULED через Studio.')) return;
        await api('POST', '/api/autopilot', { action });
        await FW.autopilot();
      };
      const tick = FW.action('Запустити тік зараз', () => command('tick'));
      tick.disabled = !s.enabled || !s.next_tick;
      const state = !s.online ? 'Недоступний' : s.running ? (s.enabled ? 'Виконується' : 'Зупинка') : s.enabled ? 'Увімкнено' : 'Пауза';
      FW.mount('autopilot', el('div', {}, el('div', { class: 'row wrap' },
        el('strong', { text: 'Autopilot 24/7' }),
        el('span', { class: 'badge ' + (s.enabled ? 'ok' : 'wait'), text: state }),
        el('span', { class: 'muted small', text: s.online ?
          (s.enabled ? 'Наступний тік · ' + (s.next_tick ? FW.fmtTime(s.next_tick) : 'після завершення') : 'Зміни діють до перезапуску') :
          'Перевірте Doctor та чи не запущено окремий daemon.' }),
        el('span', { class: 'spacer' }), s.online && tick,
        s.online && FW.action(s.enabled ? 'Пауза' : 'Увімкнути', () => command(s.enabled ? 'off' : 'on'), 'primary')),
      FW.zeroTouchLine(zero)));
    } catch (e) { FW.toast(e.message, 'error'); }
  };
  setInterval(() => { if (FW.current === 'dashboard' && !document.hidden) FW.autopilot(); }, 4000);

  const brand = el('select', { required: true, 'aria-label': 'Бренд каналу' });
  const url = el('input', { required: true, type: 'url', placeholder: 'https://www.youtube.com/@channel', 'aria-label': 'URL каналу' });
  const interval = el('input', { type: 'number', required: true, min: 5, max: 10080, value: 60 });
  const form = el('form', { class: 'row wrap channel-form' }, brand, url,
    el('label', {}, 'Інтервал, хв ', interval), el('button', { class: 'btn', text: 'Додати канал' }));
  form.onsubmit = e => {
    e.preventDefault();
    busy(form.querySelector('button'), async () => {
      await api('POST', '/api/channels', { brand_id: brand.value, url: url.value.trim(), poll_interval_min: Number(interval.value) });
      url.value = '';
      await FW.channels();
    });
  };

  FW.channels = async () => {
    try {
      const [rows, brands] = await Promise.all([api('GET', '/api/channels'), api('GET', '/api/brands')]);
      const names = new Map(brands.map(b => [b.id, b.name]));
      const prev = brand.value;
      brand.replaceChildren(...brands.map(b => el('option', { value: b.id, text: b.name, selected: b.id === prev })));
      const change = async (c, remove) => {
        if (remove && !confirm('Припинити моніторинг ' + c.channel_url + '? Додані відео залишаться.')) return;
        await api(remove ? 'DELETE' : 'PUT', '/api/channels/' + c.id, remove ? undefined : { status: c.paused ? 'ACTIVE' : 'PAUSED' });
        await FW.channels();
      };
      const table = FW.table([
        { label: 'Бренд', render: c => names.get(c.brand_id) },
        { label: 'Канал', render: c => c.channel_url },
        { label: 'Стан', render: c => c.brand_active ? FW.badge(c.status) : 'Бренд на паузі' },
        { label: 'Інтервал', render: c => c.poll_interval_min + ' хв' },
        { label: 'Остання перевірка', render: c => FW.fmtTime(c.last_polled_at) },
        { label: '', render: c => el('div', { class: 'row' },
          FW.action(c.paused ? 'Відновити' : 'Пауза', () => change(c, false)),
          FW.action('Видалити', () => change(c, true), 'ghost danger')) }
      ], rows, 'Додайте канал YouTube або TikTok для моніторингу.');
      FW.mount('channels', el('div', {}, el('div', { class: 'card-head' },
        el('h2', { text: 'Source Channels' }),
        el('span', { class: 'muted small', text: 'До 5 активних каналів за перевірку' }),
        FW.action('Перевірити канали', async () => FW.track(await api('POST', '/api/channels/poll', {})))), form, table));
    } catch (e) { FW.toast(e.message, 'error'); }
  };
})();
