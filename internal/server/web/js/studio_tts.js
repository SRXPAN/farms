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
  M.ruler = (ms, compact = false) => {
    const span = Math.max(1, ms);
    const step = compact ? span / 2 : [500, 1000, 2000, 2500, 3000, 5000, 10000, 15000, 20000, 30000, 60000, 120000].find(s => span / s >= 3 && span / s < 6) || span / 4;
    const marks = [];
    for (let t = 0; t <= span + 0.01; t += step) marks.push([t, K.time(t).replace(/\.0$/, '')]);
    return M.ticks(marks, 0, span);
  };
  // Press or drag along a strip: onSeek gets the position as 0..1.
  M.drag = (node, onSeek, area = node) => {
    const at = e => { const r = area.getBoundingClientRect(); if (r.width) onSeek(Math.max(0, Math.min(1, (e.clientX - r.left) / r.width))); };
    node.addEventListener('pointerdown', e => {
      if (e.button !== 0) return;
      node.setPointerCapture(e.pointerId);
      at(e);
    });
    node.addEventListener('pointermove', e => { if (node.hasPointerCapture(e.pointerId)) at(e); });
  };
  M.sec = ms => (Math.max(0, ms || 0) / 1000).toLocaleString('uk-UA', { maximumFractionDigits: 1 }) + ' с';
  M.chip = (text, title, cls = '') => el('span', { class: ('sd-tag ' + cls).trim(), title: title || null }, text);
  // A stroke glyph in the style of FW.icon for shapes the icon set does not have.
  M.glyph = (d, size = 16) => svg('svg', { viewBox: '0 0 24 24', width: size, height: size, 'aria-hidden': 'true', class: 'icon', fill: 'none',
    stroke: 'currentColor', 'stroke-width': 1.75, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }, svg('path', { d }));

  // Use only measured peaks. The optional mapping leaves room for removed intervals.
  M.bars = (peaks, position = f => f) => {
    const top = Math.max(0.2, ...peaks);
    if (!peaks.length) return '';
    const width = Math.min(6, 0.7 * 960 / peaks.length).toFixed(2);
    return peaks.map((p, i) => {
      const h = Math.max(1, p / top * 88);
      const x = position(i / peaks.length) * 960;
      return `M${x.toFixed(2)} ${((96 - h) / 2).toFixed(1)}h${width}v${h.toFixed(1)}h-${width}Z`;
    }).join('');
  };

  const PROVIDER = { auto: 'Авто', local: 'Локально', edge: 'Edge' };
  const ENGINES = [['kokoro', 'Kokoro', 'bolt'], ['edge', 'Edge', 'chain'], ['piper', 'Piper', 'mic']];

  function input(ctx) {
    const { data, caps } = ctx;
    const lines = data.script?.lines || [];
    const different = data.last && data.last.variant_id !== data.script?.variant_id;
    const words = lines.join(' ').split(/\s+/).filter(Boolean).length;
    const voice = caps.voice || data.last?.voice || '';
    let language = caps.language || '—';
    try { language = new Intl.DisplayNames('uk', { type: 'language' }).of(language.replace('_', '-')) || language; }
    catch { /* Older browsers use the language tag. */ }
    if (ctx.smPhraseBrand !== ctx.node.brand_id) {
      ctx.smPhraseBrand = ctx.node.brand_id;
      ctx.customSample = undefined;
    }
    const phrase = el('textarea', {
      class: 'u2-phrase',
      maxlength: 280,
      placeholder: 'Введіть тестову фразу для озвучення…',
      'aria-label': 'Тестова фраза'
    });
    phrase.value = ctx.customSample ?? data.sample ?? '';
    const counter = el('small', { class: 'muted' }, phrase.value.length + '/280');
    phrase.addEventListener('input', () => {
      ctx.customSample = phrase.value;
      counter.textContent = phrase.value.length + '/280';
    });
    const listenPhrase = FW.btn('Прослухати фразу', () => listen(ctx, ctx.draft.tts_engine, ctx.draft.voice_id), 'play', 'small');
    return [
      K.group(different ? 'Новий сценарій' : 'Текст', lines.length ? el('p', { class: 'sm-narr', title: lines.join('\n') }, lines.join(' ')) : K.empty('Немає тексту', FW.btn('Відкрити сценарій', () => FW.openNodeStudio({ type: 'script', brand: ctx.node.brand_id }), 'script')),
        lines.length > 0 && K.stats(K.stat('Слів', words), K.stat('Сцен', lines.length))),
      K.group('Голос бренду', box('sd-tags', M.chip(language, 'Мова'), M.chip(voice || 'Типовий', 'Голос'))),
      K.group('Тестова фраза', phrase, box('u2-actions', listenPhrase, counter))
    ];
  }

  function voiceCards(ctx, voices) {
    const d = ctx.draft;
    const filtered = d.tts_engine ? voices.filter(v => v.engine === d.tts_engine) : voices;
    const autoVoice = {
      id: '',
      engine: d.tts_engine || '',
      name: ctx.caps.voice || 'Типовий голос',
      timbre: PROVIDER[ctx.caps.provider] || 'Авто',
      note: 'За замовчуванням',
      isAuto: true
    };
    const list = [autoVoice, ...filtered];
    return el('div', { class: 'u2-voices', role: 'radiogroup', 'aria-label': 'Конкретний голос' }, list.map(v => {
      const active = (d.voice_id || '') === v.id;
      const pick = () => {
        if (!v.isAuto && ctx.draft.tts_engine !== v.engine) ctx.set('tts_engine', v.engine);
        ctx.set('voice_id', v.id);
      };
      const play = el('button', {
        type: 'button', class: 'btn small icon-only ghost', 'aria-label': 'Прослухати · ' + v.name, title: 'Прослухати · ' + v.name,
        onclick: e => { e.stopPropagation(); return FW.busy(e.currentTarget, () => listen(ctx, v.isAuto ? d.tts_engine : v.engine, v.id)); }
      }, icon('play', 14));
      return el('div', {
        class: 'u2-voice-card' + (active ? ' active' : ''), role: 'radio', 'aria-checked': String(active), tabindex: 0,
        title: [v.name, v.timbre, v.note].filter(Boolean).join(' · '),
        onclick: pick,
        onkeydown: e => { if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); pick(); } }
      }, box('u2-voice-head',
        el('strong', { class: 'ellipsis' }, v.name), play),
        v.timbre && el('small', { class: 'ellipsis muted' }, v.timbre),
        v.note && el('small', { class: 'ellipsis muted' }, v.note));
    }));
  }

  function settings(ctx) {
    const d = ctx.draft, eng = ctx.caps.engines || {}, voices = ctx.caps.voices || [];
    const cards = [{ value: '', title: 'Типовий', note: PROVIDER[ctx.caps.provider] || 'Авто', glyph: 'settings' },
      ...ENGINES.map(([value, title, glyph]) => ({ value, title, glyph, note: eng[value]?.note || '—', disabled: !eng[value]?.ok, hint: eng[value]?.ok ? null : eng[value]?.note || null }))];
    for (const c of cards) {
      c.badge = el('button', { type: 'button', class: 'btn small', disabled: Boolean(c.disabled), 'aria-label': 'Прослухати · ' + c.title,
        onclick: e => { e.preventDefault(); return FW.busy(e.currentTarget, () => listen(ctx, c.value, '')); } }, icon('play', 14), 'Прослухати');
    }
    const onEngine = v => {
      ctx.set('tts_engine', v);
      if (v && d.voice_id && !voices.some(x => x.id === d.voice_id && x.engine === v)) ctx.set('voice_id', '');
    };
    const pause = K.slider({ label: 'Поріг тиші', value: d.vad_pause_ms, min: 200, max: 500, step: 10, format: v => v + ' мс', disabled: !d.vad_trim,
      onInput: v => ctx.set('vad_pause_ms', v), marks: ['200', '350', '500 мс'] });
    const keepPause = K.slider({ label: 'Залишати паузу', value: d.vad_keep_pause_ms || 120, min: 80, max: 200, step: 10, format: v => v + ' мс', disabled: !d.vad_trim,
      onInput: v => ctx.set('vad_keep_pause_ms', v), marks: ['80', '140', '200 мс'] });
    pause.classList.toggle('sm-off', !d.vad_trim);
    keepPause.classList.toggle('sm-off', !d.vad_trim);
    const trim = on => {
      ctx.set('vad_trim', on);
      for (const node of [pause, keepPause]) {
        node.querySelector('input').disabled = !on;
        node.classList.toggle('sm-off', !on);
      }
    };
    const lufs = K.slider({ label: 'Гучність', value: d.voice_lufs || -14, min: -18, max: -10, step: 0.5, format: v => v.toFixed(1) + ' LUFS',
      onInput: v => ctx.set('voice_lufs', v), marks: ['−18', '−14', '−10'] });
    const voiceTitle = d.voice_id
      ? box('split', el('span', {}, 'Голос'), el('button', { type: 'button', class: 'btn small ghost', onclick: () => ctx.set('voice_id', '') }, 'Типовий'))
      : 'Голос';
    const engine = K.group('Програма озвучення', K.choices('Програма озвучення', cards, d.tts_engine, onEngine, { columns: 2 }));
    const rate = K.slider({ label: 'Темп', value: d.voice_rate_pct, min: -20, max: 20, format: K.pct, onInput: v => ctx.set('voice_rate_pct', v), marks: ['Повільно', 'Звичайно', 'Швидко'] });
    const pauses = [K.toggle('Скорочувати паузи', d.vad_trim, trim), pause, keepPause];
    if (FW.expert()) return [engine, K.group(voiceTitle, voiceCards(ctx, voices)), K.group('Мовлення', rate, lufs, pauses)];
    return [K.group(voiceTitle, voiceCards(ctx, voices)), K.group('Швидкість', rate),
      K.more(ctx, 'Більше налаштувань', engine, K.group('Звук', lufs, pauses))];
  }

  // Speaks the sample with the settings on screen and the engine/voice of one card.
  async function listen(ctx, engine, voiceId = ctx.draft.voice_id, textOverride = null, sceneIndex = null) {
    const d = ctx.draft, brand = ctx.node.brand_id;
    const sampleText = String(textOverride ?? (ctx.customSample ?? ctx.data.sample ?? '')).trim().slice(0, 280);
    const request = ctx.smWait = { node: ctx.node, version: ctx.version };
    const current = () => ctx.smWait === request && ctx.version === request.version && ctx.node === request.node && ctx.panel.dialog.open;
    ctx.redraw('output');
    try {
      const reply = await FW.send('studio/tts-preview', {
        brand_id: brand, tts_engine: engine, voice_id: voiceId || '', voice_rate_pct: d.voice_rate_pct,
        vad_pause_ms: d.vad_pause_ms, vad_keep_pause_ms: d.vad_keep_pause_ms || 120,
        voice_lufs: d.voice_lufs || -14, vad_trim: d.vad_trim, sample_text: sampleText
      });
      if (current()) Object.assign(ctx, { preview: reply, smBrand: brand, smPlay: true, smScene: sceneIndex });
    } catch (error) {
      if (current()) throw error;
    } finally {
      if (ctx.smWait === request) {
        const redraw = current();
        ctx.smWait = null;
        if (redraw) ctx.redraw('output');
      }
    }
  }

  function sceneList(ctx, activeScene) {
    const lines = ctx.data.script?.lines || [];
    if (!lines.length) return null;
    const rateMul = Math.max(0.5, 1 + (Number(ctx.draft.voice_rate_pct) || 0) / 100);
    const cards = lines.map((sceneText, idx) => {
      const words = String(sceneText || '').split(/\s+/).filter(Boolean).length;
      const estSec = Math.max(1, Math.round(words / (2.5 * rateMul)));
      const isCurrent = activeScene === idx;
      const slot = box('st-beat-slot');
      const edit = () => editLine(ctx, sceneText, slot);
      const playBtn = FW.btn('Прослухати', () => listen(ctx, ctx.draft.tts_engine, ctx.draft.voice_id, sceneText, idx),
        'play', 'small ghost', { title: 'Прослухати сцену' });
      return box('sm-scene-card' + (isCurrent ? ' active' : ''),
        box('st-beat-head', el('strong', {}, 'Сцена ' + (idx + 1)),
          el('small', {}, FW.count(words, 'слово', 'слова', 'слів') + ' · ~' + estSec + ' с')),
        el('button', { type: 'button', class: 'st-beat-text', title: 'Змінити текст', onclick: e => FW.busy(e.currentTarget, edit) }, sceneText),
        box('u2-beat-actions', playBtn, FW.btn('Текст', edit, 'edit', 'small ghost')), slot);
    });
    return K.group('Сцени · ' + lines.length, box('sm-scenes', cards));
  }

  // The text of one scene, saved the same way as in the script studio. The revision guards a stale page.
  async function editLine(ctx, line, slot) {
    if (slot.firstChild) return slot.replaceChildren();
    const variant = ctx.data.script.variant_id;
    const { edit } = await FW.get(FW.scriptEditor.storyPath(variant));
    const idx = (edit?.scenes || []).findIndex(s => (s.narration || '').trim() === line);
    if (idx < 0) throw Error('Текст уже змінено. Відкрийте вікно ще раз');
    const area = el('textarea', { class: 'u2-note-input', maxlength: 600, 'aria-label': 'Текст сцени ' + (idx + 1) });
    area.value = line;
    const save = FW.btn('Зберегти текст', async () => {
      const narration = area.value.trim();
      if (!narration || narration === line) return slot.replaceChildren();
      await FW.send('studio/script/scene', { variant_id: variant, revision: edit.revision, scene_idx: idx, narration, shot_id: '' },
        'Текст сцени збережено', 'PUT');
      const keep = ctx.changes();
      await ctx.reload();
      for (const [key, value] of Object.entries(keep)) ctx.set(key, value);
      if (Object.keys(keep).length) ctx.redraw('settings');
    }, 'check', 'small');
    slot.replaceChildren(box('u2-inline-edit', area, box('u2-actions', save, FW.btn('Скасувати', () => slot.replaceChildren(), null, 'small ghost'))));
    area.focus();
  }

  function output(ctx) {
    ctx.smStop?.();
    if (ctx.smWait?.node !== ctx.node || ctx.smWait?.version !== ctx.version) ctx.smWait = null;
    const t = ctx.test?.data;
    if (t?.audio && t !== ctx.smSeen) Object.assign(ctx, { smSeen: t, preview: t, smBrand: ctx.node.brand_id, smScene: null });
    if (ctx.preview && ctx.smBrand !== ctx.node.brand_id) { ctx.preview = null; ctx.smScene = null; }
    const cur = ctx.preview || ctx.data.last;
    const wait = ctx.smWait && box('ns-test running', el('i', { class: 'dot blue pulse' }), el('span', {}, 'Синтез семпла'));
    if (wait) return [K.testResult(ctx), wait];
    if (!cur) return [K.testResult(ctx), K.empty('Ще немає озвучки', !ctx.renderer.quiet || ctx.panel.dialog.dataset.inputs === 'open' ? K.note('Виберіть голос і натисніть «Прослухати фразу»') : FW.btn('Прослухати фразу', () => listen(ctx, ctx.draft.tts_engine), 'play')), sceneList(ctx, null)];
    return [K.testResult(ctx), view(ctx, cur, cur === ctx.preview)];
  }

  function view(ctx, cur, sample) {
    const ms = cur.duration_ms || 0;
    const mix = cur.kind === 'mix';
    const measured = sample || cur.vad_known;
    const trimmed = cur.trimmed_ms || 0;
    const trimmedText = !measured ? null : trimmed === 0 ? '0 мс' : trimmed < 1000 ? trimmed + ' мс' : M.sec(trimmed);
    const hasAudio = Boolean((cur.audio && ms > 0) || cur.lufs != null);
    const lufsText = hasAudio ? (cur.lufs != null ? Number(cur.lufs) : Number(ctx.draft.voice_lufs || -14)).toFixed(1).replace('-', '−') : null;
    const stats = K.stats(
      K.stat('Довжина', ms > 0 ? M.sec(ms) : null),
      K.stat('Вирізано', trimmedText),
      K.stat('Пауз', measured ? (cur.vad_cuts?.length ?? 0) : null),
      K.stat('LUFS', lufsText)
    );
    const scenes = sceneList(ctx, sample ? ctx.smScene : null);
    const diff = measured && trimmed > 0 && ms > 0 && el('small', { class: 'u2-vad-diff', title: 'До → після обрізання пауз' }, M.sec(ms + trimmed) + ' → ' + M.sec(ms));
    if (!cur.audio || ms <= 0) return box('sm-voice-out', diff, stats, K.empty('Аудіофайл недоступний'), scenes);
    const cuts = (cur.vad_cuts || []).filter(([at, cut]) => at >= 0 && at <= ms && cut > 0).sort((a, b) => a[0] - b[0]);
    const player = wave(ctx, cur, ms, sample, cuts);
    const engine = cur.engine === 'edge-tts' ? 'Edge' : ENGINES.find(([key]) => cur.engine === key)?.[1] || FW.human(cur.engine);
    const spare = cur.fallbacks?.length > 0 && K.note('Резервний рушій', 'warn');
    if (spare) spare.title = cur.fallbacks.map(FW.human).join('\n');
    return box('sm-voice-out',
      box('sm-player', player.button,
        box('st-grow', el('strong', {}, sample ? 'Проба голосу' : mix ? 'Звук відео' : 'Остання озвучка'),
          el('small', { class: 'ellipsis', title: cur.voice || null }, [engine, cur.voice].filter(Boolean).join(' · '))),
        box('sm-player-time', player.clock, diff)),
      player.node, stats, spare, scenes);
  }

  // Mirrored bars from the centre line; the played part turns blue through a clip rectangle that
  // follows the audio clock. Shaded zones mark where the VAD removed a pause.
  function wave(ctx, cur, ms, sample, cuts) {
    // The adapter reports [splice on the shortened recording, removed length].
    // Recover the source scale so the removed time never covers spoken waveform bars.
    const W = 960, H = 96, mid = H / 2, span = ms;
    const source = t => cuts.reduce((v, [at, cut]) => v + (t >= at ? cut : 0), t);
    const playback = t => cuts.reduce((v, [at, cut]) => v - Math.min(cut, Math.max(0, v - at)), t);
    const original = source(ms);
    const d = M.bars(cur.peaks || [], f => source(f * ms) / original);
    const clipId = 'sm-clip-' + (++seq);
    const played = svg('rect', { x: 0, y: 0, width: 0, height: H });
    const head = svg('line', { class: 'sm-head', x1: 0, x2: 0, y1: 0, y2: H });
    let removed = 0;
    const zones = cuts.map(([at, cut]) => {
      const start = at + removed;
      removed += cut;
      return svg('rect', { class: 'sm-cut', x: start / original * W, y: 0, width: cut / original * W, height: H },
        svg('title', {}, K.time(start) + '–' + K.time(start + cut) + ' · −' + cut + ' мс'));
    });
    const graph = svg('svg', { class: 'sm-wave', viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', role: 'slider', tabindex: 0,
      'aria-valuemin': 0, 'aria-valuemax': ms, 'aria-valuenow': 0,
      'aria-label': 'Хвиля озвучки' }, svg('defs', {}, svg('clipPath', { id: clipId }, played)), ...zones,
    svg('line', { class: 'sm-mid', x1: 0, x2: W, y1: mid, y2: mid }), svg('path', { class: 'sm-bars', d }),
    svg('path', { class: 'sm-bars played', d, 'clip-path': `url(#${clipId})` }), head);

    const audio = K.audio(ctx, cur.audio);
    const total = () => Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : span / 1000;
    const clock = el('small', { class: 'sm-clock' }, K.time(0) + ' / ' + K.time(span));
    const button = el('button', { type: 'button', class: 'btn icon-only sm-play', 'aria-label': 'Відтворити', title: 'Відтворити' }, icon('play', 20));
    let raf = 0;
    const paint = () => {
      const current = Math.min(1, audio.currentTime / total()) * ms;
      const x = source(current) / original * W;
      graph.setAttribute('aria-valuenow', Math.round(current));
      graph.setAttribute('aria-valuetext', K.time(current));
      played.setAttribute('width', x);
      head.setAttribute('x1', x);
      head.setAttribute('x2', x);
      clock.textContent = K.time(audio.currentTime * 1000) + ' / ' + K.time(total() * 1000);
    };
    const loop = () => { paint(); raf = audio.paused ? 0 : requestAnimationFrame(loop); };
    const glyph = (name, title) => { button.replaceChildren(icon(name, 20)); button.title = title; button.setAttribute('aria-label', title); };
    const toggle = () => audio.paused ? audio.play().catch(error => {
      if (error.name !== 'AbortError' && graph.isConnected) FW.toast('Аудіо не відтворено', 'bad');
    }) : audio.pause();
    const seek = f => { audio.currentTime = Math.max(0, Math.min(1, f)) * total(); paint(); };
    audio.addEventListener('play', () => { glyph('pause', 'Пауза'); cancelAnimationFrame(raf); raf = requestAnimationFrame(loop); });
    audio.addEventListener('pause', () => { glyph('play', 'Відтворити'); cancelAnimationFrame(raf); paint(); });
    audio.addEventListener('loadedmetadata', paint);
    audio.addEventListener('seeked', paint);
    button.addEventListener('click', toggle);
    M.drag(graph, f => seek(playback(f * original) / ms));
    graph.addEventListener('keydown', e => {
      if (e.key === 'Home' || e.key === 'End') { e.preventDefault(); seek(e.key === 'Home' ? 0 : 1); }
      const step = { ArrowLeft: -2, ArrowRight: 2, ArrowDown: -2, ArrowUp: 2 }[e.key];
      if (step) { e.preventDefault(); seek((audio.currentTime + step) / total()); }
      if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); toggle(); }
    });
    ctx.smStop = () => {
      cancelAnimationFrame(raf);
      audio.pause();
      audio.removeAttribute('src');
      audio.load();
      ctx.smStop = null;
    };
    ctx.cleanup(() => cancelAnimationFrame(raf));
    if (sample && ctx.smPlay) { ctx.smPlay = false; toggle(); }
    const note = cuts.length > 0 && K.note('Затемнено вирізані паузи');
    return { node: box('sm-wave-box', graph, M.ruler(original), note), clock, button };
  }

  FW.registerNodeStudio('voice', { quiet: true, title: 'Озвучка', icon: 'mic', input, settings, output, update: (ctx, key) => {
    if (ctx.smWait || ctx.preview) {
      ctx.smWait = ctx.preview = null;
      ctx.redraw('output');
    }
    if (key === 'tts_engine' || key === 'voice_id') ctx.redraw('settings');
  } });
})();
