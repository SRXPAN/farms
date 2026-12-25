'use strict';
// Builds the farm graph from the live API state: icon, short name, one line of numbers, tone.
// Everything else about a node belongs to its inspector.
(() => {
  const { data: D } = FW;
  const list = key => D[key] || [];
  const topics = () => D.topics?.topics || [];
  const devices = () => D.devices?.devices || [];
  const own = item => FW.inBrand(item.brand_id);
  const brandActive = id => list('brands').find(b => b.id === id)?.status === 'ACTIVE';

  FW.accountBrand = id => list('accounts').find(a => a.id === id)?.brand_id;
  FW.deviceOf = account => account && devices().find(d => d.id === account.device_id || d.accounts?.some(a => a.account_id === account.id));
  // A browser channel owns a card, a phone carries its channels, manual channels share one outbox.
  FW.accountNode = id => {
    const a = list('accounts').find(item => item.id === id);
    if (!a || a.publish_mode === 'manual_outbox') return 'outbox';
    const device = a.publish_mode === 'adb_android' && FW.deviceOf(a);
    return device ? 'dev:' + device.id : 'acc:' + a.id;
  };
  FW.channelNodes = () => [...new Set(list('accounts').filter(own).map(a => FW.accountNode(a.id)))];
  FW.nextPost = ids => list('publications').filter(p => ids.includes(p.account_id) && p.status === 'SCHEDULED')
    .sort((a, b) => a.scheduled_at.localeCompare(b.scheduled_at))[0];
  const shots = n => FW.count(n, 'кадр', 'кадри', 'кадрів');
  const pausedState = item => !brandActive(item.brand_id) ? 'Бренд на паузі' : '';
  // A dashed invitation in an empty column: one click does the first step.
  const ghost = (id, col, title, run, to) => ({ id, type: 'ghost', col, icon: 'plus', title, line: '', data: {}, run, to });
  const scanPhones = () => FW.scanForm()
    .catch(error => FW.toast(FW.errorText(error), 'bad'));
  let allocAt = 0, allocLoading = false;
  function ensureAllocator() {
    if (allocLoading || (D.allocator && Date.now() - allocAt < 30000)) return;
    allocLoading = true;
    FW.get('allocator/state')
      .then(res => { if (res) { D.allocator = res; allocAt = Date.now(); FW.emit('health'); } })
      .catch(() => { allocAt = Date.now(); })
      .finally(() => { allocLoading = false; });
  }

  function sources() {
    const out = topics().filter(own).map(t => {
      const auto = t.autopilot_enabled, paused = pausedState(t);
      return { id: 'topic:' + t.id, type: 'topic', col: 'source', icon: 'bulb', title: t.query, data: t, to: 'scout',
        line: auto ? shots(t.shots_clean) + ' · ' + (t.posts_per_day || 1) + '/день' : shots(t.shots_clean),
        tone: paused || auto && !FW.pilotOn() ? 'warn' : auto ? 'ok' : '', state: paused || (!auto ? 'Вручну' : FW.pilotOn() ? 'Автопілот' : 'Пауза') };
    });
    out.push(...(D.feeds?.feeds || []).filter(own).map(f => {
      const fresh = (D.feeds.items || []).filter(i => i.feed_id === f.id && i.status === 'NEW').length;
      const on = f.status === 'ACTIVE' && f.brand_active;
      return { id: 'feed:' + f.id, type: 'feed', col: 'source', icon: 'rss', title: FW.label(f.provider) + (f.target ? ' · ' + f.target : ''),
        data: f, to: 'scout', line: FW.count(fresh, 'ідея', 'ідеї', 'ідей'), tone: on ? 'ok' : 'warn', state: on ? 'Активна' : 'Пауза' };
    }));
    out.push(...list('channels').filter(own).map(c => {
      const on = !c.paused && c.brand_active;
      return { id: 'donor:' + c.id, type: 'donor', col: 'source', icon: c.platform, title: FW.donorName(c), data: c, to: 'import',
        line: c.last_polled_at ? FW.when(c.last_polled_at) : 'Не перевірено', tone: on ? 'ok' : 'warn', state: on ? 'Активний' : 'Пауза' };
    }));
    if (!out.some(n => n.type === 'topic')) {
      out.push(ghost('add:topic', 'source', 'Створити тему', () => FW.topicForm(), 'scout'));
    }
    return out;
  }

  function stages() {
    const vars = list('variants').filter(own);
    const count = test => vars.filter(test).length;
    const stage = (id, icon, main, waiting = 0, caption = 'у черзі') => ({ id, type: 'stage', col: id, icon, title: FW.STAGES[id], data: {}, tone: '',
      line: waiting ? waiting + ' ' + caption : main });
    const drafts = count(v => v.storyboard_hold), review = count(v => v.status === 'REVIEW_BUFFER');
    const passed = count(v => v.qc_status === 'PASSED');
    const pending = vars.some(v => v.has_video && !['PASSED', 'FAILED'].includes(v.qc_status));
    const checked = passed ? passed + ' готово' : pending ? 'Без оцінки' : vars.some(v => v.qc_status === 'FAILED') ? 'Є брак' : 'Немає даних';
    const qc = stage('qc', 'quality', checked, review, FW.plural(review, 'чекає', 'чекають', 'чекають'));
    const voiced = count(v => v.tts_duration_sec > 0);
    const exported = vars.some(v => v.has_video && v.recipe_id === 'topic_autopilot');
    const voice = voiced ? voiced + ' готово' : exported ? 'З відео' : 'Немає даних';
    if (review) qc.tone = 'warn';
    return [
      stage('scout', 'search', shots(FW.sum(topics().filter(own), 'shots_clean'))),
      stage('import', 'download', list('sources').length + ' відео', list('sources').filter(s => s.status === 'PENDING').length),
      stage('script', 'script', count(v => FW.json(v.script_json).hook_text) + ' готово', drafts, FW.plural(drafts, 'чернетка', 'чернетки', 'чернеток')),
      stage('voice', 'mic', voice, count(v => v.status === 'MUTATED' && !v.storyboard_hold)),
      stage('render', 'film', count(v => v.has_video) + ' готово'), qc
    ];
  }

  function channels() {
    const mine = list('accounts').filter(a => own(a) && a.account_status !== 'BANNED');
    const post = ids => { const p = FW.nextPost(ids); return p ? FW.when(p.scheduled_at) : ''; };
    const out = mine.filter(a => FW.accountNode(a.id) === 'acc:' + a.id).map(a => {
      const active = FW.activeAccount(a) && a.account_status === 'ACTIVE';
      const days = a.warmup_days || 4, started = Date.parse(a.warmup_started_at);
      const day = Math.min(days, Math.max(1, started ? Math.floor((Date.now() - started) / 86400000) + 1 : 1));
      const line = post([a.id]) || (a.account_status === 'WARMING_UP' ? 'Прогрів · день ' + day + '/' + days : 'Без розкладу');
      return { id: 'acc:' + a.id, type: 'channel', col: 'channel', icon: a.platform, title: a.handle, data: a, line,
        tone: active ? 'ok' : 'warn', state: active ? 'Активний' : a.account_status === 'WARMING_UP' ? 'Прогрів' : 'Пауза' };
    });
    for (const d of devices()) {
      const bound = mine.filter(a => a.publish_mode === 'adb_android' && FW.deviceOf(a)?.id === d.id);
      if (FW.brand && !bound.length) continue;
      out.push({ id: 'dev:' + d.id, type: 'phone', col: 'channel', icon: 'phone', title: d.label || d.model || 'Телефон', data: d, accounts: bound, battery: d.battery_pct,
        line: [d.battery_pct != null && d.battery_pct + '%', FW.label(d.status)].filter(Boolean).join(' · '), state: FW.label(d.status),
        tone: { ONLINE: 'ok', BUSY: 'blue', PAUSED: 'warn' }[d.status] || '' });
    }
    const manual = mine.filter(a => a.publish_mode === 'manual_outbox');
    if (manual.length) {
      const ready = FW.ofBrand(D.publications).filter(p => p.status === 'EXPORTED').length;
      out.push({ id: 'outbox', type: 'outbox', col: 'channel', icon: 'inbox', title: 'Вручну', data: {}, accounts: manual,
        line: FW.count(ready, 'пакет', 'пакети', 'пакетів'), tone: ready ? 'warn' : 'ok', state: ready ? 'Є пакети' : 'Порожньо' });
    }
    if (!mine.length) out.push(ghost('add:channel', 'channel', 'Додати канал', () => FW.accountForm()));
    // Only a farm without any phone is invited to connect one, whatever brand is on screen.
    if (!devices().length) out.push(ghost('add:phone', 'channel', 'Підключити телефон', scanPhones));
    return out;
  }

  function analytics() {
    ensureAllocator();
    const videos = (D.analytics?.videos || []).filter(own);
    const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
    const known = videos.some(v => v.views != null);
    const mode = D.allocator?.mode;
    const modeLabel = mode === 'manual' ? 'Geo-Ручн.' : mode === 'auto' ? 'Geo-Авто' : '';
    const line = !known
      ? (modeLabel || 'Немає даних')
      : (modeLabel ? compact.format(FW.sum(videos, 'views')) + ' · ' + modeLabel : compact.format(FW.sum(videos, 'views')) + ' переглядів');
    return { id: 'analytics', type: 'analytics', col: 'analytics', icon: 'chart', title: FW.STAGES.analytics, data: {},
      tone: known ? 'ok' : '', state: mode === 'manual' ? 'GeoROI · Вручну' : mode === 'auto' ? 'GeoROI · Авто' : '', line };
  }

  FW.buildGraph = () => {
    const src = sources(), out = channels();
    const nodes = [...src, ...stages(), ...out, analytics()];
    const dashed = n => n.type === 'ghost' || n.type === 'phone' && !n.accounts.length ? 'ghost' : '';
    const edges = [
      ...src.map(n => [n.id, n.to, dashed(n)]),
      ['scout', 'script'], ['import', 'script'], ['script', 'voice'], ['voice', 'render'], ['render', 'qc'],
      ...out.map(n => ['qc', n.id, dashed(n)]), ...out.map(n => [n.id, 'analytics', dashed(n)]),
      ['analytics', 'script', 'loop']
    ].map(([from, to, kind = '']) => ({ id: from + '>' + to, from, to, kind }));

    const active = new Map(FW.activity().map(a => [a.key, a]));
    const trouble = new Map();
    for (const issue of FW.issues()) {
      if (!issue.node) continue;
      const entry = trouble.get(issue.node) || { tone: 'warn', items: [] };
      if (issue.tone === 'bad') entry.tone = 'bad';
      entry.items.push(issue);
      trouble.set(issue.node, entry);
    }
    for (const n of nodes) {
      n.live = active.get(n.id) || null;
      n.trouble = trouble.get(n.id) || null;
      if (n.trouble) n.tone = n.trouble.tone;
      if (n.live) n.tone = 'blue';
    }
    return { nodes, edges, active, trouble };
  };
})();
