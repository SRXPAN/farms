'use strict';
// Missions on the farm canvas: badges of the channel and phone cards (block «3. Публікація»), the mission
// block of their inspector panels and the priorities of the live queue strip. Data: D.missions
// (/api/missions, loaded with the canvas) and /api/missions/queue (polled together with the strip).
(() => {
  const { el, box, data: D } = FW;
  const M = FW.missions;
  // States the card computes worse than the core: the core's single state wins for them.
  const HONEST = { banned: 'bad', needs_login: 'warn', needs_action: 'warn', paused: 'warn', new: '' };
  const EVENTS = {
    mission: ['Місія', 'info'], campaign_start: ['Кампанія', 'info'], campaign_end: ['Кампанію завершено', 'OK'],
    ban: ['Бан', 'error'], recovery: ['Відновлення', 'OK'], proxy_burned: ['Проксі', 'error'],
    guard_reject: ['Відмова', 'error'], guard_hold: ['Затримка', 'warning']
  };

  let source = null, byChannel = new Map();
  const row = id => {
    if (D.missions !== source) {
      source = D.missions;
      byChannel = new Map((source?.channels || []).map(ch => [ch.channel_id, ch]));
    }
    return byChannel.get(id) || null;
  };
  const handleOf = id => (D.accounts || []).find(a => a.id === id)?.handle || '';
  const stop = e => e.stopPropagation();

  // The quick way out of a ban: a text button that never starts a drag, a pick or a studio.
  function fixButton(channelId) {
    const b = el('button', { type: 'button', class: 'mission-fix', title: 'Новий проксі й акаунт для заблокованого каналу',
      onpointerdown: stop, ondblclick: stop, onclick: e => { stop(e); M.openRecovery(channelId); } }, 'Замінити проксі →');
    b.dataset.ui = '';
    return b;
  }

  // ---------- canvas cards ----------
  function channelInfo(n) {
    const r = row(n.data.id);
    if (!r) return;
    const banned = r.state === 'banned';
    n.mission = banned ? { bannedId: r.channel_id, priority: 0, proxy: r.proxy_status }
      : { priority: r.priority, mission: r.mission, campaign: r.campaign, proxy: r.proxy_status };
    if (Object.hasOwn(HONEST, r.state)) {
      n.state = M.stateText(r.state);
      n.tone = HONEST[r.state];
    }
    if (banned) n.line = 'Публікації зупинено';
  }
  // A phone serves its most urgent channel first; a ban of any of its channels shows on the phone.
  function phoneInfo(n) {
    const rows = (n.accounts || []).map(a => row(a.id)).filter(Boolean);
    if (!rows.length) return;
    const top = rows.filter(r => r.state !== 'banned').sort((a, b) => a.priority - b.priority)[0];
    const banned = rows.find(r => r.state === 'banned');
    n.mission = { priority: top?.priority || 0, mission: top?.mission || '', bannedId: banned?.channel_id || '' };
  }
  function cardRow(info) {
    if (info.bannedId && !info.priority) return box('node-mission', M.bannedBadge(), fixButton(info.bannedId));
    const parts = [M.badge(info.priority, info.bannedId ? null : info.mission)];
    if (info.bannedId) parts.push(M.bannedBadge(), fixButton(info.bannedId));
    else if (info.campaign) parts.push(M.campaignBar(info.campaign, true));
    return box('node-mission', parts);
  }

  // ---------- inspector ----------
  function campaignLines(c) {
    const every = Number(c.every_n_videos) > 1 ? `Кожне ${c.every_n_videos}-те відео · ` : '';
    return [M.campaignBar(c), el('small', { class: 'mission-note' }, every + 'Після завершення → ' + M.label(c.return_mission))];
  }
  function channelPanel(host) {
    const r = row(host.dataset.channel);
    if (!r) return [];
    if (r.state === 'banned') {
      return [box('mission-row', M.bannedBadge(), FW.btn('Замінити проксі →', () => M.openRecovery(r.channel_id), 'chain', 'small')),
        r.banned_reason && el('small', { class: 'mission-note' }, FW.human(r.banned_reason))];
    }
    return [box('mission-row', host.dataset.state && M.stateBadge(r.state), M.badge(r.priority, r.mission),
      !r.campaign && r.mission !== r.base_mission && el('small', { class: 'mission-note' }, 'Базова: ' + M.label(r.base_mission))),
    ...(r.campaign ? campaignLines(r.campaign) : [])];
  }
  function phonePanel(host) {
    const rows = host.dataset.accounts.split(' ').map(row).filter(Boolean);
    const top = rows.filter(r => r.state !== 'banned').sort((a, b) => a.priority - b.priority)[0];
    const banned = rows.filter(r => r.state === 'banned');
    if (!top && !banned.length) return [];
    return [box('mission-row', top && M.badge(top.priority, top.mission), top && el('small', { class: 'mission-note' }, 'Першим у черзі: ' + handleOf(top.channel_id)),
      banned.length > 0 && M.bannedBadge(), banned.length > 0 && FW.btn('Замінити проксі →', () => M.openRecovery(banned[0].channel_id), 'chain', 'small')),
    banned.length > 1 && el('small', { class: 'mission-note' }, 'Заблоковано: ' + banned.map(r => handleOf(r.channel_id)).join(', '))];
  }
  // Refills in place when the data changes, so a background poll never rebuilds the whole panel.
  function fill(host) {
    const key = JSON.stringify((host.dataset.channel || host.dataset.accounts || '').split(' ').map(row));
    if (key === host.key) return;
    host.key = key;
    const parts = (host.dataset.channel ? channelPanel(host) : phonePanel(host)).filter(Boolean);
    host.hidden = !parts.length;
    host.replaceChildren(...(parts.length ? [el('h3', {}, 'Місія'), ...parts] : []));
  }
  function panel(attrs) {
    const host = el('div', { ...attrs, class: 'section mission-panel' });
    fill(host);
    return host;
  }
  FW.on('health', () => { for (const host of document.querySelectorAll('.mission-panel')) fill(host); });

  // ---------- live queue strip ----------
  const queueTitle = item => FW.human(item.title || '') || (item.kind === 'publication' ? 'Публікація' : item.kind === 'source' ? 'Джерело' : 'Відео');
  function queueRow(item) {
    const where = item.kind === 'publication'
      ? [FW.label(item.platform, ''), item.handle].filter(Boolean).join(' ')
      : [FW.label(item.status, ''), item.brand_name || (item.kind === 'source' ? 'Донор' : '')].filter(Boolean).join(' · ');
    const at = item.kind === 'publication' ? FW.when(item.at) : '';
    const title = [queueTitle(item), 'P' + item.priority + (item.mission ? ' · ' + M.label(item.mission) : '')].join('\n');
    return el('div', { class: 'schema-console-task', title }, M.badge(item.priority, null, { class: 'tiny' }),
      el('span', { class: 'schema-console-title ellipsis' }, queueTitle(item)),
      el('small', { class: 'ellipsis' }, [where, at].filter(Boolean).join(' · ')));
  }

  FW.missionNodes = {
    row,
    // Called by FW.buildGraph before edges and trouble: mission badges and the honest state of cards.
    decorate(nodes) {
      for (const n of nodes) {
        if (n.type === 'channel') channelInfo(n);
        else if (n.type === 'phone') phoneInfo(n);
      }
    },
    banned: n => n.type === 'channel' && Boolean(n.mission?.bannedId),
    // The body of a channel or phone card: a 16px mission line above the chips when the data is known.
    body: (n, chips) => n.mission ? box('node-body has-mission', cardRow(n.mission), chips) : box('node-body', chips),
    proxyChip: n => n.mission?.proxy === 'burned' && el('span', { class: 'node-chip ellipsis bad', title: 'Проксі позначено як спалений' }, 'Спалений проксі'),
    // honest: the panel header shows a raw account status, so the block repeats the core's state.
    channelPanel: (id, honest = false) => panel({ 'data-channel': id, 'data-state': honest ? '1' : null }),
    phonePanel: accounts => accounts.length ? panel({ 'data-accounts': accounts.map(a => a.id).join(' ') }) : null,
    lineBadge(id) {
      const r = row(id);
      if (!r) return null;
      return r.state === 'banned' ? M.bannedBadge() : M.badge(r.priority, r.mission);
    },
    // «P1 2 · P2 3»: only the priorities that wait, as tiny badges.
    queueCounts(snap) {
      const counts = snap?.queue?.counts || {};
      return [1, 2, 3, 4].filter(p => counts['P' + p] > 0).map(p => el('span', { class: 'queue-prio' },
        M.badge(p, null, { class: 'tiny' }),
        el('span', { class: 'num', title: `Пріоритет P${p}: ${FW.count(counts['P' + p], 'задача', 'задачі', 'задач')}` }, counts['P' + p])));
    },
    queueRows(snap) {
      if (!snap?.queue) return null;
      const items = snap.queue.items || [];
      if (!items.length) return [el('small', { class: 'schema-console-empty' }, 'Черга порожня')];
      const rows = items.map(queueRow);
      const rest = (snap.queue.total || 0) - items.length;
      if (rest > 0) rows.push(el('small', { class: 'schema-console-empty' }, 'Ще ' + FW.count(rest, 'задача', 'задачі', 'задач')));
      return rows;
    },
    // Journal lines of the channels for the strip, in the same shape as the logs. A ban or a recovery
    // made in this session is already in the server log, so its journal twin stays out.
    eventEntries(snap, logs = []) {
      const logged = (handle, stamp) => handle && logs.some(l => Math.abs(Date.parse(l.at) - Date.parse(stamp)) < 10000 &&
        String(l.message || '').includes(handle.replace(/^@/, '')));
      return (snap?.events || []).map(ev => {
        const [kind, level] = EVENTS[ev.kind] || ['Канал', 'info'];
        const handle = handleOf(ev.channel_id), message = FW.human(ev.message || ''), stamp = ev.created_at || '';
        if (['ban', 'recovery'].includes(ev.kind) && logged(handle, stamp)) return null;
        const who = handle && !message.includes(handle) ? handle : '';
        return { stamp, level, time: FW.date(stamp, { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
          title: [kind, who, message].filter(Boolean).join(' · ') };
      });
    }
  };
})();
