'use strict';
// The side panel of the selected node: current process, actions, details and its own journal.
(() => {
  const { el, box, btn, icon, small } = FW;
  FW.INSPECTOR = 420;
  let host, head, flow, body, current = null, stamp = '', ticket = 0, arriving = 0, headKey = '', flowKey = '';

  FW.inspectorHost = () => {
    head = box('inspector-top');
    flow = el('nav', { class: 'inspector-flow', 'aria-label': 'Потік ноди' });
    body = box('inspector-body');
    host = el('aside', { id: 'inspector', 'aria-label': 'Інспектор', inert: true }, head, flow, body);
    host.addEventListener('keydown', e => { if (e.key === 'Escape') FW.closeInspector(); });
    return host;
  };
  FW.studioNode = (target, extra = {}) => {
    if (typeof target === 'string') {
      const node = FW.canvas?.node(target);
      if (node) return FW.openNodeStudio(node, extra);
      const [kind, key] = target.split(':');
      const mapped = { topic: { type: 'scout', topic: key }, feed: { type: 'sources', feed: key },
        donor: { type: 'sources', donor: key }, acc: { type: 'channel', id: key }, dev: { type: 'phone', id: key } }[kind];
      return FW.openNodeStudio(mapped || { type: target, brand: FW.brand || '' }, extra);
    }
    return FW.openNodeStudio(target, extra);
  };
  const isOpen = () => host?.classList.contains('open');

  // Brands are a filter, not a step of the pipeline, so they have a panel without a card.
  // Channels inside a phone or the outbox open the same panel as browser channels.
  function panelNode(id) {
    const node = FW.canvas.node(id);
    if (node) return node;
    const [type, key] = id.split(':');
    if (type === 'brands') return { id, type, icon: 'layers', title: 'Бренди', data: {} };
    const brand = type === 'brand' && (FW.data.brands || []).find(b => b.id === key);
    if (brand) {
      const on = brand.status === 'ACTIVE';
      return { id, type: 'brand', icon: 'layers', title: brand.name, data: brand, tone: on ? 'ok' : 'warn', state: on ? 'Активний' : 'Пауза' };
    }
    const account = type === 'acc' && (FW.data.accounts || []).find(a => a.id === key);
    if (!account) return null;
    const items = FW.issues().filter(i => i.node === FW.accountNode(key) && i.subject === account.handle);
    // The core's single state (0025) wins over the raw account status, so the head never contradicts the body.
    const m = FW.missionNodes?.row(key);
    const fine = m ? ['active', 'warmup'].includes(m.state) : account.account_status === 'ACTIVE';
    return { id, type: 'channel', icon: account.platform, title: account.handle, data: account, trouble: items.length ? { tone: 'bad', items } : null,
      tone: items.length || m?.state === 'banned' ? 'bad' : fine ? 'ok' : 'warn',
      state: m ? FW.missions.stateText(m.state) : FW.label(account.account_status) };
  }
  const viewOf = node => FW.inspectors[node.type === 'stage' ? node.id : node.type];
  const subtitle = ({ type, data: d }) => ({
    topic: () => FW.brandName(d.brand_id), feed: () => FW.brandName(d.brand_id), donor: () => FW.brandName(d.brand_id),
    channel: () => FW.label(d.platform) + ' · ' + FW.brandName(d.brand_id), phone: () => [d.model, d.geo_tag].filter(Boolean).join(' · '),
    brand: () => d.niche + ' · ' + FW.label(d.language) })[type]?.();

  // The node «Сценарій» knows its job from the core, the other nodes from their events.
  const liveOf = node => {
    const job = node.id === 'script' && FW.scriptState().job;
    return job ? { subject: FW.human(job.title), label: job.stage_label, pct: job.progress_pct } : node.live;
  };
  function liveRow(node, { label, pct, subject }) {
    const percent = pct != null && el('b', {}, Math.round(pct) + '%');
    const bar = el('progress', { max: 100, value: pct == null ? null : Math.round(pct), 'aria-label': 'Прогрес' });
    if (node.id !== 'script') {
      return box('inspector-live', box('split', el('span', { class: 'ellipsis' }, [subject, label].filter(Boolean).join(' · ')), percent), bar);
    }
    // A long title is cut on its own line, the stage is always whole. The bar of a job is in the body, next to the button.
    return box('inspector-live', subject && el('strong', { class: 'ellipsis', title: subject }, subject), box('split live-stage', el('span', {}, label), percent),
      !FW.scriptState().job && bar);
  }

  function drawHead(node) {
    const live = liveOf(node);
    const state = live ? ['Працює', 'blue'] : node.trouble ? [node.trouble.items[0].short, node.trouble.tone] : node.state && [node.state, node.tone];
    const sub = subtitle(node);
    const items = (node.trouble?.items || []).filter(i => !i.shown.split(' ').includes(node.type === 'stage' ? node.id : node.type));
    // Polling calls this every few seconds. The same content keeps its elements, focus and references.
    const key = JSON.stringify([node.id, node.title, node.icon, state, sub, live && [live.label, live.subject, live.pct],
      items.map(i => [i.short, i.subject, i.detail, i.action]), node.data?.updated_at, node.data?.query,
      node.data?.autopilot_enabled, node.data?.posts_per_day, node.data?.min_clean_shots, node.data?.angle_brief, node.data?.search_modifiers]);
    if (key === headKey) return;
    headKey = key;
    const headActions = (viewOf(node)?.headActions?.(node) || []).flat().filter(Boolean);
    const parts = [box('inspector-head', el('span', { class: 'node-icon' }, icon(node.icon, 18)),
      box('grow', el('h2', { class: 'ellipsis', title: node.title }, node.title), (sub || state) && box('inspector-state', state && FW.pill(...state), sub && el('small', { class: 'ellipsis' }, sub))),
      ...headActions,
      FW.hasNodeStudio(node) && btn('Студія', () => FW.openNodeStudio(node, FW.studioAim?.id === node.id ? FW.studioAim.target : {}), 'sliders', 'small', { title: 'Відкрити студію ноди' }),
      FW.ib('Закрити', 'close', () => FW.closeInspector()))];
    if (live) parts.push(liveRow(node, live));
    const single = ['topic', 'feed', 'donor', 'channel'].includes(node.type);
    for (const item of items.slice(0, 3)) {
      const text = [(items.length > 1 || !item.detail) && item.short, !single && item.subject, item.detail].filter(Boolean).join(' · ');
      parts.push(box('trouble ' + item.tone, el('i', { class: 'dot ' + item.tone }), el('span', { class: 'grow clamp', title: text }, text),
        item.run && btn(item.action, item.run, null, 'small')));
    }
    head.replaceChildren(...parts);
  }
  const FLOW_ROLES = {
    topic: 'Тема', feed: 'Стрічка', donor: 'Донор', scout: 'Кадри', import: 'Імпорт',
    script: 'Сценарій', voice: 'Озвучка', render: 'Монтаж', qc: 'Якість',
    channel: 'Канал', phone: 'Телефон', outbox: 'Вихід', analytics: 'GeoROI', brand: 'Бренд', brands: 'Бренди'
  };
  const shortChip = title => {
    const words = String(title || 'Нода').trim().split(/[\s·/]+/).filter(Boolean).slice(0, 2);
    let label = words.join(' ') || 'Нода';
    if (label.length > 14) label = label.slice(0, 13).trimEnd() + '…';
    return label;
  };
  const goNode = id => {
    if (typeof FW.canvas?.focusNode === 'function') FW.canvas.focusNode(id, { open: true });
    else if (typeof FW.canvas?.open === 'function') FW.canvas.open(id);
    else FW.openNode?.(id);
  };
  function drawFlow(node) {
    const noFlow = ['brands', 'brand'].includes(node.type);
    flow.hidden = noFlow;
    if (noFlow) { flowKey = ''; return; }
    const state = FW.canvas?.getState?.() || FW.buildGraph?.() || { nodes: [], edges: [] };
    const byId = new Map((state.nodes || []).map(n => [n.id, n]));
    const graphId = byId.has(node.id) ? node.id : (node.type === 'channel' && node.data?.id ? FW.accountNode?.(node.data.id) : node.id);
    const pick = ids => [...new Set(ids)].map(id => byId.get(id)).filter(n => n && n.type !== 'ghost');
    const upstream = pick((state.edges || []).filter(e => e.to === graphId).map(e => e.from));
    const downstream = pick((state.edges || []).filter(e => e.from === graphId).map(e => e.to));
    const role = FLOW_ROLES[node.type === 'stage' ? node.id : node.type] || 'Нода';
    const tone = liveOf(node) ? 'blue' : (node.tone || 'blue');
    const key = JSON.stringify([node.id, role, tone, upstream.map(n => [n.id, n.title]), downstream.map(n => [n.id, n.title])]);
    if (key === flowKey) return;
    flowKey = key;
    // The script takes from every column, so its inputs are all named instead of «+1».
    const shown = node.id === 'script' ? Infinity : 2;
    const renderChips = list => {
      if (!list.length) return el('small', { class: 'flow-empty' }, '—');
      return box('flow-chips',
        list.slice(0, shown).map(n => btn(el('span', { class: 'ellipsis' }, shortChip(n.title)), () => goNode(n.id), n.icon, 'small flow-chip', { title: n.title })),
        list.length > shown && el('small', { class: 'flow-more', title: list.slice(shown).map(n => n.title).join(', ') }, '+' + (list.length - shown)));
    };
    const currentPill = FW.pill(role, tone);
    currentPill.classList.add('flow-current');
    flow.replaceChildren(
      box('flow-slot', el('small', { class: 'flow-label' }, 'Вхід'), renderChips(upstream)),
      box('flow-slot flow-center', el('small', { class: 'flow-label' }, 'Дія'), currentPill),
      box('flow-slot', el('small', { class: 'flow-label' }, 'Вихід'), renderChips(downstream))
    );
  }
  const signature = n => JSON.stringify([n.line, n.state, Boolean(n.live), n.trouble?.items.map(i => i.title), n.data?.updated_at, n.data?.status,
    n.data?.query, n.data?.autopilot_enabled, n.data?.posts_per_day, n.data?.min_clean_shots, n.data?.angle_brief, n.data?.search_modifiers, viewOf(n)?.signature?.(n)]);

  function quickTrigger(node, existing) {
    if (existing.some(a => a?.classList?.contains('primary'))) return null;
    const key = node.type === 'stage' ? node.id : node.type;
    const busy = Boolean(FW.run?.running);
    if (key === 'voice' || key === 'render' || key === 'outbox') {
      const runBtn = FW.primary('Запустити зараз', () => FW.act('run', { dry_run: false }, 'Обробку запущено'), 'play');
      runBtn.disabled = busy;
      return runBtn;
    }
    if (key === 'qc') {
      const own = (FW.data.variants || []).filter(v => FW.inBrand(v.brand_id));
      const hasVideo = own.some(v => v.has_video);
      // While videos wait for review, «Схвалити» is the one main action of the panel.
      const waiting = own.some(v => v.status === 'REVIEW_BUFFER' && v.has_video);
      const qcBtn = btn('Запустити зараз', () => FW.act('studio/qc-check', { variant_id: '', brand_id: FW.brand || '' }, 'Замір QC оновлено'), 'play', waiting ? '' : 'primary');
      qcBtn.disabled = !hasVideo;
      return qcBtn;
    }
    return null;
  }

  const eventCount = node => 'Події · ' + FW.live.filter(FW.entryOf(node.id)).length;
  function journal(node) {
    const match = FW.entryOf(node.id);
    if (['scout', 'import', 'script'].includes(node.id)) {
      // The list appends new entries itself, countJournal keeps the number in step.
      const log = FW.detail(el('span', { class: 'journal-count' }, eventCount(node)), FW.eventList({ compact: true, match }));
      log.classList.add('node-journal');
      log.firstElementChild.dataset.key = 'events';
      return log;
    }
    if (node.type === 'topic') {
      const count = FW.live.filter(match).length;
      return FW.detail('Події · ' + count, count ? FW.eventList({ compact: true, match }) : FW.none('Ще немає подій'));
    }
    if (!FW.live.some(match)) return null;
    return FW.section('Події', FW.eventList({ compact: true, match }));
  }
  function countJournal(node) {
    const count = body.querySelector('.journal-count');
    if (count) count.textContent = eventCount(node);
  }
  // Parts with a data-key are the same part after a redraw, whatever numbers they show.
  const partKey = item => item?.dataset.key || item?.textContent;
  async function drawBody(node, keep) {
    const mine = ++ticket;
    const view = viewOf(node);
    const top = body.scrollTop;
    const opened = keep ? [...body.querySelectorAll('details[open] > summary')].map(partKey) : [];
    try {
      const parts = (await view.body(node)).flat().filter(Boolean);
      if (mine !== ticket) return;
      FW.stopMiniPlayer();
      const rawActions = (view.actions?.(node) || []).filter(Boolean);
      const trigger = quickTrigger(node, rawActions);
      const actions = [trigger, ...rawActions].filter(Boolean);
      const ids = view.ids?.(node);
      const focused = keep && body.contains(document.activeElement) && document.activeElement.dataset.key;
      body.replaceChildren(...[actions.length && box('inspector-actions', actions), ...parts, journal(node), ids && FW.ids(...ids)].filter(Boolean));
      FW.enhanceSelects?.(body);
      for (const summary of body.querySelectorAll('details > summary')) {
        if (opened.includes(partKey(summary))) summary.parentElement.open = true;
      }
      if (focused) body.querySelector(`[data-key="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
      body.scrollTop = keep ? top : 0;
    } catch (error) {
      if (mine === ticket) body.replaceChildren(FW.failure(error, () => drawBody(node, false)));
    }
  }

  FW.inspect = async (id, given = null) => {
    const node = given || panelNode(id);
    if (!node || !viewOf(node)) return FW.closeInspector();
    const same = current === id && isOpen();
    current = id;
    stamp = signature(node);
    host.inert = false;
    // The second click of a double click on a card under the panel must reach the card.
    if (!host.classList.contains('open')) {
      host.classList.add('arriving');
      clearTimeout(arriving);
      arriving = setTimeout(() => host.classList.remove('arriving'), 400);
    }
    host.classList.add('open');
    document.getElementById('view-canvas').classList.add('inspecting');
    drawHead(node);
    drawFlow(node);
    if (!same) body.replaceChildren(FW.skeleton(2));
    await drawBody(node, same);
  };
  FW.closeInspector = () => {
    if (!isOpen()) return;
    const card = document.querySelector(`.node[data-node="${CSS.escape(current || '')}"]`);
    host.classList.remove('open');
    host.inert = true;
    document.getElementById('view-canvas').classList.remove('inspecting');
    ticket++;
    current = null;
    FW.stopMiniPlayer();
    FW.canvas.select(null);
    // A closed panel holds nothing: no hidden selects for a screen reader, no stale references.
    headKey = '';
    flowKey = '';
    setTimeout(() => { if (!isOpen()) { head.replaceChildren(); flow.replaceChildren(); body.replaceChildren(); } }, 200);
    card?.focus({ preventScroll: true });
  };
  // Cheap update on every event: the header and the current process.
  FW.inspectorLive = () => {
    const node = current && isOpen() && panelNode(current);
    if (node) { drawHead(node); drawFlow(node); countJournal(node); }
  };
  FW.refreshInspector = async (force = false) => {
    if (!current || !isOpen()) return;
    const node = panelNode(current);
    if (!node) return FW.closeInspector();
    drawHead(node);
    drawFlow(node);
    const key = signature(node);
    if (!force && (key === stamp || viewOf(node)?.editable !== false && FW.editing(body))) return;
    stamp = key;
    await drawBody(node, true);
  };

  // ---------- shared blocks ----------
  FW.section = (title, ...content) => box('section', title && (typeof title === 'string' ? el('h3', {}, title) : title), content);
  // Recent videos of a node: the first one plays in place with its subtitles.
  FW.videoDeck = videos => {
    const list = videos.filter(v => v.has_video || v.has_cover).slice(0, 12);
    if (!list.length) return null;
    const stage = box('deck-stage');
    const strip = box('deck-strip');
    async function show(v, play) {
      FW.stopMiniPlayer();
      for (const item of strip.children) item.classList.toggle('active', item.dataset.id === v.id);
      stage.replaceChildren(await FW.miniPlayer(v, play));
    }
    strip.append(...list.map(v => el('button', { type: 'button', 'data-id': v.id, class: 'deck-item', title: FW.videoName(v), onclick: () => show(v, true) },
      FW.preview(v, FW.videoName(v)))));
    show(list[0], false);
    return box('deck', stage, list.length > 1 && strip);
  };
  FW.none = text => small(text || 'Порожньо');
})();
