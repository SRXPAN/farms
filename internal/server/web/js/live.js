'use strict';
// The SSE stream: run state, adapter progress and the operator journal.
(() => {
  const { el, box, btn, row, by, data: D } = FW;
  FW.job = run => {
    const k = run?.kind || '';
    if (k.includes('Generate')) return 'Створення відео';
    if (k.includes('Scout')) return 'Пошук кадрів';
    if (k.includes('Кадрівка')) return 'Робота з кадрівкою';
    if (k.includes('Retry')) return 'Повторна спроба';
    if (k.includes('login')) return 'Вхід у канал';
    if (k.includes('publish')) return 'Публікація';
    if (k.includes('Метрики')) return 'Оновлення статистики';
    if (k.includes('Канали')) return 'Перевірка каналів';
    return run?.dry_run ? 'Пробний запуск' : 'Обробка черги';
  };
  const time = stamp => FW.date(stamp, { hour: '2-digit', minute: '2-digit', second: '2-digit' });

  function log(event, pipeline) {
    const stamp = event.created_at || event.at;
    if (!pipeline && event.level === 'error' && /^backup:/i.test(event.message)) {
      D.backupFailed = stamp;
      FW.emit('health');
    }
    const level = pipeline ? (FW.tone(event.status) === 'bad' ? 'error' : 'pipeline') : event.level || 'info';
    const stage = pipeline ? FW.stageOf(event) : null;
    const description = pipeline ? [
      FW.STAGES[stage] || FW.label(event.entity_type, 'Обробка'),
      FW.label(event.status, ''), event.progress_pct != null && Math.round(event.progress_pct) + '%', event.step_label
    ].filter(Boolean).join(' · ') : event.message;
    const entry = { time: time(stamp), stamp, level, title: FW.human(description), stage, pipeline, event };
    FW.live.push(entry);
    if (FW.live.length > 400) FW.live.shift();
    document.querySelectorAll('.event-list').forEach(host => host.addEntry(entry));
    FW.emit('event', entry);
  }

  // match narrows the journal to one node of the canvas.
  FW.eventList = ({ compact = false, match = null, empty = 'Подій ще немає.' } = {}) => {
    const host = box('event-list' + (compact ? ' compact' : ''));
    const filter = FW.select(null, [['', 'Усі події'], ['pipeline', 'Обробка'], ['info', 'Повідомлення'],
      ['warn', 'Застереження'], ['error', 'Помилки']], '', { 'aria-label': 'Тип події', onchange: () => draw() });
    let text = '';
    const search = FW.search('Пошук у журналі', value => { text = value.toLowerCase(); draw(); });
    const limit = compact ? 60 : 400;
    host.addEntry = it => {
      const key = it.level === 'warning' ? 'warn' : it.level;
      if (match && !match(it)) return;
      if (filter.value && filter.value !== key) return;
      if (text && ![it.title, it.event.entity_id, it.event.job_id, it.event.step_label, it.event.message]
        .join(' ').toLowerCase().includes(text)) return;
      host.querySelector('.event-empty')?.remove();
      const follow = host.scrollHeight - host.scrollTop - host.clientHeight < 32;
      const title = key === 'pipeline' ? 'Обробка' : FW.label(key, 'Подія');
      const ids = compact ? null : FW.ids({ Запис: it.event.entity_id, Задача: it.event.job_id, Бренд: it.event.brand_id });
      host.append(box('event ' + FW.tone(key), el('time', { title: FW.date(it.stamp) }, it.time),
        compact ? el('i', { class: 'dot', title }) : FW.pill(title, FW.tone(key)), box('event-text', it.title, ids)));
      if (host.childElementCount > limit) host.firstElementChild.remove();
      if (follow) host.scrollTop = host.scrollHeight;
    };
    function draw() {
      host.replaceChildren(el('small', { class: 'event-empty' }, empty));
      FW.live.forEach(host.addEntry);
      requestAnimationFrame(() => { host.scrollTop = host.scrollHeight; });
    }
    draw();
    if (compact) return host;
    const clear = btn('Очистити вигляд', () => {
      FW.live.length = 0;
      document.querySelectorAll('.event-list').forEach(node => node.replaceChildren());
      FW.toast('Вигляд журналу очищено');
    }, 'trash', 'ghost');
    return box('card stack', box('split', row(search, filter), clear), host);
  };

  // The floating chip keeps the current job visible in every mode.
  FW.renderTask = () => {
    const chip = by('task');
    const run = FW.run;
    chip.hidden = !run?.running || FW.mode === 'canvas' && FW.selected != null;
    if (chip.hidden) return;
    const at = FW.activity().find(a => FW.STAGES[a.key]);
    const note = at && [FW.STAGES[at.key], at.pct != null && Math.round(at.pct) + '%'].filter(Boolean).join(' · ');
    chip.replaceChildren(el('i', { class: 'dot pulse blue' }), el('strong', {}, FW.job(run)),
      FW.small(note || 'від ' + time(run.started_at)));
    chip.onclick = () => FW.openNode(at?.key || 'import');
  };

  const closed = new Set();
  function receive(run, requested = false) {
    const before = FW.run;
    if (before?.started_at && Date.parse(run.started_at) < Date.parse(before.started_at)) return;
    if (run.running && closed.has(run.started_at)) return;
    FW.run = run;
    if (before?.running !== run.running || before?.started_at !== run.started_at) FW.emit('run', run);
    FW.renderTask();
    if (!run.finished_at || run.running || closed.has(run.started_at)) return;
    closed.add(run.started_at);
    if (closed.size > 64) closed.delete(closed.values().next().value);
    if (requested || before?.running || before && before.started_at !== run.started_at) {
      const failed = run.error || run.summary?.publications_failed;
      FW.toast(FW.job(run) + (failed ? ' · ' + FW.errorText(run.error) : ' · Готово'), failed ? 'bad' : 'ok');
      FW.backgroundRefresh();
      FW.refreshStudio?.();
    }
  }
  FW.track = (run, announce) => {
    if (announce && run.running && !closed.has(run.started_at)) FW.toast(FW.job(run) + ' · Розпочато');
    receive(run, true);
  };
  FW.runSummary = run => {
    if (!run?.started_at) return FW.small('У цій сесії ще не було запусків.');
    const s = run.summary;
    return FW.stack(row(el('strong', {}, FW.job(run)), FW.small(FW.date(run.started_at)),
      FW.pill(run.running ? 'Триває' : run.error ? 'Помилка' : 'Завершено', run.running ? 'blue' : run.error ? 'bad' : 'ok')),
    run.error && FW.callout(FW.errorText(run.error), 'bad', 'alert'),
    s ? FW.values({ Джерела: s.sources_processed, Фрагменти: s.clips_ready, Відео: s.variants_rendered,
      Експортовано: s.publications_exported, 'Збої публікації': s.publications_failed })
      : run.message && FW.small(FW.human(run.message)),
    s?.warnings?.length && FW.detail('Застереження', s.warnings.map(w => FW.small(FW.human(w)))) || null);
  };

  FW.offline = down => {
    const state = by('connection');
    state.hidden = !down;
    if (down) state.replaceChildren(FW.callout('Зв’язок із фермою перервано. Відновлюємо з’єднання…', 'warn', 'alert'));
  };
  FW.connect = () => {
    const es = new EventSource('/api/events/stream');
    es.onerror = () => FW.offline(true);
    es.onopen = () => {
      if (by('connection').hidden) return;
      FW.offline(false);
      FW.backgroundRefresh();
      FW.diagnose?.();
    };
    es.addEventListener('pipeline', e => log(JSON.parse(e.data), true));
    es.addEventListener('log', e => log(JSON.parse(e.data), false));
    es.addEventListener('run', e => receive(JSON.parse(e.data)));
    let polling = false;
    setInterval(async () => {
      if (document.hidden || polling) return;
      polling = true;
      try {
        await FW.load('autopilot');
        if (es.readyState === EventSource.OPEN) FW.offline(false);
        FW.emit('health');
        FW.emit('tick');
      } catch { FW.offline(true); }
      finally { polling = false; }
    }, 5000);
  };
})();
