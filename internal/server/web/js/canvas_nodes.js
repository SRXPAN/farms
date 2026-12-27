'use strict';
// Cards of the schema: a head with the state, the settings and the run button. The body comes from node_media.js.
(() => {
  const { el, box, icon } = FW;
  const busyNodes = new Set();
  FW.isNodeTriggering = id => busyNodes.has(id);

  // The state of the card: a dot and at most a few words, the progress while the stage works.
  function secondLine(node) {
    const live = node.live, triggering = busyNodes.has(node.id);
    const dot = el('i', { class: 'dot ' + (live || triggering ? 'flow pulse' : node.tone || '') });
    if (live && node.id !== 'script') { // the script card has its own bar in the body
      const pct = live.pct == null ? null : Math.round(live.pct);
      return box('node-line', dot, el('progress', { max: 100, value: pct, 'aria-label': 'Прогрес' }), pct != null && el('b', {}, pct + '%'));
    }
    const bad = node.trouble?.tone === 'bad';
    const told = bad && !node.keepLine && !live;
    const text = told ? node.trouble.items[0].short : node.line || node.state;
    return text && el('div', { class: 'node-line' + (told ? ' bad' : '') }, dot, el('span', { class: 'ellipsis' }, text));
  }

  const tooltip = node => [node.title, node.live ? [node.live.subject, node.live.label].filter(Boolean).join(' · ')
    : node.trouble ? node.trouble.items.map(i => i.title).join('\n') : node.state].filter(Boolean).join('\n');

  async function testChannelProxy(channel) {
    const resp = await fetch('/api/channels/' + encodeURIComponent(channel.id) + '/test-proxy', {
      method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, mode: 'same-origin', body: '{}'
    });
    const res = await resp.json().catch(() => null);
    if (!resp.ok || !res) throw Error(res?.error || 'Помилка перевірки проксі');
    FW.toast(res.detail || (res.ok ? 'Проксі OK' : 'Помилка проксі'), res.ok ? 'ok' : 'bad');
  }

  function runSpec(node) {
    const d = node.data || {};
    if (node.type === 'topic') {
      const clean = d.clean_shots_count ?? d.shots_clean ?? 0;
      const minStock = d.autopilot_min_stock || d.min_clean_shots || 8;
      return clean < minStock
        ? ['Шукати кадри', 'play', () => FW.scout(d)]
        : ['Створити відео', 'play', () => FW.generate(d, 1, false)];
    }
    if (node.type === 'feed') return ['Опитати фід', 'refresh', () => FW.act('feeds/poll', { auto_draft: Boolean(d.auto_draft) }, 'Фіди опитано')];
    if (node.type === 'donor') return ['Перевірити', 'refresh', () => FW.act('channels/poll', {}, 'Перевірку запущено')];
    if (node.id === 'scout') return ['Шукати кадри', 'play', () => {
      const t = (FW.data.topics?.topics || []).filter(x => FW.inBrand(x.brand_id)).sort((a, b) => a.shots_clean - b.shots_clean)[0];
      return t ? FW.scout(t) : FW.openNodeStudio(node);
    }];
    if (node.id === 'import') return ['Обробити чергу', 'play', () => FW.act('run', { dry_run: false }, 'Обробку запущено')];
    if (node.id === 'script') return ['Нова чернетка', 'play', () => {
      const t = (FW.data.topics?.topics || []).find(x => FW.inBrand(x.brand_id));
      return t ? FW.generate(t, 1, true) : FW.openNodeStudio(node);
    }];
    if (node.id === 'voice' || node.id === 'render') return ['Запустити етап', 'play', () => FW.act('run', { dry_run: false }, 'Обробку запущено')];
    if (node.id === 'qc') return ['Перевірити ролик', 'play', () => FW.act('studio/qc-check', { variant_id: '', brand_id: FW.brand || '' }, 'Замір QC оновлено')];
    if (node.type === 'phone') return ['Сканувати', 'refresh', () => FW.act('devices/scan', {}, r => 'Телефонів: ' + (r.devices?.length ?? 0))];
    if (node.type === 'channel') {
      if (FW.missionNodes?.banned(node)) return null; // the card body has the way out of the ban
      if (d.publish_mode === 'camoufox' && FW.needsLogin(d)) return ['Увійти', 'signIn', () => FW.login(d)];
      if (d.proxy_env_key) return ['Тест проксі', 'chain', () => testChannelProxy(d)];
      const next = FW.nextPost([d.id]);
      return next ? ['Опублікувати', 'play', () => FW.publishDrawer(next)] : null; // the settings button is next to it
    }
    if (node.id === 'outbox') return ['Експорт', 'play', () => FW.exportAll()];
    if (node.id === 'analytics') return ['Оновити метрики', 'refresh', () => FW.act('metrics/collect', {}, 'Збір метрик запущено')];
    return null;
  }

  function runButton(node) {
    const spec = runSpec(node);
    if (!spec) return null;
    const [title, glyphName, fn] = spec;
    const writing = node.id === 'script' && Boolean(node.live);
    const triggering = busyNodes.has(node.id) || writing;
    const wrapped = async button => {
      busyNodes.add(node.id);
      const card = button.closest('.node');
      card?.classList.add('is-triggering');
      const dot = card?.querySelector('.node-line .dot');
      if (dot) dot.className = 'dot flow pulse';
      FW.emit('trigger', node.id);
      try {
        return await fn(button);
      } finally {
        busyNodes.delete(node.id);
        const current = document.querySelector(`.node[data-node="${CSS.escape(node.id)}"]`);
        if (current) {
          current.classList.remove('is-triggering');
          current.key = '';
          if (current.info) FW.drawNode(current.info, current);
        }
        FW.emit('trigger', node.id);
      }
    };
    const button = FW.ib(writing ? 'Сценарій готується' : title, writing ? 'refresh' : glyphName, wrapped, 'small node-run');
    button.dataset.ui = '';
    if (triggering) {
      button.disabled = true;
      button.setAttribute('aria-busy', 'true');
    }
    button.addEventListener('pointerdown', e => e.stopPropagation());
    button.addEventListener('click', e => e.stopPropagation());
    return button;
  }

  // Settings of the step. Out of the way until the card is pointed at, focused or selected, always reachable by Tab.
  function gearButton(node) {
    if (!FW.hasNodeStudio?.(node)) return null;
    const gear = FW.ib('Налаштувати', 'sliders', () => FW.openNodeStudio(node), 'small node-gear');
    gear.dataset.ui = '';
    gear.addEventListener('pointerdown', e => e.stopPropagation());
    gear.addEventListener('click', e => e.stopPropagation());
    return gear;
  }

  const signature = n => JSON.stringify([
    n.title, n.line, n.tone, n.state, n.icon, n.battery, n.preview,
    tooltip(n), n.live?.pct != null && Math.round(n.live.pct), Boolean(n.live), n.trouble?.tone,
    busyNodes.has(n.id), n.data?.proxy_env_key, n.data?.auto_draft, n.data?.publish_mode, n.data?.session_status, n.mission
  ]);

  FW.drawNode = (node, previous) => {
    const host = previous || el('div', { class: 'node', tabindex: 0, role: 'button', 'data-node': node.id });
    if (!previous) {
      host.addEventListener('pointerenter', () => { if (!host.classList.contains('dragging')) host.classList.add('is-hovered'); });
      host.addEventListener('pointerleave', () => host.classList.remove('is-hovered'));
    }
    host.info = node;
    if (node.type !== 'ghost') host.setAttribute('aria-keyshortcuts', 'Enter Shift+Enter');
    const key = signature(node);
    if (host.key === key) return host;
    host.key = key;
    const triggering = busyNodes.has(node.id);
    const kept = ['selected', 'dragging', 'fresh', 'guide-focus', 'is-hovered', 'is-active'].filter(c => host.classList.contains(c));
    host.className = ['node', node.type, node.trouble?.tone === 'bad' && 'failed', node.live && 'working', triggering && 'is-triggering', FW.missionNodes?.banned(node) && 'is-banned', ...kept].filter(Boolean).join(' ');
    host.dataset.tone = node.live || triggering ? 'blue' : (node.tone || '');
    host.title = tooltip(node);
    host.setAttribute('aria-label', tooltip(node).replace(/\n/g, '. '));

    const ports = [node.col !== 'source' && 'in', node.id !== 'analytics' && 'out', ['analytics', 'script'].includes(node.id) && 'down']
      .filter(Boolean).map(side => el('i', { class: FW.portClass(node.id, side) }));

    if (node.type === 'ghost') {
      host.replaceChildren(...[
        el('span', { class: 'node-icon' }, icon(node.icon, 18)),
        box('node-text', el('strong', { class: 'ellipsis' }, node.title)),
        ...ports
      ].filter(Boolean));
      return host;
    }

    const head = box('node-head', FW.nodeMedia.glyph(node),
      box('node-text', el('strong', { class: 'ellipsis' }, node.title), secondLine(node)),
      box('node-actions', gearButton(node), runButton(node)));
    host.replaceChildren(...[head, FW.nodeMedia.body(node), ...ports].filter(Boolean));
    return host;
  };
})();
