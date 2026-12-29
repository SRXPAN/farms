'use strict';
(() => {
  const { el, box, row, stack, btn, callout, small, icon } = FW;

  function pickShotDrawer(index, scenes, choices, onSelect) {
    const picker = FW.drawer('Кадр сцени ' + (index + 1), 'wide');
    const current = scenes[index].shot_id;
    const usedAt = new Map(scenes.map((s, i) => [s.shot_id, i + 1]).filter(([, i]) => i !== index + 1));
    picker.body.append(box('shot-picker-grid', choices.map(c => {
      const used = usedAt.get(c.id);
      return el('button', { type: 'button', class: 'shot-choice' + (c.id === current ? ' active' : used ? ' used' : ''), why: used ? 'Цей кадр уже є у сцені ' + used : !c.has_video && 'Файла цього кадру вже немає',
        title: (c.tags || []).join(', '), onclick: () => { onSelect(c); picker.close(); } },
      FW.preview(c, 'Кадр', 'shot'), small(used ? 'Сцена ' + used : FW.duration((c.duration_ms || 0) / 1000)));
    })));
  }

  FW.pickShot = pickShotDrawer;

  function sceneCard(sc, i, scenes, choices, text, onMove) {
    if (text?.text_only) {
      return FW.field((i + 1) + '. ' + (text.scenes?.[i]?.role || 'Сцена'), FW.area('narration_' + i, sc.narration, 3, { maxlength: 1500, required: true, oninput: e => { sc.narration = e.target.value; } }));
    }
    const preview = box('scene-preview');
    let playing = false;
    const playBtn = btn('Переглянути', () => toggleVideo(), 'play', 'small ghost');

    function renderMedia() {
      const shotId = sc.shot_id;
      const info = choices.find(c => c.id === shotId);
      FW.off(playBtn, info?.has_video ? '' : shotId ? 'Файла цього кадру вже немає' : 'Спершу виберіть кадр');
      if (!shotId || !info?.has_video) {
        preview.replaceChildren(box('thumb-placeholder', icon('film', 24)));
        return;
      }
      const enc = encodeURIComponent(shotId);
      if (playing) {
        preview.replaceChildren(el('video', { src: '/media/shot/' + enc + '/video', muted: true, loop: true, playsinline: true, autoplay: true }));
        playBtn.replaceChildren(icon('pause', 16), 'Стоп');
      } else {
        preview.replaceChildren(FW.preview(info, 'Сцена ' + (i + 1), 'shot'));
        playBtn.replaceChildren(icon('play', 16), 'Переглянути');
      }
    }

    function toggleVideo() {
      if (!sc.shot_id) return;
      playing = !playing;
      renderMedia();
    }

    renderMedia();

    const changeBtn = btn('Замінити кадр', () => {
      pickShotDrawer(i, scenes, choices, chosen => {
        sc.shot_id = chosen.id;
        playing = false;
        renderMedia();
      });
    }, 'image', 'small');

    const narration = FW.area('narration_' + i, sc.narration, 3, {
      required: true, maxlength: 1500,
      oninput: e => { sc.narration = e.target.value; }
    });
    const info = choices.find(c => c.id === sc.shot_id);
    const origin = info ? [info.author || info.source_title || 'Власний кадр', info.license_terms || 'Перевірено'].filter(Boolean).join(' · ') : '';

    return box('scene-card',
      preview,
      stack(
        FW.field('Сцена ' + (i + 1), narration),
        origin && small('Джерело: ' + origin),
        row(changeBtn, playBtn, typeof onMove === 'function' && FW.sceneReorderControls?.(i, scenes.length, onMove))
      ));
  }

  // narrations: the texts of the scenes to start from, when they were changed somewhere else.
  FW.openStory = async (v, narrations = null) => {
    if (!v?.id) return;
    document.querySelectorAll('video').forEach(vid => vid.pause());
    const d = FW.drawer('Текст і кадри', 'wide');
    d.cleanup(() => d.body.querySelectorAll('video').forEach(player => player.pause()));
    d.body.replaceChildren(FW.skeleton());
    try {
      const res = await FW.get('variants/' + encodeURIComponent(v.id) + '/storyboard');
      if (!d.dialog.open) return;
      const edit = res.edit || {};
      const choices = (res.choices || []).map(c => ({ ...c, ...res.media?.[c.id] }));
      const available = new Set(choices.filter(c => c.has_video).map(c => c.id));
      const scenes = (edit.scenes || []).map((s, i) => ({ shot_id: s.shot_id, narration: narrations?.[i] ?? s.narration ?? '' }));
      const drawn = new Set((edit.scenes || []).flatMap((s, i) => s.shot_id ? [] : [i])); // told by the drawn host, no footage
      const notice = box('stack');
      notice.setAttribute('role', 'alert');
      function warn(message) {
        notice.replaceChildren(callout(message, 'bad'));
        notice.scrollIntoView({ block: 'center' });
        return false;
      }

      const sceneHost = box('story-scenes');
      const drawScenes = () => {
        const moveScene = (from, to) => {
          if (FW.moveSceneItem?.(scenes, from, to)) drawScenes();
        };
        sceneHost.replaceChildren(...scenes.map((sc, i) => sceneCard(sc, i, scenes, choices, res.text, moveScene)));
      };
      drawScenes();
      FW.form(d, 'Зробити відео', async data => {
        const missing = res.text?.text_only ? -1 : scenes.findIndex((s, i) => !available.has(s.shot_id) && (s.shot_id || !drawn.has(i)));
        if (missing >= 0) return warn('Немає кадру · сцена ' + (missing + 1));
        const used = scenes.map(s => s.shot_id).filter(Boolean);
        if (!res.text?.text_only && new Set(used).size !== used.length) {
          return warn('Кадри в сценах повторюються');
        }
        notice.replaceChildren();
        if (v.has_video) await FW.keepRevision(v);
        await FW.send('variants/' + encodeURIComponent(v.id) + '/storyboard', {
          revision: edit.revision,
          hook_text: data.hook_text,
          caption_text: data.caption_text,
          scenes
        }, res.text?.text_only ? 'Шукаємо кадри для готового тексту' : 'Монтаж запущено', 'PUT');
      },
      notice, res.text && FW.textSummary(res.text), FW.field('Напис на початку відео', FW.input('hook_text', edit.hook_text || '', { required: true, maxlength: 300 })),
      FW.field('Підпис до публікації', FW.area('caption_text', edit.caption_text || '', 2, { required: true, maxlength: 2200 })),
      sceneHost);
      const form = d.body.querySelector('form'), now = () => JSON.stringify([FW.readForm(form), scenes]), opened = now();
      FW.unsaved(d, () => Boolean(narrations) || now() !== opened);
    } catch (err) {
      if (d.dialog.open) d.body.replaceChildren(FW.failure(err, () => { d.close(); FW.openStory(v, narrations); }));
    }
  };

  FW.editButton = (v, style = 'small') => v?.recipe_id === 'topic_autopilot' && !v.post_held && ['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status)
    ? btn('Змінити текст', () => FW.openStory(v), null, style) : null;
})();
