'use strict';
// The SSE stream: run state, adapter progress and the operator journal.
(() => {
  const { el, box, by, data: D } = FW;
  FW.job = run => {
    const k = run?.kind || '';
    if (k.includes('Draft')) return 'Текст відео';
    if (/Generate|Make/.test(k)) return 'Створення відео';
    if (k.includes('Scout')) return 'Пошук кадрів';
    if (k.includes('Кадрівка')) return 'Монтаж відео';
    if (k.includes('Retry')) return 'Повторна спроба';
    if (k.includes('login')) return 'Вхід у канал';
    if (k.includes('publish')) return 'Публікація';
    if (k.includes('Метрики')) return 'Оновлення метрик';
    if (k.includes('Канали')) return 'Перевірка каналів';
    if (k === 'Джерела') return 'Оновлення джерел';
    return run?.dry_run ? 'Пробний запуск' : 'Обробка черги';
  };
  // Messages of the core keep their identifiers for matching, the journal shows plain words.
  const PLAIN = [
    [/^Створено акаунт .*\(\w+ (.+)\)$/, 'Канал додано · $1'], [/^Створено бренд .*/, 'Бренд додано'], [/^Створено тему («.+»).*/, 'Тему додано · $1'],
    [/^Замінено кадр сцени (\d+) .*/, 'Замінено кадр сцени $1'], [/^Оновлено права на джерело кадрів.*/, 'Оновлено права на кадри'],
    [/^Варіант .* схвалено.*/, 'Відео схвалено'], [/^Публікацію .* підтверджено.*/, 'Публікацію підтверджено'], [/^Retry \S+ -> .*/, 'Повернуто в чергу'],
    [/^Export to Outbox: експортовано (\d+), з помилкою (\d+)/, 'Експортовано · $1, помилок · $2'], [/^ADB scan: оновлено пристроїв \((\d+)\)/, 'Телефонів · $1'],
    [/^UI Dump збережено.*/, 'Знімок збережено'], [/^Оновлено пристрій (.+) \(\w+\)$/, 'Телефон змінено · $1'], [/^Workbench запущено.*/, 'Ферму запущено'],
    [/^Оновлено параметри інтеграції \((.+)\)$/, (_, name) => 'Змінено ключі · ' + FW.sys.label(name)], [/^БД відновлено зі знімка .*/, 'Базу відновлено з копії'],
    [/^Тест LLM .* OK: .*/, 'Модель відповідає'], [/^Тест LLM .* не пройдено: /, 'Модель не відповідає: ']
  ];
  const JOB = /^(Run|Dry-Run|Camoufox · \S+|Метрики|Канали|Джерела|Кадрівка|Retry now|Scout|Generate|Make|Draft)(?: .*?)?( запущено$|: | завершився з помилкою: )/;
  const plain = message => {
    const job = JOB.exec(message);
    if (job) {
      const name = [FW.job({ kind: job[1], dry_run: job[1] === 'Dry-Run' }), /«.+?»/.exec(job[0])?.[0]].filter(Boolean).join(' ');
      return name + ' · ' + (job[2].includes('запущено') ? 'Розпочато' : (job[2] === ': ' ? '' : 'Помилка: ') + message.slice(job[0].length));
    }
    const rule = PLAIN.find(([pattern]) => pattern.test(message));
    return rule ? message.replace(...rule) : message;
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
    ].filter(Boolean).join(' · ') : plain(event.message);
    const entry = { time: time(stamp), stamp, level, title: FW.human(description), stage, pipeline, event };
    FW.live.push(entry);
    if (FW.live.length > 400) FW.live.shift();
    document.querySelectorAll('.event-list').forEach(host => host.addEntry(entry));
    FW.emit('event', entry);
  }

  // match narrows the journal to one node of the canvas.
  FW.eventList = ({ compact = false, match = null } = {}) => {
    const host = box('event-list' + (compact ? ' compact' : ''));
    const filter = FW.select(null, [['', 'Усі події'], ['pipeline', 'Обробка'], ['info', 'Повідомлення'],
      ['warn', 'Застереження'], ['error', 'Помилки']], '', { 'aria-label': 'Тип події', onchange: () => draw() });
    let text = '';
    const search = FW.search('Пошук', value => { text = value.toLowerCase(); draw(); });
    const limit = compact ? 60 : 400;
    const tone = it => FW.tone(it.level === 'warning' ? 'warn' : it.level);
    const row = it => box('event ' + tone(it), el('time', { title: FW.date(it.stamp) }, it.time), el('i', { class: 'dot ' + tone(it) }), el('span', {}, it.title));
    const shown = it => {
      if (match && !match(it)) return false;
      if (filter.value && filter.value !== (it.level === 'warning' ? 'warn' : it.level)) return false;
      return !text || [it.title, it.event.entity_id, it.event.job_id, it.event.step_label, it.event.message]
        .join(' ').toLowerCase().includes(text);
    };
    host.addEntry = it => {
      if (!shown(it)) return;
      const follow = host.scrollHeight - host.scrollTop - host.clientHeight < 32;
      host.append(row(it));
      if (host.childElementCount > limit) host.firstElementChild.remove();
      if (follow) host.scrollTop = host.scrollHeight;
    };
    // One insertion: measuring the scroll position after every row would reflow the list hundreds of times.
    function draw() {
      host.replaceChildren(...FW.live.filter(shown).slice(-limit).map(row));
      requestAnimationFrame(() => { host.scrollTop = host.scrollHeight; });
    }
    draw();
    return compact ? host : { filters: [search, filter], list: host };
  };

  // The floating chip keeps the current job visible in every mode.
  FW.renderTask = () => {
    const chip = by('task');
    const run = FW.run;
    chip.hidden = !run?.running || FW.makerOpen() || FW.mode === 'canvas' && FW.selected != null;
    if (chip.hidden) return;
    const at = FW.activity().find(a => FW.STAGES[a.key]);
    const note = at && [FW.STAGES[at.key], at.pct != null && Math.round(at.pct) + '%'].filter(Boolean).join(' · ');
    chip.replaceChildren(el('i', { class: 'dot pulse blue' }), FW.job(run), note && FW.small(note));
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
      const reason = /^Draft/.test(run.kind) ? FW.scriptStudio.reason : FW.errorText;
      FW.toast(FW.job(run) + (failed ? ' · ' + reason(run.error) : run.stopped ? ' · Зупинено' : ' · Готово'), failed ? 'bad' : 'ok');
      FW.backgroundRefresh();
      FW.refreshStudio?.();
    }
  }
  FW.track = (run, announce) => {
    if (announce && run.running && !closed.has(run.started_at)) FW.toast(FW.job(run) + ' · Розпочато');
    receive(run, true);
  };
  FW.runSummary = run => {
    if (!run?.started_at) return null;
    const warnings = run.summary?.warnings || [];
    return FW.stack(FW.lines(FW.line(null, FW.job(run), [FW.when(run.started_at), run.message && FW.human(run.message)].filter(Boolean).join(' · '),
      FW.pill(run.running ? 'Працює' : run.error ? 'Помилка' : 'Готово', run.running ? 'blue' : run.error ? 'bad' : 'ok'))),
    run.error && FW.callout(FW.errorText(run.error), 'bad'),
    warnings.length > 0 && FW.detail('Застереження · ' + warnings.length, warnings.map(w => FW.small(FW.human(w)))));
  };

  FW.offline = down => {
    if (down && FW.desktop?.updating) return;
    const state = by('connection');
    state.hidden = !down;
    if (down) state.replaceChildren(FW.icon('alert', 16), 'Немає зв’язку з фермою');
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
    es.addEventListener('script', e => FW.scriptChanged(JSON.parse(e.data)));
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
