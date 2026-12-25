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

  const signature = (n, shots) => JSON.stringify([shots, n.title, n.line, n.tone, n.state, n.icon, n.battery, tooltip(n),
    n.live?.pct != null && Math.round(n.live.pct), Boolean(n.live), n.trouble?.tone, n.data?.proxy_env_key, n.data?.auto_draft]);

  FW.drawNode = (node, previous) => {
    const host = previous || el('div', { class: 'node', tabindex: 0, role: 'button', 'data-node': node.id });
    if (!previous) {
      host.addEventListener('pointerenter', () => { if (!host.classList.contains('dragging')) host.classList.add('is-hovered'); });
      host.addEventListener('pointerleave', () => host.classList.remove('is-hovered'));
    }
    host.info = node;
    if (node.type !== 'ghost') host.setAttribute('aria-keyshortcuts', 'Enter Shift+Enter');
    const shots = previews(node), key = signature(node, shots);
    if (host.key === key) return host;
    host.key = key;
    const kept = ['selected', 'dragging', 'fresh', 'guide-focus', 'is-hovered', 'is-active'].filter(c => host.classList.contains(c));
    host.className = ['node', node.type, node.trouble?.tone === 'bad' && 'failed', node.live && 'working', ...kept].filter(Boolean).join(' ');
    host.dataset.tone = node.live ? 'blue' : (node.tone || '');
    host.title = tooltip(node);
    host.setAttribute('aria-label', tooltip(node).replace(/\n/g, '. '));
    const ports = [node.col !== 'source' && 'in', node.id !== 'analytics' && 'out', ['analytics', 'script'].includes(node.id) && 'down']
      .filter(Boolean).map(side => el('i', { class: FW.portClass(node.id, side) }));
    host.replaceChildren(...[glyph(node, shots, host),
      box('node-text', el('strong', { class: 'ellipsis' }, node.title), second(node)),
      node.type !== 'ghost' && el('i', { class: 'dot ' + (node.live ? 'flow pulse' : node.tone) }), quickActions(host), ...ports].filter(Boolean));
    return host;
  };
  const qbtn = (title, glyphName, fn, extra = '') => {
    const button = FW.ib(title, glyphName, fn, ('small node-qbtn ' + extra).trim());
    button.dataset.ui = '';
    button.addEventListener('pointerdown', e => e.stopPropagation());
    button.addEventListener('click', e => e.stopPropagation());
    return button;
  };
  async function testChannelProxy(channel) {
    const resp = await fetch('/api/channels/' + encodeURIComponent(channel.id) + '/test-proxy', {
      method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, mode: 'same-origin', body: '{}'
    });
    const res = await resp.json().catch(() => null);
    if (!resp.ok || !res) throw Error(res?.error || 'Помилка перевірки проксі');
    FW.toast(res.detail || (res.ok ? 'Проксі OK' : 'Помилка проксі'), res.ok ? 'ok' : 'bad');
  }
  function quickRun(node) {
    const d = node.data || {};
    if (node.type === 'topic') return qbtn('Скаутити', 'search', () => FW.scout(d));
    if (node.type === 'feed') return qbtn('Опитати фід', 'refresh', () => FW.act('feeds/poll', { auto_draft: Boolean(d.auto_draft) }, 'Фіди опитано'));
    if (node.type === 'donor') return qbtn('Перевірити', 'refresh', () => FW.act('channels/poll', {}, 'Перевірку запущено'));
    if (node.id === 'import') return qbtn('Обробити чергу', 'play', () => FW.act('run', { dry_run: false }, 'Обробку запущено'));
    if (node.id === 'qc') return qbtn('Перевірити ролик', 'quality', () => FW.act('studio/qc-check', { variant_id: '', brand_id: FW.brand || '' }, 'Замір QC оновлено'));
    if (node.type === 'phone') return qbtn('Сканувати', 'refresh', () => FW.act('devices/scan', {}, r => 'Телефонів: ' + (r.devices?.length ?? 0)));
    if (node.id === 'analytics') return qbtn('Оновити метрики', 'refresh', () => FW.act('metrics/collect', {}, 'Збір метрик запущено'));
    if (node.type === 'channel' && d.proxy_env_key) return qbtn('Тест проксі', 'chain', () => testChannelProxy(d));
    return null;
  }
  // Quick actions float above the top-right corner on hover/focus/select so the card size never shifts.
  function quickActions(host) {
    const node = host.info;
    if (!node || node.type === 'ghost') return null;
    const items = [quickRun(node), FW.hasNodeStudio?.(node) && qbtn('Налаштувати', 'sliders', () => FW.openNodeStudio(node), 'node-gear')].filter(Boolean);
    return items.length ? box('node-quick-actions', items) : null;
  }
})();
