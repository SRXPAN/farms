'use strict';
// The main screen: loads the farm, draws the graph, mounts guide & tactical HUD.
(() => {
  const { el, box, btn, by, icon, data: D } = FW;
  const KEYS = 'brands accounts topics feeds channels devices sources sources/summary script/state clips variants publications analytics maintenance zero-touch missions';
  const LIVE = 'accounts topics devices sources sources/summary script/state clips variants publications missions';
  const cards = new Map();
  let engine, wires, lanes, world, viewport, guideHost, graph = null;
  let ready = false, fitted = false, loading = null, hovered = null, drawnAt = 0;

  // Measured once per change of a card. Reading offsetWidth of every card on each drag frame would
  // force a layout right after the transform was written.
  const sizes = new Map();
  const resized = new ResizeObserver(entries => { for (const { target } of entries) sizes.delete(target.dataset.node); });
  const measure = id => {
    let s = sizes.get(id);
    if (!s) {
      const host = cards.get(id);
      s = { w: host.offsetWidth, h: host.offsetHeight };
      if (s.w) sizes.set(id, s); // a hidden canvas measures as zero
    }
    return s;
  };
  const size = node => ({ ...measure(node.id) });
  const rect = id => {
    const host = cards.get(id);
    return host && { id, x: host.at[0], y: host.at[1], ...measure(id) };
  };
  const rects = () => [...cards.keys()].map(rect);
  function move(host, at) {
    host.at = at;
    host.style.transform = `translate(${at[0]}px, ${at[1]}px)`;
  }
  const bandsOf = all => graph ? FW.canvasLanes.bands(all, graph.nodes, wires.floor(all)) : [];
  function bounds() {
    const cardsNow = rects(), all = [...cardsNow, ...bandsOf(cardsNow)];
    const x = Math.min(...all.map(r => r.x)), y = Math.min(...all.map(r => r.y));
    const right = Math.max(...all.map(r => r.x + r.w)), bottom = Math.max(...all.map(r => r.y + r.h), wires.floor(cardsNow) + 12);
    return { x, y, w: right - x, h: bottom - y };
  }

  function wireState(edge) {
    if (graph.active.get(edge.to)?.from.includes(edge.from)) return 'flow';
    if (FW.isNodeTriggering?.(edge.from) && edge.kind !== 'ghost') return 'flow';
    const from = graph.nodes.find(n => n.id === edge.from), to = graph.nodes.find(n => n.id === edge.to);
    const bad = node => node.trouble?.tone === 'bad';
    if (edge.kind) return 'idle';
    if (from.col === 'source' ? bad(from) : bad(to) && edge.from !== 'import' && to.id !== 'analytics') return 'error';
    return graph.used.has(edge.id) ? 'used' : 'idle';
  }
  function redraw() {
    const all = rects();
    wires.draw(all);
    lanes.draw(bandsOf(all));
  }
  function repaintWires() {
    if (graph) wires.paint(wireState, FW.selected, hovered);
  }
  function syncHudButtons() {
    const moved = FW.layout.hasMoved();
    const resetEl = by('reset-layout');
    if (resetEl) resetEl.hidden = !moved;
    const snapEl = by('toggle-snap');
    if (snapEl) snapEl.setAttribute('aria-pressed', String(FW.layout.snapEnabled()));
    const hintsEl = by('toggle-hints');
    if (hintsEl) hintsEl.setAttribute('aria-pressed', String(Boolean(FW.guide?.hintsEnabled?.())));
  }

  const narrow = () => viewport.clientWidth < 480;
  function draw() {
    drawnAt = performance.now();
    if (world.classList.contains('compact') !== narrow()) {
      world.classList.toggle('compact');
      sizes.clear();
    }
    graph = FW.buildGraph();
    graph.used = FW.canvasTracker.branches();
    const keep = new Set(graph.nodes.map(n => n.id));
    if (hovered && !keep.has(hovered)) hovered = null;
    for (const [id, host] of cards) if (!keep.has(id)) { resized.unobserve(host); sizes.delete(id); host.remove(); cards.delete(id); }
    for (const node of graph.nodes) {
      const old = cards.get(node.id), before = old?.key;
      const host = FW.drawNode(node, old);
      if (host.key !== before) sizes.delete(node.id);
      if (!old) { cards.set(node.id, host); world.append(host); resized.observe(host); }
    }
    const at = FW.layout.positions(graph.nodes, size);
    for (const node of graph.nodes) {
      const host = cards.get(node.id);
      if (!host.classList.contains('dragging')) move(host, at[node.id]);
      host.classList.toggle('selected', node.id === FW.selected);
    }
    wires.sync(graph.edges);
    redraw();
    repaintWires();
    syncHudButtons();
    FW.canvasTracker.sync(by('tracker'), cards);
    covered();
    FW.issueChip(by('attention'));
    if (guideHost) FW.guide?.render?.(guideHost, guideApi());
  }

  let beside = null;
  const viewpoint = () => [engine.view.x, engine.view.y, engine.view.k].join();
  function covered() {
    const chip = by('covered');
    if (!chip || !engine) return;
    const edge = viewport.clientWidth - engine.inset;
    const n = engine.inset ? rects().filter(r => (r.x + r.w) * engine.view.k + engine.view.x > edge).length : 0;
    chip.hidden = !n || edge < 320;
    if (n && chip.dataset.count !== String(n)) {
      chip.dataset.count = n;
      chip.replaceChildren(icon('fit', 16), n + ' під панеллю');
    }
  }
  function fitBeside() {
    const back = { ...engine.view };
    engine.fit();
    beside = { at: viewpoint(), back };
    cards.get(FW.selected)?.focus({ preventScroll: true });
  }
  function restoreView() {
    const { at, back } = beside || {};
    beside = null;
    if (at !== viewpoint()) return;
    engine.fit();
    if (viewpoint() === [back.x, back.y, back.k].join()) return;
    Object.assign(engine.view, back);
    engine.zoom(1);
  }
  function guideApi() {
    return {
      viewport, world, data: D, graph,
      issues: FW.issues,
      activity: FW.activity,
      getGraph: () => graph,
      getState: () => FW.canvas.getState(),
      focusNode: (id, opts) => FW.canvas.focusNode(id, opts),
      selectNode: id => FW.canvas.selectNode(id),
      fit: () => engine?.fit(),
      zoom: factor => engine?.zoom(factor),
      autoArrange: () => { FW.layout.autoArrange(graph, size); draw(); engine.fit(); },
      resetLayout: () => { FW.layout.reset(); draw(); engine.fit(); },
      onHintsChange: on => {
        const b = by('toggle-hints');
        if (b) b.setAttribute('aria-pressed', String(Boolean(on)));
      }
    };
  }

  function clearGuideFocus() {
    for (const card of cards.values()) card.classList.remove('guide-focus');
  }

  function build(host) {
    world = box('world');
    viewport = el('div', { class: 'canvas', tabindex: 0, role: 'application', 'aria-label': 'Схема ферми' }, world);
    const scale = el('button', { type: 'button', title: 'Вмістити все', 'data-hint': 'Масштаб схеми · натисніть, щоб вмістити все', onclick: () => engine.fit() }, '100%');
    const arrange = btn(el('span', {}, 'Авторозкладка'), () => { FW.layout.autoArrange(graph, size); draw(); engine.fit(); }, 'grid', 'ghost',
      { id: 'auto-arrange', title: 'Авторозкладка', 'aria-label': 'Авторозкладка', 'data-hint': 'Вирівняти картки по колонках сітки' });
    const snap = btn(el('span', {}, 'Сітка'), () => {
      snap.setAttribute('aria-pressed', String(FW.layout.setSnap(!FW.layout.snapEnabled())));
    }, 'magnet', 'ghost', { id: 'toggle-snap', title: 'Сітка', 'aria-label': 'Сітка', 'data-hint': 'Прив’язка карток до сітки 16 px', 'aria-pressed': String(FW.layout.snapEnabled()) });
    const hints = btn(el('span', {}, 'Підказки'), () => {
      const on = Boolean(FW.guide?.toggleHints?.());
      hints.setAttribute('aria-pressed', String(on));
    }, 'help', 'ghost', { id: 'toggle-hints', title: 'Підказки', 'aria-label': 'Підказки', 'data-hint': 'Показувати пояснення при наведенні', 'aria-pressed': String(Boolean(FW.guide?.hintsEnabled?.())) });
    const resetName = 'Скинути розкладку';
    const reset = btn('', () => { FW.layout.reset(); draw(); engine.fit(); }, 'reset', 'ghost icon-only',
      { id: 'reset-layout', title: resetName, 'aria-label': resetName, 'data-hint': 'Повернути типове розташування карток', hidden: !FW.layout.hasMoved() });
    const controls = box('canvas-controls', FW.ib('Зменшити', 'minus', () => engine.zoom(1 / 1.2)), scale, FW.ib('Збільшити', 'plus', () => engine.zoom(1.2)),
      FW.ib('Вмістити все', 'fit', () => engine.fit()), arrange, snap, hints, reset);
    const chip = el('button', { id: 'attention', type: 'button', class: 'chip', hidden: true, onclick: FW.issueList });
    const hiddenCards = el('button', { id: 'covered', type: 'button', class: 'chip', hidden: true, title: 'Показати всю ферму', onclick: fitBeside });
    const tracker = el('button', { id: 'tracker', type: 'button', class: 'tracker', hidden: true, onclick: () => FW.canvasTracker.open() });
    guideHost = el('div', { id: 'onboarding', class: 'canvas-guide-host' });
    const dock = box('canvas-dock', controls, guideHost);
    host.replaceChildren(
      box('canvas-stage', viewport, box('canvas-top', tracker, chip), hiddenCards, dock, FW.inspectorHost()),
      FW.canvasConsole.mount()
    );
    engine = FW.createEngine({
      viewport, world,
      onResize() { if (world.classList.contains('compact') !== narrow()) draw(); },
      onMove(card, at) { move(card, at); redraw(); },
      onDrop(card) {
        const id = card.info.id;
        move(card, FW.layout.drop(id, rect(id), rects().filter(r => r.id !== id)));
        syncHudButtons();
        redraw();
      },
      onPick(card) {
        clearGuideFocus();
        if (card) open(card.info.id);
        else if (FW.selected) FW.closeInspector();
      },
      onDouble: studio,
      onScale(k) {
        const text = Math.round(k * 100) + '%';
        if (scale.textContent !== text) scale.textContent = text;
        covered();
      }
    });
    engine.bounds = bounds;
    wires = FW.createWires(world);
    lanes = FW.canvasLanes.create(world);
    FW.guide?.attachNodeTooltips?.(viewport, () => ({ graph }));
    world.addEventListener('pointerover', e => {
      const card = e.target.closest('.node[data-node]');
      if (!card || (e.relatedTarget && card.contains(e.relatedTarget))) return;
      hovered = card.dataset.node;
      repaintWires();
    });
    world.addEventListener('pointerout', e => {
      const card = e.target.closest('.node[data-node]');
      if (!card || (e.relatedTarget && card.contains(e.relatedTarget))) return;
      if (hovered === card.dataset.node) { hovered = null; repaintWires(); }
    });
    viewport.addEventListener('pointerleave', () => { if (hovered) { hovered = null; repaintWires(); } });
    // The keyboard shows the connections of a card as well.
    world.addEventListener('focusin', e => {
      const card = e.target.matches(':focus-visible') && e.target.closest('.node[data-node]');
      if (card) { hovered = card.dataset.node; repaintWires(); }
    });
    world.addEventListener('focusout', e => { if (hovered && e.target.closest('.node')?.dataset.node === hovered) { hovered = null; repaintWires(); } });
    viewport.addEventListener('keydown', e => {
      if (e.key === 'Escape') {
        clearGuideFocus();
        if (FW.selected) { e.preventDefault(); FW.closeInspector(); }
        return;
      }
      const card = e.target.closest('.node');
      if (!card || e.target !== card || (e.key !== 'Enter' && e.key !== ' ')) return;
      e.preventDefault();
      if (e.key === 'Enter' && e.shiftKey) studio(card);
      else open(card.info.id);
    });
  }

  function studio(card) {
    const node = card.info;
    if (FW.hasNodeStudio?.(node)) FW.openNodeStudio(node);
    else if (!node.run && FW.selected !== node.id) open(node.id);
  }

  function select(id) {
    FW.selected = id;
    for (const [key, host] of cards) host.classList.toggle('selected', key === id);
    const viewHost = by('view-schema') || by('view-canvas');
    viewHost?.classList.toggle('has-inspector', Boolean(id));
    viewHost?.classList.toggle('inspecting', Boolean(id));
    repaintWires();
    engine.inset = id ? Math.min(FW.INSPECTOR, viewport.clientWidth) : 0;
    if (!id && beside) restoreView();
    covered();
    FW.renderTask();
  }

  function open(id, reveal = false) {
    if (!ready) { FW.pendingNode = id; return; } // the schema opens it as soon as it is drawn
    const node = graph?.nodes.find(n => n.id === id);
    if (node?.run) return node.run();
    select(id);
    FW.inspect(id, node);
    if (node && reveal && viewport.clientWidth > 900) engine.reveal(rect(id));
  }

  function focusNode(id, opts = {}) {
    if (!ready || !cards.has(id)) return false;
    clearGuideFocus();
    if (opts.highlight !== false && opts.spotlight !== false) cards.get(id).classList.add('guide-focus');
    if (opts.open || opts.select) open(id, false);
    engine.reveal(rect(id));
    return true;
  }

  function selectNode(id) {
    if (!id) { FW.closeInspector(); return true; }
    if (!ready) { FW.pendingNode = id; return false; }
    open(id, true);
    return cards.has(id);
  }

  function getState() {
    return {
      ready, mode: FW.mode, selected: FW.selected || null, hovered,
      snap: FW.layout.snapEnabled(), hasMoved: FW.layout.hasMoved(), customized: FW.layout.customized,
      scale: engine ? engine.view.k : 1, view: engine ? { ...engine.view } : null,
      nodes: graph ? graph.nodes.map(n => ({ id: n.id, type: n.type, col: n.col, title: n.title, rect: rect(n.id) })) : [],
      edges: graph ? graph.edges.map(e => ({ ...e })) : []
    };
  }

  async function refresh(full = false, force = full) {
    if (!ready) return;
    await FW.load(full ? KEYS : LIVE);
    FW.syncBrands();
    FW.emit('health');
    if (FW.mode !== 'canvas') return;
    unqueue();
    draw();
    FW.renderTask();
    FW.canvasConsole?.refresh?.();
    await FW.refreshInspector(force);
  }

  // Adapters report progress many times per second. A redraw rebuilds the whole graph, so bursts
  // share one redraw per DRAW_GAP, and a refresh that draws anyway takes over the queued one.
  const DRAW_GAP = 200;
  let frame = 0, timer = 0;
  function unqueue() {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    frame = timer = 0;
  }
  function paintSoon() {
    timer = 0;
    frame = requestAnimationFrame(() => {
      frame = 0;
      if (FW.mode !== 'canvas') return;
      if (graph) { draw(); FW.inspectorLive(); }
      FW.renderTask();
    });
  }
  function soon() {
    if (frame || timer || !ready || FW.mode !== 'canvas') return;
    const wait = DRAW_GAP - (performance.now() - drawnAt);
    if (wait > 0) timer = setTimeout(paintSoon, wait);
    else paintSoon();
  }
  FW.on('event', soon);
  FW.on('run', run => { soon(); if (run.running) setTimeout(() => refresh().catch(() => {}), 900); });
  FW.on('health', soon);
  FW.on('trigger', repaintWires);
  FW.on('missions:changed', () => refresh(false, true).catch(() => {}));
  let beats = 0;
  FW.on('tick', () => {
    const busy = FW.run?.running || D.autopilot?.running || graph?.active.size;
    if (FW.mode !== 'canvas' || ++beats % (busy ? 1 : 3)) return;
    refresh(!busy && beats % 12 === 0, false).catch(() => {});
  });

  let pointed = null;
  FW.canvas = {
    async show() {
      const host = by('view-canvas');
      try {
        if (!ready) {
          loading ||= FW.load(KEYS + ' info autopilot');
          await loading;
          if (!ready) build(host); // a second visit during the first load must not build an empty board
          ready = true;
        } else {
          await FW.load(KEYS);
        }
        FW.syncBrands();
        if (FW.mode !== 'canvas') return;
        draw();
        FW.canvasConsole?.refresh?.();
        if (!fitted) { engine.fit(false); fitted = true; }
        const id = FW.pendingNode;
        FW.pendingNode = null;
        if (id) open(id, true);
        else await FW.refreshInspector(true);
        if (pointed) FW.canvas.point(pointed);
        FW.renderTask();
      } catch (error) {
        loading = null;
        if (FW.mode !== 'canvas') return;
        ready = false;
        graph = null; // the board leaves the page, later events have nothing to draw on
        host.replaceChildren(FW.failure(error, () => FW.canvas.show()));
      }
    },
    // Lights up a card without opening it, from any mode.
    point(id) {
      pointed = null;
      if (FW.mode !== 'canvas' || !ready) { pointed = id; FW.go('canvas'); return; }
      FW.closeInspector();
      if (focusNode(id)) cards.get(id).focus({ preventScroll: true });
    },
    refresh, select, open, focusNode, selectNode, getState,
    node: id => graph?.nodes.find(n => n.id === id),
    filter() {
      fitted = false;
      if (FW.selected && !/^brand/.test(FW.selected)) FW.closeInspector();
      refresh(true).then(() => { if (ready) { engine.fit(); fitted = true; } }).catch(() => {});
    }
  };
  FW.placed = kind => created => {
    if (!created?.id) return;
    const prefix = { topic: 'topic:', feed: 'feed:', donor: 'donor:' }[kind];
    FW.openNode(prefix ? prefix + created.id : FW.accountNode(created.id) === 'outbox' ? 'acc:' + created.id : FW.accountNode(created.id));
  };
})();
