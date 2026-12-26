'use strict';
// Node Studio «Кадри»: the topic and its summary, the limits of a shot, and the wall of found shots.
// Moving a slider recounts duplicates at once: no request, no image reload.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit, F = FW.scoutFilter, { sec, TONES } = FW.scoutCard;
  const refs = new WeakMap(); // ctx -> { topic, view, scroll, cards, bar, pick, sum }
  const LIMITS = { shot_min_ms: [1000, 4000], shot_max_ms: [2000, 8000], hash_distance: [0, 16], min_scene_sec: [0.5, 5.0] };
  const limit = (ctx, key) => ctx.caps.limits?.[key] || LIMITS[key];

  const topicOf = (ctx, id = ctx.data.topic_id) =>
    (D.topics?.topics || []).find(t => t.id === id) || (ctx.data.topics || []).find(t => t.id === id) || null;
  const topicRow = ctx => (ctx.data.topics || []).find(t => t.id === ctx.data.topic_id);

  // Another load of the same topic keeps the unsaved limits.
  const reload = async ctx => {
    const keep = ctx.changes();
    await ctx.reload();
    for (const [key, value] of Object.entries(keep)) ctx.set(key, value);
    if (Object.keys(keep).length) ctx.redraw('settings');
  };

  // Filters, the selection and the scroll live as long as the topic stays open.
  const stateOf = ctx => {
    let state = refs.get(ctx);
    if (!state) {
      refs.set(ctx, state = {});
      ctx.cleanup(FW.on('run', run => {
        if (!ctx.panel.dialog.open) return;
        state.sum?.syncScout();
        if (!run.running && /Scout/i.test(run.kind || '')) reload(ctx);
      }));
      ctx.panel.body.addEventListener('scroll', e => {
        const node = e.target;
        if (node.matches('.ns-grid, .ns-col-body')) state.scroll[node.closest('[data-column]')?.dataset.column || 'grid'] = node.scrollTop;
      }, { capture: true, passive: true });
      // Escape drops the selection first. Only the next one closes the window.
      const escape = e => {
        if (e.key !== 'Escape' || e.defaultPrevented || !state.view?.picked.size) return;
        if ([...document.querySelectorAll('dialog[open]')].at(-1) !== ctx.panel.dialog) return;
        if (e.target.matches?.('input[type="search"]') && e.target.value) return;
        e.preventDefault();
        state.pick.clear();
      };
      document.addEventListener('keydown', escape);
      ctx.cleanup(() => document.removeEventListener('keydown', escape));
    }
    const topic = ctx.data.topic_id || '';
    if (state.topic !== topic) Object.assign(state, { topic, view: { ...F.fresh(), picked: new Set(), anchor: null }, scroll: {} });
    return state;
  };
  const restoreScroll = (ctx, state) => {
    const wanted = { ...state.scroll };
    queueMicrotask(() => {
      for (const [key, top] of Object.entries(wanted)) {
        const node = ctx.panel.body.querySelector(key === 'grid' ? '.ns-grid' : `[data-column="${key}"] .ns-col-body`);
        if (node && top) node.scrollTop = top;
      }
    });
  };

  // ---------- Матеріали ----------
  const pick = (ctx, id) => async () => {
    if (id === ctx.data.topic_id) return;
    if (ctx.dirty && !await FW.confirm('Змінити тему без збереження?', '', 'Змінити', true)) return;
    await ctx.reload({ topic: id });
    ctx.panel.body.querySelector('.st-topic[aria-pressed="true"]')?.focus();
  };

  const topicButton = (ctx, t) => {
    // Shots without a verdict are named only when there are any. Widths go through the CSSOM (CSP).
    const parts = [['ok', t.clean, 'Прийнято'], ['bad', t.rejected, 'Брак'], ['warn', t.untagged, 'Без оцінки']].filter(([, n], i) => i < 2 || n > 0);
    const title = parts.map(([, n, label]) => label + ' ' + (n || 0)).join(' · ');
    return el('button', { type: 'button', class: 'st-topic', 'aria-pressed': String(t.id === ctx.data.topic_id), onclick: pick(ctx, t.id) },
      box('st-row', el('span', { class: 'st-grow' }, t.query), el('small', { title }, parts.map(([, n]) => n || 0).join(' / '))),
      box('st-seg3', parts.map(([tone, n]) => {
        const seg = el('i', { class: tone });
        seg.style.flexGrow = String(n || 0);
        return seg;
      })));
  };

  const input = ctx => {
    const state = stateOf(ctx), topics = ctx.data.topics || [], topic = topicOf(ctx), row = topicRow(ctx);
    state.sum = topic && FW.scoutBar.summary(topic, ctx.data.shots || [], row?.min_clean || topic.min_clean_shots);
    return [
      topics.length ? K.group('Теми · ' + topics.length, box('st-topics', topics.map(t => topicButton(ctx, t))))
        : K.empty('Немає тем', K.note('Нову тему додають у «Створити»')),
      state.sum?.nodes
    ];
  };

  // ---------- Налаштування ----------
  // The node knows only whether any library is connected; the checks of the program name them.
  const stockKeys = ctx => {
    const ok = name => (D.doctor?.checks || []).find(c => c.name === name)?.status === 'OK';
    const keys = { pexels: ok('stocks:pexels'), pixabay: ok('stocks:pixabay') };
    return !ctx.caps.stocks ? {} : keys.pexels || keys.pixabay ? keys : null;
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
    const canFilter = (ctx.data.shots || []).some(F.isStock);
    const vFrames = String(d.vision_frames ?? 3);
    const stocks = K.group('Безкоштовні відео', K.toggle('Шукати на Pexels і Pixabay', d.stock_search, v => ctx.set('stock_search', v),
      { disabled: !ctx.caps.stocks && !canFilter }),
    !ctx.caps.stocks && canFilter && K.note('Лише збережені кадри'), K.stocksLine(ctx, stockKeys(ctx)));
    const similar = K.slider({ label: 'Схожі кадри', value: d.hash_distance, min: hMin, max: hMax, step: 1, marks: ['точний збіг', 'більше дублів'], onInput: v => ctx.set('hash_distance', v) });
    const vision = K.group('Розпізнавання',
      K.slider({ label: 'Мін. сцена', value: d.min_scene_sec ?? 1.5, min: scMin, max: scMax, step: 0.1,
        format: v => Number(v).toFixed(1) + ' с', onInput: v => ctx.set('min_scene_sec', Number(v.toFixed(1))) }),
      K.toggle('Фільтр чорних переходів', d.filter_black ?? true, v => ctx.set('filter_black', v)),
      el('span', { class: 'ns-label' }, 'Скільки кадрів дивиться ШІ'),
      K.segmented('Скільки кадрів дивиться ШІ', [['1', '1'], ['2', '2'], ['3', '3']], vFrames, v => ctx.set('vision_frames', Number(v))));
    return FW.expert() ? [K.group('Відбір кадрів', length, similar), vision, stocks]
      : [K.group('Відбір кадрів', length), stocks, K.more(ctx, 'Більше налаштувань', similar, vision)];
  };

  // ---------- Результат ----------
  // The slider, a verdict and a filter all end here: the notes on the cards, the counts and the selection.
  const sync = ctx => {
    const { cards, bar, pick: picked } = refs.get(ctx) || {};
    if (!bar) return;
    for (const card of cards.values()) card.sync(ctx.draft);
    if (cards.size) picked.keep(bar.sync());
  };

  const shotPath = s => 'shots/' + encodeURIComponent(s.id);

  const togglePin = async (ctx, s, before) => {
    const next = !s.pin_hook;
    await FW.send(shotPath(s) + '/pin', { pinned: next }, next ? 'Кадр закріплено на старт' : 'Закріплення знято');
    before?.();
    await reload(ctx);
    refs.get(ctx).cards.get(s.id)?.focus();
  };

  const deleteShot = async (ctx, s) => {
    if (!await FW.confirm('Видалити кадр?', 'Спільні файли залишаться.', 'Видалити', true)) return;
    const { wrap } = refs.get(ctx).cards.get(s.id), near = wrap.nextElementSibling || wrap.previousElementSibling;
    const id = [...refs.get(ctx).cards].find(([, card]) => card.wrap === near)?.[0];
    await FW.send(shotPath(s), {}, 'Кадр видалено', 'DELETE');
    await reload(ctx);
    refs.get(ctx).cards.get(id)?.focus();
  };

  // Reject or accept one shot: the counts, the filter and the card follow without a reload.
  const mark = async (ctx, s, clean) => {
    const from = { true: 'clean', false: 'rejected' }[s.is_clean] || 'untagged', to = clean ? 'clean' : 'rejected';
    if (from === to) return;
    const { cards } = refs.get(ctx);
    const order = [...cards.values()].filter(c => !c.wrap.hidden), at = order.indexOf(cards.get(s.id));
    await FW.send(shotPath(s) + '/mark', { clean }, clean ? 'Кадр прийнято' : 'Кадр відправлено у брак');
    // The server also takes a rejected shot off the start of the video.
    Object.assign(s, { is_clean: clean, manual: true, pin_hook: clean && s.pin_hook });
    const row = topicRow(ctx);
    if (row) {
      if (row[from] > 0) row[from]--;
      row[to] = (row[to] || 0) + 1;
    }
    ctx.redraw('input');
    refs.get(ctx).bar.syncActs();
    sync(ctx);
    // The pressed button is gone, so the keyboard goes on from the same place of the wall.
    const next = [...order.slice(Math.max(0, at)), ...order.slice(0, Math.max(0, at)).reverse()].find(c => c.wrap.isConnected && !c.wrap.hidden);
    queueMicrotask(() => { if (!document.activeElement || document.activeElement === document.body) next?.focus(); });
    FW.refresh?.().catch(() => {});
  };

  const BULK = { accept: 'Прийнято', reject: 'У брак', delete: 'Видалено' };
  const bulk = async (ctx, topic, action, ids) => {
    if (!ids.length) return;
    if (action === 'delete' && !await FW.confirm('Видалити вибрані кадри: ' + ids.length + '?', 'Кадри з чернеток і поточного монтажу залишаться.', 'Видалити', true)) return;
    const { view } = refs.get(ctx);
    try {
      const reply = await FW.send('topics/' + encodeURIComponent(topic.id) + '/shots/bulk', { action, shot_ids: ids });
      const skipped = reply?.skipped?.length || 0;
      FW.toast(BULK[action] + ': ' + (reply?.done ?? 0) + (skipped ? ' · пропущено, бо зайняті: ' + skipped : ''));
      view.picked.clear();
    } catch (error) {
      // A stale list is read again, what is still there stays selected.
      FW.toast(FW.errorText(error), 'bad');
      if (!/оновіть список/i.test(error?.message || '')) return;
    }
    FW.refresh?.().catch(() => {});
    await reload(ctx);
    ctx.panel.body.querySelector('.u2-pick-all')?.focus({ preventScroll: true });
  };

  const open = (ctx, topic, shot) => FW.scoutModal.openShotModal({ shot, topic, draft: ctx.draft, sec, tone: TONES[F.status(shot)],
    mark: clean => mark(ctx, shot, clean), pin: close => togglePin(ctx, shot, close) });

  const output = ctx => {
    const state = stateOf(ctx), { view } = state;
    const shots = ctx.data.shots || [], topic = topicOf(ctx);
    const section = ctx.panel.body.querySelector('[data-column="output"]');
    section?.querySelector('.u2-pick-bar')?.remove();
    Object.assign(state, { cards: new Map(), bar: null, pick: null });
    if (!topic) return K.empty('Немає кадрів', K.note('Спершу додайте тему у «Створити»'));

    const cards = state.cards = new Map(shots.map(s => [s.id, FW.scoutCard.create(s, ctx.draft, {
      open: () => open(ctx, topic, s), mark: clean => mark(ctx, s, clean), pin: () => togglePin(ctx, s), remove: () => deleteShot(ctx, s),
      pick: (on, range) => state.pick.set(s.id, on, range)
    })]));
    const wall = box('u2-wall');
    const bar = state.bar = FW.scoutBar.gallery({ ctx, topic, view, shots, cards, wall, reload: () => reload(ctx), pickAll: () => state.pick.all() });
    const picked = state.pick = FW.scoutPick({ view, cards, run: (action, ids) => bulk(ctx, topic, action, ids),
      onChange: () => {
        wall.classList.toggle('is-picking', view.picked.size > 0);
        bar.syncAll(picked.complete, picked.none);
      } });
    bar.onChange = () => sync(ctx);
    bar.syncActs();
    sync(ctx);
    section?.querySelector('.ns-col-body').after(picked.host);
    restoreScroll(ctx, state);
    return bar.nodes;
  };

  FW.registerNodeStudio('scout', { title: 'Кадри', icon: 'search', input, settings, output, update: sync, test: false });
})();
