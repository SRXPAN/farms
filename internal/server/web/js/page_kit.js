'use strict';
// Shared parts of the page modes: cards, number tiles, segmented filters and the stage strip
// of one video, whose steps open the same Node Studios as the canvas.
(() => {
  const { el, box, icon } = FW;

  // A card with an optional heading row: icon, title, note and actions on the right.
  FW.panel = (head, ...content) => {
    const card = box('pg-panel', content);
    if (head) card.prepend(FW.panelHead(head));
    return card;
  };
  FW.panelHead = ({ title, glyph, note, actions = [] }) => box('pg-head',
    glyph && box('pg-glyph', icon(glyph, 16)), el('h2', {}, title), note && el('small', {}, note),
    box('pg-actions', actions.filter(Boolean)));

  // A number tile. Keeps the .stat contract: the label, then the value in <strong>.
  // spark: the measured values behind the number, oldest first, drawn as a small line.
  FW.kpi = (label, value, { note, glyph, tone, spark } = {}) => el('div', { class: 'stat kpi', 'data-tone': tone || null },
    glyph && box('kpi-glyph', icon(glyph, 16)), el('small', {}, label), el('strong', {}, value), note && el('small', { class: 'kpi-note' }, note),
    spark?.length > 1 && FW.spark(spark, label));
  FW.spark = (values, label) => {
    const W = 96, H = 32, peak = Math.max(1, ...values), low = Math.min(0, ...values);
    const at = values.map((v, i) => [(W * i) / (values.length - 1), H - 3 - ((H - 6) * (v - low)) / (peak - low || 1)]);
    const line = at.map(([x, y], i) => (i ? 'L' : 'M') + x.toFixed(1) + ',' + y.toFixed(1)).join(' ');
    return FW.svg('svg', { class: 'kpi-spark', viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', role: 'img', 'aria-label': label + ': ' + values.length + ' днів' },
      FW.svg('path', { d: line + ` L${W},${H} L0,${H} Z`, class: 'spark-area' }), FW.svg('path', { d: line, class: 'spark-line' }),
      FW.svg('circle', { cx: at.at(-1)[0].toFixed(1), cy: at.at(-1)[1].toFixed(1), r: 2.5, class: 'spark-end' }));
  };
  FW.kpis = (...tiles) => box('pg-kpis', tiles.flat().filter(Boolean));

  // Segmented filter: [{ key, label, count }], disabled when empty, like the module filter of System.
  FW.segments = (choices, selected, onPick, label = 'Фільтр') => {
    const host = el('div', { class: 'module-filters pg-seg', role: 'group', 'aria-label': label });
    const mark = key => [...host.children].forEach(b => b.setAttribute('aria-pressed', String(b.dataset.key === key)));
    for (const c of choices) {
      host.append(el('button', { type: 'button', 'data-key': c.key, disabled: !c.count && c.key !== selected,
        onclick: () => { mark(c.key); onPick(c.key); } }, c.label, el('span', {}, FW.num(c.count))));
    }
    mark(selected);
    return host;
  };

  // A table whose number headers sort the rows. The choice survives a redraw of the same table.
  // columns: [{ label, cell: row => node, value: row => number | null }], empty values stay last.
  const orders = new Map();
  FW.sortTable = (id, columns, rows, initial = -1) => {
    const state = orders.get(id) || { col: initial, dir: -1 };
    orders.set(id, state);
    const body = el('tbody');
    const heads = columns.map((c, i) => el('th', { 'aria-sort': c.value ? 'none' : null }, c.value ? el('button', { type: 'button', class: 'th-sort',
      onclick: () => { state.dir = state.col === i ? -state.dir : -1; state.col = i; draw(); } }, c.label, icon('down', 12)) : c.label));
    const draw = () => {
      const col = columns[state.col];
      const list = !col?.value ? rows : [...rows].sort((a, b) => {
        const x = col.value(a), y = col.value(b);
        return x == null ? (y == null ? 0 : 1) : y == null ? -1 : (x - y) * state.dir;
      });
      body.replaceChildren(...list.map(r => el('tr', {}, columns.map(c => el('td', {}, c.cell(r))))));
      heads.forEach((th, i) => { if (columns[i].value) th.setAttribute('aria-sort', i === state.col ? state.dir > 0 ? 'ascending' : 'descending' : 'none'); });
    };
    draw();
    return box('table-scroll', el('table', { class: 'sortable' }, el('thead', {}, el('tr', {}, heads)), body));
  };

  // ---------- stages of one video ----------
  const TOPIC = [['script', 'Сценарій', 'script'], ['voice', 'Озвучка', 'mic'], ['render', 'Монтаж', 'film'], ['qc', 'Якість', 'quality'], ['publish', 'Канали', 'send']];
  const DONOR = [['sources', 'Кліп', 'grid'], ['render', 'Монтаж', 'film'], ['qc', 'Якість', 'quality'], ['publish', 'Канали', 'send']];
  const BUSY = new Set(['MUTATING', 'RENDERING', 'VALIDATING']);
  const STOPPED = new Set(['FAILED', 'QUARANTINE', 'NEEDS_HUMAN']);
  const POST_BAD = new Set(['ACTION_REQUIRED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE']);
  const POST_LIVE = new Set(['PUBLISHED', 'DRAFT_UPLOADED']);
  const POST_QUEUED = new Set(['SCHEDULED', 'EXPORTED', 'PUBLISHING']);
  const HINT = { done: 'Готово', active: 'Триває', wait: 'Чекає', bad: 'Проблема', idle: '' };

  // How many steps a video has passed, read only from its own fields.
  function passed(v, posts, topic) {
    const manifest = FW.json(v.render_manifest, {}) || {};
    const scripted = !v.storyboard_hold && !['PENDING', 'MUTATING'].includes(v.status) && (topic ? Boolean(v.script_json) : true);
    if (!scripted) return 0;
    let n = 1;
    if (topic) {
      if (manifest.voice || v.has_video) n = 2; else return n;
    }
    if (!v.has_video) return n;
    n += 1;
    if (v.qc_status !== 'PASSED') return n;
    n += 1;
    return posts.some(p => POST_LIVE.has(p.status)) ? n + 1 : n;
  }

  FW.videoStages = (v, posts = []) => {
    const topic = v.recipe_id !== 'long_talking_basic';
    const steps = topic ? TOPIC : DONOR;
    const done = Math.min(passed(v, posts, topic), steps.length);
    const current = steps[done]?.[0];
    let state = 'idle';
    if (current === 'publish') {
      state = posts.some(p => POST_BAD.has(p.status)) ? 'bad' : posts.some(p => POST_QUEUED.has(p.status)) ? 'active' : 'wait';
    } else if (current) {
      state = STOPPED.has(v.status) || (current === 'qc' && v.qc_status === 'FAILED') ? 'bad'
        : BUSY.has(v.status) || v.storyboard_hold ? 'active' : 'wait';
    }
    return steps.map(([key, label, glyph], i) => ({ key, label, glyph, state: i < done ? 'done' : i === done ? state : 'idle' }));
  };

  // Each step opens its studio for the brand of the video; the channel step opens the first channel.
  function openStep(v, posts, key) {
    if (key === 'publish') {
      const account = posts[0]?.account_id;
      return account ? FW.openNodeStudio({ type: 'channel', id: account }) : FW.toast('Відео ще не має каналу');
    }
    FW.openNodeStudio({ type: key, brand: v.brand_id || '' });
  }
  FW.openStage = openStep;

  FW.stageStrip = (v, posts = []) => box('stage-strip', FW.videoStages(v, posts).map(s => el('button', {
    type: 'button', class: 'stage-step', 'data-state': s.state, 'data-step': s.key,
    title: [s.label, HINT[s.state]].filter(Boolean).join(' · '), onclick: () => openStep(v, posts, s.key)
  }, box('stage-dot', icon(s.state === 'done' ? 'check' : s.state === 'bad' ? 'alert' : s.glyph, 14)), el('span', {}, s.label))));

  // The thin progress line under a gallery thumbnail: one segment per step.
  FW.stageBar = (v, posts = []) => {
    const stages = FW.videoStages(v, posts);
    const now = stages.find(s => s.state !== 'done') || stages[stages.length - 1];
    return el('span', { class: 'stage-bar', role: 'img', 'aria-label': now.label + (HINT[now.state] ? ' · ' + HINT[now.state] : '') },
      stages.map(s => el('i', { 'data-state': s.state })));
  };

  // Gallery groups in the words of the operator, not the states of the database.
  FW.videoGroup = (v, posts = []) => {
    if (STOPPED.has(v.status) || v.qc_status === 'FAILED' || posts.some(p => POST_BAD.has(p.status))) return 'problem';
    if (posts.some(p => POST_LIVE.has(p.status))) return 'live';
    if (posts.some(p => POST_QUEUED.has(p.status))) return 'queued';
    if (v.status === 'REVIEW_BUFFER') return 'review';
    if (v.status === 'READY') return 'ready';
    return 'work';
  };
  FW.VIDEO_GROUPS = [['', 'Усі'], ['review', 'Перевірка'], ['ready', 'Готові'], ['queued', 'У розкладі'], ['live', 'Опубліковані'], ['work', 'У роботі'], ['problem', 'Проблеми']];
})();
