'use strict';
// Builds the farm graph from the live API state. No node exists only for decoration.
(() => {
  const { data: D } = FW;
  const list = key => D[key] || [];
  const topics = () => D.topics?.topics || [];
  const devices = () => D.devices?.devices || [];

  FW.accountBrand = id => list('accounts').find(a => a.id === id)?.brand_id;
  FW.deviceOf = account => account && devices().find(d => d.id === account.device_id || d.accounts?.some(a => a.account_id === account.id));
  // A browser channel owns a card, a phone carries its channels, manual channels share one outbox.
  FW.accountNode = id => {
    const a = list('accounts').find(item => item.id === id);
    if (!a || a.publish_mode === 'manual_outbox') return 'outbox';
    const device = a.publish_mode === 'adb_android' && FW.deviceOf(a);
    return device ? 'dev:' + device.id : 'acc:' + a.id;
  };
  FW.channelNodes = () => [...new Set(list('accounts').filter(a => FW.inBrand(a.brand_id)).map(a => FW.accountNode(a.id)))];
  FW.nextPost = ids => FW.data.publications?.filter(p => ids.includes(p.account_id) && p.status === 'SCHEDULED')
    .sort((a, b) => a.scheduled_at.localeCompare(b.scheduled_at))[0];
  const brandActive = id => list('brands').find(b => b.id === id)?.status === 'ACTIVE';

  function sources() {
    const own = item => FW.inBrand(item.brand_id);
    const out = topics().filter(own).map(t => {
      const auto = t.autopilot_enabled;
      const tone = !brandActive(t.brand_id) ? 'warn' : !auto ? '' : FW.pilotOn() ? 'ok' : 'warn';
      const state = !brandActive(t.brand_id) ? 'Бренд на паузі' : !auto ? 'Лише вручну' : FW.pilotOn() ? 'Автопілот працює' : 'Чекає на автопілот';
      return { id: 'topic:' + t.id, type: 'topic', col: 'source', icon: 'bulb', title: t.query, sub: 'Тема · ' + FW.brandName(t.brand_id),
        tone, state, data: t, to: 'scout',
        stats: [[t.shots_clean, FW.plural(t.shots_clean, 'чистий кадр', 'чисті кадри', 'чистих кадрів'), t.shots_clean < (t.min_clean_shots || 1) ? 'warn' : ''],
          auto && [t.posts_per_day, 'на добу']],
        quick: ['play', 'Створити відео за темою', () => FW.generate(t)] };
    });
    out.push(...(D.feeds?.feeds || []).filter(own).map(f => {
      const fresh = (D.feeds.items || []).filter(i => i.feed_id === f.id && i.status === 'NEW').length;
      const on = f.status === 'ACTIVE' && f.brand_active;
      return { id: 'feed:' + f.id, type: 'feed', col: 'source', icon: 'rss', title: FW.label(f.provider) + (f.target ? ' · ' + f.target : ''),
        sub: 'Стрічка · ' + FW.brandName(f.brand_id), tone: on ? 'ok' : 'warn', data: f, to: 'scout',
        state: on ? f.last_polled_at ? 'Оновлено ' + FW.when(f.last_polled_at) : 'Ще не оновлювалася' : 'На паузі',
        stats: [[fresh, FW.plural(fresh, 'свіжа ідея', 'свіжі ідеї', 'свіжих ідей')]],
        quick: ['refresh', 'Оновити стрічки зараз', () => FW.pollFeeds()] };
    }));
    out.push(...list('channels').filter(own).map(c => {
      const on = !c.paused && c.brand_active;
      return { id: 'donor:' + c.id, type: 'donor', col: 'source', icon: c.platform, title: FW.donorName(c), sub: 'Канал-донор · ' + FW.brandName(c.brand_id),
        tone: on ? 'ok' : 'warn', data: c, to: 'import',
        state: on ? c.last_polled_at ? 'Перевірено ' + FW.when(c.last_polled_at) : 'Ще не перевірявся' : 'На паузі',
        stats: [[c.poll_interval_min, 'хв між перевірками']],
        quick: ['refresh', 'Перевірити канали зараз', () => FW.act('channels/poll', {}, 'Перевірку каналів запущено')] };
    }));
    if (!out.length) out.push({ id: 'add:topic', type: 'ghost', col: 'source', icon: 'plus', title: 'Додайте тему',
      sub: 'Ферма знайде кадри й напише сценарій', run: () => FW.topicForm(FW.placed('topic')), to: 'scout' });
    return out;
  }

  function stages() {
    const vars = list('variants').filter(v => FW.inBrand(v.brand_id));
    const own = topics().filter(t => FW.inBrand(t.brand_id));
    const count = test => vars.filter(test).length;
    const clean = FW.sum(own, 'shots_clean');
    const drafts = count(v => v.storyboard_hold);
    const waiting = count(v => v.status === 'MUTATED' && !v.storyboard_hold);
    const review = count(v => v.status === 'REVIEW_BUFFER');
    const voiced = count(v => v.tts_duration_sec > 0);
    const ready = count(v => v.has_video);
    const scripts = count(v => v.status !== 'PENDING' && v.status !== 'MUTATING' && FW.json(v.script_json).hook_text);
    const donors = list('sources');
    const clips = list('clips').filter(c => c.status === 'READY').length;
    const stage = (id, icon, sub, stats, more = {}) => ({ id, type: 'stage', col: id, icon, title: FW.STAGES[id], sub, stats, tone: '', data: {}, ...more });
    return [
      stage('scout', 'search', 'Футаж і Vision', [[clean, FW.plural(clean, 'чистий кадр', 'чисті кадри', 'чистих кадрів')]]),
      stage('import', 'download', 'Завантаження й мова', [[donors.length, FW.plural(donors.length, 'донор', 'донори', 'донорів')],
        clips > 0 && [clips, FW.plural(clips, 'фрагмент', 'фрагменти', 'фрагментів')]]),
      stage('script', 'script', D.info?.llm_model || 'Мовна модель', [[scripts, FW.plural(scripts, 'сценарій', 'сценарії', 'сценаріїв')],
        drafts > 0 && [drafts, FW.plural(drafts, 'чернетка', 'чернетки', 'чернеток'), 'blue']]),
      stage('voice', 'mic', 'Синтез голосу', [[voiced, 'озвучено'], waiting > 0 && [waiting, 'у черзі', 'blue']]),
      stage('render', 'film', 'FFmpeg 9:16', [[ready, FW.plural(ready, 'ролик', 'ролики', 'роликів')]]),
      stage('qc', 'quality', 'Перевірка файлу', [[count(v => v.qc_status === 'PASSED'), 'пройшли'],
        review > 0 && [review, FW.plural(review, 'чекає на вас', 'чекають на вас', 'чекають на вас'), 'warn']], { tone: review ? 'warn' : '' })
    ];
  }

  function channels() {
    const own = list('accounts').filter(a => FW.inBrand(a.brand_id) && a.account_status !== 'BANNED');
    const out = own.filter(a => FW.accountNode(a.id) === 'acc:' + a.id).map(a => {
      const next = FW.nextPost([a.id]);
      const active = FW.activeAccount(a);
      const state = a.account_status === 'COOLDOWN' ? 'На паузі' : FW.needsLogin(a) ? FW.label(a.session_status) :
        FW.shielded(a) ? 'Захисна пауза' : a.account_status === 'WARMING_UP' ? 'Прогрів каналу' : active ? 'Сесія активна' : 'На паузі';
      return { id: 'acc:' + a.id, type: 'channel', col: 'channel', icon: a.platform, title: a.handle, sub: FW.label(a.platform) + ' · ' + FW.brandName(a.brand_id),
        tone: a.account_status === 'WARMING_UP' || !active ? 'warn' : 'ok', state, data: a, shield: FW.shielded(a),
        stats: [next ? [FW.when(next.scheduled_at), 'наступний пост'] : ['', 'Немає запланованих постів']] };
    });
    for (const d of devices()) {
      const mine = own.filter(a => FW.deviceOf(a)?.id === d.id && a.publish_mode === 'adb_android');
      if (FW.brand && !mine.length) continue;
      out.push({ id: 'dev:' + d.id, type: 'phone', col: 'channel', idle: !mine.length, icon: 'phone', title: d.label || d.model || 'Телефон', data: d, accounts: mine,
        sub: [d.model, d.geo_tag].filter(Boolean).join(' · '), tone: { ONLINE: 'ok', BUSY: 'blue', PAUSED: 'warn' }[d.status] || '',
        state: FW.label(d.status), next: FW.nextPost(mine.map(a => a.id)), stats: [] });
    }
    const manual = own.filter(a => a.publish_mode === 'manual_outbox');
    if (manual.length) {
      const ready = FW.ofBrand(D.publications).filter(p => p.status === 'EXPORTED').length;
      out.push({ id: 'outbox', type: 'outbox', col: 'channel', icon: 'inbox', title: 'Ручна публікація', tone: ready ? 'warn' : 'ok',
        sub: FW.count(manual.length, 'канал', 'канали', 'каналів'), state: ready ? 'Чекають завантаження' : 'Пакетів немає', data: {}, accounts: manual,
        stats: [[ready, FW.plural(ready, 'готовий пакет', 'готові пакети', 'готових пакетів')]] });
    }
    if (!out.length) out.push({ id: 'add:channel', type: 'ghost', col: 'channel', icon: 'plus', title: 'Підключіть канал',
      sub: 'YouTube, TikTok, Instagram або телефон', run: () => FW.accountForm(FW.brand || null, FW.placed('account')) });
    return out;
  }

  function analytics() {
    const videos = (D.analytics?.videos || []).filter(v => FW.inBrand(v.brand_id));
    const { profit, income } = FW.brand ? {} : FW.finances(D.economics);
    const known = videos.some(v => v.views != null);
    const clicks = videos.some(v => v.clicks_known);
    const guarded = list('accounts').filter(a => FW.inBrand(a.brand_id) && FW.activeAccount(a) && FW.shielded(a)).length;
    const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
    return { id: 'analytics', type: 'analytics', col: 'analytics', icon: 'chart', title: 'Аналітика та Shield',
      sub: FW.count(videos.length, 'публічне відео', 'публічні відео', 'публічних відео'), tone: guarded ? 'warn' : videos.length ? 'ok' : '',
      state: guarded ? 'На захисній паузі · ' + guarded : videos.length ? 'Охоплення в нормі' : 'Чекаємо на перші публікації', data: {},
      stats: [[known ? compact.format(FW.sum(videos, 'views')) : '—', 'переглядів'],
        [clicks ? compact.format(FW.sum(videos, 'clicks')) : '—', 'кліків'],
        (profit != null || income > 0) && [FW.money(profit ?? income), profit != null ? 'прибуток' : 'дохід']] };
  }

  FW.buildGraph = () => {
    const src = sources(), out = channels();
    const nodes = [...src, ...stages(), ...out, analytics()];
    const edges = [
      ...src.map(n => [n.id, n.to, n.type === 'ghost' ? 'ghost' : '']),
      ['scout', 'script'], ['import', 'script'], ['script', 'voice'], ['voice', 'render'], ['render', 'qc'],
      ...out.map(n => ['qc', n.id, n.type === 'ghost' || n.idle ? 'ghost' : '']),
      ...out.map(n => [n.id, 'analytics', n.type === 'ghost' || n.idle ? 'ghost' : '']),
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
      n.stats = (n.stats || []).filter(Boolean);
      if (n.trouble) n.tone = n.trouble.tone;
      if (n.live) n.tone = 'blue';
    }
    return { nodes, edges, active, trouble };
  };
})();
