'use strict';
// Placement on an 8px grid: equal gaps, no overlaps. Only nodes moved by hand are stored.
(() => {
  const KEY = 'fastcore.canvas.v2';
  const GRID = 8, GAP = { column: 72, stage: 40, row: 16, wrap: 40 };
  // Reference screen of the automatic layout. A fixed one keeps cards still while a window is resized.
  const SCREEN = { w: 1360, h: 720 };
  // The middle of the first column. Far from zero, so every wire keeps positive coordinates.
  const ORIGIN = { x: 400, y: 1200 };
  const snap = v => Math.round(v / GRID) * GRID;
  let moved = FW.store.read(KEY, {});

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
    // Two entries of the line: topic footage above, donor videos below.
    x += Math.max(place('scout', h => -h - GAP.row / 2), place('import', () => GAP.row / 2)) + GAP.stage;
    for (const id of ['script', 'voice', 'render', 'qc']) x += place(id, h => -h / 2) + GAP.stage;
    const [channels, end] = column(by('channel'), size, x + GAP.column - GAP.stage, channelParts);
    Object.assign(at, channels);
    x = end + GAP.column;
    const right = x + place('analytics', h => -h / 2);
    const top = Math.min(...nodes.map(n => at[n.id][1])), bottom = Math.max(...nodes.map(n => at[n.id][1] + size(n).h));
    return { at, scale: Math.min(SCREEN.w / (right - ORIGIN.x), SCREEN.h / (bottom - top)) };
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

  const clash = (a, b) => a.x < b.x + b.w + GRID && b.x < a.x + a.w + GRID && a.y < b.y + b.h + GRID && b.y < a.y + a.h + GRID;
  // The closest free place around the wanted one.
  function free(rect, taken) {
    const fits = (x, y) => !taken.some(t => clash({ ...rect, x, y }, t));
    if (fits(rect.x, rect.y)) return [rect.x, rect.y];
    for (let r = GRID; r <= 1200; r += GRID) {
      for (const [dx, dy] of [[0, 1], [0, -1], [1, 0], [-1, 0], [1, 1], [1, -1], [-1, 1], [-1, -1]]) {
        if (fits(rect.x + dx * r, rect.y + dy * r)) return [rect.x + dx * r, rect.y + dy * r];
      }
    }
    return [rect.x, rect.y];
  }

  FW.layout = {
    // Cards placed by hand win, automatic ones make room for them.
    positions(nodes, size) {
      const at = auto(nodes, size), taken = [];
      const fixed = n => Array.isArray(moved[n.id]);
      for (const n of [...nodes.filter(fixed), ...nodes.filter(n => !fixed(n))]) {
        const [x, y] = fixed(n) ? moved[n.id].map(Number) : at[n.id];
        const rect = { x, y, ...size(n) };
        at[n.id] = free(rect, taken);
        taken.push({ ...rect, x: at[n.id][0], y: at[n.id][1] });
      }
      return at;
    },
    // Returns where the dropped card really lands.
    drop(id, rect, others) {
      moved[id] = free({ ...rect, x: snap(rect.x), y: snap(rect.y) }, others);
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
