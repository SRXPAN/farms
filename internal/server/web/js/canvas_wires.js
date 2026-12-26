'use strict';
// Dynamic 4-direction Bezier wire routing, port alignment and hover/selection highlighting.
(() => {
  const { svg } = FW;
  const LOOP = 'analytics>script', DEPTH = 24, RADIUS = 16;
  const safe = v => Math.max(4, Math.round((Number.isFinite(v) ? v : 4) * 10) / 10);

  FW.portClass = (_id, side) => 'port ' + side;

  const bezier = (x1, y1, x2, y2) => {
    const gap = x2 - x1;
    const bend = Math.max(16, gap * 0.5);
    return `C${safe(x1 + bend)} ${safe(y1)} ${safe(x2 - bend)} ${safe(y2)} ${safe(x2)} ${safe(y2)}`;
  };

  function detour(a, b, x1, y1, x2, y2, cards) {
    const between = cards.filter(c => c.id !== a.id && c.id !== b.id && c.x > x1 + 8 && c.x + c.w < x2 - 8);
    if (!between.length) return null;
    const hit = between.some(c => {
      for (let i = 1; i < 16; i++) {
        const t = i / 16, u = 1 - t;
        const s = 3 * u * t * t + t * t * t;
        const x = x1 + (x2 - x1) * (1.5 * u * t * (u + t) + t * t * t);
        if (x > c.x - 4 && x < c.x + c.w + 4 && y1 + (y2 - y1) * s > c.y - 4 && y1 + (y2 - y1) * s < c.y + c.h + 4) return true;
      }
      return false;
    });
    if (!hit) return null;
    const left = safe(Math.min(...between.map(c => c.x)) - 8);
    const right = safe(Math.max(...between.map(c => c.x + c.w)) + 8);
    const open = between.flatMap(c => [c.y - 8, c.y + c.h + 8])
      .filter(y => y >= 8 && between.every(c => y < c.y - 4 || y > c.y + c.h + 4));
    const cost = y => Math.abs(y - y1) + Math.abs(y - y2);
    let y = open.sort((p, q) => cost(p) - cost(q))[0];
    if (!Number.isFinite(y)) {
      const above = Math.min(...between.map(c => c.y)) - 16;
      const below = Math.max(...between.map(c => c.y + c.h)) + 16;
      y = above >= 8 && cost(above) <= cost(below) ? above : below;
    }
    return { left, right, y: safe(y) };
  }

  function reverseArc(a, b, x1, y1, x2, y2) {
    const outX = safe(x1 + 32), inX = safe(x2 - 32), midX = safe((outX + inX) / 2);
    if (b.y >= a.y + a.h + 24 || a.y >= b.y + b.h + 24) {
      const midY = safe(b.y >= a.y + a.h + 24 ? (a.y + a.h + b.y) / 2 : (b.y + b.h + a.y) / 2);
      return `M${x1} ${y1} C${outX} ${y1} ${outX} ${midY} ${midX} ${midY} C${inX} ${midY} ${inX} ${y2} ${x2} ${y2}`;
    }
    const topY = Math.min(a.y, b.y) - 24;
    const botY = Math.max(a.y + a.h, b.y + b.h) + 24;
    const arcY = safe(topY >= 12 && Math.abs((y1 + y2) / 2 - topY) <= Math.abs((y1 + y2) / 2 - botY) ? topY : botY);
    return `M${x1} ${y1} C${outX} ${y1} ${outX} ${arcY} ${midX} ${arcY} C${inX} ${arcY} ${inX} ${y2} ${x2} ${y2}`;
  }

  function curve(a, b, cards) {
    const x1 = safe(a.x + a.w), y1 = safe(a.y + a.h / 2), x2 = safe(b.x), y2 = safe(b.y + b.h / 2);
    if (x2 <= x1 + 16) return reverseArc(a, b, x1, y1, x2, y2);
    const way = detour(a, b, x1, y1, x2, y2, cards);
    if (!way) return `M${x1} ${y1} ${bezier(x1, y1, x2, y2)}`;
    return `M${x1} ${y1} ${bezier(x1, y1, way.left, way.y)} L${way.right} ${way.y} ${bezier(way.right, way.y, x2, y2)}`;
  }

  function floorOf(cards) {
    const a = cards.find(c => c.id === 'analytics'), b = cards.find(c => c.id === 'script');
    if (!a || !b) return Math.max(120, ...cards.map(c => c.y + c.h)) + DEPTH;
    const from = Math.min(a.x, b.x), to = Math.max(a.x + a.w, b.x + b.w);
    return Math.max(...cards.filter(c => c.x < to && c.x + c.w > from).map(c => c.y + c.h)) + DEPTH;
  }

  function loop(a, b, y) {
    const x1 = safe(a.x + a.w / 2), y1 = safe(a.y + a.h), x2 = safe(b.x + b.w / 2), y2 = safe(b.y + b.h);
    const fy = safe(Math.max(y, y1 + 12, y2 + 12));
    const side = x1 >= x2 ? 1 : -1, r = Math.min(RADIUS, Math.abs(x1 - x2) / 2);
    return `M${x1} ${y1} L${x1} ${safe(fy - r)} Q${x1} ${fy} ${safe(x1 - side * r)} ${fy} L${safe(x2 + side * r)} ${fy} Q${x2} ${fy} ${x2} ${safe(fy - r)} L${x2} ${y2}`;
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
      draw(cards) {
        const at = new Map(cards.map(c => [c.id, c]));
        for (const wire of wires.values()) {
          const { edge } = wire;
          const a = at.get(edge.from), b = at.get(edge.to);
          if (!a || !b) continue;
          const d = edge.id === LOOP ? loop(a, b, floorOf(cards)) : curve(a, b, cards);
          if (d === wire.d) continue;
          wire.d = d;
          wire.base.setAttribute('d', d);
          wire.flow.setAttribute('d', d);
        }
      },
      paint(state, selected, hovered = null) {
        const focus = hovered || selected;
        for (const { edge, group, flow } of wires.values()) {
          const name = state(edge);
          const near = Boolean(focus && (edge.from === focus || edge.to === focus));
          const dim = Boolean(focus && !near);
          const cls = ['wire', name, edge.kind, near && 'near', dim && 'dim'].filter(Boolean).join(' ');
          if (group.getAttribute('class') === cls) continue;
          group.setAttribute('class', cls);
          if (name === 'used') flow.setAttribute('pathLength', '100');
          else flow.removeAttribute('pathLength');
          if (name === 'used' && !near) layer.prepend(group);
          if (name === 'error' || name === 'flow' || near) layer.append(group);
        }
      }
    };
  };
})();
