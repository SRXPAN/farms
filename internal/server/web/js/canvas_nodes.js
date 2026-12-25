'use strict';
// Living workstation cards on the canvas: header strip with Run action + dedicated telemetry body.
(() => {
  const { el, box, icon, svg } = FW;
  const busyNodes = new Set();
  FW.isNodeTriggering = id => busyNodes.has(id);

  // The battery fills the phone itself: the charge is readable without reading.
  function phoneGlyph(node) {
    const level = Math.max(0, Math.min(100, node.battery ?? 0));
    const tone = level < 15 ? 'bad' : level < 30 ? 'warn' : 'ok';
    return svg('svg', { viewBox: '0 0 24 40', width: 18, height: 30, class: 'phone-glyph ' + tone, 'aria-hidden': 'true', fill: 'none' },
      svg('rect', { x: 1, y: 1, width: 22, height: 38, rx: 4, stroke: 'currentColor', 'stroke-width': 1.6 }),
      svg('rect', { x: 4, y: 6 + 28 * (1 - level / 100), width: 16, height: 28 * level / 100, rx: 1, class: 'phone-charge' }),
      svg('path', { d: 'M10 3.5h4', stroke: 'currentColor', 'stroke-width': 1.5, 'stroke-linecap': 'round' }));
  }

  function waveGlyph(active) {
    const heights = [6, 14, 20, 10, 24, 16, 11, 22, 15, 8, 18, 12];
    const bars = heights.map((h, i) => svg('rect', {
      x: i * 4.5 + 1, y: Math.round((26 - h) / 2), width: 2.5, height: h, rx: 1.2
    }));
    return svg('svg', { viewBox: '0 0 54 26', width: 54, height: 26, class: 'node-wave' + (active ? ' active' : ''), 'aria-hidden': 'true' }, ...bars);
  }

  function ratioBar(ok, bad, pending = 0, labels = null) {
    const total = ok + bad + pending;
    const bar = box('node-bar');
    if (total > 0) {
      if (ok > 0) {
        const seg = el('i', { class: 'node-bar-ok' });
        seg.style.flexGrow = String(ok);
        bar.append(seg);
      }
      if (pending > 0) {
        const seg = el('i', { class: 'node-bar-warn' });
        seg.style.flexGrow = String(pending);
        bar.append(seg);
      }
      if (bad > 0) {
        const seg = el('i', { class: 'node-bar-bad' });
        seg.style.flexGrow = String(bad);
        bar.append(seg);
      }
    } else {
      const seg = el('i', { class: 'node-bar-idle' });
      seg.style.flexGrow = '1';
      bar.append(seg);
    }
    if (!labels) return bar;
    return box('node-meter', bar, box('node-stat-row',
      el('span', { class: 'ellipsis' }, labels[0]),
      labels[1] && el('span', { class: 'node-stat-end' }, labels[1])));
  }

  function thumbStrip(urls) {
    if (!urls.length) return null;
    return box('node-thumbs', urls.map(src => el('span', { class: 'node-thumb' },
      el('img', { src, alt: '', decoding: 'async', draggable: 'false', onerror: e => e.currentTarget.parentElement?.remove() }))));
  }

  function secondLine(node) {
    if (node.live) {
      const pct = node.live.pct == null ? null : Math.round(node.live.pct);
      return box('node-line', el('progress', { max: 100, value: pct, 'aria-label': 'Прогрес' }), pct != null && el('b', {}, pct + '%'));
    }
    const bad = node.trouble?.tone === 'bad';
    const text = bad ? node.trouble.items[0].short : node.line;
    return text && el('div', { class: 'node-line ellipsis' + (bad ? ' bad' : '') }, text);
  }

  const tooltip = node => [node.title, node.live ? [node.live.subject, node.live.label].filter(Boolean).join(' · ')
    : node.trouble ? node.trouble.items.map(i => i.title).join('\n') : node.state].filter(Boolean).join('\n');

  const chip = (text, tone = '') => el('span', { class: ('node-chip ellipsis ' + tone).trim() }, text);

  function renderBody(node) {
    const p = node.preview;
    if (!p || node.type === 'ghost') return null;

    if (p.kind === 'topic' || p.kind === 'scout') {
      const thumbs = thumbStrip(p.thumbs || []);
      const summary = p.kind === 'scout'
        ? [p.clean + ' чистих', p.rejected + ' брак']
        : [p.clean + ' / ' + p.rejected, p.lang || ''];
      return box('node-body', thumbs, ratioBar(p.clean, p.rejected, 0, summary));
    }
    if (p.kind === 'feed') {
      return box('node-body',
        el('div', { class: 'node-quote ellipsis' }, p.snippet || 'Немає нових ідей'),
        p.geo && chip(p.geo));
    }
    if (p.kind === 'donor') {
      return box('node-body',
        chip(p.platform),
        chip(p.interval),
        p.failures > 0 && chip('Збоїв ' + p.failures, 'bad'));
    }
    if (p.kind === 'import') {
      const queueLabel = p.pending ? p.pending + ' черга' : p.total + ' всього';
      const sourcesChip = el('button', {
        type: 'button',
        class: 'btn small node-studio-chip',
        title: 'Відкрити студію «Джерела»',
        onclick: e => { e.stopPropagation(); FW.openNodeStudio(node); }
      }, icon('rss', 12), el('span', { class: 'ellipsis' }, 'Стрічки · Імпорт'));
      sourcesChip.dataset.ui = '';
      sourcesChip.addEventListener('pointerdown', e => e.stopPropagation());
      return box('node-body', box('node-stack',
        sourcesChip,
        ratioBar(p.done, 0, p.pending + p.active, [queueLabel, p.done ? p.done + ' готово' : ''])));
    }
    if (p.kind === 'script') {
      return box('node-body',
        el('div', { class: 'node-quote clamp' }, p.hook || 'Очікує сценарію'),
        p.lang && el('span', { class: 'node-tag' }, p.lang));
    }
    if (p.kind === 'voice') {
      const dur = p.durationSec > 0 ? p.durationSec.toFixed(1) + ' с' : '—';
      return box('node-body',
        box('node-stack',
          el('div', { class: 'node-meta ellipsis' }, p.voice),
          el('div', { class: 'node-sub' }, dur)),
        waveGlyph(p.active));
    }
    if (p.kind === 'render') {
      const cover = box('node-cover', p.cover
        ? el('img', { src: p.cover, alt: '', decoding: 'async', draggable: 'false',
          onerror: e => e.currentTarget.replaceWith(icon('film', 14)) })
        : icon('film', 14));
      return box('node-body', cover, box('node-stack',
        el('div', { class: 'node-meta ellipsis' }, p.resolution),
        box('node-chips', p.encoder && chip(p.encoder, 'ok'), chip('9:16'))));
    }
    if (p.kind === 'qc') {
      return box('node-body', box('node-checks', p.chips.map(c =>
        el('span', { class: 'node-check ' + c.state }, el('i', { class: 'node-check-dot' }), el('span', { class: 'ellipsis' }, c.label)))));
    }
    // Phone and channel cards carry a mission line above the chips (mission_nodes.js).
    const withMission = chips => FW.missionNodes?.body(node, chips) || box('node-body', chips);
    if (p.kind === 'phone') {
      return withMission(box('node-chips',
        p.geo && chip(p.geo),
        chip(p.proxyLabel, p.proxyOk ? 'ok' : ''),
        p.model && chip(p.model)));
    }
    if (p.kind === 'channel') {
      return withMission(box('node-chips',
        p.geo && chip(p.geo),
        p.proxyOk && FW.missionNodes?.proxyChip(node) || chip(p.proxyOk ? 'Проксі' : 'Прямий', p.proxyOk ? 'ok' : ''),
        chip(p.limit + '/день')));
    }
    if (p.kind === 'outbox') {
      return box('node-body', box('node-stack',
        el('div', { class: 'node-kpi ellipsis' }, 'Пакети · ' + p.ready),
        el('div', { class: 'node-quote ellipsis' }, p.snippet || 'Немає готових пакетів')));
    }
    if (p.kind === 'analytics') {
      return box('node-body', box('node-stack',
        el('div', { class: 'node-kpi ellipsis' }, 'Перегляди · ' + p.views),
        el('div', { class: 'node-sub ellipsis' }, 'Кліки · ' + p.clicks + ' · Хіти · ' + p.hits)));
    }
    return null;
  }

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
    if (node.type === 'topic') return ['Скаутити', 'play', () => FW.scout(d)];
    if (node.type === 'feed') return ['Опитати фід', 'refresh', () => FW.act('feeds/poll', { auto_draft: Boolean(d.auto_draft) }, 'Фіди опитано')];
    if (node.type === 'donor') return ['Перевірити', 'refresh', () => FW.act('channels/poll', {}, 'Перевірку запущено')];
    if (node.id === 'scout') return ['Скаутити', 'play', () => {
      const t = (FW.data.topics?.topics || []).find(x => FW.inBrand(x.brand_id));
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
      if (next) return ['Опублікувати', 'play', () => FW.publishDrawer(next)];
      return ['Налаштувати', 'play', () => FW.openNodeStudio(node)];
    }
    if (node.id === 'outbox') return ['Експорт', 'play', () => FW.exportAll()];
    if (node.id === 'analytics') return ['Оновити метрики', 'refresh', () => FW.act('metrics/collect', {}, 'Збір метрик запущено')];
    return null;
  }

  function runButton(node) {
    const spec = runSpec(node);
    if (!spec) return null;
    const [title, glyphName, fn] = spec;
    const triggering = busyNodes.has(node.id);
    const wrapped = async button => {
      busyNodes.add(node.id);
      const card = button.closest('.node');
      card?.classList.add('is-triggering');
      const dot = card?.querySelector('.node-head-end .dot');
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
    const button = FW.ib(title, glyphName, wrapped, 'small node-run');
    button.dataset.ui = '';
    if (triggering) {
      button.disabled = true;
      button.setAttribute('aria-busy', 'true');
    }
    button.addEventListener('pointerdown', e => e.stopPropagation());
    button.addEventListener('click', e => e.stopPropagation());
    return button;
  }

  function quickActions(host) {
    const node = host.info;
    if (!node || node.type === 'ghost' || !FW.hasNodeStudio?.(node)) return null;
    const gear = FW.ib('Налаштувати', 'sliders', () => FW.openNodeStudio(node), 'small node-qbtn node-gear');
    gear.dataset.ui = '';
    gear.addEventListener('pointerdown', e => e.stopPropagation());
    gear.addEventListener('click', e => e.stopPropagation());
    return box('node-quick-actions', gear);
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

    const glyph = node.type === 'phone' ? phoneGlyph(node)
      : el('span', { class: 'node-icon' }, icon(node.icon, node.type === 'stage' ? 18 : 16));
    const headEnd = box('node-head-end',
      el('i', { class: 'dot ' + (node.live || triggering ? 'flow pulse' : node.tone) }),
      runButton(node));
    const head = box('node-head', glyph,
      box('node-text', el('strong', { class: 'ellipsis' }, node.title), secondLine(node)),
      headEnd);

    host.replaceChildren(...[head, renderBody(node), quickActions(host), ...ports].filter(Boolean));
    return host;
  };
})();
