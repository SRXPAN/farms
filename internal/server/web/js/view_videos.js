'use strict';
// Videos mode: the gallery. The calendar lives in calendar.js.
(() => {
  const { el, box, btn, primary, badge, icon, data: D } = FW;
  const filter = { q: '', group: '', platform: '', sort: 'newest' };
  const STATUS_GROUPS = [
    ['', 'Усі'], ['ready', 'Готові'], ['review', 'На перевірці'], ['draft', 'Чернетки'],
    ['publishing', 'У розкладі'], ['published', 'Опубліковані'], ['action', 'Потрібна дія'], ['rejected', 'Відхилені']
  ];
  const BADGE_LABELS = {
    READY: 'Готове', REVIEW_BUFFER: 'На перевірці', storyboard_hold: 'Чернетка',
    PENDING: 'Чернетка', MUTATING: 'Робиться', MUTATED: 'Чернетка',
    RENDERING: 'Робиться', RENDERED: 'Робиться', VALIDATING: 'Робиться',
    SCHEDULED: 'У розкладі', EXPORTED: 'У розкладі', PUBLISHING: 'Публікується',
    PUBLISHED: 'Опубліковане', DRAFT_UPLOADED: 'Опубліковане',
    ACTION_REQUIRED: 'Потрібна дія', NEEDS_HUMAN: 'Потрібна дія', FAILED: 'Потрібна дія',
    QUARANTINE: 'Відхилене'
  };
  const PLATFORMS = [['', 'Усі платформи'], ['youtube', 'YouTube'], ['tiktok', 'TikTok'], ['instagram', 'Instagram']];
  const SORTS = [['newest', 'Спочатку нові'], ['views', 'За переглядами'], ['attention', 'Потребують уваги']];
  const ATTENTION = new Set(['ACTION_REQUIRED', 'NEEDS_HUMAN', 'FAILED', 'REVIEW_BUFFER', 'QUARANTINE']);

  FW.newest = (variants = []) => [...variants].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')) || String(a.id).localeCompare(String(b.id)));
  FW.videoName = v => {
    const sc = FW.json(v?.script_json, {});
    return FW.human(sc.hook_text || sc.angle_title || '') || v?.brand_name || 'Відео';
  };
  // A script that waits for its author.
  FW.isDraft = v => Object.values(D.topics?.drafts || {}).some(ids => ids.includes(v?.id));
  FW.qcReasons = v => {
    const reasons = FW.json(v?.qc_report, {}).reasons;
    return Array.isArray(reasons) ? reasons.map(r => FW.human(r)).filter(Boolean) : [];
  };

  function statusGroupOf(v, posts = []) {
    if (v.qc_status === 'FAILED' || ['FAILED', 'NEEDS_HUMAN'].includes(v.status) ||
      posts.some(p => ['ACTION_REQUIRED', 'FAILED', 'NEEDS_HUMAN'].includes(p.status))) return 'action';
    if (v.status === 'QUARANTINE' || posts.some(p => p.status === 'QUARANTINE')) return 'rejected';
    if (posts.some(p => ['PUBLISHED', 'DRAFT_UPLOADED'].includes(p.status))) return 'published';
    if (posts.some(p => ['SCHEDULED', 'EXPORTED', 'PUBLISHING'].includes(p.status))) return 'publishing';
    if (v.status === 'REVIEW_BUFFER') return 'review';
    if (v.status === 'READY') return 'ready';
    return 'draft';
  }

  function card(v, posts = []) {
    const title = FW.videoName(v);
    const failed = v.qc_status === 'FAILED';
    const state = FW.videoState(v, posts);
    return el('button', { type: 'button', class: 'video-card', 'data-video': v.id, onclick: e => FW.gallery.press(e, v) || FW.studio(v.id, posts[0]?.id || v.publication_id) },
      box('thumb', FW.preview(v, title), v.duration_sec > 0 && el('span', { class: 'thumb-duration' }, FW.duration(v.duration_sec))),
      el('strong', { class: 'ellipsis', title }, title),
      !FW.brand && v.brand_name && el('small', { class: 'ellipsis video-brand' }, v.brand_name),
      box('split', failed ? FW.badge('QC_FAILED', null, { title: FW.qcReasons(v).join(' · ') }) : badge(state, BADGE_LABELS[state]),
        box('video-marks', v.cta_applied && el('span', { title: 'Посилання заклику', 'data-mark': 'cta' }, icon('chain', 14)), [...new Set(posts.map(p => p.platform))].map(p => icon(p, 14)))));
  }

  FW.exportAll = async () => {
    if (!await FW.confirm('Запланувати готові відео?', 'Відео розподіляться за каналами. Увімкнений автопілот опублікує їх за розкладом.', 'Запланувати')) return;
    const s = await FW.send('outbox/export', {});
    FW.toast('Пакетів: ' + (s.publications_exported || 0) + (s.publications_failed ? ', збоїв: ' + s.publications_failed : ''), s.publications_failed ? 'bad' : 'ok');
    const warnings = s.warnings || [];
    if (warnings.length) FW.drawer('Застереження').body.append(...warnings.map(w => FW.callout(FW.human(w), 'warn')));
    await FW.refresh();
  };
  FW.approve = async (v, onDone) => {
    const force = v.qc_status === 'FAILED';
    if (force && !await FW.confirm('Схвалити брак?', FW.qcReasons(v).join(' · '), 'Схвалити', true)) return;
    await FW.send('variants/' + encodeURIComponent(v.id) + '/approve', { force }, 'Схвалено');
    await onDone?.();
    await FW.refresh();
  };

  async function openNewVideo() {
    await FW.load('topics brands');
    const topics = (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));
    const d = FW.drawer('Нове відео');
    const parts = [];
    if (topics.length) {
      const topicSel = FW.select('topic_id', topics.map(t => [t.id, t.query]), topics[0].id, { 'aria-label': 'Тема' });
      const genBtn = primary('Згенерувати', async () => {
        const t = topics.find(x => x.id === topicSel.value);
        if (!t) return;
        d.close();
        await FW.generate(t, 1, false);
      }, 'play');
      parts.push(FW.section('З теми', FW.field('Тема', topicSel), box('row', genBtn, btn('Нова тема', () => { d.close(); FW.topicForm(); }, 'plus'))));
    } else {
      parts.push(FW.section('З теми', FW.empty('Тем ще немає', primary('Нова тема', () => { d.close(); FW.topicForm(); }, 'plus'))));
    }
    parts.push(FW.section('З донора', btn('Відео за посиланням', () => { d.close(); FW.sourceForm(); }, 'download')));
    d.body.append(...parts);
    FW.enhanceSelects?.(d.body);
  }

  FW.views.videos = async sub => {
    const nav = FW.subnav('videos', sub, [['', 'Усі відео'], ['calendar', 'Календар']]);
    if (sub === 'calendar') return { nav, ...await FW.calendarPage() };
    await Promise.all([FW.load('variants publications brands accounts topics'), FW.load('analytics').catch(() => {})]);
    const list = FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id)));
    const deliveries = FW.deliveries(D.publications);
    const viewsByPub = new Map((D.analytics?.videos || []).map(x => [x.id, Number(x.views) || 0]));
    const viewsOf = v => (deliveries.get(v.id) || []).reduce((acc, p) => acc + (viewsByPub.get(p.id) || 0), 0);
    const needsAttention = v => {
      const posts = deliveries.get(v.id) || [];
      return v.qc_status === 'FAILED' || ATTENTION.has(v.status) || posts.some(p => ATTENTION.has(p.status));
    };
    const grid = box('video-grid');
    const groupOf = new Map(list.map(v => [v.id, statusGroupOf(v, deliveries.get(v.id) || [])]));
    const counts = STATUS_GROUPS.map(([key, label]) => ({ key, label, count: key ? list.filter(v => groupOf.get(v.id) === key).length : list.length }));
    if (filter.group && !counts.find(c => c.key === filter.group)?.count) filter.group = '';
    const platCounts = PLATFORMS.map(([key, label]) => ({
      key, label, count: key ? list.filter(v => (deliveries.get(v.id) || []).some(p => p.platform === key)).length : list.length
    }));
    const matches = v => {
      const posts = deliveries.get(v.id) || [];
      return (!filter.group || groupOf.get(v.id) === filter.group) &&
        (!filter.platform || posts.some(p => p.platform === filter.platform)) &&
        (!filter.q || [FW.videoName(v), v.brand_name, v.script_json].join(' ').toLowerCase().includes(filter.q));
    };
    const sortList = items => {
      if (filter.sort === 'views') return [...items].sort((a, b) => viewsOf(b) - viewsOf(a));
      if (filter.sort === 'attention') return [...items].sort((a, b) => Number(needsAttention(b)) - Number(needsAttention(a)));
      return items;
    };
    const draw = () => {
      FW.gallery.stop();
      const items = sortList(list.filter(matches));
      grid.replaceChildren(...items.map(v => FW.videoTile(card(v, deliveries.get(v.id)), v, deliveries.get(v.id))));
      if (!items.length) grid.replaceChildren(FW.empty(list.length ? 'Нічого не знайдено' : 'Відео ще немає'));
      FW.gallery.mount(grid, items);
    };
    const search = FW.search('Назва відео', value => { filter.q = value.trim().toLowerCase(); draw(); }, filter.q);
    const groups = FW.segments(counts.filter(c => !c.key || c.count), filter.group, key => { filter.group = key; draw(); }, 'Стан відео');
    const platSel = FW.select('video_platform', platCounts.filter(p => p.count || p.key === filter.platform).map(p => [p.key, p.label]), filter.platform, { 'aria-label': 'Платформа', class: 'pg-sort', onchange: e => { filter.platform = e.target.value; draw(); } });
    const sortSel = FW.select('video_sort', SORTS, filter.sort, { 'aria-label': 'Сортування відео', class: 'pg-sort', onchange: e => { filter.sort = e.target.value; draw(); } });
    const filterBar = box('pg-filters', groups, box('pg-choice', platSel, sortSel));
    FW.enhanceSelects?.(filterBar);
    const bar = FW.gallery.bar();
    const choose = FW.gallery.switch(list.filter(FW.gallery.selectable).length);
    draw();
    return {
      nav,
      tools: [search, choose, btn('Запланувати готові', FW.exportAll, 'calendar'), primary('Нове відео', openNewVideo, 'plus')],
      body: box('pg-stack', filterBar, grid, bar)
    };
  };
})();
