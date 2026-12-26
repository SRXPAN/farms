'use strict';
// Node Studio of a publishing channel: delivery & proxy, weekly hour grid, Ramp-Up stairs,
// planned slots and Bio & offers editor.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const WD = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'нд'], DAY = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Нд'];
  const STATUS = { ACTIVE: 'Активний', WARMING_UP: 'Прогрів', COOLDOWN: 'Пауза захисту', NEW: 'Новий', NEEDS_HUMAN: 'Потрібна дія' };
  const CTA = { bio_link: 'Посилання в біо', dm_keyword: 'Ключове слово в повідомленні', search_phrase: 'Пошукова фраза',
    pinned_comment: 'Закріплений коментар', link_sticker: 'Стікер-посилання', none: 'Без заклику' };
  const PRESETS = [['Будні 9–21', 5, 9, 21], ['Вечір 18–23', 7, 18, 23], ['Щодня 9–21', 7, 9, 21]];
  const DEFAULT_PKG = { tiktok: 'com.zhiliaoapp.musically', youtube: 'com.google.android.youtube', instagram: 'com.instagram.android' };
  const KEY_RE = /^PROXY_[A-Z0-9_]{1,80}$/, enc = encodeURIComponent, pad = n => String(n).padStart(2, '0');
  const tag = (text, title, glyph) => el('span', { class: 'sd-tag', title: title || null }, glyph && icon(glyph, 14), text);

  const formats = new Map();
  const zoneOf = tz => { try { new Intl.DateTimeFormat('en-CA', { timeZone: tz || 'UTC' }); return tz || 'UTC'; } catch { return 'UTC'; } };
  const weekday = key => (new Date(key + 'T00:00:00Z').getUTCDay() + 6) % 7;
  const dayAfter = (key, n) => new Date(Date.parse(key + 'T00:00:00Z') + n * 864e5).toISOString().slice(0, 10);
  const clock = t => pad(t.h) + ':' + pad(t.m);
  function local(value, tz) {
    const at = new Date(value);
    if (!value || isNaN(at)) return null;
    if (!formats.has(tz)) formats.set(tz, new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }));
    const p = Object.fromEntries(formats.get(tz).formatToParts(at).map(x => [x.type, x.value]));
    const key = p.year + '-' + p.month + '-' + p.day;
    return { key, wd: weekday(key), h: Number(p.hour) % 24, m: Number(p.minute) };
  }
  const upcoming = (id, days = 7) => (D.publications || [])
    .filter(p => p.account_id === id && (p.status === 'PUBLISHING' || p.status === 'SCHEDULED' && Date.parse(p.scheduled_at) <= Date.now() + days * 864e5))
    .sort((a, b) => Date.parse(a.scheduled_at) - Date.parse(b.scheduled_at));
  const videoTitle = p => { const v = (D.variants || []).find(x => x.id === p.variant_id); return v ? FW.videoName(v) : 'Відео'; };

  function isLoginNeeded(a, full = {}) {
    const mode = a.publish_mode || full.publish_mode || 'manual_outbox', sess = a.session_status || full.session_status || '', st = a.status || full.account_status || '';
    const authFlag = ['NEEDS_LOGIN', 'EXPIRED', 'ACTION_REQUIRED'].includes(sess) || ['NEEDS_LOGIN', 'ACTION_REQUIRED'].includes(st);
    const pubFlag = (D.publications || []).some(p => p.account_id === a.id && p.status === 'ACTION_REQUIRED' && (!p.error_code || ['NEEDS_LOGIN', 'CAPTCHA'].includes(p.error_code)));
    return authFlag || pubFlag || (['camoufox', 'adb_android'].includes(mode) && Boolean(sess) && !['ACTIVE', 'VALID', 'PAUSED'].includes(sess));
  }
  const statusPill = (a, full) => isLoginNeeded(a, full) ? FW.pill('Потрібен вхід', 'warn') : FW.pill(STATUS[a.status] || FW.label(a.status, '—'), FW.tone(a.status));

  // ---------- Вхід ----------
  function manualPicker(ctx) {
    if (!ctx.target.manual) return null;
    const accounts = (D.accounts || []).filter(a => a.publish_mode === 'manual_outbox' && a.account_status !== 'BANNED' && FW.inBrand(a.brand_id));
    if (accounts.length < 2 || !accounts.some(a => a.id === ctx.target.id)) return null;
    const choices = accounts.map(a => [a.id, [a.handle, FW.label(a.platform, 'Канал'), a.brand_name || FW.brandName(a.brand_id)].filter(Boolean).join(' · ')]);
    const picker = FW.select(null, choices, ctx.target.id, { 'aria-label': 'Канал для ручної публікації' });
    picker.onchange = () => { const id = picker.value; picker.value = ctx.target.id; if (id !== ctx.target.id) FW.openNodeStudio({ type: 'channel', id, manual: true }); };
    return K.group('Ручна публікація', picker);
  }

  function proxyChoices(a, devs) {
    const map = new Map();
    for (const d of devs) if (d.proxy_env_key) map.set(d.proxy_env_key, d.proxy_env_key + (d.label ? ' · ' + d.label : ''));
    for (const x of (D.accounts || [])) if (x.proxy_env_key && !map.has(x.proxy_env_key)) map.set(x.proxy_env_key, x.proxy_env_key);
    if (a.proxy_env_key && !map.has(a.proxy_env_key)) map.set(a.proxy_env_key, a.proxy_env_key);
    // Burned and disabled keys stay visible but marked: the server refuses them for another channel.
    for (const p of (D.missions?.proxies || [])) {
      if (p.status !== 'active') map.set(p.env_key, p.env_key + (p.status === 'burned' ? ' · спалений' : ' · вимкнено'));
      else if (p.configured && !map.has(p.env_key)) map.set(p.env_key, p.env_key);
    }
    return [['', 'Без проксі'], ...[...map.entries()].sort((x, y) => x[0].localeCompare(y[0])), ['__custom__', 'Інший ключ…']];
  }

  function delivery(ctx, a) {
    if (!a.id) return null;
    if (!D.devices?.devices && !ctx._devsLoading) {
      ctx._devsLoading = true;
      FW.load('devices').then(() => { ctx._devsLoading = false; if (ctx.panel.dialog.open) ctx.redraw('input'); }).catch(() => { ctx._devsLoading = false; });
    }
    const full = (D.accounts || []).find(x => x.id === a.id) || {}, devs = D.devices?.devices || [], plat = a.platform || 'youtube';
    const allowed = ['manual_outbox', ...(['youtube', 'tiktok'].includes(plat) ? ['camoufox'] : []),
      ...(['youtube', 'tiktok', 'instagram'].includes(plat) && (devs.length || a.publish_mode === 'adb_android') ? ['adb_android'] : []),
      ...(['instagram', 'threads'].includes(plat) ? ['official_api'] : [])];
    const visList = ['tiktok', 'instagram'].includes(plat) ? ['private', 'draft', 'public'] : ['private', 'unlisted', 'public'];
    const init = {
      publish_mode: allowed.includes(a.publish_mode) ? a.publish_mode : 'manual_outbox',
      default_visibility: visList.includes(a.default_visibility) ? a.default_visibility : 'private',
      proxy_env_key: a.proxy_env_key || '', device_id: a.device_id || full.device_id || '',
      app_package: a.app_package || full.app_package || DEFAULT_PKG[plat] || ''
    };
    const modeSel = FW.select('publish_mode', allowed.map(m => [m, FW.label(m, m)]), init.publish_mode, { 'aria-label': 'Режим доставки' });
    const visSel = FW.select('default_visibility', visList.map(v => [v, FW.label(v, v)]), init.default_visibility, { 'aria-label': 'Видимість' });
    const pChoices = proxyChoices(a, devs);
    const proxySel = FW.select('proxy_select', pChoices, pChoices.some(([k]) => k === init.proxy_env_key) ? init.proxy_env_key : '', { 'aria-label': 'sing-box Проксі' });
    const keyInput = FW.input('proxy_env_key', init.proxy_env_key, { placeholder: 'PROXY_…', maxlength: 86, 'aria-label': 'Ключ проксі' });
    const devOpts = [['', devs.length ? 'Оберіть телефон' : 'Немає телефонів'], ...devs.map(d => [d.id, (d.label || d.model || d.serial) + ' · ' + FW.label(d.status)])];
    const devSel = FW.select('device_id', devOpts, devOpts.some(([id]) => id === init.device_id) ? init.device_id : '', { 'aria-label': 'ADB телефон' });
    const pkgInput = FW.input('app_package', init.app_package, { placeholder: DEFAULT_PKG[plat] || 'com.app', maxlength: 120, 'aria-label': 'Android пакет' });
    const proxyWrap = box('u3-deliv-field', FW.field('Проксі', proxySel), keyInput);
    const adbWrap = box('u3-deliv-field', FW.field('Телефон', devSel), FW.field('Додаток на телефоні', pkgInput));
    const noteEl = K.note('', 'warn');
    const readDeliv = () => {
      const m = modeSel.value;
      return { publish_mode: m, default_visibility: m === 'manual_outbox' ? 'private' : m === 'official_api' ? 'public' : visSel.value,
        proxy_env_key: m === 'camoufox' ? (proxySel.value === '__custom__' ? keyInput.value.trim() : proxySel.value) : '',
        device_id: m === 'adb_android' ? devSel.value : '', app_package: m === 'adb_android' ? (pkgInput.value.trim() || DEFAULT_PKG[plat] || '') : '' };
    };
    const sync = (fromUser = false) => {
      const m = modeSel.value;
      proxyWrap.hidden = m !== 'camoufox'; keyInput.hidden = proxySel.value !== '__custom__'; adbWrap.hidden = m !== 'adb_android';
      visSel.disabled = m === 'manual_outbox' || m === 'official_api';
      if (m === 'manual_outbox') visSel.value = 'private'; else if (m === 'official_api') visSel.value = 'public';
      const cur = readDeliv();
      const err = m === 'camoufox' && cur.proxy_env_key && !KEY_RE.test(cur.proxy_env_key) ? 'Ключ має бути у форматі PROXY_…'
        : m === 'adb_android' && !cur.device_id ? 'Оберіть ADB телефон' : '';
      noteEl.textContent = err; noteEl.hidden = !err; ctx._delivValid = !err;
      if (fromUser) ctx.markExtraDirty?.(JSON.stringify(cur) !== JSON.stringify(init));
    };
    modeSel.onchange = () => sync(true); visSel.onchange = () => sync(true);
    proxySel.onchange = () => { if (proxySel.value === '__custom__') keyInput.value = ''; sync(true); };
    keyInput.oninput = () => sync(true); devSel.onchange = () => sync(true); pkgInput.oninput = () => sync(true);
    sync(false);
    ctx.onExtraSave?.(async () => {
      const next = readDeliv();
      if (JSON.stringify(next) === JSON.stringify(init)) return;
      await FW.send('accounts/' + enc(a.id) + '/publisher', next, null);
      Object.assign(init, next);
    });
    ctx.onExtraReset?.(() => {
      modeSel.value = init.publish_mode; visSel.value = init.default_visibility;
      proxySel.value = pChoices.some(([k]) => k === init.proxy_env_key) ? init.proxy_env_key : '';
      keyInput.value = init.proxy_env_key; devSel.value = init.device_id; pkgInput.value = init.app_package; sync(false);
    });
    const ipBadge = el('span', { class: 'u3-ip-result' }), loginNeeded = isLoginNeeded(a, full);
    const sessPill = ['camoufox', 'adb_android'].includes(init.publish_mode)
      && (loginNeeded ? FW.pill('Потрібен вхід', 'warn') : FW.pill(FW.label(a.session_status, 'Невідомо'), FW.tone(a.session_status)));
    const loginBtn = init.publish_mode === 'camoufox' && FW.btn('Увійти в браузері', async () => {
      await FW.send('accounts/' + enc(a.id) + '/login', {}, 'Увійдіть у вікні браузера'); await ctx.reload();
    }, 'signIn', 'small ghost');
    const proxyBtn = init.proxy_env_key && FW.btn('Тест IP', async () => {
      try {
        const resp = await fetch('/api/channels/' + enc(a.id) + '/test-proxy', { method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, mode: 'same-origin', body: '{}' });
        const res = await resp.json().catch(() => null);
        if (!resp.ok || !res) throw Error(res?.error || 'Помилка перевірки проксі');
        const msg = res.detail || (res.ok ? 'OK' : 'Помилка проксі');
        ipBadge.replaceChildren(FW.pill(msg, res.ok ? 'ok' : 'bad')); FW.toast(msg, res.ok ? 'ok' : 'bad');
      } catch (err) { ipBadge.replaceChildren(FW.pill(FW.errorText(err), 'bad')); throw err; }
    }, 'refresh', 'small ghost');
    const group = K.group('Як публікувати', box('u3-deliv-row', modeSel, visSel), proxyWrap, adbWrap, noteEl,
      (sessPill || loginBtn || proxyBtn) && box('u3-deliv-row', sessPill, loginBtn, proxyBtn, ipBadge));
    FW.enhanceSelects?.(group);
    return group;
  }

  // Passport, mission and campaign (passport_card.js). One card per studio: redraws keep its open form.
  function passport(ctx, id) {
    if (!id || !FW.passportCard) return null;
    if (ctx._passport?.dataset.channel !== id) ctx._passport = FW.passportCard(id, { onChange: () => { if (!ctx.dirty) ctx.reload(); } });
    else ctx._passport.refresh();
    return ctx._passport;
  }

  function input(ctx) {
    const a = ctx.data.account || {}, full = (D.accounts || []).find(x => x.id === a.id) || {}, tz = zoneOf(ctx.data.timezone), posts = upcoming(a.id);
    return [
      manualPicker(ctx),
      box('sd-head', el('span', { class: 'sd-head-icon', title: FW.label(a.platform, 'Канал') }, icon(a.platform || 'channels', 20)),
        box('sd-head-text', el('strong', {}, a.handle || 'Канал'), el('small', {}, a.brand_name || '')), (!FW.expert() || isLoginNeeded(a, full)) && statusPill(a, full)),
      box('sd-tags', tag(tz, 'Часовий пояс', 'calendar'), ctx.target.manual && tag('Вручну', 'Ручна публікація', 'inbox')),
      FW.expert() && passport(ctx, a.id),
      delivery(ctx, a),
      !FW.expert() && K.more(ctx, 'Паспорт і завдання', passport(ctx, a.id)),
      K.group('Найближчі публікації', posts.length ? el('ul', { class: 'sd-next' }, posts.slice(0, 12).map(p => {
        const t = local(p.scheduled_at, tz), title = videoTitle(p);
        return el('li', { class: p.status === 'PUBLISHING' ? 'live' : null, title }, el('b', {}, t ? WD[t.wd] + ' ' + clock(t) : '—'), el('span', { class: 'ellipsis' }, title));
      })) : K.empty('На найближчі 7 днів публікацій немає'))
    ];
  }

  // ---------- Налаштування: the weekly grid & Ramp-Up stairs ----------
  function weekGrid(ctx) {
    let cells = [...String(ctx.draft.week_mask || '').padEnd(168, '0').slice(0, 168)], brush = null, focus = 0;
    const note = el('div', { class: 'sd-week-note', role: 'status' }), buttons = [];
    const grid = el('div', { class: 'sd-week', role: 'group', 'aria-label': 'Години публікації' }, el('span'),
      [0, 6, 12, 18].map(h => el('span', { class: 'sd-hour' }, pad(h))),
      DAY.map((d, day) => [el('span', { class: 'sd-day' }, d), Array.from({ length: 24 }, (_, h) => {
        const b = el('button', { type: 'button', class: 'sd-cell', 'data-i': day * 24 + h, tabindex: day + h ? -1 : 0,
          'aria-label': d + ' ' + pad(h) + ':00', title: d + ' ' + pad(h) + ':00–' + pad(h + 1) + ':00' });
        buttons.push(b); return b;
      })]));
    const paint = () => {
      buttons.forEach((b, i) => b.setAttribute('aria-pressed', String(cells[i] === '1')));
      const mask = cells.join(''), count = cells.filter(v => v === '1').length;
      const classic = !ctx.data.custom_hours && mask === ctx.saved.week_mask && ctx.saved.posting_window_start && ctx.saved.posting_window_end;
      grid.setAttribute('aria-invalid', String(!count));
      note.replaceChildren(!count ? K.note('Оберіть хоча б одну годину', 'warn')
        : K.note(classic ? 'Щодня ' + ctx.saved.posting_window_start + '–' + ctx.saved.posting_window_end : count + ' год на тиждень'));
    };
    const commit = () => { paint(); const mask = cells.join(''); if (mask !== ctx.draft.week_mask) ctx.set('week_mask', mask); };
    const rove = (i, move) => { buttons[focus].tabIndex = -1; focus = i; buttons[i].tabIndex = 0; if (move) buttons[i].focus(); };
    const put = b => { const i = Number(b.dataset.i); cells[i] = brush; b.setAttribute('aria-pressed', String(brush === '1')); };
    const stop = () => {
      if (brush === null) return;
      brush = null;
      window.removeEventListener('pointerup', stop); window.removeEventListener('pointercancel', stop); window.removeEventListener('blur', stop);
      if (grid.isConnected) commit();
    };
    grid.addEventListener('pointerdown', e => {
      const b = brush === null && e.button === 0 && e.isPrimary !== false && e.target.closest('.sd-cell');
      if (!b) return;
      if (b.hasPointerCapture?.(e.pointerId)) b.releasePointerCapture(e.pointerId);
      brush = cells[Number(b.dataset.i)] === '1' ? '0' : '1'; rove(Number(b.dataset.i)); put(b);
      window.addEventListener('pointerup', stop); window.addEventListener('pointercancel', stop); window.addEventListener('blur', stop);
    });
    grid.addEventListener('pointerover', e => { const b = brush !== null && e.isPrimary !== false && e.target.closest('.sd-cell'); if (b) put(b); });
    grid.addEventListener('click', e => {
      const b = e.target.closest('.sd-cell');
      if (!b || e.detail !== 0) return;
      const i = Number(b.dataset.i); cells[i] = cells[i] === '1' ? '0' : '1'; commit();
    });
    grid.addEventListener('keydown', e => {
      const b = e.target.closest('.sd-cell'); if (!b) return;
      const i = Number(b.dataset.i), row = i - i % 24;
      const to = { ArrowLeft: Math.max(row, i - 1), ArrowRight: Math.min(row + 23, i + 1), ArrowUp: i >= 24 ? i - 24 : i,
        ArrowDown: i < 144 ? i + 24 : i, Home: row, End: row + 23 }[e.key];
      if (to === undefined) return;
      e.preventDefault(); rove(to, true);
    });
    ctx.cleanup(stop);
    const fill = (days, from, to) => { cells = Array.from({ length: 168 }, (_, i) => i < days * 24 && i % 24 >= from && i % 24 < to ? '1' : '0'); commit(); };
    paint();
    return [grid, box('sd-presets', PRESETS.map(([title, days, from, to]) => FW.btn(title, () => fill(days, from, to), null, 'ghost small')),
      FW.btn('Очистити', () => fill(0, 0, 0), null, 'ghost small')), note];
  }

  function steps(days, max) {
    const half = Math.max(1, Math.floor(days / 2)), out = [];
    if (days > 0) { out.push({ from: 1, to: half, label: '1 за 2 дні' }); if (days > half) out.push({ from: half + 1, to: days, label: '1 на день' }); }
    out.push({ from: days + 1, to: 0, label: max + ' на день' });
    return out;
  }
  function stairs(ctx) {
    const list = steps(Number(ctx.draft.warmup_days) || 0, Number(ctx.draft.max_posts_per_day) || 1), r = ctx.data.ramp || {};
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
    const paintRamp = () => { const bars = stairs(ctx); ramp.style.setProperty('--n', bars.length); ramp.replaceChildren(...bars); };
    paintRamp();
    const modes = caps.cta_modes || Object.keys(CTA);
    return [
      FW.quotaSettings(ctx, paintRamp),
      K.group('Години', weekGrid(ctx)),
      K.more(ctx, 'Більше налаштувань', K.group('Плавний старт', K.slider({ label: 'Днів прогріву', value: ctx.draft.warmup_days, min: 0, max: caps.max_warmup_days || 30,
        format: v => v ? v + ' дн.' : 'Без прогріву', onInput: v => { ctx.set('warmup_days', v); paintRamp(); } }), ramp),
      K.group('Заклик', FW.select('cta_mode', modes.map(m => [m, CTA[m] || FW.label(m, 'Інший заклик')]), ctx.draft.cta_mode,
        { 'aria-label': 'Заклик', onchange: e => ctx.set('cta_mode', e.target.value) })))
    ];
  }

  // ---------- Результат ----------
  function strip(ctx, plan) {
    const tz = zoneOf(ctx.data.timezone), today = local(new Date(), tz);
    const items = plan ? plan.slots.map(at => ({ at, live: false })) : upcoming(ctx.data.account?.id).map(p => ({ at: p.scheduled_at, live: p.status === 'PUBLISHING' }));
    const keys = Array.from({ length: 7 }, (_, n) => dayAfter(today.key, n)), byDay = new Map(keys.map(k => [k, []]));
    let later = 0, overdue = 0;
    for (const it of items) {
      const t = local(it.at, tz);
      if (!t) continue;
      if (byDay.has(t.key)) byDay.get(t.key).push({ ...it, t }); else if (t.key < today.key) overdue++; else later++;
    }
    const mask = String(ctx.draft.week_mask || '');
    const rows = keys.map((key, n) => {
      const wd = weekday(key), track = box('sd-track');
      for (let h = 0; h < 24;) {
        if (mask[wd * 24 + h] !== '1') { h++; continue; }
        let end = h; while (end < 24 && mask[wd * 24 + end] === '1') end++;
        const seg = el('i', { class: 'sd-open' }); seg.style.left = h / 24 * 100 + '%'; seg.style.width = (end - h) / 24 * 100 + '%';
        track.append(seg); h = end;
      }
      const list = byDay.get(key).sort((a, b) => a.t.h * 60 + a.t.m - b.t.h * 60 - b.t.m);
      for (const s of list) {
        const dot = el('b', { class: 'sd-dot' + (s.live ? ' live' : ''), title: clock(s.t) });
        dot.style.left = (s.t.h + s.t.m / 60) / 24 * 100 + '%'; track.append(dot);
      }
      const times = list.map(s => clock(s.t)).join(' · ');
      return box('sd-strip-row' + (n === 0 ? ' today' : ''), el('span', { class: 'sd-strip-day' }, WD[wd] + ' ' + Number(key.slice(8))), track, el('small', { title: times || null }, times || '—'));
    });
    return [box('sd-strip', box('sd-strip-row', el('span'), box('sd-scale', ['00', '06', '12', '18', '24'].map(x => el('span', {}, x))), el('span')), rows),
      !items.length && K.note(plan ? 'Немає слотів' : 'Немає запланованих'), overdue > 0 && K.note('Прострочено ' + overdue, 'warn'), later > 0 && K.note('+' + later + ' пізніше')];
  }

  function bio(ctx) {
    const b = ctx.data.bio || {}, a = ctx.data.account || {}, name = b.name || a.brand_name || '';
    const offers = (ctx.data.offers || []).filter(o => o.active !== false);
    if (!offers.length && b.offer_url) offers.push({ title: b.cta_text?.trim() || 'Перейти', url: b.offer_url });
    const links = offers.flatMap(o => {
      let url; try { url = new URL(o.url); } catch { return []; }
      if (url.protocol !== 'https:' || url.username || url.password) return [];
      return [el('span', { class: 'sd-bio-link', title: [o.description, url.hostname].filter(Boolean).join(' · ') }, el('span', {}, o.title || url.hostname), o.badge && el('em', {}, o.badge))];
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
      el('span', { class: 'ellipsis', title: o.url || null }, o.title || o.url || 'Офер'), o.badge && el('span', { class: 'sd-tag' }, o.badge),
      FW.ib('Видалити', 'trash', () => FW.send(base + '/' + enc(o.id), undefined, 'Офер видалено', 'DELETE').then(() => {
        ctx.data.offers = (ctx.data.offers || []).filter(x => x.id !== o.id); ctx.redraw('output'); return sync();
      }), 'small')))) : K.empty('Оферів ще немає');
    const titleIn = FW.input('title', '', { placeholder: 'Назва оферу', required: true, maxlength: 80, 'aria-label': 'Назва оферу' });
    const urlIn = FW.input('url', '', { type: 'url', placeholder: 'https://…', required: true, 'aria-label': 'Посилання' });
    const ctaIn = FW.input('cta', '', { placeholder: 'Текст CTA', maxlength: 32, 'aria-label': 'Текст CTA' });
    const submitBtn = el('button', { type: 'submit', class: 'btn' }, 'Додати');
    const form = el('form', { class: 'u3-offer-form', hidden: true }, titleIn, urlIn, ctaIn,
      box('u3-deliv-row', submitBtn, FW.btn('Скасувати', () => { form.hidden = true; }, null, 'ghost')));
    form.addEventListener('submit', e => {
      e.preventDefault();
      const title = titleIn.value.trim(), url = urlIn.value.trim(), badge = ctaIn.value.trim();
      if (!title || !url) return;
      FW.busy(submitBtn, () => FW.send(base, badge ? { title, url, badge, active: true } : { title, url, active: true }, 'Офер додано')
        .then(created => {
          titleIn.value = urlIn.value = ctaIn.value = ''; form.hidden = true;
          if (created?.id) ctx.data.offers = [...(ctx.data.offers || []), created];
          ctx.redraw('output'); return sync();
        }));
    });
    const addBtn = FW.btn('Додати офер', () => { form.hidden = !form.hidden; if (!form.hidden) titleIn.focus(); }, 'plus', 'small');
    const buildBtn = FW.btn('Оновити Bio', () => FW.send('brands/' + enc(brandId) + '/biopage/build', {},
      r => 'Bio-сторінку оновлено (' + (r?.offers_count ?? 0) + ')'), 'refresh', 'small ghost');
    const accId = ctx.data.account?.id || '';
    const attrLabels = { tracking_url: 'трекер', variant_id: 'UTM ролика', brand_offer: 'UTM оферу' };
    const chStatus = el('small', { class: 'sd-bio-status', role: 'status' }, '');
    const chBuildBtn = accId && FW.btn('BioPage каналу', () => FW.send('channels/' + enc(accId) + '/biopage/build', {},
      r => {
        const msg = 'Оферів: ' + (r?.offers_count ?? 0) + ' · ' + (attrLabels[r?.attr_source] || 'UTM');
        chStatus.textContent = msg;
        return 'BioPage каналу: ' + msg;
      }), 'refresh', 'small ghost');
    return box('stack', list, box('u3-deliv-row', addBtn, buildBtn),
      chBuildBtn && box('sd-bio-attr', chBuildBtn, chStatus), form);
  }

  const testResult = ctx => {
    if (!ctx.test?.checks) return K.testResult(ctx);
    const a = ctx.data.account || {}, full = (D.accounts || []).find(x => x.id === a.id) || {}, loginNeeded = isLoginNeeded(a, full);
    return K.testResult({ test: { ...ctx.test, checks: ctx.test.checks.map(c => c.label !== 'Статус' ? c : {
      ...c, ok: loginNeeded ? false : c.ok,
      detail: loginNeeded ? 'Потрібен вхід' : STATUS[c.detail] || FW.label(c.detail, /[а-яіїєґ]/i.test(c.detail) ? c.detail : 'Невідомо')
    }) } });
  };

  function output(ctx) {
    const data = ctx.test?.data, plan = Array.isArray(data?.slots) ? data : null;
    return [testResult(ctx),
      K.group(plan ? 'План' : 'Розклад', plan && K.stats(K.stat('На день', plan.per_day), K.stat('Інтервал', plan.gap_days > 1 ? plan.gap_days + ' дні' : 'щодня')), strip(ctx, plan)),
      K.group('Сторінка з посиланнями', bio(ctx), offersEditor(ctx))];
  }

  FW.registerNodeStudio('channel', {
    title: 'Канал', icon: 'calendar', input, settings, output,
    valid: ctx => /^[01]{168}$/.test(ctx.draft.week_mask) && ctx.draft.week_mask.includes('1') && ctx._delivValid !== false,
    update: (ctx, key) => { if (key === 'week_mask') ctx.redraw('output'); }
  });
})();
