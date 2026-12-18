'use strict';
// Node Studio of a publishing channel: the weekly hour grid in the brand timezone, the daily limit,
// the Ramp-Up stairs and the call to action, then the planned slots and the Bio page preview.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const WD = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'нд'];
  const DAY = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Нд'];
  const STATUS = { ACTIVE: 'Активний', WARMING_UP: 'Прогрів', COOLDOWN: 'Пауза Shield' };
  const CTA = { bio_link: 'Посилання в біо', dm_keyword: 'Слово в DM', search_phrase: 'Пошукова фраза',
    pinned_comment: 'Закріплений коментар', link_sticker: 'Стікер-посилання', none: 'Без заклику' };
  const PRESETS = [['Будні 9–21', 5, 9, 21], ['Вечір 18–23', 7, 18, 23], ['Щодня 9–21', 7, 9, 21]];
  const pad = n => String(n).padStart(2, '0');
  const tag = (text, title, glyph) => el('span', { class: 'sd-tag', title: title || null }, glyph && icon(glyph, 14), text);

  // ---------- time in the brand timezone (browser zone when the name is unknown) ----------
  const formats = new Map();
  const zoneOf = tz => { try { new Intl.DateTimeFormat('en-CA', { timeZone: tz }); return tz; } catch { return undefined; } };
  function local(value, tz) {
    const at = new Date(value);
    if (!value || isNaN(at)) return null;
    if (!formats.has(tz)) formats.set(tz, new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }));
    const p = Object.fromEntries(formats.get(tz).formatToParts(at).map(x => [x.type, x.value]));
    const key = p.year + '-' + p.month + '-' + p.day;
    return { key, wd: weekday(key), h: Number(p.hour) % 24, m: Number(p.minute) };
  }
  const weekday = key => (new Date(key + 'T00:00:00Z').getUTCDay() + 6) % 7;
  const dayAfter = (key, n) => new Date(Date.parse(key + 'T00:00:00Z') + n * 864e5).toISOString().slice(0, 10);
  const clock = t => pad(t.h) + ':' + pad(t.m);

  function upcoming(id, days = 7) {
    const until = Date.now() + days * 864e5;
    return (D.publications || []).filter(p => p.account_id === id && (p.status === 'PUBLISHING' || p.status === 'SCHEDULED' && Date.parse(p.scheduled_at) <= until))
      .sort((a, b) => String(a.scheduled_at).localeCompare(String(b.scheduled_at)));
  }
  function videoTitle(p) {
    const v = (D.variants || []).find(x => x.id === p.variant_id);
    return v && FW.json(v.script_json, {}).hook_text ? FW.videoName(v) : 'Ролик #' + String(p.variant_id || '').slice(-4);
  }

  // ---------- Вхід ----------
  function input(ctx) {
    const a = ctx.data.account || {}, tz = zoneOf(ctx.data.timezone), posts = upcoming(a.id);
    return [
      box('sd-head', el('span', { class: 'sd-head-icon' }, icon(a.platform || 'channels', 20)),
        box('sd-head-text', el('strong', { class: 'ellipsis', title: a.handle || null }, a.handle || 'Канал'), el('small', { class: 'ellipsis' }, a.brand_name || '')),
        FW.pill(STATUS[a.status] || FW.label(a.status, '—'), FW.tone(a.status))),
      box('sd-tags', tag(ctx.data.timezone || 'UTC', 'Часовий пояс', 'calendar')),
      K.group('Найближчі', posts.length ? el('ul', { class: 'sd-next' }, posts.slice(0, 12).map(p => {
        const t = local(p.scheduled_at, tz), title = videoTitle(p);
        return el('li', { class: p.status === 'PUBLISHING' ? 'live' : null, title },
          el('b', {}, t ? WD[t.wd] + ' ' + clock(t) : '—'), el('span', { class: 'ellipsis' }, title));
      })) : K.empty('Немає постів'))
    ];
  }

  // ---------- Налаштування: the weekly grid ----------
  // Click toggles one hour, press-and-drag paints (the first cell decides on or off), arrows move.
  function weekGrid(ctx) {
    let cells = [...String(ctx.draft.week_mask || '').padEnd(168, '0').slice(0, 168)];
    let brush = null, focus = 0;
    const note = box('sd-week-note'), buttons = [];
    const grid = el('div', { class: 'sd-week', role: 'group', 'aria-label': 'Години публікації' }, el('span'),
      [0, 6, 12, 18].map(h => el('span', { class: 'sd-hour' }, pad(h))),
      DAY.map((d, day) => [el('span', { class: 'sd-day' }, d), Array.from({ length: 24 }, (_, h) => {
        const b = el('button', { type: 'button', class: 'sd-cell', 'data-i': day * 24 + h, tabindex: day + h ? -1 : 0,
          'aria-label': d + ' ' + pad(h) + ':00', title: d + ' ' + pad(h) + '–' + pad(h + 1) });
        buttons.push(b);
        return b;
      })]));
    const paint = () => {
      buttons.forEach((b, i) => b.setAttribute('aria-pressed', String(cells[i] === '1')));
      const mask = cells.join('');
      const classic = !ctx.data.custom_hours && mask === ctx.saved.week_mask;
      note.replaceChildren(!mask.includes('1') ? K.note('Відкрийте хоча б годину', 'warn')
        : classic ? K.note('Зараз діє вікно ' + ctx.saved.posting_window_start + '–' + ctx.saved.posting_window_end) : '');
    };
    // An all-zero grid stays on screen only: the server needs at least one open hour.
    const commit = () => {
      paint();
      const mask = cells.join('');
      if (mask.includes('1') && mask !== ctx.draft.week_mask) ctx.set('week_mask', mask);
    };
    const rove = (i, move) => {
      buttons[focus].tabIndex = -1;
      focus = i;
      buttons[i].tabIndex = 0;
      if (move) buttons[i].focus();
    };
    const put = b => {
      const i = Number(b.dataset.i);
      cells[i] = brush;
      b.setAttribute('aria-pressed', String(brush === '1'));
    };
    const stop = () => {
      if (brush === null) return;
      brush = null;
      window.removeEventListener('pointerup', stop);
      window.removeEventListener('pointercancel', stop);
      commit();
    };
    grid.addEventListener('pointerdown', e => {
      const b = e.button === 0 && e.target.closest('.sd-cell');
      if (!b) return;
      if (b.hasPointerCapture?.(e.pointerId)) b.releasePointerCapture(e.pointerId);
      brush = cells[Number(b.dataset.i)] === '1' ? '0' : '1';
      rove(Number(b.dataset.i));
      put(b);
      window.addEventListener('pointerup', stop);
      window.addEventListener('pointercancel', stop);
    });
    grid.addEventListener('pointerover', e => {
      const b = brush !== null && e.target.closest('.sd-cell');
      if (b) put(b);
    });
    // Keyboard clicks (Space, Enter) have detail 0; pointer clicks were handled on pointerdown.
    grid.addEventListener('click', e => {
      const b = e.target.closest('.sd-cell');
      if (!b || e.detail !== 0) return;
      const i = Number(b.dataset.i);
      cells[i] = cells[i] === '1' ? '0' : '1';
      commit();
    });
    grid.addEventListener('keydown', e => {
      const b = e.target.closest('.sd-cell');
      if (!b) return;
      const i = Number(b.dataset.i), row = i - i % 24;
      const to = { ArrowLeft: Math.max(row, i - 1), ArrowRight: Math.min(row + 23, i + 1), ArrowUp: i >= 24 ? i - 24 : i,
        ArrowDown: i < 144 ? i + 24 : i, Home: row, End: row + 23 }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      rove(to, true);
    });
    ctx.cleanup(() => { window.removeEventListener('pointerup', stop); window.removeEventListener('pointercancel', stop); });
    const fill = (days, from, to) => {
      cells = Array.from({ length: 168 }, (_, i) => i < days * 24 && i % 24 >= from && i % 24 < to ? '1' : '0');
      commit();
    };
    paint();
    return [grid, box('sd-presets', PRESETS.map(([title, days, from, to]) => FW.btn(title, () => fill(days, from, to), null, 'ghost small')),
      FW.btn('Очистити', () => fill(0, 0, 0), null, 'ghost small')), note];
  }

  // ---------- Налаштування: Ramp-Up stairs, the same rule as orchestrator.EffectiveWarmup ----------
  function steps(days, max) {
    const half = Math.max(1, Math.floor(days / 2)), out = [];
    if (days > 0) {
      out.push({ from: 1, to: half, label: '1/2 дні' });
      if (days > half) out.push({ from: half + 1, to: days, label: '1/день' });
    }
    out.push({ from: days + 1, to: 0, label: 'Макс ' + max });
    return out;
  }
  function stairs(ctx) {
    const list = steps(Number(ctx.draft.warmup_days) || 0, Number(ctx.draft.max_posts_per_day) || 1);
    const r = ctx.data.ramp || {};
    const day = r.status === 'WARMING_UP' ? Number(r.day) || 1 : 0;
    const at = r.status === 'ACTIVE' ? list.length - 1 : day ? list.findIndex(s => day >= s.from && (!s.to || day <= s.to)) : -1;
    return list.map((s, i) => {
      const bar = box('sd-bar' + (i === at ? ' now' : ''), el('b', {}, s.label));
      bar.style.height = Math.round((i + 1) / list.length * 100) + '%';
      if (i === at && day) {
        const mark = el('i', { class: 'sd-mark', 'aria-hidden': 'true' });
        mark.style.left = (s.to ? (day - s.from + .5) / (s.to - s.from + 1) * 100 : 8) + '%';
        bar.append(mark);
      }
      const range = 'д. ' + s.from + (!s.to ? '+' : s.to > s.from ? '–' + s.to : '');
      return box('sd-stair', box('sd-stair-area', bar), el('small', {}, range), i === at && day > 0 && el('small', { class: 'sd-today' }, 'Зараз д. ' + day));
    });
  }

  function settings(ctx) {
    const caps = ctx.caps, ramp = box('sd-ramp');
    const paintRamp = () => {
      const bars = stairs(ctx);
      ramp.style.setProperty('--n', bars.length);
      ramp.replaceChildren(...bars);
    };
    paintRamp();
    const modes = caps.cta_modes || Object.keys(CTA);
    return [
      K.group('Години', weekGrid(ctx)),
      K.group('Ліміт', K.slider({ label: 'Постів на день', value: ctx.draft.max_posts_per_day, min: 1, max: caps.max_posts || 20,
        onInput: v => { ctx.set('max_posts_per_day', v); paintRamp(); } })),
      K.group('Прогрів', K.slider({ label: 'Днів прогріву', value: ctx.draft.warmup_days, min: 0, max: caps.max_warmup_days || 30,
        format: v => v ? v + ' дн.' : 'Без прогріву', onInput: v => { ctx.set('warmup_days', v); paintRamp(); } }), ramp),
      K.group('Заклик', FW.select('cta_mode', modes.map(m => [m, CTA[m] || FW.label(m, m)]), ctx.draft.cta_mode,
        { 'aria-label': 'Заклик', onchange: e => ctx.set('cta_mode', e.target.value) }))
    ];
  }

  // ---------- Результат ----------
  // Seven days from today in the brand zone: open hours shaded, posts as dots at their hour.
  function strip(ctx, plan) {
    const tz = zoneOf(ctx.data.timezone), today = local(new Date(), tz);
    const items = plan ? plan.slots.map(at => ({ at, live: false }))
      : upcoming(ctx.data.account?.id).map(p => ({ at: p.scheduled_at, live: p.status === 'PUBLISHING' }));
    const keys = Array.from({ length: 7 }, (_, n) => dayAfter(today.key, n));
    const byDay = new Map(keys.map(k => [k, []]));
    let later = 0, overdue = 0;
    for (const it of items) {
      const t = local(it.at, tz);
      if (!t) continue;
      if (byDay.has(t.key)) byDay.get(t.key).push({ ...it, t });
      else if (t.key < today.key) overdue++;
      else later++;
    }
    const mask = String(ctx.draft.week_mask || '');
    const rows = keys.map((key, n) => {
      const wd = weekday(key), track = box('sd-track');
      for (let h = 0; h < 24;) {
        if (mask[wd * 24 + h] !== '1') { h++; continue; }
        let end = h;
        while (end < 24 && mask[wd * 24 + end] === '1') end++;
        const seg = el('i', { class: 'sd-open' });
        seg.style.left = h / 24 * 100 + '%';
        seg.style.width = (end - h) / 24 * 100 + '%';
        track.append(seg);
        h = end;
      }
      const list = byDay.get(key).sort((a, b) => a.t.h * 60 + a.t.m - b.t.h * 60 - b.t.m);
      for (const s of list) {
        const dot = el('b', { class: 'sd-dot' + (s.live ? ' live' : ''), title: clock(s.t) });
        dot.style.left = (s.t.h + s.t.m / 60) / 24 * 100 + '%';
        track.append(dot);
      }
      const times = list.map(s => clock(s.t)).join(' · ');
      return box('sd-strip-row' + (n === 0 ? ' today' : ''), el('span', { class: 'sd-strip-day' }, WD[wd] + ' ' + Number(key.slice(8))),
        track, el('small', { class: 'ellipsis', title: times || null }, times || '—'));
    });
    return [box('sd-strip', box('sd-strip-row', el('span'), box('sd-scale', ['00', '06', '12', '18', '24'].map(x => el('span', {}, x))), el('span')), rows),
      !items.length && K.note(plan ? 'Немає слотів' : 'Немає запланованих'),
      overdue > 0 && K.note('Прострочено ' + overdue, 'warn'), later > 0 && K.note('+' + later + ' пізніше')];
  }

  function bio(ctx) {
    const b = ctx.data.bio || {}, a = ctx.data.account || {};
    const name = b.name || a.brand_name || '';
    const offers = (ctx.data.offers || []).filter(o => o.active !== false);
    return box('sd-bio', el('span', { class: 'sd-bio-avatar', 'aria-hidden': 'true' }, ([...name.trim()][0] || '·').toUpperCase()),
      el('strong', { class: 'ellipsis' }, name), el('small', { class: 'ellipsis' }, a.handle || ''),
      offers.length ? box('sd-bio-links', offers.slice(0, 6).map(o => el('span', { class: 'sd-bio-link', title: o.url || null },
        el('span', { class: 'ellipsis' }, o.title), o.badge && el('em', {}, o.badge)))) : K.empty('Немає оферів'));
  }

  // The test reports the account status as a code; it reads as a word here.
  const testResult = ctx => K.testResult(ctx.test?.checks ? { test: { ...ctx.test, checks: ctx.test.checks.map(c =>
    c.label === 'Статус' ? { ...c, detail: STATUS[c.detail] || FW.label(c.detail, c.detail) } : c) } } : ctx);

  function output(ctx) {
    const data = ctx.test?.data;
    const plan = Array.isArray(data?.slots) ? data : null;
    return [testResult(ctx),
      K.group(plan ? 'План' : 'Розклад', plan && K.stats(K.stat('На день', plan.per_day), K.stat('Інтервал', plan.gap_days > 1 ? plan.gap_days + ' дні' : 'щодня')), strip(ctx, plan)),
      K.group('Bio', bio(ctx))];
  }

  FW.registerNodeStudio('channel', {
    title: 'Канал', icon: 'calendar', input, settings, output,
    // Limits and the call to action change nothing on the right until the next test.
    update: (ctx, key) => { if (key === 'week_mask') ctx.redraw('output'); }
  });
})();
