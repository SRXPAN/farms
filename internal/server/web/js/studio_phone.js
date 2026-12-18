'use strict';
// Node Studio of a physical Android phone: the channels it serves, its name, geo and proxy route,
// then the last screen beside battery and temperature against the safety limits, and the sing-box hop.
(() => {
  const { el, box, icon, svg } = FW;
  const K = FW.studioKit;
  const routes = new WeakMap();
  const tag = (text, title, glyph) => el('span', { class: 'sd-tag', title: title || null }, glyph && icon(glyph, 14), text);
  const cut = (text, n) => text.length > n ? text.slice(0, n - 1) + '…' : text;
  // The node test is an ADB scan: its data is the refreshed device row.
  const deviceOf = ctx => ctx.test?.data?.id ? ctx.test.data : ctx.data.device || {};

  // ---------- Вхід ----------
  function chip(ctx, a) {
    const open = async () => {
      if (ctx.dirty && !await FW.confirm('Закрити без збереження?', '', 'Закрити', true)) return;
      ctx.dirty = false;
      FW.openNodeStudio({ type: 'channel', id: a.account_id });
    };
    return el('button', { type: 'button', class: 'sd-chip', title: 'Відкрити канал', onclick: open },
      icon(a.platform, 16), el('strong', { class: 'ellipsis' }, a.handle || a.account_id), el('small', { class: 'ellipsis' }, a.brand_name || ''));
  }

  function input(ctx) {
    const d = ctx.data.device || {}, accounts = ctx.data.accounts || [];
    return [
      box('sd-head', el('span', { class: 'sd-head-icon' }, icon('phone', 20)),
        box('sd-head-text', el('strong', { class: 'ellipsis' }, d.label || d.model || 'Телефон'), el('small', { class: 'ellipsis' }, d.geo_tag || '')),
        FW.pill(FW.label(d.status, '—'), FW.tone(d.status))),
      box('sd-tags', d.model && tag(d.model, 'Модель'), d.android_version && tag('Android ' + d.android_version),
        d.serial && tag('#' + String(d.serial).slice(-4), d.serial), d.last_seen_at && tag(FW.when(d.last_seen_at), 'На зв’язку', 'refresh')),
      d.last_error && el('small', { class: 'ns-note bad ellipsis', title: FW.human(d.last_error) }, FW.human(d.last_error)),
      K.group('Канали', accounts.length ? box('sd-chips', accounts.map(a => chip(ctx, a))) : K.empty('Немає каналів'))
    ];
  }

  // ---------- Налаштування ----------
  // A proxy action reloads the node; settings typed but not saved yet survive it.
  async function reloadKeep(ctx) {
    const keep = ctx.changes();
    await ctx.reload();
    if (!Object.keys(keep).length || !ctx.node) return;
    for (const [k, v] of Object.entries(keep)) ctx.set(k, v);
    ctx.redraw('settings');
  }

  function settings(ctx) {
    const s = ctx.draft, saved = ctx.saved, d = ctx.data.device || {};
    const text = (key, label, attrs = {}) => FW.field(label, FW.input(key, s[key] ?? '', { autocomplete: 'off', spellcheck: 'false', ...attrs,
      oninput: e => ctx.set(key, e.target.value.trim()) }));
    const host = FW.input('wifi_proxy_host', s.wifi_proxy_host || '', { autocomplete: 'off', spellcheck: 'false', placeholder: '192.168.1.10',
      oninput: e => ctx.set('wifi_proxy_host', e.target.value.trim()) });
    const port = FW.input('wifi_proxy_port', s.wifi_proxy_port || '', { type: 'number', min: 0, max: 65535, step: 1, inputmode: 'numeric',
      placeholder: '10808', 'aria-label': 'Порт', oninput: e => ctx.set('wifi_proxy_port', Math.max(0, Math.min(65535, Math.trunc(Number(e.target.value) || 0)))) });
    const wifi = FW.field('Wi-Fi проксі', host);
    const pair = box('sd-hostport');
    host.replaceWith(pair);
    pair.append(host, port);

    const keyless = !saved.proxy_env_key, hostless = !saved.wifi_proxy_host || !(saved.wifi_proxy_port > 0), busy = d.status === 'BUSY';
    const route = async action => {
      await FW.send('devices/' + encodeURIComponent(ctx.target.id) + '/proxy', { action }, 'Готово');
      FW.refresh?.().catch(() => {});
      await reloadKeep(ctx);
    };
    const why = keyless ? 'Спершу збережіть ключ проксі' : hostless ? 'Спершу збережіть Wi-Fi проксі' : busy ? 'Телефон зайнятий' : null;
    return [
      K.group('Телефон', text('label', 'Назва', { placeholder: 'Pixel-US-1', maxlength: 64 }), text('geo_tag', 'Гео', { placeholder: 'US-NY', maxlength: 32 })),
      K.group('Проксі', text('proxy_env_key', 'Ключ проксі', { placeholder: 'PROXY_US_1', maxlength: 64 }), wifi, box('sd-actions',
        FW.btn('Увімкнути проксі', () => route('apply'), 'chain', '', { disabled: Boolean(why), title: why }),
        FW.btn('Вимкнути проксі', () => route('clear'), 'close', 'ghost', { disabled: busy, title: busy ? 'Телефон зайнятий' : null })))
    ];
  }

  // ---------- Результат ----------
  // A vertical bar: value on top, fill in the tone of its zone, the safety limit as a line.
  function gauge(label, value, min, max, format, toneOf, limit, unit) {
    const v = value == null || value === '' ? NaN : Number(value), known = Number.isFinite(v);
    const pos = x => Math.max(0, Math.min(100, (x - min) / (max - min) * 100));
    const track = box('sd-gauge-track');
    if (known) {
      const fill = el('i', { class: 'sd-gauge-fill ' + toneOf(v) });
      fill.style.height = pos(v) + '%';
      track.append(fill);
    }
    if (limit != null) {
      const line = el('i', { class: 'sd-gauge-limit', title: 'Межа ' + limit + unit }, el('small', {}, limit + unit));
      line.style.bottom = pos(limit) + '%';
      track.append(line);
    }
    return box('sd-gauge', el('b', { class: known ? toneOf(v) : null }, known ? format(v) : '—'), track, el('small', {}, label));
  }

  function phone(ctx, d) {
    const src = ctx.data.screenshot;
    const screen = src ? el('img', { src: src + '?t=' + encodeURIComponent(d.updated_at || ''), alt: 'Екран телефону', decoding: 'async' })
      : box('sd-screen-empty', icon('image', 20), el('span', {}, 'Немає знімка'));
    return box('sd-phone', box('sd-screen', screen), el('i', { class: 'sd-notch', 'aria-hidden': 'true' }));
  }

  // Телефон → ПК (Wi-Fi proxy) → upstream → geo. Draft values, so typing previews at once.
  function paintRoute(ctx, host) {
    const s = ctx.draft, p = ctx.data.proxy || {}, d = ctx.data.device || {};
    const running = Boolean(p.gateway?.running);
    const hostPort = s.wifi_proxy_host ? s.wifi_proxy_host + (s.wifi_proxy_port > 0 ? ':' + s.wifi_proxy_port : '') : '';
    const sameKey = (s.proxy_env_key || '') === (ctx.saved.proxy_env_key || '');
    const upstream = sameKey && p.upstream ? p.upstream.replace(/^[a-z][a-z0-9+.-]*:\/\//i, '').replace(/^.*@/, '') : '';
    const hops = [['Телефон', s.label || d.model || '—'], ['ПК', hostPort || '—'],
      ['Проксі', upstream || s.proxy_env_key || 'Напряму', sameKey && p.upstream], ['Гео', s.geo_tag || '—']];
    const wires = [hostPort ? 'set' : '', running && hostPort ? 'on' : '', s.proxy_env_key ? 'set' : ''];
    const W = [76, 132, 124, 60], GAP = 20, H = 48, Y = 2;
    const parts = [];
    let x = 0;
    hops.forEach(([kind, value, full], i) => {
      const w = W[i], on = wires[1] === 'on' && (i === 1 || i === 2);
      parts.push(svg('g', { class: 'sd-hop' + (on ? ' on' : '') }, svg('title', {}, kind + ': ' + (full || value)),
        svg('rect', { x: x + .5, y: Y + .5, width: w - 1, height: H - 1, rx: 8 }),
        svg('text', { x: x + w / 2, y: Y + 19, class: 'k' }, kind),
        svg('text', { x: x + w / 2, y: Y + 36, class: 'v' }, cut(String(value), Math.floor((w - 12) / 6)))));
      if (i < hops.length - 1) {
        const a = x + w + 3, b = x + w + GAP - 3, y = Y + H / 2;
        parts.push(svg('g', { class: ('sd-link ' + wires[i]).trim() }, svg('path', { d: `M${a} ${y}H${b - 5}` }),
          svg('path', { class: 'tip', d: `M${b - 6} ${y - 4}L${b} ${y}L${b - 6} ${y + 4}Z` })));
      }
      x += w + GAP;
    });
    const total = W.reduce((sum, w) => sum + w, 0) + GAP * (W.length - 1);
    host.replaceChildren(svg('svg', { viewBox: `0 0 ${total} ${H + Y * 2}`, class: 'sd-route-svg', role: 'img',
      'aria-label': hops.map(([kind, value]) => kind + ' ' + value).join(' → ') }, ...parts),
    FW.pill(running ? 'sing-box працює' : 'sing-box вимкнено', running ? 'ok' : '', { title: 'Маршрутів: ' + (p.gateway?.routes ?? 0) }));
  }

  function output(ctx) {
    const d = deviceOf(ctx), caps = ctx.caps;
    const minBattery = caps.min_battery_pct ?? 15, maxTemp = caps.max_temp_c ?? 43;
    const route = box('sd-route');
    routes.set(ctx, route);
    paintRoute(ctx, route);
    return [K.testResult(ctx),
      box('sd-phone-row', phone(ctx, d),
        gauge('Батарея', d.battery_pct, 0, 100, v => Math.round(v) + '%', v => v < minBattery ? 'bad' : v < 30 ? 'warn' : 'ok', minBattery, '%'),
        gauge('Темп.', d.temperature_c, 20, 50, v => v.toFixed(1) + '°', v => v > maxTemp ? 'bad' : 'ok', maxTemp, '°')),
      K.group('Маршрут', route)];
  }

  FW.registerNodeStudio('phone', {
    title: 'Телефон', icon: 'phone', input, settings, output,
    // Every phone setting shows only in the route: patch it instead of reloading the screenshot.
    update: ctx => {
      const host = routes.get(ctx);
      if (host?.isConnected) paintRoute(ctx, host);
    }
  });
})();
