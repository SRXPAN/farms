'use strict';
(() => {
  const { el, box, row, stack, btn, badge, empty, small, logo, detail, data: D } = FW;
  let offset = 0;
  let reqSeq = 0;

  const plusDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  const shortDate = d => d.toLocaleDateString('uk-UA', { day: 'numeric', month: 'short' });

  function dripDelta(p) {
    if (!p.previous_source_slot) return '';
    const diff = Math.round((Date.parse(p.scheduled_at) - Date.parse(p.previous_source_slot)) / 60000);
    if (isNaN(diff)) return '';
    const sign = diff < 0 ? '-' : '+';
    const abs = Math.abs(diff);
    return sign + Math.floor(abs / 60) + ' год ' + (abs % 60) + ' хв від попереднього';
  }

  function slotCard(slot, pubMap) {
    const full = { ...slot, ...pubMap.get(slot.id) };
    const brand = slot.brand_name || 'Бренд';
    const name = FW.label(slot.platform) + ' · ' + brand;
    const time = FW.clock(slot.scheduled_at);
    const status = FW.label(slot.status);
    function show() {
      const d = FW.drawer('Публікація · ' + FW.date(slot.scheduled_at), 'compact');
      const variant = D.variants.find(v => v.id === slot.variant_id);
      const visibility = full.studio_visibility || full.default_visibility;
      const watch = () => { d.close(); FW.studio(slot.variant_id, slot.id); };
      d.body.append(
        box('split', row(logo(slot.platform, 22), box('grow', el('h3', {}, brand), small(slot.handle))), badge(slot.status)),
        FW.stack(variant && el('strong', {}, FW.videoName(variant)),
          btn('Відкрити студію', watch, 'play')),
        FW.values({
          'Вихід за розкладом': FW.date(slot.scheduled_at),
          'Опубліковано': slot.published_at && FW.date(slot.published_at),
          'Спосіб публікації': FW.label(full.publish_mode),
          'Видимість': FW.label(visibility, 'Не задана'),
          'Час у бренду': slot.window,
          'Між роликами': dripDelta(slot)
        }),
        FW.stack(full.error_reason && FW.callout(FW.human(full.error_reason), 'warn'),
          FW.pubControl(full, { onDone: () => { d.close(); FW.refresh(); } }),
          FW.ids({ Публікація: slot.id, Відео: slot.variant_id, Канал: slot.account_id }))
      );
    }
    return el('button', { type: 'button', class: 'slot-card ' + FW.tone(slot.status), onclick: show,
      title: [name, slot.handle, status].join(' · '), 'aria-label': [name, time, status].join(' · ') },
    box('slot-time', FW.icon(slot.platform, 16), el('b', {}, time), el('i', { class: 'dot' })),
    el('strong', { class: 'ellipsis' }, brand), el('small', { class: 'ellipsis' }, slot.handle));
  }

  function reviewSection(variants) {
    const review = (variants || []).filter(v => v.status === 'REVIEW_BUFFER');
    const items = review.length
      ? review.map(v => box('item',
        box('grow',
          el('strong', {}, FW.videoName(v)),
          row(small(v.brand_name || ''), FW.qualityBadges?.(v))),
        row(
          btn('Студія', () => FW.studio?.(v.id), 'play', 'small ghost'),
          FW.editButton?.(v),
          btn('Схвалити', () => FW.approve(v), 'check', 'small primary'))))
      : [small('Немає відео, що очікують схвалення.')];
    const block = detail('Очікують схвалення до планування · ' + review.length, box('list', items));
    if (review.length) block.open = true;
    return block;
  }

  FW.renderCalendar = async host => {
    const seq = ++reqSeq;
    const start = plusDays(new Date(), offset);
    start.setHours(0, 0, 0, 0);
    const end = plusDays(start, 7);
    const query = new URLSearchParams({ start: start.toISOString(), end: end.toISOString() });

    const [slots] = await Promise.all([
      FW.get('calendar?' + query).then(list => (list || []).filter(p => FW.inBrand(p.brand_id))),
      FW.load('variants publications accounts')
    ]);
    if (seq !== reqSeq) return;

    const pubMap = new Map((D.publications || []).map(p => [p.id, p]));
    const move = async n => {
      offset = n === 0 ? 0 : offset + n;
      await FW.renderCalendar(host);
    };

    const endDay = plusDays(start, 6);
    const header = FW.h(
      'Календар · ' + shortDate(start) + ' — ' + shortDate(endDay) + ' · ' + endDay.getFullYear(),
      btn('7 днів', () => move(-7), 'left', 'small', { 'aria-label': 'Попередні 7 днів' }),
      btn('Сьогодні', () => move(0), null, 'small'),
      btn(['7 днів', FW.icon('right', 16)], () => move(7), null, 'small', { 'aria-label': 'Наступні 7 днів' })
    );

    const todayStr = new Date().toDateString();
    const weekGrid = box('week-grid');
    let totalSlots = 0;

    for (let i = 0; i < 7; i++) {
      const d = plusDays(start, i);
      const daySlots = (slots || []).filter(p => new Date(p.scheduled_at).toDateString() === d.toDateString());
      totalSlots += daySlots.length;
      const today = d.toDateString() === todayStr;
      const heading = box('day-heading', small(d.toLocaleDateString('uk-UA', { weekday: 'short' })),
        el('strong', {}, d.getDate()));
      weekGrid.append(el('section', { class: 'week-day' + (today ? ' current-day' : ''),
        'aria-label': d.toLocaleDateString('uk-UA', { weekday: 'long', month: 'long', day: 'numeric' }) },
      heading, daySlots.length ? daySlots.map(p => slotCard(p, pubMap)) : FW.small('Вільно')));
    }

    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'локальний час';
    const calCard = box('card stack',
      header,
      weekGrid,
      box('split', row([...new Set((slots || []).map(s => s.status))].map(s => badge(s))),
        row(small('Місцевий час · ' + tz), FW.hint('Натисніть на слот, щоб відкрити дії й побачити час у бренду та інтервал між відео з одного джерела.'))),
      !totalSlots && empty('calendar', 'У ці 7 днів слотів немає',
        'Схваліть готові відео, щоб додати їх до розкладу.', btn('До відео', () => FW.go('videos'), 'videos'))
    );
    calCard.id = 'calendar';

    host.replaceChildren(
      calCard,
      reviewSection((D.variants || []).filter(v => FW.inBrand(v.brand_id))),
      FW.publicationsQueue(FW.ofBrand(D.publications))
    );
  };
})();
