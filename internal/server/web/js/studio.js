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
      const body = parts.slice(9).join(',').replace(/\{[^}]*\}/g, '').replace(/\\[Nn]/g, ' ').trim();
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
        role: 'button', tabindex: 0,
        onkeydown: e => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            e.currentTarget.click();
          }
        },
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
    if (!state?.blobUrl) return;
    FW.releaseVideo(state.video, state.blobUrl);
    state.video = null;
    state.blobUrl = state.blobKey = '';
  }

  async function loadBlob(v, state, seq) {
    const key = [v.id, v.updated_at, v.video_path, v.has_video].join('|');
    if (state.blobKey === key && state.blobUrl) return state.blobUrl;
    const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/video');
    if (!res.ok) throw Error('Не вдалося завантажити відео');
    const blob = await res.blob();
    if (!state.panel.dialog.open || seq !== state.seq) return '';
    releaseBlob(state);
    state.blobUrl = URL.createObjectURL(blob);
    state.blobKey = key;
    return state.blobUrl;
  }

  function refreshBoth() {
    return Promise.all([FW.refreshStudio(), FW.refresh()]);
  }

  function channels(state, posts) {
    const content = box('stack tight');
    const picker = FW.select(null, posts.map(p => [p.id, FW.label(p.platform) + ' · ' + p.handle + ' · ' + FW.label(p.status)]),
      state.pubId, { 'aria-label': 'Канал публікації' });
    function render() {
      const pub = posts.find(p => p.id === picker.value) || posts[0];
      state.pubId = pub.id;
      const rowTitle = row(logo(pub.platform, 18), el('strong', {}, pub.handle || 'Канал'), badge(pub.status));
      const visibility = pub.studio_visibility || pub.default_visibility;
      const context = [FW.label(pub.publish_mode), FW.label(visibility, ''), FW.date(pub.scheduled_at)].filter(Boolean);
      const error = pub.error_code || pub.error_reason ?
        callout(FW.label(pub.error_code, FW.errorText(pub.error_reason)), pub.status === 'ACTION_REQUIRED' ? 'warn' : 'bad', 'alert') : null;
      const caption = pub.caption_text && FW.detail('Підпис для каналу',
        box('studio-copy', pub.caption_text), btn('Скопіювати підпис', () => FW.copy(pub.caption_text), 'copy', 'small'));
      content.replaceChildren(FW.stack(rowTitle, small(context.join(' · ')), error,
        FW.pubControl(pub, { onDone: refreshBoth }), caption, ids({ Публікація: pub.id, Канал: pub.account_id })));
    }
    picker.addEventListener('change', render);
    render();
    return box('studio-block', posts.length > 1 && FW.field('Публікації · ' + posts.length, picker), content);
  }

  async function buildStudioContent(state) {
    const seq = ++state.seq;
    const [variants, pubs] = await Promise.all([
      FW.get('variants?preview_id=' + encodeURIComponent(state.variantId)), FW.get('publications')
    ]);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const v = (variants || []).find(item => item.id === state.variantId);
    if (!v) {
      return empty('videos', 'Відео не знайдено', 'Можливо, запис було видалено або переміщено.');
    }
    const posts = FW.deliveries(pubs).get(v.id) || [];
    const sc = FW.json(v.script_json, {});
    const qcReasons = FW.qcReasons ? FW.qcReasons(v) : [];
    const idEnc = encodeURIComponent(v.id);

    let videoEl = null;
    let playerNode;
    if (v.has_video) {
      try {
        const url = await loadBlob(v, state, seq);
        if (seq !== state.seq || !state.panel.dialog.open) return null;
        if (state.video) FW.releaseVideo(state.video); // the same blob continues in a new element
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

    const actions = row(FW.editButton(v));
    if (v.status === 'READY' && !posts.length) {
      actions.append(primary('Запланувати й експортувати', FW.exportAll, 'download'));
    }
    if (v.status === 'REVIEW_BUFFER') {
      actions.append(primary('Схвалити', () => FW.approve(v, refreshBoth), 'check'));
    }
    if (['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(v.status)) {
      actions.append(btn('Повторити', async () => {
        await FW.send('retry', { entity: 'variant', id: v.id, force: false }, 'Відео повернуто в чергу');
        await FW.refreshStudio();
        FW.refresh();
      }, 'refresh'));
    } else if (v.next_retry_at) {
      const retry = FW.retryNow('variant', v, () => FW.refreshStudio());
      if (retry) actions.append(retry);
    }

    const captionText = [sc.caption_text, Array.isArray(sc.hashtags) ? sc.hashtags.join(' ') : ''].filter(Boolean).join('\n\n');
    const cuesHost = await buildCues(v, videoEl);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const publication = posts.length ? channels(state, posts) : null;
    const checks = FW.json(v.qc_report).checks || [];
    const clip = v.recipe_id !== 'topic_autopilot' && v.clip_end_ms > v.clip_start_ms &&
      'Фрагмент ' + FW.duration(v.clip_start_ms / 1000) + ' – ' + FW.duration(v.clip_end_ms / 1000);
    const rightCol = box('studio-info',
      row(!posts.length && !v.storyboard_hold && FW.badge(v.status), FW.qualityBadges(v)),
      small([v.brand_name, clip || FW.label(v.recipe_id, 'Відео'), v.duration_sec > 0 && FW.duration(v.duration_sec)].filter(Boolean).join(' · ')),
      v.qc_status === 'FAILED' && callout('Помилка перевірки якості' + (qcReasons.length ? ': ' + qcReasons.join(' · ') : ''), 'bad', 'alert'),
      (v.error_code || v.error_reason) && callout([v.error_code && FW.label(v.error_code), v.error_reason && FW.human(v.error_reason)].filter(Boolean).join(' · '), 'bad', 'alert'),
      actions.childElementCount ? actions : null,
      publication,
      box('studio-block', el('h3', {}, 'Хук'), box('studio-copy', sc.hook_text || '—')),
      box('studio-block', box('split', el('h3', {}, 'Підпис та хештеги'),
        captionText && FW.ib('Скопіювати підпис', 'copy', () => FW.copy(captionText))),
      box('studio-copy', captionText || '—')),
      cuesHost && box('studio-block', el('h3', {}, 'Субтитри · натисніть, щоб перейти до фрази'), cuesHost),
      v.resolved_offer_url && FW.detail('Партнерське посилання',
        row(el('code', { class: 'grow' }, v.resolved_offer_url),
          FW.ib('Скопіювати посилання', 'copy', () => FW.copy(v.resolved_offer_url)), link(v.resolved_offer_url, 'Відкрити'))),
      checks.length > 0 && FW.detail('Результати перевірки якості', checks.map(c => small(FW.human(c.detail)))),
      FW.ids({ Варіант: v.id, Джерело: v.source_id, Фрагмент: v.clip_id })
    );

    return box('studio-grid', leftCol, rightCol);
  }

  // The same player in the inspector: a still frame until the operator presses play.
  let held = null; // { video, url }
  FW.stopMiniPlayer = () => {
    if (held) FW.releaseVideo(held.video, held.url);
    held = null;
  };
  FW.miniPlayer = async (v, play = false) => {
    const id = encodeURIComponent(v.id);
    const frame = box('mini-frame', FW.preview(v, FW.videoName(v)));
    const cues = box('mini-cues');
    const start = async () => {
      const res = await fetch('/media/variant/' + id + '/video');
      if (!res.ok) throw Error('Не вдалося завантажити відео');
      const url = URL.createObjectURL(await res.blob());
      FW.stopMiniPlayer();
      const video = el('video', { controls: true, playsinline: true, preload: 'auto', src: url, poster: v.has_cover ? '/media/variant/' + id + '/cover' : null });
      held = { video, url };
      frame.replaceChildren(video);
      const list = await buildCues(v, video);
      if (list) cues.replaceChildren(small('Субтитри'), list);
      video.play().catch(() => {});
    };
    if (v.has_video) frame.append(FW.btn(null, start, 'play', 'mini-play', { title: 'Переглянути', 'aria-label': 'Переглянути відео' }));
    if (play && v.has_video) start().catch(error => FW.toast(FW.errorText(error), 'bad'));
    const reasons = FW.qcReasons(v);
    const info = box('mini-info', el('strong', { class: 'clamp' }, FW.videoName(v)),
      small([v.brand_name, v.duration_sec > 0 && FW.duration(v.duration_sec)].filter(Boolean).join(' · ')),
      row(badge(FW.videoState(v)), v.qc_status === 'FAILED' && badge('QC_FAILED', null, { 'data-badge': 'qc-fail' }),
        v.qc_status === 'PASSED' && badge('QC_PASSED', null, { 'data-badge': 'qc-pass' })),
      reasons.length > 0 && small(reasons.join(' · ')),
      box('mini-actions', v.status === 'REVIEW_BUFFER' && primary('Схвалити', () => FW.approve(v), 'check'),
        FW.editButton(v), btn('Студія', () => FW.studio(v.id, v.publication_id), 'videos', 'small')));
    return box('mini-player', frame, info, cues);
  };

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
    FW.readDrawer(panel, () => buildStudioContent(state));
  };

  FW.refreshStudio = async () => {
    if (!active?.panel?.dialog?.open) return;
    try {
      const node = await buildStudioContent(active);
      if (node && active?.panel?.dialog?.open) active.panel.body.replaceChildren(node);
    } catch (error) {
      FW.toast(FW.errorText(error), 'bad');
    }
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
      acts.append(btn('Черга публікацій', () => { d.close(); FW.go('videos/calendar'); }, 'calendar'));
    } else acts.append(btn('Показати на схемі', () => { d.close(); FW.openNode('import'); }, 'flow'));

    d.body.append(
      row(FW.badge(p.status), p.error_code && FW.badge(p.error_code), small(FW.date(p.updated_at))),
      p.error_reason && callout(FW.human(p.error_reason), 'bad', 'alert'),
      acts,
      FW.ids({ Сутність: FW.label(p.entity), Ідентифікатор: p.id })
    );
  };
})();
