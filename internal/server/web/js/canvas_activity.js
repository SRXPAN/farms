'use strict';
// Maps adapter events, the UI job and database states to the nodes and wires that work right now.
// The LLM and the publishers emit no adapter events, so their activity comes from row states.
(() => {
  const { data: D } = FW;
  FW.STAGES = { scout: 'Кадри', import: 'Імпорт', script: 'Сценарій', voice: 'Озвучка', render: 'Монтаж', qc: 'Якість', analytics: 'Аналітика' };
  const NEXT = {
    scout: ['scout', 'Vision'], voice: ['render', 'Підготовка'],
    render: ['qc', 'Перевірка файлу']
  };
  let written = ''; // the run that already had a script job: what follows is not a preparation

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
      return { voice: ['script'], render: ['voice'], qc: ['render'] }[stage] || [];
    };

    // 0. The script: only the core knows who writes it. The model and the search for fragments emit no events.
    const job = FW.scriptState().job, run = FW.run?.running ? FW.run : null;
    if (FW.scriptState('').job && run) written = run.started_at;
    if (job) {
      put('script', job.stage_label, { subject: FW.human(job.title), pct: job.progress_pct, from: [job.source_type === 'donor' ? 'import' : 'scout'] });
    }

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
    const kind = run?.kind || '';
    const query = kind.match(/«(.+)»/)?.[1];
    const topic = query && topicBy(t => t.query === query);
    const from = topic ? ['topic:' + topic.id] : [];
    const login = kind.match(/login (\S+)/)?.[1];
    if (login) put(FW.accountNode(login), 'Вхід у браузері');
    else if (/Метрики/.test(kind)) put('analytics', 'Збір метрик', { from: FW.channelNodes() });
    else if (kind === 'Джерела' && !out.has('import')) {
      const from = [...(D.feeds?.feeds || []).filter(f => f.status === 'ACTIVE').map(f => 'feed:' + f.id),
        ...(D.channels || []).filter(c => !c.paused).map(c => 'donor:' + c.id)];
      put('import', 'Оновлення джерел', { from });
      from.forEach(id => put(id, 'Перевірка'));
    } else if (/Канали/.test(kind)) {
      const donors = (D.channels || []).filter(c => !c.paused).map(c => 'donor:' + c.id);
      put('import', 'Перевірка каналів', { from: donors });
      donors.forEach(id => put(id, 'Перевірка'));
    } else if (run && !out.size && !/publish/.test(kind)) {
      if (/Scout/.test(kind)) put('scout', 'Пошук кадрів', { subject: query, from });
      else if (/Generate|Make|Draft/.test(kind)) {
        // The core has no script job at this moment: the order is still being prepared or the text is already done.
        if (written !== run.started_at) put(!topic && (D.sources || []).some(s => s.title === query) ? 'import' : 'scout', 'Підготовка', { subject: query, from });
        else if (!/Draft/.test(kind)) put('voice', 'Підготовка', { subject: query, from: ['script'] });
      }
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
      case 'import': return /^(Run|Dry-Run|Retry|Канали|Джерела)|донор|channels|збійних відео/i.test(text);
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
})();
