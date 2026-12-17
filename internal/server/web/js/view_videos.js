'use strict';
// Videos mode: the gallery. The calendar lives in calendar.js.
(() => {
  const { el, box, btn, badge, icon, small, data: D } = FW;
  const filter = { q: '', status: '' };
  FW.newest = (variants = []) => [...variants].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')) || String(a.id).localeCompare(String(b.id)));
  FW.videoName = v => {
    const sc = FW.json(v?.script_json, {});
    return FW.human(sc.hook_text || sc.angle_title || '') || v?.brand_name || 'Відео';
  };
  FW.qcReasons = v => {
    const reasons = FW.json(v?.qc_report, {}).reasons;
    return Array.isArray(reasons) ? reasons.map(r => FW.human(r)).filter(Boolean) : [];
  };

  function card(v, posts = []) {
    const title = FW.videoName(v);
    const failed = v.qc_status === 'FAILED';
    return el('button', { type: 'button', class: 'video-card', 'data-video': v.id, onclick: () => FW.studio(v.id, posts[0]?.id || v.publication_id) },
      box('thumb', FW.preview(v, title), v.duration_sec > 0 && el('span', { class: 'thumb-duration' }, FW.duration(v.duration_sec))),
      el('strong', { class: 'ellipsis', title }, title),
      box('split', failed ? FW.badge('QC_FAILED', null, { title: FW.qcReasons(v).join(' · ') }) : badge(FW.videoState(v, posts)),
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

  FW.views.videos = async sub => {
    const nav = FW.subnav('videos', sub, [['', 'Галерея'], ['calendar', 'Календар']]);
    if (sub === 'calendar') return { nav, ...await FW.calendarPage() };
    await FW.load('variants publications brands accounts');
    const list = FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id)));
    const deliveries = FW.deliveries(D.publications);
    const grid = box('video-grid'), count = small();
    const matches = v => {
      const posts = deliveries.get(v.id) || [];
      if (filter.status && FW.videoState(v, posts) !== filter.status && !posts.some(p => p.status === filter.status)) return false;
      return !filter.q || [FW.videoName(v), v.brand_name, v.script_json].join(' ').toLowerCase().includes(filter.q);
    };
    const draw = () => {
      const items = list.filter(matches);
      count.textContent = items.length === list.length ? String(list.length) : items.length + ' / ' + list.length;
      grid.replaceChildren(...items.map(v => card(v, deliveries.get(v.id))));
      if (!items.length) grid.replaceChildren(FW.empty(list.length ? 'Нічого не знайдено' : 'Відео ще немає'));
    };
    const search = FW.search('Пошук', value => { filter.q = value.trim().toLowerCase(); draw(); }, filter.q);
    const status = FW.select(null, [['', 'Усі статуси'], 'REVIEW_BUFFER', 'READY', 'storyboard_hold', 'MUTATED', 'PENDING', 'SCHEDULED', 'EXPORTED', 'PUBLISHED', 'ACTION_REQUIRED', 'FAILED', 'CANCELLED'],
      filter.status, { 'aria-label': 'Статус', onchange: e => { filter.status = e.target.value; draw(); } });
    draw();
    return { nav, tools: [count, search, status, btn('Запланувати готові', FW.exportAll, 'calendar')], body: grid };
  };
})();
