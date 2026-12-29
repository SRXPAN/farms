'use strict';
// Quality studio: recent checked videos, the approval rule, and the instrument panel of one QC
// report: first frame, loudness and peak scales, A/V gaps, freeze and black, length against limits.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const HINTS = { hook: 'Напис на початку', clone: 'Текст перекладу', rights: 'Дозвіл на кадри', opening_blur: 'Різкий старт', voice_gap: 'Озвучка без провалів', composition: 'Без чужих написів', donor_frame: 'Кадр донора', host: 'Ведучий у кадрі',
    voice_text: 'Голос збігається з текстом', captions: 'Титри встигають прочитати', sync: 'Сцени збігаються з голосом' };
  const NAMES = FW.QC_NAMES = { file: 'Файл', resolution: 'Кадр', duration: 'Тривалість', audio: 'Звук', opening: 'Старт', freeze: 'Зависання',
    picture: 'Чорний екран', sync: 'Синхронізація', tail: 'Фінал', subtitles: 'Субтитри' };
  const PASSED = ['Придатне', 'ok'], FAILED = ['Брак', 'bad'];
  const verdict = status => ({ PASSED, FAILED })[status] || ['Не перевірено', ''];
  const num = (v, digits = 1) => Number(v).toLocaleString('uk-UA', { minimumFractionDigits: digits, maximumFractionDigits: digits }).replace('-', '−');
  const known = v => v != null && Number.isFinite(v);
  const named = list => (list || []).map(c => ({
    label: NAMES[c.name || c.label] || c.label || FW.human(c.name), ok: c.ok, detail: c.detail
  }));

  const THRESHOLDS = [
    ['qc_black_start_sec', 'Чорний старт', 0.1, 2.0, 0.05, v => num(v, 2) + ' с'],
    ['qc_freeze_sec', 'Завмерла картинка', 0.5, 3.0, 0.1, v => num(v, 1) + ' с'],
    ['qc_lufs_min', 'Найтихіше, LUFS', -36, -12, 0.5, v => num(v, 1)],
    ['qc_lufs_max', 'Найгучніше, LUFS', -18, -3, 0.5, v => num(v, 1)],
    ['qc_av_sync_ms', 'Розбіжність звуку', 40, 400, 5, v => Math.round(v) + ' мс'],
    ['qc_dur_min_sec', 'Найкоротше', 5, 60, 1, v => Math.round(v) + ' с'],
    ['qc_dur_max_sec', 'Найдовше', 20, 180, 1, v => Math.round(v) + ' с']
  ];
  const THRESHOLD_KEYS = THRESHOLDS.map(([k]) => k);
  const u3 = { brand: '', base: null, draft: null, loading: false, saving: false, err: '' };
  const isU3Dirty = () => Boolean(u3.base && u3.draft && THRESHOLD_KEYS.some(k => Math.abs(Number(u3.draft[k]) - Number(u3.base[k])) > 1e-6));
  const thresholdError = () => !u3.draft ? ''
    : Number(u3.draft.qc_lufs_max) <= Number(u3.draft.qc_lufs_min) ? 'LUFS макс має бути > мін'
      : Number(u3.draft.qc_dur_max_sec) <= Number(u3.draft.qc_dur_min_sec) ? 'Тривалість макс має бути > мін' : '';

  async function actVariant(ctx, id, action, body, msg) {
    await FW.send(`variants/${encodeURIComponent(id)}/${action}`, body, msg);
    FW.refresh?.().catch(() => {});
    await ctx.reload();
  }

  async function checkVideo(ctx, variantId) {
    const targetId = variantId || ctx.data.selected?.variant_id || (ctx.data.items || [])[0]?.variant_id || '';
    const ticket = ctx.version;
    const res = await FW.send('studio/qc-check', { variant_id: targetId, brand_id: ctx.node.brand_id }, 'Новий замір QC');
    if (!ctx.panel.dialog.open || ticket !== ctx.version) return;
    if (res.variant_id !== ctx.data.selected?.variant_id) {
      await ctx.reload({ variant: res.variant_id });
    }
    ctx.test = { data: res, ok: res.report.checks.every(c => c.ok), checks: res.report.checks };
    ctx.redraw('output');
  }

  function openQcPlayer(item, at = 0) {
    if (!item?.variant_id) return;
    const src = item.video || ('/media/variant/' + encodeURIComponent(item.variant_id) + '/video');
    const d = FW.drawer('Перегляд відео', 'u3-qc-modal');
    const video = el('video', { class: 'u3-qc-player', controls: true, autoplay: true, playsinline: true, poster: item.cover || null, src });
    const errBox = box('stack');
    if (at > 0) video.addEventListener('loadedmetadata', () => { video.currentTime = at / 1000; }, { once: true });
    video.addEventListener('error', () => { video.hidden = true; errBox.replaceChildren(FW.callout('Відеофайл недоступний', 'bad')); });
    d.cleanup(() => { video.pause(); video.removeAttribute('src'); video.load(); });
    d.body.append(video, errBox, FW.ids(item.variant_id));
  }

  function queueActions(ctx, item) {
    // The shown video has its actions in the result column.
    if (item.status !== 'REVIEW_BUFFER' || item.variant_id === ctx.data.selected?.variant_id) return null;
    const mk = (label, action, body, msg, cls = '') =>
      FW.btn(label, () => actVariant(ctx, item.variant_id, action, body, msg), null, ('small ' + cls).trim());
    const back = !FW.postHeld(item.variant_id) && mk('На переробку', 'reject', {}, 'Відправлено на переробку', 'danger');
    if (item.qc_status === 'PASSED') return box('u3-q-actions', mk('Схвалити', 'approve', {}, 'Відео схвалено'), back);
    if (item.qc_status === 'FAILED') return box('u3-q-actions', mk('Схвалити попри брак', 'approve', { force: true }, 'Схвалено примусово'), back);
    return box('u3-q-actions', FW.btn('Перевірити знову', () => checkVideo(ctx, item.variant_id), 'refresh', 'small'));
  }

  function summaryCard(ctx, items) {
    const checked = items.filter(i => i.qc_status === 'PASSED' || i.qc_status === 'FAILED').length;
    const good = items.filter(i => i.qc_status === 'PASSED').length, bad = items.filter(i => i.qc_status === 'FAILED').length;
    const byId = new Map((FW.data.variants || []).map(v => [v.id, v])), sel = ctx.data.selected, counts = new Map();
    for (const item of items) {
      if (item.qc_status !== 'FAILED') continue;
      const rep = (item.variant_id === sel?.variant_id ? sel.report : null) || FW.json(byId.get(item.variant_id)?.qc_report, {}) || {};
      const failedChecks = (rep.checks || []).filter(c => c.ok === false);
      const list = failedChecks.length ? failedChecks.map(c => NAMES[c.name] || FW.human(c.name) || 'Помилка') : (rep.reasons || []).map(r => FW.human(r));
      for (const reason of list) if (reason) counts.set(reason, (counts.get(reason) || 0) + 1);
    }
    const top = [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 4);
    return K.group('Історія перевірок',
      K.stats(K.stat('Перевірено', checked), K.stat('Придатне', good, good ? 'ok' : ''), K.stat('Брак', bad, bad ? 'bad' : '')),
      top.length ? el('ul', { class: 'u3-qc-reasons' }, top.map(([reason, n]) =>
        el('li', {}, el('span', { class: 'ellipsis', title: reason }, reason), el('b', {}, '×' + n))))
        : K.note('Збоїв якості не виявлено', good ? 'ok' : ''));
  }

  function input(ctx) {
    const items = ctx.data.items || [];
    if (!items.length) return K.empty('Ще немає перевірок');
    const current = ctx.data.selected?.variant_id;
    const byId = new Map((FW.data.variants || []).map(v => [v.id, v]));
    return [
      summaryCard(ctx, items),
      K.group('Останні відео', el('ul', { class: 'sm-qlist' }, items.map(item => {
        const [label, tone] = verdict(item.qc_status);
        const v = byId.get(item.variant_id);
        const name = v && FW.videoName ? FW.videoName(v) : 'Відео';
        const stateText = item.status !== 'REVIEW_BUFFER' ? FW.label(item.status, '') : '';
        const metaText = [stateText, FW.when(item.updated_at)].filter(Boolean).join(' · ');
        const playBtn = FW.ib('Відтворити відео', 'play', () => openQcPlayer(item), 'small u3-qc-play');
        if (v && v.has_video === false) FW.off(playBtn, 'Файла цього відео вже немає');
        return el('li', {}, box('u3-qc-item-row',
          el('button', { type: 'button', class: 'sm-qitem', 'aria-current': item.variant_id === current ? 'true' : null, title: name,
            onclick: () => pick(ctx, item.variant_id) },
          box('sm-mini', item.cover ? el('img', { src: item.cover, alt: '', loading: 'lazy', decoding: 'async' }) : icon('film', 16)),
          box('sm-qtext', el('span', { class: 'ellipsis' }, name), box('sm-qmeta', FW.pill(label, tone), el('small', { class: 'ellipsis' }, metaText)))),
          playBtn),
        queueActions(ctx, item));
      })))
    ];
  }

  // Another video keeps an unsaved approval rule on screen.
  async function pick(ctx, id) {
    if (id === ctx.data.selected?.variant_id) return;
    const keep = ctx.dirty ? ctx.draft.auto_approve_policy : null;
    await ctx.reload({ variant: id });
    if (keep != null && ctx.node && keep !== ctx.draft.auto_approve_policy) {
      ctx.set('auto_approve_policy', keep);
      ctx.redraw('settings');
    }
  }

  async function loadU3(ctx, brandId) {
    Object.assign(u3, { brand: brandId, base: null, draft: null, loading: true, err: '' });
    ctx.cleanup(() => { if (u3.brand === brandId && !u3.saving) Object.assign(u3, { brand: '', base: null, draft: null, loading: false, err: '' }); });
    try {
      const res = await FW.get('studio/u3?brand=' + encodeURIComponent(brandId));
      if (u3.brand !== brandId || !ctx.panel.dialog.open) return;
      Object.assign(u3, { base: { ...res }, draft: { ...res }, loading: false });
      ctx.markExtraDirty?.(false);
      ctx.redraw('settings');
      ctx.redraw('output');
    } catch (err) {
      if (u3.brand !== brandId || !ctx.panel.dialog.open) return;
      Object.assign(u3, { loading: false, err: FW.errorText(err) });
      ctx.redraw('settings');
    }
  }

  async function saveU3(ctx, brandId) {
    if (!u3.base || !u3.draft || u3.saving || !isU3Dirty()) return;
    const errText = thresholdError();
    if (errText) throw Error(errText);
    const merged = { ...u3.base };
    for (const k of THRESHOLD_KEYS) merged[k] = Number(u3.draft[k]);
    for (const k of ['qc_av_sync_ms', 'qc_dur_min_sec', 'qc_dur_max_sec']) merged[k] = Math.round(merged[k]);
    u3.saving = true;
    try {
      const saved = await FW.send('studio/u3', { brand_id: brandId, settings: merged }, null, 'PUT');
      if (u3.brand !== brandId) return;
      ctx.test = null;
      u3.base = { ...merged, ...(saved || {}) };
      u3.draft = { ...u3.base };
    } finally {
      u3.saving = false;
    }
  }

  function thresholdGroup(ctx) {
    const brandId = ctx.node?.brand_id || '';
    if (!brandId) return null;
    if (!ctx._u3Save) {
      ctx._u3Save = () => saveU3(ctx, ctx.node?.brand_id || '');
      ctx._u3Reset = () => { if (u3.base) u3.draft = { ...u3.base }; };
    }
    ctx.onExtraSave?.(ctx._u3Save);
    ctx.onExtraReset?.(ctx._u3Reset);
    if (u3.brand !== brandId && !u3.saving) loadU3(ctx, brandId);
    if (u3.loading) return K.group('Межі перевірки', K.note('Завантаження…'));
    if (u3.err) return K.group('Межі перевірки', K.note(u3.err, 'bad'), FW.btn('Спробувати знову', () => loadU3(ctx, brandId), 'refresh', 'small'));
    if (!u3.draft) return null;
    const errNote = K.note('', 'bad');
    const syncErr = () => { const m = thresholdError(); errNote.textContent = m; errNote.hidden = !m; };
    syncErr();
    return K.group('Межі перевірки', ...THRESHOLDS.map(([key, label, min, max, step, format]) =>
      K.slider({ label, value: u3.draft[key], min, max, step, format, why: u3.saving && 'Зберігаємо попередню зміну', onInput: v => {
        u3.draft[key] = v; syncErr(); ctx.markExtraDirty?.(isU3Dirty());
      } })), errNote);
  }

  // Keep the control (and any pending request) when threshold sliders redraw.
  const retryRows = new WeakMap();
  function retryControl(node) {
    if (!node.brand_id) return null;
    if (retryRows.has(node)) return retryRows.get(node);
    const path = 'brands/' + encodeURIComponent(node.brand_id) + '/qc-retry';
    const host = box('ns-group');
    retryRows.set(node, host);
    async function read() {
      host.replaceChildren(K.note('Завантаження параметрів перезбірки…'));
      try {
        let { enabled } = await FW.get(path);
        const row = K.toggle('Повторювати невдале відео', enabled, async next => {
          button.disabled = true;
          try { enabled = (await FW.send(path, { enabled: next }, 'Параметри перезбірки збережено', 'PUT')).enabled; }
          catch (error) { FW.toast(FW.errorText(error), 'bad'); }
          finally { button.setAttribute('aria-checked', String(enabled)); button.disabled = false; }
        }, { hint: 'До двох разів на ролик, лише потрібну частину' });
        const button = row.querySelector('button');
        button.dataset.qcRetry = node.brand_id;
        host.replaceChildren(row);
      } catch (error) {
        host.replaceChildren(K.note(FW.errorText(error), 'bad'), FW.btn('Повторити', read, 'refresh', 'small'));
      }
    }
    read();
    return host;
  }

  function settings(ctx) {
    return [K.group('Хто схвалює відео',
      K.segmented('Хто схвалює відео', [['manual', 'Вручну', 'edit'], ['qc_pass', 'Саме, якщо все гаразд', 'bolt']], ctx.draft.auto_approve_policy,
        v => ctx.set('auto_approve_policy', v)),
      K.toggle('Також жанрові відео', ctx.draft.auto_editor, v => ctx.set('auto_editor', v),
        { hint: 'Лише коли перевірено все й зауважень немає. Публікацію це не вмикає' }),
      retryControl(ctx.node)),
    thresholdGroup(ctx)];
  }

  const meter = (opts, marks) => {
    const node = K.meter(opts);
    node.append(FW.studioMedia.ticks(marks, opts.min, opts.max));
    return node;
  };

  const gap = (label, ms, limit) => {
    const fill = el('i');
    if (known(ms)) fill.style.width = Math.min(100, Math.abs(ms) / (limit * 2) * 100) + '%';
    const tone = known(ms) ? (Math.abs(ms) <= limit ? 'ok' : 'bad') : '';
    return box('sm-gap ' + tone, box('split', el('small', {}, label), el('b', {}, known(ms) ? ms + ' мс' : '—')),
      el('span', { class: 'sm-gap-bar', title: '≤ ' + limit + ' мс' }, fill, el('b', { class: 'sm-gap-limit' })));
  };

  function duration(report) {
    const dur = report.duration_sec > 0 ? report.duration_sec : null;
    const lim = /(\d+(?:[.,]\d+)?)\s*[–-]\s*(\d+(?:[.,]\d+)?)/.exec(report.limits || '');
    if (!lim) {
      const stats = K.stats(K.stat('Тривалість', known(dur) ? num(dur) + ' с' : null));
      stats.title = report.limits || '';
      return stats;
    }
    const lo = parseFloat(lim[1].replace(',', '.')), hi = parseFloat(lim[2].replace(',', '.'));
    const max = Math.ceil(Math.max(1, hi * 1.2, known(dur) ? dur * 1.05 : 0));
    const node = meter({ label: 'Тривалість', value: dur, min: 0, max, format: v => num(v) + ' с',
      zones: [{ from: 0, to: lo, tone: 'bad' }, { from: lo, to: hi, tone: 'ok' }, { from: hi, to: max, tone: 'bad' }] },
    [[lo, lo + ' с'], [hi, hi + ' с']]);
    node.title = report.limits;
    return node;
  }

  // The six checks a viewer would notice. Their measured detail replaces a separate list of reasons.
  const LISTED = ['opening', 'picture', 'freeze', 'audio', 'sync', 'resolution', 'subtitles'];
  function checklist(m, audio, av, check, syncLimit, blackLimit, pictureOk) {
    const black = m?.opening_black_sec;
    const resOk = check('resolution')?.ok ?? (m && m.width > 0 && m.height > 0 ? m.width === 1080 && m.height === 1920 : null);
    const loudOk = check('audio')?.ok ?? (m?.has_audio === false ? false : known(audio?.peak_db) ? audio.peak_db >= -20 : null);
    const syncOk = check('sync')?.ok ?? (av && known(av.start_gap_ms) && known(av.end_gap_ms)
      ? Math.abs(av.start_gap_ms) <= syncLimit && Math.abs(av.end_gap_ms) <= syncLimit : null);
    const frozenOk = typeof m?.frozen === 'boolean' ? !m.frozen : check('freeze')?.ok;
    const blackOk = check('opening')?.ok ?? (known(black) ? black < blackLimit : null);
    const subOk = check('subtitles')?.ok ?? null;
    // The row shows the measured value; the full wording of the check stays in its tooltip.
    const ms = v => Math.round(Math.abs(v)) + ' мс';
    const items = [
      ['Чорний старт', blackOk, check('opening')?.detail, known(black) && num(black, 2) + ' с'],
      ['Чорні кадри', pictureOk, check('picture')?.detail, known(m?.black_sec) && num(m.black_sec, 2) + ' с'],
      ['Завмерла картинка', frozenOk, check('freeze')?.detail, frozenOk == null ? '' : frozenOk ? 'Без зависань' : 'Є зависання'],
      ['Гучність', loudOk, check('audio')?.detail, known(audio?.lufs) && num(audio.lufs) + ' LUFS'],
      ['Звук і картинка разом', syncOk, check('sync')?.detail,
        av && known(av.start_gap_ms) && known(av.end_gap_ms) && 'Розбіжність ' + ms(Math.max(Math.abs(av.start_gap_ms), Math.abs(av.end_gap_ms)))],
      ['Кадр 1080×1920', resOk, check('resolution')?.detail, m?.width > 0 && m.width + '×' + m.height],
      ['Субтитри', subOk, check('subtitles')?.detail]
    ];
    return el('ul', { class: 'ns-checks' }, items.map(([name, ok, detail, value]) => el('li', { class: ok === true ? 'ok' : ok === false ? 'bad' : null },
      icon(ok === true ? 'check' : ok === false ? 'alert' : 'minus', 16), el('span', {}, name),
      el('small', { class: 'ellipsis', title: detail ? FW.human(detail) : null }, value ? value : detail ? FW.human(detail) : ok == null ? 'Немає даних' : ''))));
  }

  function verdictActions(ctx, sel, qcPassed) {
    const review = sel.review, stopped = review?.decision?.state === 'stop';
    const waiting = sel.status === 'REVIEW_BUFFER', force = waiting && (sel.qc_status === 'FAILED' || stopped);
    const canApprove = !review?.stale && (force || waiting && Boolean(sel.video) && qcPassed);
    const held = FW.postHeld(sel.variant_id), canReject = !held && (sel.status === 'REVIEW_BUFFER' || sel.status === 'READY');
    const approveBtn = FW.btn(force ? 'Схвалити попри брак' : 'Схвалити',
      async () => {
        if (!await FW.approveReviewed(sel.variant_id, review, sel.qc_status === 'FAILED')) return;
        FW.refresh?.().catch(() => {});
        await ctx.reload();
      },
      'check', force ? '' : 'tonal', {
        why: canApprove ? '' : review?.stale ? 'Спершу звірте нову версію' : waiting ? 'Спочатку пройдіть перевірку QC' : 'Схвалюють відео, яке чекає перевірки. Зараз: ' + FW.label(sel.status, 'інший стан'),
        title: 'Перевести відео в чергу публікації'
      });
    const holdBtn = review?.revision && sel.status === 'READY' && !held && FW.btn('Залишити на перевірці', async () => { await FW.holdVideo(sel.variant_id); await ctx.reload(); },
      'pause', '', { title: 'Забрати схвалення: без вас відео не потрапить у розклад' });
    const rejectBtn = FW.btn('На переробку', () => actVariant(ctx, sel.variant_id, 'reject', {}, 'Відправлено на переробку'),
      'refresh', 'danger', { title: 'Відхилити поточний варіант на перезбірку',
        why: canReject ? '' : held ? 'Допис цього відео заплановано або він уже міг вийти' : 'Доступно лише до планування публікації' });
    return box('u3-qc-verdict-actions', approveBtn, holdBtn, rejectBtn, !canApprove && !canReject ? K.note(FW.label(sel.status, '')) : null);
  }

  function output(ctx) {
    const sel = ctx.data.selected;
    const t = ctx.test && !ctx.test.running ? ctx.test : null;
    const result = K.testResult({ test: t ? { ...t, checks: named(t.checks) } : ctx.test });
    if (!sel) return [result, K.empty('Немає відео', FW.btn('До монтажу', () => FW.openNodeStudio({ type: 'render', brand: ctx.node.brand_id }), 'film'))];
    const fresh = t?.data?.report && t.data.variant_id === sel.variant_id ? t.data.report : null;
    const other = t?.data?.variant_id && t.data.variant_id !== sel.variant_id
      && box('sm-other', K.note('Тест іншого відео'), FW.btn('Показати', () => pick(ctx, t.data.variant_id), null, 'small'));
    const report = fresh || sel.report || {};
    // A new measurement of this video fills the report below, so its lines are not listed twice.
    const summary = fresh ? null : result;
    const m = report.measure?.width === 0 && !report.measure?.video_sec ? null : report.measure;
    const audio = m?.has_audio === false ? null : m;
    const av = audio?.audio_sec === 0 || audio?.video_sec === 0 ? null : audio;
    const checks = report.checks || [];
    const check = name => checks.find(c => c.name === name);
    const [label, tone] = fresh ? (checks.length ? (checks.every(c => c.ok) ? PASSED : FAILED) : verdict()) : verdict(sel.qc_status);
    const limits = report.thresholds || {};
    const blackLimit = limits.qc_black_start_sec ?? 0.45;
    const syncLimit = limits.qc_av_sync_ms ?? 120;
    const lo = limits.qc_lufs_min ?? -24, hi = limits.qc_lufs_max ?? -9;

    const head = box('sm-qc-head', FW.pill(label, tone), fresh ? FW.pill('Перевірено зараз', 'blue') : el('small', {}, FW.when(report.checked_at)),
      fresh && el('small', {}, 'Без зміни черги'));
    const frame = box('sm-cover', sel.first_frame
      ? el('img', { src: sel.first_frame, alt: 'Перший кадр', title: 'Перший кадр', decoding: 'async' })
      : el('small', { title: 'Перший кадр недоступний' }, 'Кадру немає'),
      sel.video && el('button', {
        type: 'button', class: 'sm-play-over u3-qc-cover-play',
        title: 'Відтворити відео', 'aria-label': 'Відтворити відео',
        onclick: () => openQcPlayer(sel)
      }, icon('play', 20)));
    const loud = meter({ label: 'Гучність', value: audio?.lufs, min: -40, max: 0, format: v => num(v) + ' LUFS',
      zones: limits.qc_lufs_min == null ? [] : [
        { from: -40, to: lo, tone: 'bad' }, { from: lo, to: hi, tone: 'ok' }, { from: hi, to: 0, tone: 'bad' }
      ] }, limits.qc_lufs_min == null || hi - lo < 5 ? [] : [[lo, String(lo)], [hi, String(hi)]]);
    loud.title = check('audio')?.detail || 'Гучність LUFS';
    const peak = meter({ label: 'Пік', value: audio?.peak_db, min: -30, max: 0, format: v => num(v) + ' дБ',
      zones: [{ from: -30, to: -20, tone: 'bad' }, { from: -20, to: 0, tone: 'ok' }] },
    [[-30, '−30'], [-20, '−20'], [-1, '−1']]);
    const blackSec = m?.black_sec;
    const pictureOk = check('picture')?.ok ?? (known(blackSec) && report.duration_sec > 0 ? blackSec <= report.duration_sec / 4 : null);
    const failed = checks.filter(c => !c.ok && !LISTED.includes(c.name));
    const reasons = checks.every(c => c.ok) && (report.reasons || []).map(r => ({ label: FW.human(r), ok: false }));

    const hints = (report.hints || []).filter(h => h.name !== 'final'); // the answer about the content stands above
    const qcPassed = sel.qc_status === 'PASSED' && (!fresh || (checks.length > 0 && checks.every(c => c.ok)));
    return [summary, other, box('sm-qc', head, FW.finalVerdict(ctx, sel, sel.video && (at => openQcPlayer(sel, at))),
      K.group('Технічна якість', checklist(m, audio, av, check, syncLimit, blackLimit, pictureOk)),
      box('sm-qc-top', frame, box('sm-qc-meters', loud, peak)),
      K.group('Розбіжність звуку й картинки', m?.has_audio === false ? K.note('Немає звукової доріжки', 'bad')
        : box('sm-gaps', gap('Початок', av?.start_gap_ms, syncLimit), gap('Кінець', av?.end_gap_ms, report.thresholds ? syncLimit : 250))),
      duration(report),
      (failed.length > 0 || reasons?.length > 0) && K.group('Інші причини', K.checks(failed.length ? named(failed) : reasons)),
      // Advisory only: a blurry opening or a voice dropout never fails QC.
      hints.length > 0 && K.group('Підказки', K.checks(hints.map(h => ({
        label: HINTS[h.name] || h.name, ok: h.ok, detail: h.detail })))),
      verdictActions(ctx, sel, qcPassed))];
  }

  FW.registerNodeStudio('qc', { title: 'Перевірка відео', icon: 'quality', input, settings, output, update: () => {},
    valid: () => !thresholdError() });
})();
