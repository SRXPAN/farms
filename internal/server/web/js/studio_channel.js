'use strict';
// Node Studio of a publishing channel: the weekly hour grid in the brand timezone, the daily limit,
// the Ramp-Up stairs and the call to action, then the planned slots and the Bio page preview.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const WD = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'нд'];
  const DAY = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Нд'];
  const STATUS = { ACTIVE: 'Активний', WARMING_UP: 'Прогрів', COOLDOWN: 'Пауза захисту', NEW: 'Новий', NEEDS_HUMAN: 'Потрібна дія' };
  const CTA = { bio_link: 'Посилання в біо', dm_keyword: 'Ключове слово в повідомленні', search_phrase: 'Пошукова фраза',
    pinned_comment: 'Закріплений коментар', link_sticker: 'Стікер-посилання', none: 'Без заклику' };
  const PRESETS = [['Будні 9–21', 5, 9, 21], ['Вечір 18–23', 7, 18, 23], ['Щодня 9–21', 7, 9, 21]];
  const MODES = ['manual_outbox', 'camoufox', 'official_api', 'adb_android'];
  const enc = encodeURIComponent;
  const pad = n => String(n).padStart(2, '0');
  const tag = (text, title, glyph) => el('span', { class: 'sd-tag', title: title || null }, glyph && icon(glyph, 14), text);

  // Match the planner's UTC fallback even when the browser is in a different timezone.
  const formats = new Map();
  function zoneOf(tz) {
    try { new Intl.DateTimeFormat('en-CA', { timeZone: tz || 'UTC' }); return tz || 'UTC'; }
    catch { return 'UTC'; }
  }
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
      .sort((a, b) => Date.parse(a.scheduled_at) - Date.parse(b.scheduled_at));
  }
  function videoTitle(p) {
    const v = (D.variants || []).find(x => x.id === p.variant_id);
    return v ? FW.videoName(v) : 'Відео';
  }

  // ---------- Вхід ----------
  function manualPicker(ctx) {
    if (!ctx.target.manual) return null;
    const accounts = (D.accounts || []).filter(a => a.publish_mode === 'manual_outbox' && a.account_status !== 'BANNED' && FW.inBrand(a.brand_id));
    if (accounts.length < 2 || !accounts.some(a => a.id === ctx.target.id)) return null;
    const choices = accounts.map(a => [a.id, [a.handle, FW.label(a.platform, 'Канал'), a.brand_name || FW.brandName(a.brand_id)].filter(Boolean).join(' · ')]);
    const picker = FW.select(null, choices, ctx.target.id, { 'aria-label': 'Канал для ручної публікації' });
    picker.onchange = () => {
      const id = picker.value;
      // The shell asks about unsaved changes. Keep the original choice if the user cancels.
      picker.value = ctx.target.id;
      if (id !== ctx.target.id) FW.openNodeStudio({ type: 'channel', id, manual: true });
    };
    return K.group('Ручна публікація', picker);
  }

  function delivery(ctx, a) {
    if (!a.id) return null;
    const visList = ['tiktok', 'instagram'].includes(a.platform) ? ['private', 'draft', 'public'] : ['private', 'unlisted', 'public'];
    const modeSel = FW.select('publish_mode', MODES.map(m => [m, FW.label(m, m)]), a.publish_mode || 'manual_outbox', { 'aria-label': 'Режим доставки' });
    const visSel = FW.select('default_visibility', visList.map(v => [v, FW.label(v, v)]), visList.includes(a.default_visibility) ? a.default_visibility : 'private', { 'aria-label': 'Видимість' });
    const keyInput = FW.input('proxy_env_key', a.proxy_env_key || '', { placeholder: 'PROXY_…', maxlength: 86, 'aria-label': 'Ключ проксі' });
    const proxyRow = box('u3-deliv-row', keyInput);
    const sync = () => {
      const m = modeSel.value;
      proxyRow.hidden = m !== 'camoufox';
      visSel.disabled = m === 'manual_outbox' || m === 'official_api';
      if (m === 'manual_outbox') visSel.value = 'private';
      else if (m === 'official_api') visSel.value = 'public';
    };
    modeSel.onchange = sync;
    sync();
    const saveBtn = FW.btn('Зберегти', async () => {
      const m = modeSel.value;
      const body = { publish_mode: m, default_visibility: m === 'manual_outbox' ? 'private' : m === 'official_api' ? 'public' : visSel.value, proxy_env_key: m === 'camoufox' ? keyInput.value.trim() : '' };
      if (m === 'adb_android') {
        const full = (D.accounts || []).find(x => x.id === a.id) || {};
        if (a.device_id || full.device_id) body.device_id = a.device_id || full.device_id;
        if (a.app_package || full.app_package) body.app_package = a.app_package || full.app_package;
      }
      await FW.send('accounts/' + enc(a.id) + '/publisher', body, 'Доставку збережено');
      await (ctx.dirty ? FW.refresh?.() : ctx.reload());
    }, 'check', 'small');
    const ipBadge = el('span', { class: 'u3-ip-result' });
    const loginBtn = FW.btn('Увійти в браузері', async () => {
      await FW.send('accounts/' + enc(a.id) + '/login', {}, 'Увійдіть у вікні браузера');
      await ctx.reload();
    }, 'signIn', 'small ghost');
    const proxyBtn = FW.btn('Тест IP', async () => {
      try {
        const resp = await fetch('/api/channels/' + enc(a.id) + '/test-proxy', { method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, mode: 'same-origin', body: '{}' });
        const res = await resp.json().catch(() => null);
        if (!resp.ok || !res) throw Error(res?.error || 'Помилка перевірки проксі');
        const msg = res.detail || (res.ok ? 'OK' : 'Помилка проксі');
        ipBadge.replaceChildren(FW.pill(msg, res.ok ? 'ok' : 'bad'));
        FW.toast(msg, res.ok ? 'ok' : 'bad');
      } catch (err) { ipBadge.replaceChildren(FW.pill(FW.errorText(err), 'bad')); throw err; }
    }, 'refresh', 'small ghost');
    return K.group('Доставка і проксі', box('u3-deliv-row', modeSel, visSel), proxyRow,
      box('u3-deliv-row', saveBtn, FW.pill(FW.label(a.session_status, 'Невідомо'), FW.tone(a.session_status))),
      box('u3-deliv-row', loginBtn, proxyBtn, ipBadge));
  }

  function input(ctx) {
    const a = ctx.data.account || {}, tz = zoneOf(ctx.data.timezone), posts = upcoming(a.id);
    return [
      manualPicker(ctx),
      box('sd-head', el('span', { class: 'sd-head-icon', title: FW.label(a.platform, 'Канал') }, icon(a.platform || 'channels', 20)),
        box('sd-head-text', el('strong', {}, a.handle || 'Канал'), el('small', {}, a.brand_name || '')),
        FW.pill(STATUS[a.status] || FW.label(a.status, '—'), FW.tone(a.status))),
      box('sd-tags', tag(tz, 'Часовий пояс', 'calendar'), ctx.target.manual && tag('Вручну', 'Ручна публікація', 'inbox')),
      delivery(ctx, a),
      K.group('Найближчі публікації', posts.length ? el('ul', { class: 'sd-next' }, posts.slice(0, 12).map(p => {
        const t = local(p.scheduled_at, tz), title = videoTitle(p);
        return el('li', { class: p.status === 'PUBLISHING' ? 'live' : null, title },
          el('b', {}, t ? WD[t.wd] + ' ' + clock(t) : '—'), el('span', { class: 'ellipsis' }, title));
      })) : K.empty('На найближчі 7 днів публікацій немає'))
    ];
  }

  // ---------- Налаштування: the weekly grid ----------
  // Click toggles one hour, press-and-drag paints (the first cell decides on or off), arrows move.
  function weekGrid(ctx) {
    let cells = [...String(ctx.draft.week_mask || '').padEnd(168, '0').slice(0, 168)];
    let brush = null, focus = 0;
    const note = el('div', { class: 'sd-week-note', role: 'status' }), buttons = [];
    const grid = el('div', { class: 'sd-week', role: 'group', 'aria-label': 'Години публікації' }, el('span'),
      [0, 6, 12, 18].map(h => el('span', { class: 'sd-hour' }, pad(h))),
      DAY.map((d, day) => [el('span', { class: 'sd-day' }, d), Array.from({ length: 24 }, (_, h) => {
        const b = el('button', { type: 'button', class: 'sd-cell', 'data-i': day * 24 + h, tabindex: day + h ? -1 : 0,
          'aria-label': d + ' ' + pad(h) + ':00', title: d + ' ' + pad(h) + ':00–' + pad(h + 1) + ':00' });
        buttons.push(b);
        return b;
      })]));
    const paint = () => {
      buttons.forEach((b, i) => b.setAttribute('aria-pressed', String(cells[i] === '1')));
      const mask = cells.join('');
      const classic = !ctx.data.custom_hours && mask === ctx.saved.week_mask && ctx.saved.posting_window_start && ctx.saved.posting_window_end;
      const count = cells.filter(v => v === '1').length;
      grid.setAttribute('aria-invalid', String(!count));
      note.replaceChildren(!count ? K.note('Оберіть хоча б одну годину', 'warn')
        : K.note(classic ? 'Щодня ' + ctx.saved.posting_window_start + '–' + ctx.saved.posting_window_end : count + ' год на тиждень'));
    };
    // Keep an empty draft visible. Both saving and testing wait for a valid week.
    const commit = () => {
      paint();
      const mask = cells.join('');
      if (mask !== ctx.draft.week_mask) ctx.set('week_mask', mask);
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
      window.removeEventListener('blur', stop);
      if (grid.isConnected) commit();
    };
    grid.addEventListener('pointerdown', e => {
      const b = brush === null && e.button === 0 && e.isPrimary !== false && e.target.closest('.sd-cell');
      if (!b) return;
      if (b.hasPointerCapture?.(e.pointerId)) b.releasePointerCapture(e.pointerId);
      brush = cells[Number(b.dataset.i)] === '1' ? '0' : '1';
      rove(Number(b.dataset.i));
      put(b);
      window.addEventListener('pointerup', stop);
      window.addEventListener('pointercancel', stop);
      window.addEventListener('blur', stop);
    });
    grid.addEventListener('pointerover', e => {
      const b = brush !== null && e.isPrimary !== false && e.target.closest('.sd-cell');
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
    ctx.cleanup(stop);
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
      out.push({ from: 1, to: half, label: '1 за 2 дні' });
      if (days > half) out.push({ from: half + 1, to: days, label: '1 на день' });
    }
    out.push({ from: days + 1, to: 0, label: max + ' на день' });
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
      const range = (!s.to ? 'Від дня ' : s.to === s.from ? 'День ' : 'Дні ') + s.from + (s.to > s.from ? '–' + s.to : '');
      return box('sd-stair', box('sd-stair-area', bar), el('small', {}, range), i === at && el('small', { class: 'sd-today' }, day ? 'День ' + day : 'Зараз'));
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
      K.group('Заклик', FW.select('cta_mode', modes.map(m => [m, CTA[m] || FW.label(m, 'Інший заклик')]), ctx.draft.cta_mode,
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
        track, el('small', { title: times || null }, times || '—'));
    });
    return [box('sd-strip', box('sd-strip-row', el('span'), box('sd-scale', ['00', '06', '12', '18', '24'].map(x => el('span', {}, x))), el('span')), rows),
      !items.length && K.note(plan ? 'Немає слотів' : 'Немає запланованих'),
      overdue > 0 && K.note('Прострочено ' + overdue, 'warn'), later > 0 && K.note('+' + later + ' пізніше')];
  }

  function bio(ctx) {
    const b = ctx.data.bio || {}, a = ctx.data.account || {};
    const name = b.name || a.brand_name || '';
    const offers = (ctx.data.offers || []).filter(o => o.active !== false);
    if (!offers.length && b.offer_url) offers.push({ title: b.cta_text?.trim() || 'Перейти', url: b.offer_url });
    const links = offers.flatMap(o => {
      let url;
      try { url = new URL(o.url); } catch { return []; }
      if (url.protocol !== 'https:' || url.username || url.password) return [];
      return [el('span', { class: 'sd-bio-link', title: [o.description, url.hostname].filter(Boolean).join(' · ') },
        el('span', {}, o.title || url.hostname), o.badge && el('em', {}, o.badge))];
    });
    return box('sd-bio', el('span', { class: 'sd-bio-avatar', 'aria-hidden': 'true' }, ([...name.trim()][0] || '·').toUpperCase()),
      el('strong', { title: name }, name), el('small', { title: a.handle || null }, a.handle || ''),
      links.length ? box('sd-bio-links', links) : K.empty('Немає активних оферів'));
  }

  function offersEditor(ctx) {
    const brandId = ctx.node?.brand_id || ctx.data.account?.brand_id || '';
    if (!brandId) return null;
    const base = 'brands/' + enc(brandId) + '/offers';
    const sync = () => FW.get(base).then(r => {
      const next = r?.offers || [];
      if (ctx.panel?.dialog?.open && JSON.stringify(next) !== JSON.stringify(ctx.data.offers || [])) { ctx.data.offers = next; ctx.redraw('output'); }
    }).catch(() => {});
    if (ctx._offersNode !== ctx.node) { ctx._offersNode = ctx.node; sync(); }
    const offers = ctx.data.offers || [];
    const list = offers.length ? box('u3-offer-list', offers.map(o => box('u3-offer-row' + (o.active === false ? ' off' : ''),
      el('span', { class: 'ellipsis', title: o.url || null }, o.title || o.url || 'Офер'),
      o.badge && el('span', { class: 'sm-chip' }, o.badge),
      FW.ib('Видалити', 'trash', () => FW.send(base + '/' + enc(o.id), undefined, 'Офер видалено', 'DELETE').then(sync), 'small'))))
      : K.empty('Оферів ще немає');
    const titleIn = FW.input('title', '', { placeholder: 'Назва оферу', required: true, 'aria-label': 'Назва оферу' });
    const urlIn = FW.input('url', '', { type: 'url', placeholder: 'https://…', required: true, 'aria-label': 'Посилання' });
    const badgeIn = FW.input('badge', '', { placeholder: 'Бейдж', 'aria-label': 'Бейдж' });
    const addBtn = el('button', { type: 'submit', class: 'btn small' }, icon('plus', 14), 'Додати офер');
    const form = el('form', { class: 'stack' }, titleIn, urlIn, box('u3-deliv-row', badgeIn, addBtn));
    form.addEventListener('submit', e => {
      e.preventDefault();
      const title = titleIn.value.trim(), url = urlIn.value.trim(), badge = badgeIn.value.trim();
      if (title && url) FW.busy(addBtn, () => FW.send(base, badge ? { title, url, badge } : { title, url }, 'Офер додано')
        .then(() => { titleIn.value = urlIn.value = badgeIn.value = ''; return sync(); }));
    });
    const buildBtn = FW.btn('Оновити Bio-сторінку', () => FW.send('brands/' + enc(brandId) + '/biopage/build', {},
      r => 'Bio-сторінку оновлено (' + (r?.offers_count ?? 0) + ')'), 'refresh', 'small');
    return K.group('Офери', list, form, buildBtn);
  }

  // The test reports the account status as a code; it reads as a word here.
  const testResult = ctx => K.testResult(ctx.test?.checks ? { test: { ...ctx.test, checks: ctx.test.checks.map(c =>
    c.label === 'Статус' ? { ...c, detail: STATUS[c.detail] || FW.label(c.detail, /[а-яіїєґ]/i.test(c.detail) ? c.detail : 'Невідомо') } : c) } } : ctx);

  function output(ctx) {
    const data = ctx.test?.data;
    const plan = Array.isArray(data?.slots) ? data : null;
    return [testResult(ctx),
      K.group(plan ? 'План' : 'Розклад', plan && K.stats(K.stat('На день', plan.per_day), K.stat('Інтервал', plan.gap_days > 1 ? plan.gap_days + ' дні' : 'щодня')), strip(ctx, plan)),
      K.group('Bio', bio(ctx)), offersEditor(ctx)];
  }

  FW.registerNodeStudio('channel', {
    title: 'Канал', icon: 'calendar', input, settings, output,
    valid: ctx => /^[01]{168}$/.test(ctx.draft.week_mask) && ctx.draft.week_mask.includes('1'),
    // Limits and the call to action change nothing on the right until the next test.
    update: (ctx, key) => { if (key === 'week_mask') ctx.redraw('output'); }
  });
})();
