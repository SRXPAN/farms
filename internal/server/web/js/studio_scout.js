'use strict';
// Node Studio «Пошук + Vision»: shot length and the duplicate threshold over the real wall of found
// shots. Moving a slider re-colours the wall and the legend at once: no request, no image reload.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit, H = FW.scoutHints;
  const refs = new WeakMap(); // ctx -> { countsUI, thumbs, listening }
  const LIMITS = { shot_min_ms: [1000, 4000], shot_max_ms: [2000, 8000], hash_distance: [0, 16], min_scene_sec: [0.5, 5.0] };
  const limit = (ctx, key) => ctx.caps.limits?.[key] || LIMITS[key];
  const sec = ms => ((Number(ms) || 0) / 1000).toFixed(1) + ' с';

  // Match testScout: duration failures count as short/long even if Vision also rejected the shot.
  const buckets = {
    accepted: ['ok', 'Прийнято'], duplicate: ['muted', 'Дублі'], rejected: ['bad', 'Брак'], pending: ['warn', 'Без оцінки'],
    short: ['bad', 'Надто короткі'], long: ['bad', 'Надто довгі'], excluded: ['muted', 'Без стоків']
  };
  const stock = s => s.source === 'pexels' || s.source === 'pixabay';
  const judge = (s, d) => {
    if (s.duration_ms < d.shot_min_ms) return ['short', 'Коротший за ' + sec(d.shot_min_ms)];
    if (s.duration_ms > d.shot_max_ms) return ['long', 'Довший за ' + sec(d.shot_max_ms)];
    if (s.is_clean === false) return ['rejected', 'Відхилено' + (s.manual ? ' вручну' : ' Vision')];
    if (!d.stock_search && stock(s)) return ['excluded', 'Стоки вимкнено'];
    if (H.isDup(s, d.hash_distance)) {
      const dist = Number.isInteger(s.hash_distance) && s.hash_distance >= 0 ? ' · відстань ' + s.hash_distance : '';
      return ['duplicate', 'Дубль' + dist];
    }
    if (s.is_clean == null) return ['pending', 'Ще не перевірено'];
    return ['accepted', s.manual ? 'Прийнято вручну' : 'Прийнято'];
  };

  const topicOf = (ctx, id = ctx.data.topic_id) =>
    (D.topics?.topics || []).find(t => t.id === id) || (ctx.data.topics || []).find(t => t.id === id) || null;

  const ensureRunListener = ctx => {
    const prev = refs.get(ctx);
    if (prev?.listening) return;
    const unsub = FW.on('run', run => {
      if (!run.running && /Scout/i.test(run.kind || '') && ctx.panel.dialog.open) ctx.reload();
    });
    ctx.cleanup(unsub);
    refs.set(ctx, { ...prev, listening: true });
  };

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

  const topicRow = (ctx, t) => {
    const breakdown = t.clean + '/' + t.rejected + '/' + t.untagged;
    return el('button', { type: 'button', class: 'st-topic', 'aria-pressed': String(t.id === ctx.data.topic_id), onclick: pick(ctx, t.id) },
      box('st-row', el('span', { class: 'st-grow' }, t.query),
        el('small', { title: 'Чисті / брак / без оцінки' }, breakdown)),
      bar('st-seg3', [['ok', t.clean, 'Чисті'], ['bad', t.rejected, 'Відкинуті'], ['warn', t.untagged, 'Не перевірені']]));
  };

  const input = ctx => {
    ensureRunListener(ctx);
    const topics = ctx.data.topics || [];
    const active = topicOf(ctx);
    return [
      topics.length
        ? K.group('Теми · ' + topics.length, box('st-topics', topics.map(t => topicRow(ctx, t))))
        : K.empty('Немає тем'),
      FW.scoutBar.topicBar(ctx, active, ctx.data.shots || [])
    ];
  };

  // ---------- Налаштування ----------
  // The node knows only whether any library is connected; the checks of the program name them.
  const stockKeys = ctx => {
    const ok = name => (D.doctor?.checks || []).find(c => c.name === name)?.status === 'OK';
    const keys = { pexels: ok('stocks:pexels'), pixabay: ok('stocks:pixabay') };
    return !ctx.caps.stocks ? {} : keys.pexels || keys.pixabay ? keys : null;
  };
  // What the limits do to the shots. Duplicates and rejects are counted by the filter of the gallery.
  const counterStrip = () => {
    const countsUI = {};
    const items = Object.entries(buckets).filter(([k]) => !['duplicate', 'rejected'].includes(k)).map(([k, [tone, full]]) => {
      const num = countsUI[k] = el('b', {}, '0');
      return el('span', {}, el('i', { class: 'dot ' + tone }), el('span', { class: 'ellipsis' }, full), num);
    });
    return [box('u2-strip', items), countsUI];
  };

  const settings = ctx => {
    const d = ctx.draft;
    const [loMin, loMax] = limit(ctx, 'shot_min_ms');
    const [hiMin, hiMax] = limit(ctx, 'shot_max_ms');
    const [hMin, hMax] = limit(ctx, 'hash_distance');
    const [scMin, scMax] = limit(ctx, 'min_scene_sec');
    // One track for both ends; each end keeps the range the store accepts.
    const length = K.range2({ label: 'Довжина плану', low: d.shot_min_ms, high: d.shot_max_ms, min: loMin, max: hiMax, step: 100, gap: 100, format: sec,
      onInput: (lo, hi) => {
        const [a, b] = length.querySelectorAll('input[type=range]');
        if (lo > loMax) { a.value = loMax; a.dispatchEvent(new Event('input')); return; }
        if (hi < hiMin) { b.value = hiMin; b.dispatchEvent(new Event('input')); return; }
        if (lo !== ctx.draft.shot_min_ms) ctx.set('shot_min_ms', lo);
        if (hi !== ctx.draft.shot_max_ms) ctx.set('shot_max_ms', hi);
      } });
    const [strip, countsUI] = counterStrip();
    const prev = refs.get(ctx);
    refs.set(ctx, { ...prev, countsUI });
    if (prev?.thumbs) reclass(ctx);
    const canFilter = (ctx.data.shots || []).some(stock);
    const vFrames = String(d.vision_frames ?? 3);
    const stocks = K.group('Безкоштовні відео', K.toggle('Шукати на Pexels і Pixabay', d.stock_search, v => ctx.set('stock_search', v),
      { disabled: !ctx.caps.stocks && !canFilter }),
    !ctx.caps.stocks && canFilter && K.note('Лише збережені кадри'), K.stocksLine(ctx, stockKeys(ctx)));
    return [
      FW.expert() ? null : [stocks, K.group('Кадри', length)],
      K.more(ctx, 'Більше налаштувань', K.group('Відбір кадрів', FW.expert() && length,
        K.slider({ label: 'Схожі кадри', value: d.hash_distance, min: hMin, max: hMax, step: 1, marks: ['точний збіг', 'більше дублів'], onInput: v => ctx.set('hash_distance', v) }),
        strip),
      K.group('Розпізнавання',
        K.slider({ label: 'Мін. сцена', value: d.min_scene_sec ?? 1.5, min: scMin, max: scMax, step: 0.1,
          format: v => Number(v).toFixed(1) + ' с', onInput: v => ctx.set('min_scene_sec', Number(v.toFixed(1))) }),
        K.toggle('Фільтр чорних переходів', d.filter_black ?? true, v => ctx.set('filter_black', v)),
        el('span', { class: 'ns-label' }, 'Скільки кадрів дивиться ШІ'),
        K.segmented('Скільки кадрів дивиться ШІ', [['1', '1'], ['2', '2'], ['3', '3']], vFrames, v => ctx.set('vision_frames', Number(v))))),
      FW.expert() && stocks
    ];
  };

  // ---------- Результат ----------
  const reclass = ctx => {
    const { thumbs = [], countsUI = {}, wall } = refs.get(ctx) || {};
    const thr = ctx.draft.hash_distance ?? 6;
    const counts = Object.fromEntries(Object.keys(buckets).map(key => [key, 0]));
    for (const [fig, s] of thumbs) {
      const [key, verdict] = judge(s, ctx.draft);
      counts[key]++;
      const source = stock(s) ? (s.source === 'pexels' ? 'Pexels' : 'Pixabay') : '';
      const tip = [source, verdict, H.title(s, thr)].filter(Boolean).join(' · ');
      fig.className = 'ns-thumb st-shot';
      fig.title = tip;
      fig.setAttribute('aria-label', sec(s.duration_ms) + ' · ' + tip);
      H.update(fig, s, thr);
      fig.sync(buckets[key][0], verdict);
    }
    for (const [k, num] of Object.entries(countsUI)) num.textContent = counts[k];
    wall?._refreshFilter?.();
  };

  const open = (ctx, shot) => {
    const topic = topicOf(ctx);
    const modalFn = FW.scoutModal?.openShotModal;
    if (modalFn) {
      const thr = ctx.draft.hash_distance ?? 6;
      const [key, verdict] = judge(shot, ctx.draft);
      modalFn({
        ctx, shot, topic, verdict, tone: buckets[key][0],
        thr, sec, mark: clean => mark(ctx, shot, clean)
      });
      return;
    }
    if (topic) FW.openGallery(topic, shot.id);
  };

  const uploadFiles = async (ctx, topic, fileList, zone, label) => {
    const files = Array.from(fileList || []);
    const mp4s = files.filter(f => /\.mp4$/i.test(f.name) || f.type === 'video/mp4');
    if (!mp4s.length) {
      if (files.length) FW.toast('Підтримуються лише файли .mp4', 'bad');
      return;
    }
    let uploaded = 0;
    const idle = label.textContent;
    zone.setAttribute('aria-busy', 'true');
    try {
      for (const file of mp4s) {
        label.textContent = mp4s.length > 1 ? `Завантаження ${uploaded + 1}/${mp4s.length}…` : 'Завантаження…';
        const fd = new FormData();
        fd.append('file', file);
        const res = await fetch('/api/topics/' + encodeURIComponent(topic.id) + '/shots/upload', {
          method: 'POST', headers: { 'X-Factory-UI': '1' }, body: fd
        });
        const body = await res.json().catch(() => null);
        if (!res.ok) throw Error(body?.error || 'Не вдалося завантажити кадр.');
        uploaded++;
      }
      FW.toast(uploaded === 1 ? 'Кадр завантажено' : `Завантажено кадрів: ${uploaded}`);
      await ctx.reload();
    } catch (err) {
      FW.toast(FW.errorText ? FW.errorText(err) : String(err?.message || err), 'bad');
      if (uploaded > 0) await ctx.reload();
    } finally {
      zone.removeAttribute('aria-busy');
      label.textContent = idle;
    }
  };

  const dropZone = (ctx, topic) => {
    const inputEl = el('input', { type: 'file', accept: '.mp4,video/mp4', multiple: true, hidden: true });
    const label = el('span', {}, 'Додати MP4');
    const zone = el('div', { class: 'u2-drop', role: 'button', tabindex: 0, 'aria-label': 'Завантажити MP4 кадр' },
      FW.icon('film', 16), label, inputEl);
    const pickFile = () => { if (!zone.hasAttribute('aria-busy')) inputEl.click(); };
    zone.addEventListener('click', e => { if (e.target !== inputEl) pickFile(); });
    zone.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pickFile(); } });
    inputEl.addEventListener('change', () => { uploadFiles(ctx, topic, inputEl.files, zone, label); inputEl.value = ''; });
    zone.addEventListener('dragover', e => { e.preventDefault(); zone.classList.add('over'); });
    zone.addEventListener('dragleave', e => { if (!zone.contains(e.relatedTarget)) zone.classList.remove('over'); });
    zone.addEventListener('drop', e => {
      e.preventDefault();
      zone.classList.remove('over');
      if (!zone.hasAttribute('aria-busy')) uploadFiles(ctx, topic, e.dataTransfer?.files, zone, label);
    });
    return zone;
  };

  const togglePin = async (ctx, s) => {
    const next = !s.pin_hook;
    await FW.send('shots/' + encodeURIComponent(s.id) + '/pin', { pinned: next },
      next ? 'Кадр закріплено на старт' : 'Закріплення знято');
    await ctx.reload();
  };

  const deleteShot = async (ctx, s) => {
    if (!await FW.confirm('Видалити кадр?', 'Спільні файли залишаться.', 'Видалити', true)) return;
    await FW.send('shots/' + encodeURIComponent(s.id), {}, 'Кадр видалено', 'DELETE');
    await ctx.reload();
  };

  // Reject or bring back one shot: counters, the filter and the card follow without a reload.
  const mark = async (ctx, s, clean) => {
    const before = s.is_clean;
    if (before === clean) return;
    await FW.send('shots/' + encodeURIComponent(s.id) + '/mark', { clean }, clean ? 'Кадр повернуто' : 'Кадр відправлено у брак');
    s.is_clean = clean;
    s.manual = true;
    const t = (ctx.data.topics || []).find(x => x.id === ctx.data.topic_id);
    if (t) {
      const from = before === true ? 'clean' : before === false ? 'rejected' : 'untagged', to = clean ? 'clean' : 'rejected';
      if (t[from] > 0) t[from]--;
      t[to] = (t[to] || 0) + 1;
      ctx.redraw('input');
    }
    reclass(ctx);
    FW.refresh?.().catch(() => {});
  };

  const shotMetaText = s => {
    const parts = [];
    if (Array.isArray(s.visual_tags) && s.visual_tags.length) parts.push(s.visual_tags.join(', '));
    if (!parts.length && stock(s)) parts.push(s.source === 'pexels' ? 'Pexels' : 'Pixabay');
    return parts.join(' · ');
  };

  const shotCard = (ctx, s) => {
    const go = () => open(ctx, s);
    const fig = K.thumb(s.thumb, 'Кадр', '', { role: 'button', tabindex: 0, onclick: go,
      onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } });
    H.draw(fig, s, ctx.draft.hash_distance ?? 6);
    fig.append(el('span', { class: 'st-play', 'aria-hidden': 'true' }, FW.icon('play', 20)), el('span', { class: 'time-plate' }, sec(s.duration_ms)));
    if (s.usage_count > 0) fig.append(el('span', { class: 'st-plate st-uses', title: 'Використано у відео' }, '×' + s.usage_count));
    if (s.pin_hook) fig.append(el('span', { class: 'st-plate u2-pin-badge', title: 'Закріплено на старт' }, FW.icon('pin', 12), 'Старт'));
    const tags = shotMetaText(s), state = el('span', { class: 'badge' });
    const pinBtn = FW.btn(null, () => togglePin(ctx, s), 'pin', 'icon-only small ghost', { 'aria-label': 'На старт', 'aria-pressed': String(Boolean(s.pin_hook)) });
    const markBtn = el('button', { type: 'button', class: 'btn small ghost u2-reject-btn',
      onclick: e => FW.busy(e.currentTarget, () => mark(ctx, s, s.is_clean === false)) });
    const wrap = box('u2-shot-wrap', fig, state, el('small', { class: 'ellipsis', title: tags }, tags),
      box('u2-shot-btns', FW.ib('Переглянути', 'play', go, 'small'), markBtn, pinBtn, FW.ib('Видалити', 'trash', () => deleteShot(ctx, s), 'small')));
    // Called by reclass: the card shows the verdict of the draft limits and the saved mark.
    fig.sync = (tone, verdict) => {
      const out = s.is_clean === false;
      wrap.classList.toggle('rejected', out);
      state.className = 'badge ' + (tone === 'muted' ? '' : tone);
      state.replaceChildren(el('i', { class: 'dot ' + tone }), el('span', { class: 'ellipsis' }, verdict));
      markBtn.replaceChildren(FW.icon(out ? 'refresh' : 'close', 16), out ? 'Повернути' : 'У брак');
      markBtn.title = out ? 'Зробити кадр придатним' : 'Відправити у брак';
      pinBtn.disabled = !s.pin_hook && (s.is_clean !== true || s.usage_count >= 3);
      pinBtn.title = s.pin_hook ? 'Зняти з початку відео' : 'На старт';
    };
    return [fig, s, wrap];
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
    const cards = shots.map(s => shotCard(ctx, s));
    const wall = shots.length ? box('u2-wall', cards.map(([, , wrap]) => wrap)) : null;
    refs.set(ctx, { ...refs.get(ctx), thumbs: cards.map(([fig, s]) => [fig, s]), wall });
    reclass(ctx);
    const barNodes = (shots.length || topic) && FW.scoutBar?.galleryBar
      ? FW.scoutBar.galleryBar({ ctx, topic, shots, cards, wall })
      : [];
    return [
      K.testResult(ctx),
      testBar(ctx.test?.data),
      topic && dropZone(ctx, topic),
      ...(Array.isArray(barNodes) ? barNodes : [barNodes]),
      wall ? K.group((topic?.query || 'Кадри') + ' · ' + shots.length, wall)
        : topic ? K.empty('Кадрів для цієї теми ще немає', FW.btn('Знайти кадри', () => FW.scout(topic), 'search'))
          : K.empty('Немає кадрів', K.note('Спершу додайте тему ліворуч'))
    ];
  };

  FW.registerNodeStudio('scout', { title: 'Кадри', icon: 'search', input, settings, output, update: reclass });
})();
