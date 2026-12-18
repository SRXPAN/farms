'use strict';
// Voice studio: the narration that came from the script, the engine and its pace, and the waveform
// of a spoken sample or of the last video with the pauses the VAD cut out.
(() => {
  const { el, box, icon, svg } = FW;
  const K = FW.studioKit;
  // Small helpers shared by the media studios (voice, montage, quality).
  const M = FW.studioMedia = FW.studioMedia || {};
  let seq = 0;

  // Tick labels at their true positions on a min..max scale: [[value, text]].
  M.ticks = (marks, min, max) => box('sm-axis', marks.map(([v, text]) => {
    const at = Math.max(0, Math.min(100, (v - min) / (max - min) * 100));
    const tick = el('span', { class: at > 88 ? 'end' : at < 6 ? 'start' : null }, text);
    tick.style.left = at + '%';
    return tick;
  }));
  // A time ruler with 4–6 ticks over ms milliseconds.
  M.ruler = ms => {
    const span = Math.max(1, ms);
    const step = [500, 1000, 2000, 2500, 3000, 5000, 10000, 15000, 20000, 30000, 60000, 120000].find(s => span / s >= 3 && span / s < 6) || span / 4;
    const marks = [];
    for (let t = 0; t <= span + 1; t += step) marks.push([t, K.time(t).replace(/\.0$/, '')]);
    return M.ticks(marks, 0, span);
  };
  M.sec = ms => (Math.max(0, ms || 0) / 1000).toLocaleString('uk-UA', { maximumFractionDigits: 1 }) + ' с';
  M.chip = (text, title, cls = '') => el('span', { class: ('sm-chip ' + cls).trim(), title: title || null }, text);
  // A stroke glyph in the style of FW.icon for shapes the icon set does not have.
  M.glyph = (d, size = 16) => svg('svg', { viewBox: '0 0 24 24', width: size, height: size, 'aria-hidden': 'true', class: 'icon', fill: 'none',
    stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }, svg('path', { d }));

  const PROVIDER = { auto: 'Авто', local: 'Локально', edge: 'Edge' };
  const ENGINES = [['kokoro', 'Kokoro', 'bolt'], ['edge', 'Edge', 'chain'], ['piper', 'Piper', 'mic']];

  // Narration lines of a video, scene by scene, from the canvas data.
  const narration = id => {
    const v = (FW.data.variants || []).find(item => item.id === id);
    return (FW.json(v?.script_json, {}).scenes || []).map(s => String(s.narration || '').trim()).filter(Boolean);
  };

  function input(ctx) {
    const { data, caps } = ctx;
    const lines = data.last ? narration(data.last.variant_id) : [];
    const words = lines.join(' ').split(/\s+/).filter(Boolean).length;
    const voice = caps.voice || data.last?.voice || '';
    return [
      K.group('Текст', lines.length ? el('p', { class: 'sm-narr', title: lines.join('\n') }, lines.join(' ')) : K.empty('Ще немає тексту'),
        lines.length > 0 && K.stats(K.stat('Слів', words), K.stat('Сцен', lines.length))),
      K.group('Голос бренду', box('sm-chips', M.chip(caps.language || '—', 'Мова'), M.chip(voice || 'Типовий', 'Голос', 'mono'))),
      data.sample && K.group('Семпл', el('p', { class: 'sm-sample', title: data.sample }, data.sample))
    ];
  }

  function settings(ctx) {
    const d = ctx.draft, eng = ctx.caps.engines || {};
    const cards = [{ value: '', title: 'Як у .env', note: PROVIDER[ctx.caps.provider] || ctx.caps.provider || '—', glyph: 'settings' },
      ...ENGINES.map(([value, title, glyph]) => ({ value, title, glyph, note: eng[value]?.note || '—', disabled: !eng[value]?.ok, hint: eng[value]?.ok ? null : eng[value]?.note || null }))];
    for (const c of cards) {
      c.badge = el('button', { type: 'button', class: 'btn small sm-listen', disabled: Boolean(c.disabled), 'aria-label': 'Прослухати · ' + c.title,
        onclick: e => FW.busy(e.currentTarget, () => listen(ctx, c.value)) }, icon('play', 14), 'Прослухати');
    }
    const pause = K.slider({ label: 'Поріг тиші', value: d.vad_pause_ms, min: 200, max: 500, step: 10, format: v => v + ' мс', disabled: !d.vad_trim,
      onInput: v => ctx.set('vad_pause_ms', v), marks: ['200', '350', '500 мс'] });
    pause.classList.toggle('sm-off', !d.vad_trim);
    const trim = on => {
      ctx.set('vad_trim', on);
      pause.querySelector('input').disabled = !on;
      pause.classList.toggle('sm-off', !on);
    };
    return [
      K.group('Голос', K.choices('Голос', cards, d.tts_engine, v => ctx.set('tts_engine', v), { columns: 2 })),
      K.group('Мовлення',
        K.slider({ label: 'Темп', value: d.voice_rate_pct, min: -20, max: 20, format: K.pct, onInput: v => ctx.set('voice_rate_pct', v), marks: ['−20%', '0', '+20%'] }),
        K.toggle('Різати паузи', d.vad_trim, trim), pause)
    ];
  }

  // Speaks the sample with the settings on screen and the engine of one card.
  async function listen(ctx, engine) {
    const d = ctx.draft, brand = ctx.node.brand_id;
    ctx.smWait = true;
    ctx.redraw('output');
    try {
      const reply = await FW.send('studio/tts-preview', { brand_id: brand, tts_engine: engine, voice_rate_pct: d.voice_rate_pct, vad_pause_ms: d.vad_pause_ms, vad_trim: d.vad_trim });
      if (ctx.node.brand_id === brand) Object.assign(ctx, { preview: reply, smBrand: brand, smPlay: true });
    } finally {
      ctx.smWait = false;
      if (ctx.panel.dialog.open) ctx.redraw('output');
    }
  }

  function output(ctx) {
    ctx.smStop?.();
    const t = ctx.test?.data;
    if (t?.audio && t !== ctx.smSeen) Object.assign(ctx, { smSeen: t, preview: t, smBrand: ctx.node.brand_id });
    if (ctx.preview && ctx.smBrand !== ctx.node.brand_id) ctx.preview = null;
    const cur = ctx.preview || ctx.data.last;
    const wait = ctx.smWait && box('ns-test running', el('i', { class: 'dot blue pulse' }), el('span', {}, 'Синтез семпла'));
    if (!cur) return [K.testResult(ctx), wait || K.empty('Ще немає озвучки', FW.btn('Прослухати', () => listen(ctx, ctx.draft.tts_engine), 'play'))];
    return [K.testResult(ctx), wait, view(ctx, cur, cur === ctx.preview)];
  }

  function view(ctx, cur, sample) {
    const ms = cur.duration_ms || 0, cuts = cur.vad_cuts || [];
    const trimmed = cur.trimmed_ms ?? cuts.reduce((sum, c) => sum + c[1], 0);
    const player = wave(ctx, cur, ms, sample);
    const spare = cur.fallbacks?.length > 0 && K.note('Резервний рушій', 'warn');
    if (spare) spare.title = cur.fallbacks.join('\n');
    return box('sm-voice-out',
      box('sm-wave-head', FW.pill(sample ? 'Семпл' : 'Останнє відео', sample ? 'blue' : ''),
        el('small', { class: 'ellipsis', title: cur.voice || null }, [cur.engine, cur.voice].filter(Boolean).join(' · ')), player.transport),
      K.stats(K.stat('Довжина', M.sec(ms)), K.stat('Вирізано', M.sec(trimmed)), K.stat('Пауз', cuts.length)),
      player.node, spare);
  }

  // Mirrored bars from the centre line; the played part turns teal through a clip rectangle that
  // follows the audio clock. Red zones mark where the VAD removed a pause.
  function wave(ctx, cur, ms, sample) {
    const peaks = cur.peaks || [];
    const W = Math.max(2, peaks.length * 2), H = 96, mid = H / 2, span = ms || 1;
    const top = Math.max(0.2, ...peaks);
    let d = '';
    peaks.forEach((p, i) => {
      const h = Math.max(1, p / top * (H - 8));
      d += `M${i * 2} ${(mid - h / 2).toFixed(1)}h1.4v${h.toFixed(1)}h-1.4Z`;
    });
    const clipId = 'sm-clip-' + (++seq);
    const played = svg('rect', { x: 0, y: 0, width: 0, height: H });
    const head = svg('line', { class: 'sm-head', x1: 0, x2: 0, y1: 0, y2: H });
    const zones = (cur.vad_cuts || []).map(([at, cut]) => svg('rect', { class: 'sm-cut', x: (at / span * W).toFixed(1), y: 0,
      width: Math.max(2, cut / span * W).toFixed(1), height: H }, svg('title', {}, K.time(at) + ' · −' + cut + ' мс')));
    const graph = svg('svg', { class: 'sm-wave', viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', role: 'img', tabindex: 0,
      'aria-label': 'Хвиля озвучки' }, svg('defs', {}, svg('clipPath', { id: clipId }, played)), ...zones,
    svg('line', { class: 'sm-mid', x1: 0, x2: W, y1: mid, y2: mid }), svg('path', { class: 'sm-bars', d }),
    svg('path', { class: 'sm-bars played', d, 'clip-path': `url(#${clipId})` }), head);

    const audio = K.audio(ctx, cur.audio);
    const total = () => Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : span / 1000;
    const clock = el('small', { class: 'sm-clock' }, K.time(0) + ' / ' + K.time(span));
    const button = el('button', { type: 'button', class: 'btn small icon-only', 'aria-label': 'Відтворити', title: 'Відтворити' }, icon('play', 16));
    let raf = 0;
    const paint = () => {
      const x = Math.min(1, audio.currentTime / total()) * W;
      played.setAttribute('width', x);
      head.setAttribute('x1', x);
      head.setAttribute('x2', x);
      clock.textContent = K.time(audio.currentTime * 1000) + ' / ' + K.time(total() * 1000);
    };
    const loop = () => { paint(); raf = audio.paused ? 0 : requestAnimationFrame(loop); };
    const glyph = (name, title) => { button.replaceChildren(icon(name, 16)); button.title = title; button.setAttribute('aria-label', title); };
    const toggle = () => audio.paused ? audio.play().catch(() => FW.toast('Аудіо не відтворено', 'bad')) : audio.pause();
    const seek = f => { audio.currentTime = Math.max(0, Math.min(1, f)) * total(); paint(); };
    audio.addEventListener('play', () => { glyph('pause', 'Пауза'); cancelAnimationFrame(raf); raf = requestAnimationFrame(loop); });
    audio.addEventListener('pause', () => { glyph('play', 'Відтворити'); cancelAnimationFrame(raf); paint(); });
    button.addEventListener('click', toggle);
    graph.addEventListener('click', e => { const r = graph.getBoundingClientRect(); seek((e.clientX - r.left) / r.width); });
    graph.addEventListener('keydown', e => {
      const step = { ArrowLeft: -2, ArrowRight: 2 }[e.key];
      if (step) { e.preventDefault(); seek((audio.currentTime + step) / total()); }
      if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); toggle(); }
    });
    ctx.smStop = () => { cancelAnimationFrame(raf); audio.pause(); };
    ctx.cleanup(() => cancelAnimationFrame(raf));
    if (sample && ctx.smPlay) { ctx.smPlay = false; audio.play().catch(() => {}); }
    return { node: box('sm-wave-box', graph, M.ruler(span)), transport: box('sm-transport', clock, button) };
  }

  FW.registerNodeStudio('voice', { title: 'Озвучка', icon: 'mic', input, settings, output, update: () => {} });
})();
