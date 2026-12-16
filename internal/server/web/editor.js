'use strict';
(() => {
  const { el, box, row, stack, btn, badge, callout, small, icon, ids } = FW;

  function pickShotDrawer(sceneIndex, scenes, choices, onSelect) {
    const picker = FW.drawer('Виберіть кадр · сцена ' + (sceneIndex + 1), 'wide');
    const currentId = scenes[sceneIndex].shot_id;
    const usedAt = new Map();
    scenes.forEach((s, idx) => { if (idx !== sceneIndex && s.shot_id) usedAt.set(s.shot_id, idx + 1); });

    const grid = box('shot-picker-grid', choices.map(c => {
      const active = c.id === currentId;
      const usedScene = usedAt.get(c.id);
      const cls = 'shot-choice' + (active ? ' active' : usedScene ? ' used' : '');
      const status = active
        ? badge('ACTIVE', 'Обрано')
        : usedScene
          ? badge('PENDING', 'У сцені ' + usedScene)
          : null;
      return el('button', {
        type: 'button', class: cls,
        onclick: () => { onSelect(c); picker.close(); }
      },
      el('img', { loading: 'lazy', src: '/media/shot/' + encodeURIComponent(c.id) + '/thumb', alt: 'Кадр ' + (c.tags || []).join(', ') }),
      row(small(FW.duration((c.duration_ms || 0) / 1000)), status),
      small((c.tags || []).slice(0, 4).join(', ') || 'Без тегів'));
    }));

    picker.body.append(
      small('Натисніть на кадр, щоб підставити його у сцену. Повторювати кадри в одному ролику не можна.'),
      grid
    );
  }

  function sceneCard(sc, i, scenes, choices) {
    const preview = box('scene-preview');
    const meta = small();
    let playing = false;
    const playBtn = btn('Переглянути', () => toggleVideo(), 'play', 'small ghost');

    function renderMedia() {
      const shotId = sc.shot_id;
      const info = choices.find(c => c.id === shotId);
      meta.textContent = info
        ? [FW.duration((info.duration_ms || 0) / 1000), (info.tags || []).slice(0, 3).join(', ')].filter(Boolean).join(' · ')
        : 'Кадр не вибрано';
      if (!shotId) {
        preview.replaceChildren(box('thumb-placeholder', icon('film', 22), small('Не вибрано')));
        return;
      }
      const enc = encodeURIComponent(shotId);
      if (playing) {
        preview.replaceChildren(el('video', { src: '/media/shot/' + enc + '/video', muted: true, loop: true, playsinline: true, autoplay: true }));
        playBtn.replaceChildren(icon('pause', 16), 'Стоп');
      } else {
        preview.replaceChildren(el('img', { src: '/media/shot/' + enc + '/thumb', alt: 'Сцена ' + (i + 1) }));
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

    return box('scene-card',
      box('scene-media', preview, meta, row(playBtn, changeBtn)),
      stack(
        FW.field('Сцена ' + (i + 1) + ' · текст озвучки', narration,
          'Озвучка автоматично синхронізується з обраним кадром під час монтажу.')
      ));
  }

  FW.openStory = async v => {
    if (!v?.id) return;
    document.querySelectorAll('video').forEach(vid => vid.pause());
    const d = FW.drawer('Редактор кадрівки', 'wide studio-wide');
    d.body.replaceChildren(FW.skeleton());
    try {
      const res = await FW.get('variants/' + encodeURIComponent(v.id) + '/storyboard');
      if (!d.dialog.open) return;
      const edit = res.edit || {};
      const choices = res.choices || [];
      const scenes = (edit.scenes || []).map(s => ({ shot_id: s.shot_id, narration: s.narration || '' }));
      const notice = box('stack');

      FW.form(d, 'Зберегти та перерендерити', async data => {
        if (scenes.some(s => !s.shot_id)) {
          notice.replaceChildren(callout('Виберіть кадр для кожної сцени.', 'bad', 'alert'));
          return false;
        }
        if (new Set(scenes.map(s => s.shot_id)).size !== scenes.length) {
          notice.replaceChildren(callout('Кадри не можуть повторюватися. Виберіть різні шоти для кожної сцени.', 'bad', 'alert'));
          return false;
        }
        notice.replaceChildren();
        await FW.send('variants/' + encodeURIComponent(v.id) + '/storyboard', {
          revision: edit.revision,
          hook_text: data.hook_text,
          caption_text: data.caption_text,
          scenes
        }, 'Кадрівку збережено, почався перерендер', 'PUT');
      },
      box('split',
        stack(el('strong', {}, res.angle || FW.videoName(v)), small(v.brand_name || '')),
        badge(v.storyboard_hold || !v.status ? 'storyboard_hold' : v.status)),
      notice,
      FW.field('Хук', FW.input('hook_text', edit.hook_text || '', { required: true, maxlength: 300 }),
        'Перша фраза, яка з’являється на екрані та задає увагу глядача.'),
      FW.field('Підпис та хештеги', FW.area('caption_text', edit.caption_text || '', 2, { required: true, maxlength: 2200 })),
      small('Виберіть різні чисті шоти. Перерендер оновить лише цей варіант відео.'),
      box('story-scenes', scenes.map((sc, i) => sceneCard(sc, i, scenes, choices))),
      ids({ Варіант: v.id, Джерело: v.source_id }));
    } catch (err) {
      if (d.dialog.open) d.body.replaceChildren(FW.failure(err, () => { d.close(); FW.openStory(v); }));
    }
  };

  FW.editButton = v => (v?.recipe_id === 'topic_autopilot' && !v.publication_id &&
    ['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status))
    ? btn('Редагувати кадрівку', () => FW.openStory(v), 'edit', 'small')
    : null;
})();
