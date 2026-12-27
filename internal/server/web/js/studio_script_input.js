'use strict';
// Node Studio «Сценарій», the left column: what a script is written from, the drafts and the offer.
// Also the state the three columns share: the chosen source, the script on screen, the running job
// and the texts being edited. A background reading never touches the settings or an open text.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const states = new WeakMap(); // ctx -> state
  const S = FW.scriptStudio = {};
  const OLDER = 10; // scripts of finished videos shown in the list
  const topicVideo = v => v.recipe_id === 'topic_autopilot';

  // ---------- shared state ----------
  // edits: texts being changed, by script and part. known: drafts already seen, to spot a new one.
  const blank = brand => ({ brand, source: null, pick: '', edits: new Map(), known: null, other: null, ordered: null,
    failure: '', renderFailure: null, arrived: '', shots: '', open: {}, scroll: {}, genre: null, length: '', show: '' });

  S.state = ctx => {
    let st = states.get(ctx);
    if (!st) {
      states.set(ctx, st = blank(ctx.node.brand_id));
      st.pick = ctx.target.draft || '';
      listen(ctx, st);
    }
    if (st.brand !== ctx.node.brand_id) Object.assign(st, blank(ctx.node.brand_id));
    st.known ||= new Set((ctx.data.drafts || []).map(d => d.variant_id));
    return st;
  };
  S.isDirty = edit => edit.text.trim() !== edit.base.trim();
  S.dirty = (ctx, variant) => [...S.state(ctx).edits.values()].filter(e => S.isDirty(e) && (!variant || e.variant === variant));

  function listen(ctx, st) {
    const ready = () => ctx.panel.dialog.open && ctx.node;
    ctx.cleanup(FW.on('script', job => {
      if (!ready()) return;
      ctx.data.active_job = job;
      S.repaint(ctx);
      if (!job) S.refresh(ctx).catch(() => {});
    }));
    ctx.cleanup(FW.on('run', run => {
      if (!ready()) return;
      if (!run.running) finished(st, run);
      S.repaint(ctx);
      if (!run.running) S.refresh(ctx).catch(() => {});
    }));
    ctx.panel.body.addEventListener('scroll', e => {
      if (e.target.matches('.ns-col-body')) st.scroll[e.target.parentElement.dataset.column] = e.target.scrollTop;
    }, { capture: true, passive: true });
  }
  // The reply of a model in plain words: the status and the raw text of the provider stay in the journal.
  S.reason = error => {
    const raw = String(error?.message || error || '');
    const [, status] = raw.match(/LLM\[\w+\](?: HTTP (\d+))?:/) || [null, null];
    if (status === null) {
      const text = FW.errorText(error).replace(/^сценарій \d+\/\d+: /, '');
      return text.charAt(0).toUpperCase() + text.slice(1);
    }
    if (status === undefined) return 'Модель не відповідає. Перевірте, чи вона запущена';
    return { 401: 'Модель не прийняла ключ доступу', 403: 'Модель не прийняла ключ доступу', 404: 'Такої моделі немає в провайдера',
      429: 'Вичерпано ліміт запитів до моделі, спробуйте пізніше' }[status] || 'Модель відповіла помилкою ' + status + '. Спробуйте ще раз';
  };
  function finished(st, run) {
    const text = run.error ? S.reason(run.error) : '';
    if (/^Draft/.test(run.kind)) {
      if (st.ordered && text) st.failure = text;
      st.ordered = null;
    } else if (/^Кадрівка /.test(run.kind)) {
      st.renderFailure = text ? { id: run.kind.split(' ')[1], text } : null;
    }
  }
  // A new window after a save starts at the top: put every column back where it was read.
  S.restoreScroll = ctx => {
    const tops = { ...S.state(ctx).scroll };
    queueMicrotask(() => Object.entries(tops).forEach(([key, top]) => {
      const col = ctx.panel.body.querySelector(`[data-column="${key}"] .ns-col-body`);
      if (col) col.scrollTop = top;
    }));
  };

  // Reads the scripts again. The settings being changed, the scroll and the open texts stay.
  S.refresh = ctx => {
    const st = S.state(ctx);
    st.stale = true;
    st.reading ||= (async () => {
      while (st.stale && ctx.panel.dialog.open) {
        st.stale = false;
        const brand = ctx.node.brand_id;
        const reply = await FW.get('studio/node?' + new URLSearchParams({ type: 'script', brand }));
        if (!ctx.panel.dialog.open || ctx.node.brand_id !== brand) return;
        Object.assign(ctx.data, reply.input, reply.output);
        welcome(ctx, st);
        if (st.other) await S.loadOther(ctx, st.other.variant_id);
        S.repaint(ctx);
      }
    })().finally(() => { st.reading = null; });
    return st.reading;
  };
  // A draft nobody has seen yet is the one just written: it opens by itself, unless a text is being typed.
  function welcome(ctx, st) {
    const drafts = ctx.data.drafts || [], shown = S.current(ctx)?.variant_id;
    const fresh = drafts.find(d => !st.known.has(d.variant_id) && d.variant_id !== shown);
    st.known = new Set(drafts.map(d => d.variant_id));
    if (!fresh) return;
    if (S.dirty(ctx).length) st.arrived = fresh.variant_id;
    else st.pick = fresh.variant_id;
    st.failure = '';
  }

  // ---------- the script on screen ----------
  S.find = (ctx, id) => (ctx.data.stories || []).find(s => s.variant_id === id)
    || [ctx.data.story, S.state(ctx).other].find(s => s?.variant_id === id) || null;
  S.current = ctx => {
    const { pick } = S.state(ctx);
    return pick ? S.find(ctx, pick) : (ctx.data.stories || [])[0] || ctx.data.story || null;
  };
  S.select = async (ctx, id) => {
    const st = S.state(ctx);
    Object.assign(st, { pick: id, shots: '', arrived: st.arrived === id ? '' : st.arrived });
    if (!S.find(ctx, id)) await S.loadOther(ctx, id);
    if (st.pick !== id) return;
    st.scroll.output = 0;
    S.repaint(ctx);
    ctx.panel.body.querySelector('[data-column="output"] .ns-col-body')?.scrollTo(0, 0);
  };
  // The studio sends the drafts and the newest script. An older one is read from the list of videos.
  S.loadOther = async (ctx, id) => {
    const st = S.state(ctx);
    await FW.load('variants');
    const v = (D.variants || []).find(x => x.id === id);
    if (!v) { st.other = null; if (st.pick === id) st.pick = ''; return; }
    const raw = FW.json(v.script_json, {}), donor = !topicVideo(v);
    const scenes = (raw.scenes || []).map((sc, i) => ({ text: sc.narration || '', shot_id: raw.shot_ids?.[i] || '', thumb: '' }));
    const story = { variant_id: id, status: v.status, storyboard_hold: v.storyboard_hold, revision: '', angle: raw.angle_title || '',
      hook: raw.hook_text || '', caption: raw.caption_text || '', hashtags: raw.hashtags || [], scenes, model: raw.script_model || '',
      preset: v.duration_preset, cta_applied: v.cta_applied, offer_url: v.resolved_offer_url, source_type: donor ? 'donor' : 'topic',
      topic_id: donor ? '' : raw.topic_id || '', source_title: donor ? (D.sources || []).find(s => s.id === v.source_id)?.title || ''
        : (ctx.data.topics || []).find(t => t.id === raw.topic_id)?.query || '',
      words: scenes.reduce((n, s) => n + S.words(s.text), 0) };
    if (donor) story.fragment = { start_ms: v.clip_start_ms, end_ms: v.clip_end_ms, text: '' };
    else if (!v.publication_id && ['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status)) {
      try {
        const { edit, media = {} } = await FW.get(FW.scriptEditor.storyPath(id));
        story.revision = edit?.revision || '';
        scenes.forEach((s, i) => {
          s.shot_id = edit?.scenes?.[i]?.shot_id || s.shot_id;
          if (media[s.shot_id]?.has_thumb) s.thumb = '/media/shot/' + encodeURIComponent(s.shot_id) + '/thumb';
        });
      } catch { /* it stays readable */ }
    }
    st.other = story;
  };
  S.words = text => String(text || '').trim().split(/\s+/).filter(Boolean).length;

  // ---------- the running job ----------
  S.ownJob = ctx => {
    const st = S.state(ctx), job = ctx.data.active_job;
    if (job) return !job.brand_ids?.length || job.brand_ids.includes(ctx.node.brand_id) ? job : null;
    // Between the order and the first stage the core only knows that a run has started.
    return st.ordered ? { stage_label: 'Підготовка', progress_pct: null, started_at: FW.run?.started_at, ...st.ordered } : null;
  };
  // Why nothing can be ordered now: { label, note }.
  S.busy = ctx => {
    const job = ctx.data.active_job || S.ownJob(ctx), run = FW.run;
    if (job) return { label: 'Зараз генерується…', note: FW.scriptJobLine(job) };
    if (!run?.running) return null;
    if (/^Draft/.test(run.kind)) return { label: 'Зараз генерується…', note: run.kind.match(/«(.+)»/)?.[1] || '' };
    return { label: 'Згенерувати сценарій', note: 'Ферма зайнята: ' + FW.job(run) + '. Кнопка запрацює після завершення' };
  };

  const order = async (ctx, src) => {
    const st = S.state(ctx);
    Object.assign(st, { failure: '', arrived: '', ordered: { title: src.title, source_type: src.type } });
    try {
      if (src.type === 'topic') await FW.generate({ id: src.id }, 1, true, { genre: genreOf(ctx, src), duration_preset: st.length, show_style: st.show });
      else await FW.act('sources/' + encodeURIComponent(src.id) + '/draft', { brand_id: ctx.node.brand_id }, 'Чернетка готується');
    } catch (error) {
      if (FW.run?.running && /^Draft/.test(FW.run.kind)) return;
      Object.assign(st, { ordered: null, failure: S.reason(error) });
      S.refresh(ctx).catch(() => {});
      S.repaint(ctx);
    }
  };

  // ---------- Матеріали ----------
  const sources = ctx => [
    ...[...(ctx.data.topics || [])].sort((a, b) => b.accepted - a.accepted).map(t => ({ ...t, type: 'topic', title: t.query })),
    ...(ctx.data.donors || []).map(d => ({ ...d, type: 'donor', title: FW.human(d.title) || 'Відео' }))];
  const usable = s => s.type === 'topic' || s.free_clips > 0;
  const chosen = (ctx, list) => {
    const st = S.state(ctx);
    const now = list.find(s => usable(s) && s.type === st.source?.type && s.id === st.source.id) || list.find(usable) || null;
    st.source = now && { type: now.type, id: now.id };
    return now;
  };

  const item = (key, on, onclick, title, meta, attrs = {}) => el('button', { type: 'button', class: 'st-topic', 'data-key': key,
    'aria-pressed': String(on), title, onclick, ...attrs }, el('span', { class: 'st-grow ellipsis' }, title), meta && el('small', { class: 'ellipsis' }, meta));

  const sourceRow = (ctx, src, now) => {
    const pick = () => { S.state(ctx).source = { type: src.type, id: src.id }; ctx.redraw('input'); focusKey(ctx, src.id); };
    const meta = src.type === 'topic' ? [src.accepted + ' прийн.', src.sec > 0 && src.sec + ' с'].filter(Boolean).join(' · ')
      : [src.duration_sec > 0 && FW.duration(src.duration_sec),
        src.free_clips > 0 ? FW.count(src.free_clips, 'вільний фрагмент', 'вільні фрагменти', 'вільних фрагментів') : 'Усі фрагменти використано'].filter(Boolean).join(' · ');
    const row = item(src.id, src === now, pick, src.title, meta, { disabled: !usable(src) });
    row.classList.add('sc-source');
    row.prepend(el('i', { class: 'sc-radio', 'aria-hidden': 'true' }));
    return row;
  };

  // The length a draft from this source will get: a topic may keep its own.
  const lengthOf = (ctx, src) => (ctx.data.presets || []).find(p => src.sec ? (src.sec === 70) === (p.id === 'rewards_70s') : p.id === ctx.draft.target_duration_preset);

  // The genre and the length of the next text. They belong to this order, not to the settings of the brand.
  const genreOf = (ctx, src) => S.state(ctx).genre ?? (src.genre || 'auto');
  const wishes = (ctx, src) => {
    const st = S.state(ctx);
    const genre = FW.genreField('Жанр', genreOf(ctx, src), { onchange: value => { st.genre = value; } });
    const length = FW.select(null, FW.lengthOptions('Як у налаштуваннях'), st.length, { onchange: e => { st.length = e.target.value; } });
    genre.select.setAttribute('data-key', 'genre');
    return box('sc-wishes', genre.node, FW.field('Тривалість', length), FW.showField(st.show, value => { st.show = value; }).node);
  };
  const orderBox = (ctx, src) => {
    const busy = S.busy(ctx), need = src?.type === 'topic' && lengthOf(ctx, src)?.min_shots || 0, short = need > (src?.accepted || 0);
    const button = FW.btn(busy?.label || 'Згенерувати сценарій', () => order(ctx, src), 'bolt', 'tonal', { disabled: Boolean(busy || !src), 'data-key': 'order' });
    const waiting = Object.keys(ctx.changes()).length > 0;
    return box('sc-order', button,
      busy ? K.note(busy.note) : !src ? K.note('Немає прийнятих тем і вільних фрагментів')
        : [short && K.note('Прийнятих планів ' + src.accepted + ' з ' + need + '. Спершу буде текст, кадри знайдуться після схвалення'),
          waiting && K.note('Нові налаштування подіють після «Зберегти»')]);
  };
  // The note under the button follows the settings without redrawing the lists.
  S.syncOrder = ctx => {
    const host = ctx.panel.body.querySelector('.sc-order');
    if (host) host.replaceWith(orderBox(ctx, chosen(ctx, sources(ctx))));
  };

  const fold = (ctx, key, title, ...kids) => {
    const { open } = S.state(ctx), node = FW.detail(title, ...kids);
    node.classList.add('sc-fold');
    node.open = Boolean(open[key]);
    node.addEventListener('toggle', () => { open[key] = node.open; });
    return node;
  };
  const angles = (ctx, topic) => fold(ctx, 'angles', 'Використані сюжети · ' + topic.angles.length, topic.angles.length
    ? el('ul', { class: 'sc-angles' }, topic.angles.map(a => el('li', {}, el('strong', {}, a.angle_title), a.hook_summary && el('p', {}, a.hook_summary),
      el('small', {}, FW.date(a.used_at, { day: 'numeric', month: 'short', year: 'numeric' })))))
    : K.note('За цією темою ще не було сценаріїв'));

  const facts = (ctx, src) => {
    if (!src) return null;
    const need = lengthOf(ctx, src)?.min_shots, topic = src.type === 'topic';
    const line = (name, text, tone, action) => box('sc-line', el('span', {}, name), el('b', { class: tone }, text), action);
    return [topic ? line('Прийняті плани', src.accepted + ' / ' + need, src.accepted >= need ? 'ok' : 'warn', src.accepted < need
      && FW.btn('Пошук кадрів', () => FW.openNodeStudio({ type: 'scout', brand: ctx.node.brand_id, topic: src.id }), 'search', 'small'))
      : line('Вільні фрагменти', src.free_clips + ' / ' + src.clips, 'ok'),
    topic && angles(ctx, src)];
  };

  const drafts = ctx => {
    const list = ctx.data.drafts || [], shown = S.current(ctx)?.variant_id;
    const older = (D.variants || []).filter(v => v.brand_id === ctx.node.brand_id && !v.storyboard_hold && FW.json(v.script_json, {}).hook_text)
      .sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)));
    const row = (id, title, meta) => item(id, id === shown, () => S.select(ctx, id).then(() => focusKey(ctx, id)), title, meta);
    return [K.group('Чернетки · ' + (ctx.data.drafts_count || 0), list.length
      ? box('st-topics', list.map(d => row(d.variant_id, FW.scriptName(d), [d.sec > 0 && d.sec + ' с', FW.when(d.updated_at), FW.human(d.source_title)].filter(Boolean).join(' · '))))
      : K.note('Чернеток немає')),
    older.length > 0 && fold(ctx, 'older', 'Готові сценарії · ' + older.length,
      box('st-topics', older.slice(0, OLDER).map(v => row(v.id, FW.videoName(v), [FW.label(v.status), FW.when(v.created_at)].join(' · ')))),
      older.length > OLDER && K.note('Показано найновіші ' + OLDER))];
  };

  // The form of an offer belongs to the canvas: it only gets the brand of this studio.
  const addOffer = async ctx => {
    const brand = ctx.node.brand_id;
    await FW.offerQuickForm();
    const top = [...document.querySelectorAll('dialog.drawer[open]')].at(-1);
    if (top === ctx.panel.dialog || top.querySelector('[name="brand_id"]')?.value === brand) return;
    top.querySelector('.brand-context[data-mode="line"] .btn')?.click();
    const select = top.querySelector('select[name="brand_id"]');
    if (!select) return;
    select.value = brand;
    select.dispatchEvent(new Event('change'));
  };
  const offer = ctx => {
    const o = ctx.data.offer || {}, cta = o.text ? '«' + o.text + '»' : '';
    const link = title => el('button', { type: 'button', class: 'btn link', onclick: () => addOffer(ctx) }, title);
    return K.group('Офер і заклик', o.connected
      ? box('sc-offer', el('strong', {}, o.title || o.host), o.title && o.host && el('small', {}, o.host), el('p', {}, cta || 'Без тексту заклику'),
        o.in_video === false && K.note('Посилання працює лише на Bio-сторінці. ' + (cta ? 'У відео піде сам текст заклику' : 'У відео заклику не буде')))
      : box('sc-line', el('span', {}, 'Офер не підключено'), link('Додати офер →')),
    !o.connected && cta && box('sc-offer', el('small', {}, 'Текст заклику'), el('p', {}, cta)),
    o.sells === false && K.note('Канали бренду зараз лише ростуть, тому офер і заклик у відео не додаються'));
  };

  const focusKey = (ctx, key) => [...ctx.panel.body.querySelectorAll('[data-key]')].find(n => n.dataset.key === key)?.focus({ preventScroll: true });

  S.input = ctx => {
    const list = sources(ctx), now = chosen(ctx, list), rows = type => list.filter(s => s.type === type).map(s => sourceRow(ctx, s, now));
    const topics = rows('topic'), donors = rows('donor');
    return [box('sc-sources',
      K.group('Теми · ' + topics.length, topics.length ? box('st-topics', topics)
        : box('sc-line', el('span', {}, 'Тем ще немає'), el('button', { type: 'button', class: 'btn link', onclick: () => FW.topicForm() }, 'Додати тему →'))),
      K.group('Відео з джерел · ' + donors.length, donors.length ? box('st-topics', donors)
        : box('sc-line', el('span', {}, 'Готових відео немає'), el('button', { type: 'button', class: 'btn link',
          onclick: () => FW.openNodeStudio({ type: 'sources', brand: ctx.node.brand_id }) }, 'Джерела →'))),
      now?.type === 'topic' && wishes(ctx, now), orderBox(ctx, now)),
    now?.type === 'topic' && FW.researchForStudio(ctx, now.id),
    box('ns-group', facts(ctx, now)), drafts(ctx), offer(ctx)];
  };

  // The lists and the result follow the farm. The keyboard stays on the same row.
  S.repaint = ctx => {
    if (!ctx.panel.dialog.open || !ctx.node) return;
    const key = document.activeElement?.closest?.('[data-column="input"]') && document.activeElement.dataset.key;
    ctx.redraw('input');
    if (key) focusKey(ctx, key);
    FW.scriptEditor.repaint(ctx);
  };
})();
