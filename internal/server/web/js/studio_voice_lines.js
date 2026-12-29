'use strict';
// Lines of the narration in the voice studio: how every scene is said, what a change records again, and the
// recording from the last video beside a new one. The plan is asked from the server and records nothing.
(() => {
  const { el, box } = FW;
  const K = FW.studioKit;
  const ROLES = FW.BEAT_NAMES = { hook: 'Гачок', context: 'Контекст', proof: 'Доказ', explain: 'Пояснення', turn: 'Поворот', climax: 'Кульмінація',
    answer: 'Відповідь', ending: 'Фінал', dialogue: 'Діалог' };
  const variantOf = ctx => ctx.data.script?.variant_id || ctx.data.last?.variant_id || '';

  // A video from a donor keeps the voice of its author: there are no lines to say again and nothing to ask.
  const spoken = ctx => ctx.data.script ? !ctx.data.script.author_voice
    : (FW.data.variants || []).find(v => v.id === variantOf(ctx))?.recipe_id !== 'long_talking_basic';

  // The plan for the settings on the screen. An answer to older settings is dropped.
  function ask(ctx, state, key, settings) {
    state.key = key;
    state.busy = true;
    clearTimeout(state.timer);
    state.timer = setTimeout(async () => {
      try {
        const data = await FW.send('studio/voice/plan', { variant_id: variantOf(ctx), settings });
        if (state.key === key) Object.assign(state, { data, error: '' });
      } catch (error) {
        if (state.key === key) state.error = FW.errorText(error);
      }
      if (state.key !== key || ctx.voicePlan !== state || !ctx.panel.dialog.open) return;
      state.busy = false;
      if (state.host?.isConnected) paint(ctx, state);
    }, state.data ? 350 : 0);
  }

  FW.voiceLines = ctx => {
    if (!variantOf(ctx)) return null;
    if (!spoken(ctx)) return K.note('В останньому відео звучить голос автора, тому реплік для озвучки немає. Налаштування діятимуть для відео за темою.');
    if (ctx.voicePlan?.node !== ctx.node) ctx.voicePlan = { node: ctx.node };
    const state = ctx.voicePlan, settings = ctx.changes();
    const key = JSON.stringify(settings);
    state.host = box('vl-host');
    if (state.key !== key) ask(ctx, state, key, settings);
    paint(ctx, state);
    return state.host;
  };

  // Every setting changes the plan. The player and the rest of the column stay.
  FW.voiceLines.refresh = ctx => {
    const state = ctx.voicePlan, settings = ctx.changes(), key = JSON.stringify(settings);
    if (!state?.host?.isConnected || state.key === key) return;
    ask(ctx, state, key, settings);
    paint(ctx, state);
  };

  function paint(ctx, state) {
    const { data, error } = state;
    state.host.classList.toggle('vl-busy', Boolean(state.busy && data));
    if (error) return state.host.replaceChildren(K.note(error, 'warn'));
    if (!data) return state.host.replaceChildren(K.note('Рахую репліки…'));
    const talks = data.lines.some(l => l.who === 'b');
    state.host.replaceChildren(K.group('Репліки · ' + data.lines.length, cost(ctx, data), ...found(data),
      box('sm-scenes', data.lines.map((l, i) => line(ctx, data, l, i, talks)))));
  }

  // What saving the settings and mounting again would record. Subtitles and the quality check always follow the voice.
  function cost(ctx, data) {
    const all = data.lines.length;
    const text = !data.fresh ? 'Озвучка готова: заново нічого не озвучується'
      : data.mode === 'whole' ? 'Один запис: зміна озвучить усі сцени заново'
        : data.fresh === all ? 'Озвучаться всі репліки' : 'Озвучаться заново ' + data.fresh + ' з ' + all + ' реплік';
    const again = data.revision && FW.btn('Змонтувати знову', async () => {
      if (!await FW.confirm('Змонтувати відео знову?', text + '. Титри, монтаж і перевірка якості почнуться спочатку.', 'Змонтувати')) return;
      if (ctx.dirty) {
        await ctx.save();
        if (ctx.dirty) return;
      }
      // Saving may not touch the video, so its revision is still the one on the screen.
      await K.remount(ctx, data.variant_id, data.revision);
    }, 'refresh', 'small');
    return box('vl-cost', el('span', { class: 'dot ' + (data.fresh ? 'warn' : 'ok'), 'aria-hidden': 'true' }), el('span', { class: 'st-grow' }, text), again);
  }

  const doubt = d => d.kind === 'number' ? 'число' : d.kind === 'name' ? 'назва' : 'слово';
  function found(data) {
    const out = [data.gap && K.note(data.gap, 'bad'), ...data.problems.map(p => K.note(p, 'warn'))];
    const c = data.control;
    if (c) {
      out.push(K.note('Розпізнано ' + c.matched + ' з ' + c.words + ' слів', c.doubts?.length ? 'warn' : 'ok'),
        ...(c.doubts || []).slice(0, 6).map(d => K.note(K.time(d.at_ms) + ' · ' + doubt(d) + ' «' + d.want + '»' + (d.heard ? ', почуто «' + d.heard + '»' : ' не почуто'), 'warn')));
    } else if (data.control_skipped) out.push(K.note(data.control_skipped, 'warn'));
    return out.filter(Boolean);
  }

  function line(ctx, data, l, i, talks) {
    const slot = box('st-beat-slot');
    const timed = l.end_ms > l.start_ms;
    const name = ['Сцена ' + l.scene, talks && (l.who === 'b' ? 'Гість' : 'Ведучий')].filter(Boolean).join(' · ');
    const meta = [timed && K.time(l.start_ms) + '–' + K.time(l.end_ms), 'темп ' + K.pct(l.rate_pct), l.pause_ms > 0 && 'пауза ' + l.pause_ms + ' мс'].filter(Boolean).join(' · ');
    const last = ctx.data.last;
    const old = timed && last?.audio && last.variant_id === data.variant_id && FW.btn('Було', e => piece(ctx, last.audio, l, e), 'play', 'small ghost',
      { title: 'Ця репліка з останнього відео' });
    const fresh = FW.btn(old ? 'Стало' : 'Прослухати', () => FW.voiceListen(ctx, ctx.draft.tts_engine, ctx.draft.voice_id, l.text, i,
      { guest: l.who === 'b', rate_pct: data.mode === 'whole' ? 0 : l.role_pct }), 'play', 'small ghost', { title: 'Озвучити репліку з параметрами на екрані' });
    const edit = () => FW.voiceEditLine(ctx, l, slot);
    return box('sm-scene-card' + (ctx.preview && ctx.smScene === i ? ' active' : ''),
      box('st-beat-head', el('strong', {}, name), l.role && el('small', { class: 'muted' }, ROLES[l.role] || ''),
        el('small', { class: 'vl-state' + (l.kept ? '' : ' fresh') }, l.kept ? 'Без змін' : 'Озвучиться')),
      el('p', { class: 'st-beat-text' }, l.text),
      l.said.length > 0 && box('sd-tags vl-said', l.said.slice(0, 8).map(t => el('span', { class: 'sd-tag', title: 'На екрані «' + t.screen + '», диктор каже «' + t.say + '»' },
        t.screen + ' → ' + t.say))),
      el('small', { class: 'muted vl-meta' }, meta),
      box('u2-beat-actions', old, fresh, FW.btn('Текст', edit, 'edit', 'small ghost')), slot);
  }

  // Plays one line of the finished narration and stops at its end.
  async function piece(ctx, url, l) {
    ctx.vlAudio?.pause();
    const audio = ctx.vlAudio = K.audio(ctx, url);
    audio.addEventListener('timeupdate', () => { if (audio.currentTime * 1000 >= l.end_ms) audio.pause(); });
    audio.preload = 'auto';
    await new Promise((resolve, reject) => {
      audio.addEventListener('loadedmetadata', resolve, { once: true });
      audio.addEventListener('error', () => reject(Error('Озвучку не завантажено')), { once: true });
      audio.load();
    });
    audio.currentTime = l.start_ms / 1000;
    if (ctx.vlAudio === audio) await audio.play();
  }

  // The text of one scene, saved the same way as in the script studio. The revision guards a stale page.
  FW.voiceEditLine = async (ctx, l, slot) => {
    if (slot.firstChild) return slot.replaceChildren();
    const variant = ctx.voicePlan.data.variant_id, idx = l.scene - 1;
    const { edit } = await FW.get(FW.scriptEditor.storyPath(variant));
    const scene = edit?.scenes?.[idx];
    if (!scene) throw Error('Текст уже змінено. Відкрийте вікно ще раз');
    const before = (scene.narration || '').trim();
    const area = el('textarea', { class: 'u2-note-input', maxlength: 600, 'aria-label': 'Текст сцени ' + l.scene });
    area.value = before;
    const save = FW.btn('Зберегти текст', async () => {
      const narration = area.value.trim();
      if (!narration || narration === before) return slot.replaceChildren();
      await FW.send('studio/script/scene', { variant_id: variant, revision: edit.revision, scene_idx: idx, narration, shot_id: '' },
        'Текст сцени збережено', 'PUT');
      const keep = ctx.changes();
      await ctx.reload();
      for (const [key, value] of Object.entries(keep)) ctx.set(key, value);
      if (Object.keys(keep).length) ctx.redraw('settings');
    }, 'check', 'small');
    slot.replaceChildren(box('u2-inline-edit', area, box('u2-actions', save, FW.btn('Скасувати', () => slot.replaceChildren(), null, 'small ghost'))));
    area.focus();
  };
})();
