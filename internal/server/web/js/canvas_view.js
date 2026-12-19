'use strict';
// The main screen: loads the farm, draws the graph and keeps it alive.
(() => {
  const { el, box, btn, by, icon, data: D } = FW;
  const KEYS = 'brands accounts topics feeds channels devices sources clips variants publications analytics maintenance zero-touch';
  const LIVE = 'accounts topics devices sources clips variants publications';
  const cards = new Map();
  let engine, wires, lanes, world, viewport, graph = null, ready = false, fitted = false, loading = null;

  const size = node => {
    const host = cards.get(node.id);
    return { w: host.offsetWidth, h: host.offsetHeight };
  };
  const rect = id => {
    const host = cards.get(id);
    return host && { id, x: host.at[0], y: host.at[1], w: host.offsetWidth, h: host.offsetHeight };
  };
  const rects = () => [...cards.keys()].map(rect);
  function move(host, at) {
    host.at = at;
    host.style.transform = `translate(${at[0]}px, ${at[1]}px)`;
  }
  // Lanes of the farm around the given card rectangles, the feedback loop included.
  const bandsOf = all => graph ? FW.canvasLanes.bands(all, graph.nodes, wires.floor(all)) : [];
  // Everything «Вмістити все» shows: the cards, the loop and the lanes with their headers.
  function bounds() {
    const cardsNow = rects(), all = [...cardsNow, ...bandsOf(cardsNow)];
    const x = Math.min(...all.map(r => r.x)), y = Math.min(...all.map(r => r.y));
    const right = Math.max(...all.map(r => r.x + r.w)), bottom = Math.max(...all.map(r => r.y + r.h), wires.floor(cardsNow) + 12);
    return { x, y, w: right - x, h: bottom - y };
  }

  function wireState(edge) {
    if (graph.active.get(edge.to)?.from.includes(edge.from)) return 'flow';
    const from = graph.nodes.find(n => n.id === edge.from), to = graph.nodes.find(n => n.id === edge.to);
    const bad = node => node.trouble?.tone === 'bad';
    if (edge.kind) return 'idle';
    if (from.col === 'source' ? bad(from) : bad(to) && edge.from !== 'import' && to.id !== 'analytics') return 'error';
    return graph.used.has(edge.id) ? 'used' : 'idle';
  }
  // Wires and lanes follow every layout and every dragged card.
  function redraw() {
    const all = rects();
    wires.draw(all);
    lanes.draw(bandsOf(all));
  }

  const narrow = () => viewport.clientWidth < 480;
  function draw() {
    world.classList.toggle('compact', narrow());
    graph = FW.buildGraph();
    graph.used = FW.canvasTracker.branches();
    const keep = new Set(graph.nodes.map(n => n.id));
    for (const [id, host] of cards) if (!keep.has(id)) { host.remove(); cards.delete(id); }
    for (const node of graph.nodes) {
      const old = cards.get(node.id);
      const host = FW.drawNode(node, old);
      if (!old) { cards.set(node.id, host); world.append(host); }
    }
    const at = FW.layout.positions(graph.nodes, size);
    for (const node of graph.nodes) {
      const host = cards.get(node.id);
      if (!host.classList.contains('dragging')) move(host, at[node.id]);
      host.classList.toggle('selected', node.id === FW.selected);
    }
    wires.sync(graph.edges);
    redraw();
    wires.paint(wireState, FW.selected);
    by('reset-layout').hidden = !FW.layout.customized;
    FW.canvasTracker.sync(by('tracker'), cards);
    covered();
    chips();
  }

  function chips() {
    const items = FW.issues();
    const chip = by('attention');
    chip.hidden = !items.length;
    chip.replaceChildren(el('i', { class: 'dot ' + (items.some(i => i.tone === 'bad') ? 'bad' : 'warn') }), FW.count(items.length, 'питання', 'питання', 'питань'));
    by('onboarding').replaceChildren(...[guide()].filter(Boolean));
  }

  // A click never moves the canvas, so cards may stay under the open panel. The chip counts them
  // and fits the farm beside the panel. Closing it restores the view unless the operator moved it.
  let beside = null; // { at: view after the fit, back: view before it }
  const viewpoint = () => [engine.view.x, engine.view.y, engine.view.k].join();
  function covered() {
    const chip = by('covered');
    if (!chip || !engine) return;
    const edge = viewport.clientWidth - engine.inset;
    const n = engine.inset ? rects().filter(r => (r.x + r.w) * engine.view.k + engine.view.x > edge).length : 0;
    chip.hidden = !n || edge < 320;
    if (n) chip.replaceChildren(icon('fit', 16), n + ' під панеллю');
  }
  function fitBeside() {
    const back = { ...engine.view };
    engine.fit();
    beside = { at: viewpoint(), back };
    // The chip disappears after fitting. Keep keyboard navigation on the selected card.
    cards.get(FW.selected)?.focus({ preventScroll: true });
  }
  function restoreView() {
    const { at, back } = beside || {};
    beside = null;
    if (at !== viewpoint()) return;
    engine.fit(); // the automatic view stays automatic, the operator's own one is put back
    if (viewpoint() === [back.x, back.y, back.k].join()) return;
    Object.assign(engine.view, back);
    engine.zoom(1);
  }
  function attention() {
    const d = FW.drawer('Потребує уваги');
    d.body.append(FW.lines(...FW.issues().map(item => FW.line(el('i', { class: 'dot ' + item.tone }), item.title, item.detail,
      btn(item.action, () => { d.close(); return item.run ? item.run() : FW.openNode(item.node); }, null, 'small')))));
  }

  // Four steps for an empty farm. Gone as soon as there is a brand with a channel.
  let dismissed = false;
  function guide() {
    const brands = D.brands || [], accounts = D.accounts || [], topics = D.topics?.topics || [];
    if (dismissed || brands.length && accounts.length) return null;
    const steps = [['Бренд', brands.length, () => FW.brandForm()], ['Канал', accounts.length, () => FW.accountForm()],
      ['Тема', topics.length, () => FW.topicForm()], ['Автопілот', FW.pilotOn(), () => D.autopilot?.online ? FW.setPilot('on') : FW.go('system')]];
    return box('guide', steps.map(([title, done, run], i) => btn([el('span', { class: 'guide-mark' }, done ? icon('check', 12) : i + 1), title], run, null, 'ghost',
      { disabled: Boolean(done) })), FW.ib('Сховати', 'close', () => { dismissed = true; chips(); }));
  }

  function build(host) {
    world = box('world');
    viewport = el('div', { class: 'canvas', tabindex: 0, role: 'application', 'aria-label': 'Схема ферми' }, world);
    const scale = el('button', { type: 'button', title: 'Вмістити все', onclick: () => engine.fit() }, '100%');
    const controls = box('canvas-controls', FW.ib('Зменшити', 'minus', () => engine.zoom(1 / 1.2)), scale, FW.ib('Збільшити', 'plus', () => engine.zoom(1.2)),
      FW.ib('Вмістити все', 'fit', () => engine.fit()));
    const resetName = 'Скинути розкладку';
    const reset = btn(el('span', {}, resetName), () => { FW.layout.reset(); draw(); engine.fit(); }, 'reset', 'ghost',
      { id: 'reset-layout', title: resetName, 'aria-label': resetName, hidden: true });
    controls.append(reset);
    const chip = el('button', { id: 'attention', type: 'button', class: 'chip', hidden: true, onclick: attention });
    const hiddenCards = el('button', { id: 'covered', type: 'button', class: 'chip', hidden: true, title: 'Показати всю ферму', onclick: fitBeside });
    const tracker = el('button', { id: 'tracker', type: 'button', class: 'tracker', hidden: true, onclick: () => FW.canvasTracker.open() });
    const dock = box('canvas-dock', controls, tracker, el('div', { id: 'onboarding' }));
    host.replaceChildren(viewport, box('canvas-top', chip), hiddenCards, dock, FW.inspectorHost());
    engine = FW.createEngine({
      viewport, world,
      onResize() { if (world.classList.contains('compact') !== narrow()) draw(); },
      onMove(card, at) { move(card, at); redraw(); },
      onDrop(card) {
        const id = card.info.id;
        move(card, FW.layout.drop(id, rect(id), rects().filter(r => r.id !== id)));
        by('reset-layout').hidden = false;
        redraw();
      },
      onPick(card) { if (card) open(card.info.id); else if (FW.selected) FW.closeInspector(); },
      onDouble: studio,
      onScale(k) { scale.textContent = Math.round(k * 100) + '%'; covered(); }
    });
    engine.bounds = bounds;
    wires = FW.createWires(world);
    lanes = FW.canvasLanes.create(world);
    viewport.addEventListener('keydown', e => {
      if (e.key === 'Escape' && FW.selected) {
        e.preventDefault();
        FW.closeInspector();
        return;
      }
      const card = e.target.closest('.node');
      if (!card || e.target !== card || (e.key !== 'Enter' && e.key !== ' ')) return;
      e.preventDefault();
      if (e.key === 'Enter' && e.shiftKey) studio(card);
      else open(card.info.id);
    });
  }
  // Double click or Shift+Enter: the Node Studio of the card. A card without one keeps its inspector,
  // which the first click has already opened. A ghost card acts on its single click only.
  function studio(card) {
    const node = card.info;
    if (FW.hasNodeStudio?.(node)) FW.openNodeStudio(node);
    else if (!node.run && FW.selected !== node.id) open(node.id);
  }

  function select(id) {
    FW.selected = id;
    for (const [key, host] of cards) host.classList.toggle('selected', key === id);
    if (graph) wires.paint(wireState, id);
    engine.inset = id ? Math.min(FW.INSPECTOR, viewport.clientWidth) : 0;
    if (!id && beside) restoreView();
    covered();
    FW.renderTask();
  }
  // A click never moves the canvas. Links from lists and other modes bring their node into view.
  function open(id, reveal = false) {
    const node = graph?.nodes.find(n => n.id === id);
    if (node?.run) return node.run();
    select(id);
    FW.inspect(id, node);
    if (node && reveal && viewport.clientWidth > 900) engine.reveal(rect(id));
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
        if (id) open(id, true);
        else await FW.refreshInspector(true);
        FW.renderTask();
      } catch (error) {
        loading = null;
        if (FW.mode === 'canvas') host.replaceChildren(FW.failure(error, () => { ready = false; return FW.canvas.show(); }));
      }
    },
    refresh, select,
    open(id) { if (ready) { FW.pendingNode = null; open(id, true); } },
    node: id => graph?.nodes.find(n => n.id === id),
    filter() {
      fitted = false;
      if (FW.selected && !/^brand/.test(FW.selected)) FW.closeInspector();
      refresh(true).then(() => { if (ready) { engine.fit(); fitted = true; } }).catch(() => {});
    }
  };
  // Form callback: opens the created item, the canvas is already refreshed.
  FW.placed = kind => created => {
    if (!created?.id) return;
    const prefix = { topic: 'topic:', feed: 'feed:', donor: 'donor:' }[kind];
    FW.openNode(prefix ? prefix + created.id : FW.accountNode(created.id) === 'outbox' ? 'acc:' + created.id : FW.accountNode(created.id));
  };
})();
