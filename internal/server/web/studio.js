'use strict';
(() => {
  const { el, box, row, stack, btn, primary, badge, callout, empty, small, logo, link, ids } = FW;
  let active = null;

  function parseASS(text) {
    const toSec = t => {
      const [h, m, s] = String(t || '0:0:0').split(':');
      return (+h || 0) * 3600 + (+m || 0) * 60 + (parseFloat(s) || 0);
    };
    return String(text || '').split(/\r?\n/).filter(l => l.startsWith('Dialogue:')).map(line => {
      const parts = line.slice(9).split(',');
      const body = parts.slice(9).join(',').replace(/\{[^}]*\}/g, '').trim();
      return { start: toSec(parts[1]?.trim()), end: toSec(parts[2]?.trim()), style: (parts[3] || '').trim(), text: body };
    }).filter(c => c.text).sort((a, b) => a.start - b.start);
  }

  async function buildCues(v, videoEl) {
    const list = el('ul', { class: 'cues' });
    if (!v.has_subs) return null;
    try {
      const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/subs');
      if (!res.ok) throw Error('Субтитри недоступні');
      const cues = parseASS(await res.text());
      if (!cues.length) {
        list.append(el('li', {}, small('Субтитри порожні')));
        return list;
      }
      const items = cues.map(c => el('li', {
        class: c.style === 'Hook' ? 'hook-cue' : '',
        onclick: () => {
          if (!videoEl) return;
          videoEl.currentTime = c.start + 0.01;
          videoEl.play().catch(() => {});
        }
      }, el('span', { class: 'cue-time' }, c.start.toFixed(1) + '–' + c.end.toFixed(1)),
      el('span', {}, (c.style === 'Hook' ? 'Хук: ' : '') + c.text)));
      list.replaceChildren(...items);
      if (videoEl) {
        videoEl.addEventListener('timeupdate', () => {
          const t = videoEl.currentTime;
          cues.forEach((c, i) => items[i].classList.toggle('now', c.style !== 'Hook' && t >= c.start && t < c.end));
        });
      }
    } catch {
      list.replaceChildren(el('li', {}, small('Субтитри для цього відео недоступні')));
    }
    return list;
  }

  function releaseBlob(state) {
    state?.video?.pause();
    const oldUrl = state?.blobUrl;
    if (oldUrl) {
      state.blobUrl = '';
      state.blobKey = '';
      setTimeout(() => URL.revokeObjectURL(oldUrl), 100);
    }
  }

  async function loadBlob(v, state) {
    const key = [v.id, v.updated_at, v.video_path, v.has_video].join('|');
    if (state.blobKey === key && state.blobUrl) return state.blobUrl;
    const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video');
    if (!res.ok) throw Error('Не вдалося завантажити відео');
    const blob = await res.blob();
    if (!state.panel.dialog.open) return '';
    releaseBlob(state);
    state.blobUrl = URL.createObjectURL(blob);
    state.blobKey = key;
    return state.blobUrl;
  }

  async function buildStudioContent(state) {
    const seq = ++state.seq;
    const [variants, pubs] = await Promise.all([FW.get('variants'), FW.get('publications')]);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const v = (variants || []).find(item => item.id === state.variantId);
    if (!v) {
      return empty('videos', 'Відео не знайдено', 'Можливо, запис було видалено або переміщено.');
    }
    const pub = (pubs || []).find(p => state.pubId ? p.id === state.pubId : p.id === v.publication_id) || null;
    const sc = FW.json(v.script_json, {});
    const qcReasons = FW.qcReasons ? FW.qcReasons(v) : [];
    const idEnc = encodeURIComponent(v.id);

    let videoEl = null;
    let playerNode;
    if (v.has_video) {
      try {
        const url = await loadBlob(v, state);
        if (seq !== state.seq || !state.panel.dialog.open) return null;
        videoEl = el('video', {
          class: 'studio-video', controls: true, preload: 'auto', playsinline: true,
          src: url, poster: v.has_cover ? '/media/variant/' + idEnc + '/cover' : null
        });
        state.video = videoEl;
        playerNode = box('studio-frame', videoEl);
      } catch {
        playerNode = box('studio-frame', box('thumb-placeholder', FW.icon('alert', 28), small('Відео тимчасово недоступне')));
      }
    } else if (v.has_cover) {
      playerNode = box('studio-frame', el('img', { class: 'studio-video', src: '/media/variant/' + idEnc + '/cover', alt: FW.videoName(v) }));
    } else {
      playerNode = box('studio-frame', box('thumb-placeholder', FW.icon('film', 30), small('Прев’ю відео ще не створено')));
    }

    const leftCol = box('studio-player', playerNode,
      !v.has_video && small(v.has_cover ? 'Відео ще не змонтовано — показано обкладинку.' : 'Запустіть рендер, щоб з’явилося прев’ю.'));

    const actions = row(FW.editButton?.(v));
    if (v.status === 'REVIEW_BUFFER') {
      actions.append(primary('Схвалити', () => FW.approve(v, () => FW.refreshStudio()), 'check'));
    }
    if (['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(v.status)) {
      actions.append(btn('Повторити', async () => {
        await FW.send('retry', { entity: 'variant', id: v.id, force: false }, 'Відео повернуто в чергу');
        await FW.refreshStudio();
        FW.refresh();
      }, 'refresh'));
    } else if (v.next_retry_at) {
      actions.append(btn('Повторити зараз', async () => {
        await FW.send('retry-now', { entity: 'variant', id: v.id }, 'Запущено повторну обробку');
        await FW.refreshStudio();
        FW.refresh();
      }, 'play'));
    }

    const captionText = [sc.caption_text, Array.isArray(sc.hashtags) ? sc.hashtags.join(' ') : ''].filter(Boolean).join('\n\n');
    const cuesHost = await buildCues(v, videoEl);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const pubBlock = pub ? box('studio-block',
      box('split',
        row(logo(pub.platform, 20), el('strong', {}, pub.handle || 'Канал'), FW.badge(pub.status)),
        small(FW.date(pub.scheduled_at))),
      small('Видимість: ' + FW.label(pub.studio_visibility || pub.default_visibility, 'Не задана') +
        (pub.publish_mode ? ' · ' + FW.label(pub.publish_mode) : '')),
      (pub.error_code || pub.error_reason) && callout(
        [pub.error_code && FW.label(pub.error_code), pub.error_reason && FW.human(pub.error_reason)].filter(Boolean).join(' · '),
        pub.status === 'ACTION_REQUIRED' ? 'warn' : 'bad', 'alert'),
      FW.pubControl?.(pub, { onDone: async () => { await FW.refreshStudio(); FW.refresh(); } })
    ) : (v.status === 'READY'
      ? callout('Відео схвалене. Натисніть «Запланувати й експортувати» на панелі розділу.', 'blue', 'info')
      : null);

    const rightCol = box('studio-info',
      row(FW.badge(v.status), FW.qualityBadges?.(v)),
      small([v.brand_name, FW.label(v.recipe_id, 'Відео'), v.duration_sec > 0 && FW.duration(v.duration_sec)].filter(Boolean).join(' · ')),
      v.qc_status === 'FAILED' && callout('Помилка перевірки якості' + (qcReasons.length ? ': ' + qcReasons.join(' · ') : ''), 'bad', 'alert'),
      (v.error_code || v.error_reason) && callout([v.error_code && FW.label(v.error_code), v.error_reason && FW.human(v.error_reason)].filter(Boolean).join(' · '), 'bad', 'alert'),
      actions.childElementCount ? actions : null,
      box('studio-block', el('h3', {}, 'Хук'), box('studio-copy', sc.hook_text || '—')),
      box('studio-block', el('h3', {}, 'Підпис та хештеги'), box('studio-copy', captionText || '—')),
      v.resolved_offer_url && box('studio-block',
        box('split', el('h3', {}, 'Партнерське посилання'),
          row(btn('Копіювати', () => FW.copy(v.resolved_offer_url), 'copy', 'small ghost'),
            link(v.resolved_offer_url, 'Відкрити'))),
        el('code', {}, v.resolved_offer_url)),
      cuesHost && box('studio-block', el('h3', {}, 'Субтитри (натисніть для переходу)'), cuesHost),
      pubBlock,
      FW.ids({ Варіант: v.id, Публікація: pub?.id || v.publication_id, Джерело: v.source_id, Фрагмент: v.clip_id })
    );

    return box('studio-grid', leftCol, rightCol);
  }

  FW.studio = (variantId, pubId = null) => {
    if (!variantId) return;
    if (active?.panel?.dialog?.open) active.panel.close();
    const panel = FW.drawer('Студія відео', 'wide studio-wide');
    const state = { panel, variantId, pubId, blobUrl: '', blobKey: '', video: null, seq: 0 };
    active = state;
    panel.cleanup(() => {
      releaseBlob(state);
      state.video = null;
      if (active === state) active = null;
    });
    FW.readDrawer(panel, async () => (await buildStudioContent(state)) || stack());
  };

  FW.refreshStudio = async () => {
    if (!active?.panel?.dialog?.open) return;
    try {
      const node = await buildStudioContent(active);
      if (node && active?.panel?.dialog?.open) active.panel.body.replaceChildren(node);
    } catch { /* handled on manual reopen */ }
  };

  FW.problem = p => {
    if (!p) return;
    const d = FW.drawer(FW.label(p.entity) + ' · ' + FW.label(p.status), 'compact');
    const canRetry = ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(p.status);
    const acts = row();

    if (canRetry) {
      acts.append(primary('Повторити', async () => {
        await FW.send('retry', { entity: p.entity, id: p.id, force: false }, 'Задачу повернуто в чергу');
        d.close();
        FW.refresh();
      }, 'refresh'));
    }
    if (p.next_retry_at && !canRetry) {
      acts.append(primary('Повторити зараз', async () => {
        await FW.send('retry-now', { entity: p.entity, id: p.id }, 'Запущено повторну обробку');
        d.close();
        FW.refresh();
      }, 'play'));
    }
    if (p.entity === 'variant') {
      acts.append(btn('Відкрити студію', () => { d.close(); FW.studio(p.id); }, 'videos'));
    } else if (p.entity === 'publication') {
      acts.append(btn('Черга публікацій', () => { d.close(); FW.go('outbox/calendar'); }, 'calendar'));
    }
    acts.append(btn('Усі відео', () => { d.close(); FW.go('outbox'); }, 'arrow', 'ghost'));
    acts.append(btn('Джерела та процес', () => { d.close(); FW.go('outbox/pipeline'); }, 'sliders', 'ghost'));

    d.body.append(
      row(FW.badge(p.status), p.error_code && FW.badge(p.error_code), small(FW.date(p.updated_at))),
      p.error_reason && callout(FW.human(p.error_reason), 'bad', 'alert'),
      acts,
      FW.ids({ Сутність: FW.label(p.entity), Ідентифікатор: p.id })
    );
  };
})();
