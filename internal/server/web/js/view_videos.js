'use strict';
// Videos mode: the gallery. The calendar lives in calendar.js.
(() => {
  const { el, box, btn, badge, icon, data: D } = FW;
  const filter = { q: '', group: '' };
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
    return el('button', { type: 'button', class: 'video-card', 'data-video': v.id, onclick: e => FW.gallery.press(e, v) || FW.studio(v.id, posts[0]?.id || v.publication_id) },
      box('thumb', FW.preview(v, title), v.duration_sec > 0 && el('span', { class: 'thumb-duration' }, FW.duration(v.duration_sec))),
      FW.stageBar(v, posts),
      el('strong', { class: 'ellipsis', title }, title),
      !FW.brand && v.brand_name && el('small', { class: 'ellipsis video-brand' }, v.brand_name),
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
    const grid = box('video-grid');
    const groupOf = new Map(list.map(v => [v.id, FW.videoGroup(v, deliveries.get(v.id) || [])]));
    const counts = FW.VIDEO_GROUPS.map(([key, label]) => ({ key, label, count: key ? list.filter(v => groupOf.get(v.id) === key).length : list.length }));
    if (filter.group && !counts.find(c => c.key === filter.group)?.count) filter.group = '';
    const matches = v => (!filter.group || groupOf.get(v.id) === filter.group) &&
      (!filter.q || [FW.videoName(v), v.brand_name, v.script_json].join(' ').toLowerCase().includes(filter.q));
    const draw = () => {
      FW.gallery.stop();
      const items = list.filter(matches);
      grid.replaceChildren(...items.map(v => FW.videoTile(card(v, deliveries.get(v.id)), v, deliveries.get(v.id))));
      if (!items.length) grid.replaceChildren(FW.empty(list.length ? 'Нічого не знайдено' : 'Відео ще немає'));
      FW.gallery.mount(grid, items);
    };
    const search = FW.search('Пошук', value => { filter.q = value.trim().toLowerCase(); draw(); }, filter.q);
    const groups = FW.segments(counts, filter.group, key => { filter.group = key; draw(); }, 'Стан відео');
    const bar = FW.gallery.bar();
    const choose = FW.gallery.switch(list.filter(FW.gallery.selectable).length);
    draw();
    return { nav, tools: [search, choose, btn('Запланувати готові', FW.exportAll, 'calendar')], body: box('pg-stack', groups, grid, bar) };
  };
})();
