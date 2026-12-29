'use strict';
// Node Studio «Сценарій»: the settings of a script (length, tone, repeats, call to action, model) and the
// registration of the window. The materials are in studio_script_input.js, the result in studio_script_editor.js.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit, S = FW.scriptStudio;
  const CYCLE = 5; // one 80/20 rotation: four organic videos, the fifth sells (monetize.CarriesCTA)
  const OFFERS = { ratio_80_20: 1, always: CYCLE, off: 0 };
  const TONES = [
    { value: 'dynamic_facts', title: 'Динамічні факти', glyph: 'chart' },
    { value: 'aggressive_hook', title: 'Гучний початок', glyph: 'bolt' },
    { value: 'storytelling', title: 'Сторителінг', glyph: 'script' },
    { value: 'top_list', title: 'Топ-список', glyph: 'layers' }
  ];
  // What the core does with it (memoryInstruction, duplicateInMode): how close a new story may come to the
  // used ones. The rules about facts are the same in every mode.
  const STRICTNESS = [['strict', 'Суворо', 'Лише новий сюжет: схожі на використані відхиляються'],
    ['balanced', 'Збалансовано', 'Схожий сюжет можливий, якщо теза й хук нові'],
    ['free', 'Вільно', 'До сюжету можна повернутися, лише назва має бути новою']];
  const presetOf = ctx => (ctx.data.presets || []).find(p => p.id === ctx.draft.target_duration_preset) || null;
  const secOf = ctx => ctx.draft.target_duration_preset === 'rewards_70s' ? 70 : 40;
  const span = (pair, unit = '') => Array.isArray(pair) ? pair[0] + '–' + pair[1] + unit : '—';

  // ---------- Матеріали ----------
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
      hooks.push(box('st-plain', box('st-row', K.note(FW.label(v.platform)),
        el('strong', {}, FW.count(v.views, 'перегляд', 'перегляди', 'переглядів'))), el('p', {}, hook)));
      if (hooks.length === 3) break;
    }
    if (hooks.length) return K.group('Хуки за переглядами', hooks);
    const angles = (D.analytics?.angles?.[brand] || []).filter(a => a.tier === 'Top');
    return angles.length ? K.group('Сильні сюжети', angles.map(a => box('st-plain', el('strong', {}, a.title),
      K.note('Середні перегляди · ' + FW.num(a.views)))))
      : K.group('Хуки за переглядами', K.note('Ще немає вимірів для порівняння'));
  };
  const input = ctx => [ctx.target.feedback && feedback(ctx), S.input(ctx)];

  // ---------- Налаштування ----------
  const budget = p => K.stats(K.stat('Слова', span(p?.words)), K.stat('Сцени', span(p?.scenes)), K.stat('Відео', span(p?.video_sec, ' с')));
  const length = ctx => {
    const host = box('st-budget'), slot = box('sc-slot-host');
    const paint = () => {
      host.replaceChildren(budget(presetOf(ctx)));
      slot.replaceChildren(...[FW.quotaPreset(ctx.data, secOf(ctx))].filter(Boolean));
    };
    paint();
    return K.group('Тривалість', K.segmented('Тривалість', [['short_40s', '40 с'], ['rewards_70s', '70 с']], ctx.draft.target_duration_preset, v => {
      ctx.set('target_duration_preset', v);
      paint();
    }), host, slot);
  };

  // Five cells of one rotation: plain videos are grey, the ones with an offer blue, the next is outlined.
  const paintSplit = (host, ctx) => {
    const mode = ctx.draft.cta_rotation_mode;
    const offers = OFFERS[mode] ?? 0;
    const cta = ctx.data.cta || {};
    const growing = ctx.data.offer?.sells === false, empty = growing || !cta.text && !cta.offer;
    const next = !empty && mode === 'ratio_80_20' && Number.isInteger(cta.slot) ? cta.slot % CYCLE : -1;
    host.querySelectorAll('.st-split i').forEach((cell, i) => {
      const offer = i >= CYCLE - offers;
      cell.className = (offer ? 'offer' : 'content') + (offer && empty ? ' void' : '') + (i === next ? ' next' : '');
      cell.title = (offer ? (empty ? 'Заклик не додається' : 'Із закликом') : 'Без заклику') + (i === next ? ' · наступне відео' : '');
    });
    const [content, offer] = host.querySelectorAll('.st-key');
    content.textContent = 'Без заклику ' + Math.round((CYCLE - offers) / CYCLE * 100) + '%';
    offer.textContent = 'Із закликом ' + Math.round(offers / CYCLE * 100) + '%';
    const note = host.querySelector('output');
    note.hidden = mode === 'off';
    note.classList.toggle('warn', empty && !growing);
    note.textContent = growing ? 'Поки канали бренду лише ростуть, усі відео без заклику' : empty ? 'У бренду немає тексту заклику чи посилання' :
      mode === 'always' ? 'Заклик у кожному відео' : next < 0 ? 'Заклик у кожному п’ятому відео' :
        'Наступне відео · ' + (next + 1) + ' з 5 · ' + (next === 4 ? 'із закликом' : 'без заклику');
  };
  const rotation = ctx => {
    const split = box('st-split-host', box('st-split', Array.from({ length: CYCLE }, () => el('i'))),
      box('st-split-legend', el('span', { class: 'st-key content' }), el('span', { class: 'st-key offer' })), el('output', { class: 'ns-note' }));
    paintSplit(split, ctx);
    return K.group('Заклик у відео', K.choices('Заклик у відео', [{ value: 'ratio_80_20', title: 'Кожне 5-те' }, { value: 'always', title: 'Завжди' }, { value: 'off', title: 'Ніколи' }],
      ctx.draft.cta_rotation_mode, v => { ctx.set('cta_rotation_mode', v); paintSplit(split, ctx); }, { columns: 3 }), split);
  };

  const engines = c => [
    { value: 'auto', title: 'Автовибір', note: FW.label(c.routing), glyph: 'sliders' },
    { value: 'local', title: 'Локальна', note: c.local ? '$0 за API' : 'Недоступна', glyph: 'bolt',
      why: !c.local && 'Локальну модель не підключено. Її додають у «Налаштування → Підключення»', hint: c.local_model },
    { value: 'cloud', title: 'Хмарна', note: c.cloud ? 'Без резерву' : 'Недоступна', glyph: 'send',
      why: !c.cloud && 'Хмарну модель не підключено. Її додають у «Налаштування → Підключення»', hint: c.cloud_model }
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
  const writer = ctx => {
    const model = el('div', { 'aria-live': 'polite' }, route(ctx));
    return K.group('Хто пише текст', K.choices('Хто пише текст', engines(ctx.caps), ctx.draft.script_engine, v => {
      ctx.set('script_engine', v);
      model.replaceChildren(route(ctx));
    }, { columns: 3 }), model);
  };

  const blacklist = lang => {
    const body = el('div', { class: 'st-grow' }, K.note('Відкрийте, щоб завантажити…'));
    const det = FW.detail('Стоп-слова та відмови', body);
    let loaded = false;
    det.addEventListener('toggle', async () => {
      if (!det.open || loaded) return;
      loaded = true;
      body.replaceChildren(K.note('Завантаження…'));
      try {
        const res = await FW.get('studio/blacklist?lang=' + encodeURIComponent(lang));
        const chips = items => box('u2-stop-list', items.map(t => el('span', { class: 'u2-stop-chip' }, t)));
        const kids = [['Стоп-слова', res?.blacklist || []], ['Відмови', res?.refusals || []]]
          .flatMap(([name, items]) => items.length ? [K.note(name + ' (' + items.length + ')'), chips(items)] : []);
        body.replaceChildren(...(kids.length ? kids : [K.note('Список порожній · ' + (res?.lang || lang))]));
      } catch (err) {
        loaded = false;
        body.replaceChildren(K.note(FW.errorText(err), 'warn'));
      }
    });
    return det;
  };
  const strictness = ctx => {
    const now = ctx.draft.angle_strictness || 'strict', hint = el('small', { class: 'ns-note', 'aria-live': 'polite' });
    const paint = value => { hint.textContent = STRICTNESS.find(([v]) => v === value)?.[2] || ''; };
    paint(now);
    return K.group('Дотримання фактів', K.segmented('Дотримання фактів', STRICTNESS.map(([v, title]) => [v, title]), now, v => {
      ctx.set('angle_strictness', v);
      paint(v);
    }), hint, blacklist(ctx.brand?.language || 'en'));
  };
  const style = ctx => {
    const note = el('textarea', { class: 'u2-note-input', maxlength: 400, placeholder: 'Короткий тон або вимога до сценарію…', 'aria-label': 'Додаткова інструкція',
      oninput: e => ctx.set('custom_instruction', e.target.value) });
    note.value = ctx.draft.custom_instruction || '';
    return K.group('Стиль і тон', K.choices('Тон сценарію', TONES, ctx.draft.tone_preset || 'dynamic_facts', v => ctx.set('tone_preset', v), { columns: 2 }), note);
  };

  const lessons = ctx => K.group('Досвід опублікованих відео', K.toggle('Враховувати результати', ctx.draft.use_feedback, v => ctx.set('use_feedback', v),
    { hint: 'Модель бачить сюжети, що спрацювали чи ні. Це підказка: налаштування й розклад не змінюються' }));

  const settings = ctx => [length(ctx), style(ctx), strictness(ctx), rotation(ctx), lessons(ctx), writer(ctx)];

  // Settings change neither the lists nor the open texts: only the notes and the scales that depend on them.
  const update = (ctx, key) => {
    if (key === 'target_duration_preset') ctx.redraw('input');
    else S.syncOrder(ctx);
    FW.scriptEditor.sync(ctx);
  };

  FW.registerNodeStudio('script', { title: 'Сценарій', icon: 'script', test: false, input, settings, output: FW.scriptEditor.output, update });
})();
