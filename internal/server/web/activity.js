'use strict';
(() => {
  const { el, box, btn, row, by, icon, data: D } = FW;
  const steps = ['Пошук кадрів', 'Сценарій', 'Озвучка', 'Монтаж'];
  function job(run) {
    const k = run?.kind || '';
    if (k.includes('Generate')) return 'Створення відео';
    if (k.includes('Scout')) return steps[0];
    if (k.includes('Кадрівка')) return 'Робота з кадрівкою';
    if (k.includes('Retry')) return 'Повторна спроба';
    if (k.includes('login')) return 'Вхід у канал';
    if (k.includes('publish')) return 'Публікація';
    if (k.includes('Метрики')) return 'Оновлення статистики';
    if (k.includes('Канали')) return 'Перевірка каналів';
    return run?.dry_run ? 'Пробний запуск' : 'Обробка черги';
  }
  const time = stamp => FW.date(stamp, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  function step(event) {
    const key = (event.stage + ' ' + event.step_label).toLowerCase();
    if (/ffmpeg|render|монтаж|рендер|validat|перевірка відео/.test(key)) return 3;
    if (/tts|озвуч|speech/.test(key)) return 2;
    if (/story|сценар|mutat|кадрівк/.test(key)) return 1;
    return /scout|shot|кадр|vision/.test(key) ? 0 : -1;
  }
  const log = (event, pipeline) => {
    const stamp = event.created_at || event.at;
    const level = pipeline ? (FW.tone(event.status) === 'bad' ? 'error' : 'pipeline') : event.level || 'info';
    const stage = step(event);
    const description = pipeline ? [
      stage >= 0 ? steps[stage] : FW.label(event.entity_type, 'Обробка'),
      FW.label(event.status, ''), event.progress_pct != null && Math.round(event.progress_pct) + '%', event.step_label
    ].filter(Boolean).join(' · ') : event.message;
    const entry = { time: time(stamp), stamp, level, title: FW.human(description), stage, event };
    FW.live.push(entry);
    if (FW.live.length > 400) FW.live.shift();
    document.querySelectorAll('.event-list').forEach(host => host.addEntry(entry));
    if (pipeline && FW.run?.running) renderRun(FW.run);
  };
  FW.eventList = compact => {
    const host = box('event-list');
    const filter = FW.select(null, [['', 'Усі події'], ['pipeline','Обробка'], ['info','Повідомлення'],
      ['warn','Застереження'], ['error','Помилки']], '', { 'aria-label': 'Тип події', onchange: () => draw() });
    let text = '';
    const search = FW.search('Пошук у журналі', value => { text = value.toLowerCase(); draw(); });
    host.addEntry = it => {
      const key = it.level === 'warning' ? 'warn' : it.level;
      if (filter.value && filter.value !== key) return;
      if (text && ![it.title, it.event.entity_id, it.event.job_id, it.event.step_label, it.event.message]
        .join(' ').toLowerCase().includes(text)) return;
      const follow = host.scrollHeight - host.scrollTop - host.clientHeight < 32;
      const title = key === 'pipeline' ? 'Обробка' : FW.label(key, 'Подія');
      const ids = FW.ids({ Запис: it.event.entity_id, Задача: it.event.job_id, Бренд: it.event.brand_id });
      host.append(box('event', el('time', { title: FW.date(it.stamp) }, it.time), FW.pill(title, FW.tone(key)),
        box('event-text', it.title, ids)));
      if (host.childElementCount > 400) host.firstElementChild.remove();
      if (follow) host.scrollTop = host.scrollHeight;
    };
    function draw() {
      host.replaceChildren();
      FW.live.forEach(host.addEntry);
      requestAnimationFrame(() => { host.scrollTop = host.scrollHeight; });
    }
    const clear = btn('Очистити вигляд', () => {
      FW.live.length = 0;
      document.querySelectorAll('.event-list').forEach(node => node.replaceChildren());
      FW.toast('Вигляд журналу очищено');
    }, 'trash', 'ghost');
    draw();
    return box(compact ? 'stack' : 'card stack', box('split', row(search, filter), clear), host);
  };
  FW.logPanel = () => {
    const detail = FW.detail('Живі події');
    detail.addEventListener('toggle', () => {
      if (detail.open && !detail.querySelector('.event-list')) detail.lastElementChild.append(FW.eventList(true));
    });
    return detail;
  };
  FW.steps = (index = -1) => box('steps', steps.map((name, i) => box(i === index ? 'current' : i < index ? 'done' : '',
    el('span', {}, i < index ? icon('check', 14) : i + 1), name)));
  let signature;
  function renderRun(run) {
    const host = by('task');
    const sequence = /Generate|Scout|Кадрівка/.test(run.kind);
    let at = /Scout/.test(run.kind) ? 0 : 1;
    const last = FW.live.findLast(it => it.stage >= 0 && Date.parse(it.stamp) >= Date.parse(run.started_at) - 999);
    if (sequence && last) at = last.stage;
    const pct = last?.event.progress_pct;
    const key = [run.started_at, run.running, at, pct].join('/');
    if (key === signature) return;
    signature = key;
    host.hidden = !run.running;
    if (!run.running) return host.replaceChildren();
    const title = row(FW.pill('У роботі', 'blue', true), el('strong', {}, job(run)),
      FW.small('Від ' + time(run.started_at)), pct != null && FW.small(Math.round(pct) + '%'));
    if (host.querySelector('details')) {
      by('task-status').replaceChildren(title);
      if (sequence) host.querySelector('.steps')?.replaceWith(FW.steps(at));
      return;
    }
    host.replaceChildren(box('card stack', el('div', { id: 'task-status' }, title), sequence && FW.steps(at), FW.logPanel()));
  }
  const closed = new Set();
  function receive(run, requested = false) {
    const before = FW.run;
    if (before?.started_at && Date.parse(run.started_at) < Date.parse(before.started_at)) return;
    if (run.running && closed.has(run.started_at)) return;
    FW.run = run;
    renderRun(run);
    if (!run.finished_at || run.running || closed.has(run.started_at)) return;
    closed.add(run.started_at);
    if (requested || before?.running || before && before.started_at !== run.started_at) {
      const failed = run.error || run.summary?.publications_failed;
      FW.toast(job(run) + (failed ? ' · ' + FW.errorText(run.error) : ' · Готово'), failed ? 'bad' : 'ok');
      FW.refresh();
      FW.refreshStudio?.();
    }
  }
  FW.track = run => {
    if (run.running && !closed.has(run.started_at)) FW.toast(job(run) + ' · Розпочато');
    receive(run, true);
  };
  FW.runSummary = run => {
    if (!run?.started_at) return FW.small('У цій сесії ще не було запусків.');
    const s = run.summary;
    return FW.stack(row(el('strong', {}, job(run)), FW.small(FW.date(run.started_at)),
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
      if (!by('connection').hidden) {
        FW.offline(false);
        FW.refresh();
        FW.diagnose?.();
      }
    };
    es.addEventListener('pipeline', e => log(JSON.parse(e.data), true));
    es.addEventListener('log', e => log(JSON.parse(e.data), false));
    es.addEventListener('run', e => receive(JSON.parse(e.data)));
    setInterval(async () => {
      if (document.hidden) return;
      try {
        const previous = D.autopilot;
        await FW.load('autopilot');
        FW.sidebar();
        if (FW.current === 'dashboard' && JSON.stringify(previous) !== JSON.stringify(D.autopilot)) FW.refresh();
        if (FW.run?.running && FW.route === 'outbox/pipeline') FW.refreshPipeline?.();
      } catch { FW.offline(true); }
    }, 5000);
  };
})();
