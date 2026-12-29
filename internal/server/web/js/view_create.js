'use strict';
// «Зробити відео» step by step: read the script, choose the voice, watch the result.
// The address is #videos/<topic> while the script is being written and #videos/<video> afterwards.
(() => {
  const { el, box, btn, primary, icon, data: D } = FW;
  const STEPS = ['Тема', 'Текст', 'Голос', 'Відео'];
  const enc = encodeURIComponent;
  const drafts = new Map(); // video id -> the edit on screen, kept while other pages are open
  let work = null, held = null;

  const queryOf = run => /«(.+)»/.exec(run?.kind || '')?.[1] || '';

  // The last order of every topic: «Спробувати ще раз» repeats it as it was, even after a reload of the page.
  const ORDERS = 'fastcore.orders';
  const orders = () => FW.store.read(ORDERS, {});
  const textsOf = topic => D.topics?.drafts?.[topic] || [];
  FW.orderVideo = async (order, known) => {
    const many = order.count > 1;
    const reply = await FW.send('videos/start', order, order.mode === 'auto' ? many ? 'Відео вже робляться: ' + order.count : 'Відео вже робиться' : many ? 'Пишемо тексти: ' + order.count : 'Пишемо текст');
    const id = reply.topic.id, { topic_query, ...kept } = order;
    // The texts that waited before the start are not a part of this order.
    if (order.mode === 'steps') FW.store.write(ORDERS, Object.fromEntries([...Object.entries(orders()).filter(([key]) => key !== id), [id, { order: { ...kept, topic_id: id }, known: known || textsOf(id) }]].slice(-20)));
    return reply;
  };
  const freshOf = topic => textsOf(topic.id).filter(id => !orders()[topic.id]?.known.includes(id));
  async function orderAgain(topic) {
    const last = orders()[topic.id];
    // Texts that are already written stay: only the missing ones are ordered again.
    await FW.orderVideo(last ? { ...last.order, count: Math.max(1, last.order.count - freshOf(topic).length) } : { brand_id: topic.brand_id, topic_id: topic.id, story_angle: '', mode: 'steps', count: 1, duration_preset: '', genre: topic.genre || 'auto' }, last?.known);
    await FW.refresh();
  }

  // ---------- frame ----------
  function frame(at, title, ...body) {
    return { body: box('create', el('header', { class: 'cr-head' },
      el('a', { class: 'text-link', href: '#videos' }, icon('left', 16), 'Усі відео'),
      el('h2', {}, title),
      el('ol', { class: 'cr-steps' }, STEPS.map((name, i) => el('li', { 'data-state': i < at ? 'done' : i === at ? 'now' : 'next', 'aria-current': i === at ? 'step' : null },
        el('span', {}, i < at ? icon('check', 14) : i + 1), name)))), body) };
  }
  const message = (glyph, title, text, ...actions) => box('cr-card cr-message', icon(glyph, 28), el('h3', {}, title), text && el('p', {}, text), box('row', actions.filter(Boolean)));
  const foot = (note, ...actions) => el('footer', { class: 'cr-foot' }, el('span', { role: 'status' }, note), actions);

  // ---------- the program is busy ----------
  function working(title, stages, note = 'Можна відкрити іншу сторінку: робота не зупиниться.', ...actions) {
    const list = el('ol', { class: 'cr-work' }, stages.map(([, name]) => el('li', {}, el('span', {}), el('strong', {}, name), el('small', {}))));
    work = () => {
      // The editor reads the text inside the job of the script.
      const seen = FW.activity(), reading = FW.scriptState('').job?.stage === 'review', at = stages.findIndex(([key]) => reading ? key === 'review' : seen.some(a => a.key === key));
      const now = at < 0 ? 0 : at, live = seen.find(a => a.key === stages[now][0]);
      [...list.children].forEach((row, i) => {
        const state = i < now ? 'done' : i === now ? 'now' : 'next';
        if (row.dataset.state !== state) {
          row.dataset.state = state;
          row.firstElementChild.replaceChildren(state === 'done' ? icon('check', 16) : '');
        }
        row.lastElementChild.textContent = i < now ? 'Готово' : i > now ? '' : live?.pct != null ? Math.round(live.pct) + '%' : 'Триває';
      });
    };
    work();
    return box('cr-card', el('h3', {}, title), list, el('p', {}, note), actions.length > 0 && box('row', actions));
  }

  // ---------- step 1: the script is being written ----------
  // Several texts of one order: each of them is read and voiced on its own.
  const textList = ids => box('cr-card', el('h3', {}, 'Готові тексти: ' + ids.length), el('p', {}, 'Перевірте кожен текст і виберіть для нього голос.'),
    FW.lines(...ids.map(id => FW.line('script', FW.videoName((D.variants || []).find(v => v.id === id)), null, btn('Перевірити', () => FW.go('videos/' + id))))));
  function topicPage(topic) {
    const run = FW.run, mine = /^Draft /.test(run?.kind || '') && queryOf(run) === topic.query;
    const again = () => orderAgain(topic), last = orders()[topic.id], ready = textsOf(topic.id), fresh = last ? freshOf(topic) : [];
    const many = last?.order.count > 1;
    if (mine && run.running) return frame(1, topic.query, working(many ? 'Готуємо тексти: ' + last.order.count : 'Готуємо текст', [['script', many ? 'Пишемо тексти' : 'Пишемо текст'], ['review', 'Редактор перечитує']]));
    if (mine && run.error) {
      return frame(1, topic.query, message('alert', fresh.length ? 'Вийшли не всі тексти' : 'Текст не вийшов', FW.connections.reason(run.error), primary('Спробувати ще раз', again, 'refresh'), FW.connections.fixButton(run.error, '')),
        fresh.length > 0 && textList(fresh));
    }
    if (fresh.length > 1) return frame(1, topic.query, textList(fresh));
    if (ready.length) {
      location.replace('#videos/' + (fresh[0] || ready[0]));
      return frame(1, topic.query, FW.skeleton(2));
    }
    return frame(1, topic.query, run?.running ? message('info', 'Програма зараз зайнята', 'Почніть, щойно вона закінчить: ' + FW.job(run) + '.')
      : message('script', 'Тексту ще немає', 'Програма напише текст і покаже його вам. Кадри вона шукатиме після схвалення.', primary('Написати текст', again)));
  }

  // ---------- step 2: the script ----------
  async function load(v) {
    const kept = drafts.get(v.id);
    if (kept?.stamp === v.updated_at) return kept;
    const res = await FW.get('variants/' + enc(v.id) + '/storyboard');
    const st = { ...kept, stamp: v.updated_at, step: kept?.step || 1, scene: 0, words: res.words || [1, 9999], text: res.text || null,
      edit: { ...res.edit, scenes: res.edit.scenes.map(s => ({ ...s })) }, choices: (res.choices || []).map(c => ({ ...c, ...res.media?.[c.id] })) };
    drafts.set(v.id, st);
    return st;
  }
  const count = st => st.edit.scenes.reduce((n, s) => n + s.narration.trim().split(/\s+/).filter(Boolean).length, 0);
  const save = (v, st, draft) => FW.send('variants/' + enc(v.id) + '/storyboard', { ...st.edit, ...(draft && { draft }) }, draft ? null : 'Монтаж запущено', 'PUT');

  function phone(st) {
    const still = box('cr-still'), text = el('p', {});
    const show = (i = st.scene) => {
      st.scene = Math.min(i, st.edit.scenes.length - 1);
      const scene = st.edit.scenes[st.scene], shot = st.choices.find(c => c.id === scene.shot_id);
      still.replaceChildren(shot ? FW.preview(shot, '', 'shot') : icon('image', 24));
      text.textContent = st.scene ? scene.narration.split(/\s+/).slice(0, 5).join(' ') : st.edit.hook_text;
    };
    show();
    return { show, node: el('aside', { class: 'cr-phone cr-sample' }, box('cr-screen', still, text), el('small', {}, 'Приблизний вигляд')) };
  }

  function textStep(v, st) {
    const view = phone(st), note = foot('');
    const next = primary('Далі: голос', async () => {
      // A finished video stays as it is until the new one is ordered.
      if (!v.has_video) {
        await save(v, st, true);
        await FW.load('variants');
        const { edit, text = null } = await FW.get('variants/' + enc(v.id) + '/storyboard');
        Object.assign(st, { stamp: D.variants.find(x => x.id === v.id)?.updated_at, edit, text });
      }
      st.step = 2;
      await FW.refresh();
      FW.by('main').scrollTop = 0;
    });
    const measure = () => {
      const n = count(st), [low, high] = st.words;
      const bad = n < low ? 'Закороткий текст: додайте ще ' + FW.count(low - n, 'слово', 'слова', 'слів') : n > high ? 'Задовгий текст: приберіть ' + FW.count(n - high, 'слово', 'слова', 'слів') : '';
      const empty = !st.edit.hook_text.trim() || !st.edit.caption_text.trim() || st.edit.scenes.some(s => !s.narration.trim());
      note.firstElementChild.textContent = bad || (empty ? 'Заповніть усі поля' : FW.count(n, 'слово', 'слова', 'слів') + ', довжина підходить');
      note.dataset.tone = bad || empty ? 'warn' : 'ok';
      FW.off(next, bad || empty && 'Заповніть усі поля');
    };
    const bind = (field, set) => {
      field.addEventListener('input', () => { set(field.value); measure(); view.show(); });
      return field;
    };
    const scenes = st.edit.scenes.map((scene, i) => {
      const thumb = box('cr-thumb'), shot = () => st.choices.find(c => c.id === scene.shot_id);
      const paint = () => thumb.replaceChildren(shot() ? FW.preview(shot(), 'Кадр ' + (i + 1), 'shot') : icon('image', 20));
      paint();
      const area = bind(FW.area(null, scene.narration, 2, { maxlength: 600, 'aria-label': 'Текст сцени ' + (i + 1) }), value => { scene.narration = value; });
      area.addEventListener('focus', () => view.show(i));
      const swap = el('button', { type: 'button', class: 'cr-swap', onclick: () => FW.pickShot(i, st.edit.scenes, st.choices, chosen => { scene.shot_id = chosen.id; paint(); view.show(i); }) },
        thumb, el('span', {}, 'Замінити'));
      swap.setAttribute('aria-label', 'Замінити кадр сцени ' + (i + 1));
      const role = st.text?.scenes?.[i]?.role, notes = FW.textRemarks(st.text, 's' + (i + 1));
      if (st.text?.text_only) return el('li', { class: 'cr-scene cr-bare' }, el('strong', {}, (i + 1) + '. ' + (role || 'Сцена')), area, notes);
      return el('li', { class: 'cr-scene' }, swap, notes ? box('stack', area, notes) : area);
    });
    const hook = bind(FW.input(null, st.edit.hook_text, { maxlength: 300 }), value => { st.edit.hook_text = value; });
    hook.addEventListener('focus', () => view.show(0));
    const caption = bind(FW.area(null, st.edit.caption_text, 2, { maxlength: 2200 }), value => { st.edit.caption_text = value; });
    note.append(FW.btn('Видалити', () => remove(v), 'trash', 'ghost'), next);
    measure();
    const form = box('cr-card cr-form',
      box('cr-intro', el('h3', {}, 'Прочитайте текст'), el('p', {}, st.text?.text_only ? 'Його скаже голос. Виправте, що не подобається. Кадри програма добере до готового тексту.' : 'Його скаже голос. Виправте, що не подобається, або залиште як є.')),
      st.text && FW.textSummary(st.text),
      v.error_reason && FW.callout(FW.errorText(v.error_reason), 'bad'),
      FW.field('Напис на початку відео', hook), FW.textRemarks(st.text, 'hook'), el('ol', { class: 'cr-scenes' }, scenes), FW.field('Підпис до публікації', caption), FW.textRemarks(st.text, 'caption'), note);
    return box('cr-split', form, view.node);
  }

  // ---------- step 3: the voice; the host is chosen in the studio «Монтаж» ----------
  async function loadLook(v, st) {
    if (st.look) return st.look;
    const voice = await FW.get('studio/node?' + new URLSearchParams({ type: 'voice', brand: v.brand_id }));
    const pick = ({ tts_engine = '', voice_id = '', voice_rate_pct = 0 }) => ({ tts_engine, voice_id, voice_rate_pct });
    st.look = { all: voice.settings, voice: pick(voice.settings), was: pick(voice.settings), voices: voice.capabilities?.voices || [] };
    return st.look;
  }
  const plainVoice = name => name.replace(/Neural$/, '').replace(/Multilingual$/, '');

  async function voiceStep(v, st) {
    const look = await loadLook(v, st);
    const audio = el('audio', {});
    const say = async choice => {
      const s = look.all, line = st.edit.scenes[0].narration.slice(0, 280);
      const r = await FW.send('studio/tts-preview', { brand_id: v.brand_id, ...look.voice, ...choice, vad_pause_ms: s.vad_pause_ms,
        vad_keep_pause_ms: s.vad_keep_pause_ms || 120, voice_lufs: s.voice_lufs || -14, vad_trim: s.vad_trim, sample_text: line });
      if (!list.isConnected) return;
      audio.src = r.audio;
      await audio.play();
    };
    const voices = [{ id: '', engine: '', name: 'Звичайний голос', timbre: 'Обирає програма' }, ...look.voices];
    const rows = voices.map(x => {
      const input = el('input', { type: 'radio', name: 'voice', value: x.id, checked: x.id === look.voice.voice_id });
      input.addEventListener('change', () => Object.assign(look.voice, { voice_id: x.id, tts_engine: x.engine }));
      return el('div', { class: 'cr-voice' }, el('label', {}, input, box('grow', el('strong', {}, plainVoice(x.name)), el('small', {}, x.timbre))),
        FW.btn('Послухати', () => say({ voice_id: x.id, tts_engine: x.engine }), 'play', 'small ghost', { 'aria-label': 'Послухати: ' + plainVoice(x.name) }));
    });
    const list = box('cr-voices', rows);
    const pace = FW.studioKit.segmented('Швидкість мовлення', [['-10', 'Повільно'], ['0', 'Звичайно'], ['10', 'Швидко']], String(look.voice.voice_rate_pct),
      value => { look.voice.voice_rate_pct = Number(value); });

    const go = primary('Зробити відео', () => make(v, st));
    FW.off(go, FW.whyBusy());
    return box('cr-split', box('cr-card cr-form',
      box('cr-intro', el('h3', {}, 'Хто розповідатиме?'), el('p', {}, 'Послухайте й виберіть голос. Вибір збережеться для бренду ' + FW.brandName(v.brand_id) + '.')),
      list, FW.field('Швидкість', pace),
      foot(go.disabled ? 'Програма зараз зайнята' : '', btn('Назад до тексту', () => { st.step = 1; return FW.refresh(); }), go)), phone(st).node, audio);
  }

  async function make(v, st) {
    const { voice, was } = st.look;
    const changed = Object.fromEntries(Object.entries(voice).filter(([k, value]) => value !== was[k]));
    if (Object.keys(changed).length) {
      await FW.send('studio/node/settings', { type: 'voice', id: '', brand_id: v.brand_id, settings: changed, topic: '', variant: '' }, null, 'PUT');
      st.look.was = { ...voice };
    }
    await save(v, st, false);
    drafts.delete(v.id);
    await FW.refresh();
  }
  async function remove(v) {
    if (!await FW.deleteVideo(v)) return;
    drafts.delete(v.id);
    FW.go('videos');
  }

  // ---------- step 4: the video ----------
  function player(v) {
    const host = box('cr-screen');
    const start = async (at = 0) => {
      const res = await fetch('/media/variant/' + enc(v.id) + '/video');
      if (!res.ok) throw Error('Не вдалося завантажити відео');
      const url = URL.createObjectURL(await res.blob());
      const video = el('video', { controls: true, playsinline: true, src: url });
      held = { video, url };
      host.replaceChildren(video);
      video.currentTime = at / 1000;
      await video.play().catch(() => {});
    };
    host.append(box('cr-still', FW.preview(v, FW.videoName(v))), el('button', { type: 'button', class: 'play-mark', 'aria-label': 'Дивитися відео', onclick: e => FW.busy(e.currentTarget, () => start()) }, icon('play', 44)));
    const node = el('aside', { class: 'cr-phone' }, host);
    node.showAt = at => { // a reason of the check opens its moment
      const video = host.querySelector('video');
      if (!video) return start(at).catch(error => FW.toast(FW.errorText(error), 'bad'));
      video.currentTime = at / 1000;
      return video.play().catch(() => {});
    };
    return node;
  }
  function result(v) {
    const bad = v.qc_status === 'FAILED', wait = v.status === 'REVIEW_BUFFER', ready = v.status === 'READY' && !v.post_held;
    const live = FW.videoGroup(v, FW.deliveries(D.publications).get(v.id)) === 'live';
    const channel = (D.accounts || []).some(a => a.brand_id === v.brand_id);
    const title = bad ? 'Є зауваження до відео' : wait ? 'Відео готове' : ready ? 'Відео схвалено' : live ? 'Відео опубліковано' : 'Відео вже в розкладі';
    const text = bad ? FW.qcReasons(v).join(' · ') : wait ? 'Подивіться його. Якщо все добре, схваліть.' : !ready ? '' : channel ? 'Залишилося поставити його в розклад.' : 'Підключіть канал, щоб його опублікувати.';
    const again = () => { drafts.set(v.id, { reopen: true, step: 1 }); return FW.refresh(); };
    const shown = player(v), brief = FW.verdictBrief(v, at => shown.showAt(at));
    return box('cr-split', box('cr-card cr-form', box('cr-intro', el('h3', {}, title), text && el('p', {}, text)), brief,
      box('cr-actions', wait ? primary('Схвалити', async () => FW.approve(v, null, await brief.ready), 'check') : ready && (channel ? primary('Поставити в розклад', () => FW.planVideos([v.id]), 'calendar') : FW.placeButton('channel')),
        (wait || ready) && btn('Змінити текст або голос', again, 'edit'), (wait || ready) && btn('Видалити', () => remove(v), 'trash', 'ghost'),
        !wait && !ready && btn('Усі відео', () => FW.go('videos')))), shown);
  }

  async function videoPage(v) {
    const title = FW.videoName(v), run = FW.run;
    if (run?.running && run.kind === 'Кадрівка ' + v.id) return frame(3, title, working('Робимо відео', [...(FW.json(v.script_json).genre && !FW.json(v.script_json).shot_ids ? [['scout', 'Шукаємо кадри']] : []), ['voice', 'Озвучуємо текст'], ['render', 'Монтуємо відео'], ['qc', 'Перевіряємо якість']]));
    if (v.has_video && !drafts.get(v.id)?.reopen) return frame(v.status === 'REVIEW_BUFFER' ? 3 : 4, title, result(v));
    if (v.post_held || !['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status)) {
      return frame(3, title, message('alert', 'Відео не вийшло', v.error_reason ? FW.errorText(v.error_reason) : FW.label(v.status), FW.retryButton('variant', v), btn('Видалити', () => remove(v), 'trash')));
    }
    let st;
    try { st = await load(v); } catch (error) {
      // What was written is still in the video itself. It can be taken away before the draft is deleted.
      const s = FW.json(v.script_json), words = [s.hook_text, ...(s.scenes || []).map(x => x.narration)].filter(Boolean).join('\n\n');
      return frame(1, title, box('stack', message('alert', 'Текст не відкрився', FW.errorText(error), btn('Спробувати ще раз', () => FW.refresh(), 'refresh', 'tonal'),
        words && btn('Скопіювати текст', () => FW.copy(words), 'copy'), btn('Видалити чернетку', () => remove(v), 'trash', 'ghost')),
      words && FW.detail('Збережений текст', el('p', { class: 'cr-kept' }, words))));
    }
    return frame(st.step, title, st.step === 1 ? textStep(v, st) : await voiceStep(v, st));
  }

  FW.maker = { working, message, foot, player };

  FW.createPage = async id => {
    work = null;
    if (held) FW.releaseVideo(held.video, held.url);
    held = null;
    if (id === 'start') return FW.firstRunPage();
    await FW.load('topics variants brands accounts publications');
    const topic = (D.topics?.topics || []).find(t => t.id === id);
    if (topic) return topicPage(topic);
    const v = (D.variants || []).find(x => x.id === id);
    return v ? videoPage(v) : frame(0, 'Відео не знайдено', message('info', 'Його вже видалено', '', btn('Усі відео', () => FW.go('videos'))));
  };
  const here = FW.makerOpen = () => FW.mode === 'videos' && Boolean(FW.sub) && FW.sub !== 'calendar';
  FW.on('event', () => { if (here()) work?.(); });
  FW.on('run', run => { if (here() && run.running) FW.backgroundRefresh(); });
})();
