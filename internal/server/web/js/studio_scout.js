'use strict';
// Node Studio «Пошук + Vision»: shot length and the duplicate threshold over the real wall of found
// shots. Moving a slider re-colours the wall and the legend at once: no request, no image reload.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const refs = new WeakMap(); // ctx -> { countsUI, thumbs, listening }
  const LIMITS = { shot_min_ms: [1000, 4000], shot_max_ms: [2000, 8000], hash_distance: [0, 16], min_scene_sec: [0.5, 5.0] };
  const limit = (ctx, key) => ctx.caps.limits?.[key] || LIMITS[key];
  const sec = ms => ((Number(ms) || 0) / 1000).toFixed(1) + ' с';

  // Match testScout: duration failures count as short/long even if Vision also rejected the shot.
  const buckets = {
    accepted: ['ok', 'Прийнято', 'прийнято'], duplicate: ['muted', 'Дубль', 'дублів'],
    rejected: ['bad', 'Відкинуто Vision', 'браку'], pending: ['warn', 'Без оцінки', 'без оцінки'],
    short: ['bad', 'Надто короткі', 'коротких'], long: ['bad', 'Надто довгі', 'довгих'],
    excluded: ['muted', 'Без стоків', 'без стоків']
  };
  const isDupShot = (s, thr = 6) =>
    s.text_hint?.label === 'duplicate' || (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 && s.hash_distance <= thr);
  const stock = s => s.source === 'pexels' || s.source === 'pixabay';
  const judge = (s, d) => {
    if (s.duration_ms < d.shot_min_ms) return ['short', 'Коротший за ' + sec(d.shot_min_ms)];
    if (s.duration_ms > d.shot_max_ms) return ['long', 'Довший за ' + sec(d.shot_max_ms)];
    if (s.is_clean === false) return ['rejected', 'Відхилено' + (s.manual ? ' вручну' : ' Vision')];
    if (!d.stock_search && stock(s)) return ['excluded', 'Стоки вимкнено'];
    if (isDupShot(s, d.hash_distance)) {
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
        : K.empty('Немає тем', FW.btn('Додати тему', () => FW.studioAdd(ctx, 'topic'), 'plus')),
      ...(FW.scoutBar?.leftWidgets?.(ctx, active) || [])
    ];
  };

  // ---------- Налаштування ----------
  const counterStrip = () => {
    const countsUI = {};
    const items = Object.entries(buckets).map(([k, [tone, full, short]], i) => {
      const num = el('b', {}, '0');
      countsUI[k] = num;
      const chip = el('span', { class: tone === 'muted' ? '' : tone, title: full }, num, ' ' + short);
      return i > 0 ? [el('span', { class: 'muted', 'aria-hidden': 'true' }, '·'), chip] : chip;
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
    !ctx.caps.stocks && K.note(canFilter ? 'Лише збережені кадри' : 'Для пошуку потрібен ключ'));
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
      const tip = [source, verdict, hintTitle(s, thr)].filter(Boolean).join(' · ');
      fig.className = 'ns-thumb st-shot ' + buckets[key][0];
      fig.title = tip;
      fig.setAttribute('aria-label', sec(s.duration_ms) + ' · ' + tip);
      updateTag(fig, s, thr);
    }
    for (const [k, num] of Object.entries(countsUI)) num.textContent = counts[k];
    wall?._refreshFilter?.();
  };

  const open = (ctx, shot) => {
    const topic = topicOf(ctx);
    const modalFn = FW.scoutModal?.openShotModal || FW.scoutBar?.openShotModal;
    if (modalFn) {
      const thr = ctx.draft.hash_distance ?? 6;
      const [, verdict] = judge(shot, ctx.draft);
      modalFn({
        ctx, shot, topic, verdict,
        ocrState: ocrState(shot),
        isDuplicate: isDupShot(shot, thr),
        hintLabel: hintTitle(shot, thr),
        sec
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

  const markRejected = async (ctx, s, wrap, rejectBtn, pinBtn) => {
    if (s.is_clean === false) return;
    const wasClean = s.is_clean === true;
    await FW.send('shots/' + encodeURIComponent(s.id) + '/mark', { clean: false }, 'Кадр відправлено у брак');
    s.is_clean = false;
    s.manual = true;
    wrap.classList.add('rejected');
    rejectBtn.classList.add('solid');
    rejectBtn.setAttribute('aria-pressed', 'true');
    rejectBtn.title = 'Кадр у браку';
    rejectBtn.disabled = true;
    if (!s.pin_hook) pinBtn.disabled = true;
    const t = topicOf(ctx);
    if (t) {
      if (wasClean && t.clean > 0) t.clean--;
      else if (!wasClean && t.untagged > 0) t.untagged--;
      t.rejected = (t.rejected || 0) + 1;
      ctx.redraw('input');
    }
    reclass(ctx);
    wrap.closest('.u2-wall')?._refreshFilter?.();
    FW.refresh?.().catch(() => {});
  };

  const shotMetaText = s => {
    const parts = [];
    if (Array.isArray(s.visual_tags) && s.visual_tags.length) parts.push(s.visual_tags.join(', '));
    if (Number.isInteger(s.hash_distance) && s.hash_distance >= 0) parts.push('dhash ' + s.hash_distance);
    if (!parts.length && stock(s)) parts.push(s.source === 'pexels' ? 'Pexels' : 'Pixabay');
    return parts.join(' · ') || '—';
  };

  const ocrState = s => {
    if (s.ocr_status === 'unscanned' || s.ocr_status === 'clean' || s.ocr_status === 'text_detected') {
      return s.ocr_status;
    }
    if (!s.text_hint) return 'unscanned';
    if (s.text_hint.label === 'duplicate') return 'duplicate';
    return Number(s.text_hint.hits) > 0 ? 'text_detected' : 'clean';
  };

  const hints = { clear: 'Чистий', text: 'Текст', hud: 'HUD', captions: 'Субтитри', duplicate: 'Дубль' };
  const hintTitle = (s, thr = 6) => {
    if (isDupShot(s, thr)) return 'Дубль' + (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 ? ' · dhash ' + s.hash_distance : '');
    const state = ocrState(s);
    const h = s.text_hint || {};
    if (state === 'unscanned') return 'PP-OCR · не перевірено';
    if (state === 'clean') return 'PP-OCR · Чистий 0/' + (h.frames ?? 3);
    return 'PP-OCR · ' + (hints[h.label] || 'Текст') + ' · ' + (h.hits ?? 0) + '/' + (h.frames ?? 3);
  };
  const makeTag = (s, thr) => {
    if (isDupShot(s, thr)) return el('span', { class: 'st-text-tag unverified' }, hints.duplicate);
    const state = ocrState(s);
    const h = s.text_hint || {};
    if (state === 'unscanned') return el('span', { class: 'st-text-tag unverified' }, 'Не перевірено');
    if (state === 'clean') return el('span', { class: 'st-text-tag clean' }, hints.clear, el('small', {}, '0/' + (h.frames ?? 3)));
    return el('span', { class: 'st-text-tag flagged' }, hints[h.label] || 'Текст', el('small', {}, (h.hits ?? 0) + '/' + (h.frames ?? 3)));
  };
  const updateTag = (fig, s, thr) => {
    const prev = fig.querySelector('.st-text-tag');
    const next = makeTag(s, thr);
    if (prev) prev.replaceWith(next);
    else fig.append(next);
  };
  const drawHint = (fig, s, thr) => {
    fig.append(makeTag(s, thr));
    const h = s.text_hint || {};
    if (ocrState(s) !== 'text_detected') return;
    const img = fig.querySelector('img');
    if (!img || !h.boxes?.length) return;
    // The coordinates refer to the un-cropped middle still. Match object-fit: cover.
    const draw = () => {
      const w = img.naturalWidth, height = img.naturalHeight;
      if (!w || !height) return;
      const boxes = h.boxes.map(([x, y, x2, y2]) => FW.svg('rect', {
        x: x * w / 1000, y: y * height / 1000, width: (x2 - x) * w / 1000, height: (y2 - y) * height / 1000,
        rx: 2, 'vector-effect': 'non-scaling-stroke'
      }));
      fig.append(FW.svg('svg', { class: 'st-regions', 'aria-hidden': 'true', viewBox: '0 0 ' + w + ' ' + height,
        preserveAspectRatio: 'xMidYMid slice' }, ...boxes));
    };
    if (img.complete) draw();
    else img.addEventListener('load', draw, { once: true });
  };

  const shotCard = (ctx, s) => {
    const go = () => open(ctx, s);
    const fig = K.thumb(s.thumb, 'Кадр', '', { role: 'button', tabindex: 0, onclick: go,
      onkeydown: e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); } } });
    drawHint(fig, s, ctx.draft.hash_distance ?? 6);
    fig.append(el('span', { class: 'st-dur' }, sec(s.duration_ms)));
    if (s.usage_count > 0) fig.append(el('span', { class: 'st-uses', title: 'Використано у відео' }, '×' + s.usage_count));
    if (s.pin_hook) fig.append(el('span', { class: 'u2-pin-badge', title: 'Закріплено на старт' }, 'ХУК'));
    const tags = shotMetaText(s);
    const durUses = sec(s.duration_ms) + (s.usage_count > 0 ? ' · ×' + s.usage_count : '');
    const pinBtn = FW.btn(null, () => togglePin(ctx, s), 'pin', 'icon-only small ' + (s.pin_hook ? 'primary' : 'ghost'), {
      'aria-label': 'На старт', 'aria-pressed': String(Boolean(s.pin_hook)),
      disabled: !s.pin_hook && (s.is_clean !== true || s.usage_count >= 3),
      title: s.pin_hook ? 'Зняти з початку відео' : 'На старт'
    });
    const delBtn = FW.ib('Видалити', 'trash', () => deleteShot(ctx, s), 'small danger');
    const rejectBtn = FW.btn('У брак', () => markRejected(ctx, s, wrap, rejectBtn, pinBtn), 'close',
      'small danger u2-reject-btn' + (s.is_clean === false ? ' solid' : ''), {
        disabled: s.is_clean === false,
        'aria-pressed': String(s.is_clean === false),
        title: s.is_clean === false ? 'Кадр у браку' : 'Відправити у брак'
      });
    const wrap = box('u2-shot-wrap' + (s.pin_hook ? ' pinned' : '') + (s.is_clean === false ? ' rejected' : ''), fig,
      box('u2-shot-meta',
        el('span', { class: 'u2-shot-tags', title: [tags, durUses].filter(Boolean).join(' · ') }, tags),
        box('u2-shot-btns', rejectBtn, pinBtn, delBtn)));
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
          : K.empty('Немає кадрів', FW.btn('Створити тему', () => FW.studioAdd(ctx, 'topic'), 'plus'))
    ];
  };

  FW.registerNodeStudio('scout', { title: 'Кадри', icon: 'search', input, settings, output, update: reclass });
})();
