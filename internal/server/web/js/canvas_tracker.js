'use strict';
// One video followed live: a pill over the canvas and marks on the stage cards.
// A check marks a stage the video has passed, a pulsing ring the stage it is in now.
(() => {
  const { el, icon, data: D } = FW;
  const WORK = ['MUTATING', 'MUTATED', 'RENDERING', 'RENDERED', 'VALIDATING'];
  const BROKEN = ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'];
  const STAGES = ['script', 'voice', 'render', 'qc'];
  const WORD = { script: 'Сценарій', voice: 'Озвучка', render: 'Монтаж', qc: 'Якість' };
  const RECENT = 30 * 60000;
  let current = null, shown = '';

  const text = value => String(value || '');
  const newest = list => list.sort((a, b) => text(b.updated_at).localeCompare(text(a.updated_at)) ||
    text(b.created_at).localeCompare(text(a.created_at)) || text(a.id).localeCompare(text(b.id)))[0] || null;

  // The newest video in work. A draft on hold waits for the operator, so it is not in work.
  // Without one: the newest video touched in the last 30 minutes.
  function pick() {
    const mine = (D.variants || []).filter(v => FW.inBrand(v.brand_id));
    const busy = mine.filter(v => WORK.includes(v.status) && !v.storyboard_hold);
    if (busy.length) return newest(busy);
    return newest(mine.filter(v => Date.now() - Date.parse(v.updated_at) < RECENT));
  }

  // done: what each stage left behind; at: the stage the video is in now (null when it left the line).
  function progress(v) {
    const done = {
      script: Boolean(FW.json(v.script_json).hook_text),
      voice: Number(v.tts_duration_sec) > 0,
      render: Boolean(v.has_video),
      qc: v.qc_status === 'PASSED'
    };
    const at = {
      MUTATING: 'script',
      MUTATED: v.storyboard_hold ? 'script' : 'voice',
      RENDERING: done.voice ? 'render' : 'voice',
      RENDERED: 'qc',
      VALIDATING: 'qc'
    }[v.status] || null;
    const failed = BROKEN.includes(v.status) || v.qc_status === 'FAILED';
    return { done, at, failed, word: at ? WORD[at] : failed ? 'Збій' : 'Готово' };
  }

  const short = v => 'Ролик #' + text(v.id).replace(/^var_/, '').slice(-4);
  function thumb(v) {
    const blank = () => el('span', { class: 'tracker-thumb' }, icon('film', 16));
    if (!v.has_cover) return blank();
    const img = el('img', { class: 'tracker-thumb', src: '/media/variant/' + encodeURIComponent(v.id) + '/cover', alt: '', decoding: 'async' });
    img.addEventListener('error', () => img.replaceWith(blank()), { once: true });
    return img;
  }

  // The pill: cover, short name, stage. Rebuilt only when one of them changes, so the cover never blinks.
  function render(host, v = pick()) {
    if (!host) return;
    current = v;
    host.hidden = !v;
    if (!v) { shown = ''; return; }
    const p = progress(v);
    const key = JSON.stringify([v.id, p.word, p.at, v.has_cover, v.updated_at]);
    if (key === shown) return;
    shown = key;
    const name = short(v);
    host.title = FW.videoName(v) + ' · ' + p.word;
    host.setAttribute('aria-label', name + ' · ' + p.word);
    host.classList.toggle('has-thumb', Boolean(v.has_cover));
    host.replaceChildren(thumb(v), el('strong', { class: 'ellipsis' }, name),
      el('i', { class: 'dot ' + (p.at ? 'flow pulse' : p.failed ? 'bad' : 'ok') }), el('span', { class: 'ellipsis' }, p.word));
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
    const p = v && progress(v);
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
    pick, progress, render, badges,
    sync(host, cards) {
      const v = pick();
      render(host, v);
      badges(cards, v);
    },
    open() { if (current) FW.studio(current.id); }
  };
})();
