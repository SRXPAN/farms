'use strict';
// Node Studio «Сценарій»: duration budget, CTA balance and the model that writes the storyboard.
// Switching 40 s / 70 s moves the norm zones under the last real script at once.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const meterHosts = new WeakMap(); // ctx -> the node holding the word and scene meters
  const CYCLE = 5; // one 80/20 rotation: four organic videos, the fifth sells (monetize.CarriesCTA)
  const OFFERS = { ratio_80_20: 1, always: CYCLE, off: 0 };
  const TONES = [
    { value: 'dynamic_facts', title: 'Динамічні факти', glyph: 'chart' },
    { value: 'aggressive_hook', title: 'Гучний початок', glyph: 'bolt' },
    { value: 'storytelling', title: 'Сторителінг', glyph: 'script' },
    { value: 'top_list', title: 'Топ-список', glyph: 'layers' }
  ];
  const STRICTNESS = [['strict', 'Суворо'], ['balanced', 'Збалансовано'], ['free', 'Вільно']];
  const presetOf = ctx => (ctx.data.presets || []).find(p => p.id === ctx.draft.target_duration_preset) || null;
  const span = (pair, unit = '') => Array.isArray(pair) ? pair[0] + '–' + pair[1] + unit : '—';

  // ---------- Вхід ----------
  // Match a measured publication to the hook actually used by its brand.
  const feedback = ctx => {
    const brand = ctx.node.brand_id;
    const posts = new Map((D.publications || []).map(p => [p.id, p.variant_id]));
    const scripts = new Map((D.variants || []).filter(v => v.brand_id === brand).map(v => [v.id, v.script_json]));
    const videos = (D.analytics?.videos || []).filter(v => v.brand_id === brand && v.views != null)
      .sort((a, b) => b.views - a.views);
    const hooks = [], seen = new Set();
    for (const v of videos) {
      const hook = FW.json(scripts.get(posts.get(v.id)))?.hook_text;
      if (!hook || seen.has(hook)) continue;
      seen.add(hook);
      hooks.push(box('st-card', box('st-row', K.note(FW.label(v.platform)),
        el('strong', {}, FW.count(v.views, 'перегляд', 'перегляди', 'переглядів'))), el('p', {}, hook)));
      if (hooks.length === 3) break;
    }
    if (hooks.length) return K.group('Хуки за переглядами', hooks);
    const angles = (D.analytics?.angles?.[brand] || []).filter(a => a.tier === 'Top');
    return angles.length ? K.group('Сильні сюжети', angles.map(a => box('st-card', el('strong', {}, a.title),
      K.note('Середні перегляди · ' + FW.num(a.views)))))
      : K.group('Хуки за переглядами', K.note('Ще немає вимірів для порівняння'));
  };

  const input = ctx => {
    const topics = (D.topics?.topics || []).filter(t => t.brand_id === ctx.node.brand_id);
    const best = [...topics].sort((a, b) => b.shots_clean - a.shots_clean)[0];
    const clean = best?.shots_clean ?? 0;
    const need = presetOf(ctx)?.min_shots;
    const cta = ctx.data.cta || {};
    return [
      ...(FW.scriptEditor?.inputQueue?.(ctx) || []),
      ctx.target.feedback && feedback(ctx),
      K.group('Матеріали', K.stats(K.stat('Чисті плани', need ? clean + ' / ' + need : clean, clean >= need ? 'ok' : 'warn'),
        K.stat('Використані сюжети', FW.sum(topics, 'angles_used'))),
        best && box('st-grow', K.note('Найбільше чистих планів'), el('strong', {}, best.query)),
        clean < need && box('row', FW.btn('Пошук кадрів', () => FW.openNodeStudio({
          type: 'scout', brand: ctx.node.brand_id, topic: best?.id
        }), 'search', 'small'))),
      K.group('Заклик', box('row',
        FW.pill(cta.text ? 'Є текст' : 'Без тексту', cta.text ? 'ok' : ''),
        FW.pill(cta.offer ? 'Є посилання' : 'Без посилання', cta.offer ? 'ok' : '')))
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
    const next = !empty && mode === 'ratio_80_20' && Number.isInteger(cta.slot) ? cta.slot % CYCLE : -1;
    host.querySelectorAll('.st-split i').forEach((cell, i) => {
      const offer = i >= CYCLE - offers;
      cell.className = (offer ? 'offer' : 'content') + (offer && empty ? ' void' : '') + (i === next ? ' next' : '');
      cell.title = (offer ? (empty ? 'Заклик не налаштовано' : 'Із закликом') : 'Без заклику') + (i === next ? ' · наступне відео' : '');
    });
    const [content, offer] = host.querySelectorAll('.st-key');
    content.textContent = 'Без заклику ' + Math.round((CYCLE - offers) / CYCLE * 100) + '%';
    offer.textContent = 'З CTA ' + Math.round(offers / CYCLE * 100) + '%';
    const note = host.querySelector('output');
    note.hidden = mode === 'off';
    note.classList.toggle('warn', empty);
    note.textContent = empty ? 'Додайте текст або посилання до бренду' :
      mode === 'always' ? 'Заклик у кожному відео' : next < 0 ? 'Заклик у кожному п’ятому відео' :
        'Наступне відео · ' + (next + 1) + ' з 5 · ' + (next === 4 ? 'з CTA' : 'без CTA');
  };

  const engines = c => [
    { value: 'auto', title: 'Автовибір', note: FW.label(c.routing), glyph: 'sliders' },
    { value: 'local', title: 'Локальна', note: c.local ? '$0 за API' : 'Недоступна', glyph: 'bolt',
      disabled: !c.local, hint: c.local ? c.local_model : 'Локальну модель не налаштовано' },
    { value: 'cloud', title: 'Хмарна', note: c.cloud ? 'Без резерву' : 'Недоступна', glyph: 'send',
      disabled: !c.cloud, hint: c.cloud ? c.cloud_model : 'Хмарний рушій не налаштовано' }
  ];

  const route = ctx => {
    const c = ctx.caps;
    const mode = ctx.draft.script_engine;
    if (mode === 'cloud' && !c.cloud || mode === 'local' && !c.local) return K.note('Вибрана модель недоступна', 'warn');
    const localFirst = mode === 'local';
    const model = localFirst ? c.local_model : mode === 'cloud' ? c.cloud_model : c.primary_model || c.cloud_model || c.local_model;
    const provider = localFirst && c.routing === 'hybrid' ? 'LM Studio' :
      ({ lmstudio: 'LM Studio', gemini: 'Gemini', openai: 'OpenAI', ollama: 'Ollama' })[c.provider];
    const backup = c.routing === 'hybrid' && mode !== 'cloud' &&
      (localFirst ? c.cloud && 'Хмарний резерв · ' + c.cloud_model : c.local && 'Локальний резерв · ' + c.local_model);
    return box('st-grow', el('strong', {}, [provider, model || 'Модель не задано'].filter(Boolean).join(' · ')),
      backup && K.note(backup), mode === 'auto' && !c.local && !c.cloud && K.note('Немає доступних моделей', 'warn'));
  };

  const blacklistDetail = lang => {
    const body = el('div', { class: 'st-grow' }, K.note('Відкрийте, щоб завантажити…'));
    const det = FW.detail('Стоп-слова та відмови', body);
    let loaded = false;
    det.addEventListener('toggle', async () => {
      if (!det.open || loaded) return;
      loaded = true;
      body.replaceChildren(K.note('Завантаження…'));
      try {
        const res = await FW.get('studio/blacklist?lang=' + encodeURIComponent(lang));
        const list = res?.blacklist || [];
        const refusals = res?.refusals || [];
        const chips = items => box('u2-stop-list', items.map(t => el('span', { class: 'u2-stop-chip' }, t)));
        const kids = [];
        if (list.length) kids.push(K.note('Стоп-слова (' + list.length + ')'), chips(list));
        if (refusals.length) kids.push(K.note('Відмови (' + refusals.length + ')'), chips(refusals));
        body.replaceChildren(...(kids.length ? kids : [K.note('Список порожній · ' + (res?.lang || lang))]));
      } catch (err) {
        loaded = false;
        body.replaceChildren(K.note(FW.errorText(err), 'warn'));
      }
    });
    return det;
  };

  const settings = ctx => {
    const d = ctx.draft;
    const budgetHost = box('st-budget', budget(presetOf(ctx)));
    const model = el('div', { 'aria-live': 'polite' }, route(ctx));
    const split = box('st-split-host', box('st-split', Array.from({ length: CYCLE }, () => el('i'))),
      box('st-split-legend', el('span', { class: 'st-key content' }), el('span', { class: 'st-key offer' })),
      el('output', { class: 'ns-note' }));
    paintSplit(split, ctx);
    const note = el('textarea', { class: 'u2-note-input', maxlength: 400,
      placeholder: 'Короткий тон або вимога до сценарію…', 'aria-label': 'Додаткова інструкція',
      oninput: e => ctx.set('custom_instruction', e.target.value) });
    note.value = d.custom_instruction || '';
    const strict = [K.segmented('Чи триматися теми', STRICTNESS, d.angle_strictness || 'strict', v => ctx.set('angle_strictness', v)), blacklistDetail(ctx.brand?.language || 'en')];
    return [
      FW.quotaPreset(ctx.data),
      K.group(ctx.data.geo_preset ? 'Базова тривалість' : 'Тривалість', K.segmented('Тривалість', [['short_40s', '40 с'], ['rewards_70s', '70 с']], d.target_duration_preset, v => {
        ctx.set('target_duration_preset', v);
        budgetHost.replaceChildren(budget(presetOf(ctx)));
      }), budgetHost),
      K.group('Стиль і тон',
        K.choices('Тон сценарію', TONES, d.tone_preset || 'dynamic_facts', v => ctx.set('tone_preset', v), { columns: 2 }),
        note,
        !FW.expert() ? null : strict),
      K.more(ctx, 'Більше налаштувань', FW.expert() ? null : K.group('Чи триматися теми', strict),
      K.group('Заклик у відео', K.choices('Заклик у відео', [{ value: 'ratio_80_20', title: 'Кожне 5-те' }, { value: 'always', title: 'Завжди' }, { value: 'off', title: 'Без заклику' }],
        d.cta_rotation_mode, v => { ctx.set('cta_rotation_mode', v); paintSplit(split, ctx); }, { columns: 3 }), split),
      K.group('Хто пише текст', K.choices('Хто пише текст', engines(ctx.caps), d.script_engine, v => {
        ctx.set('script_engine', v);
        model.replaceChildren(route(ctx));
      }, { columns: 3 }), model))
    ];
  };

  // ---------- Результат ----------
  const usagePill = u => {
    if (!u) return null;
    const inTok = u.input_tokens || 0, outTok = u.output_tokens || 0, total = inTok + outTok;
    const dollars = (u.cost_micro || 0) / 1e6;
    const cost = dollars > 0 ? (dollars < 0.0001 ? '<$0.0001' : '~$' + dollars.toFixed(4))
      : (total > 0 ? '$0' : '0 ток. / без тарифу');
    const parts = [cost];
    if (total > 0) parts.push(inTok + '+' + outTok + ' ток.');
    if (u.model) parts.push(u.model);
    return el('span', { class: 'u2-usage', title: u.created_at || null }, parts.join(' · '));
  };

  const renderDraft = (ctx, story) => {
    if (!story.storyboard_hold || !story.revision) return null;
    const run = FW.btn('Змонтувати чернетку', async () => {
      run.disabled = true;
      try {
        const { edit } = await FW.scriptEditor.fetchEdit(story);
        await FW.send(FW.scriptEditor.storyPath(story.variant_id), edit, 'Монтаж запущено', 'PUT');
        await ctx.reload();
      } catch (err) {
        run.disabled = false;
        FW.toast(FW.errorText(err), 'bad');
      }
    }, 'play', 'primary small');
    return run;
  };

  // Target and accepted intervals differ. The red state is reserved for a failed check.
  const meter = (label, value, norm, accepted, max) => {
    const fits = pair => pair && value >= pair[0] && value <= pair[1];
    const zones = [];
    if (accepted && norm) {
      zones.push({ from: accepted[0], to: norm[0], tone: 'warn' }, { from: norm[1], to: accepted[1], tone: 'warn' });
    }
    if (norm) zones.push({ from: norm[0], to: norm[1], tone: 'ok' });
    const node = K.meter({ label, value, min: 0, max, zones,
      format: v => norm ? v + ' / ' + span(norm) : String(v),
      ticks: ['0', accepted && 'Допустимо ' + span(accepted), String(max)].filter(Boolean) });
    if (fits(norm)) node.classList.add('st-fit');
    else if (norm && !fits(accepted)) node.classList.add('st-miss');
    return node;
  };
  const meters = (ctx, story) => {
    const all = ctx.data.presets || [];
    const p = all.find(x => x.id === story.preset) || presetOf(ctx);
    const top = key => Math.max(0, ...all.map(x => x[key]?.[1] || 0));
    const scenes = (story.scenes || []).length;
    return [
      meter('Слова', story.words, p?.words, p?.accept_words, Math.ceil(Math.max(top('accept_words'), top('words'), story.words, 1) / 10) * 10),
      meter('Сцени', scenes, p?.scenes, p?.accept_scenes, Math.max(top('accept_scenes'), top('scenes'), scenes) + 2)
    ];
  };

  const structure = (ctx, story) => {
    const scenes = story ? FW.count(story.scenes?.length || 0, 'сцена', 'сцени', 'сцен') : span(presetOf(ctx)?.scenes, ' сцен');
    const cta = story ? (story.cta_applied ? 'Із закликом' : 'Без заклику') : FW.label(ctx.draft.cta_rotation_mode);
    return box('row', FW.pill('Початок', 'blue'), el('i', { class: 'st-arrow', 'aria-hidden': 'true' }),
      el('strong', {}, 'Основа · ' + scenes), el('i', { class: 'st-arrow', 'aria-hidden': 'true' }),
      FW.pill(story ? cta : 'CTA · ' + cta, story?.cta_applied ? 'ok' : ''));
  };

  const output = ctx => {
    const story = ctx.test?.data?.variant_id ? ctx.test.data : (ctx._pickedStory || ctx.data.story);
    if (!story) return [K.testResult(ctx), K.group('План сценарію', structure(ctx)),
      K.empty('Ще немає сценарію', FW.btn('Обрати тему', () => FW.openNodeStudio({ type: 'scout', brand: ctx.node.brand_id }), 'bulb'))];
    const host = box('st-meters', meters(ctx, story));
    meterHosts.set(ctx, host);
    const editor = FW.scriptEditor.makeEditor(ctx, story);
    const usage = usagePill(ctx.data.usage);
    const nearest = FW.scriptEditor.nearestHint?.(ctx, story) || null;
    const facts = FW.scriptEditor.factsHint?.(ctx, story) || null;
    return [
      K.testResult(ctx),
      K.group('Останній сценарій', box('st-grow', story.angle && el('strong', {}, story.angle),
        K.note([FW.label(story.preset, ''), story.model].filter(Boolean).join(' · ')), usage), nearest, facts, structure(ctx, story)),
      host,
      K.group('Розкадровка', renderDraft(ctx, story), FW.scriptEditor.board(story, editor), editor.host, FW.detail('Повний текст',
        box('st-grow', el('strong', {}, story.hook), (story.scenes || []).map(s => el('p', {}, s.text)))))
    ];
  };

  const update = (ctx, key) => {
    if (!ctx.data.story && (key === 'target_duration_preset' || key === 'cta_rotation_mode')) ctx.redraw('output');
    if (key !== 'target_duration_preset') return;
    const host = meterHosts.get(ctx);
    if (host && ctx.data.story) host.replaceChildren(...meters(ctx, ctx.data.story));
    ctx.redraw('input');
  };

  FW.registerNodeStudio('script', { title: 'Сценарій', icon: 'script', input, settings, output, update });
})();
