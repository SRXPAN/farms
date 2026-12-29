'use strict';
// Seven days of publications, each on the day and at the hour of its own channel.
(() => {
  const { el, box, btn, icon, data: D } = FW;
  let offset = 0, shift = 0, platform = ''; // shift: the pages may begin with yesterday, every one by the same day
  const plusDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  const shortDate = d => d.toLocaleDateString('uk-UA', { day: 'numeric', month: 'short' });
  function gap(p) {
    const minutes = Math.round(Math.abs(Date.parse(p.scheduled_at) - Date.parse(p.previous_source_slot)) / 60000);
    return Number.isFinite(minutes) ? Math.floor(minutes / 60) + ' год ' + minutes % 60 + ' хв' : null;
  }
  const LIVE = new Set(['PUBLISHED', 'DRAFT_UPLOADED']), BAD = new Set(['ACTION_REQUIRED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE']);
  const MOVABLE = new Set(['SCHEDULED', 'EXPORTED']);
  const dayKey = d => [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
  const reschedule = (slot, local) => FW.send('publications/' + encodeURIComponent(slot.id) + '/reschedule',
    { local, expected_at: slot.scheduled_at, account_id: slot.account_id }, 'Перенесено на ' + FW.wallTime(local));
  function moveSlotDialog(slot) {
    const d = FW.drawer('Перенести час');
    const input = FW.input('when', slot.local, { type: 'datetime-local', required: true });
    const refused = el('p', { class: 'plan-status', role: 'alert' });
    d.body.append(
      FW.values({ Канал: slot.handle, 'Поточний час': FW.wallTime(slot.local), 'Часовий пояс каналу': slot.timezone }),
      FW.field('Новий час публікації', input), refused,
      FW.small('Програма перевірить стан публікації, години й денний ліміт каналу та сусідні публікації (не ближче 30 хв). Канал не зміниться.'));
    d.foot.append(btn('Скасувати', () => d.close(), null, 'small'),
      FW.primary('Підтвердити перенос', async () => {
        if (!input.value || input.value === slot.local) return input.focus();
        refused.textContent = '';
        try { await reschedule(slot, input.value); }
        catch (error) {
          refused.textContent = 'Час не змінено. ' + FW.errorText(error);
          await FW.refresh(); // the calendar behind shows where the post really stands
          return;
        }
        d.close();
        await FW.refresh();
      }, 'calendar'));
  }
  // A drop is only a proposal: the person sees both times, and a refusal leaves the card where the post is.
  async function dropOn(day, slot, title) {
    if (!slot || !MOVABLE.has(slot.status) || slot.local.startsWith(day)) return;
    const local = day + slot.local.slice(10);
    if (!await FW.confirm('Перенести публікацію?', `«${title}», ${slot.handle}. Було: ${FW.wallTime(slot.local)}. Стане: ${FW.wallTime(local)}. Час каналу: ${slot.timezone}.`, 'Перенести')) return;
    try { await reschedule(slot, local); }
    catch (error) { FW.toast('Час не змінено. ' + FW.errorText(error), 'bad'); }
    await FW.refresh();
  }
  async function cancel(slot, title, close) {
    if (!await FW.confirm('Зняти публікацію з розкладу?', `«${title}», ${slot.handle}, ${FW.wallTime(slot.local)}. Відео залишиться, автопілот більше не поставить його в цей канал. Запланувати знову можна вручну.${slot.status === 'EXPORTED' ? ' Папку з файлами програма не видаляє.' : ''}`, 'Зняти з розкладу')) return;
    try { await FW.send('publications/' + encodeURIComponent(slot.id) + '/cancel', { expected_at: slot.scheduled_at }, 'Знято з розкладу'); }
    catch (error) { FW.toast('Публікація лишилася в розкладі. ' + FW.errorText(error), 'bad'); }
    close();
    await FW.refresh();
  }
  function slotCard(slot, full, variant) {
    const title = variant && FW.videoName(variant);
    const canMove = MOVABLE.has(slot.status);
    function show() {
      const d = FW.drawer(slot.handle);
      d.body.append(...[FW.lines(FW.line(slot.platform, variant ? FW.videoName(variant) : slot.brand_name, FW.wallTime(slot.local) + ' · ' + slot.timezone, FW.badge(slot.status),
        FW.ib('Відкрити відео', 'play', () => { d.close(); FW.studio(slot.variant_id, slot.id); }, 'small'),
        FW.ib('Розклад каналу', 'calendar', () => { d.close(); FW.openNodeStudio({ type: 'channel', id: slot.account_id }); }, 'small'))),
      canMove && box('row', btn('Перенести час', () => { d.close(); moveSlotDialog(slot); }, 'calendar', 'small'),
        btn('Зняти з розкладу', () => cancel(slot, title || slot.brand_name, () => d.close()), 'close', 'small')),
      FW.values({ Опубліковано: slot.published_at && FW.date(slot.published_at), Спосіб: FW.label(full.publish_mode || slot.publish_mode),
        Видимість: FW.label(full.studio_visibility || slot.default_visibility, 'Невідомо'), 'Час бренду': slot.window, 'Після попереднього': gap(slot) }),
      FW.pubControl({ ...slot, ...full }, d.close), FW.ids(slot.id, slot.variant_id)].filter(Boolean));
    }
    const time = slot.local.slice(11);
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
    const now = new Date(), before = plusDays(now, -1);
    const read = day => FW.get('calendar?from=' + dayKey(day));
    let [start, slots] = [plusDays(now, offset + (offset ? shift : 0))];
    [slots] = await Promise.all([read(start), FW.load('variants publications')]);
    if (!offset) { // west of this PC it may still be yesterday: tonight's post belongs to the first page
      const late = await read(before);
      shift = 0;
      if (late.some(p => FW.inBrand(p.brand_id) && MOVABLE.has(p.status) && p.local.startsWith(dayKey(before)) && Date.parse(p.scheduled_at) > now)) [start, slots, shift] = [before, late, -1];
    }
    const posts = new Map((D.publications || []).map(p => [p.id, p]));
    const videos = new Map((D.variants || []).map(v => [v.id, v]));
    const week = (slots || []).filter(p => FW.inBrand(p.brand_id));
    const platforms = [...new Set(week.map(p => p.platform))].sort();
    if (!platforms.includes(platform)) platform = '';
    const own = week.filter(p => !platform || p.platform === platform);
    const today = new Date().toDateString();
    const days = Array.from({ length: 7 }, (_, i) => {
      const d = plusDays(start, i), key = dayKey(d);
      const daySlots = own.filter(p => p.local.startsWith(key));
      return el('section', { class: 'week-day' + (d.toDateString() === today ? ' today' : ''), 'aria-label': shortDate(d),
        ondragover: e => { if (e.dataTransfer.types.includes('text/plain')) { e.preventDefault(); e.currentTarget.classList.add('drop-target'); } },
        ondragleave: e => e.currentTarget.classList.remove('drop-target'),
        ondrop: async e => {
          e.preventDefault();
          e.currentTarget.classList.remove('drop-target');
          const id = e.dataTransfer.getData('text/plain'), slot = own.find(p => p.id === id), film = videos.get(slot?.variant_id);
          await dropOn(key, slot, film ? FW.videoName(film) : slot?.brand_name);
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
