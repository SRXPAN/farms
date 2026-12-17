'use strict';
// SVG wires below the cards. Every end is the exact centre of a port, see .port in nodes.css:
// in (x, y + h/2), out (x + w, y + h/2), down (x + w/2, y + h). World coordinates need no redraw on zoom.
(() => {
  const { svg } = FW;
  const LOOP = 'analytics>script', DEPTH = 40, RADIUS = 16;

  const bezier = (x1, y1, x2, y2) => {
    const gap = x2 - x1;
    const bend = gap > 0 ? Math.max(16, gap * 0.5) : Math.min(220, 60 - gap * 0.6);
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
        if (x > c.x - 4 && x < c.x + c.w + 4 && y1 + (y2 - y1) * s > c.y - 4 && y1 + (y2 - y1) * s < c.y + c.h + 4) return true;
      }
      return false;
    });
    if (!hit) return null;
    const left = Math.min(...between.map(c => c.x)) - 8, right = Math.max(...between.map(c => c.x + c.w)) + 8;
    const open = between.flatMap(c => [c.y - 8, c.y + c.h + 8]).filter(y => between.every(c => y < c.y - 4 || y > c.y + c.h + 4));
    const cost = y => Math.abs(y - y1) + Math.abs(y - y2);
    return { left, right, y: open.sort((p, q) => cost(p) - cost(q))[0] };
  }
  function curve(a, b, cards) {
    const x1 = a.x + a.w, y1 = a.y + a.h / 2, x2 = b.x, y2 = b.y + b.h / 2;
    const way = x2 > x1 && detour(x1, y1, x2, y2, cards);
    if (!way) return `M${x1} ${y1} ${bezier(x1, y1, x2, y2)}`;
    return `M${x1} ${y1} ${bezier(x1, y1, way.left, way.y)} L${way.right} ${way.y} ${bezier(way.right, way.y, x2, y2)}`;
  }
  // The feedback loop runs below every card it passes and returns to the script.
  function floorOf(cards) {
    const a = cards.find(c => c.id === 'analytics'), b = cards.find(c => c.id === 'script');
    const from = Math.min(a.x, b.x), to = Math.max(a.x + a.w, b.x + b.w);
    return Math.max(...cards.filter(c => c.x < to && c.x + c.w > from).map(c => c.y + c.h)) + DEPTH;
  }
  function loop(a, b, y) {
    const x1 = a.x + a.w / 2, y1 = a.y + a.h, x2 = b.x + b.w / 2, y2 = b.y + b.h;
    const side = x1 >= x2 ? 1 : -1, r = Math.min(RADIUS, Math.abs(x1 - x2) / 2);
    return `M${x1} ${y1} L${x1} ${y - r} Q${x1} ${y} ${x1 - side * r} ${y} L${x2 + side * r} ${y} Q${x2} ${y} ${x2} ${y - r} L${x2} ${y2}`;
  }

  FW.createWires = host => {
    const layer = svg('svg', { class: 'wires', width: 1, height: 1, 'aria-hidden': 'true' });
    host.prepend(layer);
    const wires = new Map();
    return {
      floor: floorOf,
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
      // cards: [{ id, x, y, w, h }]
      draw(cards) {
        const at = new Map(cards.map(c => [c.id, c]));
        for (const { edge, base, flow } of wires.values()) {
          const a = at.get(edge.from), b = at.get(edge.to);
          if (!a || !b) continue;
          const d = edge.id === LOOP ? loop(a, b, floorOf(cards)) : curve(a, b, cards);
          base.setAttribute('d', d);
          flow.setAttribute('d', d);
        }
      },
      // state(edge) gives 'idle' | 'flow' | 'error'
      paint(state, selected) {
        for (const { edge, group } of wires.values()) {
          const name = state(edge);
          const near = selected && (edge.from === selected || edge.to === selected);
          const cls = ['wire', name, edge.kind, near && 'near'].filter(Boolean).join(' ');
          if (group.getAttribute('class') === cls) continue;
          group.setAttribute('class', cls);
          if (name !== 'idle') layer.append(group); // above the quiet wires
        }
      }
    };
  };
})();
