'use strict';
(function () {
  const { api, el, action } = FW;
  let offset = 0;
  let request = 0;
  const date = d => d.toLocaleDateString('uk-UA', { day: 'numeric', month: 'short' });
  const plus = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);

  function slot(p, publish, delta) {
    const confirmPost = action('Publish Confirm', async () => {
      const url = prompt('Посилання на опубліковане відео для ' + p.handle);
      if (!url) return;
      await api('POST', '/api/publications/' + p.id + '/confirm', { url: url.trim() });
      FW.emit('refresh');
    });
    return el('div', { class: 'slot' },
      el('div', {}, el('strong', { text: FW.fmtClock(p.scheduled_at) }),
        el('div', { class: 'small muted', text: delta })),
      el('div', {}, el('strong', { text: p.brand_name }), ' · ' + p.platform + ' ' + p.handle,
        el('div', { class: 'small muted', text: p.id + ' · ' + p.window })),
      el('div', {}, FW.badge(p.status),
        el('div', { class: 'small muted', text: (p.default_visibility || 'видимість невідома') +
          (p.published_at ? ' · ' + FW.fmtTime(p.published_at) : '') })),
      el('div', { class: 'row wrap' }, publish(p), p.status === 'EXPORTED' && confirmPost));
  }

  FW.calendar = async (vs, publish) => {
    const seq = ++request;
    const start = plus(new Date(), offset);
    const end = plus(start, 7);
    const query = new URLSearchParams({ start: start.toISOString(), end: end.toISOString() });
    try {
      const slots = await api('GET', '/api/calendar?' + query);
      if (seq !== request) return;
      const move = n => { offset = n === 0 ? 0 : offset + n; return FW.calendar(vs, publish); };
      const header = el('div', { class: 'card-head' },
        el('h2', { text: 'Календар · ' + date(start) + ' — ' + date(plus(start, 6)) + ' · ' + plus(start, 6).getFullYear() }),
        el('div', { class: 'row' }, action('← 7 днів', () => move(-7)), action('Сьогодні', () => move(0)), action('7 днів →', () => move(7))));
      const grid = el('div', { class: 'week' });
      const timeline = el('div', { class: 'timeline' });
      for (let i = 0; i < 7; i++) {
        const d = plus(start, i);
        const today = slots.filter(p => new Date(p.scheduled_at).toDateString() === d.toDateString());
        const day = el('div', { class: d.toDateString() === new Date().toDateString() ? 'today' : '' },
          el('span', { text: d.toLocaleDateString('uk-UA', { weekday: 'short', day: 'numeric' }) }),
          el('strong', { text: today.length || '—' }));
        grid.append(day);
        if (!today.length) continue;
        timeline.append(el('h3', { text: date(d) }));
        for (const p of today) {
          const time = Date.parse(p.scheduled_at);
          const diff = Math.round((time - Date.parse(p.previous_source_slot)) / 60000);
          timeline.append(slot(p, publish, isNaN(diff) ? '' : '+' + Math.floor(diff / 60) + ' год ' + (diff % 60) + ' хв'));
        }
      }
      if (!slots.length) timeline.append(el('p', { class: 'empty', text: 'У ці дні немає слотів.' }));
      const review = vs.filter(v => v.status === 'REVIEW_BUFFER');
      const approvals = el('details', { class: 'review', open: review.length > 0 },
        el('summary', { text: 'Очікують схвалення до планування · ' + review.length }),
        review.map(v => el('div', { class: 'row wrap' }, v.brand_name + ' · ' + v.id, FW.editButton(v),
          action('Approve', async () => {
            await api('POST', '/api/variants/' + v.id + '/approve');
            FW.toast('Схвалено. Для планування натисніть Export to Outbox.', 'ok');
            FW.emit('refresh');
          }))));
      FW.mount('calendar', el('div', {}, header, grid,
        el('p', { class: 'muted small', text: 'Слоти в часі браузера · ' + Intl.DateTimeFormat().resolvedOptions().timeZone +
          '. Drip-Feed від попереднього слота того ж джерела. Вікна в часі бренду.' }), timeline, approvals));
    } catch (e) { FW.toast(e.message, 'error'); }
  };
})();
