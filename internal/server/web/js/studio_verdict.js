'use strict';
// What the check of the finished file has found: the score, every reason with its moment in the video, what nobody
// could look at, and the versions side by side. The studio «Перевірка відео» and the last step of «Нове відео» share it.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;
  const enc = encodeURIComponent;
  const STATES = { ready: ['Готове до схвалення', 'ok'], fix: ['Потрібне виправлення', 'warn'], review: ['Перегляньте сцени', 'warn'],
    stop: ['Зупинено', 'bad'], unchecked: ['Перевірено не все', ''] };
  const LEVELS = { block: ['alert', 'bad'], must: ['alert', 'warn'], note: ['info', ''], unknown: ['minus', ''] };
  const APPROVED = { auto: 'схвалено автоматично', manual: 'схвалено вручну', force: 'схвалено попри зауваження' };
  const words = n => FW.count(n, 'бал', 'бали', 'балів');
  // «72 бали, 100 перевірено» and «72 бали із 85 перевірених» are different answers.
  const scoreOf = d => d.checked === 100 ? words(d.score) + ' зі 100' : words(d.score) + ' із ' + d.checked + ' перевірених';
  const pill = state => FW.pill(...(STATES[state] || STATES.unchecked));

  // ---------- where a reason leads ----------
  const evidence = async id => {
    const d = FW.drawer('Джерела ролика');
    await FW.readDrawer(d, async () => {
      const { passport } = await FW.get('variants/' + enc(id) + '/passport');
      return passport?.research ? FW.evidence(passport.research) : FW.empty('У цього відео немає збережених джерел');
    });
  };
  // A wrong picture is changed in the scene itself, anything about the words in the studio of the script.
  const fixScene = (v, f, changed) => {
    if (f.action === 'shot') return FW.sceneInspector({ variant: v.variant_id, scene: f.scene, changed });
    if (f.action === 'graphic') return FW.stageEditor({ variant: v.variant_id, scene: f.scene, changed });
    return FW.openNodeStudio({ type: 'script', brand: v.brand, draft: v.variant_id });
  };

  // The same gap of several scenes is one line with their numbers.
  const joined = list => {
    const by = new Map();
    for (const f of list) {
      const key = f.level === 'unknown' ? f.why : f.code + ':' + f.scene + ':' + f.at_ms, row = by.get(key) || { ...f, scenes: [] };
      if (f.scene > 0 && !row.scenes.includes(f.scene)) row.scenes.push(f.scene);
      by.set(key, row);
    }
    return [...by.values()];
  };

  const reason = (v, f, { play, changed, editable }) => {
    const [glyph, tone] = LEVELS[f.level] || LEVELS.note;
    const where = [f.scenes?.length > 1 ? 'Сцени ' + f.scenes.join(', ') : f.scene > 0 && 'Сцена ' + f.scene, f.fix].filter(Boolean).join(' · ');
    return el('li', { class: 'fv-reason ' + tone },
      f.level !== 'unknown' && play ? el('button', { type: 'button', class: 'btn small fv-time', title: 'Показати у відео', 'aria-label': 'Показати у відео ' + K.time(f.at_ms), onclick: () => play(f.at_ms) }, icon('play', 14), K.time(f.at_ms))
        : el('span', { class: 'fv-mark' }, icon(glyph, 16)),
      box('fv-text', el('strong', {}, FW.human(f.why)), where && el('small', {}, where)),
      box('fv-acts', editable && f.scene > 0 && f.level !== 'unknown' && FW.btn('Виправити сцену', () => fixScene(v, f, changed), 'edit', 'small'),
        f.criterion === 'facts' && f.level !== 'unknown' && FW.btn('Переглянути джерело', () => evidence(v.variant_id), 'chain', 'small')));
  };

  const marks = d => el('ul', { class: 'fv-marks' }, d.marks.map(m => {
    const fill = el('i');
    fill.style.width = (m.checked ? m.points / m.weight * 100 : 0) + '%';
    return el('li', { class: !m.checked ? 'unknown' : m.points === m.weight ? 'ok' : m.points * 2 < m.weight ? 'bad' : 'warn' },
      el('span', { class: 'ellipsis', title: m.title }, m.title), el('b', {}, m.checked ? m.points + ' / ' + m.weight : 'не перевірено'), el('span', { class: 'fv-bar', 'aria-hidden': 'true' }, fill));
  }));

  // What the film shares with the earlier ones of its brand. It is advice: the score never reads it.
  const series = (d, play) => {
    const s = d.series;
    if (!s) return null;
    const row = m => el('li', { class: 'fv-reason' },
      play ? el('button', { type: 'button', class: 'btn small fv-time', title: 'Показати у відео', 'aria-label': 'Показати у відео ' + K.time(m.at_ms), onclick: () => play(m.at_ms) }, icon('play', 14), K.time(m.at_ms))
        : el('span', { class: 'fv-mark' }, icon('info', 16)),
      box('fv-text', el('strong', {}, FW.human(m.what)),
        el('small', {}, `Було у «${m.with.title}», ${K.time(m.with.at_ms)}` + (m.seen > 1 ? ` · усього в ${m.seen} роликах` : '')),
        m.try && el('small', {}, 'Порада: ' + FW.human(m.try))));
    const list = items => el('ul', { class: 'fv-reasons' }, items.map(row));
    return box('fv-series', el('strong', {}, 'Порівняння з роликами бренду'),
      K.note(s.note || (s.repeats.length ? 'Це порада, на оцінку вона не впливає. Порівняно роликів: ' + s.works : 'Повторів не знайдено. Порівняно роликів: ' + s.works)),
      s.repeats.length > 0 && list(s.repeats),
      s.habits.length > 0 && FW.detail('Постійні риси бренду · ' + s.habits.length, list(s.habits)));
  };

  // ---------- versions ----------
  const compare = r => {
    const d = FW.drawer('Версії відео');
    const list = (title, items, tone) => items.length > 0 && box('fv-diff ' + tone, el('strong', {}, title), el('ul', {}, items.map(t => el('li', {}, FW.human(t)))));
    d.body.append(el('ol', { class: 'fv-versions' }, r.history.map((h, i) => el('li', {},
      box('fv-head', pill(h.state), el('strong', {}, scoreOf(h)), el('small', {}, FW.when(h.at))),
      el('small', {}, [i === 0 ? 'Поточна версія' : '', h.new_text && 'змінено текст', h.new_file ? 'новий файл' : i + 1 < r.history.length && 'той самий файл', APPROVED[h.approval]].filter(Boolean).join(' · ')),
      list('Виправлено', h.gone, 'ok'), list('З’явилося', h.added, 'warn')))),
    K.note('Тут оцінки й причини. Самі файли зберігає «Історія версій» у вікні відео, якщо копію зроблено перед перемонтажем.'));
  };

  // The montage or the check is a job of the farm: the window reads the answer when it ends.
  const recheck = async (ctx, sel) => {
    const job = await FW.send('studio/recheck', { variant_id: sel.variant_id, revision: sel.review.revision }, 'Звіряємо файл із планом');
    const off = FW.on('run', async run => {
      if (run.running || run.started_at !== job.started_at) return;
      off();
      if (run.error) FW.toast(FW.errorText(run.error), 'bad');
      if (ctx.panel.dialog.open && !ctx.dirty) await ctx.reload({ variant: sel.variant_id });
    });
    ctx.cleanup(off);
  };

  const usage = u => u.calls === 0 && !u.cache_hits ? 'Викликів ШІ не записано' : [FW.count(u.calls, 'виклик ШІ', 'виклики ШІ', 'викликів ШІ'), u.local > 0 && 'локальних ' + u.local,
    u.cache_hits > 0 && 'з кешу ' + u.cache_hits, u.cost_micro == null ? 'вартість невідома' : u.cost_micro === 0 ? 'без оплати' : FW.money(u.cost_micro / 1e6)].filter(Boolean).join(' · ');
  const attempts = r => r.repairs.length > 0 && FW.detail('Автоматичні виправлення · ' + r.repairs.length + ' з 2', el('ul', { class: 'fv-repairs' },
    r.repairs.map(x => el('li', {}, FW.human(x.failed ? 'Монтаж не вдався: ' + x.failed : (x.reasons || []).join('. ') || 'Технічне виправлення')))));

  // The button waits while the farm works and comes back by itself.
  const follow = (ctx, button) => {
    const show = run => {
      button.title = 'Нічого не монтується й не озвучується';
      FW.off(button, run?.running ? 'Програма зараз працює' : '');
    };
    const off = FW.on('run', run => (ctx.panel.dialog.contains(button) ? show(run) : off()));
    ctx.cleanup(off);
    show(FW.run);
  };

  // sel is the chosen video of the studio with its review; play opens the player at a moment.
  FW.finalVerdict = (ctx, sel, play) => {
    const r = sel.review;
    if (!r) return null;
    const waiting = ['REVIEW_BUFFER', 'READY'].includes(sel.status) && Boolean(r.revision);
    const again = waiting && r.story && FW.btn(r.decision ? 'Звірити знову' : 'Звірити з планом', () => recheck(ctx, sel), 'refresh', 'small');
    if (again) follow(ctx, again);
    if (!r.decision) return r.story ? K.group('Зміст ролика', K.note('Готовий файл ще не звірено з текстом, джерелами й кадрами'), box('fv-tools', again)) : null;
    const d = r.decision, v = { variant_id: sel.variant_id, brand: ctx.node.brand_id };
    const changed = () => ctx.reload({ variant: sel.variant_id });
    const line = f => reason(v, f, { play, changed, editable: waiting });
    const known = d.findings.filter(f => f.level !== 'unknown'), unknown = joined(d.findings.filter(f => f.level === 'unknown'));
    return K.group('Зміст ролика',
      box('fv-head', pill(d.state), el('strong', {}, scoreOf(d)), el('small', {}, [FW.when(r.at), APPROVED[r.approval]].filter(Boolean).join(' · '))),
      r.stale && FW.callout(r.stale + '. Оцінка стосується попередньої версії', 'warn'),
      known.length > 0 ? el('ul', { class: 'fv-reasons' }, known.map(line)) : K.note('Зауважень до змісту немає', unknown.length ? '' : 'ok'),
      unknown.length > 0 && box('fv-unknown', el('strong', {}, 'Не перевірялось автоматично'), el('ul', { class: 'fv-reasons' }, unknown.map(line))),
      marks(d), attempts(r), series(d, play),
      box('fv-tools', again, FW.btn('Вигляд 9:16', () => FW.publishPreview?.({ id: sel.variant_id, has_video: Boolean(sel.video), brand_name: ctx.node.brand_name || '' }), 'eye', 'small'),
        !known.some(f => f.criterion === 'facts') && FW.btn('Переглянути джерело', () => evidence(sel.variant_id), 'chain', 'small'),
        r.history.length > 1 && FW.btn('Порівняти версії', () => compare(r), 'layers', 'small')),
      K.note([d.critic ? 'Рецензент: ' + d.critic : 'Рецензент не відповів', usage(r.usage)].join(' · ')));
  };

  // The short answer next to the finished video: the state, the worst reasons and the way to the details.
  FW.verdictBrief = (v, play) => {
    const host = el('div', { class: 'fv-brief', 'aria-live': 'polite' });
    host.ready = FW.get('variants/' + enc(v.id) + '/review').then(r => {
      if (!r.decision && !r.story) return null;
      const d = r.decision, all = () => FW.btn('Усі подробиці', () => FW.openNodeStudio({ type: 'qc', brand: v.brand_id, variant: v.id }), 'quality', 'small');
      host.replaceChildren(...(d ? [box('fv-head', pill(d.state), el('strong', {}, scoreOf(d))), r.stale && K.note(r.stale, 'warn'),
        d.findings.length > 0 && el('ul', { class: 'fv-reasons' }, joined(d.findings).slice(0, 3).map(f => reason({ variant_id: v.id, brand: v.brand_id }, f, { play }))), all()]
        : [K.note('Готовий файл ще не звірено з планом'), all()]).filter(Boolean));
      return r;
    }).catch(() => null);
    return host;
  };

  // A page may show an older check: the farm compares the number and refuses, so nothing is approved unseen.
  FW.approveReviewed = async (id, review, failed = false) => {
    const stopped = review?.decision?.state === 'stop', force = failed || stopped;
    if (stopped && !await FW.confirm('Схвалити зупинене відео?', review.decision.findings[0]?.why || 'Контроль зупинив це відео.', 'Схвалити попри зауваження', true)) return false;
    await FW.send('variants/' + enc(id) + '/approve', { ...(force && { force: true }), ...(review?.id && { seen: review.id }) }, force ? 'Схвалено попри зауваження' : 'Відео схвалено');
    return true;
  };
  FW.holdVideo = id => FW.send('variants/' + enc(id) + '/hold', {}, 'Відео лишилося на перевірці');
})();
