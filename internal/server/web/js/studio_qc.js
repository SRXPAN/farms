'use strict';
// Quality studio: recent checked videos, the approval rule, and the instrument panel of one QC
// report: first frame, loudness and peak scales, A/V gaps, freeze and black, length against limits.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const NAMES = { file: 'Файл', resolution: 'Кадр', duration: 'Тривалість', audio: 'Звук', opening: 'Старт', freeze: 'Зависання',
    picture: 'Чорний екран', sync: 'Синхронізація', tail: 'Фінал', subtitles: 'Субтитри' };
  const PASSED = ['Придатне', 'ok'], FAILED = ['Брак', 'bad'];
  const verdict = status => ({ PASSED, FAILED })[status] || ['Не перевірено', ''];
  const num = (v, digits = 1) => Number(v).toLocaleString('uk-UA', { minimumFractionDigits: digits, maximumFractionDigits: digits }).replace('-', '−');
  const known = v => v != null && Number.isFinite(v);
  // Check lines with short Ukrainian names: stored reports use `name`, node tests use `label`.
  const named = list => (list || []).map(c => ({
    label: NAMES[c.name || c.label] || c.label || FW.human(c.name), ok: c.ok,
    detail: c.name === 'freeze' || c.label === 'Фриз' ? (c.ok ? 'Зависань немає' : 'Кадр завмер щонайменше на 1 с') : c.detail
  }));

  function input(ctx) {
    const items = ctx.data.items || [];
    if (!items.length) return K.empty('Ще немає перевірок');
    const current = ctx.data.selected?.variant_id;
    return K.group('Останні відео', el('ul', { class: 'sm-qlist' }, items.map(item => {
      const [label, tone] = verdict(item.qc_status);
      const v = (FW.data.variants || []).find(x => x.id === item.variant_id);
      const name = v && FW.videoName ? FW.videoName(v) : 'Відео';
      return el('li', {}, el('button', { type: 'button', class: 'sm-qitem', 'aria-current': item.variant_id === current ? 'true' : null, title: name,
        onclick: () => pick(ctx, item.variant_id) },
      box('sm-mini', item.cover ? el('img', { src: item.cover, alt: '', loading: 'lazy', decoding: 'async' }) : icon('film', 16)),
      box('sm-qtext', el('span', { class: 'ellipsis' }, name), box('sm-qmeta', FW.pill(label, tone), el('small', {}, FW.when(item.updated_at))))));
    })));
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

  function settings(ctx) {
    const items = ctx.data.items || [];
    const good = items.filter(i => i.qc_status === 'PASSED').length, bad = items.filter(i => i.qc_status === 'FAILED').length;
    return K.group('Схвалення',
      K.segmented('Схвалення', [['manual', 'Вручну', 'edit'], ['qc_pass', 'Авто після QC', 'bolt']], ctx.draft.auto_approve_policy,
        v => ctx.set('auto_approve_policy', v)),
      K.stats(K.stat('Придатне', good, good ? 'ok' : ''), K.stat('Брак', bad, bad ? 'bad' : '')));
  }

  // K.meter with ticks at their true positions.
  const meter = (opts, marks) => {
    const node = K.meter(opts);
    node.append(FW.studioMedia.ticks(marks, opts.min, opts.max));
    return node;
  };

  // An A/V gap against its limit: the bar is full at twice the limit, the tick marks the limit.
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

  function output(ctx) {
    const sel = ctx.data.selected;
    const t = ctx.test && !ctx.test.running ? ctx.test : null;
    const result = K.testResult({ test: t ? { ...t, checks: named(t.checks) } : ctx.test });
    if (!sel) return [result, K.empty('Немає відео', FW.btn('До монтажу', () => FW.openNodeStudio({ type: 'render', brand: ctx.node.brand_id }), 'film'))];
    const fresh = t?.data?.report && t.data.variant_id === sel.variant_id ? t.data.report : null;
    const other = t?.data?.variant_id && t.data.variant_id !== sel.variant_id
      && box('sm-other', K.note('Тест іншого відео'), FW.btn('Показати', () => pick(ctx, t.data.variant_id), null, 'small'));
    const report = fresh || sel.report || {};
    // An unreadable file can return a struct of zeroes before the picture and sound probes ran.
    const m = report.measure?.width === 0 && !report.measure?.video_sec ? null : report.measure;
    const audio = m?.has_audio === false ? null : m;
    const av = audio?.audio_sec === 0 || audio?.video_sec === 0 ? null : audio;
    const checks = report.checks || [];
    const check = name => checks.find(c => c.name === name);
    const [label, tone] = fresh ? (checks.length ? (checks.every(c => c.ok) ? PASSED : FAILED) : verdict()) : verdict(sel.qc_status);

    const head = box('sm-qc-head', FW.pill(label, tone), fresh ? FW.pill('Перевірено зараз', 'blue') : el('small', {}, FW.when(report.checked_at)),
      FW.btn('Перевірити', () => ctx.runTest({ variant_id: sel.variant_id }), 'refresh', 'small'));

    const black = m?.opening_black_sec;
    const blackOk = known(black) ? black < 0.45 : check('opening')?.ok;
    const frame = box('sm-cover', sel.first_frame
      ? el('img', { src: sel.first_frame, alt: 'Перший кадр', title: 'Перший кадр', decoding: 'async' })
      : el('small', { title: 'Перший кадр недоступний' }, 'Кадру немає'),
      box('sm-cover-badge', el('span', {}, el('i', { class: 'dot ' + (blackOk == null ? '' : blackOk ? 'ok' : 'bad') }), 'Чорний кадр'),
        el('b', {}, known(black) ? num(black, 2) + ' с' : '—')));
    // LUFS is a mixing target. The actual QC peak floor is −20 dB.
    const loud = meter({ label: 'Гучність', value: audio?.lufs, min: -30, max: -6, format: v => num(v) + ' LUFS',
      zones: [{ from: -30, to: -6 }] }, [[-30, '−30'], [-14, '−14'], [-6, '−6']]);
    loud.title = 'Цільова гучність −14 LUFS';
    const peak = meter({ label: 'Пік', value: audio?.peak_db, min: -30, max: 0, format: v => num(v) + ' дБ',
      zones: [{ from: -30, to: -20, tone: 'bad' }, { from: -20, to: 0, tone: 'ok' }] },
    [[-30, '−30'], [-20, '−20'], [-1, '−1']]);
    const frozenOk = typeof m?.frozen === 'boolean' ? !m.frozen : check('freeze')?.ok;
    const blackSec = m?.black_sec;
    const pictureOk = check('picture')?.ok ?? (known(blackSec) && report.duration_sec > 0 ? blackSec <= report.duration_sec / 4 : null);
    const pill = (text, ok, title) => FW.pill(text, ok == null ? '' : ok ? 'ok' : 'bad', { title: title || null });
    const failed = checks.filter(c => !c.ok);
    const reasons = !failed.length && (report.reasons || []).map(r => ({ label: FW.human(r), ok: false }));

    return [result, other, box('sm-qc', head,
      box('sm-qc-top', frame, box('sm-qc-meters', loud, peak)),
      K.group('Синхронізація A/V', m?.has_audio === false ? K.note('Немає звукової доріжки', 'bad')
        : box('sm-gaps', gap('Початок', av?.start_gap_ms, 120), gap('Кінець', av?.end_gap_ms, 250))),
      box('sm-pills',
        pill(frozenOk == null ? 'Зависання —' : frozenOk ? 'Без зависань' : 'Зависання', frozenOk, 'Нерухомий кадр від 1 с'),
        pill('Чорний екран ' + (known(blackSec) ? num(blackSec, 2) + ' с' : '—'), pictureOk, check('picture')?.detail)),
      duration(report),
      m ? (failed.length > 0 || reasons?.length > 0) && K.group('Причини', K.checks(failed.length ? named(failed) : reasons))
        : checks.length > 0 && K.group('Перевірки', K.checks(named(checks))))];
  }

  FW.registerNodeStudio('qc', { title: 'Контроль якості', icon: 'quality', input, settings, output, update: () => {} });
})();
