'use strict';
// Node Studio «Пошук + Vision»: shot length and the duplicate threshold over the real wall of found
// shots. Moving a slider re-colours the wall and the legend at once: no request, no image reload.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const refs = new WeakMap(); // ctx -> { tiles, thumbs }
  const LIMITS = { shot_min_ms: [1000, 4000], shot_max_ms: [2000, 8000], hash_distance: [0, 16] };
  const limit = (ctx, key) => ctx.caps.limits?.[key] || LIMITS[key];
  const sec = ms => ((Number(ms) || 0) / 1000).toFixed(1) + ' с';

  // The verdict of one shot under the settings on screen: [frame tone, tooltip, legend bucket].
  const judge = (s, d) => {
    if (s.is_clean === false) return ['bad', 'Відкинуто Vision', 'rejected'];
    if (s.duration_ms < d.shot_min_ms) return ['bad', 'Коротший за ' + sec(d.shot_min_ms), 'rejected'];
    if (s.hash_distance >= 0 && s.hash_distance <= d.hash_distance) return ['muted', 'Дубль · Hamming ' + s.hash_distance, 'duplicate'];
    if (s.is_clean == null) return ['warn', 'Ще не перевірено', 'untagged'];
    return ['ok', s.manual ? 'Прийнято вручну' : 'Прийнято', 'accepted'];
  };

  const topicOf = (ctx, id = ctx.data.topic_id) =>
    (D.topics?.topics || []).find(t => t.id === id) || (ctx.data.topics || []).find(t => t.id === id) || null;

  // ---------- Вхід ----------
  const pick = (ctx, id) => async () => {
    if (id === ctx.data.topic_id) return;
    if (ctx.dirty && !await FW.confirm('Змінити тему без збереження?', '', 'Змінити', true)) return;
    ctx.reload({ topic: id });
  };

  // Proportional bar from [[tone, count, label]]; widths go through the CSSOM (CSP).
  const bar = (cls, parts) => box(cls, parts.map(([tone, n, label]) => {
    const seg = el('i', { class: tone, title: label + ' · ' + (n || 0) });
    seg.style.flexGrow = String(n || 0);
    return seg;
  }));

  const topicRow = (ctx, t) => el('button', { type: 'button', class: 'st-topic', 'aria-pressed': String(t.id === ctx.data.topic_id), onclick: pick(ctx, t.id) },
    box('st-row', el('span', { class: 'ellipsis', title: t.query }, t.query), el('small', {}, t.clean + t.rejected + t.untagged)),
    bar('st-seg3', [['ok', t.clean, 'Чисті'], ['bad', t.rejected, 'Відкинуті'], ['warn', t.untagged, 'Не перевірені']]));

  const input = ctx => {
    const topics = ctx.data.topics || [];
    const addTopic = async () => {
      await FW.topicForm(created => ctx.reload(created?.id ? { topic: created.id } : {}));
      FW.studioFormBrand?.(ctx.node?.brand_id);
    };
    return [
      topics.length ? K.group('Теми · ' + topics.length, box('st-topics', topics.map(t => topicRow(ctx, t))))
        : K.empty('Немає тем', FW.btn('Тема', addTopic, 'plus')),
      box('st-row', el('i', { class: 'dot' + (ctx.caps.stocks ? ' ok' : '') }), K.note(ctx.caps.stocks ? 'Стоки підключено' : 'Стоки без ключа'))
    ];
  };

  // ---------- Налаштування ----------
  const paintLegend = ctx => {
    const tiles = refs.get(ctx)?.tiles;
    if (!tiles) return;
    const n = { accepted: 0, duplicate: 0, rejected: 0, untagged: 0 };
    for (const s of ctx.data.shots || []) n[judge(s, ctx.draft)[2]]++;
    for (const [k, tile] of Object.entries(tiles)) tile.querySelector('b').textContent = n[k];
    tiles.untagged.hidden = n.untagged === 0;
  };

  const settings = ctx => {
    const d = ctx.draft;
    const [loMin, loMax] = limit(ctx, 'shot_min_ms');
    const [hiMin, hiMax] = limit(ctx, 'shot_max_ms');
    const [hMin, hMax] = limit(ctx, 'hash_distance');
    // One track for both ends; each end keeps the range the store accepts.
    const length = K.range2({ label: 'Довжина плану', low: d.shot_min_ms, high: d.shot_max_ms, min: loMin, max: hiMax, step: 100, gap: 500, format: sec,
      onInput: (lo, hi) => {
        const [a, b] = length.querySelectorAll('input[type=range]');
        if (lo > loMax) { a.value = loMax; a.dispatchEvent(new Event('input')); return; }
        if (hi < hiMin) { b.value = hiMin; b.dispatchEvent(new Event('input')); return; }
        if (lo !== ctx.draft.shot_min_ms) ctx.set('shot_min_ms', lo);
        if (hi !== ctx.draft.shot_max_ms) ctx.set('shot_max_ms', hi);
      } });
    const tiles = { accepted: K.stat('Прийнято', 0, 'ok'), duplicate: K.stat('Дублі', 0, 'st-dup'), rejected: K.stat('Відкинуто', 0, 'bad'), untagged: K.stat('Не перевірено', 0, 'warn') };
    refs.set(ctx, { ...refs.get(ctx), tiles });
    paintLegend(ctx);
    return [
      K.group('Кадри', length,
        K.slider({ label: 'Поріг схожості', value: d.hash_distance, min: hMin, max: hMax, step: 1, marks: ['суворо', 'м’яко'], onInput: v => ctx.set('hash_distance', v) }),
        K.stats(...Object.values(tiles))),
      K.group('Стоки', K.toggle('Стоки Pexels/Pixabay', d.stock_search, v => ctx.set('stock_search', v),
        { disabled: !ctx.caps.stocks, hint: ctx.caps.stocks ? '' : 'Немає ключа' }))
    ];
  };

  // ---------- Результат ----------
  const reclass = ctx => {
    for (const [fig, s] of refs.get(ctx)?.thumbs || []) {
      const [tone, tip] = judge(s, ctx.draft);
      fig.className = 'ns-thumb st-shot ' + tone;
      fig.title = tip;
      fig.setAttribute('aria-label', sec(s.duration_ms) + ' · ' + tip);
    }
  };

  const open = (ctx, shot) => {
    const topic = topicOf(ctx);
    if (topic) FW.openGallery(topic, shot.id);
  };

  // Totals of the node test over every topic of the brand.
  const testBar = data => {
    if (!data || typeof data !== 'object' || !('accepted' in data)) return null;
    const parts = [['ok', data.accepted, 'Прийнято'], ['muted', data.duplicate, 'Дублі'], ['bad st-light', data.short, 'Короткі'], ['bad', data.rejected, 'Відкинуто']];
    return parts.some(p => p[1] > 0) ? bar('st-bar4', parts) : null;
  };

  const output = ctx => {
    const shots = ctx.data.shots || [];
    const topic = topicOf(ctx);
    const thumbs = shots.map(s => {
      const go = () => open(ctx, s);
      const fig = K.thumb(s.thumb, 'Кадр', '', { role: 'button', tabindex: 0, onclick: go,
        onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } });
      fig.append(el('span', { class: 'st-dur' }, sec(s.duration_ms)));
      if (s.usage_count > 0) fig.append(el('span', { class: 'st-uses', title: 'Використано у відео' }, '×' + s.usage_count));
      return [fig, s];
    });
    refs.set(ctx, { ...refs.get(ctx), thumbs });
    reclass(ctx);
    return [
      K.testResult(ctx),
      testBar(ctx.test?.data),
      shots.length ? K.group((topic?.query || 'Кадри') + ' · ' + shots.length, box('st-wall', thumbs.map(([fig]) => fig)))
        : K.empty('Немає кадрів', topic && FW.btn('Знайти', () => FW.scout(topic), 'search'))
    ];
  };

  const update = ctx => { reclass(ctx); paintLegend(ctx); };

  FW.registerNodeStudio('scout', { title: 'Пошук + Vision', icon: 'search', input, settings, output, update });
})();
