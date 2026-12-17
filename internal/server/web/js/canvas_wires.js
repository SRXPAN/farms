'use strict';
// SVG wires below the cards. Paths use world coordinates, so zoom and pan need no redraw.
(() => {
  const { svg } = FW;
  const LOOP = 'analytics>script';

  const bezier = (x1, y1, x2, y2) => {
    const gap = x2 - x1;
    const bend = gap > 0 ? Math.max(18, gap * 0.5) : Math.min(220, 60 - gap * 0.6);
    return `C${x1 + bend} ${y1} ${x2 - bend} ${y2} ${x2} ${y2}`;
  };
  // A wire never hides behind a card: when one is in the way, it goes through the nearest gap.
  function detour(x1, y1, x2, y2, cards) {
    const between = cards.filter(c => c.x > x1 + 8 && c.x + c.w < x2 - 8);
    const hit = between.some(c => {
      for (let i = 1; i < 16; i++) {
        const t = i / 16, u = 1 - t;
        const s = 3 * u * t * t + t * t * t; // height share of the S-curve
        const x = x1 + (x2 - x1) * (1.5 * u * t * (u + t) + t * t * t);
        if (x > c.x - 6 && x < c.x + c.w + 6 && y1 + (y2 - y1) * s > c.y - 6 && y1 + (y2 - y1) * s < c.y + c.h + 6) return true;
      }
      return false;
    });
    if (!hit) return null;
    const left = Math.min(...between.map(c => c.x)) - 8, right = Math.max(...between.map(c => c.x + c.w)) + 8;
    const edges = between.flatMap(c => [c.y - 11, c.y + c.h + 11]);
    const open = edges.filter(y => between.every(c => y < c.y - 5 || y > c.y + c.h + 5));
    const cost = y => Math.abs(y - y1) + Math.abs(y - y2);
    return { left, right, y: open.sort((p, q) => cost(p) - cost(q))[0] };
  }
  function curve(a, b, cards) {
    const x1 = a.x + a.w, y1 = a.y + a.port, x2 = b.x, y2 = b.y + b.port;
    const way = x2 > x1 && detour(x1, y1, x2, y2, cards);
    if (!way) return `M${x1} ${y1} ${bezier(x1, y1, x2, y2)}`;
    return `M${x1} ${y1} ${bezier(x1, y1, way.left, way.y)} L${way.right} ${way.y} ${bezier(way.right, way.y, x2, y2)}`;
  }
  // The feedback loop leaves analytics downwards, runs below the farm and returns to the script.
  function loop(a, b, floor) {
    const x1 = a.x + a.w / 2, y1 = a.y + a.h, x2 = b.x + b.w / 2, y2 = b.y + b.h;
    const y = Math.max(floor, y1, y2) + 46, r = 34;
    const side = x1 >= x2 ? 1 : -1;
    const reach = Math.min(r, Math.abs(x1 - x2) / 2);
    return `M${x1} ${y1} L${x1} ${y - r} C${x1} ${y - r / 3} ${x1 - side * reach / 3} ${y} ${x1 - side * reach} ${y}` +
      ` L${x2 + side * reach} ${y} C${x2 + side * reach / 3} ${y} ${x2} ${y - r / 3} ${x2} ${y - r} L${x2} ${y2}`;
  }

  FW.createWires = host => {
    const layer = svg('svg', { class: 'wires', width: 1, height: 1, 'aria-hidden': 'true' });
    host.prepend(layer);
    const wires = new Map();
    return {
      sync(edges) {
        const keep = new Set(edges.map(e => e.id));
        for (const [id, wire] of wires) if (!keep.has(id)) { wire.group.remove(); wires.delete(id); }
        for (const edge of edges) {
          if (wires.has(edge.id)) { wires.get(edge.id).edge = edge; continue; }
          const base = svg('path', { class: 'wire-base' });
          const flow = svg('path', { class: 'wire-flow' });
          const group = svg('g', { 'data-wire': edge.id }, base, flow);
          layer.append(group);
          wires.set(edge.id, { edge, group, base, flow });
        }
      },
      // rect(id) gives { x, y, w, h, port }
      draw(rect) {
        const cards = rect.all();
        let floor = null;
        for (const { edge, base, flow } of wires.values()) {
          const a = rect(edge.from), b = rect(edge.to);
          if (!a || !b) continue;
          if (edge.id === LOOP) floor ??= rect.floor(Math.min(a.x, b.x), Math.max(a.x + a.w, b.x + b.w));
          const d = edge.id === LOOP ? loop(a, b, floor) : curve(a, b, cards);
          base.setAttribute('d', d);
          flow.setAttribute('d', d);
        }
      },
      // state(edge) gives 'idle' | 'flow' | 'error' | 'muted'
      paint(state, selected) {
        for (const { edge, group } of wires.values()) {
          const name = state(edge);
          const near = selected && (edge.from === selected || edge.to === selected);
          const cls = ['wire', name, edge.kind, near && 'near'].filter(Boolean).join(' ');
          if (group.getAttribute('class') === cls) continue;
          group.setAttribute('class', cls);
          if (name === 'flow' || name === 'error') layer.append(group); // above the quiet wires
        }
      }
    };
  };
})();
