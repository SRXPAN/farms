'use strict';
// Node Studio «Сценарій»: duration budget, CTA balance and the model that writes the storyboard.
// Switching 40 s / 70 s moves the norm zones under the last real script at once.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const meterHosts = new WeakMap(); // ctx -> the node holding the word and scene meters
  const CYCLE = 5; // one 80/20 rotation: four organic videos, the fifth sells (monetize.CarriesCTA)
  const OFFERS = { ratio_80_20: 1, always: CYCLE, off: 0 };
  const presetOf = ctx => (ctx.data.presets || []).find(p => p.id === ctx.draft.target_duration_preset) || null;
  const span = (pair, unit = '') => Array.isArray(pair) ? pair[0] + '–' + pair[1] + unit : '—';

  // ---------- Вхід ----------
  const input = ctx => {
    const topics = (D.topics?.topics || []).filter(t => t.brand_id === ctx.node.brand_id);
    const clean = topics.length ? Math.max(...topics.map(t => t.shots_clean || 0)) : null;
    const need = presetOf(ctx)?.scenes?.[0] ?? 0;
    const cta = ctx.data.cta || {};
    return [
      K.stats(K.stat('Чисті плани', clean, clean == null ? '' : clean >= need ? 'ok' : 'warn'),
        K.stat('Пам’ять кутів', topics.length ? FW.sum(topics, 'angles_used') : null)),
      K.group('CTA', box('row',
        FW.pill('Текст', cta.text ? 'ok' : '', { title: cta.text ? 'Текст CTA є' : 'Немає тексту CTA' }),
        FW.pill('Офер', cta.offer ? 'ok' : '', { title: cta.offer ? 'Посилання є' : 'Немає посилання' })))
    ];
  };

  // ---------- Налаштування ----------
  const budget = p => K.stats(K.stat('Слова', span(p?.words)), K.stat('Сцени', span(p?.scenes)), K.stat('Відео', span(p?.video_sec, ' с')));

  // Five cells of one rotation: content in blue, the offer in teal, the next video outlined.
  const paintSplit = (host, ctx) => {
    const mode = ctx.draft.cta_rotation_mode;
    const offers = OFFERS[mode] ?? 0;
    const cta = ctx.data.cta || {};
    const empty = !cta.text && !cta.offer;
    const next = mode === 'ratio_80_20' ? (Number(cta.slot) || 0) % CYCLE : -1;
    host.querySelectorAll('.st-split i').forEach((cell, i) => {
      const offer = i >= CYCLE - offers;
      cell.className = (offer ? 'offer' : 'content') + (offer && empty ? ' void' : '') + (i === next ? ' next' : '');
      cell.title = (offer ? (empty ? 'Немає офера' : 'Офер') : 'Контент') + (i === next ? ' · наступне відео' : '');
    });
    const [content, offer] = host.querySelectorAll('.st-key');
    content.textContent = 'Контент ' + Math.round((CYCLE - offers) / CYCLE * 100) + '%';
    offer.textContent = 'Офер ' + Math.round(offers / CYCLE * 100) + '%';
  };

  const engines = c => [
    { value: 'auto', title: 'Як у .env', note: FW.label(c.routing, c.provider || ''), glyph: 'sliders' },
    { value: 'local', title: 'Локальна LLM', note: '$0' + (c.local_model ? ' · ' + c.local_model : ''), glyph: 'bolt',
      disabled: !c.local, hint: c.local ? c.local_model : 'LM Studio не налаштовано' },
    { value: 'cloud', title: 'Хмарна LLM', note: c.cloud_model || '—', glyph: 'send',
      disabled: !c.cloud, hint: c.cloud ? c.cloud_model : 'Хмару не налаштовано' }
  ];

  const settings = ctx => {
    const d = ctx.draft;
    const budgetHost = box('st-budget', budget(presetOf(ctx)));
    const split = box('st-split-host', box('st-split', Array.from({ length: CYCLE }, () => el('i'))),
      box('st-split-legend', el('span', { class: 'st-key content' }), el('span', { class: 'st-key offer' })));
    paintSplit(split, ctx);
    return [
      K.group('Тривалість', K.segmented('Тривалість', [['short_40s', '40 с'], ['rewards_70s', '70 с']], d.target_duration_preset, v => {
        ctx.set('target_duration_preset', v);
        budgetHost.replaceChildren(budget(presetOf(ctx)));
      }), budgetHost),
      K.group('Баланс CTA', K.choices('Баланс CTA', [{ value: 'ratio_80_20', title: '80 / 20' }, { value: 'always', title: 'Завжди' }, { value: 'off', title: 'Без CTA' }],
        d.cta_rotation_mode, v => { ctx.set('cta_rotation_mode', v); paintSplit(split, ctx); }, { columns: 3 }), split),
      K.group('Рушій', K.choices('Рушій', engines(ctx.caps), d.script_engine, v => ctx.set('script_engine', v), { columns: 3 }))
    ];
  };

  // ---------- Результат ----------
  const beat = (cls, label, ...kids) => box('st-beat ' + cls, el('small', { class: 'st-beat-label' }, label), kids);
  const text = value => el('p', { class: 'st-clamp', title: value || null }, value || '—');

  const board = story => {
    const cards = [
      beat('st-hook', 'Хук 0–3 с', text(story.hook)),
      ...(story.scenes || []).map((s, i) => beat('st-scene', 'Сцена ' + (i + 1), K.thumb(s.thumb, 'Сцена ' + (i + 1)), text(s.text),
        el('small', {}, FW.count(s.words || 0, 'слово', 'слова', 'слів')))),
      el('div', { class: 'st-beat st-cta ' + (story.cta_applied ? 'offer' : 'organic'), title: story.offer_url || null },
        el('small', { class: 'st-beat-label' }, 'CTA'), el('strong', {}, story.cta_applied ? 'Офер' : 'Органіка'))
    ];
    return box('st-board', cards.map((card, i) => box('st-step', i > 0 && el('i', { class: 'st-arrow', 'aria-hidden': 'true' }), card)));
  };

  // A fixed scale for both presets, so switching moves the green zone and not the marker.
  const meter = (label, value, norm, max) => {
    const fits = norm && value >= norm[0] && value <= norm[1];
    const node = K.meter({ label, value, min: 0, max, zones: norm ? [{ from: norm[0], to: norm[1], tone: 'ok' }] : [],
      format: v => norm ? v + ' / ' + span(norm) : String(v), ticks: ['0', String(max)] });
    if (norm) node.classList.add(fits ? 'st-fit' : 'st-miss');
    return node;
  };
  const meters = (ctx, story) => {
    const p = presetOf(ctx), all = ctx.data.presets || [];
    const top = key => Math.max(0, ...all.map(x => x[key]?.[1] || 0));
    const scenes = (story.scenes || []).length;
    return [
      meter('Слова', story.words || 0, p?.words, Math.ceil(Math.max(top('words') * 1.15, (story.words || 0) * 1.1) / 10) * 10),
      meter('Сцени', scenes, p?.scenes, Math.max(top('scenes') + 4, scenes + 2))
    ];
  };

  const output = ctx => {
    const story = ctx.data.story;
    if (!story) return [K.testResult(ctx), K.empty('Ще немає сценарію')];
    const host = box('st-meters', meters(ctx, story));
    meterHosts.set(ctx, host);
    return [
      K.testResult(ctx),
      K.group('Розкадровка', box('split', el('strong', { class: 'ellipsis', title: story.angle || null }, story.angle || 'Останній сценарій'),
        story.model && el('small', { class: 'ellipsis', title: 'Модель' }, story.model)), board(story)),
      host
    ];
  };

  // Only the duration preset changes what the result shows: the meters and the shot need.
  const update = (ctx, key) => {
    if (key !== 'target_duration_preset') return;
    const host = meterHosts.get(ctx);
    if (host && ctx.data.story) host.replaceChildren(...meters(ctx, ctx.data.story));
    ctx.redraw('input');
  };

  FW.registerNodeStudio('script', { title: 'Сценарій', icon: 'script', input, settings, output, update });
})();
