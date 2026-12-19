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

  // Match testScout: duration failures count as short/long even if Vision also rejected the shot.
  const buckets = {
    accepted: ['ok', 'Прийнято'], duplicate: ['muted', 'Дублі'], rejected: ['bad', 'Відкинуто Vision'],
    pending: ['warn', 'Без оцінки'], short: ['bad', 'Надто короткі'], long: ['bad', 'Надто довгі'], excluded: ['muted', 'Без стоків']
  };
  const stock = s => s.source === 'pexels' || s.source === 'pixabay';
  const judge = (s, d) => {
    if (s.duration_ms < d.shot_min_ms) return ['short', 'Коротший за ' + sec(d.shot_min_ms)];
    if (s.duration_ms > d.shot_max_ms) return ['long', 'Довший за ' + sec(d.shot_max_ms)];
    if (s.is_clean === false) return ['rejected', 'Відхилено' + (s.manual ? ' вручну' : ' Vision')];
    if (!d.stock_search && stock(s)) return ['excluded', 'Стоки вимкнено'];
    if (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 && s.hash_distance <= d.hash_distance) {
      return ['duplicate', 'Дубль · відстань ' + s.hash_distance];
    }
    if (s.is_clean == null) return ['pending', 'Ще не перевірено'];
    return ['accepted', s.manual ? 'Прийнято вручну' : 'Прийнято'];
  };

  const topicOf = (ctx, id = ctx.data.topic_id) =>
    (D.topics?.topics || []).find(t => t.id === id) || (ctx.data.topics || []).find(t => t.id === id) || null;

  // ---------- Вхід ----------
  const pick = (ctx, id) => async () => {
    if (id === ctx.data.topic_id) return;
    if (ctx.dirty && !await FW.confirm('Змінити тему без збереження?', '', 'Змінити', true)) return;
    await ctx.reload({ topic: id });
    ctx.panel.body.querySelector('.st-topic[aria-pressed="true"]')?.focus();
  };

  // Proportional bar from [[tone, count, label]]; widths go through the CSSOM (CSP).
  const bar = (cls, parts) => box(cls, parts.map(([tone, n, label]) => {
    const seg = el('i', { class: tone, title: label + ' · ' + (n || 0) });
    seg.style.flexGrow = String(n || 0);
    return seg;
  }));

  const topicRow = (ctx, t) => el('button', { type: 'button', class: 'st-topic', 'aria-pressed': String(t.id === ctx.data.topic_id), onclick: pick(ctx, t.id) },
    box('st-row', el('span', { class: 'st-grow' }, t.query), el('small', {}, t.clean + t.rejected + t.untagged)),
    bar('st-seg3', [['ok', t.clean, 'Чисті'], ['bad', t.rejected, 'Відкинуті'], ['warn', t.untagged, 'Не перевірені']]));

  const input = ctx => {
    const topics = ctx.data.topics || [];
    const addTopic = () => FW.studioAdd(ctx, 'topic');
    return [
      topics.length ? K.group('Теми · ' + topics.length, box('st-topics', topics.map(t => topicRow(ctx, t))),
        box('row', FW.btn('Додати тему', addTopic, 'plus', 'small')))
        : K.empty('Немає тем', FW.btn('Додати тему', addTopic, 'plus')),
      FW.pill(ctx.caps.stocks ? 'Є ключ до стоків' : 'Немає ключа до стоків', ctx.caps.stocks ? 'ok' : '')
    ];
  };

  // ---------- Налаштування ----------
  const stats = keys => keys.map(k => {
    const [tone, label] = buckets[k];
    return [k, K.stat(label, 0, tone === 'muted' ? 'st-dup' : tone)];
  });

  const settings = ctx => {
    const d = ctx.draft;
    const [loMin, loMax] = limit(ctx, 'shot_min_ms');
    const [hiMin, hiMax] = limit(ctx, 'shot_max_ms');
    const [hMin, hMax] = limit(ctx, 'hash_distance');
    // One track for both ends; each end keeps the range the store accepts.
    const length = K.range2({ label: 'Довжина плану', low: d.shot_min_ms, high: d.shot_max_ms, min: loMin, max: hiMax, step: 100, gap: 100, format: sec,
      onInput: (lo, hi) => {
        const [a, b] = length.querySelectorAll('input[type=range]');
        if (lo > loMax) { a.value = loMax; a.dispatchEvent(new Event('input')); return; }
        if (hi < hiMin) { b.value = hiMin; b.dispatchEvent(new Event('input')); return; }
        if (lo !== ctx.draft.shot_min_ms) ctx.set('shot_min_ms', lo);
        if (hi !== ctx.draft.shot_max_ms) ctx.set('shot_max_ms', hi);
      } });
    const verdicts = stats(['accepted', 'duplicate', 'rejected', 'pending']);
    const filtered = stats(['short', 'long', 'excluded']);
    const tiles = Object.fromEntries([...verdicts, ...filtered]);
    refs.set(ctx, { ...refs.get(ctx), tiles });
    const canFilter = (ctx.data.shots || []).some(stock);
    return [
      K.group('Кадри', length,
        K.slider({ label: 'Поріг схожості', value: d.hash_distance, min: hMin, max: hMax, step: 1, marks: ['точний збіг', 'більше дублів'], onInput: v => ctx.set('hash_distance', v) }),
        K.stats(...verdicts.map(([, tile]) => tile)),
        K.stats(...filtered.map(([, tile]) => tile))),
      K.group('Стоки', K.toggle('Pexels та Pixabay', d.stock_search, v => ctx.set('stock_search', v),
        { disabled: !ctx.caps.stocks && !canFilter }),
        !ctx.caps.stocks && K.note(canFilter ? 'Лише збережені кадри' : 'Для пошуку потрібен ключ'))
    ];
  };

  // ---------- Результат ----------
  const reclass = ctx => {
    const { thumbs = [], tiles = {} } = refs.get(ctx) || {};
    const counts = Object.fromEntries(Object.keys(buckets).map(key => [key, 0]));
    for (const [fig, s] of thumbs) {
      const [key, verdict] = judge(s, ctx.draft);
      counts[key]++;
      const source = stock(s) ? (s.source === 'pexels' ? 'Pexels' : 'Pixabay') : '';
      const tip = [source, verdict].filter(Boolean).join(' · ');
      fig.className = 'ns-thumb st-shot ' + buckets[key][0];
      fig.title = tip;
      fig.setAttribute('aria-label', sec(s.duration_ms) + ' · ' + tip);
    }
    for (const [k, tile] of Object.entries(tiles)) tile.querySelector('b').textContent = counts[k];
  };

  const open = (ctx, shot) => {
    const topic = topicOf(ctx);
    if (topic) FW.openGallery(topic, shot.id);
  };

  // The shell passes this topic to the test. Its seven buckets are mutually exclusive.
  const testBar = data => {
    if (data?.accepted == null) return null;
    const parts = Object.entries(buckets).map(([key, [tone, label]]) => [tone, data[key], label]);
    const extra = ['short', 'long', 'excluded', 'pending', 'rejected'].filter(k => data[k] > 0);
    return parts.some(([, n]) => n > 0) && K.group(null, bar('st-bar4', parts),
      extra.length > 0 && K.note(extra.map(k => buckets[k][1] + ' ' + data[k]).join(' · ')));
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
        : topic ? K.empty('Кадрів для цієї теми ще немає', FW.btn('Знайти кадри', () => FW.scout(topic), 'search'))
          : K.empty('Немає кадрів', FW.btn('Створити тему', () => FW.studioAdd(ctx, 'topic'), 'plus'))
    ];
  };

  FW.registerNodeStudio('scout', { title: 'Пошук + Vision', icon: 'search', input, settings, output, update: reclass });
})();
