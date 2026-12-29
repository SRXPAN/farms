'use strict';
// Node Studio of a physical Android phone: the channels it serves, its name, geo and proxy route,
// then the last screen beside battery and temperature against the safety limits, and the sing-box hop.
(() => {
  const { el, box, icon, svg } = FW;
  const K = FW.studioKit;
  const routes = new WeakMap();
  const tag = (text, title, glyph) => el('span', { class: 'sd-tag', title: title || null }, glyph && icon(glyph, 14), text);
  const PROXY_FIELDS = ['proxy_env_key', 'wifi_proxy_host', 'wifi_proxy_port'];
  const KEY = /^PROXY_[A-Z0-9_]{1,80}$/;
  const HOST = /^(?!-)[a-zA-Z0-9.-]{1,253}$/;
  const changed = ctx => PROXY_FIELDS.some(k => ctx.draft[k] !== ctx.saved[k]);
  const probeOf = ctx => ctx.test?.data?.id === ctx.target.id ? ctx.test.data : null;
  const deviceOf = ctx => ({ ...ctx.data.device, ...probeOf(ctx) });
  const cleanMessage = text => FW.errorText(String(text ?? '').replace(/\S*(?:@|:\/\/)\S*/g, '…'));

  // The upstream may contain credentials, a path or a query. Only its host is for display.
  function upstreamHost(raw) {
    if (!raw) return '';
    try {
      const url = new URL(raw);
      return /^[a-z0-9.\-:[\]]+$/i.test(url.host) ? url.host : '';
    } catch { return ''; }
  }

  function proxyError(ctx) {
    const { proxy_env_key: key, wifi_proxy_host: host, wifi_proxy_port: port } = ctx.draft;
    if (key && !KEY.test(key)) return 'Вкажіть назву ключа PROXY_…';
    if (host && !HOST.test(host)) return 'Перевірте адресу ПК';
    if (!host && port) return 'Вкажіть адресу ПК';
    if (host && (!Number.isInteger(port) || port < 1 || port > 65535)) return 'Вкажіть порт від 1 до 65535';
    return '';
  }

  // ---------- Вхід ----------
  function chip(a) {
    const name = a.handle || FW.label(a.platform, 'Канал');
    const info = [FW.label(a.platform, ''), name, a.brand_name].filter(Boolean).join(' · ');
    const open = () => FW.openNodeStudio({ type: 'channel', id: a.account_id });
    return el('button', { type: 'button', class: 'sd-chip', why: !a.account_id && 'Акаунт є на телефоні, але каналу у програмі ще немає', title: info,
      'aria-label': 'Відкрити канал ' + info, onclick: open }, icon(a.platform || 'channels', 16),
      el('strong', {}, name), el('small', {}, a.brand_name || ''));
  }

  async function openScreen(ctx) {
    const id = ctx.target.id;
    if (!id) return;
    try {
      const res = await FW.send('devices/' + encodeURIComponent(id) + '/screen', {});
      FW.toast(res?.status === 'LAUNCHED' ? 'Екран scrcpy запущено' : 'Екран відкрито');
    } catch (error) {
      FW.toast(cleanMessage(error), 'bad');
    }
  }

  async function dumpUI(ctx) {
    const id = ctx.target.id;
    if (!id) return;
    try {
      const res = await FW.send('devices/' + encodeURIComponent(id) + '/dump', {});
      FW.toast('UI Dump: ' + (res?.xml_path || res?.screenshot || res?.serial || 'збережено'));
      if (ctx.panel.dialog.open) await ctx.reload();
    } catch (error) {
      FW.toast(cleanMessage(error), 'bad');
    }
  }

  function input(ctx) {
    const d = ctx.data.device || {}, accounts = ctx.data.accounts || [];
    FW.phoneWizard(ctx, KEY, cleanMessage);
    const actions = box('u3-deliv-row',
      FW.btn('Екран (scrcpy)', () => openScreen(ctx), 'play', 'small', { why: !ctx.target.id && 'Спершу підключіть телефон' }),
      FW.btn('UI Dump', () => dumpUI(ctx), 'download', 'small', { why: !ctx.target.id && 'Спершу підключіть телефон' }));
    return [
      box('sd-head', el('span', { class: 'sd-head-icon' }, icon('phone', 20)),
        box('sd-head-text', el('strong', {}, d.label || d.model || 'Телефон'), el('small', {}, d.geo_tag || '')),
        FW.pill(FW.label(d.status, '—'), FW.tone(d.status))),
      actions,
      box('sd-tags', d.model && tag(d.model, 'Модель'), d.android_version && tag('Android ' + d.android_version),
        d.serial && tag('#' + String(d.serial).slice(-4), 'Кінець серійного номера'), d.last_seen_at && tag(FW.when(d.last_seen_at), 'На зв’язку', 'refresh')),
      d.last_error && K.note(cleanMessage(d.last_error), 'bad'),
      // Phone passport, bound channels with their mission and state, recovery per channel (passport_card.js).
      FW.phonePassport ? FW.phonePassport(d, accounts, chip)
        : K.group('Канали', accounts.length ? box('sd-chips', accounts.map(chip)) : K.empty('Каналів не прив’язано'))
    ];
  }

  // ---------- Налаштування ----------
  function routeUI(ctx) {
    if (!routes.has(ctx) || routes.get(ctx).node !== ctx.node) routes.set(ctx, { node: ctx.node });
    return routes.get(ctx);
  }

  // A running gateway, the saved listener and the Android setting are independent signals.
  function routeStatus(ctx) {
    const ui = routeUI(ctx), p = ctx.data.proxy || {}, saved = ctx.saved;
    const running = p.gateway?.running, host = saved.wifi_proxy_host, port = saved.wifi_proxy_port;
    const upstream = upstreamHost(p.upstream), draft = changed(ctx);
    const configured = KEY.test(saved.proxy_env_key) && !!host && HOST.test(host) && Number.isInteger(port) && port > 0 && port <= 65535;
    const rejected = ctx.test?.checks?.some(c => c.label === 'sing-box' && c.ok === false);
    const ready = configured && !rejected && running === true && p.route_ready === true && p.listen_port === port &&
      p.wifi_host === host && p.wifi_port === port && p.env_key === saved.proxy_env_key && !!upstream;
    const device = deviceOf(ctx);
    const match = probeOf(ctx)?.proxy_matches;
    const known = typeof match === 'boolean' && host && port > 0;
    const on = draft || ui.command === 'unknown' ? null : ui.command ? ui.command === 'apply' : known ? match : null;
    let why = '';
    if (ui.pending) why = 'Застосовуємо зміни…';
    else if (ctx.test?.running) why = 'Перевіряємо телефон…';
    else if (draft) why = proxyError(ctx) || 'Спочатку збережіть маршрут';
    else if (device.status === 'BUSY') why = 'Телефон зайнятий';
    else if (device.status !== 'ONLINE') why = 'Потрібен активний телефон';
    else if (FW.data.devices?.adb_available === false) why = 'ADB недоступний';
    else if (!configured) why = 'Збережіть ключ, адресу ПК та порт';
    // A matched phone can still clear a dead gateway. Applying always needs a ready listener.
    else if (!on && !ready) why = running === false ? 'Шлюз sing-box вимкнено' : 'Маршрут sing-box не готовий';
    else if (!on && ctx.test?.ok === false) why = 'Повторіть перевірку маршруту';
    else if (on === null) why = 'Запустіть тест, щоб перевірити проксі';
    const status = on === null ? 'Немає даних' : ui.command ? (on ? 'Застосовано' : 'Очищено') : on ? 'Адреса збігається' : 'Адреса не збігається';
    return { running, ready, upstream, on, why, status, draft };
  }

  // Only a user click can write the Android proxy. A successful command is not a fresh probe.
  async function switchProxy(ctx) {
    const ui = routeUI(ctx), { why, on } = routeStatus(ctx);
    if (why || ctx.saving || !ctx.panel.dialog.open) return;
    const action = on ? 'clear' : 'apply';
    ui.pending = ctx.panel.body.inert = true;
    paintSwitch(ctx);
    try {
      await FW.send('devices/' + encodeURIComponent(ctx.target.id) + '/proxy', { action });
      ui.command = action;
    } catch (error) {
      ui.command = 'unknown';
      FW.toast(cleanMessage(error), 'bad');
    } finally {
      ui.pending = ctx.panel.body.inert = false;
      if (ctx.panel.dialog.open) paintRoute(ctx);
    }
  }

  function paintSwitch(ctx, state = routeStatus(ctx)) {
    const ui = routeUI(ctx);
    if (!ui.control) return;
    const { on, why, status } = state;
    FW.off(ui.control, why);
    ui.control.classList.toggle('sd-unknown', on === null);
    ui.control.setAttribute('aria-checked', String(on === true));
    ui.control.setAttribute('aria-busy', String(!!ui.pending));
    ui.control.title = why || (on ? 'Зняти проксі з телефона' : 'Застосувати збережений маршрут');
    ui.status.textContent = status;
    ui.note.textContent = why || (ui.command ? 'Перевірте маршрут повторним тестом' : ui.control.title);
  }

  function settings(ctx) {
    const s = ctx.draft, ui = routeUI(ctx);
    const edit = (key, field) => {
      const value = field.value.trim();
      if (PROXY_FIELDS.includes(key) && /[^A-Za-z0-9._-]/.test(value)) {
        field.value = s[key] || '';
        FW.toast('Вкажіть назву або адресу без пароля та URL', 'bad');
        return;
      }
      ctx.set(key, value);
    };
    const text = (key, label, attrs = {}) => FW.field(label, FW.input(key, s[key] ?? '', { autocomplete: 'off', spellcheck: 'false', ...attrs,
      oninput: e => edit(key, e.target) }));
    const host = FW.input('wifi_proxy_host', s.wifi_proxy_host || '', { autocomplete: 'off', spellcheck: 'false', placeholder: '192.168.1.10',
      maxlength: 253, oninput: e => edit('wifi_proxy_host', e.target) });
    const port = FW.input('wifi_proxy_port', s.wifi_proxy_port || '', { type: 'number', min: 0, max: 65535, step: 1, inputmode: 'numeric',
      placeholder: '10808', 'aria-label': 'Порт', oninput: e => ctx.set('wifi_proxy_port', e.target.validity.badInput ? -1 : Number(e.target.value)) });
    const wifi = FW.field('Адреса ПК і порт', host);
    const pair = box('sd-hostport');
    host.replaceWith(pair);
    pair.append(host, port);

    ui.control = el('button', { type: 'button', class: 'btn switch', role: 'switch', 'aria-label': 'Проксі sing-box',
      'aria-describedby': 'sd-proxy-state sd-proxy-hint', onclick: () => switchProxy(ctx) });
    ui.status = el('small', { id: 'sd-proxy-state' });
    ui.note = el('small', { class: 'ns-note', role: 'status', id: 'sd-proxy-hint' });
    paintSwitch(ctx);
    return [
      K.group('Телефон', text('label', 'Назва', { placeholder: 'Pixel-US-1', maxlength: 64 }), text('geo_tag', 'Гео', { placeholder: 'US-NY', maxlength: 32 })),
      K.group('Проксі', text('proxy_env_key', 'Назва ключа', { placeholder: 'PROXY_US_1', maxlength: 86 }), wifi,
        box('ns-toggle', el('span', { class: 'ns-label' }, 'sing-box'), ui.status, ui.control), ui.note)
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
    const path = '/media/devices/' + encodeURIComponent(ctx.target.id);
    const src = ctx.data.screenshot === path ? path + '?t=' + encodeURIComponent(d.updated_at || '') : '';
    const missing = () => box('sd-screen-empty', icon('image', 20), el('span', {}, 'Немає знімка'));
    const screen = src ? el('a', { href: src, target: '_blank', rel: 'noopener noreferrer', title: 'Відкрити останній знімок' },
      el('img', { src, alt: 'Останній знімок екрана', decoding: 'async', onerror: () => screen.replaceWith(missing()) })) : missing();
    return box('sd-phone', box('sd-screen', screen), el('i', { class: 'sd-notch', 'aria-hidden': 'true' }));
  }

  // Two rows preserve the complete route at a readable scale on a narrow phone column.
  function diagram(hops, wires) {
    const w = 156, gap = 26, parts = [];
    const lines = hops.map(([, value]) => String(value).match(/.{1,18}/gu) || ['—']);
    const height = i => 34 + Math.max(lines[i].length, lines[i + 1].length) * 15;
    const top = height(0), bottom = height(2);
    hops.forEach(([kind, value], i) => {
      const x = i === 1 || i === 2 ? w + gap : 0, y = i < 2 ? 0 : top + gap;
      const h = i < 2 ? top : bottom;
      const on = i === 0 ? wires[0] === 'on' : i < 3 && wires[1] === 'on';
      parts.push(svg('g', { class: 'sd-hop' + (on ? ' on' : '') }, svg('title', {}, kind + ' · ' + value),
        svg('rect', { x: x + .5, y: y + .5, width: w - 1, height: h - 1, rx: 8 }),
        svg('text', { x: x + w / 2, y: y + 18, class: 'k' }, kind),
        ...lines[i].map((line, n) => svg('text', { x: x + w / 2, y: y + 36 + n * 15, class: 'v' }, line))));
    });
    const starts = [[w, top / 2], [w * 1.5 + gap, top], [w + gap, top + gap + bottom / 2]];
    starts.forEach(([x, y], i) => parts.push(svg('g', { class: ('sd-link ' + wires[i]).trim(),
      transform: 'translate(' + x + ' ' + y + ') rotate(' + i * 90 + ')' },
    svg('path', { d: 'M3 0H18' }), svg('path', { class: 'tip', d: 'M17 -4L23 0L17 4Z' }))));
    return svg('svg', { viewBox: '0 0 ' + (2 * w + gap) + ' ' + (top + bottom + gap), class: 'sd-route-svg', role: 'img',
      'aria-label': hops.map(([kind, value]) => kind + ' ' + value).join(' → ') }, ...parts);
  }

  function paintRoute(ctx) {
    const ui = routeUI(ctx), s = ctx.draft, p = ctx.data.proxy || {};
    const state = routeStatus(ctx);
    paintSwitch(ctx, state);
    if (!ui.host) return;
    const { running, ready, upstream, on, status, draft } = state;
    const host = s.wifi_proxy_host && HOST.test(s.wifi_proxy_host) ? s.wifi_proxy_host : '';
    const address = host && s.wifi_proxy_port > 0 && s.wifi_proxy_port <= 65535 ? host + ':' + s.wifi_proxy_port : host;
    const savedKey = s.proxy_env_key && s.proxy_env_key === ctx.saved.proxy_env_key;
    const proxy = savedKey && upstream || (s.proxy_env_key ? 'Не перевірено' : 'Не задано');
    const hops = [['Телефон', s.label || ctx.data.device?.model || 'Android'], ['ПК · Wi-Fi', address || 'Не задано'],
      ['Проксі', proxy], ['Гео · мітка', (s.geo_tag ?? p.geo) || '—']];
    const wires = [on === true && !ui.command ? 'on' : address ? 'set' : '',
      ready && !draft ? 'on' : savedKey && upstream ? 'set' : '', s.geo_tag && s.proxy_env_key ? 'set' : ''];
    const gateway = running === true ? 'sing-box працює' : running === false ? 'sing-box вимкнено' : 'Стан sing-box невідомий';
    const route = draft ? 'Чернетка' : ready ? 'Порт ' + p.listen_port : 'Маршрут не готовий';
    ui.host.replaceChildren(diagram(hops, wires), box('sd-tags',
      FW.pill(gateway, running ? 'ok' : '', { title: 'sing-box' }), tag(route, 'Маршрут sing-box', 'chain')),
    K.note('Проксі телефона · ' + status, !ui.command && on === true ? 'ok' : !ui.command && on === false ? 'warn' : ''));
  }

  function output(ctx) {
    const d = deviceOf(ctx), caps = ctx.caps;
    const minBattery = caps.min_battery_pct ?? 15, maxTemp = caps.max_temp_c ?? 43;
    const route = box('sd-route');
    const ui = routeUI(ctx);
    ui.host = route;
    if (ctx.test?.running) ui.command = '';
    paintRoute(ctx);
    const test = ctx.test?.checks ? { ...ctx.test, checks: ctx.test.checks.map(c =>
      c.ok ? c : { ...c, detail: cleanMessage(c.detail) }) } : ctx.test;
    return [K.testResult({ test }),
      box('sd-phone-row', phone(ctx, d),
        gauge('Батарея', d.battery_pct, 0, 100, v => Math.round(v) + '%', v => v < minBattery ? 'bad' : v < 30 ? 'warn' : 'ok', minBattery, '%'),
        gauge('Температура', d.temperature_c, 20, Math.max(50, maxTemp + 5), v => FW.num(Number(v.toFixed(1))) + ' °C',
          v => v > maxTemp ? 'bad' : v >= maxTemp - 3 ? 'warn' : 'ok', maxTemp, '°')),
      K.group('Маршрут', route)];
  }

  FW.registerNodeStudio('phone', {
    title: 'Телефон', icon: 'phone', input, settings, output,
    valid: ctx => !changed(ctx) || !proxyError(ctx),
    // Every phone setting shows only in the route: patch it instead of reloading the screenshot.
    update: paintRoute
  });
})();
