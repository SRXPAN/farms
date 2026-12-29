'use strict';
// One card of the gallery: the picture with its length and progress, two lines of title, one quiet line of facts.
(() => {
  const { el, box, btn, icon, data: D } = FW;
  const STUCK = new Set(['FAILED', 'QUARANTINE', 'NEEDS_HUMAN']);
  const TAKEN = new Set(['PUBLISHED', 'DRAFT_UPLOADED', 'SCHEDULED', 'EXPORTED', 'PUBLISHING']);
  const DISK = { saved: 'Збережено на ПК', outdated: 'На ПК попередня версія', changed: 'Файл на ПК змінено', moved: 'Файл переміщено', checking: 'Перевіряємо файл на ПК' };
  const BADGE_LABELS = {
    READY: 'Готове', REVIEW_BUFFER: 'На перевірці', storyboard_hold: 'Чернетка',
    PENDING: 'Чернетка', MUTATING: 'Робиться', MUTATED: 'Чернетка',
    RENDERING: 'Робиться', RENDERED: 'Робиться', VALIDATING: 'Робиться',
    SCHEDULED: 'У розкладі', EXPORTED: 'У розкладі', PUBLISHING: 'Публікується',
    PUBLISHED: 'Опубліковане', DRAFT_UPLOADED: 'Чернетка на платформі',
    ACTION_REQUIRED: 'Потрібна дія', NEEDS_HUMAN: 'Потрібна дія', FAILED: 'Потрібна дія',
    QUARANTINE: 'Відхилене'
  };

  // ---------- picture ----------
  // Without a file the card shows the footage of its topic and the step that comes next.
  function unfinished(v, stages) {
    const script = FW.json(v.script_json, {}), stills = D.topics?.thumbnails?.[script.topic_id] || [];
    const still = stills.find(url => url.includes('/' + script.shot_ids?.[0] + '/')) || stills[0];
    const next = stages.find(s => s.state !== 'done');
    return box('thumb-next', still && el('img', { src: still, alt: '', loading: 'lazy', decoding: 'async', onerror: e => e.currentTarget.remove() }),
      box('thumb-next-text', icon(next?.glyph || 'film', 20), el('span', {}, next ? 'Далі: ' + next.label.toLowerCase() : 'Відео ще немає')));
  }
  function progress(stages) {
    const done = stages.filter(s => s.state === 'done').length;
    if (!done) return null;
    const bar = el('i', { class: 'thumb-progress', title: `Етапів готово: ${done} з ${stages.length}` });
    bar.style.setProperty('--at', (done / stages.length).toFixed(3));
    return bar;
  }
  FW.videoThumb = (v, posts = [], title = FW.videoName(v)) => {
    const stages = FW.videoStages(v, posts);
    return [v.has_video || v.has_cover ? FW.preview(v, title) : unfinished(v, stages),
      v.duration_sec > 0 && el('span', { class: 'time-plate' }, FW.duration(v.duration_sec)), progress(stages)];
  };

  // ---------- card: separate disk, editorial, and delivery states (UX3/F01) ----------
  FW.exportOf = id => (D.exports?.exports || []).find(e => e.variant_id === id) || null;
  FW.diskState = exp => DISK[exp?.state] || '';
  FW.hasBrandChannel = brandId => (D.accounts || []).some(a => a.brand_id === brandId);
  FW.videoCard = (v, posts = [], views = 0) => {
    const title = FW.videoName(v), failed = v.qc_status === 'FAILED', state = FW.videoState(v, posts);
    const exp = FW.exportOf(v.id);
    const diskLabel = FW.diskState(exp);
    const pubLabel = !posts.length && v.has_video ? 'Не публікувалось' : posts.some(FW.unresolved) ? 'Потрібна звірка' : '';
    const facts = [!FW.brand && v.brand_name, diskLabel, pubLabel, views > 0 ? FW.count(views, 'перегляд', 'перегляди', 'переглядів')
      : FW.date(v.created_at, { day: 'numeric', month: 'short' })].filter(Boolean).join(' · ');
    return el('button', { type: 'button', class: 'video-card', 'data-video': v.id, onclick: e => FW.gallery.press(e, v) || FW.studio(v.id, posts[0]?.id || v.publication_id) },
      box('thumb', FW.videoThumb(v, posts, title)),
      el('strong', { class: 'clamp', title }, title),
      el('small', { class: 'ellipsis', title: facts }, facts),
      box('video-state', failed ? FW.badge('QC_FAILED', null, { title: FW.qcReasons(v).join(' · ') }) : FW.badge(state, BADGE_LABELS[state]),
        box('video-marks', v.cta_applied && el('span', { title: 'Посилання заклику', 'data-mark': 'cta' }, icon('chain', 14)), [...new Set(posts.map(p => p.platform))].map(p => icon(p, 14)))));
  };

  // ---------- actions: never force "Схвалити" to finish a local export when no channel exists (F01) ----------
  FW.videoActions = (v, posts, deletable) => {
    const hasChannel = FW.hasBrandChannel(v.brand_id);
    const exp = FW.exportOf(v.id);
    const doubt = posts.find(FW.unresolved); // nobody knows whether it is out: a second post waits for the answer
    const ready = v.status === 'READY' && !doubt && !v.post_held && !posts.some(p => TAKEN.has(p.status));
    const draft = FW.isDraft(v) && !v.has_video;
    const path = 'variants/' + encodeURIComponent(v.id);
    const openStudio = () => FW.studio(v.id, posts[0]?.id || v.publication_id);
    const watch = () => FW.previewVideoModal(v);
    const showSaved = () => FW.send('variants/' + encodeURIComponent(v.id) + '/show-export', {});
    const retry = () => FW.act('retry', { entity: 'variant', id: v.id, force: false }, 'Повернуто в чергу');
    const reject = async () => {
      if (await FW.confirm('Відправити у брак?', 'Відео не вийде в канали. Повернути його можна кнопкою «Повторити».', 'У брак', true)) await FW.act(path + '/reject', {}, 'Відео у браку');
    };
    const remove = async () => await FW.deleteVideo(v) && FW.refresh();
    const [name, run, glyph, title] = v.status === 'REVIEW_BUFFER' && hasChannel ? ['Схвалити', () => FW.approve(v), 'check']
      : exp?.state === 'saved' && !hasChannel ? ['Показати в папці', showSaved, 'folder', exp.file_name]
        : doubt && hasChannel ? ['Перевірити пост', () => FW.resolveDrawer(doubt), 'send', 'Чи вийшов він на каналі?']
          : STUCK.has(v.status) ? ['Повторити', retry, 'refresh']
            : ready && hasChannel ? ['Запланувати', () => FW.planVideos([v.id]), 'calendar', 'Запланувати це відео']
              : v.has_video ? ['Дивитися', watch, 'play'] : draft ? ['Продовжити', () => FW.go('videos/' + v.id), 'edit'] : ['Відкрити', openStudio];
    const icons = [v.has_video && run !== watch && FW.ib('Дивитися', 'play', watch), !draft && run !== openStudio && FW.ib('Змінити', 'edit', openStudio),
      (v.status === 'REVIEW_BUFFER' || ready) && !v.post_held && hasChannel && FW.ib('У брак', 'close', reject),
      !ready && FW.plannable(v, posts) && FW.ib('Запланувати в інший канал', 'calendar', () => FW.planVideos([v.id])), deletable && FW.ib('Видалити', 'trash', remove)].filter(Boolean);
    return [icons.length > 0 && box('video-actions', icons), btn(name, run, glyph, 'video-main', { title })];
  };
})();
