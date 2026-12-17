'use strict';
// Default left-to-right placement. Only nodes moved by hand are stored.
(() => {
  const KEY = 'fastcore.canvas.positions';
  const GAP = { x: 64, stage: 34, y: 22, wrap: 26 };
  // Reference screen of the automatic layout. A fixed one keeps cards still while a window is resized.
  const SCREEN = { w: 1360, h: 720 };
  let moved = FW.store.read(KEY, {});

  function column(list, size, x, parts) {
    const at = {};
    const per = Math.ceil(list.length / parts);
    for (let i = 0; i < list.length; i += per) {
      const part = list.slice(i, i + per);
      const height = part.reduce((sum, n) => sum + size(n).h + GAP.y, -GAP.y);
      let y = -height / 2;
      for (const n of part) {
        at[n.id] = [x, Math.round(y)];
        y += size(n).h + GAP.y;
      }
      x += Math.max(...part.map(n => size(n).w)) + (i + per < list.length ? GAP.wrap : 0);
    }
    return [at, x];
  }

  function arrange(nodes, size, sourceParts, channelParts) {
    const by = col => nodes.filter(n => n.col === col);
    let [at, x] = column(by('source'), size, 0, sourceParts);
    x += GAP.x;
    const place = (id, top) => {
      const n = nodes.find(item => item.id === id);
      at[id] = [x, Math.round(top(size(n)))];
      return size(n).w;
    };
    // Two entries of the pipeline: topic footage above, donor videos below.
    x += Math.max(place('scout', s => -s.h - 14), place('import', () => 14)) + GAP.stage;
    for (const id of ['script', 'voice', 'render', 'qc']) x += place(id, s => -s.h / 2) + GAP.stage;
    const [channels, end] = column(by('channel'), size, x + GAP.x - GAP.stage, channelParts);
    Object.assign(at, channels);
    x = end + GAP.x;
    const right = x + place('analytics', s => -s.h / 2);
    const top = Math.min(...nodes.map(n => at[n.id][1])), bottom = Math.max(...nodes.map(n => at[n.id][1] + size(n).h));
    return { at, scale: Math.min(SCREEN.w / right, SCREEN.h / (bottom - top)) };
  }

  FW.layout = {
    // Long groups continue in a second column when this makes the whole farm larger on screen.
    auto(nodes, size) {
      let best = null;
      const parts = col => Math.min(3, nodes.filter(n => n.col === col).length);
      for (let s = 1; s <= parts('source'); s++) {
        for (let c = 1; c <= parts('channel'); c++) {
          const next = arrange(nodes, size, s, c);
          if (!best || next.scale > best.scale * 1.04) best = next;
        }
      }
      return best.at;
    },
    positions(nodes, size) {
      const at = this.auto(nodes, size);
      for (const n of nodes) {
        if (Array.isArray(moved[n.id])) at[n.id] = moved[n.id].map(Number);
      }
      return at;
    },
    remember(id, point) {
      moved[id] = point.map(Math.round);
      FW.store.write(KEY, moved);
    },
    get customized() { return Object.keys(moved).length > 0; },
    reset() {
      moved = {};
      FW.store.write(KEY, null);
    }
  };
})();
