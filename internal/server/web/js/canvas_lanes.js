'use strict';
// Swimlanes: four numbered parts of the farm behind the cards. They are measured from the real card
// rectangles after every layout and drag, live in the world below the wires and never take a click.
(() => {
  const { el, box } = FW;
  const LANES = [
    ['Ідеї', ['source']],
    ['Виробництво', ['scout', 'import', 'script', 'voice', 'render', 'qc']],
    ['Публікація', ['channel']],
    ['Ріст і гроші', ['analytics']]
  ];
  // SIDE: room left and right of the cards. HEAD: header band above the topmost card (16 + 16 + 24).
  // FOOT: room below the lowest card or the feedback loop. INSET: header offset inside a lane.
  const SIDE = 24, HEAD = 56, FOOT = 24, INSET = 16, GAP = 8;

  // rects: [{ id, x, y, w, h }]; nodes: graph nodes with their column; floor: y of the feedback loop.
  // Every lane shares one top and one bottom, so the headers stand on one line.
  function bands(rects, nodes, floor = -Infinity) {
    if (!rects.length) return [];
    const col = new Map(nodes.map(n => [n.id, n.col]));
    const top = Math.min(...rects.map(r => r.y)) - HEAD;
    const bottom = Math.max(floor, ...rects.map(r => r.y + r.h)) + FOOT;
    return LANES.map(([title, cols], i) => {
      const own = rects.filter(r => cols.includes(col.get(r.id)));
      if (!own.length) return null;
      const x = Math.min(...own.map(r => r.x)) - SIDE;
      const right = Math.max(...own.map(r => r.x + r.w)) + SIDE;
      return { key: String(i + 1), title, x, y: top, w: right - x, h: bottom - top };
    }).filter(Boolean);
  }

  // A header never runs into the next lane: it stops before the next header begins.
  function room(band, list) {
    const next = Math.min(Infinity, ...list.filter(b => b.x > band.x).map(b => b.x));
    return Math.max(0, Math.min(band.w - INSET * 2, next - band.x - GAP));
  }

  FW.canvasLanes = {
    bands,
    // The layer goes first in the world: below the wires, below the cards.
    create(world) {
      const layer = el('div', { class: 'swimlanes', 'aria-hidden': 'true' });
      world.prepend(layer);
      const lanes = new Map();
      return {
        draw(list) {
          const keep = new Set(list.map(b => b.key));
          for (const [key, lane] of lanes) if (!keep.has(key)) { lane.host.remove(); lanes.delete(key); }
          for (const band of list) {
            let lane = lanes.get(band.key);
            if (!lane) {
              const head = el('div', { class: 'swimlane-head' }, el('b', {}, band.key + '.'), ' ' + band.title);
              lane = { host: box('swimlane', head), head };
              lane.host.dataset.lane = band.key;
              layer.append(lane.host);
              lanes.set(band.key, lane);
            }
            const { host, head } = lane;
            host.style.transform = `translate(${band.x}px, ${band.y}px)`;
            host.style.width = band.w + 'px';
            host.style.height = band.h + 'px';
            head.style.maxWidth = room(band, list) + 'px';
          }
        }
      };
    }
  };
})();
