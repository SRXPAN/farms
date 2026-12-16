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
    const full = { ...(pubMap.get(slot.id) || {}), ...slot };
    const delta = dripDelta(slot);
    const visLabel = FW.label(slot.default_visibility, 'Видимість не задана');
    return box('card slot-card',
      box('slot-time',
        el('strong', {}, FW.clock(slot.scheduled_at)),
        delta && small(delta)),
      stack(
        row(logo(slot.platform, 20), el('strong', {}, slot.brand_name || 'Бренд'),
          small(slot.handle || ''), badge(slot.status)),
        small([visLabel, slot.window && 'Вікно: ' + slot.window,
          slot.published_at && 'Вийшло: ' + FW.date(slot.published_at)].filter(Boolean).join(' · '))),
      row(
        btn('Студія', () => FW.studio?.(slot.variant_id, slot.id), 'play', 'small ghost'),
        FW.pubControl?.(full)));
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
      FW.get('calendar?' + query),
      FW.load('variants publications')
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
      btn('← 7 днів', () => move(-7), null, 'small'),
      btn('Сьогодні', () => move(0), null, 'small'),
      btn('7 днів →', () => move(7), null, 'small')
    );

    const todayStr = new Date().toDateString();
    const weekGrid = box('week-grid');
    const timeline = box('stack');
    let totalSlots = 0;

    for (let i = 0; i < 7; i++) {
      const d = plusDays(start, i);
      const daySlots = (slots || []).filter(p => new Date(p.scheduled_at).toDateString() === d.toDateString());
      totalSlots += daySlots.length;
      weekGrid.append(box('week-day' + (d.toDateString() === todayStr ? ' today' : ''),
        small(d.toLocaleDateString('uk-UA', { weekday: 'short', day: 'numeric' })),
        el('strong', {}, daySlots.length ? String(daySlots.length) : '—')));
      if (!daySlots.length) continue;
      timeline.append(el('h3', {}, d.toLocaleDateString('uk-UA', { weekday: 'long', day: 'numeric', month: 'long' })),
        ...daySlots.map(p => slotCard(p, pubMap)));
    }

    if (!totalSlots) {
      timeline.append(empty('calendar', 'У ці 7 днів слотів немає',
        'Схваліть готові відео та натисніть «Запланувати й експортувати», щоб заповнити розклад.'));
    }

    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'локальний час';
    const calCard = box('card stack',
      header,
      weekGrid,
      small('Час слотів показано у часовій зоні браузера (' + tz + '). Інтервали Drip-Feed рахуються від попереднього слота того ж джерела; вікна постингу — у часі бренду.'),
      timeline
    );
    calCard.id = 'calendar';

    host.replaceChildren(
      calCard,
      reviewSection(D.variants || []),
      FW.publicationsQueue ? FW.publicationsQueue(D.publications || []) : null
    );
  };
})();
