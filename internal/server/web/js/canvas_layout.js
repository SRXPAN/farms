'use strict';
// Free 4-direction placement with optional 16px snap and deterministic 8px reset layout.
(() => {
  const KEY = 'fastcore.canvas.v2';
  const SNAP_KEY = 'fastcore.canvas.snap';
  const GRID = 8, SNAP = 16, MIN = 16, MAX = 99999;
  const GAP = { column: 40, stage: 40, row: 16, turn: 48, wrap: 24 };
  // The free room of a 1440×900 window and what the lanes add around the cards.
  const SCREEN = { w: 1200, h: 680, side: 32, head: 84 };
  const ORIGIN = { x: 400, y: 1200 };
  const snap8 = v => Math.round(v / GRID) * GRID;
  const snap16 = v => Math.round(v / SNAP) * SNAP;
  const clamp = v => Math.max(MIN, Math.min(MAX, Number.isFinite(v) ? v : MIN));

  function readSnap() {
    try {
      const raw = localStorage.getItem(SNAP_KEY);
      if (raw === null) return true;
      return raw !== '0' && raw !== 'false' && raw !== '"0"';
    } catch { return true; }
  }
  function writeSnap(on) {
    try { localStorage.setItem(SNAP_KEY, on ? '1' : '0'); } catch { /* session only */ }
  }

  let snapOn = readSnap();
  let moved = FW.store.read(KEY, {});
  if (!moved || typeof moved !== 'object' || Array.isArray(moved)) moved = {};

  function column(list, size, x, parts) {
    const at = {};
    const per = Math.ceil(list.length / parts);
    for (let i = 0; i < list.length; i += per) {
      const part = list.slice(i, i + per);
      const height = part.reduce((sum, n) => sum + size(n).h + GAP.row, -GAP.row);
      let y = ORIGIN.y + snap8(-height / 2);
      for (const n of part) {
        at[n.id] = [x, y];
        y = snap8(y + size(n).h + GAP.row);
      }
      x = snap8(x + Math.max(...part.map(n => size(n).w)) + (i + per < list.length ? GAP.wrap : 0));
    }
    return [at, x];
  }

  function arrange(nodes, size, topicParts, otherParts, channelParts) {
    const by = col => nodes.filter(n => n.col === col);
    const srcAll = by('source');
    const topicGroup = [
      ...srcAll.filter(n => n.type === 'topic'),
      ...srcAll.filter(n => n.id === 'add:topic')
    ];
    const otherSources = srcAll.filter(n => n.type !== 'topic' && n.id !== 'add:topic');
    let at = {}, x = ORIGIN.x;
    if (topicGroup.length) {
      const [tAt, tEnd] = column(topicGroup, size, x, topicParts);
      Object.assign(at, tAt);
      x = tEnd;
    }
    if (otherSources.length) {
      if (topicGroup.length) x = snap8(x + GAP.wrap);
      const [oAt, oEnd] = column(otherSources, size, x, otherParts);
      Object.assign(at, oAt);
      x = oEnd;
    }
    x = snap8(x + GAP.column);
    const place = (id, colX, top) => {
      const n = nodes.find(item => item.id === id);
      const rect = size(n);
      at[id] = [colX, ORIGIN.y + snap8(top(rect.h))];
      return rect.w;
    };
    const upper = h => -h - GAP.turn / 2;
    const lower = () => GAP.turn / 2;
    const mid = h => -h / 2;
    // The line folds into two rows: it enters the script below, rises to the voice, passes the montage
    // and comes down to the check. Straight runs stay straight and the cards keep a readable size.
    for (const [top, bottom] of [['scout', 'import'], ['voice', 'script'], ['render', 'qc']]) {
      x = snap8(x + Math.max(place(top, x, upper), place(bottom, x, lower)) + GAP.stage);
    }
    const [channels, end] = column(by('channel'), size, snap8(x + GAP.column - GAP.stage), channelParts);
    Object.assign(at, channels);
    x = snap8(end + GAP.column);
    const right = x + place('analytics', x, mid);
    const top = Math.min(...nodes.map(n => at[n.id][1]));
    const bottom = Math.max(...nodes.map(n => at[n.id][1] + size(n).h));
    return { at, scale: Math.min(SCREEN.w / (right - ORIGIN.x + SCREEN.side), SCREEN.h / (bottom - top + SCREEN.head)) };
  }

  function auto(nodes, size) {
    let best = null;
    const maxParts = count => count < 4 ? 1 : Math.min(4, Math.max(2, Math.ceil(count / 4)));
    const topicCount = nodes.filter(n => n.col === 'source' && (n.type === 'topic' || n.id === 'add:topic')).length;
    const otherCount = nodes.filter(n => n.col === 'source' && n.type !== 'topic' && n.id !== 'add:topic').length;
    const channelCount = nodes.filter(n => n.col === 'channel').length;
    for (let t = 1; t <= maxParts(topicCount); t++) {
      for (let o = 1; o <= maxParts(otherCount); o++) {
        for (let c = 1; c <= maxParts(channelCount); c++) {
          const next = arrange(nodes, size, t, o, c);
          if (!best || next.scale > best.scale * 1.04) best = next;
        }
      }
    }
    return best.at;
  }

  // Free 4-direction clamp across [16, 99999] on both axes.
  function limit(_id, [x, y]) {
    return [clamp(Math.round(x)), clamp(Math.round(y))];
  }

  function overlaps([x, y], { w, h }, taken, pad = GRID) {
    return taken.some(t => x < t.x + t.w + pad && x + w + pad > t.x && y < t.y + t.h + pad && y + h + pad > t.y);
  }

  function align(v, step, dir) {
    if (step <= 1) return Math.round(v);
    if (dir > 0) return Math.ceil(v / step) * step;
    if (dir < 0) return Math.floor(v / step) * step;
    return Math.round(v / step) * step;
  }

  // Finds nearest non-overlapping spot in all 4 directions, aligned to 16px when snap is on.
  function free(_id, at, rect, taken, useSnap = snapOn) {
    const step = useSnap ? SNAP : 1;
    const tx = clamp(align(at[0], step, 0));
    const ty = clamp(align(at[1], step, 0));
    const fits = (x, y) => x >= MIN && x <= MAX && y >= MIN && y <= MAX && !overlaps([x, y], rect, taken, GRID);
    if (fits(tx, ty)) return [tx, ty];

    const candidates = [];
    for (const t of taken) {
      candidates.push(
        [align(t.x - rect.w - GRID, step, -1), ty],
        [align(t.x + t.w + GRID, step, 1), ty],
        [tx, align(t.y - rect.h - GRID, step, -1)],
        [tx, align(t.y + t.h + GRID, step, 1)],
        [align(t.x - rect.w - GRID, step, -1), align(t.y - rect.h - GRID, step, -1)],
        [align(t.x + t.w + GRID, step, 1), align(t.y - rect.h - GRID, step, -1)],
        [align(t.x - rect.w - GRID, step, -1), align(t.y + t.h + GRID, step, 1)],
        [align(t.x + t.w + GRID, step, 1), align(t.y + t.h + GRID, step, 1)]
      );
    }
    const dirs = [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [-1, 1], [1, -1], [-1, -1]];
    for (let r = 1; r <= 32; r++) {
      for (const [dx, dy] of dirs) candidates.push([tx + dx * r * SNAP, ty + dy * r * SNAP]);
    }
    let best = null, bestDist = Infinity;
    for (const [cx, cy] of candidates) {
      if (!fits(cx, cy)) continue;
      const dist = Math.hypot(cx - tx, cy - ty);
      if (dist < bestDist) { bestDist = dist; best = [cx, cy]; }
    }
    return best || [tx, ty];
  }

  function defaultMeasure(node) {
    const el = document.querySelector(`.node[data-node="${CSS.escape(node.id)}"]`);
    if (el?.offsetWidth && el?.offsetHeight) return { w: el.offsetWidth, h: el.offsetHeight };
    if (node.type === 'stage') return { w: 208, h: 256 };
    if (node.type === 'analytics') return { w: 192, h: 256 };
    if (node.type === 'topic') return { w: 216, h: 192 };
    if (node.id === 'add:topic') return { w: 216, h: 56 };
    return { w: 216, h: 112 };
  }

  // Balances nodes into 16px-aligned columns without altering snap preference.
  function autoArrange(graphOrNodes, sizeFn) {
    const nodes = Array.isArray(graphOrNodes) ? graphOrNodes : graphOrNodes?.nodes || [];
    if (!nodes.length) return {};
    const size = sizeFn || defaultMeasure;
    const base = auto(nodes, size);
    const cols = new Map();
    for (const n of nodes) {
      const [bx, by] = base[n.id];
      if (!cols.has(bx)) cols.set(bx, []);
      cols.get(bx).push({ n, rect: size(n), y: by });
    }
    const sortedCols = [...cols.entries()].sort((a, b) => a[0] - b[0]);
    const next = {}, taken = [];
    let minColX = MIN;
    for (const [rawX, items] of sortedCols) {
      const colX = clamp(Math.max(minColX, snap16(rawX)));
      items.sort((a, b) => a.y - b.y);
      let minY = MIN;
      for (const { n, rect, y } of items) {
        const targetY = clamp(Math.max(minY, snap16(y)));
        const pos = free(n.id, [colX, targetY], rect, taken, true);
        next[n.id] = pos;
        taken.push({ ...rect, x: pos[0], y: pos[1] });
        minY = snap16(pos[1] + rect.h + SNAP);
      }
      const maxW = Math.max(...items.map(item => item.rect.w));
      minColX = snap16(colX + maxW + GAP.stage);
    }
    moved = next;
    FW.store.write(KEY, moved);
    return moved;
  }

  FW.layout = {
    limit,
    snapEnabled: () => snapOn,
    setSnap(on) {
      snapOn = Boolean(on);
      writeSnap(snapOn);
      return snapOn;
    },
    hasMoved: () => Object.keys(moved).length > 0,
    get customized() { return Object.keys(moved).length > 0; },
    positions(nodes, size) {
      const at = auto(nodes, size), taken = [];
      const fixed = n => Array.isArray(moved[n.id]) && moved[n.id].length === 2 && moved[n.id].every(Number.isFinite);
      for (const n of nodes.filter(fixed)) {
        const rect = size(n);
        const pos = limit(n.id, moved[n.id]);
        at[n.id] = overlaps(pos, rect, taken, GRID) ? free(n.id, pos, rect, taken, snapOn) : pos;
        taken.push({ ...rect, x: at[n.id][0], y: at[n.id][1] });
      }
      for (const n of nodes.filter(n => !fixed(n))) {
        const rect = size(n);
        const pos = at[n.id];
        at[n.id] = overlaps(pos, rect, taken, GRID) ? free(n.id, pos, rect, taken, false) : pos;
        taken.push({ ...rect, x: at[n.id][0], y: at[n.id][1] });
      }
      return at;
    },
    drop(id, rect, others) {
      moved[id] = free(id, [rect.x, rect.y], rect, others, snapOn);
      FW.store.write(KEY, moved);
      return moved[id];
    },
    autoArrange,
    reset() {
      moved = {};
      FW.store.write(KEY, null);
    }
  };
})();
