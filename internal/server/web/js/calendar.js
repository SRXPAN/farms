'use strict';
// Seven days of publications in the local time of the browser.
(() => {
  const { el, box, btn, icon, data: D } = FW;
  let offset = 0;
  const plusDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  const shortDate = d => d.toLocaleDateString('uk-UA', { day: 'numeric', month: 'short' });
  function gap(p) {
    const minutes = Math.round(Math.abs(Date.parse(p.scheduled_at) - Date.parse(p.previous_source_slot)) / 60000);
    return Number.isFinite(minutes) ? Math.floor(minutes / 60) + ' год ' + minutes % 60 + ' хв' : null;
  }
  function slotCard(slot, full) {
    function show() {
      const d = FW.drawer(slot.handle);
      const variant = (D.variants || []).find(v => v.id === slot.variant_id);
      d.body.append(...[FW.lines(FW.line(slot.platform, variant ? FW.videoName(variant) : slot.brand_name, FW.when(slot.scheduled_at), FW.badge(slot.status),
        FW.ib('Відкрити відео', 'play', () => { d.close(); FW.studio(slot.variant_id, slot.id); }, 'small'))),
      FW.values({ Опубліковано: slot.published_at && FW.date(slot.published_at), Спосіб: FW.label(full.publish_mode || slot.publish_mode),
        Видимість: FW.label(full.studio_visibility || slot.default_visibility, 'Невідомо'), 'Час бренду': slot.window, 'Після попереднього': gap(slot) }),
      FW.pubControl({ ...slot, ...full }, d.close), FW.ids(slot.id, slot.variant_id)].filter(Boolean));
    }
    const time = FW.clock(slot.scheduled_at);
    return el('button', { type: 'button', class: 'slot-card', onclick: show, title: FW.label(slot.status), 'aria-label': [time, slot.handle, FW.label(slot.status)].join(' · ') },
      icon(slot.platform, 16), box('grow', el('b', {}, time), el('small', { class: 'ellipsis' }, slot.handle)), el('i', { class: 'dot ' + FW.tone(slot.status) }));
  }

  FW.calendarPage = async () => {
    const start = plusDays(new Date(), offset), end = plusDays(start, 7);
    const query = new URLSearchParams({ start: start.toISOString(), end: end.toISOString() });
    const [slots] = await Promise.all([FW.get('calendar?' + query), FW.load('variants publications')]);
    const posts = new Map((D.publications || []).map(p => [p.id, p]));
    const own = (slots || []).filter(p => FW.inBrand(p.brand_id));
    const today = new Date().toDateString();
    const days = Array.from({ length: 7 }, (_, i) => {
      const d = plusDays(start, i);
      return el('section', { class: 'week-day' + (d.toDateString() === today ? ' today' : ''), 'aria-label': shortDate(d) },
        box('day-heading', d.toLocaleDateString('uk-UA', { weekday: 'short' }), ' ', el('b', {}, d.getDate())),
        own.filter(p => new Date(p.scheduled_at).toDateString() === d.toDateString()).map(p => slotCard(p, posts.get(p.id) || {})));
    });
    const move = step => { offset = step ? offset + step : 0; return FW.refresh(); };
    return {
      tools: [el('span', {}, shortDate(start) + ' – ' + shortDate(plusDays(start, 6))), FW.ib('Попередній тиждень', 'left', () => move(-7)),
        btn('Сьогодні', () => move(0)), FW.ib('Наступний тиждень', 'right', () => move(7))],
      body: box('week-grid', days)
    };
  };
})();
