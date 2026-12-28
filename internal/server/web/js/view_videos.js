'use strict';
// Videos mode: filters and the gallery. A card is drawn in video_card.js, the calendar in calendar.js,
// the step by step maker (#videos/<id>) in view_create.js.
(() => {
  const { box, btn, data: D } = FW;
  const filter = { q: '', group: '', platform: '', sort: 'newest' };
  const STATUS_GROUPS = [
    ['', 'Усі'], ['saved', 'Збережені'], ['ready', 'Готові'], ['review', 'На перевірці'], ['draft', 'Чернетки'],
    ['publishing', 'У розкладі'], ['published', 'Опубліковані'], ['action', 'Потрібна дія'], ['rejected', 'Відхилені']
  ];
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

  FW.exportAll = async () => {
    if (!await FW.confirm('Запланувати готові відео?', 'Відео розподіляться за каналами. Увімкнений автопілот опублікує їх за розкладом.', 'Запланувати')) return;
    const s = await FW.send('outbox/export', {});
    FW.toast('Пакетів: ' + (s.publications_exported || 0) + (s.publications_failed ? ', збоїв: ' + s.publications_failed : ''), s.publications_failed ? 'bad' : 'ok');
    const warnings = s.warnings || [];
    if (warnings.length) FW.drawer('Застереження').body.append(...warnings.map(w => FW.callout(FW.human(w), 'warn')));
    await FW.refresh();
  };
  FW.approve = async (v, onDone, review) => {
    const force = v.qc_status === 'FAILED';
    if (force && !await FW.confirm('Схвалити брак?', FW.qcReasons(v).join(' · '), 'Схвалити', true)) return;
    // The list does not know the check of the file: it is read now, so the approval names what was checked.
    const seen = review || await FW.get('variants/' + encodeURIComponent(v.id) + '/review').catch(() => null);
    if (!await FW.approveReviewed(v.id, seen, force)) return;
    await onDone?.();
    await FW.refresh();
  };

  FW.views.videos = async sub => {
    if (sub && sub !== 'calendar') return FW.createPage(sub);
    const nav = FW.subnav('videos', sub, [['', 'Усі відео'], ['calendar', 'Календар']]);
    if (sub === 'calendar') return { nav, ...await FW.calendarPage() };
    await Promise.all([FW.load('variants publications brands accounts topics first-run'), FW.load('exports').catch(() => {}), FW.load('analytics').catch(() => {})]);
    const list = FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id)));
    const deliveries = FW.deliveries(D.publications);
    const savedIds = new Set((D.exports?.exports || []).filter(e => e.state === 'saved').map(e => e.variant_id));
    const viewsByPub = new Map((D.analytics?.videos || []).map(x => [x.id, Number(x.views) || 0]));
    const viewsOf = v => (deliveries.get(v.id) || []).reduce((acc, p) => acc + (viewsByPub.get(p.id) || 0), 0);
    const needsAttention = v => {
      const posts = deliveries.get(v.id) || [];
      return v.qc_status === 'FAILED' || ATTENTION.has(v.status) || posts.some(p => ATTENTION.has(p.status));
    };
    const grid = box('video-grid');
    const groupOf = new Map(list.map(v => [v.id, statusGroupOf(v, deliveries.get(v.id) || [])]));
    const counts = STATUS_GROUPS.map(([key, label]) => ({
      key, label, count: key === 'saved' ? list.filter(v => savedIds.has(v.id)).length : key ? list.filter(v => groupOf.get(v.id) === key).length : list.length
    }));
    if (filter.group && !counts.find(c => c.key === filter.group)?.count) filter.group = '';
    const platCounts = PLATFORMS.map(([key, label]) => ({
      key, label, count: key ? list.filter(v => (deliveries.get(v.id) || []).some(p => p.platform === key)).length : list.length
    }));
    const matches = v => {
      const posts = deliveries.get(v.id) || [];
      const groupOk = !filter.group || (filter.group === 'saved' ? savedIds.has(v.id) : groupOf.get(v.id) === filter.group);
      return groupOk &&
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
      grid.replaceChildren(...items.map(v => FW.videoTile(FW.videoCard(v, deliveries.get(v.id), viewsOf(v)), v, deliveries.get(v.id))));
      if (!items.length) grid.replaceChildren(list.length ? FW.empty('Нічого не знайдено') : FW.empty('Відео ще немає', FW.creationChooser?.() || FW.placeButton('video')));
      FW.gallery.mount(grid, items);
    };
    const resumeCard = D['first-run']?.hidden && !D['first-run']?.done
      ? FW.box('ux-ready-card', FW.box('grow', FW.el('strong', {}, 'Незавершене перше відео'), FW.small('Чернетка збережена. Можна продовжити з того самого кроку')),
        btn('Продовжити перше відео', () => FW.go('videos/start'), 'play', 'small primary'))
      : null;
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
      tools: list.length ? [search, choose, btn('Запланувати готові', FW.exportAll, 'calendar')] : [],
      body: box('pg-stack', ...[resumeCard, list.length > 0 && filterBar, grid, bar].filter(Boolean))
    };
  };
})();
