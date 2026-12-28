'use strict';
// Seven days of publications in the local time of the browser.
(() => {
  const { el, box, btn, icon, data: D } = FW;
  let offset = 0, platform = '';
  const plusDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  const shortDate = d => d.toLocaleDateString('uk-UA', { day: 'numeric', month: 'short' });
  function gap(p) {
    const minutes = Math.round(Math.abs(Date.parse(p.scheduled_at) - Date.parse(p.previous_source_slot)) / 60000);
    return Number.isFinite(minutes) ? Math.floor(minutes / 60) + ' год ' + minutes % 60 + ' хв' : null;
  }
  const LIVE = new Set(['PUBLISHED', 'DRAFT_UPLOADED']), BAD = new Set(['ACTION_REQUIRED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE']);
  const MOVABLE = new Set(['SCHEDULED', 'EXPORTED']);
  function moveSlotDialog(slot, onDone) {
    const d = FW.drawer('Перенести час');
    const nowLocal = new Date(Date.parse(slot.scheduled_at) - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    const input = FW.input('when', nowLocal, { type: 'datetime-local', required: true });
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    d.body.append(
      FW.values({ Канал: slot.handle, 'Поточний час': FW.when(slot.scheduled_at), 'Часовий пояс': tz }),
      FW.field('Новий час публікації', input),
      FW.small('Сервер повторно перевірить стан роботи, часове вікно й конфлікти (не ближче 30 хв до іншої публікації). Зміна каналу не виконується.'));
    d.foot.append(btn('Скасувати', () => d.close(), null, 'small'),
      FW.primary('Підтвердити перенос', async () => {
        if (!input.value) return;
        const iso = new Date(input.value).toISOString();
        await FW.send('publications/' + encodeURIComponent(slot.id) + '/reschedule', {
          scheduled_at: iso, expected_at: slot.scheduled_at, account_id: slot.account_id
        }, 'Час публікації оновлено');
        d.close();
        await onDone();
      }, 'calendar'));
  }
  function slotCard(slot, full, variant) {
    const title = variant && FW.videoName(variant);
    const canMove = MOVABLE.has(slot.status);
    function show() {
      const d = FW.drawer(slot.handle);
      d.body.append(...[FW.lines(FW.line(slot.platform, variant ? FW.videoName(variant) : slot.brand_name, FW.when(slot.scheduled_at), FW.badge(slot.status),
        FW.ib('Відкрити відео', 'play', () => { d.close(); FW.studio(slot.variant_id, slot.id); }, 'small'),
        FW.ib('Розклад каналу', 'calendar', () => { d.close(); FW.openNodeStudio({ type: 'channel', id: slot.account_id }); }, 'small'))),
      canMove && box('row', btn('Перенести час', () => { d.close(); moveSlotDialog(slot, () => FW.refresh()); }, 'calendar', 'small')),
      FW.values({ Опубліковано: slot.published_at && FW.date(slot.published_at), Спосіб: FW.label(full.publish_mode || slot.publish_mode),
        Видимість: FW.label(full.studio_visibility || slot.default_visibility, 'Невідомо'), 'Час бренду': slot.window, 'Після попереднього': gap(slot) }),
      FW.pubControl({ ...slot, ...full }, d.close), FW.ids(slot.id, slot.variant_id)].filter(Boolean));
    }
    const time = FW.clock(slot.scheduled_at);
    return el('button', { type: 'button', class: 'slot-card', onclick: show, title: FW.label(slot.status) + (canMove ? ' · можна перетягнути на інший день' : ''),
      'aria-label': [time, slot.handle, FW.label(slot.status)].join(' · '),
      draggable: canMove ? 'true' : null,
      ondragstart: canMove ? e => { e.dataTransfer.setData('text/plain', slot.id); e.dataTransfer.effectAllowed = 'move'; } : null,
      'data-video': slot.variant_id, 'data-pub': slot.id, onpointerenter: link, onfocus: link, onpointerleave: unlink, onblur: unlink },
      box('slot-thumb', variant ? FW.preview(variant, '') : icon('film', 16)),
      box('grow', box('slot-time', icon(slot.platform, 14), el('b', {}, time), el('i', { class: 'dot ' + FW.tone(slot.status) })),
        title && el('span', { class: 'ellipsis' }, title), el('small', { class: 'ellipsis' }, slot.handle)));
  }

  // One video goes to several channels: pointing at a slot lights up its other slots of the week.
  function link(e) {
    const grid = e.currentTarget.closest('.week-grid'), id = e.currentTarget.dataset.video;
    if (!grid || !id) return;
    const twins = [...grid.querySelectorAll('.slot-card')].filter(s => s.dataset.video === id);
    grid.classList.toggle('linking', twins.length > 1);
    twins.forEach(s => s.classList.toggle('linked', twins.length > 1));
  }
  function unlink(e) {
    const grid = e.currentTarget.closest('.week-grid');
    grid?.classList.remove('linking');
    grid?.querySelectorAll('.linked').forEach(s => s.classList.remove('linked'));
  }

  FW.calendarPage = async () => {
    const start = plusDays(new Date(), offset), end = plusDays(start, 7);
    const query = new URLSearchParams({ start: start.toISOString(), end: end.toISOString() });
    const [slots] = await Promise.all([FW.get('calendar?' + query), FW.load('variants publications')]);
    const posts = new Map((D.publications || []).map(p => [p.id, p]));
    const videos = new Map((D.variants || []).map(v => [v.id, v]));
    const week = (slots || []).filter(p => FW.inBrand(p.brand_id));
    const platforms = [...new Set(week.map(p => p.platform))].sort();
    if (!platforms.includes(platform)) platform = '';
    const own = week.filter(p => !platform || p.platform === platform);
    const today = new Date().toDateString();
    const days = Array.from({ length: 7 }, (_, i) => {
      const d = plusDays(start, i);
      const daySlots = own.filter(p => new Date(p.scheduled_at).toDateString() === d.toDateString());
      return el('section', { class: 'week-day' + (d.toDateString() === today ? ' today' : ''), 'aria-label': shortDate(d),
        ondragover: e => { if (e.dataTransfer.types.includes('text/plain')) { e.preventDefault(); e.currentTarget.classList.add('drop-target'); } },
        ondragleave: e => e.currentTarget.classList.remove('drop-target'),
        ondrop: async e => {
          e.preventDefault();
          e.currentTarget.classList.remove('drop-target');
          const pubId = e.dataTransfer.getData('text/plain');
          const slot = own.find(p => p.id === pubId);
          if (!slot || !MOVABLE.has(slot.status)) return;
          const old = new Date(slot.scheduled_at);
          const target = new Date(d.getFullYear(), d.getMonth(), d.getDate(), old.getHours(), old.getMinutes(), 0, 0);
          if (target.toDateString() === old.toDateString()) return;
          try {
            await FW.send('publications/' + encodeURIComponent(slot.id) + '/reschedule', {
              scheduled_at: target.toISOString(), expected_at: slot.scheduled_at, account_id: slot.account_id
            }, 'Перенесено на ' + shortDate(target));
          } catch (err) {
            FW.toast(FW.errorText(err), 'bad'); // snap back on server refusal
          }
          await FW.refresh();
        } },
        box('day-heading', el('span', {}, d.toLocaleDateString('uk-UA', { weekday: 'short' })), el('b', {}, d.getDate()), daySlots.length > 0 && el('span', { class: 'day-count' }, daySlots.length)),
        daySlots.length ? daySlots.map(p => slotCard(p, posts.get(p.id) || {}, videos.get(p.variant_id))) : el('span', { class: 'day-free' }, 'Вільно'));
    });
    const summary = FW.kpis(FW.kpi('Відео за тиждень', FW.num(own.length)),
      FW.kpi('Опубліковано', FW.num(own.filter(p => LIVE.has(p.status)).length)),
      FW.kpi('Потрібна дія', FW.num(own.filter(p => BAD.has(p.status)).length), { tone: own.some(p => BAD.has(p.status)) ? 'bad' : null }),
      FW.kpi('Канали', FW.num(new Set(own.map(p => p.account_id)).size)));
    const move = step => { offset = step ? offset + step : 0; return FW.refresh(); };
    const filter = platforms.length > 1 && FW.segments([{ key: '', label: 'Усі', count: week.length },
      ...platforms.map(key => ({ key, label: FW.label(key), count: week.filter(p => p.platform === key).length }))],
    platform, key => { platform = key; FW.refresh(); }, 'Платформа');
    return {
      tools: [el('span', {}, shortDate(start) + ' – ' + shortDate(plusDays(start, 6))), FW.ib('Попередній тиждень', 'left', () => move(-7)),
        btn('Сьогодні', () => move(0)), FW.ib('Наступний тиждень', 'right', () => move(7))],
      body: box('pg-stack', summary, filter, box('week-grid', days))
    };
  };
})();
