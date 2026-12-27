'use strict';
// Shared controls of the Node Studio. Every studio draws with these, so sliders, cards and scales
// look and behave the same in all nodes. Labels are one to three words; numbers carry the meaning.
(() => {
  const { el, box, icon, svg } = FW;
  let uid = 0;
  const id = prefix => 'ns-' + prefix + '-' + (++uid);
  const K = FW.studioKit = { svg };

  // A titled group inside a column. title may be a string or a node.
  K.group = (title, ...kids) => box('ns-group', title && el('h4', { class: 'ns-group-title' }, title), kids);
  K.empty = (text, action) => box('ns-empty', el('span', {}, text), action);
  // State of something set up in «Система», with the way there. Unsaved changes are asked about first.
  K.systemLine = (ctx, text, tone, tab, key) => box('ns-system-line', el('i', { class: ('dot ' + tone).trim(), 'aria-hidden': 'true' }),
    el('span', {}, text), el('button', { type: 'button', class: 'btn link small', title: 'Відкрити «Система → Інтеграції та ключі»', onclick: async () => {
      await ctx.close();
      if (!ctx.panel.dialog.open) FW.openSystemTab(tab, key);
    } }, 'Налаштувати', icon('right', 16)));
  // keys: { pexels, pixabay }, or null when a library is connected but its name is not known yet.
  K.stocksLine = (ctx, keys) => {
    const { pexels, pixabay } = keys || {}, all = pexels && pixabay;
    const text = !keys ? 'Pexels / Pixabay: підключено' : all ? 'Pexels і Pixabay: підключено'
      : pexels ? 'Pexels: підключено, Pixabay: ні' : pixabay ? 'Pixabay: підключено, Pexels: ні' : 'Pexels / Pixabay: не підключено';
    return K.systemLine(ctx, text, !keys || pexels || pixabay ? 'ok' : 'warn', 'integrations', pexels && !pixabay ? 'stocks:pixabay' : 'stocks:pexels');
  };
  K.note = (text, tone = '') => el('small', { class: ('ns-note ' + tone).trim() }, text);

  // The filled part of a track. Call it after every change of .value that is made by a script.
  K.paintRange = input => {
    const min = Number(input.min || 0), max = Number(input.max || 100);
    input.style.setProperty('--fill', (max > min ? (Number(input.value) - min) / (max - min) * 100 : 0) + '%');
  };

  // Range with a filled track and the value beside its label. onInput fires on every move.
  K.slider = ({ label, value, min, max, step = 1, format = v => String(v), onInput, disabled = false, marks = null }) => {
    const input = el('input', { type: 'range', min, max, step, value, id: id('range'), disabled, 'aria-label': label });
    const out = el('output', { for: input.id, class: 'ns-value' }, format(Number(value)));
    input.addEventListener('input', () => { K.paintRange(input); out.textContent = format(Number(input.value)); onInput?.(Number(input.value)); });
    K.paintRange(input);
    const scale = marks && box('ns-marks', marks.map(m => el('span', {}, m)));
    return box('ns-slider', el('label', { for: input.id, class: 'ns-label' }, label), out, input, scale);
  };

  // Two-thumb range for an interval, e.g. the length of a shot.
  K.range2 = ({ label, low, high, min, max, step = 1, format = v => String(v), onInput, gap = step }) => {
    const a = el('input', { type: 'range', min, max, step, value: low, 'aria-label': label + ' · від' });
    const b = el('input', { type: 'range', min, max, step, value: high, 'aria-label': label + ' · до' });
    const out = el('output', { class: 'ns-value' });
    const host = box('ns-slider ns-range2', el('span', { class: 'ns-label' }, label), out, box('ns-range2-track', a, b));
    const paint = moved => {
      let lo = Number(a.value), hi = Number(b.value);
      if (hi - lo < gap) { if (moved === a) a.value = lo = hi - gap; else b.value = hi = lo + gap; }
      host.style.setProperty('--lo', ((lo - min) / (max - min) * 100) + '%');
      host.style.setProperty('--hi', ((hi - min) / (max - min) * 100) + '%');
      out.textContent = format(lo) + ' – ' + format(hi);
      return [lo, hi];
    };
    for (const input of [a, b]) input.addEventListener('input', () => onInput?.(...paint(input)));
    paint();
    return host;
  };

  // On/off switch with a short label. onChange(next) is synchronous: the draft changes, nothing saves.
  K.toggle = (label, on, onChange, { disabled = false, hint = '' } = {}) => {
    const sw = el('button', { type: 'button', class: 'btn switch', role: 'switch', 'aria-checked': String(Boolean(on)), 'aria-label': label, disabled, title: hint || null });
    sw.addEventListener('click', () => {
      const next = sw.getAttribute('aria-checked') !== 'true';
      sw.setAttribute('aria-checked', String(next));
      onChange?.(next);
    });
    return el('label', { class: 'ns-toggle' + (disabled ? ' off' : '') + (hint.length > 24 ? ' noted' : '') }, el('span', { class: 'ns-label' }, label), hint && el('small', {}, hint), sw);
  };

  // Segmented choice: [[value, label, glyph?], ...].
  K.segmented = (label, options, value, onChange) => {
    const name = id('seg');
    return el('div', { class: 'ns-seg', role: 'radiogroup', 'aria-label': label }, options.map(([v, text, glyph]) => {
      const input = el('input', { type: 'radio', name, value: v, checked: v === value });
      input.addEventListener('change', () => onChange?.(v));
      return el('label', {}, input, el('span', {}, glyph && icon(glyph, 16), text));
    }));
  };

  // Filter chips with counters: [[key, label, count], ...]. One is chosen at a time.
  K.chips = (label, items, value, onChange) => {
    const host = el('div', { class: 'chips ns-chips', role: 'group', 'aria-label': label });
    host.append(...items.map(([key, text, count]) => el('button', { type: 'button', class: 'chip', 'data-key': key, 'aria-pressed': String(key === value),
      onclick: e => {
        for (const chip of host.children) chip.setAttribute('aria-pressed', String(chip === e.currentTarget));
        onChange?.(key);
      } }, text, count != null && el('small', {}, count))));
    return host;
  };

  // Large choice cards: [{ value, title, note, glyph, disabled, badge }].
  K.choices = (label, cards, value, onChange, { columns = 0 } = {}) => {
    const name = id('card');
    const host = el('div', { class: 'ns-cards', role: 'radiogroup', 'aria-label': label });
    if (columns) host.style.setProperty('--cols', columns);
    host.append(...cards.map(c => {
      const input = el('input', { type: 'radio', name, value: c.value, checked: c.value === value,
        'aria-label': c.title, disabled: Boolean(c.disabled) });
      input.addEventListener('change', () => onChange?.(c.value));
      return el('label', { class: 'ns-card' + (c.disabled ? ' off' : ''), title: c.hint || null }, input,
        c.glyph && el('span', { class: 'ns-card-icon' }, icon(c.glyph, 20)),
        el('strong', { class: 'ellipsis' }, c.title), c.note && el('small', { class: 'ellipsis' }, c.note), c.badge);
    }));
    return host;
  };

  // A number tile: big value, small caption.
  K.stat = (label, value, tone = '') => box('ns-stat ' + tone, el('b', {}, value ?? '—'), el('small', {}, label));
  K.stats = (...tiles) => box('ns-stats', tiles);

  // Horizontal scale with coloured zones and a marker: zones [{ from, to, tone }].
  K.meter = ({ label, value, min, max, zones = [], format = v => String(v), ticks = [] }) => {
    const pos = v => Math.max(0, Math.min(100, (v - min) / (max - min) * 100));
    const known = value != null && Number.isFinite(value);
    // CSP forbids style attributes: positions go through the CSSOM.
    const place = (node, left, width) => {
      node.style.left = left + '%';
      if (width != null) node.style.width = width + '%';
      return node;
    };
    return box('ns-meter', box('split', el('span', { class: 'ns-label' }, label), el('b', { class: 'ns-value' }, known ? format(value) : '—')),
      box('ns-meter-bar', zones.map(z => place(el('i', { class: 'zone ' + (z.tone || '') }), pos(z.from), pos(z.to) - pos(z.from))),
        known && place(el('b', { class: 'marker', 'aria-hidden': 'true' }), pos(value))),
      ticks.length > 0 && box('ns-marks', ticks.map(t => el('span', {}, t))));
  };

  // Test result lines: [{ label, ok, detail }].
  K.checks = list => el('ul', { class: 'ns-checks' }, (list || []).map(c =>
    el('li', { class: c.ok ? 'ok' : 'bad' }, icon(c.ok ? 'check' : 'alert', 16), el('span', { class: 'ellipsis' }, c.label), c.detail && el('small', { class: 'ellipsis', title: c.detail }, c.detail))));

  // The standard result area of a node test, shown above the live preview.
  K.testResult = ctx => {
    const t = ctx.test;
    if (!t) return null;
    if (t.running) return box('ns-test running', el('i', { class: 'dot blue pulse' }), el('span', {}, 'Тест триває'));
    return box('ns-test', K.checks(t.checks));
  };

  // Picture with a coloured frame: tone ok | warn | bad | muted.
  K.thumb = (src, alt, tone = '', attrs = {}) => el('figure', { class: ('ns-thumb ' + tone).trim(), ...attrs },
    src ? el('img', { src, alt: alt || '', loading: 'lazy', decoding: 'async' }) : box('thumb-placeholder', icon('image', 20)));

  // mm:ss.s for timelines.
  K.time = ms => {
    const s = Math.round(Math.max(0, ms) / 100) / 10;
    return Math.floor(s / 60) + ':' + (s % 60).toFixed(1).padStart(4, '0');
  };
  K.pct = v => (v > 0 ? '+' : '') + v + '%';

  // The montage of a finished video starts again. When it ends, the open window shows the new result and keeps
  // what the author has changed meanwhile.
  K.remount = async (ctx, variant, revision) => {
    const job = await FW.send('studio/remount', { variant_id: variant, revision }, 'Монтаж запущено');
    const off = FW.on('run', async run => {
      if (run.running || run.started_at !== job.started_at) return;
      off();
      if (!ctx.panel.dialog.open || ctx.dirtyExtra) return; // an unsaved style of the subtitles stays on the screen
      const keep = ctx.changes();
      await ctx.reload();
      for (const [key, value] of Object.entries(keep)) ctx.set(key, value);
      if (Object.keys(keep).length) ctx.redraw('settings');
    });
    ctx.cleanup(off);
    await ctx.reload();
  };

  // An audio element that the studio stops on close.
  K.audio = (ctx, src) => {
    const audio = el('audio', { src, preload: 'none' });
    ctx.cleanup(() => { audio.pause(); audio.removeAttribute('src'); audio.load(); });
    return audio;
  };
})();
