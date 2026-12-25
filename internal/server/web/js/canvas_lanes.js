'use strict';
// Adaptive swimlanes: backdrop zones around the four farm phases that settle gently when cards roam freely.
(() => {
  const { el, box } = FW;
  const LANES = [
    ['Ідеї', ['source']],
    ['Виробництво', ['scout', 'import', 'script', 'voice', 'render', 'qc']],
    ['Публікація', ['channel']],
    ['Ріст і гроші', ['analytics']]
  ];
  const SIDE = 24, HEAD = 56, FOOT = 24, INSET = 16, GAP = 8;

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

  function overlapsOther(band, list) {
    return list.some(b => b.key !== band.key && b.x < band.x + band.w - GAP && band.x < b.x + b.w - GAP);
  }

  function room(band, list) {
    const next = Math.min(Infinity, ...list.filter(b => b.key !== band.key && b.x > band.x).map(b => b.x));
    return Math.max(0, Math.min(band.w - INSET * 2, next - band.x - GAP));
  }

  FW.canvasLanes = {
    bands,
    create(world) {
      const layer = el('div', { class: 'swimlanes', 'aria-hidden': 'true' });
      world.prepend(layer);
      const lanes = new Map();
      return {
        draw(list) {
          const keep = new Set(list.map(b => b.key));
          for (const [key, lane] of lanes) if (!keep.has(key)) { lane.host.remove(); lanes.delete(key); }
          const tangled = list.some(b => overlapsOther(b, list));
          layer.classList.toggle('is-tangled', tangled);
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
            const collided = overlapsOther(band, list);
            host.classList.toggle('is-mixed', collided);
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
