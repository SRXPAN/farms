'use strict';
// Inspector of the node «Сценарій»: what is written now, what the next draft is about, the drafts and the texts before them.
(() => {
  const { el, box, btn, primary, line, lines, section, data: D } = FW;
  const topics = () => (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));
  const need = FW.scriptShots;
  const variants = () => (D.variants || []).filter(v => FW.inBrand(v.brand_id));
  const variant = id => (D.variants || []).find(v => v.id === id);
  const hook = v => FW.human(FW.json(v.script_json).hook_text).trim();

  // ---------- the topic of the next draft ----------
  // The choice lives until the window is closed, one for every brand scope.
  const slot = () => 'fastcore.script-topic:' + (FW.brand || '');
  const memory = new Map();
  const remembered = () => {
    try { return sessionStorage.getItem(slot()); } catch { return memory.get(slot()); }
  };
  const remember = id => {
    memory.set(slot(), id);
    try { sessionStorage.setItem(slot(), id); } catch { /* the choice still works until a reload */ }
  };
  const chosen = (list = topics()) => list.find(t => t.id === remembered()) || list.find(t => t.shots_clean > 0) || list[0] || null;
  const topicName = t => [t.query, !FW.brand && D.brands?.length > 1 && FW.brandName(t.brand_id)].filter(Boolean).join(' · ');

  // One control for the whole session: a redraw behind an open menu neither closes it nor takes the focus.
  let chooser = null, chooserKey = '';
  function topicChoice(list, current) {
    if (!chooser) {
      const select = FW.select(null, [], '', { 'aria-label': 'Тема чернетки', onchange: e => {
        remember(e.target.value);
        FW.refreshInspector();
      } });
      chooser = box('script-topic-select', select);
    }
    const select = chooser.querySelector('select');
    const key = JSON.stringify(list.map(t => [t.id, topicName(t)]));
    if (key !== chooserKey) {
      chooserKey = key;
      select.replaceChildren(...list.map(t => el('option', { value: t.id }, topicName(t))));
    }
    if (select.value !== current.id) select.value = current.id;
    if (chooser.contains(document.activeElement)) {
      queueMicrotask(() => chooser.querySelector('.ui-select-btn')?.focus({ preventScroll: true }));
    }
    return chooser;
  }

  // ---------- the main action ----------
  // Why a new draft cannot start now. The core writes one text at a time and keeps no queue.
  function blocked(job) {
    if (job) return 'Зачекайте, поки буде готовий цей текст';
    if (FW.scriptState('').job) return 'Ферма пише сценарій для іншого бренду';
    if (!FW.run?.running) return '';
    return /^Draft/.test(FW.run.kind) ? 'Чернетка починається…' : 'Ферма зайнята: ' + FW.job(FW.run);
  }
  const writing = job => {
    const title = FW.human(job.title);
    return box('script-writing', el('p', { role: 'status', title: FW.scriptJobLine(job) },
      el('span', { class: 'ellipsis' }, 'Генерується: ' + title), el('span', { class: 'script-stage' }, '· ' + job.stage_label)),
    FW.scriptBar(job));
  };
  function footage(t) {
    if (t.shots_clean >= need(t)) return null;
    const text = t.shots_clean ? 'Прийнятих кадрів ' + t.shots_clean + ' з ' + need(t) + '. Тексту це не заважає: кадрів ферма дошукає після схвалення.'
      : 'Прийнятих кадрів ще немає. Спершу буде текст, кадри знайдуться після схвалення.';
    return box('script-note', el('small', {}, text),
      btn('Шукати кадри', () => FW.scout(t), 'search', 'small', { 'data-key': 'scout' }));
  }
  function order() {
    const list = topics(), topic = chosen(list), { job } = FW.scriptState(), reason = blocked(job);
    if (!topic) {
      return [
        btn('Додати тему', () => FW.topicForm(), 'plus', 'primary', { 'data-key': 'topic' }),
        btn('Запустити чергу', () => FW.act('run', { dry_run: false }, 'Обробку запущено'), 'play', '', { 'data-key': 'queue', disabled: Boolean(reason), title: reason || null }),
        job ? writing(job) : el('small', { class: 'script-wide' }, reason || 'Тем ще немає. Додайте тему або напишіть текст за відео донора в студії.')
      ];
    }
    const start = btn('Нова чернетка', () => FW.generate(topic, 1, true), 'play', 'primary',
      { 'data-key': 'draft', disabled: Boolean(reason), title: reason || 'Написати чернетку · ' + topic.query });
    // The running text may be about something else, so the topic of the next one waits.
    const about = job ? null : list.length > 1 ? topicChoice(list, topic)
      : el('span', { class: 'script-topic ellipsis', title: topic.query }, el('small', {}, 'Тема '), el('strong', {}, topic.query));
    return [box('script-order', start, about), job ? writing(job) : reason ? el('small', { class: 'script-wide' }, reason) : footage(topic)];
  }

  // ---------- the texts ----------
  const openDraft = d => FW.openNodeStudio({ type: 'script', brand: brandOf(d), draft: d.variant_id });
  const brandOf = d => variant(d.variant_id)?.brand_id || (D.topics?.topics || []).find(t => t.id === d.topic_id)?.brand_id || FW.brand || '';
  const watch = v => FW.ib('Відкрити відео', 'play', () => FW.studio(v.id, v.publication_id), 'small');
  // A donor draft keeps the speech of its fragment, so it has a source and a length but no scenes.
  function facts(d) {
    const scenes = d.source_type === 'topic' && FW.json(variant(d.variant_id)?.script_json).scenes?.length;
    return [(d.source_type === 'donor' ? 'Донор: ' : 'Тема: ') + FW.human(d.source_title), d.sec > 0 && d.sec + ' с',
      scenes && FW.count(scenes, 'сцена', 'сцени', 'сцен')].filter(Boolean).join(' · ');
  }
  function latest(node, state) {
    const draft = state.drafts[0], shown = state.last;
    // The «Студія» button in the head opens the text shown here.
    FW.studioAim = { id: node.id, target: shown ? { brand: brandOf(shown), ...(draft && { draft: draft.variant_id }) } : {} };
    const head = box('split', el('h3', {}, 'Останній сценарій'),
      state.count > 0 && FW.pill(FW.draftsLabel(state.count)));
    if (!shown) return section(head, FW.none('Ще немає сценарію'));
    const v = variant(shown.variant_id), name = FW.scriptName(shown), about = facts(shown);
    const action = v && (FW.editButton(v) || !draft && btn('Відкрити відео', () => FW.studio(v.id, v.publication_id), 'play', 'small'));
    return section(head,
      el('button', { type: 'button', class: 'script-preview', title: 'Відкрити в студії «Сценарій»', 'data-key': 'preview',
        onclick: () => draft ? openDraft(draft) : FW.openNodeStudio({ type: 'script', brand: brandOf(shown) }) },
      el('span', { class: 'quick-hook clamp' }, name), el('small', { class: 'ellipsis', title: about }, about)),
      action && FW.row(keyed(action, 'edit:' + v.id)));
  }
  const keyed = (button, key) => {
    if (button) button.dataset.key = key;
    return button;
  };
  const draftRow = d => line(null, box('stack-tight',
    el('button', { type: 'button', class: 'line-open ellipsis', title: FW.scriptName(d), 'data-key': 'draft:' + d.variant_id, onclick: () => openDraft(d) }, FW.scriptName(d)),
    el('small', { class: 'ellipsis', title: facts(d) }, facts(d))), null, keyed(FW.editButton(variant(d.variant_id)), 'edit:' + d.variant_id));
  const oldRow = v => line(null, FW.videoName(v), v.brand_name, keyed(FW.editButton(v) || watch(v), 'edit:' + v.id));

  // ---------- the model ----------
  // The last answer is drawn at once and replaced only by a different one, so a redraw does not blink.
  const answers = new Map();
  function modelValues(brand, count) {
    const reply = answers.get(brand);
    if (!reply) return box('quick-content', el('small', { role: 'status' }, reply === null ? 'Немає даних' : 'Завантаження…'));
    const c = reply.capabilities, s = reply.settings;
    const model = s.script_engine === 'local' ? c.local_model : s.script_engine === 'cloud' ? c.cloud_model : c.primary_model || c.cloud_model || c.local_model;
    return FW.values({
      Маршрут: FW.label(s.script_engine === 'auto' ? c.routing : s.script_engine, 'Авто'),
      Модель: model || 'Не задано',
      Чернеток: count
    });
  }
  function modelState(brand, count) {
    const host = section('Стан LLM', modelValues(brand, count));
    const ask = async () => {
      const before = JSON.stringify(answers.get(brand));
      try {
        const { capabilities = {}, settings = {} } = await FW.get('studio/node?' + new URLSearchParams({ type: 'script', brand }));
        answers.set(brand, { capabilities, settings });
      } catch {
        if (!answers.get(brand)) answers.set(brand, null);
      }
      if (host.isConnected && JSON.stringify(answers.get(brand)) !== before) host.lastElementChild.replaceWith(modelValues(brand, count));
    };
    queueMicrotask(ask);
    return host;
  }

  const running = () => Boolean(FW.run?.running) && FW.job(FW.run);
  FW.inspectors.script = {
    // Everything the panel shows. The job comes with SSE, so its stage and title redraw the action.
    signature: () => [FW.scriptState(), blocked(null), running(), remembered(),
      topics().map(t => [t.id, t.query, t.shots_clean, need(t)]),
      variants().map(v => [v.id, v.status, v.updated_at, v.publication_id])],
    // Nothing here is typed, so an open journal or a focused button never holds a redraw back.
    editable: false,
    actions: order,
    body(node) {
      const state = FW.scriptState(), shown = state.last;
      const taken = new Set([shown, ...state.drafts].map(d => d?.variant_id));
      const old = variants().filter(v => !taken.has(v.id) && hook(v))
        .sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at))).slice(0, 8);
      return [latest(node, state), modelState((shown && brandOf(shown)) || FW.brand || '', state.count),
        state.drafts.length > 1 && section('Чернетки', lines(state.drafts.slice(1).map(draftRow))),
        old.length > 0 && section('Попередні', lines(old.map(oldRow)))];
    }
  };
  // A job of another node starts without new data: the button must learn about it.
  FW.on('run', () => { if (FW.selected === 'script') FW.refreshInspector(); });
})();
