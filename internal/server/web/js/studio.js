'use strict';
(() => {
  const { el, box, row, btn, primary, badge, callout, small, link } = FW;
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
    if (!v.has_subs) return null;
    const list = el('ul', { class: 'cues' });
    try {
      const res = await fetch('/media/variant/' + encodeURIComponent(v.id) + '/subs');
      const cues = res.ok ? parseASS(await res.text()) : [];
      if (!cues.length) return null;
      const items = cues.map(c => el('li', {
        class: c.style === 'Hook' ? 'hook-cue' : '', role: 'button', tabindex: 0,
        onkeydown: e => {
          if (e.key !== 'Enter' && e.key !== ' ') return;
          e.preventDefault();
          e.currentTarget.click();
        },
        onclick: () => {
          if (!videoEl) return;
          videoEl.currentTime = c.start + 0.01;
          videoEl.play().catch(() => {});
        }
      }, el('span', { class: 'cue-time' }, c.start.toFixed(1)), c.text));
      list.replaceChildren(...items);
      videoEl?.addEventListener('timeupdate', () => {
        const t = videoEl.currentTime;
        cues.forEach((c, i) => items[i].classList.toggle('now', c.style !== 'Hook' && t >= c.start && t < c.end));
      });
      return list;
    } catch { return null; }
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

  function channels(state, posts) {
    const content = box('stack');
    const picker = FW.select(null, posts.map(p => [p.id, FW.label(p.platform) + ' · ' + p.handle + ' · ' + FW.label(p.status)]),
      state.pubId, { 'aria-label': 'Канал публікації' });
    function render() {
      const pub = posts.find(p => p.id === picker.value) || posts[0];
      state.pubId = pub.id;
      content.replaceChildren(...[FW.lines(FW.line(pub.platform, pub.handle, [FW.postTime(pub), FW.label(pub.studio_visibility || pub.default_visibility, '')].filter(Boolean).join(' · '),
        badge(pub.status), FW.pubControl(pub, FW.refreshStudio))),
      (pub.error_code || pub.error_reason) && callout(FW.label(pub.error_code, FW.errorText(pub.error_reason)), 'bad')].filter(Boolean));
    }
    picker.addEventListener('change', render);
    render();
    return FW.section('Канали', posts.length > 1 && picker, content);
  }

  // The checks of the last QC with the numbers behind them; the studio button opens the thresholds.
  function quality(v) {
    const report = FW.json(v.qc_report, {}) || {};
    const checks = report.checks || [];
    if (!checks.length) return null;
    const m = report.measure || {};
    const facts = [report.duration_sec > 0 && FW.duration(report.duration_sec), m.lufs != null && FW.num(m.lufs) + ' LUFS',
      report.checked_at && FW.when(report.checked_at)].filter(Boolean).join(' · ');
    return FW.section(box('split', el('h3', {}, 'Якість'), btn('Докладно', () => FW.openNodeStudio({ type: 'qc', brand: v.brand_id || '' }), 'quality', 'small')),
      box('qc-chips', checks.map(c => el('span', { class: 'qc-chip', 'data-ok': String(Boolean(c.ok)), title: FW.human(c.detail) || null },
        FW.icon(c.ok ? 'check' : 'alert', 12), FW.QC_NAMES?.[c.name] || FW.human(c.name)))), facts && small(facts));
  }

  async function buildStudioContent(state) {
    const seq = ++state.seq;
    const [variants, pubs] = await Promise.all([
      FW.get('variants?preview_id=' + encodeURIComponent(state.variantId)), FW.get('publications')
    ]);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const v = (variants || []).find(item => item.id === state.variantId);
    if (!v) {
      return FW.empty('Відео не знайдено');
    }
    const posts = FW.deliveries(pubs).get(v.id) || [];
    const sc = FW.json(v.script_json, {});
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
        playerNode = box('studio-frame', box('thumb-placeholder', FW.icon('alert', 24)));
      }
    } else {
      playerNode = box('studio-frame', FW.preview(v, FW.videoName(v)));
    }
    const cues = await buildCues(v, videoEl);
    if (seq !== state.seq || !state.panel.dialog.open) return null;

    const openReview = v.has_video && btn('Текст і хвиля', async () => {
      const d = FW.drawer('Перегляд відео', 'wide vr-drawer');
      let cleanup = null;
      d.cleanup(() => cleanup?.());
      const draw = () => FW.readDrawer(d, () => FW.videoReview(v, {
        exportInfo: FW.exportOf?.(v.id), posts, hostCleanup: fn => { cleanup = fn; }, onReload: () => { cleanup?.(); return draw(); },
        onAnother: () => { d.close(); FW.go('videos/start'); }
      }));
      await draw();
    }, 'script', 'small');
    const uxTools = v.has_video ? [openReview, btn('Обкладинка', () => FW.coverStudio?.(v), 'image', 'small'),
      btn('Вигляд 9:16', () => FW.publishPreview?.(v), 'eye', 'small'), btn('Версії', () => FW.videoVersionsDrawer?.(v), 'layers', 'small')].filter(Boolean) : [];
    const actions = [v.status === 'REVIEW_BUFFER' && ['PASSED', 'FAILED'].includes(v.qc_status) && primary('Схвалити', () => FW.approve(v, FW.refreshStudio)), FW.editButton(v, ''), FW.retryButton('variant', v, FW.refreshStudio), ...uxTools].filter(Boolean);
    const caption = [sc.caption_text, Array.isArray(sc.hashtags) ? sc.hashtags.join(' ') : ''].filter(Boolean).join('\n\n');
    const problem = [v.error_code ? FW.label(v.error_code) : v.error_reason && FW.human(v.error_reason), v.qc_status === 'FAILED' && (FW.qcReasons(v).join(' · ') || 'Брак')].filter(Boolean).join(' · ');
    const ids = FW.ids(v.id, posts.find(p => p.id === state.pubId)?.id);
    return box('studio-grid', box('studio-player', playerNode), box('stack',
      row(el('h2', {}, FW.videoName(v)), !posts.length && badge(FW.videoState(v))),
      small([v.brand_name, v.duration_sec > 0 && FW.duration(v.duration_sec)].filter(Boolean).join(' · ')),
      FW.stageStrip(v, posts),
      problem && callout(problem, 'bad'),
      actions.length > 0 && row(actions),
      posts.length > 0 && channels(state, posts),
      quality(v),
      FW.passportSection?.(v),
      caption && FW.section(box('split', el('h3', {}, 'Підпис'), FW.ib('Скопіювати підпис', 'copy', () => FW.copy(caption), 'small')), box('studio-copy', caption)),
      v.resolved_offer_url && FW.section('Посилання', row(link(v.resolved_offer_url, new URL(v.resolved_offer_url).hostname), FW.ib('Скопіювати посилання', 'copy', () => FW.copy(v.resolved_offer_url), 'small'))),
      cues && FW.section('Субтитри', cues),
      ids));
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
      cues.replaceChildren(...[await buildCues(v, video)].filter(Boolean));
      video.play().catch(() => {});
    };
    if (v.has_video) frame.append(FW.btn(null, start, 'play', 'mini-play', { title: 'Відтворити', 'aria-label': 'Відтворити' }));
    if (play && v.has_video) start().catch(error => FW.toast(FW.errorText(error), 'bad'));
    return box('mini-player', frame, box('mini-info', el('strong', { class: 'clamp' }, FW.videoName(v)),
      v.qc_status === 'FAILED' ? el('small', { class: 'mini-fail' }, FW.qcReasons(v).join(' · ') || 'Брак') : badge(FW.videoState(v)),
      v.status === 'REVIEW_BUFFER' && ['PASSED', 'FAILED'].includes(v.qc_status) && primary('Схвалити', () => FW.approve(v)), FW.editButton(v, ''), btn('Студія', () => FW.studio(v.id, v.publication_id))), cues);
  };

  FW.studio = (variantId, pubId = null) => {
    if (!variantId) return;
    if (active?.panel?.dialog?.open) active.panel.close();
    const panel = FW.drawer('Відео', 'wide');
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
})();
