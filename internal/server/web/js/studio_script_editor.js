'use strict';
// Node Studio «Сценарій», the right column: the running job, the script part by part and its approval.
// A text opens in its own place. It lives in the state of the studio until its author saves or cancels it.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit, S = FW.scriptStudio;
  const storyPath = id => 'variants/' + encodeURIComponent(id) + '/storyboard';
  const RETURNS = 'Після збереження відео повернеться в чернетки, озвучку й монтаж доведеться зробити знову';
  const wordCount = n => FW.count(n, 'слово', 'слова', 'слів');
  const span = pair => pair[0] + '–' + pair[1];

  // The nodes of the column live as long as the window: a background reading never takes the caret away.
  const views = new WeakMap(); // ctx -> { job, story, bar, rows, drawn, meters, elapsed, startedAt, stage }
  const viewOf = ctx => {
    let v = views.get(ctx);
    if (!v) {
      views.set(ctx, v = { job: box('sc-job-host'), story: box('sc-story'), bar: el('footer', { class: 'sc-bar' }), rows: new Map(), hints: new Map() });
      const timer = setInterval(() => {
        if (v.elapsed) v.elapsed.textContent = elapsed(v.startedAt);
        if (v.stage) v.stage.textContent = montageStage();
      }, 1000);
      ctx.cleanup(() => clearInterval(timer));
    }
    return v;
  };
  const elapsed = at => at ? FW.duration(Math.max(0, (Date.now() - Date.parse(at)) / 1000)) : '';
  const montageStage = () => {
    const at = FW.activity().find(a => ['voice', 'render', 'qc'].includes(a.key));
    return at ? [FW.STAGES[at.key], at.pct != null && Math.round(at.pct) + '%'].filter(Boolean).join(' · ') : 'Озвучка й монтаж';
  };

  // ---------- the parts of a script ----------
  const isDonor = story => story.source_type === 'donor';
  const partsOf = story => {
    const list = [{ key: 'hook', kind: 'hook', label: 'Хук', text: story.hook || '', max: 300, rewrite: true }];
    if (!isDonor(story)) (story.scenes || []).forEach((s, idx) => list.push({ key: 'scene:' + idx, kind: 'scene', idx, label: 'Сцена ' + (idx + 1) + (story.text?.scenes?.[idx]?.role ? ' · ' + story.text.scenes[idx].role : ''), text: s.text, max: 600, rewrite: true, shot: !story.text?.text_only && s }));
    else if (story.fragment) list.push({ key: 'fragment', kind: 'fragment', label: 'Фрагмент', text: story.fragment.text });
    list.push({ key: 'caption', kind: 'caption', label: isDonor(story) ? 'Підпис' : 'Заклик', text: story.caption || '', max: 2200 });
    return list;
  };
  const editOf = (ctx, story, part) => S.state(ctx).edits.get(story.variant_id + '|' + part.key);
  const presetOf = (ctx, story) => story.budget || (ctx.data.presets || []).find(p => p.id === (story.preset || ctx.draft.target_duration_preset));
  // Words and seconds as they will be after the open texts are saved. The estimate is the one of the core.
  const sizeOf = (ctx, story) => {
    const f = story.fragment;
    if (isDonor(story)) return { words: story.words || S.words(f?.text), sec: f ? Math.round((f.end_ms - f.start_ms) / 1000) : 0 };
    const words = partsOf(story).filter(p => p.kind === 'scene').reduce((n, p) => n + S.words(editOf(ctx, story, p)?.text ?? p.text), 0);
    const p = presetOf(ctx, story);
    return { words, sec: p ? Math.round(words * p.target_sec * 2 / (p.words[0] + p.words[1])) : 0 };
  };

  // ---------- editing ----------
  const focusPart = (ctx, key) => viewOf(ctx).rows.get(key)?.querySelector('textarea, button.st-beat-text')?.focus({ preventScroll: true });
  const open = (ctx, story, part) => {
    const st = S.state(ctx), key = story.variant_id + '|' + part.key;
    st.pick = story.variant_id;
    if (!st.edits.has(key)) {
      st.edits.set(key, { key, variant: story.variant_id, part: part.key, kind: part.kind, idx: part.idx, base: part.text, text: part.text, note: '', error: '' });
    }
    return st.edits.get(key);
  };
  const redraw = (ctx, edit) => {
    const story = S.current(ctx), part = story?.variant_id === edit.variant && partsOf(story).find(p => p.key === edit.part);
    if (part) drawPart(ctx, story, part);
    sync(ctx);
  };

  // The revision guards the script: after a refusal the fresh one is read and the text stays open.
  const save = async (ctx, edit) => {
    const story = S.find(ctx, edit.variant), text = edit.text.trim();
    const done = { hook: 'Хук збережено', scene: 'Сцену збережено', caption: 'Підпис збережено' }[edit.kind] + (story?.storyboard_hold ? '' : '. Відео повернулося в чернетки');
    try {
      if (!text) throw Error('Текст порожній');
      if (!story?.revision) throw Error('Цей сценарій уже не можна змінити');
      const body = { variant_id: story.variant_id, revision: story.revision };
      if (edit.kind === 'scene') await FW.send('studio/script/scene', { ...body, scene_idx: edit.idx, narration: text, shot_id: '' }, done, 'PUT');
      else await FW.send('studio/script/hook', edit.kind === 'hook' ? { ...body, hook_text: text } : { ...body, hook_text: story.hook, caption_text: text }, done, 'PUT');
    } catch (error) {
      edit.error = FW.errorText(error);
      await S.refresh(ctx).catch(() => {});
      const fresh = S.find(ctx, edit.variant);
      if (story?.revision && fresh?.revision && fresh.revision !== story.revision) edit.error = 'Сценарій змінився в іншому місці. Ваш текст лишився тут, збережіть його ще раз';
      redraw(ctx, edit);
      throw Error(edit.error);
    }
    S.state(ctx).edits.delete(edit.key);
    await S.refresh(ctx);
    redraw(ctx, edit);
    focusPart(ctx, edit.part);
  };
  const cancel = (ctx, edit) => {
    S.state(ctx).edits.delete(edit.key);
    redraw(ctx, edit);
    focusPart(ctx, edit.part);
  };

  // What a line rests on is saved at once: it is a decision, not a text being typed.
  const saveSource = (ctx, story, part) => async change => {
    const now = S.find(ctx, story.variant_id) || story;
    await FW.send('studio/script/scene', { variant_id: now.variant_id, revision: now.revision, scene_idx: part.idx, narration: '', shot_id: '', ...change }, 'Збережено', 'PUT');
    await S.refresh(ctx);
  };
  const remarkKey = part => part.kind === 'scene' ? 's' + (part.idx + 1) : part.kind;

  // A suggestion goes into the open text. Nothing is saved until the author does it.
  const rewrite = async (ctx, story, part) => {
    const edit = open(ctx, story, part);
    if (edit.busy) return;
    Object.assign(edit, { busy: true, error: '', note: '' });
    redraw(ctx, edit);
    try {
      const now = S.find(ctx, story.variant_id) || story;
      const { text } = await FW.send('studio/script/rewrite', { variant_id: now.variant_id, revision: now.revision, part: part.kind, scene_idx: part.idx || 0, current: edit.text });
      Object.assign(edit, { text, note: 'Новий варіант. Збережіть його або скасуйте' });
    } catch (error) {
      edit.error = S.reason(error);
    }
    edit.busy = false;
    if (S.state(ctx).edits.get(edit.key) !== edit || !ctx.panel.dialog.open) return;
    redraw(ctx, edit);
    focusPart(ctx, edit.part);
  };

  const editForm = (ctx, story, part, edit) => {
    const area = el('textarea', { class: 'u2-note-input sc-area', maxlength: part.max, 'aria-label': part.label, 'data-edit': part.key, readonly: Boolean(edit.busy) });
    area.value = edit.text;
    const count = el('small', { class: 'sc-count' }), state = box('sc-status');
    const keep = FW.btn('Зберегти', () => save(ctx, edit).catch(() => {}), null, 'small');
    const paint = () => {
      count.textContent = wordCount(S.words(edit.text));
      FW.off(keep, edit.busy ? 'Пишеться інший варіант' : !S.isDirty(edit) ? 'Змін немає' : !edit.text.trim() ? 'Текст порожній' : '');
      state.replaceChildren(...[edit.busy && FW.scriptBar({ title: 'Пишеться інший варіант' }), edit.error && K.note(edit.error, 'bad'), edit.note && K.note(edit.note),
        edit.base !== part.text && K.note('Цю частину вже змінено в іншому місці. Збереження замінить її', 'warn'),
        !story.storyboard_hold && K.note(RETURNS, 'warn')].filter(Boolean));
    };
    area.addEventListener('input', () => {
      Object.assign(edit, { text: area.value, error: '', note: '' });
      paint();
      sync(ctx);
    });
    paint();
    return box('sc-edit', area, state, box('u2-actions', keep, FW.btn('Скасувати', () => cancel(ctx, edit), null, 'small ghost'),
      part.rewrite && FW.btn(edit.busy ? 'Пишемо…' : 'Перегенерувати', () => rewrite(ctx, story, part), 'refresh', 'small ghost', { why: edit.busy && 'Варіант уже пишеться' }), count));
  };

  // ---------- the shot of a scene ----------
  const pickShot = async (ctx, story, part, slot) => {
    const st = S.state(ctx), again = st.shots === part.key;
    const close = () => { st.shots = ''; slot.replaceChildren(); };
    viewOf(ctx).story.querySelectorAll('.st-beat-slot').forEach(s => s.replaceChildren());
    if (again) return close();
    st.shots = part.key;
    slot.replaceChildren(K.note('Завантаження кадрів…'));
    const { edit, choices = [], media = {} } = await FW.get(storyPath(story.variant_id)).catch(error => { close(); throw error; });
    if (st.shots !== part.key || !slot.isConnected) return;
    const used = new Set(story.scenes.filter((_, i) => i !== part.idx).map(s => s.shot_id));
    const list = choices.filter(x => media[x.id]?.has_video);
    const put = shot => FW.busy(grid, async () => {
      await FW.send('studio/script/scene', { variant_id: story.variant_id, revision: edit.revision, scene_idx: part.idx, narration: '', shot_id: shot }, 'Кадр замінено', 'PUT');
      Object.assign(st, { shots: '', pick: story.variant_id });
      await S.refresh(ctx);
    });
    const grid = box('u2-script-shots', list.map((sh, n) => {
      const now = sh.id === part.shot.shot_id, taken = used.has(sh.id), tags = sh.tags?.slice(0, 2).join(', ') || '#' + (n + 1);
      return el('button', { type: 'button', class: 'u3-shot-opt', 'aria-pressed': String(now), why: now ? 'Цей кадр уже в сцені' : taken && 'Кадр уже в іншій сцені', onclick: () => put(sh.id),
        title: now ? 'Поточний кадр' : taken ? 'Використано в іншій сцені' : tags },
      media[sh.id].has_thumb ? el('img', { src: '/media/shot/' + encodeURIComponent(sh.id) + '/thumb', alt: '', loading: 'lazy' }) : box('u3-shot-empty', icon('film', 16)),
      el('small', { class: 'ellipsis' }, (sh.duration_ms / 1000).toFixed(1) + ' с · ' + tags));
    }));
    slot.replaceChildren(box('sc-edit', box('split', el('strong', {}, 'Інший кадр'), FW.btn('Скасувати', close, null, 'small ghost')),
      !story.storyboard_hold && K.note(RETURNS, 'warn'), list.length ? grid : K.note('Немає інших прийнятих планів')));
    slot.scrollIntoView({ block: 'nearest' });
  };

  // ---------- one part ----------
  const metaOf = (story, part) => {
    if (part.kind === 'scene') return wordCount(S.words(part.text));
    if (part.kind === 'hook') return story.hook_duration_ms > 0 ? 'на екрані 0–' + FW.num(story.hook_duration_ms / 1000) + ' с' : 'напис на початку відео';
    if (part.kind === 'caption') return 'підпис під відео, ' + (story.cta_applied ? 'із закликом' + (story.offer_url ? ' і посиланням' : '') : 'без заклику');
    return FW.duration(story.fragment.start_ms / 1000) + ' – ' + FW.duration(story.fragment.end_ms / 1000) + ' · мова з відео, не змінюється';
  };
  function drawPart(ctx, story, part) {
    const li = viewOf(ctx).rows.get(part.key);
    if (!li) return;
    const edit = editOf(ctx, story, part), can = Boolean(story.revision) && part.kind !== 'fragment', slot = box('st-beat-slot');
    const start = () => {
      redraw(ctx, open(ctx, story, part));
      focusPart(ctx, part.key);
    };
    // A text with a genre has a reason for every shot, so its scenes open in their own window.
    const own = part.kind === 'scene' && story.text?.scenes?.[part.idx];
    const inspect = () => FW.sceneInspector({ variant: story.variant_id, scene: part.idx + 1, changed: () => S.refresh(ctx) });
    const shots = () => own ? inspect() : pickShot(ctx, story, part, slot);
    const tools = can && !edit && box('sc-tools', FW.ib('Змінити текст', 'edit', start, 'small'),
      part.rewrite && FW.ib('Перегенерувати', 'refresh', () => rewrite(ctx, story, part), 'small'), (part.shot || own) && FW.ib(part.shot ? 'Замінити кадр' : 'Кадр сцени', 'image', shots, 'small'));
    const picture = part.shot && K.thumb(part.shot.thumb, part.label);
    const text = edit ? editForm(ctx, story, part, edit)
      : can ? el('button', { type: 'button', class: 'st-beat-text', title: 'Змінити текст', onclick: start }, part.text || '—')
        : (part.text || part.kind !== 'fragment') && el('p', { class: 'st-beat-text' }, part.text || '—');
    li.replaceChildren(...[
      picture && (can ? el('button', { type: 'button', class: 'st-beat-shot', title: 'Замінити кадр', onclick: e => FW.busy(e.currentTarget, shots) }, picture,
        el('span', { class: 'st-play', 'aria-hidden': 'true' }, icon('image', 20))) : picture),
      box('st-beat-body', box('st-beat-head', el('strong', {}, part.label), !edit && el('small', {}, metaOf(story, part)), tools), text,
        part.kind === 'caption' && story.hashtags?.length > 0 && el('small', {}, story.hashtags.join(' ')),
        FW.textRemarks(story.text, remarkKey(part)), part.kind === 'scene' && !edit && FW.textSource(story.text, part.idx, story.revision && saveSource(ctx, story, part)),
        own && !edit && FW.sceneLine(own, inspect)), slot].filter(Boolean));
  }

  // ---------- the running job ----------
  const drawJob = ctx => {
    const v = viewOf(ctx), st = S.state(ctx), job = S.ownJob(ctx), sign = JSON.stringify([job, st.failure, st.arrived]);
    if (v.jobDrawn === sign) return;
    v.jobDrawn = sign;
    v.startedAt = job?.started_at;
    v.elapsed = job && el('time', {}, elapsed(job.started_at));
    v.job.replaceChildren(...[job && el('section', { class: 'sc-job', 'aria-live': 'polite', 'aria-label': 'Генерація сценарію' },
      box('sc-line', el('i', { class: 'dot blue pulse' }), el('strong', {}, job.stage_label), job.total > 1 && el('small', {}, job.done + ' з ' + job.total), v.elapsed),
      el('p', {}, (job.source_type === 'donor' ? 'Відео · ' : 'Тема · ') + FW.human(job.title)), FW.scriptBar(job)),
    st.failure && box('callout bad', icon('alert', 16), el('span', {}, 'Сценарій не написано. ' + st.failure), st.fix && FW.connections.fixButton(st.fix),
      FW.ib('Закрити', 'close', () => { st.failure = ''; drawJob(ctx); }, 'small')),
    st.arrived && box('sc-line', el('span', {}, 'Нова чернетка готова'), FW.btn('Відкрити', () => S.select(ctx, st.arrived), null, 'link'))].filter(Boolean));
  };

  // ---------- the script ----------
  // Target and accepted intervals differ. The red state is reserved for a failed check.
  const meter = (label, value, norm, accepted, max) => {
    const fits = pair => value >= pair[0] && value <= pair[1];
    const node = K.meter({ label, value, min: 0, max, format: n => n + ' / ' + span(norm), ticks: ['0', 'Допустимо ' + span(accepted), String(max)],
      zones: [{ from: accepted[0], to: norm[0], tone: 'warn' }, { from: norm[0], to: norm[1], tone: 'ok' }, { from: norm[1], to: accepted[1], tone: 'warn' }] });
    if (fits(norm)) node.classList.add('st-fit');
    else if (!fits(accepted)) node.classList.add('st-miss');
    return node;
  };
  const meters = (ctx, story) => {
    const p = presetOf(ctx, story), scenes = story.scenes?.length || 0, { words } = sizeOf(ctx, story);
    if (isDonor(story) || !p) return [];
    return [meter('Слова', words, p.words, p.accept_words, Math.ceil(Math.max(p.accept_words[1], words) * 1.1 / 10) * 10),
      meter('Сцени', scenes, p.scenes, p.accept_scenes, Math.max(p.accept_scenes[1], scenes) + 2)];
  };

  const usageLine = u => {
    const total = (u.input_tokens || 0) + (u.output_tokens || 0), dollars = (u.cost_micro || 0) / 1e6;
    const cost = dollars > 0 ? (dollars < 0.0001 ? '<$0.0001' : '~$' + dollars.toFixed(4)) : total > 0 ? '$0' : '0 ток. / без тарифу';
    return el('span', { class: 'u2-usage', title: 'Останній запит до моделі · ' + FW.when(u.created_at) }, [cost, total > 0 && u.input_tokens + '+' + u.output_tokens + ' ток.'].filter(Boolean).join(' · '));
  };
  const heading = (ctx, story) => {
    const p = presetOf(ctx, story), source = FW.human(story.source_title);
    const facts = [source && (isDonor(story) ? 'Відео · ' : 'Тема · ') + source, !isDonor(story) && p && (story.text?.by_content ? 'За змістом, ≈ ' + p.target_sec + ' с' : p.id === 'rewards_70s' ? '70 с' : '40 с'), story.text?.genre_title, story.model];
    return box('st-story', box('st-grow', el('strong', {}, story.angle || story.hook || source || 'Сценарій'), el('small', {}, facts.filter(Boolean).join(' · ')),
      ctx.data.usage && story.variant_id === ctx.data.story?.variant_id && usageLine(ctx.data.usage)), story.storyboard_hold && FW.pill(story.text?.approved ? 'Чекає кадрів' : 'Чернетка', 'blue'));
  };

  // A quiet line that arrives later: the closest used story, the facts behind the topic.
  const hint = (ctx, path, pick, draw) => {
    const { hints } = viewOf(ctx), host = box('st-hint'), fill = data => { if (data) host.replaceChildren(...draw(data).filter(Boolean)); };
    if (hints.has(path)) fill(hints.get(path));
    else FW.get(path).then(reply => { hints.set(path, pick(reply)); fill(hints.get(path)); }).catch(() => {});
    return host;
  };
  const nearest = (ctx, story) => (story.angle || story.hook) && hint(ctx, 'studio/script/nearest?' + new URLSearchParams({ brand: ctx.node.brand_id,
    variant: story.variant_id, title: story.angle || '', hook: story.hook || '' }), r => r?.nearest_topic?.similarity_pct > 0 && r.nearest_topic,
  t => [el('small', {}, 'Найближчий сюжет'), el('strong', { class: 'ellipsis', title: t.title }, t.title),
    el('small', { title: t.method === 'semantic' ? 'Порівняння за змістом' : 'Порівняння за словами' }, 'схожість ' + t.similarity_pct + '%')]);
  const factsOf = (ctx, story) => story.topic_id && hint(ctx, 'studio/script/facts?topic_id=' + encodeURIComponent(story.topic_id), r => r?.fact,
    f => [el('small', {}, 'Факти зі статті'), el('strong', { class: 'ellipsis' }, f.domain || 'Джерело'), el('small', {}, f.headline_only ? 'Лише заголовок' : 'Повний текст'),
      f.extracted_text && el('p', { class: 'st-clamp', title: f.extracted_text }, f.extracted_text)]);

  const nothing = ctx => {
    if (S.ownJob(ctx)) return [];
    const ready = (ctx.data.topics || []).length || (ctx.data.donors || []).some(d => d.free_clips > 0);
    const p = (ctx.data.presets || []).find(x => x.id === ctx.draft.target_duration_preset);
    return [ready ? K.empty('Ще немає сценарію', K.note('Натисніть «Згенерувати сценарій» ліворуч. План: хук, ' + (p ? span(p.scenes) + ' сцен' : 'сцени') + ', заклик'))
      : K.empty('Немає з чого писати сценарій', FW.btn('Додати тему', () => FW.topicForm(), 'bulb'))];
  };

  const drawStory = (ctx, force) => {
    const v = viewOf(ctx), story = S.current(ctx), sign = JSON.stringify([story, !story && Boolean(S.ownJob(ctx))]);
    if (!force && v.drawn === sign) return sync(ctx);
    const area = v.story.contains(document.activeElement) && document.activeElement.dataset.edit ? document.activeElement : null;
    const caret = area && [area.dataset.edit, area.selectionStart, area.selectionEnd];
    v.drawn = sign;
    v.rows.clear();
    S.state(ctx).shots = '';
    if (!story) {
      v.story.replaceChildren(...nothing(ctx));
      return sync(ctx);
    }
    const list = partsOf(story);
    for (const part of list) v.rows.set(part.key, el('li', { class: 'st-beat st-' + part.kind }));
    v.meters = box('st-meters sc-meters');
    v.story.replaceChildren(...[box('ns-group', heading(ctx, story), nearest(ctx, story), !story.text && factsOf(ctx, story)), story.text && FW.textSummary(story.text), v.meters, el('ol', { class: 'st-board' }, [...v.rows.values()])].filter(Boolean));
    for (const part of list) drawPart(ctx, story, part);
    sync(ctx);
    const field = caret && v.rows.get(caret[0])?.querySelector('textarea');
    if (field) {
      field.focus({ preventScroll: true });
      field.setSelectionRange(caret[1], caret[2]);
    }
  };

  // ---------- the approval ----------
  const approve = async (ctx, story) => {
    const st = S.state(ctx);
    Object.assign(st, { pick: story.variant_id, renderFailure: null });
    await FW.send('studio/script/approve', { variant_id: story.variant_id, revision: story.revision }, story.text?.text_only ? 'Шукаємо кадри для готового тексту' : 'Озвучку й монтаж запущено');
    await S.refresh(ctx);
  };
  const verdict = (ctx, story, v) => {
    const { renderFailure: failed } = S.state(ctx), run = FW.run;
    if (run?.running && run.kind === 'Кадрівка ' + story.variant_id) {
      v.stage = el('span', {}, montageStage());
      return [box('sc-line', el('i', { class: 'dot blue pulse' }), el('strong', {}, 'Схвалено, триває монтаж'), v.stage)];
    }
    const trouble = failed?.id === story.variant_id && K.note('Монтаж не завершено. ' + failed.text, 'bad');
    if (story.storyboard_hold && story.revision) {
      const why = S.dirty(ctx, story.variant_id).length ? 'Спершу збережіть або скасуйте правки' : run?.running ? 'Ферма зайнята: ' + FW.job(run) : story.text?.blocked ? 'Спершу виправте непідтверджене' : '';
      const back = story.text?.can_restore && FW.btn('Повернути попередню', async () => { await FW.textRestore(story.variant_id, story.revision); await S.refresh(ctx); }, 'refresh', 'ghost small', { why: FW.whyBusy() });
      return [trouble || why && K.note(why), back, FW.btn(story.text?.text_only ? 'Схвалити → Кадри' : 'Схвалити → в Озвучку', () => approve(ctx, story), null, 'tonal', { why })];
    }
    const video = ['RENDERED', 'REVIEW_BUFFER', 'READY'].includes(story.status);
    return [trouble, FW.pill(FW.label(story.status), FW.tone(story.status)), video && FW.btn('Відкрити відео', () => FW.studio(story.variant_id), 'play', 'small')];
  };

  // Counts, the approval and the save state in the header follow every change of a text.
  function sync(ctx) {
    const v = viewOf(ctx), story = S.current(ctx);
    v.stage = null;
    v.bar.hidden = !story;
    if (story) {
      const { words, sec } = sizeOf(ctx, story);
      v.meters?.replaceChildren(...meters(ctx, story));
      v.bar.replaceChildren(...[el('span', { class: 'sc-size' }, [(words > 0 || !isDonor(story)) && wordCount(words), sec > 0 && (isDonor(story) ? '' : '≈ ') + sec + ' с'].filter(Boolean).join(' · ')), ...verdict(ctx, story, v)].filter(Boolean));
    }
    const dirty = S.dirty(ctx).length > 0;
    if (ctx.dirtyExtra !== dirty && !ctx.saving) ctx.markExtraDirty(dirty);
  }

  // «Зберегти» of the window and Ctrl+S save the open texts together with the settings.
  const handlers = new WeakMap(); // ctx -> [save, reset]
  const output = ctx => {
    const v = viewOf(ctx), st = S.state(ctx);
    if (!handlers.has(ctx)) {
      handlers.set(ctx, [async () => { for (const edit of S.dirty(ctx)) await save(ctx, edit); }, () => S.state(ctx).edits.clear()]);
    }
    ctx.onExtraSave(handlers.get(ctx)[0]);
    ctx.onExtraReset(handlers.get(ctx)[1]);
    if (st.pick && !S.current(ctx) && st.asked !== st.pick) S.select(ctx, st.asked = st.pick).catch(() => {});
    drawJob(ctx);
    drawStory(ctx, true);
    ctx.panel.body.querySelector('[data-column="output"] .ns-col-body')?.after(v.bar);
    S.restoreScroll(ctx);
    return [v.job, v.story];
  };
  const repaint = ctx => { drawJob(ctx); drawStory(ctx); };

  FW.scriptEditor = { storyPath, output, repaint, sync };
})();
