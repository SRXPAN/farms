'use strict';
// The server picks the last video and the per-brand alternatives, even outside the variants page.
(() => {
  const { el, icon, data: D } = FW;
  const STAGES = ['script', 'voice', 'render', 'qc'];
  const mine = item => FW.inBrand(item.brand_id);
  const pick = () => (FW.brand ? D.topics?.active_by_brand?.[FW.brand] : D.topics?.active_video) || null;
  let current = null;

  // A branch with material is distinct from a running job. An exported package is evidence of a
  // completed path even when an older variant has no render manifest or its local file was retired.
  function branches() {
    const used = new Set(), delivered = new Set();
    const seen = new Set((D.analytics?.videos || []).filter(v => mine(v) && v.views != null).map(v => v.id));
    const accounts = new Set((D.accounts || []).filter(mine).map(a => a.id));
    const send = (id, account, manual = false, measured = false) => {
      delivered.add(id);
      if (!manual && !accounts.has(account)) return;
      const node = manual ? 'outbox' : FW.accountNode(account);
      used.add('qc>' + node);
      if (measured) used.add(node + '>analytics');
    };
    for (const p of FW.ofBrand(D.publications)) {
      if (['CANCELLED', 'SUPERSEDED'].includes(p.status)) continue;
      send(p.variant_id, p.account_id, p.status === 'EXPORTED', seen.has(p.id));
    }
    const head = pick();
    if (head && ['publish', 'outbox'].includes(head.stage)) send(head.id, head.account_id, head.stage === 'outbox');
    for (const t of (D.topics?.topics || []).filter(mine)) {
      if (t.shots_clean || D.topics.previews?.[t.id]?.length) used.add('topic:' + t.id + '>scout');
    }
    for (const item of D.feeds?.items || []) {
      if (['NEW', 'PROMOTED'].includes(item.status)) used.add('feed:' + item.feed_id + '>scout');
    }
    for (const c of (D.channels || []).filter(mine)) {
      if (c.last_polled_at && !c.poll_failures) used.add('donor:' + c.id + '>import');
    }
    const trace = v => {
      const topic = v.topic_id || FW.topicOf(v) || FW.json(v.script_json).topic_id;
      if (topic) {
        used.add('topic:' + topic + '>scout');
        used.add('scout>script');
      } else if (v.source_id) used.add('import>script');
      const checked = delivered.has(v.id) || ['PASSED', 'FAILED'].includes(v.qc_status) || v.stage === 'qc';
      const rendered = checked || v.has_video || v.stage === 'render';
      if (rendered || v.tts_duration_sec > 0 || v.stage === 'voice') used.add('script>voice');
      if (rendered) used.add('voice>render');
      if (checked) used.add('render>qc');
    };
    (D.variants || []).filter(mine).forEach(trace);
    if (head) trace(head);
    return used;
  }

  function thumb(v) {
    const fallback = () => v.has_video ? FW.preview(v, '') : icon('film', 18);
    const child = v.thumbnail ? el('img', { src: v.thumbnail, alt: '', decoding: 'async',
      onerror: e => e.currentTarget.replaceWith(fallback()) }) : fallback();
    return el('span', { class: 'tracker-thumb', 'aria-hidden': 'true' }, child);
  }

  function render(host, v = pick()) {
    current = v;
    if (!host) return;
    const running = Boolean(v && FW.canvas.node(v.stage)?.live);
    const key = JSON.stringify([v, running]);
    if (key === host.key) return;
    host.key = key;
    host.hidden = false;
    host.classList.toggle('empty-tracker', !v);
    host.dataset.stage = v?.stage || '';
    if (!v) {
      host.title = 'Створити відео';
      host.setAttribute('aria-label', host.title);
      host.replaceChildren(icon('plus', 16), host.title);
      return;
    }
    const title = FW.human(v.title) || 'Відео';
    const stage = [v.previous, v.label].filter(Boolean).join(' → ');
    const tone = v.stage === 'error' || v.label === 'Потрібна дія' ? 'bad' : running ? 'flow pulse' : v.has_video ? 'ok' : '';
    host.title = title + ' · ' + stage;
    host.setAttribute('aria-label', 'Відкрити · ' + host.title);
    host.replaceChildren(thumb(v),
      el('span', { class: 'tracker-text' }, el('strong', { class: 'ellipsis' }, title),
        el('span', { class: 'tracker-stage ellipsis' }, el('i', { class: 'dot ' + tone }), stage)),
      el('span', { class: 'tracker-open' }, 'Відкрити', icon('right', 14)));
  }

  function mark(card, state) {
    let badge = card.querySelector(':scope > .track-mark');
    if (!state) { badge?.remove(); return; }
    if (!badge) {
      badge = el('span', { class: 'track-mark', 'aria-hidden': 'true' });
      card.append(badge);
    }
    const cls = 'track-mark ' + state;
    if (badge.className === cls) return;
    badge.className = cls;
    badge.replaceChildren(...(state === 'done' ? [icon('check', 12)] : []));
  }

  // cards: Map of node id -> card element. Stages after the current one never show a check:
  // a video sent back for a new voice must not look rendered.
  function badges(cards, v = current) {
    const row = v && D.variants?.find(item => item.id === v.id);
    const complete = v && ['outbox', 'publish'].includes(v.stage);
    const p = v && {
      at: complete || v.stage === 'qc' && row?.qc_status === 'PASSED' ? null : v.stage,
      done: {
        script: Boolean(FW.json(row?.script_json).hook_text || v.has_video),
        voice: row?.tts_duration_sec > 0,
        render: v.has_video,
        qc: row?.qc_status === 'PASSED'
      }
    };
    let behind = Boolean(p);
    for (const id of STAGES) {
      const card = cards.get(id);
      let state = '';
      if (p && id === p.at) { state = 'at'; behind = false; }
      else if (behind && p.done[id]) state = 'done';
      if (card) mark(card, state);
    }
  }

  FW.canvasTracker = {
    pick, branches, render, badges,
    sync(host, cards) {
      const v = pick();
      render(host, v);
      badges(cards, v);
    },
    open() {
      if (current) return FW.studio(current.id);
      const topics = (D.topics?.topics || []).filter(mine);
      if (!topics.length) return FW.topicForm();
      if (topics.length === 1) return FW.openNode('topic:' + topics[0].id);
      const panel = FW.drawer('Оберіть тему');
      panel.body.append(FW.lines(topics.map(t => FW.line('bulb', t.query, FW.brandName(t.brand_id),
        FW.btn('Обрати', () => { panel.close(); FW.openNode('topic:' + t.id); }, null, 'small')))));
    }
  };
})();
