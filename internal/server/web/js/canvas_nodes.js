'use strict';
// Cards of the canvas. All of them share one size per column, so the layout never jumps.
(() => {
  const { el, box, icon } = FW;

  // The battery fills the phone itself: the charge is readable without reading.
  function phone(node) {
    const level = Math.max(0, Math.min(100, node.battery ?? 0));
    const tone = level < 15 ? 'bad' : level < 30 ? 'warn' : 'ok';
    return FW.svg('svg', { viewBox: '0 0 24 40', width: 24, height: 40, class: 'phone-glyph ' + tone, 'aria-hidden': 'true', fill: 'none' },
      FW.svg('rect', { x: 1, y: 1, width: 22, height: 38, rx: 4, stroke: 'currentColor', 'stroke-width': 1.5 }),
      FW.svg('rect', { x: 4, y: 6 + 28 * (1 - level / 100), width: 16, height: 28 * level / 100, rx: 1, class: 'phone-charge' }),
      FW.svg('path', { d: 'M10 3.5h4', stroke: 'currentColor', 'stroke-width': 1.5, 'stroke-linecap': 'round' }));
  }
  function second(node) {
    if (node.live) {
      const pct = node.live.pct == null ? null : Math.round(node.live.pct);
      return box('node-line', el('progress', { max: 100, value: pct, 'aria-label': 'Прогрес' }), pct != null && el('b', {}, pct + '%'));
    }
    const text = node.trouble?.tone === 'bad' ? node.trouble.items[0].short : node.line;
    return text && el('div', { class: 'node-line ellipsis' + (node.trouble?.tone === 'bad' ? ' bad' : '') }, text);
  }
  const tooltip = node => [node.title, node.live ? [node.live.subject, node.live.label].filter(Boolean).join(' · ')
    : node.trouble ? node.trouble.items.map(i => i.title).join('\n') : node.state].filter(Boolean).join('\n');
  function previews(n) {
    if (n.type !== 'topic') return [];
    const topics = FW.data.topics, id = n.data.id;
    const urls = topics?.thumbnails?.[id] || topics?.previews?.[id]?.map(shot => '/media/shot/' + encodeURIComponent(shot) + '/thumb');
    return (urls || []).slice(0, 3);
  }

  function glyph(n, shots, host) {
    if (n.type === 'phone') return phone(n);
    const key = JSON.stringify([n.icon, shots]);
    const old = host.querySelector(':scope > .node-icon');
    if (old?.key === key) return old;
    const tile = el('span', { class: 'node-icon' }, icon(n.icon, n.type === 'stage' ? 22 : 20));
    tile.key = key;
    if (shots.length) {
      const images = shots.map(src => el('img', { src, alt: '', decoding: 'async', draggable: 'false',
        onerror: e => e.currentTarget.remove() }));
      tile.prepend(el('span', { class: 'topic-collage', 'aria-hidden': 'true' }, images));
    }
    return tile;
  }

  const signature = (n, shots) => JSON.stringify([shots, n.title, n.line, n.tone, n.icon, n.battery, tooltip(n), n.live?.pct != null && Math.round(n.live.pct), Boolean(n.live), n.trouble?.tone]);

  FW.drawNode = (node, previous) => {
    const host = previous || el('div', { class: 'node', tabindex: 0, role: 'button', 'data-node': node.id });
    host.info = node;
    if (node.type !== 'ghost') host.setAttribute('aria-keyshortcuts', 'Enter Shift+Enter');
    const shots = previews(node), key = signature(node, shots);
    if (host.key === key) return host;
    host.key = key;
    const kept = ['selected', 'dragging', 'fresh'].filter(c => host.classList.contains(c));
    host.className = ['node', node.type, node.trouble?.tone === 'bad' && 'failed', node.live && 'working', ...kept].filter(Boolean).join(' ');
    host.title = tooltip(node);
    host.setAttribute('aria-label', tooltip(node).replace(/\n/g, '. '));
    const ports = [node.col !== 'source' && 'in', node.id !== 'analytics' && 'out', ['analytics', 'script'].includes(node.id) && 'down']
      .filter(Boolean).map(side => el('i', { class: FW.portClass(node.id, side) }));
    host.replaceChildren(...[glyph(node, shots, host),
      box('node-text', el('strong', { class: 'ellipsis' }, node.title), second(node)),
      node.type !== 'ghost' && el('i', { class: 'dot ' + (node.live ? 'flow pulse' : node.tone) }), gear(host), ...ports].filter(Boolean));
    return host;
  };
  // Settings of the node: shown on hover or focus above the top-right corner, never moves the card.
  // data-ui keeps the canvas engine from taking its press for a drag or a pick.
  function gear(host) {
    if (!FW.hasNodeStudio?.(host.info)) return null;
    const button = FW.ib('Налаштувати', 'settings', () => FW.openNodeStudio(host.info), 'small node-gear');
    button.dataset.ui = '';
    return button;
  }
})();
