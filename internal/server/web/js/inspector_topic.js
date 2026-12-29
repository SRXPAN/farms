'use strict';
// YouTube Studio inspector panel for a Topic ("Idea") node.
(() => {
  const { el, box, btn, primary, icon, lines, line, section, small, data: D } = FW;
  const path = t => 'topics/' + encodeURIComponent(t.id);
  const clamp = (v, min, max) => Math.max(min, Math.min(max, v));

  function syncTopicList(updated) {
    if (!updated?.id || !Array.isArray(D.topics?.topics)) return;
    const idx = D.topics.topics.findIndex(item => item.id === updated.id);
    if (idx >= 0) Object.assign(D.topics.topics[idx], updated);
  }

  function renameTopic(t) {
    FW.form(FW.drawer('Редагувати назву'), 'Зберегти', async values => {
      const query = String(values.query || '').trim();
      if (!query) return false;
      const updated = await FW.send(path(t), { query }, 'Назву оновлено', 'PATCH');
      Object.assign(t, updated);
      syncTopicList(updated);
      return { afterClose: () => FW.refreshInspector(true) };
    }, FW.field('Назва теми', FW.input('query', t.query || '', { required: true, maxlength: 120, placeholder: 'GTA 6' })));
  }

  function deleteTopic(t) {
    return FW.ib('Видалити тему', 'trash', async () => {
      const ok = await FW.confirm(
        'Видалити тему?',
        '«' + t.query + '» зникне разом із кадрами, сценаріями й неопублікованими відео. Тему з опублікованими відео видалити не можна.',
        'Видалити', true
      );
      if (ok) await FW.act(path(t), undefined, 'Тему видалено', 'DELETE');
    });
  }

  function makeStepper(initial, min, max, label, onChange, cls = 'topic-stepper') {
    let val = clamp(Number(initial) || min, min, max);
    const out = el('output', { class: 'topic-step-val', 'aria-live': 'polite' }, String(val));
    const dec = el('button', { type: 'button', class: 'topic-step-btn', 'aria-label': 'Зменшити: ' + label, title: 'Зменшити' }, icon('minus', 14));
    const inc = el('button', { type: 'button', class: 'topic-step-btn', 'aria-label': 'Збільшити: ' + label, title: 'Збільшити' }, icon('plus', 14));
    let busy = false;
    const sync = () => {
      out.textContent = String(val);
      FW.off(dec, busy ? 'Зберігаємо' : val <= min && 'Менше не можна: найменше ' + min);
      FW.off(inc, busy ? 'Зберігаємо' : val >= max && 'Більше не можна: найбільше ' + max);
    };
    const step = async delta => {
      const next = clamp(val + delta, min, max);
      if (busy || next === val) return;
      const prev = val;
      if (onChange) {
        busy = true;
        val = next;
        sync();
        try {
          const ok = await onChange(next);
          if (ok === false) val = prev;
        } catch (err) {
          val = prev;
          FW.toast(FW.errorText(err), 'bad');
        } finally {
          busy = false;
          sync();
        }
      } else {
        val = next;
        sync();
      }
    };
    dec.addEventListener('click', () => step(-1));
    inc.addEventListener('click', () => step(1));
    sync();
    return { node: box(cls, dec, out, inc), get: () => val };
  }

  function actionsBlock(t) {
    const qty = makeStepper(1, 1, 5, 'кількість відео');
    qty.node.title = 'Скільки роликів створити';
    const createBtn = primary('Створити відео', () => FW.generate(t, qty.get()), 'play');
    const scoutBtn = btn('Шукати кадри', () => FW.scout(t), 'search', '', {
      title: 'Знайти нові кадри',
      why: t.status === 'SCOUTING' && 'Пошук кадрів цієї теми вже триває'
    });
    const draftBtn = btn('Чернетка сценарію', () => FW.generate(t, 1, true), 'script', '', {
      title: 'Змінити кадри й текст до монтажу'
    });
    return box('topic-actions',
      box('topic-cta-row', createBtn, qty.node),
      box('topic-sub-actions', scoutBtn, draftBtn)
    );
  }

  function shotsBlock(t, loadedShots) {
    const clean = t.shots_clean || 0;
    const rejected = t.shots_rejected || 0;
    const untagged = t.shots_untagged || 0;
    const total = clean + rejected + untagged;
    const summary = [
      FW.count(clean, 'чистий', 'чисті', 'чистих'),
      rejected > 0 && rejected + ' брак',
      untagged > 0 && untagged + ' без оцінки'
    ].filter(Boolean).join(' · ');

    const previewIds = D.topics?.previews?.[t.id] || [];
    const tiles = previewIds.length
      ? previewIds.slice(0, 4).map((id, i) => {
          const title = 'Кадр ' + (i + 1);
          return el('button', { type: 'button', class: 'topic-thumb', title, onclick: () => FW.openGallery(t, id) },
            FW.preview({ id, has_thumb: true }, title, 'shot'));
        })
      : (loadedShots || []).slice(0, 4).map((s, i) => {
          const title = (s.visual_tags || []).join(', ') || ('Кадр ' + (i + 1));
          return el('button', { type: 'button', class: 'topic-thumb', title, onclick: () => FW.openGallery(t, s.id) },
            FW.preview(s, title, 'shot'));
        });

    const allBtn = total > 0 && el('button', {
      type: 'button', class: 'btn small ghost', onclick: () => FW.openGallery(t), title: 'Відкрити всі кадри'
    }, 'Усі', icon('right', 14));

    return section(
      box('topic-shots-head', box('topic-shots-meta', el('h3', {}, 'Кадри'), small(summary)), allBtn),
      tiles.length ? box('topic-thumbs', tiles) : FW.none('Ще немає чистих кадрів')
    );
  }

  function briefBlock(t) {
    let savedQueries = String(t.search_queries ?? (t.search_modifiers || []).join(', '));
    let savedBrief = String(t.angle_brief || '');
    let saving = false;
    let savedTimer = 0;

    const qId = 'tq-' + t.id;
    const bId = 'tb-' + t.id;
    const qArea = el('textarea', {
      id: qId, name: 'search_queries', rows: 2, class: 'topic-area',
      placeholder: 'Порожньо: слова підбираються до жанру'
    }, savedQueries);
    const bArea = el('textarea', {
      id: bId, name: 'angle_brief', rows: 2, class: 'topic-area',
      placeholder: 'Факти про фізику, деталі світу й секрети, без клікбейту'
    }, savedBrief);

    const savedNote = el('span', { class: 'topic-brief-status', role: 'status', hidden: true }, 'Збережено');
    const saveBtn = btn('Зберегти', () => saveBrief(), null, 'small primary');
    saveBtn.hidden = true;
    const wrap = section(
      box('topic-brief-head', el('h3', {}, 'Напрям і запити'), box('row', savedNote, saveBtn)),
      box('topic-brief-field', el('label', { class: 'topic-field-label', for: qId }, 'Запити для пошуку кадрів'), qArea),
      box('topic-brief-field', el('label', { class: 'topic-field-label', for: bId }, 'Фокус / кут подачі'), bArea)
    );
    wrap.classList.add('topic-brief');

    const isDirty = () => qArea.value.trim() !== savedQueries.trim() || bArea.value.trim() !== savedBrief.trim();
    const syncState = () => {
      const dirty = isDirty();
      saveBtn.hidden = !dirty && !saving;
      wrap.classList.toggle('editing', dirty || saving);
    };
    const showSaved = () => {
      clearTimeout(savedTimer);
      savedNote.hidden = false;
      savedTimer = setTimeout(() => { savedNote.hidden = true; }, 2500);
    };

    async function saveBrief() {
      const curQ = qArea.value.trim();
      const curB = bArea.value.trim();
      if (saving || (curQ === savedQueries.trim() && curB === savedBrief.trim())) return;
      saving = true;
      savedNote.hidden = true;
      saveBtn.disabled = true;
      syncState();
      try {
        const updated = await FW.send(path(t), { search_queries: curQ, angle_brief: curB }, null, 'PATCH');
        Object.assign(t, updated);
        syncTopicList(updated);
        savedQueries = String(updated.search_queries ?? curQ);
        savedBrief = String(updated.angle_brief ?? curB);
        if (qArea.value.trim() === curQ) qArea.value = savedQueries;
        if (bArea.value.trim() === curB) bArea.value = savedBrief;
        showSaved();
        FW.toast('Збережено');
        FW.canvas?.refresh?.(true, false);
      } finally {
        saving = false;
        saveBtn.disabled = false;
        syncState();
      }
    }

    const onInput = () => { savedNote.hidden = true; syncState(); };
    const onBlur = () => {
      if (isDirty()) saveBrief().catch(err => FW.toast(FW.errorText(err), 'bad'));
    };
    qArea.addEventListener('input', onInput);
    bArea.addEventListener('input', onInput);
    qArea.addEventListener('blur', onBlur);
    bArea.addEventListener('blur', onBlur);
    syncState();
    return wrap;
  }

  function settingsBlock(t, brand) {
    let autoOn = Boolean(t.autopilot_enabled);
    let posts = clamp(Number(t.posts_per_day ?? t.autopilot_per_day ?? 1) || 1, 1, 10);
    let minShots = clamp(Number(t.min_clean_shots ?? t.autopilot_min_stock ?? 8) || 8, 4, 30);

    const statusText = small(autoOn ? 'Увімкнено' : 'Вимкнено');
    const saveAuto = async (nextOn, nextPosts, nextMin) => {
      const payload = {
        autopilot_enabled: Boolean(nextOn),
        posts_per_day: nextPosts,
        min_clean_shots: nextMin,
        share_footage: Boolean(t.share_footage)
      };
      await FW.send(path(t) + '/autopilot', payload, null, 'PUT');
      autoOn = payload.autopilot_enabled;
      posts = payload.posts_per_day;
      minShots = payload.min_clean_shots;
      t.autopilot_enabled = autoOn;
      t.posts_per_day = posts;
      t.autopilot_per_day = posts;
      t.min_clean_shots = minShots;
      t.autopilot_min_stock = minShots;
      syncTopicList(t);
      await FW.refresh();
    };

    const postsStep = makeStepper(posts, 1, 10, 'відео на день', async next => {
      await saveAuto(t.autopilot_enabled, next, t.min_clean_shots || minShots);
    }, 'topic-mini-stepper');
    const stockStep = makeStepper(minShots, 4, 30, 'мін. запас кадрів', async next => {
      await saveAuto(t.autopilot_enabled, t.posts_per_day || posts, next);
    }, 'topic-mini-stepper');

    const autoGrid = box('topic-auto-grid',
      box('topic-auto-item', el('span', { class: 'topic-field-label' }, 'Відео на день'), postsStep.node),
      box('topic-auto-item', el('span', { class: 'topic-field-label' }, 'Мін. запас кадрів'), stockStep.node)
    );
    autoGrid.hidden = !autoOn;

    const toggle = FW.switcher('Автопілот теми', autoOn, async next => {
      await saveAuto(next, t.posts_per_day || posts, t.min_clean_shots || minShots);
      statusText.textContent = autoOn ? 'Увімкнено' : 'Вимкнено';
      autoGrid.hidden = !autoOn;
      FW.toast(autoOn ? 'Автопілот теми увімкнено' : 'Автопілот теми вимкнено');
    });

    return section('',
      box('topic-mode-row', el('span', { class: 'topic-mode-label' }, 'Формат'), FW.policyEditor('topics', t, brand, true)),
      box('topic-mode-row', el('span', { class: 'topic-mode-label' }, 'Автопілот'), box('topic-auto-ctrl', statusText, toggle)),
      autoGrid
    );
  }

  FW.inspectors.topic = {
    headActions: ({ data: t }) => [
      FW.ib('Редагувати назву', 'edit', () => renameTopic(t)),
      deleteTopic(t)
    ],
    ids: ({ data: t }) => [t.id, t.brand_id],
    async body(node) {
      const t = node.data;
      FW.studioAim = { id: node.id, target: { topic: t.id, brand: t.brand_id } };
      const brand = (D.brands || []).find(b => b.id === t.brand_id);
      const drafts = D.topics?.drafts?.[t.id] || [];
      const videos = FW.videoDeck(FW.newest((D.variants || []).filter(v => v.source_id === 'src_' + t.id)));
      const needShots = t.shots_clean > 0 && !D.topics?.previews?.[t.id]?.length;
      const [angles, loadedShots] = await Promise.all([
        FW.angleList(t).catch(() => FW.detail('Сюжети · 0', FW.none('Сюжети недоступні'))),
        needShots ? FW.get(path(t) + '/shots').then(list => (list || []).filter(s => s.is_clean).slice(0, 4)).catch(() => []) : null
      ]);
      return [
        t.error_reason && FW.callout(FW.errorText(t.error_reason), 'bad'), t.error_reason && FW.connections.fixButton(t.error_reason),
        actionsBlock(t),
        shotsBlock(t, loadedShots),
        briefBlock(t),
        settingsBlock(t, brand),
        drafts.length > 0 && section('Чернетки', lines(drafts.map((id, i) =>
          line('script', 'Чернетка ' + (i + 1), null, btn('Редагувати', () => FW.openStory({ id }), null, 'small'))))),
        videos && section('Відео', videos),
        angles
      ];
    }
  };
})();
