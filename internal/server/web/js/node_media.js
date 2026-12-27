'use strict';
// The living body of a node card: stills, waveform, checks and totals. Real data only, an empty state otherwise.
// canvas_graph.js collects the numbers, canvas_nodes.js draws the head and the actions around this body.
(() => {
  const { el, box, icon, svg } = FW;
  const still = (src, glyph = 'film') => el('img', { src, alt: '', decoding: 'async', draggable: 'false',
    onerror: e => e.currentTarget.replaceWith(icon(glyph, 20)) });
  const chip = (text, tone = '') => el('span', { class: ('node-chip ellipsis ' + tone).trim() }, text);
  const pair = (left, right, tone = '') => box('node-stat-row', el('span', { class: 'ellipsis' }, left),
    right && el('span', { class: ('node-stat-end ' + tone).trim() }, right));
  const quote = (text, empty) => el('div', { class: 'node-quote' + (text ? '' : ' none'), title: text || null }, text || empty);

  // ---------- facts loaded once in a while, outside the regular refresh ----------
  const facts = new Map();
  FW.nodeFact = (key, path, ttl = 60000, pick = v => v) => {
    const entry = facts.get(key) || { at: -Infinity, value: null, busy: false };
    facts.set(key, entry);
    if (facts.size > 40) facts.delete(facts.keys().next().value);
    if (!entry.busy && Date.now() - entry.at > ttl) {
      entry.busy = true;
      FW.get(path).then(reply => { entry.value = pick(reply) ?? null; FW.emit('health'); }).catch(() => {})
        .finally(() => { entry.at = Date.now(); entry.busy = false; });
    }
    return entry.value;
  };

  // ---------- pictures ----------
  // A thin split line along the bottom edge: the accepted share against the rejected one.
  function splitLine(clean, rejected) {
    const bar = box('node-split');
    for (const [n, cls] of [[clean, 'ok'], [rejected, 'bad']]) {
      if (!n) continue;
      const part = el('i', { class: cls });
      part.style.flexGrow = String(n);
      bar.append(part);
    }
    return bar;
  }
  function screen(p, max) {
    const list = (p.thumbs || []).slice(0, max);
    return el('div', { class: 'node-screen n' + list.length, 'aria-hidden': 'true' },
      list.length ? list.map(src => still(src, 'image')) : icon('image', 20), splitLine(p.clean, p.rejected));
  }
  function topicScreen(p) {
    const thumb = (p.thumbs || [])[0];
    return el('div', { class: 'topic-screen' },
      thumb ? still(thumb, 'image') : icon('image', 20),
      p.geo && el('span', { class: 'topic-geo' }, p.geo),
      p.showBrand && p.brandName && el('span', { class: 'topic-brand ellipsis' }, p.brandName));
  }

  // ---------- the voice: real peaks of the last narration ----------
  const BARS = 36;
  function wave(peaks) {
    const list = (peaks || []).map(v => Math.abs(Array.isArray(v) ? Math.max(...v.map(Math.abs)) : v));
    const top = Math.max(...list, 0) || 1, step = list.length / BARS;
    const bars = Array.from({ length: BARS }, (_, i) => {
      const part = list.slice(Math.floor(i * step), Math.max(Math.floor(i * step) + 1, Math.floor((i + 1) * step)));
      const h = list.length ? Math.max(3, Math.round(part.reduce((a, b) => a + b, 0) / part.length / top * 40)) : 3;
      return svg('rect', { x: i * 5 + 1, y: (40 - h) / 2, width: 3, height: h, rx: 1.5 });
    });
    return svg('svg', { viewBox: '0 0 180 40', class: 'node-wave' + (list.length ? '' : ' idle'), 'aria-hidden': 'true' }, ...bars);
  }

  // ---------- the quality checklist ----------
  function qcSummary(vars) {
    const failed = vars.find(v => v.status === 'REVIEW_BUFFER' && v.qc_status === 'FAILED');
    const latest = failed || vars.find(v => FW.json(v.qc_report, {}).checks?.length || ['PASSED', 'FAILED'].includes(v.qc_status)) || vars[0];
    const report = FW.json(latest?.qc_report, {});
    const checks = Array.isArray(report.checks) ? report.checks : [];
    const reasons = (report.reasons || []).join(' ');
    const pick = (names, words) => {
      const found = checks.find(c => names.includes(c.name) && c.ok === false) || checks.find(c => names.includes(c.name));
      if (found) return found.ok === true ? 'ok' : found.ok === false ? 'bad' : 'idle';
      if (latest?.qc_status === 'PASSED') return 'ok';
      return latest?.qc_status === 'FAILED' && words.test(reasons) ? 'bad' : 'idle';
    };
    return {
      kind: 'qc',
      chips: [
        { label: 'Звук', state: pick(['audio'], /звук|lufs|audio/i) },
        { label: 'Кадр', state: pick(['picture', 'opening', 'resolution'], /кадр|чорн|black|freeze|відео/i) },
        { label: 'Субтитри', state: pick(['subtitles'], /субтитр|sub/i) },
        { label: 'Темп', state: pick(['duration', 'freeze'], /тривал|темп|dur/i) }
      ]
    };
  }
  const CHECK = { ok: ['check', 'Гаразд'], bad: ['close', 'Брак'], idle: ['minus', 'Немає оцінки'] };

  // ---------- the script being written ----------
  function writing(job) {
    const title = FW.human(job.title) || 'Новий сценарій';
    return box('node-writing', el('p', { class: 'node-hook', title }, title),
      pair(job.stage_label, job.progress_pct != null && job.progress_pct + '%'), FW.scriptBar(job));
  }

  // ---------- bodies ----------
  const BODY = {
    topic: p => {
      const maxStock = Math.max(1, p.minStock || 8);
      const clean = Math.max(0, p.clean || 0);
      const ready = clean >= maxStock;
      const mode = p.auto ? 'Авто ' + (p.perDay || 1) + '/день' : 'Вручну';
      return box('node-body topic-body',
        topicScreen(p),
        box('topic-meta-row',
          el('span', { class: 'topic-meta-left ellipsis' }, FW.count(p.stories || 0, 'сюжет', 'сюжети', 'сюжетів')),
          el('span', { class: 'topic-meta-right ellipsis' }, p.format + ' · ' + mode)),
        box('topic-stock',
          box('topic-stock-head',
            el('span', { class: 'ellipsis' }, 'Запас ' + clean + ' / ' + maxStock),
            el('span', { class: 'topic-stock-state ' + (ready ? 'ok' : 'warn') }, ready ? 'Готова' : 'Добір кадрів')),
          el('progress', { class: 'topic-stock-bar ' + (ready ? 'ok' : 'warn'), max: maxStock, value: Math.min(maxStock, clean), 'aria-label': 'Запас кадрів' })));
    },
    scout: p => box('node-body tall', screen(p, 3),
      box('node-stack scout-counts', pair(p.clean + ' прийнято', p.rejected > 0 && p.rejected + ' брак', 'bad'),
        (p.text > 0 || p.untagged > 0) && pair(p.text > 0 ? p.text + ' з текстом' : p.untagged + ' без оцінки',
          p.text > 0 && p.untagged > 0 && p.untagged + ' без оцінки', 'quiet'))),
    feed: p => box('node-body', quote(p.snippet, 'Немає нових ідей'), p.geo && chip(p.geo)),
    donor: p => box('node-body', chip(p.platform), chip(p.interval), p.failures > 0 && chip('Збоїв ' + p.failures, 'bad')),
    // One video that matters now, the shares of the whole import and an honest line under them.
    import: ({ sum, video }) => box('node-body tall',
      video ? box('node-import', box('node-stat-row', FW.sourceBadge(video), video.durationSec > 0 && el('span', {}, FW.duration(video.durationSec))),
        el('div', { class: 'node-import-title', title: video.title }, video.title),
        video.retry && el('div', { class: 'node-sub ellipsis' }, video.retry))
        : box('node-import', el('div', { class: 'node-quote none' }, 'Додайте посилання, донора або стрічку в налаштуваннях')),
      box('node-stack import-shares', FW.sourcesBar(sum), el('div', { class: 'node-sub ellipsis' + (sum.failed ? ' bad' : '') }, FW.sourcesLine(sum)))),
    // The text being written now, otherwise the newest draft or finished text.
    script: p => box('node-body tall script-body',
      box('node-text-flow', p.job ? writing(p.job) : p.hook ? el('p', { class: 'node-hook', title: p.hook }, p.hook) : el('p', { class: 'node-quote none' }, p.empty),
        !p.job && p.text && el('p', { class: 'node-quote', title: p.text }, p.text)),
      box('node-chips', p.geo && chip(p.geo), p.sec > 0 && chip(p.sec + ' с'), !p.job && p.scenes > 0 && chip(FW.count(p.scenes, 'сцена', 'сцени', 'сцен')))),
    voice: p => box('node-body tall',
      el('div', { class: 'node-meta ellipsis', title: p.voice }, p.voice),
      box('node-sound', wave(p.peaks), p.durationSec > 0 && el('span', { class: 'time-plate' }, FW.duration(p.durationSec))),
      pair(p.engine || (p.voiced ? 'Локальний рушій' : 'Ще немає запису'), p.lang)),
    render: p => box('node-body frame-side',
      box('node-frame', p.cover ? still(p.cover) : icon('film', 20), p.durationSec > 0 && el('span', { class: 'time-plate' }, FW.duration(p.durationSec))),
      box('node-stack', el('div', { class: 'node-meta ellipsis' }, p.resolution), el('div', { class: 'node-sub' }, '9:16'),
        p.fps > 0 && el('div', { class: 'node-sub' }, p.fps + ' fps'), p.encoder && chip(p.encoder))),
    qc: p => el('ul', { class: 'node-body tall node-checks' }, p.chips.map(c => el('li', { class: 'node-check ' + c.state },
      icon(CHECK[c.state][0], 16), el('span', { class: 'ellipsis' }, c.label), el('span', { class: 'node-check-state' }, CHECK[c.state][1])))),
    phone: (p, node) => mission(node, box('node-chips', p.geo && chip(p.geo), chip(p.proxyLabel), !p.geo && p.model && chip(p.model))),
    channel: (p, node) => mission(node, box('node-chips', p.geo && chip(p.geo),
      p.proxyOk && FW.missionNodes?.proxyChip(node) || chip(p.proxyOk ? 'Проксі' : 'Без проксі'), chip(p.limit + '/день'))),
    outbox: p => box('node-body', box('node-stack',
      el('div', { class: 'node-meta ellipsis' }, p.ready ? 'Готові до публікації' : 'Усе передано'),
      el('div', { class: 'node-sub ellipsis' }, p.snippet || 'Немає готових пакетів'))),
    analytics: p => box('node-body tall',
      box('node-total', el('b', {}, p.views), el('span', {}, 'переглядів')),
      box('node-stack rows', pair('Кліки', p.clicks), p.profit != null && pair('Прибуток', p.profit, p.loss ? 'bad' : 'ok'),
        pair('Хіти', String(p.hits)), pair('План', p.modeLabel)))
  };
  // Phone and channel cards carry a mission line above the chips (mission_nodes.js).
  const mission = (node, chips) => FW.missionNodes?.body(node, chips) || box('node-body', chips);

  // ---------- the picture in the head ----------
  // The battery fills the phone itself: the charge is readable without reading.
  function phoneGlyph(node) {
    const level = Math.max(0, Math.min(100, node.battery ?? 0));
    const tone = level < 15 ? 'bad' : level < 30 ? 'warn' : 'ok';
    return svg('svg', { viewBox: '0 0 24 40', width: 20, height: 32, class: 'phone-glyph ' + tone, 'aria-hidden': 'true', fill: 'none' },
      svg('rect', { x: 1, y: 1, width: 22, height: 38, rx: 4, stroke: 'currentColor', 'stroke-width': 1.6 }),
      svg('rect', { x: 4, y: 6 + 28 * (1 - level / 100), width: 16, height: 28 * level / 100, rx: 1, class: 'phone-charge' }),
      svg('path', { d: 'M10 3.5h4', stroke: 'currentColor', 'stroke-width': 1.5, 'stroke-linecap': 'round' }));
  }
  function avatar(node) {
    const letter = [...String(node.title || '').replace(/^@/, '')][0] || '·';
    return el('span', { class: 'node-avatar', 'aria-hidden': 'true' }, letter.toUpperCase(), el('i', {}, icon(node.icon, 12)));
  }

  FW.nodeMedia = {
    qcSummary,
    body: node => node.preview && node.type !== 'ghost' && BODY[node.preview.kind]?.(node.preview, node) || null,
    glyph: node => node.type === 'phone' ? phoneGlyph(node) : node.type === 'channel' ? avatar(node)
      : el('span', { class: 'node-icon' }, icon(node.icon, 20)),
    // Peaks of the newest narration. The key holds the video, so a new voice-over loads its own wave.
    peaks: variant => variant ? FW.nodeFact('voice:' + variant.id + variant.updated_at,
      'studio/node?' + new URLSearchParams({ type: 'voice', brand: variant.brand_id || '' }), 600000, r => r?.output?.last?.peaks) : null,
    // The month's result, only when every cost is known and the whole farm is on the screen.
    profit() {
      if (FW.brand) return null;
      const { profit } = FW.finances(FW.nodeFact('economics', 'economics', 120000));
      return profit == null ? null : profit;
    }
  };
})();
