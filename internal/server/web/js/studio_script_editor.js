'use strict';
// Topics & drafts queue, storyboard cards and inline editors for Node Studio «Сценарій».
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;
  const runListeners = new WeakMap();

  const storyPath = id => 'variants/' + encodeURIComponent(id) + '/storyboard';
  const fetchEdit = async story => {
    const current = await FW.get(storyPath(story.variant_id));
    if (current.edit?.revision !== story.revision) throw new Error('Сценарій змінився. Оновіть студію');
    return current;
  };

  function ensureRunListener(ctx) {
    if (runListeners.get(ctx)) return;
    const unsub = FW.on('run', run => {
      if (!run.running && /Generate|Кадрівка/i.test(run.kind || '') && ctx.panel.dialog.open) {
        ctx._pickedStory = null;
        ctx._selectedStoryId = '';
        FW.load('topics variants').catch(() => {}).finally(() => {
          if (ctx.panel.dialog.open) ctx.reload();
        });
      }
    });
    ctx.cleanup(unsub);
    runListeners.set(ctx, true);
  }

  async function selectDraft(ctx, v) {
    ctx._selectedStoryId = v.id;
    ctx.redraw('input');
    const raw = FW.json(v.script_json, {}) || {};
    const scenes = (raw.scenes || []).map((sc, i) => ({
      text: sc.narration || '',
      mood: sc.mood || '',
      words: String(sc.narration || '').trim().split(/\s+/).filter(Boolean).length,
      shot_id: (raw.shot_ids || [])[i] || '',
      thumb: ''
    }));
    const story = {
      variant_id: v.id,
      status: v.status,
      storyboard_hold: Boolean(v.storyboard_hold),
      angle: raw.angle_title || '',
      hook: raw.hook_text || '',
      caption: raw.caption_text || '',
      scenes,
      words: scenes.reduce((sum, s) => sum + s.words, 0),
      model: raw.script_model || '',
      preset: v.duration_preset || '',
      cta_applied: Boolean(v.cta_applied),
      offer_url: v.resolved_offer_url || '',
      revision: ''
    };
    ctx._pickedStory = story;
    ctx.redraw('output');
    if (v.recipe_id === 'topic_autopilot' && !v.publication_id && ['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status)) {
      try {
        const res = await FW.get(storyPath(v.id));
        if (!ctx.panel.dialog.open || ctx._selectedStoryId !== v.id) return;
        story.revision = res.edit?.revision || '';
        const media = res.media || {};
        story.scenes.forEach((sc, i) => {
          const sid = res.edit?.scenes?.[i]?.shot_id || sc.shot_id;
          sc.shot_id = sid;
          if (sid && media[sid]?.has_thumb) sc.thumb = '/media/shot/' + encodeURIComponent(sid) + '/thumb';
        });
        ctx.redraw('output');
      } catch { /* read-only preview remains visible */ }
    }
  }

  function inputQueue(ctx) {
    ensureRunListener(ctx);
    if ((!D.topics || !D.variants) && !ctx._loadingScriptRefs) {
      ctx._loadingScriptRefs = true;
      FW.load('topics variants').then(() => {
        ctx._loadingScriptRefs = false;
        if (ctx.panel.dialog.open) ctx.redraw('input');
      }).catch(() => { ctx._loadingScriptRefs = false; });
    }
    const brandId = ctx.node.brand_id;
    if (ctx._scriptBrand !== brandId) {
      ctx._scriptBrand = brandId;
      ctx._pickedStory = null;
      ctx._selectedStoryId = '';
      ctx._scriptTopicId = '';
    }
    const topics = (D.topics?.topics || []).filter(t => t.brand_id === brandId)
      .sort((a, b) => (b.shots_clean || 0) - (a.shots_clean || 0));
    if (!topics.some(t => t.id === ctx._scriptTopicId)) ctx._scriptTopicId = topics[0]?.id || '';
    const activeTopic = topics.find(t => t.id === ctx._scriptTopicId) || null;

    const topicRows = topics.length
      ? box('st-topics', topics.map(t => el('button', {
        type: 'button', class: 'st-topic',
        'aria-pressed': String(t.id === activeTopic?.id),
        onclick: () => { ctx._scriptTopicId = t.id; ctx.redraw('input'); }
      }, box('st-row', el('span', { class: 'st-grow ellipsis', title: t.query }, t.query),
        el('small', { title: 'Чисті кадри' }, String(t.shots_clean ?? 0) + ' чист.')))))
      : K.note('Немає тем для бренду');

    const genBtn = FW.btn('Згенерувати сценарій', () => activeTopic && FW.generate(activeTopic, 1, true), 'bolt', 'tonal', {
      disabled: !activeTopic || Boolean(FW.run?.running),
      title: activeTopic ? 'Згенерувати чернетку сценарію' : 'Спочатку створіть тему'
    });

    const draftSet = new Set(Object.values(D.topics?.drafts || {}).flat());
    const scripts = (D.variants || [])
      .filter(v => v.brand_id === brandId && typeof v.script_json === 'string' && v.script_json.includes('"hook_text"'))
      .sort((a, b) => {
        const aHold = (a.storyboard_hold || draftSet.has(a.id)) ? 1 : 0;
        const bHold = (b.storyboard_hold || draftSet.has(b.id)) ? 1 : 0;
        if (aHold !== bHold) return bHold - aHold;
        return String(b.created_at || '').localeCompare(String(a.created_at || ''));
      })
      .slice(0, 6);

    const activeStoryId = ctx._selectedStoryId || ctx.data.story?.variant_id || '';
    const draftRows = scripts.length
      ? box('st-topics', scripts.map(v => {
        const raw = FW.json(v.script_json, {}) || {};
        const title = raw.angle_title || raw.hook_text || 'Сценарій';
        const isHold = Boolean(v.storyboard_hold || draftSet.has(v.id));
        return el('button', {
          type: 'button', class: 'st-topic u2-draft-row',
          'aria-pressed': String(v.id === activeStoryId),
          title,
          onclick: () => selectDraft(ctx, v)
        }, box('st-row',
          el('span', { class: 'st-grow ellipsis' }, title),
          isHold ? FW.pill('Чернетка', 'blue') : el('small', {}, FW.when(v.created_at))));
      }))
      : K.note('Ще немає чернеток сценаріїв');

    return [
      K.group('Теми · ' + topics.length, topicRows, box('u2-actions', genBtn)),
      K.group('Чернетки сценаріїв', draftRows)
    ];
  }

  function makeEditor(ctx, story) {
    const host = box('st-grow');
    let activeKey = '';
    const close = () => { activeKey = ''; host.replaceChildren(); };

    const reloadAfterSave = async () => {
      activeKey = '';
      ctx._pickedStory = null;
      await FW.load('topics variants').catch(() => {});
      await ctx.reload();
      if (ctx._selectedStoryId && ctx._selectedStoryId !== ctx.data.story?.variant_id) {
        const v = (D.variants || []).find(item => item.id === ctx._selectedStoryId);
        if (v) await selectDraft(ctx, v);
      }
    };

    const openHook = async () => {
      if (activeKey === 'hook') return close();
      activeKey = 'hook';
      host.replaceChildren(box('u2-inline-edit', K.note('Завантаження…')));
      try {
        const { edit } = await fetchEdit(story);
        if (activeKey !== 'hook') return;
        const ta = el('textarea', { class: 'u2-note-input', maxlength: 300, 'aria-label': 'Текст початку' });
        ta.value = edit.hook_text || story.hook || '';
        const saveBtn = FW.btn('Зберегти', async () => {
          const hook_text = ta.value.trim();
          if (!hook_text) { FW.toast('Текст початку порожній', 'bad'); return; }
          await FW.send(storyPath(story.variant_id), { ...edit, hook_text }, 'Початок оновлено, монтаж запущено', 'PUT');
          await reloadAfterSave();
        }, 'check', 'small');
        const cancelBtn = FW.btn('Скасувати', close, 'close', 'ghost small');
        host.replaceChildren(box('u2-inline-edit', ta, box('u2-actions', saveBtn, cancelBtn), K.note('Після збереження відео змонтується знову')));
        ta.focus();
      } catch (err) {
        if (activeKey === 'hook') host.replaceChildren(box('u2-inline-edit', K.note(FW.errorText(err), 'warn')));
      }
    };

    const openSceneText = idx => {
      const key = 'text:' + idx;
      if (activeKey === key) return close();
      const s = (story.scenes || [])[idx];
      if (!s) return;
      activeKey = key;
      const ta = el('textarea', { class: 'u2-note-input', maxlength: 600, 'aria-label': 'Текст сцени ' + (idx + 1) });
      ta.value = s.text || '';
      const saveBtn = FW.btn('Зберегти текст', async () => {
        const narration = ta.value.trim();
        if (!narration) { FW.toast('Текст сцени порожній', 'bad'); return; }
        await FW.send('studio/script/scene', {
          variant_id: story.variant_id, revision: story.revision, scene_idx: idx, narration, shot_id: ''
        }, 'Текст сцени збережено', 'PUT');
        await reloadAfterSave();
      }, 'check', 'small');
      saveBtn.disabled = true;
      ta.addEventListener('input', () => { saveBtn.disabled = ta.value.trim() === (s.text || '').trim() || !ta.value.trim(); });
      const cancelBtn = FW.btn('Скасувати', close, 'close', 'ghost small');
      host.replaceChildren(box('u2-inline-edit', ta, box('u2-actions', saveBtn, cancelBtn)));
      ta.focus();
    };

    const openSceneShot = async idx => {
      const key = 'shot:' + idx;
      if (activeKey === key) return close();
      const s = (story.scenes || [])[idx];
      if (!s) return;
      activeKey = key;
      host.replaceChildren(box('u2-inline-edit', el('strong', {}, 'Заміна кадру · Сцена ' + (idx + 1)), K.note('Завантаження кадрів…')));
      try {
        const { choices = [], media = {} } = await fetchEdit(story);
        if (activeKey !== key) return;
        const used = new Set((story.scenes || []).map((row, i) => i === idx ? '' : row.shot_id).filter(Boolean));
        const available = choices.filter(x => media[x.id]?.has_video);
        const grid = box('u2-script-shots', available.map((sh, numIdx) => {
          const isCurrent = sh.id === s.shot_id;
          const isUsed = used.has(sh.id);
          const sec = sh.duration_ms ? (sh.duration_ms / 1000).toFixed(1) + ' с' : 'Кадр';
          const tags = sh.tags?.length ? sh.tags.slice(0, 2).join(', ') : '#' + (numIdx + 1);
          const thumb = media[sh.id]?.has_thumb
            ? el('img', { src: '/media/shot/' + encodeURIComponent(sh.id) + '/thumb', alt: '', loading: 'lazy' })
            : box('u3-shot-empty', FW.icon('film', 16));
          return el('button', {
            type: 'button', class: 'u3-shot-opt',
            'aria-pressed': String(isCurrent),
            disabled: isCurrent || isUsed,
            title: isCurrent ? 'Поточний кадр' : isUsed ? 'Використано в іншій сцені' : tags,
            onclick: () => FW.busy(grid, async () => {
              await FW.send('studio/script/scene', {
                variant_id: story.variant_id, revision: story.revision, scene_idx: idx, narration: '', shot_id: sh.id
              }, 'Кадр сцени замінено', 'PUT');
              await reloadAfterSave();
            })
          }, thumb, el('small', { class: 'ellipsis' }, sec + ' · ' + tags));
        }));
        const cancelBtn = FW.btn('Скасувати', close, 'close', 'ghost small');
        host.replaceChildren(box('u2-inline-edit',
          box('split', el('strong', {}, 'Заміна кадру · Сцена ' + (idx + 1)), cancelBtn),
          available.length ? grid : K.note('Немає доступних чистих кадрів')));
      } catch (err) {
        if (activeKey === key) host.replaceChildren(box('u2-inline-edit', K.note(FW.errorText(err), 'warn')));
      }
    };

    return { host, openHook, openSceneText, openSceneShot };
  }

  // The storyboard reads top to bottom: picture, whole text, actions. A press on the text or the
  // picture opens its editor right under that scene.
  function board(story, editor) {
    const editable = Boolean(story.revision && editor);
    const row = (cls, label, meta, picture, body, onText, actions) => {
      const slot = box('st-beat-slot');
      const open = fn => () => { slot.append(editor.host); return fn(); };
      const text = editable && onText
        ? el('button', { type: 'button', class: 'st-beat-text', title: 'Змінити текст', onclick: open(onText) }, body)
        : el('p', { class: 'st-beat-text' }, body);
      return el('li', { class: 'st-beat ' + cls }, picture && picture(open),
        box('st-beat-body', box('st-beat-head', el('strong', {}, label), meta && el('small', {}, meta)), text,
          editable && actions && box('u2-beat-actions', actions.map(([title, glyph, fn]) => FW.btn(title, open(fn), glyph, 'small ghost')))),
        slot);
    };
    const hook = story.hook_duration_ms > 0 ? '0–' + FW.num(story.hook_duration_ms / 1000) + ' с' : '';
    return el('ol', { class: 'st-board' },
      row('st-hook', 'Початок', hook, null, story.hook || '—', () => editor.openHook(), [['Змінити', 'edit', () => editor.openHook()]]),
      (story.scenes || []).map((s, i) => row('st-scene', 'Сцена ' + (i + 1), FW.count(s.words || 0, 'слово', 'слова', 'слів'),
        open => {
          const fig = K.thumb(s.thumb, 'Сцена ' + (i + 1));
          return editable ? el('button', { type: 'button', class: 'st-beat-shot', title: 'Замінити кадр', onclick: open(() => editor.openSceneShot(i)) },
            fig, el('span', { class: 'st-play', 'aria-hidden': 'true' }, FW.icon('image', 20))) : fig;
        }, s.text || '—', () => editor.openSceneText(i),
        [['Текст', 'edit', () => editor.openSceneText(i)], ['Кадр', 'image', () => editor.openSceneShot(i)]])),
      row('st-cta', 'Заклик', '', null, story.cta_applied ? (story.offer_url ? 'З посиланням' : 'Є заклик') : 'Без заклику'));
  }

  const hintRow = (label, value, note, more) => box('st-hint', el('small', {}, label), el('strong', { class: 'ellipsis', title: value }, value), note, more);
  const nearestRow = t => hintRow('Найближча тема', t.title,
    el('small', { title: t.method === 'semantic' ? 'Порівняння за змістом' : 'Порівняння за словами' }, 'схожість ' + t.similarity_pct + '%'));
  const factsRow = f => hintRow('Факти зі статті', f.domain || 'Джерело', el('small', {}, f.headline_only ? 'Лише заголовок' : 'Повний текст'),
    f.extracted_text && el('p', { class: 'st-clamp', title: f.extracted_text }, f.extracted_text));

  function nearestHint(ctx, story) {
    const key = [ctx.node.brand_id || '', story?.variant_id || '', story?.angle || '', story?.hook || ''].join('|');
    const inline = ctx.data.nearest_topic || story?.nearest_topic || null;
    if (inline && inline.title && Number(inline.similarity_pct) > 0) {
      return nearestRow(inline);
    }
    const host = el('div', { class: 'st-grow' });
    if (!story || (!story.angle && !story.hook)) return null;
    if (ctx._nearestKey === key) {
      const cached = ctx._nearestMatch;
      if (!cached || !cached.title || !(cached.similarity_pct > 0)) return null;
      return nearestRow(cached);
    }
    ctx._nearestKey = key;
    ctx._nearestMatch = null;
    const qs = new URLSearchParams({
      brand: ctx.node.brand_id || '',
      variant: story.variant_id || '',
      title: story.angle || '',
      hook: story.hook || ''
    });
    FW.get('studio/script/nearest?' + qs.toString()).then(res => {
      if (ctx._nearestKey !== key || !ctx.panel.dialog.open) return;
      ctx._nearestMatch = res?.nearest_topic || null;
      if (ctx._nearestMatch && ctx._nearestMatch.title && ctx._nearestMatch.similarity_pct > 0) {
        host.replaceChildren(nearestRow(ctx._nearestMatch));
      }
    }).catch(() => {});
    return host;
  }

  function factsHint(ctx, story) {
    const topicId = story?.topic_id || ctx.data?.topic_id || '';
    if (!topicId) return null;
    const host = el('div', { class: 'st-grow' });
    if (ctx._factsKey === topicId) {
      const f = ctx._factsData;
      if (!f) return null;
      return factsRow(f);
    }
    ctx._factsKey = topicId;
    ctx._factsData = null;
    FW.get('studio/script/facts?topic_id=' + encodeURIComponent(topicId)).then(res => {
      if (ctx._factsKey !== topicId || !ctx.panel.dialog.open) return;
      const f = res?.fact || null;
      ctx._factsData = f;
      if (!f) return;
      host.replaceChildren(factsRow(f));
    }).catch(() => {});
    return host;
  }

  FW.scriptEditor = { inputQueue, makeEditor, board, storyPath, fetchEdit, nearestHint, factsHint };
})();
