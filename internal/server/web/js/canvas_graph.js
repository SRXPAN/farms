'use strict';
// Builds the farm graph from live API state with compact node lines and rich body telemetry.
(() => {
  const { data: D } = FW;
  const list = key => D[key] || [];
  const topics = () => D.topics?.topics || [];
  const devices = () => D.devices?.devices || [];
  const own = item => FW.inBrand(item.brand_id);
  const brandOf = id => list('brands').find(b => b.id === id);
  const brandActive = id => brandOf(id)?.status === 'ACTIVE';
  const newest = items => [...items].sort((a, b) =>
    String(b.updated_at || b.created_at || '').localeCompare(String(a.updated_at || a.created_at || '')));

  const LANG_MAP = {
    'en-US': 'US', 'en-GB': 'UK', 'uk-UA': 'UA', 'de-DE': 'DE',
    'fr-FR': 'FR', 'es-ES': 'ES', 'pl-PL': 'PL', 'pt-BR': 'BR'
  };
  const langTag = raw => {
    const s = String(raw || '').trim();
    if (!s) return '';
    if (LANG_MAP[s]) return LANG_MAP[s];
    const parts = s.split(/[-_]/);
    return (parts[1] || parts[0]).toUpperCase().slice(0, 3);
  };

  const ENGINES = { piper: 'Piper', kokoro: 'Kokoro', edge: 'Edge', 'edge-tts': 'Edge' };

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
  const ghost = (id, col, title, run, to) => ({ id, type: 'ghost', col, icon: 'plus', title, line: '', data: {}, run, to });
  const scanPhones = () => FW.scanForm().catch(error => FW.toast(FW.errorText(error), 'bad'));

  function topicThumbs(topicId) {
    const t = D.topics;
    const urls = t?.thumbnails?.[topicId] || t?.previews?.[topicId]?.map(s => '/media/shot/' + encodeURIComponent(s) + '/thumb');
    return (urls || []).slice(0, 4);
  }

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
      const thumbs = topicThumbs(t.id);
      return {
        id: 'topic:' + t.id, type: 'topic', col: 'source', icon: 'bulb', title: t.query, data: t, to: 'scout',
        line: auto ? shots(t.shots_clean) + ' · ' + (t.posts_per_day || 1) + '/день' : shots(t.shots_clean),
        tone: paused || auto && !FW.pilotOn() ? 'warn' : auto ? 'ok' : '',
        state: paused || (!auto ? 'Вручну' : FW.pilotOn() ? 'Автопілот' : 'Пауза'),
        preview: {
          kind: 'topic', thumbs, clean: t.shots_clean || 0, rejected: t.shots_rejected || 0,
          lang: langTag(t.language || brandOf(t.brand_id)?.language)
        }
      };
    });
    out.push(...(D.feeds?.feeds || []).filter(own).map(f => {
      const items = (D.feeds.items || []).filter(i => i.feed_id === f.id && i.status !== 'DISMISSED');
      const fresh = items.filter(i => i.status === 'NEW').length;
      const on = f.status === 'ACTIVE' && f.brand_active;
      return {
        id: 'feed:' + f.id, type: 'feed', col: 'source', icon: 'rss',
        title: FW.label(f.provider) + (f.target ? ' · ' + f.target : ''),
        data: f, to: 'scout', line: FW.count(fresh, 'ідея', 'ідеї', 'ідей'),
        tone: on ? 'ok' : 'warn', state: on ? 'Активна' : 'Пауза',
        preview: { kind: 'feed', snippet: FW.human(items[0]?.title || ''), geo: f.geo || '', auto: f.auto_draft !== false }
      };
    }));
    out.push(...list('channels').filter(own).map(c => {
      const on = !c.paused && c.brand_active;
      const mins = c.poll_interval_min || 180;
      const interval = mins % 60 === 0 ? Math.round(mins / 60) + ' год' : mins + ' хв';
      return {
        id: 'donor:' + c.id, type: 'donor', col: 'source', icon: c.platform, title: FW.donorName(c),
        data: c, to: 'import', line: c.last_polled_at ? FW.when(c.last_polled_at) : 'Не перевірено',
        tone: on ? 'ok' : 'warn', state: on ? 'Активний' : 'Пауза',
        preview: { kind: 'donor', platform: FW.label(c.platform), interval, failures: c.poll_failures || 0 }
      };
    }));
    if (!out.some(n => n.type === 'topic')) {
      out.push(ghost('add:topic', 'source', 'Створити тему', () => FW.topicForm(), 'scout'));
    }
    return out;
  }

  function qcPreview(vars) {
    const failed = vars.find(v => v.status === 'REVIEW_BUFFER' && v.qc_status === 'FAILED');
    const latest = failed || vars.find(v => FW.json(v.qc_report, {}).checks?.length || ['PASSED', 'FAILED'].includes(v.qc_status)) || vars[0];
    const report = FW.json(latest?.qc_report, {});
    const checks = Array.isArray(report.checks) ? report.checks : [];
    const reasonText = (report.reasons || []).join(' ');
    const pick = names => {
      const found = checks.find(c => names.includes(c.name));
      if (found) return found.ok === true ? 'ok' : found.ok === false ? 'bad' : 'idle';
      if (latest?.qc_status === 'PASSED') return 'ok';
      if (latest?.qc_status === 'FAILED') {
        if (names.includes('audio') && /звук|lufs|audio/i.test(reasonText)) return 'bad';
        if (names.includes('picture') && /кадр|чорн|black|freeze|відео/i.test(reasonText)) return 'bad';
        if (names.includes('subtitles') && /субтитр|sub/i.test(reasonText)) return 'bad';
        if (names.includes('duration') && /тривал|темп|dur/i.test(reasonText)) return 'bad';
      }
      return 'idle';
    };
    return {
      kind: 'qc',
      chips: [
        { label: 'Звук', state: pick(['audio']) },
        { label: 'Кадр', state: pick(['picture', 'opening', 'resolution']) },
        { label: 'Субтитри', state: pick(['subtitles']) },
        { label: 'Темп', state: pick(['duration', 'freeze']) }
      ]
    };
  }

  function stages() {
    const ownTopics = topics().filter(own);
    const vars = newest(list('variants').filter(own));
    const count = test => vars.filter(test).length;
    const stage = (id, icon, main, waiting = 0, caption = 'у черзі', preview = null) => ({
      id, type: 'stage', col: id, icon, title: FW.STAGES[id], data: {}, tone: '',
      line: waiting ? waiting + ' ' + caption : main, preview
    });

    const scoutThumbs = [];
    for (const t of ownTopics) {
      for (const u of topicThumbs(t.id)) {
        if (!scoutThumbs.includes(u) && scoutThumbs.length < 4) scoutThumbs.push(u);
      }
    }
    const cleanShots = FW.sum(ownTopics, 'shots_clean');
    const rejShots = FW.sum(ownTopics, 'shots_rejected');

    const srcList = newest(list('sources'));
    const pendingSrc = srcList.filter(s => s.status === 'PENDING').length;
    const activeSrc = srcList.filter(s => ['DOWNLOADING', 'TRANSCRIBING'].includes(s.status)).length;
    const doneSrc = srcList.filter(s => ['CLIPPED', 'TRIAGED'].includes(s.status)).length;
    const latestSrc = srcList[0];
    const srcSnippet = FW.human(latestSrc?.title || '') || (latestSrc ? FW.label(latestSrc.origin_platform, '') : '');

    const drafts = count(v => v.storyboard_hold);
    const scriptVar = vars.find(v => FW.json(v.script_json).hook_text) || vars[0];
    const scriptJson = FW.json(scriptVar?.script_json, {});
    const hookText = FW.human(scriptJson.hook_text || '').trim();
    const scriptTopic = ownTopics.find(t => t.id === (scriptVar?.topic_id || scriptJson.topic_id));
    const scriptLang = langTag(scriptVar?.language || scriptTopic?.language || brandOf(scriptVar?.brand_id)?.language);

    const voiced = count(v => v.tts_duration_sec > 0);
    const exported = vars.some(v => v.has_video && v.recipe_id === 'topic_autopilot');
    const voiceText = voiced ? voiced + ' готово' : exported ? 'З відео' : 'Немає даних';
    const voiceVar = vars.find(v => v.tts_duration_sec > 0 || FW.json(v.render_manifest).voice || v.voice_id) || vars[0];
    const voiceMan = FW.json(voiceVar?.render_manifest, {});
    const voiceEngine = ENGINES[voiceMan.tts_engine] || voiceMan.tts_engine || '';
    const rawVoice = voiceMan.voice && voiceMan.voice !== 'x' ? voiceMan.voice : (voiceVar?.voice_id || '');
    const voiceName = [voiceEngine, rawVoice].filter(Boolean).join(' · ') || 'Авто';
    const voiceDur = voiceVar?.tts_duration_sec > 0 ? Number(voiceVar.tts_duration_sec) : 0;

    const renderVar = vars.find(v => v.has_video) || vars[0];
    const renderMan = FW.json(renderVar?.render_manifest, {});
    const renderMeasure = FW.json(renderVar?.qc_report, {}).measure || {};
    const resolution = renderMeasure.width > 0 && renderMeasure.height > 0
      ? renderMeasure.width + '×' + renderMeasure.height : '1080×1920';
    const encoder = renderMan.encoder || renderMan.video_encoder || (renderVar?.has_video ? 'libx264' : '');
    const cover = renderVar?.has_cover ? '/media/variant/' + encodeURIComponent(renderVar.id) + '/cover' : '';

    const review = count(v => v.status === 'REVIEW_BUFFER');
    const passed = count(v => v.qc_status === 'PASSED');
    const pendingQc = vars.some(v => v.has_video && !['PASSED', 'FAILED'].includes(v.qc_status));
    const checked = passed ? passed + ' готово' : pendingQc ? 'Без оцінки' : vars.some(v => v.qc_status === 'FAILED') ? 'Є брак' : 'Немає даних';
    const qc = stage('qc', 'quality', checked, review, FW.plural(review, 'чекає', 'чекають', 'чекають'), qcPreview(vars));
    if (review) qc.tone = 'warn';

    const importStage = stage('import', 'download', srcList.length + ' відео', pendingSrc, 'у черзі', {
      kind: 'import', snippet: srcSnippet, total: srcList.length, pending: pendingSrc, active: activeSrc, done: doneSrc
    });
    importStage.title = 'Джерела';

    return [
      stage('scout', 'search', shots(cleanShots), 0, '', {
        kind: 'scout', thumbs: scoutThumbs, clean: cleanShots, rejected: rejShots
      }),
      importStage,
      stage('script', 'script', count(v => FW.json(v.script_json).hook_text) + ' готово', drafts,
        FW.plural(drafts, 'чернетка', 'чернетки', 'чернеток'), {
          kind: 'script', hook: hookText, lang: scriptLang
        }),
      stage('voice', 'mic', voiceText, count(v => v.status === 'MUTATED' && !v.storyboard_hold), 'у черзі', {
        kind: 'voice', voice: voiceName, durationSec: voiceDur, active: Boolean(voiceDur || voiced)
      }),
      stage('render', 'film', count(v => v.has_video) + ' готово', 0, '', {
        kind: 'render', cover, resolution, encoder, hasVideo: Boolean(renderVar?.has_video)
      }),
      qc
    ];
  }

  function channels() {
    // A banned channel keeps its card: the ban badge and the way out live there (mission_nodes.js).
    const all = list('accounts').filter(own);
    const mine = all.filter(a => a.account_status !== 'BANNED');
    const post = ids => { const p = FW.nextPost(ids); return p ? FW.when(p.scheduled_at) : ''; };
    const allocChannels = D.allocator?.channels || [];

    const out = all.filter(a => FW.accountNode(a.id) === 'acc:' + a.id).map(a => {
      const active = FW.activeAccount(a) && a.account_status === 'ACTIVE';
      const days = a.warmup_days || 4, started = Date.parse(a.warmup_started_at);
      const day = Math.min(days, Math.max(1, started ? Math.floor((Date.now() - started) / 86400000) + 1 : 1));
      const next = FW.nextPost([a.id]);
      const line = (next ? FW.when(next.scheduled_at) : '') ||
        (a.account_status === 'WARMING_UP' ? 'Прогрів · день ' + day + '/' + days : 'Без розкладу');
      const brand = brandOf(a.brand_id);
      const alloc = allocChannels.find(c => c.account_id === a.id);
      const geo = a.region_code || alloc?.region_code || brand?.market_country || langTag(brand?.language) || '';
      const proxyOk = Boolean(a.proxy_env_key);
      return {
        id: 'acc:' + a.id, type: 'channel', col: 'channel', icon: a.platform, title: a.handle, data: a, line,
        tone: active ? 'ok' : a.account_status === 'BANNED' ? 'bad' : 'warn',
        state: active ? 'Активний' : a.account_status === 'BANNED' ? 'Заблоковано' : a.account_status === 'WARMING_UP' ? 'Прогрів' : 'Пауза',
        preview: {
          kind: 'channel', geo, proxyOk, slot: next ? FW.clock(next.scheduled_at) : '',
          limit: a.max_posts_per_day || 2
        }
      };
    });

    for (const d of devices()) {
      const bound = all.filter(a => a.publish_mode === 'adb_android' && FW.deviceOf(a)?.id === d.id);
      if (FW.brand && !bound.length) continue;
      const proxyOk = Boolean((d.wifi_proxy_host && d.wifi_proxy_port > 0) || d.proxy_env_key);
      const proxyLabel = d.wifi_proxy_host && d.wifi_proxy_port > 0 ? 'Wi-Fi' : d.proxy_env_key ? 'Проксі' : 'Без проксі';
      out.push({
        id: 'dev:' + d.id, type: 'phone', col: 'channel', icon: 'phone',
        title: d.label || d.model || 'Телефон', data: d, accounts: bound, battery: d.battery_pct,
        line: [d.battery_pct != null && d.battery_pct + '%', FW.label(d.status)].filter(Boolean).join(' · '),
        state: FW.label(d.status), tone: { ONLINE: 'ok', BUSY: 'blue', PAUSED: 'warn' }[d.status] || '',
        preview: { kind: 'phone', geo: d.geo_tag || '', proxyOk, proxyLabel, model: d.model || '', bound: bound.length }
      });
    }

    const manual = mine.filter(a => a.publish_mode === 'manual_outbox');
    if (manual.length) {
      const pubs = FW.ofBrand(D.publications);
      const readyPubs = pubs.filter(p => p.status === 'EXPORTED');
      const ready = readyPubs.length;
      const nextPub = readyPubs[0] || pubs.find(p => ['SCHEDULED', 'ACTION_REQUIRED', 'FAILED'].includes(p.status));
      const nextVar = nextPub && list('variants').find(v => v.id === nextPub.variant_id);
      out.push({
        id: 'outbox', type: 'outbox', col: 'channel', icon: 'inbox', title: 'Вручну', data: {}, accounts: manual,
        line: FW.count(ready, 'пакет', 'пакети', 'пакетів'), tone: ready ? 'warn' : 'ok',
        state: ready ? 'Є пакети' : 'Порожньо',
        preview: { kind: 'outbox', ready, snippet: nextVar ? FW.videoName(nextVar) : '' }
      });
    }
    if (!all.length) out.push(ghost('add:channel', 'channel', 'Додати канал', () => FW.accountForm()));
    if (!devices().length) out.push(ghost('add:phone', 'channel', 'Підключити телефон', scanPhones));
    return out;
  }

  function analytics() {
    ensureAllocator();
    const videos = (D.analytics?.videos || []).filter(own);
    const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
    const known = videos.some(v => v.views != null);
    const totalViews = FW.sum(videos.filter(v => v.views != null), 'views');
    const clicksKnown = videos.some(v => v.clicks_known);
    const totalClicks = clicksKnown ? compact.format(FW.sum(videos.filter(v => v.clicks_known), 'clicks')) : '—';
    const hits = Object.values(D.analytics?.angles || {}).flat().filter(a => a?.tier === 'Top').length;
    const mode = D.allocator?.mode;
    const modeLabel = mode === 'manual' ? 'Geo-Ручн.' : mode === 'auto' ? 'Geo-Авто' : '';
    const line = !known
      ? (modeLabel || 'Немає даних')
      : (modeLabel ? compact.format(totalViews) + ' · ' + modeLabel : compact.format(totalViews) + ' переглядів');
    return {
      id: 'analytics', type: 'analytics', col: 'analytics', icon: 'chart', title: FW.STAGES.analytics, data: {},
      tone: known ? 'ok' : '', state: mode === 'manual' ? 'GeoROI · Вручну' : mode === 'auto' ? 'GeoROI · Авто' : '',
      line,
      preview: {
        kind: 'analytics',
        views: known ? compact.format(totalViews) : '—',
        known,
        modeLabel: modeLabel || 'GeoROI',
        clicks: totalClicks,
        hits
      }
    };
  }

  FW.buildGraph = () => {
    const src = sources(), out = channels();
    const nodes = [...src, ...stages(), ...out, analytics()];
    FW.missionNodes?.decorate(nodes);
    const idle = n => n.type === 'ghost' || n.type === 'phone' && !n.accounts.length || FW.missionNodes?.banned(n);
    const dashed = n => idle(n) ? 'ghost' : '';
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
