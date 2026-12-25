'use strict';
// Missions and queue priorities (0025): one vocabulary for the channel and phone studios, the canvas
// and the queue strip. Every value comes from /api/missions or /api/channels/{id}/passport.
(() => {
  const { el } = FW;
  const MISSIONS = {
    client_order: { short: 'Клієнт', label: 'Замовлення клієнта', p: 1, note: 'Поза чергою: інтеграція або CTA клієнта' },
    own_product: { short: 'Продукт', label: 'Свій продукт', p: 2, note: 'Ніша й посилання на свій продукт' },
    growth: { short: 'Ріст', label: 'Ріст / Охоплення', p: 3, note: 'Чистий нішевий контент без реклами' },
    warmup: { short: 'Прогрів', label: 'Прогрів', p: 4, note: 'Щадний ритм, без посилань і CTA' }
  };
  const STATES = {
    active: ['Активний', 'ok'], needs_login: ['Потрібен вхід', 'warn'], paused: ['Пауза', 'warn'],
    banned: ['Заблоковано', 'bad'], warmup: ['Прогрів', 'blue'], new: ['Новий', ''], needs_action: ['Потрібна дія', 'warn']
  };
  const PROXY = { active: ['Активний', 'ok'], burned: ['Спалений', 'bad'], disabled: ['Вимкнено', ''] };
  const TTL = 4000;
  let cache = null, cachedAt = 0, recovery = null;

  const info = id => MISSIONS[id] || MISSIONS.growth;
  const M = FW.missions = {
    ids: Object.keys(MISSIONS),
    info,
    label: id => info(id).label,
    short: id => info(id).short,
    note: id => info(id).note,
    defaultPriority: id => info(id).p,

    // "P1 · Клієнт": the priority decides who the PC serves first, the mission says why.
    badge(priority, mission, attrs = {}) {
      const p = Math.min(4, Math.max(1, Number(priority) || 3));
      const text = mission ? `P${p} · ${info(mission).short}` : `P${p}`;
      const title = mission ? `Пріоритет P${p} · ${info(mission).label}` : `Пріоритет P${p}`;
      return el('span', { ...attrs, class: `prio-badge p${p} ${attrs.class || ''}`.trim(), title }, text);
    },
    stateText: state => (STATES[state] || STATES.active)[0],
    stateBadge: state => FW.pill(...(STATES[state] || STATES.active)),
    bannedBadge: () => el('span', { class: 'ban-badge', title: 'Канал заблоковано' }, 'Бан'),
    proxyBadge: status => FW.pill(...(PROXY[status] || PROXY.active)),

    // Progress of a client campaign: "4 / 15" with a thin bar, or the deadline when there is no limit.
    campaignBar(c, compact = false) {
      if (!c) return null;
      const target = Number(c.target_videos) || 0;
      const done = Number(c.delivered_videos) || 0;
      const text = target ? `${done} / ${target}` : `${done} · до ${String(c.ends_at || '').slice(0, 10)}`;
      const bar = el('span', { class: 'mission-bar', role: 'progressbar', 'aria-label': 'Виконання кампанії',
        'aria-valuemin': 0, 'aria-valuemax': target || 1, 'aria-valuenow': target ? Math.min(done, target) : 0 });
      const fill = el('i');
      fill.style.width = target ? Math.min(100, Math.round(done / target * 100)) + '%' : '0%';
      bar.append(fill);
      return el('span', { class: 'mission-progress' + (compact ? ' compact' : ''), title: `Кампанія «${c.client_name}»: ${text}` },
        compact ? null : el('span', { class: 'mission-client ellipsis' }, c.client_name), bar, el('span', { class: 'num' }, text));
    },

    // Cached summary of all channels for the canvas and lists. Mutations call changed().
    async summary(force = false) {
      if (!force && cache && Date.now() - cachedAt < TTL) return cache;
      const data = await FW.get('missions');
      const byChannel = new Map(), byDevice = new Map();
      for (const ch of data?.channels || []) {
        byChannel.set(ch.channel_id, ch);
        if (!ch.device_id) continue;
        const cur = byDevice.get(ch.device_id) || { priority: 4, mission: ch.mission, banned: 0, channels: [] };
        if (ch.priority < cur.priority) Object.assign(cur, { priority: ch.priority, mission: ch.mission });
        if (ch.state === 'banned') cur.banned++;
        cur.channels.push(ch.channel_id);
        byDevice.set(ch.device_id, cur);
      }
      cache = { byChannel, byDevice, proxies: data?.proxies || [], missions: data?.missions || [] };
      cachedAt = Date.now();
      return cache;
    },
    peek: () => cache,
    changed(channelId) {
      cache = null;
      FW.emit('missions:changed', channelId);
    },

    // The ban recovery form lives in ban_recovery.js; any view opens it through here.
    registerRecovery: fn => { recovery = fn; },
    openRecovery(channelId, opts = {}) {
      if (!recovery) return FW.toast('Форма відновлення недоступна', 'bad');
      return recovery(channelId, opts);
    },

    // Proxy choices for a dropdown: burned and disabled keys stay visible but are marked and never preselected.
    proxyOptions(proxies, current = '') {
      return (proxies || []).map(p => {
        const tag = p.status === 'burned' ? ' · спалений' : p.status === 'disabled' ? ' · вимкнено' : !p.configured ? ' · немає в .env' : '';
        return [p.env_key, p.env_key + (p.env_key === current ? ' · поточний' : '') + tag];
      });
    }
  };
})();
