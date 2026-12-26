'use strict';
// Maps adapter events, the UI job and database states to the nodes and wires that work right now.
// The LLM and the publishers emit no adapter events, so their activity comes from row states.
(() => {
  const { data: D } = FW;
  FW.STAGES = { scout: 'Кадри', import: 'Імпорт', script: 'Сценарій', voice: 'Озвучка', render: 'Монтаж', qc: 'Якість', analytics: 'Статистика' };
  const NEXT = {
    scout: ['scout', 'Vision'], voice: ['render', 'Підготовка'],
    render: ['qc', 'Перевірка файлу'], import: ['script', 'Вибір фрагментів']
  };

  FW.stageOf = event => {
    const job = String(event.job_id || '');
    if (/^read_/.test(job) || event.stage === 'analytics') return 'analytics';
    if (event.stage === 'ingestion') return job.startsWith('top_') ? 'scout' : 'import';
    return { mutator: 'voice', renderer: 'render', publisher: 'publish' }[event.stage] || null;
  };
  FW.topicOf = event => {
    const id = String(event?.job_id || event?.source_id || '').replace(/^src_(?=top_)/, '');
    return id.startsWith('top_') ? id : '';
  };
  const topicBy = test => (D.topics?.topics || []).find(test);
  function subjectOf(event) {
    const variant = (D.variants || []).find(v => v.id === event.entity_id || v.id === event.item_id);
    if (variant) return FW.videoName(variant);
    const topic = topicBy(t => t.id === FW.topicOf(event));
    if (topic) return topic.query;
    return (D.sources || []).find(s => s.id === event.job_id)?.title || '';
  }

  function fresh(entry) {
    const at = Date.parse(entry.stamp);
    if (FW.run?.running) return at >= Date.parse(FW.run.started_at) - 1000;
    if (D.autopilot?.running) return Date.now() - at < 600000;
    return Date.now() - at < 90000; // started in another terminal
  }

  // [{ key: node id, label, pct, subject, from: node ids feeding it }]
  FW.activity = () => {
    const out = new Map();
    const put = (key, label, { pct = null, subject = '', from = [] } = {}) => {
      const item = out.get(key) || { key, label, pct, subject, from: new Set() };
      item.subject ||= subject;
      if (item.pct == null && pct != null) { item.pct = pct; item.label = label; }
      from.filter(Boolean).forEach(id => item.from.add(id));
      out.set(key, item);
    };
    const back = (stage, event) => {
      const topic = FW.topicOf(event);
      if (stage === 'scout') return [topic && 'topic:' + topic];
      if (stage === 'script') return [topic ? 'scout' : 'import'];
      return { voice: ['script'], render: ['voice'], qc: ['render'] }[stage] || [];
    };

    // 1. Adapter progress: the last state of every job and stage of the current pass.
    const jobs = new Map();
    let latest = null;
    for (const entry of FW.live) {
      if (!entry.pipeline || !fresh(entry)) continue;
      jobs.set(entry.event.job_id + entry.stage + (entry.event.item_id || ''), entry);
      latest = entry;
    }
    for (const { event, stage } of jobs.values()) {
      if (event.status !== 'RUNNING' || !FW.STAGES[stage]) continue;
      put(stage, FW.human(event.step_label) || FW.STAGES[stage],
        { pct: event.progress_pct, subject: subjectOf(event), from: back(stage, event) });
    }
    const ours = FW.run?.running || D.autopilot?.running;
    if (ours && !out.size && latest?.event.status === 'DONE' && NEXT[latest.stage]) {
      const [stage, label] = NEXT[latest.stage];
      put(stage, label, { subject: subjectOf(latest.event), from: back(stage, latest.event) });
    }

    // 2. Rows that are being processed, whoever started them.
    for (const t of D.topics?.topics || []) {
      if (t.status === 'SCOUTING') put('scout', 'Пошук кадрів', { subject: t.query, from: ['topic:' + t.id] });
    }
    for (const s of D.sources || []) {
      if (['DOWNLOADING', 'TRANSCRIBING'].includes(s.status)) put('import', FW.label(s.status), { subject: s.title });
    }
    if ((D.clips || []).some(c => c.status === 'CUTTING')) put('import', FW.label('CUTTING'));
    for (const v of D.variants || []) {
      const info = { subject: FW.videoName(v) };
      if (v.status === 'MUTATING') put('script', 'Сценарій', { ...info, from: back('script', v) });
      if (v.status === 'VALIDATING') put('qc', 'Перевірка файлу', { ...info, from: ['render'] });
      if (v.status === 'RENDERING' && !out.has('voice') && !out.has('render')) {
        put('render', 'Монтаж', { ...info, from: ['voice'] });
      }
    }
    for (const p of D.publications || []) {
      if (p.status !== 'PUBLISHING') continue;
      const name = (D.variants || []).find(v => v.id === p.variant_id);
      put(FW.accountNode(p.account_id), 'Публікація', { subject: name ? FW.videoName(name) : p.handle, from: ['qc'] });
    }
    for (const d of D.devices?.devices || []) {
      if (d.status === 'BUSY') put('dev:' + d.id, 'Операція ADB', { from: ['qc'] });
    }

    // 3. The job itself, until its first event or state arrives.
    const run = FW.run?.running ? FW.run : null;
    const kind = run?.kind || '';
    const query = kind.match(/«(.+)»/)?.[1] || kind.match(/^Кадрівка · (.+)/)?.[1];
    const topic = query && topicBy(t => t.query === query);
    const from = topic ? ['topic:' + topic.id] : [];
    const login = kind.match(/login (\S+)/)?.[1];
    if (login) put(FW.accountNode(login), 'Вхід у браузері');
    else if (/Метрики/.test(kind)) put('analytics', 'Збір метрик', { from: FW.channelNodes() });
    else if (/Канали/.test(kind)) {
      const donors = (D.channels || []).filter(c => !c.paused).map(c => 'donor:' + c.id);
      put('import', 'Перевірка каналів', { from: donors });
      donors.forEach(id => put(id, 'Перевірка'));
    } else if (run && !out.size && !/publish/.test(kind)) {
      if (/Scout/.test(kind)) put('scout', 'Пошук кадрів', { subject: query, from });
      else if (/Generate|Make|Draft|^Кадрівка ·/.test(kind)) put('script', 'Сценарій', { subject: query, from: ['scout'] });
      else if (/^Кадрівка|Retry/.test(kind)) put('voice', 'Озвучка', { from: ['script'] });
      else put('import', run.dry_run ? 'Пробний запуск' : 'Обробка черги');
    }
    // Scripts read the angles that worked before: this is the feedback loop.
    if (out.has('script') && Object.values(D.analytics?.angles || {}).some(a => a?.length)) {
      out.get('script').from.add('analytics');
    }
    return [...out.values()].map(item => ({ ...item, from: [...item.from] }));
  };

  // Does a journal entry belong to this node?
  FW.entryOf = node => entry => {
    const { event, stage, pipeline } = entry;
    const text = String(event.message || event.step_label || '');
    const [type, id] = node.split(':');
    if (pipeline) {
      if (type === 'topic') return FW.topicOf(event) === id;
      return stage === node;
    }
    const has = (...words) => words.some(w => w && text.includes(w));
    switch (type) {
      case 'topic': return has('«' + (topicBy(t => t.id === id)?.query || '\0') + '»') || has(id);
      case 'feed': return /Feeds|стрічк/i.test(text);
      case 'donor': return /Канали|channels/.test(text);
      case 'import': return /^(Run|Dry-Run|Retry|Канали)|донор|channels/i.test(text);
      case 'scout': return /Scout/.test(text);
      case 'script': return /Generate|Make|Draft|Кадрівка|LLM|topics/.test(text);
      case 'voice': return /Generate|Make|TTS|озвуч/i.test(text);
      case 'render': return /^(Run|Retry)|Generate|Make|Кадрівка|рендер/i.test(text);
      case 'qc': return /схвалено|Варіант|якост|QC/i.test(text);
      case 'outbox': return /Export to Outbox|експорт|пакет|підтверджено/i.test(text);
      case 'analytics': return /Метрики|metrics|Shield/i.test(text);
      case 'acc': return has(id, (D.accounts || []).find(a => a.id === id)?.handle) || /· publish/.test(text);
      case 'dev': {
        const dev = (D.devices?.devices || []).find(d => d.id === id);
        return /ADB scan/.test(text) || has(dev?.serial, dev?.label);
      }
      default: return false;
    }
  };

  // ---------- schema bottom live queue & events console ----------
  const CONSOLE_KEY = 'fastcore.schema.console';
  // missionSnap: /api/missions/queue, the queue in processing order (P1 first) and the channel journal.
  let consoleHost = null, activitySnap = null, activityLoading = null, missionSnap = null;

  function formatEventRow(ev) {
    const stage = FW.stageOf(ev);
    const label = [
      FW.STAGES[stage] || FW.label(ev.entity_type, 'Обробка'),
      FW.label(ev.status, ''),
      ev.progress_pct > 0 && Math.round(ev.progress_pct) + '%',
      ev.step_label
    ].filter(Boolean).join(' · ');
    const level = FW.tone(ev.status) === 'bad' ? 'error' : 'pipeline';
    const stamp = ev.created_at || '';
    return {
      stamp,
      time: FW.date(stamp, { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
      level,
      title: FW.human(label)
    };
  }

  function consoleEntries() {
    const seen = new Set(), merged = [];
    const push = item => {
      if (!item?.title) return;
      const key = `${item.stamp || ''}|${item.title}`;
      if (seen.has(key)) return;
      seen.add(key);
      merged.push(item);
    };
    for (const l of activitySnap?.logs || []) {
      const stamp = l.at || '';
      push({
        stamp,
        time: FW.date(stamp, { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
        level: l.level || 'info',
        title: FW.human(l.message || '')
      });
    }
    for (const ev of activitySnap?.events || []) push(formatEventRow(ev));
    for (const it of FW.missionNodes?.eventEntries(missionSnap, activitySnap?.logs) || []) push(it);
    for (const it of FW.live.slice(-15)) push(it);
    merged.sort((a, b) => (Date.parse(a.stamp) || 0) - (Date.parse(b.stamp) || 0));
    return merged.slice(-15);
  }

  function renderConsole() {
    if (!consoleHost || !consoleHost.isConnected) return;
    const open = Boolean(FW.store.read(CONSOLE_KEY, false));
    const run = FW.run?.running ? FW.run : activitySnap?.run;
    const running = Boolean(run?.running);
    const failed = !running && Boolean(run?.error);
    const q = activitySnap?.queued;
    const total = q ? q.total : 0;
    const review = Number(activitySnap?.review_count ?? missionSnap?.queue?.review_count ?? 0);
    const entries = consoleEntries();

    const stateDot = consoleHost.querySelector('.schema-console-dot');
    stateDot.className = 'dot schema-console-dot ' + (running ? 'pulse blue' : failed ? 'bad' : 'ok');
    const stateText = consoleHost.querySelector('.schema-console-state');
    stateText.textContent = running ? FW.job(run) : failed ? 'Помилка запуску' : 'Очікує';

    const queueEl = consoleHost.querySelector('.schema-console-queue');
    queueEl.textContent = q ? `Черга: ${total}` : 'Черга: —';
    const parts = q ? `Джерела ${q.sources} · Виробництво ${q.produce} · Публікація ${q.publish}` : '';
    queueEl.title = parts ? `${parts}\nP1–P4: ${total}` : '';
    const breakEl = consoleHost.querySelector('.schema-console-breakdown');
    breakEl.textContent = parts;
    breakEl.title = parts;
    breakEl.hidden = !parts;
    const reviewEl = consoleHost.querySelector('.schema-console-review');
    reviewEl.textContent = review > 0 ? `На перевірці: ${review}` : '';
    reviewEl.title = review > 0 ? 'Чекають рішення: кадрування, QC або ручна дія' : '';
    reviewEl.hidden = review <= 0;
    const prioSnap = missionSnap || (activitySnap?.priority_counts ? { queue: { counts: activitySnap.priority_counts } } : null);
    const prio = consoleHost.querySelector('.schema-console-prio');
    prio.replaceChildren(...(FW.missionNodes?.queueCounts(prioSnap) || []));
    prio.hidden = !prio.childElementCount;
    prio.title = prioSnap?.queue ? `Задачі ПК за пріоритетом P1–P4: ${total}` : '';

    const toggle = consoleHost.querySelector('.schema-console-toggle');
    toggle.setAttribute('aria-expanded', String(open));
    consoleHost.classList.toggle('open', open);

    const body = consoleHost.querySelector('.schema-console-body');
    body.hidden = !open;
    if (!open) return;
    // Two columns when the priority queue is known: the tasks in processing order and the journal.
    const tasks = FW.missionNodes?.queueRows(missionSnap);
    const [taskCol, logCol] = body.children, log = logCol.lastElementChild;
    body.classList.toggle('with-queue', Boolean(tasks));
    taskCol.hidden = !tasks;
    if (tasks) taskCol.lastElementChild.replaceChildren(...tasks);
    const follow = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    log.replaceChildren(...(entries.length ? entries.map(it => {
      const tone = FW.tone(it.level === 'warning' ? 'warn' : it.level);
      return FW.box('schema-console-row',
        FW.el('time', { title: FW.date(it.stamp) }, it.time),
        FW.el('i', { class: 'dot ' + tone }),
        FW.el('span', { class: 'ellipsis', title: it.title }, it.title));
    }) : [FW.el('small', { class: 'schema-console-empty' }, 'Подій поки немає')]));
    if (follow) log.scrollTop = log.scrollHeight;
  }

  FW.canvasConsole = {
    mount() {
      const toggle = FW.el('button', {
        type: 'button',
        class: 'btn small ghost schema-console-toggle',
        'aria-expanded': String(Boolean(FW.store.read(CONSOLE_KEY, false))),
        onclick: () => {
          FW.store.write(CONSOLE_KEY, !FW.store.read(CONSOLE_KEY, false));
          renderConsole();
        }
      }, FW.el('span', {}, 'Черга й події'), FW.icon('down', 14));
      const bar = FW.box('schema-console-bar',
        FW.box('schema-console-meta',
          FW.el('i', { class: 'dot schema-console-dot' }),
          FW.el('strong', { class: 'schema-console-state' }, 'Очікує'),
          FW.el('span', { class: 'schema-console-sep', 'aria-hidden': 'true' }, '·'),
          FW.el('span', { class: 'schema-console-queue' }, 'Черга: —'),
          FW.el('span', { class: 'schema-console-prio', hidden: true }),
          FW.el('small', { class: 'schema-console-breakdown ellipsis', hidden: true }),
          FW.el('small', { class: 'schema-console-review ellipsis', hidden: true })),
        toggle);
      const column = (cls, title) => FW.box('schema-console-col ' + cls,
        FW.el('small', { class: 'schema-console-head' }, title), FW.box('schema-console-list'));
      const body = FW.box('schema-console-body', column('tasks', 'Черга за пріоритетом'), column('log', 'Останні події'));
      consoleHost = FW.el('section', { class: 'schema-console', 'aria-label': 'Черга та події' }, bar, body);
      renderConsole();
      return consoleHost;
    },
    refresh() {
      if (activityLoading || !consoleHost?.isConnected) return activityLoading;
      const queue = FW.get('missions/queue').catch(() => null);
      activityLoading = Promise.all([FW.get('activity'), queue]).then(([snap, missions]) => {
        if (snap) activitySnap = snap;
        if (missions) missionSnap = missions;
        renderConsole();
      }).catch(() => {}).finally(() => { activityLoading = null; });
      return activityLoading;
    }
  };
  // Events come in bursts: one rebuild per 200 ms, none while another mode hides the console.
  let consoleTimer = 0;
  FW.on('event', () => {
    if (consoleTimer || FW.mode !== 'canvas') return;
    consoleTimer = setTimeout(() => { consoleTimer = 0; renderConsole(); }, 200);
  });
  FW.on('run', () => { renderConsole(); FW.canvasConsole.refresh(); });
})();
