'use strict';
// The strip under the schema: the state of the job, the queue by priority P1–P4 and the latest events.
// Collapsed it is one line. Open it lists the tasks in processing order next to the journal.
(() => {
  const { el, box, icon } = FW;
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
    if (!consoleHost) return;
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
    consoleHost.querySelector('.schema-console-run').disabled = running;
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
      return box('schema-console-row',
        el('time', { title: FW.date(it.stamp) }, it.time),
        el('i', { class: 'dot ' + tone }),
        el('span', { class: 'ellipsis', title: it.title }, it.title));
    }) : [el('small', { class: 'schema-console-empty' }, 'Подій поки немає')]));
    if (follow) log.scrollTop = log.scrollHeight;
  }

  function setOpen(open) {
    FW.store.write(CONSOLE_KEY, Boolean(open));
    renderConsole();
  }

  FW.canvasConsole = {
    // Unfolds the strip from anywhere. Before the schema is mounted only the choice is remembered.
    open() {
      setOpen(true);
      consoleHost?.querySelector('.schema-console-toggle').focus({ preventScroll: true });
    },
    close: () => setOpen(false),
    mount() {
      const toggle = el('button', { type: 'button', class: 'btn small ghost schema-console-toggle', 'aria-expanded': 'false',
        onclick: () => setOpen(!FW.store.read(CONSOLE_KEY, false)) }, el('span', {}, 'Черга й події'), icon('down', 16));
      const bar = box('schema-console-bar',
        box('schema-console-meta',
          el('i', { class: 'dot schema-console-dot' }),
          el('strong', { class: 'schema-console-state' }, 'Очікує'),
          el('span', { class: 'schema-console-queue' }, 'Черга: —'),
          el('span', { class: 'schema-console-prio', hidden: true }),
          el('small', { class: 'schema-console-breakdown ellipsis', hidden: true }),
          el('small', { class: 'schema-console-review ellipsis', hidden: true })),
        FW.btn('Обробити чергу', () => FW.act('run', { dry_run: false }, 'Обробку запущено'), 'play', 'small schema-console-run'),
        toggle);
      const column = (cls, title) => box('schema-console-col ' + cls,
        el('small', { class: 'schema-console-head' }, title), box('schema-console-list'));
      const body = box('schema-console-body', column('tasks', 'Черга P1–P4'), column('log', 'Останні події'));
      consoleHost = el('section', { class: 'schema-console', 'aria-label': 'Черга та події' }, bar, body);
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
