'use strict';
// Placement on an 8px grid: equal gaps, no overlaps. Only nodes moved by hand are stored.
(() => {
  const KEY = 'fastcore.canvas.v2';
  const GRID = 8, GAP = { column: 64, stage: 24, row: 16, turn: 48, wrap: 40 };
  // Reference screen of the automatic layout. A fixed one keeps cards still while a window is resized.
  const SCREEN = { w: 1360, h: 720 };
  // The middle of the first column. Far from zero, so every wire keeps positive coordinates.
  const ORIGIN = { x: 400, y: 1200 };
  const snap = v => Math.round(v / GRID) * GRID;
  let moved = FW.store.read(KEY, {});
  if (!moved || typeof moved !== 'object' || Array.isArray(moved)) moved = {};
  const limits = new Map();

  function column(list, size, x, parts) {
    const at = {};
    const per = Math.ceil(list.length / parts);
    for (let i = 0; i < list.length; i += per) {
      const part = list.slice(i, i + per);
      const height = part.reduce((sum, n) => sum + size(n).h + GAP.row, -GAP.row);
      let y = ORIGIN.y + snap(-height / 2);
      for (const n of part) {
        at[n.id] = [x, y];
        y += size(n).h + GAP.row;
      }
      x += Math.max(...part.map(n => size(n).w)) + (i + per < list.length ? GAP.wrap : 0);
    }
    return [at, x];
  }

  function arrange(nodes, size, sourceParts, channelParts) {
    const by = col => nodes.filter(n => n.col === col);
    let [at, x] = column(by('source'), size, ORIGIN.x, sourceParts);
    x += GAP.column;
    const place = (id, top) => {
      const n = nodes.find(item => item.id === id);
      at[id] = [x, ORIGIN.y + snap(top(size(n).h))];
      return size(n).w;
    };
    // Two rows keep the graph legible. The script sits on the bottom row for the feedback loop.
    // Scout ─┐     Voice → Render
    //        ├───┐   ↑       ↓
    // Import ┘   Script     QC
    for (const [upper, lower] of [['scout', 'import'], ['voice', 'script'], ['render', 'qc']]) {
      const w = Math.max(place(upper, h => -h - GAP.turn / 2), place(lower, () => GAP.turn / 2));
      x += w + GAP.stage;
    }
    const [channels, end] = column(by('channel'), size, x + GAP.column - GAP.stage, channelParts);
    Object.assign(at, channels);
    x = end + GAP.column;
    const right = x + place('analytics', h => -h / 2);
    const top = Math.min(...nodes.map(n => at[n.id][1])), bottom = Math.max(...nodes.map(n => at[n.id][1] + size(n).h));
    return { at, scale: Math.min(SCREEN.w / (right - ORIGIN.x + 48), SCREEN.h / (bottom - top + 120)) };
  }
  // Long groups continue in a second column when this makes the whole farm larger on screen.
  function auto(nodes, size) {
    let best = null;
    const parts = col => Math.min(col === 'channel' ? 4 : 3, nodes.filter(n => n.col === col).length);
    for (let s = 1; s <= parts('source'); s++) {
      for (let c = 1; c <= parts('channel'); c++) {
        const next = arrange(nodes, size, s, c);
        if (!best || next.scale > best.scale * 1.04) best = next;
      }
    }
    return best.at;
  }

  // A manual drag can rearrange a lane, but cannot cover the neighbouring lane or its title.
  function setLimits(nodes, at, size) {
    limits.clear();
    const rects = nodes.map(n => ({ id: n.id, x: at[n.id][0], y: at[n.id][1], ...size(n) }));
    const bands = FW.canvasLanes.bands(rects, nodes);
    for (const r of rects) {
      const band = bands.find(b => b.x <= r.x && r.x < b.x + b.w);
      if (!band) continue;
      const left = band === bands[0] ? GRID : band.x + 3 * GRID;
      const right = band === bands.at(-1) ? Infinity : band.x + band.w - 3 * GRID - r.w;
      limits.set(r.id, { left, right });
    }
  }

  function limit(id, [x, y]) {
    const { left, right } = limits.get(id) || { left: GRID, right: Infinity };
    return [Math.max(left, Math.min(right, snap(x))), Math.max(GRID, snap(y))];
  }

  // Snap vertically to the nearest free gap, even in a column longer than the viewport.
  function free(id, at, { w, h }, taken) {
    const [x, y] = limit(id, at);
    const near = taken.filter(t => x < t.x + t.w + GRID && t.x < x + w + GRID);
    const fits = top => top >= GRID && near.every(t => top >= t.y + t.h + GRID || top + h + GRID <= t.y);
    if (fits(y)) return [x, y];
    const tops = near.flatMap(t => [t.y - h - GRID, t.y + t.h + GRID]);
    tops.sort((a, b) => Math.abs(a - y) - Math.abs(b - y));
    return [x, tops.find(fits)];
  }

  FW.layout = {
    limit,
    // Cards placed by hand win, automatic ones make room for them.
    positions(nodes, size) {
      const at = auto(nodes, size), taken = [];
      setLimits(nodes, at, size);
      const fixed = n => Array.isArray(moved[n.id]) && moved[n.id].length === 2 && moved[n.id].every(Number.isFinite);
      for (const n of [...nodes.filter(fixed), ...nodes.filter(n => !fixed(n))]) {
        const rect = size(n);
        at[n.id] = free(n.id, fixed(n) ? moved[n.id] : at[n.id], rect, taken);
        taken.push({ ...rect, x: at[n.id][0], y: at[n.id][1] });
      }
      return at;
    },
    // Returns where the dropped card really lands.
    drop(id, rect, others) {
      moved[id] = free(id, [rect.x, rect.y], rect, others);
      FW.store.write(KEY, moved);
      return moved[id];
    },
    get customized() { return Object.keys(moved).length > 0; },
    reset() {
      moved = {};
      FW.store.write(KEY, null);
    }
  };
})();
