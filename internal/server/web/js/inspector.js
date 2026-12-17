'use strict';
// The live side panel of the selected node: what happens now, actions, details and its journal.
(() => {
  const { el, box, row, btn, icon, small, badge } = FW;
  FW.INSPECTOR = 420;
  let host, head, now, body, current = null, stamp = '', ticket = 0;

  FW.inspectorHost = () => {
    head = el('header', { class: 'inspector-head' });
    now = el('section', { class: 'inspector-now', 'aria-live': 'polite' });
    body = box('inspector-body');
    host = el('aside', { id: 'inspector', 'aria-label': 'Live-Інспектор', hidden: true }, head, box('inspector-scroll', now, body));
    host.addEventListener('keydown', e => { if (e.key === 'Escape') FW.closeInspector(); });
    return host;
  };

  // Brands are a filter, not a step of the pipeline, so they have a panel without a card.
  function panelNode(id) {
    const node = FW.canvas.node(id);
    if (node) return node;
    const [type, key] = id.split(':');
    if (type === 'brands') return { id, type: 'brands', icon: 'layers', title: 'Бренди', sub: 'Правила, канали та паузи', stats: [] };
    const brand = type === 'brand' && (FW.data.brands || []).find(b => b.id === key);
    const account = type === 'acc' && (FW.data.accounts || []).find(a => a.id === key);
    if (brand) {
      return { id, type: 'brand', icon: 'layers', title: brand.name, sub: brand.niche + ' · ' + FW.label(brand.language), data: brand,
        tone: brand.status === 'ACTIVE' ? 'ok' : 'warn', state: brand.status === 'ACTIVE' ? 'Бренд активний' : 'Бренд на паузі', stats: [] };
    }
    // Channels inside a phone or the outbox open the same panel as browser channels.
    if (account) {
      const trouble = FW.issues().filter(i => i.node === FW.accountNode(key) && i.title.includes(account.handle));
      return { id, type: 'channel', icon: account.platform, title: account.handle, data: account, stats: [],
        sub: FW.label(account.platform) + ' · ' + FW.brandName(account.brand_id), tone: trouble.length ? 'bad' : account.account_status === 'ACTIVE' ? 'ok' : 'warn',
        state: FW.label(account.account_status), trouble: trouble.length ? { tone: 'bad', items: trouble } : null };
    }
    return null;
  }
  const viewOf = node => FW.inspectors[node.type === 'stage' ? node.id : node.type];

  function drawHead(node) {
    const tone = node.live ? 'blue' : node.tone;
    const text = node.live ? 'У роботі' : node.trouble ? node.trouble.tone === 'bad' ? 'Потрібна увага' : 'Є зауваження' : node.state || 'Очікує';
    head.replaceChildren(el('span', { class: 'node-icon ' + node.type }, icon(node.icon, 20)),
      box('node-name', el('h2', { class: 'ellipsis', title: node.title }, node.title), el('small', { class: 'ellipsis' }, node.sub)),
      FW.ib('Закрити інспектор', 'close', () => FW.closeInspector()));
    host.dataset.tone = tone || 'idle';
    return FW.pill(text, tone, true);
  }
  function drawNow(node, state) {
    if (node.live) {
      const { label, pct, subject } = node.live;
      now.replaceChildren(box('split', el('h3', {}, 'Зараз'), state), box('now-card', el('strong', {}, subject || label),
        box('split', small(subject ? label : 'Виконуємо…'), pct != null && el('b', {}, Math.round(pct) + '%')),
        el('progress', { max: 100, value: pct == null ? null : Math.round(pct), 'aria-label': 'Прогрес' })));
      return;
    }
    const items = node.trouble?.items || [];
    now.replaceChildren(box('split', el('h3', {}, 'Зараз'), state), ...(items.length
      ? items.slice(0, 3).map(item => box('trouble ' + item.tone, icon('alert', 17),
        box('grow', el('strong', {}, item.title), small(item.detail)), item.run && btn(item.action, item.run, null, 'small')))
      : [small(viewOf(node)?.idle?.(node) || 'Активних задач немає. Нода чекає на роботу.')]),
    items.length > 3 && small('І ще ' + (items.length - 3)) || '');
  }
  const signature = n => JSON.stringify([n.stats, n.state, Boolean(n.live), n.trouble?.items.map(i => i.title), n.data?.updated_at, n.data?.status]);

  async function drawBody(node, keep) {
    const mine = ++ticket;
    const view = viewOf(node);
    const scroll = host.querySelector('.inspector-scroll');
    const top = scroll.scrollTop;
    const opened = keep ? [...body.querySelectorAll('details[open] > summary')].map(s => s.textContent) : [];
    if (!keep) body.replaceChildren(FW.skeleton(2));
    try {
      const parts = (await view.body(node)).flat().filter(Boolean);
      if (mine !== ticket) return;
      FW.stopMiniPlayer();
      const actions = (view.actions?.(node) || []).filter(Boolean);
      const log = FW.eventList({ compact: true, match: FW.entryOf(node.id), empty: 'Подій цієї ноди поки немає. Вони з’являться тут наживо.' });
      body.replaceChildren(...[actions.length && box('inspector-actions', actions), ...parts,
        view.log !== false && box('section', box('split', el('h3', {}, 'Події ноди'), el('span', { class: 'live-mark' }, el('i', { class: 'dot ok' }), 'наживо')), log)]
        .filter(Boolean));
      for (const summary of body.querySelectorAll('details > summary')) {
        if (opened.includes(summary.textContent)) summary.parentElement.open = true;
      }
      scroll.scrollTop = keep ? top : 0;
    } catch (error) {
      if (mine === ticket) body.replaceChildren(FW.failure(error, () => drawBody(node, false)));
    }
  }

  FW.inspect = async (id, given = null) => {
    const node = given || panelNode(id);
    if (!node || !viewOf(node)) return FW.closeInspector();
    const same = current === id && !host.hidden;
    current = id;
    stamp = signature(node);
    host.hidden = false;
    drawNow(node, drawHead(node));
    await drawBody(node, same);
  };
  FW.closeInspector = () => {
    if (!host || host.hidden) return;
    const card = document.querySelector(`.node[data-node="${CSS.escape(current || '')}"]`);
    host.hidden = true;
    ticket++;
    FW.stopMiniPlayer();
    body.replaceChildren();
    current = null;
    FW.canvas.select(null);
    card?.focus({ preventScroll: true });
  };
  // Cheap update on every event: the header and the current process.
  FW.inspectorLive = () => {
    if (!current || host.hidden) return;
    const node = panelNode(current);
    if (node) drawNow(node, drawHead(node));
  };
  FW.refreshInspector = async (force = false) => {
    if (!current || !host || host.hidden) return;
    const node = panelNode(current);
    if (!node) return FW.closeInspector();
    drawNow(node, drawHead(node));
    const key = signature(node);
    if (!force && (key === stamp || FW.editing(body))) return;
    stamp = key;
    await drawBody(node, true);
  };

  // ---------- shared blocks ----------
  FW.section = (title, ...content) => box('section', typeof title === 'string' ? el('h3', {}, title) : title, content);
  FW.rowLine = (glyph, title, note, end) => box('line', glyph, box('grow', typeof title === 'string' ? el('strong', { class: 'ellipsis' }, title) : title,
    note && (typeof note === 'string' ? el('small', { class: 'ellipsis' }, note) : note)), end);
  // Recent videos of any node: the first one plays in place with its subtitles.
  FW.videoDeck = (videos, note) => {
    const list = videos.filter(v => v.has_video || v.has_cover).slice(0, 12);
    if (!list.length) return small(note);
    const stage = box('deck-stage');
    const strip = box('deck-strip');
    async function show(v, play) {
      FW.stopMiniPlayer();
      for (const item of strip.children) item.classList.toggle('active', item.dataset.id === v.id);
      stage.replaceChildren(await FW.miniPlayer(v, play));
    }
    strip.append(...list.map(v => el('button', { type: 'button', 'data-id': v.id, class: 'deck-item', title: FW.videoName(v),
      onclick: () => show(v, true) }, FW.preview(v, FW.videoName(v)),
    v.status === 'REVIEW_BUFFER' && el('i', { class: 'dot ' + (v.qc_status === 'FAILED' ? 'bad' : 'warn') }))));
    show(list[0], false);
    return box('deck', stage, list.length > 1 && strip);
  };
  FW.brandRow = id => {
    const brand = (FW.data.brands || []).find(b => b.id === id);
    return brand && FW.rowLine(FW.avatar(brand.name), brand.name, brand.niche + ' · ' + FW.label(brand.language),
      row(brand.status !== 'ACTIVE' && badge('PAUSED'), btn('Правила', () => FW.openNode('brand:' + id), 'sliders', 'small')));
  };
})();
