'use strict';
// The main screen: loads the farm, draws the graph and keeps it alive.
(() => {
  const { el, box, btn, by, icon, small, data: D } = FW;
  const KEYS = 'brands accounts topics feeds channels devices sources clips variants publications analytics economics maintenance zero-touch';
  const LIVE = 'accounts topics devices sources clips variants publications';
  const cards = new Map();
  let engine, wires, world, viewport, graph = null, ready = false, fitted = false, loading = null;

  const size = node => {
    const host = cards.get(node.id);
    return { w: host.offsetWidth, h: host.offsetHeight };
  };
  function rect(id) {
    const host = cards.get(id);
    return host && { x: host.at[0], y: host.at[1], w: host.offsetWidth, h: host.offsetHeight, port: host.offsetHeight / 2 };
  }
  rect.all = () => [...cards.keys()].map(rect);
  // The lowest card between two columns: the feedback loop passes below it.
  rect.floor = (from, to) => Math.max(...[...cards.values()]
    .filter(c => c.at[0] < to && c.at[0] + c.offsetWidth > from).map(c => c.at[1] + c.offsetHeight));
  function move(host, at) {
    host.at = at;
    host.style.transform = `translate(${at[0]}px, ${at[1]}px)`;
  }
  function bounds() {
    const all = rect.all();
    const x = Math.min(...all.map(r => r.x)), y = Math.min(...all.map(r => r.y)) - 34;
    const right = Math.max(...all.map(r => r.x + r.w)), bottom = Math.max(...all.map(r => r.y + r.h)) + 62;
    return { x, y, w: right - x, h: bottom - y };
  }

  function wireState(edge) {
    if (graph.active.get(edge.to)?.from.includes(edge.from)) return 'flow';
    const from = graph.nodes.find(n => n.id === edge.from), to = graph.nodes.find(n => n.id === edge.to);
    const bad = node => node.trouble?.tone === 'bad';
    if (edge.kind === 'loop') return 'idle';
    if (from.col === 'source' ? bad(from) : bad(to) && edge.from !== 'import' && to.id !== 'analytics') return 'error';
    const quiet = edge.kind === 'ghost' || (from.col === 'source' || edge.from === 'import') && from.tone !== 'ok' && from.tone !== 'blue' && !bad(from);
    return quiet ? 'muted' : 'idle';
  }

  const CAPTIONS = { source: 'Джерела та ідеї', scout: 'Виробництво', channel: 'Публікація', analytics: 'Результат' };
  function captions() {
    const at = {};
    for (const node of graph.nodes) {
      const r = rect(node.id);
      const key = CAPTIONS[node.col] ? node.col : 'scout';
      const old = at[key];
      at[key] = old ? [Math.min(old[0], r.x), Math.min(old[1], r.y)] : [r.x, r.y];
    }
    for (const label of world.querySelectorAll('.caption')) {
      const [x, y] = at[label.dataset.col] || [0, 0];
      label.style.transform = `translate(${x}px, ${y - 34}px)`;
    }
    const a = rect('analytics'), b = rect('script');
    const from = Math.min(a.x + a.w, b.x + b.w), to = Math.max(a.x, b.x);
    world.querySelector('.loop-note').style.transform =
      `translate(${(from + to) / 2}px, ${Math.max(rect.floor(Math.min(a.x, b.x), Math.max(a.x + a.w, b.x + b.w)), a.y + a.h, b.y + b.h) + 46}px) translate(-50%, -50%)`;
  }

  function draw() {
    graph = FW.buildGraph();
    const keep = new Set(graph.nodes.map(n => n.id));
    let changed = false;
    for (const [id, host] of cards) if (!keep.has(id)) { host.remove(); cards.delete(id); changed = true; }
    for (const node of graph.nodes) {
      const old = cards.get(node.id);
      const host = FW.drawNode(node, old);
      if (!old) { cards.set(node.id, host); world.append(host); changed = true; }
    }
    const at = FW.layout.positions(graph.nodes, size);
    for (const node of graph.nodes) {
      const host = cards.get(node.id);
      if (!host.classList.contains('dragging')) move(host, at[node.id]);
      host.classList.toggle('selected', node.id === FW.selected);
    }
    wires.sync(graph.edges);
    wires.draw(rect);
    wires.paint(wireState, FW.selected);
    captions();
    by('reset-layout').hidden = !FW.layout.customized;
    chips();
    return changed;
  }

  function chips() {
    const items = FW.issues();
    const bad = items.filter(i => i.tone === 'bad').length;
    const chip = by('attention');
    chip.className = 'chip ' + (bad ? 'bad' : items.length ? 'warn' : 'ok');
    chip.replaceChildren(icon(items.length ? 'bell' : 'good', 16), items.length
      ? FW.count(items.length, 'питання чекає на вас', 'питання чекають на вас', 'питань чекають на вас') : 'Усе працює штатно');
    chip.disabled = !items.length;
    by('onboarding').replaceChildren(...[guide()].filter(Boolean));
  }
  function attention() {
    const d = FW.drawer('Потребує уваги', 'compact');
    d.body.append(box('list', FW.issues().map(item => box('item', el('i', { class: 'dot ' + item.tone }),
      box('grow', el('strong', {}, item.title), el('small', { class: 'clamp' }, item.detail)),
      btn(item.action, () => { d.close(); return item.run ? item.run() : FW.openNode(item.node); }, null, 'small')))));
  }

  // Four steps for an empty farm. Hidden for good once there is a brand and a channel.
  let dismissed = false;
  function guide() {
    const brands = D.brands || [], accounts = D.accounts || [], topics = D.topics?.topics || [];
    if (dismissed || brands.length && accounts.length) return null;
    const placed = FW.placed;
    const steps = [
      ['Створіть бренд', 'Мова, ніша та стиль відео', brands.length, () => FW.brandForm()],
      ['Підключіть канал', 'YouTube, TikTok або телефон', accounts.length, () => FW.accountForm(null, placed('account'))],
      ['Додайте першу тему', 'Про що знімати', topics.length, () => FW.topicForm(placed('topic'))],
      ['Увімкніть автопілот', 'Далі ферма працює сама', FW.pilotOn(), () => D.autopilot?.online ? FW.setPilot('on') : FW.go('system')]
    ];
    return box('guide', box('split', el('strong', {}, 'З чого почати'), FW.ib('Сховати підказку', 'close', () => { dismissed = true; chips(); })),
      box('guide-steps', steps.map(([title, note, done, run], i) => btn([el('span', { class: 'guide-mark' }, done ? icon('check', 14) : i + 1),
        box('choice-copy', el('strong', {}, title), small(note))], run, null, done ? 'done' : '', { disabled: Boolean(done) }))));
  }

  function build(host) {
    world = box('world', ...Object.entries(CAPTIONS).map(([col, text]) => el('span', { class: 'caption', 'data-col': col }, text)),
    el('span', { class: 'loop-note' }, icon('refresh', 14), 'Вдалі сюжети повертаються у сценарії'));
    viewport = el('div', { class: 'canvas', tabindex: 0, role: 'application', 'aria-label': 'Схема ферми. Перетягуйте полотно, масштабуйте коліщатком' }, world);
    const scale = el('button', { type: 'button', title: 'Масштаб. Натисніть, щоб вмістити все', onclick: () => engine.fit() }, '100%');
    const reset = btn('Скинути розкладку', () => { FW.layout.reset(); draw(); engine.fit(); }, 'reset', 'small', { id: 'reset-layout', hidden: true });
    const controls = box('canvas-controls', FW.ib('Зменшити', 'minus', () => engine.zoom(1 / 1.2)), scale,
      FW.ib('Збільшити', 'plus', () => engine.zoom(1.2)), FW.ib('Вмістити все', 'fit', () => engine.fit()), reset);
    const chip = el('button', { id: 'attention', type: 'button', class: 'chip', onclick: attention });
    host.replaceChildren(viewport, chip, controls, el('div', { id: 'onboarding' }), FW.inspectorHost());
    engine = FW.createEngine({
      viewport, world,
      onMove(card, at) { move(card, at); wires.draw(rect); captions(); },
      onDrop(card) { FW.layout.remember(card.info.id, card.at); by('reset-layout').hidden = false; wires.draw(rect); },
      onPick(card) { if (card) open(card.info.id); else if (FW.selected) FW.closeInspector(); },
      onScale(k) { scale.textContent = Math.round(k * 100) + '%'; viewport.classList.toggle('far', k < 0.55); }
    });
    engine.bounds = bounds;
    wires = FW.createWires(world);
    viewport.addEventListener('keydown', e => {
      const card = e.target.closest('.node');
      if (card && e.target === card && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); open(card.info.id); }
    });
  }

  function select(id) {
    FW.selected = id;
    for (const [key, host] of cards) host.classList.toggle('selected', key === id);
    if (graph) wires.paint(wireState, id);
    by('view-canvas').classList.toggle('inspecting', Boolean(id));
    engine.inset = id ? Math.min(FW.INSPECTOR, viewport.clientWidth) : 0;
    FW.renderTask();
  }
  function open(id) {
    const node = graph?.nodes.find(n => n.id === id);
    if (node?.run) return node.run();
    select(id);
    FW.inspect(id, node);
    if (node && viewport.clientWidth > 900) requestAnimationFrame(() => engine.reveal(rect(id)));
  }

  async function refresh(full = false, force = full) {
    if (!ready) return;
    await FW.load(full ? KEYS : LIVE);
    FW.syncBrands();
    if (FW.mode !== 'canvas') return;
    draw();
    await FW.refreshInspector(force);
  }

  // Events arrive faster than a frame. One redraw per frame is enough.
  let queued = false;
  function soon() {
    if (queued || !ready || FW.mode !== 'canvas') return;
    queued = true;
    requestAnimationFrame(() => { queued = false; if (graph) { draw(); FW.inspectorLive(); } FW.renderTask(); });
  }
  FW.on('event', soon);
  FW.on('run', run => { soon(); if (run.running) setTimeout(() => refresh().catch(() => {}), 900); });
  FW.on('health', soon);
  let beats = 0;
  FW.on('tick', () => {
    const busy = FW.run?.running || D.autopilot?.running || graph?.active.size;
    if (FW.mode !== 'canvas' || ++beats % (busy ? 1 : 3)) return;
    refresh(!busy && beats % 12 === 0, false).catch(() => {});
  });

  FW.canvas = {
    async show() {
      const host = by('view-canvas');
      try {
        if (!ready) {
          host.replaceChildren(FW.skeleton());
          loading ||= FW.load(KEYS + ' info autopilot');
          await loading;
          build(host);
          ready = true;
        } else {
          await FW.load(KEYS);
        }
        FW.syncBrands();
        if (FW.mode !== 'canvas') return;
        draw();
        if (!fitted) { engine.fit(false); fitted = true; }
        const id = FW.pendingNode;
        FW.pendingNode = null;
        if (id) open(id);
        else await FW.refreshInspector(true);
        FW.renderTask();
      } catch (error) {
        loading = null;
        if (FW.mode === 'canvas') host.replaceChildren(FW.failure(error, () => { ready = false; return FW.canvas.show(); }));
      }
    },
    hide() { /* The canvas stays mounted: positions, zoom and the open node survive other modes. */ },
    refresh, select,
    open(id) { if (ready) { FW.pendingNode = null; open(id); } },
    node: id => graph?.nodes.find(n => n.id === id),
    filter() {
      fitted = false;
      if (FW.selected && !/^brand/.test(FW.selected)) FW.closeInspector();
      refresh(true).then(() => { if (ready) { engine.fit(); fitted = true; } }).catch(() => {});
    },
    // A new node gets into view together with its settings.
    reveal(id) {
      if (!cards.has(id)) return;
      open(id);
      const host = cards.get(id);
      host.classList.add('fresh');
      setTimeout(() => host.classList.remove('fresh'), 2400);
      requestAnimationFrame(() => engine.reveal(rect(id), true));
    }
  };
  // Form callback: shows the created item on the canvas.
  FW.placed = kind => created => {
    if (!created?.id) return;
    const id = { topic: 'topic:', feed: 'feed:', donor: 'donor:' }[kind];
    const node = id ? id + created.id : FW.accountNode(created.id);
    if (FW.mode === 'canvas') FW.canvas.reveal(node);
    else FW.openNode(node);
  };
})();
