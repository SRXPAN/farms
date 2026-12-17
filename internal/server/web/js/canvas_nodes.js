'use strict';
// Cards of the canvas. Content is rebuilt only when the node really changed.
(() => {
  const { el, box, icon, small } = FW;

  const stats = node => node.stats.length ? box('node-stats', node.stats.map(([value, caption, tone]) =>
    el('span', { class: tone || null }, value !== '' && el('b', {}, typeof value === 'number' ? FW.num(value) : value), value !== '' && ' ', caption))) : null;

  // What happens inside right now: a caption, the video name and a progress bar.
  const live = node => {
    if (!node.live) return null;
    const { label, pct, subject } = node.live;
    const bar = el('progress', { max: 100, value: pct == null ? null : Math.round(pct), 'aria-label': 'Прогрес' });
    return box('node-live', el('strong', { class: 'ellipsis' }, subject || label),
      box('split', el('small', { class: 'ellipsis' }, subject ? label : 'У роботі'), pct != null && el('b', {}, Math.round(pct) + '%')), bar);
  };
  const alert = node => node.trouble && el('span', { class: 'node-alert ' + node.trouble.tone,
    title: node.trouble.items.map(i => i.title).join('\n') }, node.trouble.tone === 'bad' ? icon('alert', 13) : null, node.trouble.items.length);
  const quick = node => node.quick && FW.btn(null, node.quick[2], node.quick[0], 'node-quick',
    { title: node.quick[1], 'aria-label': node.quick[1] });
  const state = node => box('node-state', el('i', { class: 'dot ' + (node.live ? 'blue pulse' : node.tone) }),
    el('span', { class: 'ellipsis' }, node.live ? 'У роботі' : node.trouble ? node.trouble.items[0].title.split(' · ')[0] : node.state));

  function card(node) {
    return [box('node-head', el('span', { class: 'node-icon ' + node.type }, icon(node.icon, 19)),
      box('node-name', el('strong', { class: 'ellipsis', title: node.title }, node.title), el('small', { class: 'ellipsis' }, node.sub)), quick(node)),
    // The live block is as tall as the numbers and the footer, so the layout does not jump.
    live(node) || stats(node),
    !node.live && box('node-foot', state(node), node.shield && el('span', { class: 'node-shield', title: 'Захисна пауза Shield' }, icon('shield', 14)))];
  }
  function stage(node) {
    return [box('split', el('span', { class: 'node-icon stage' }, icon(node.icon, 21)),
      el('i', { class: 'dot ' + (node.live ? 'blue pulse' : node.tone) })),
    box('node-name', el('strong', {}, node.title), el('small', { class: 'ellipsis' }, node.sub)),
    live(node) || stats(node)];
  }
  function ghost(node) {
    return [el('span', { class: 'node-icon' }, icon('plus', 20)), box('node-name', el('strong', {}, node.title), small(node.sub))];
  }
  function phone(node) {
    const d = node.data;
    const hot = d.temperature_c >= 43 ? 'bad' : d.temperature_c >= 39 ? 'warn' : '';
    const rows = node.accounts.slice(0, 4).map(a => el('span', { class: 'phone-account' },
      icon(a.platform, 15), el('span', { class: 'ellipsis' }, a.handle), FW.shielded(a) && icon('shield', 13)));
    return [box('phone-top', el('i', { class: 'phone-speaker' })),
      box('phone-screen',
        box('phone-bar', el('span', { class: hot }, icon('temperature', 13), d.temperature_c == null ? '—' : Math.round(d.temperature_c) + '°C'),
          el('span', {}, d.battery_pct == null ? '—' : d.battery_pct + '%', FW.battery(d.battery_pct ?? 0))),
        box('node-name', el('strong', { class: 'ellipsis' }, node.title), el('small', { class: 'ellipsis' }, node.sub || 'Android')),
        live(node) || box('phone-state', state(node), node.next && small('Пост ' + FW.when(node.next.scheduled_at))),
        box('phone-accounts', rows.length ? rows : small('Каналів ще немає'),
          node.accounts.length > 4 && small('Ще ' + (node.accounts.length - 4)))),
      box('phone-home', el('i', {}))];
  }
  const VIEWS = { stage, ghost, phone };

  // Everything visible on the card. Callbacks and raw rows stay out of the signature.
  const signature = n => JSON.stringify([n.title, n.sub, n.tone, n.state, n.stats, n.icon, n.shield, n.next?.scheduled_at,
    n.live && [n.live.label, n.live.subject, n.live.pct && Math.round(n.live.pct)], n.trouble?.items.map(i => i.title), n.trouble?.tone,
    n.type === 'phone' && [n.data.battery_pct, n.data.temperature_c, n.accounts.map(a => [a.handle, a.health_status])]]);

  FW.drawNode = (node, previous) => {
    const host = previous || el('div', { class: 'node', tabindex: 0, role: 'group', 'data-node': node.id });
    host.info = node;
    const key = signature(node);
    if (host.key === key) return host;
    host.key = key;
    const selected = host.classList.contains('selected'), dragging = host.classList.contains('dragging');
    host.className = ['node', node.type, node.col === 'source' || node.type === 'channel' ? 'card-node' : '', 'tone-' + (node.tone || 'idle'),
      node.live && 'working', selected && 'selected', dragging && 'dragging'].filter(Boolean).join(' ');
    host.setAttribute('aria-label', [node.title, node.live?.label || node.trouble?.items[0].title || node.state, 'Відкрити деталі'].filter(Boolean).join('. '));
    const ports = [node.col !== 'source' && 'in', node.id !== 'analytics' && 'out', ['analytics', 'script'].includes(node.id) && 'down']
      .filter(Boolean).map(side => el('i', { class: 'port ' + side }));
    host.replaceChildren(...[...(VIEWS[node.type] || card)(node), ...ports, alert(node)].filter(Boolean));
    return host;
  };
})();
