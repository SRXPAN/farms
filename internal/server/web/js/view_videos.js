'use strict';
(() => {
  const { el, box, row, btn, primary, badge, empty, search, select, icon, small, data: D } = FW;
  const filter = { q: '', status: '' };

  FW.newest = (variants = [], limit) => {
    const sorted = [...variants].sort((a, b) =>
      String(b.created_at || '').localeCompare(String(a.created_at || '')) ||
      String(a.id || '').localeCompare(String(b.id || '')));
    return limit > 0 ? sorted.slice(0, limit) : sorted;
  };

  FW.videoName = v => {
    const sc = FW.json(v?.script_json, {});
    const raw = sc.hook_text || sc.angle_title || v?.brand_name || 'Відео';
    return FW.human(raw) || v?.brand_name || 'Відео';
  };

  FW.qcReasons = v => {
    const report = FW.json(v?.qc_report, {});
    return Array.isArray(report?.reasons) ? report.reasons.map(r => FW.human(r)).filter(Boolean) : [];
  };

  FW.qualityBadges = v => {
    const list = [];
    if (v?.storyboard_hold) list.push(badge('storyboard_hold', null, { 'data-badge': 'draft' }));
    if (v?.qc_status === 'PASSED') list.push(badge('QC_PASSED', null, { 'data-badge': 'qc-pass' }));
    else if (v?.qc_status === 'FAILED') {
      const reasons = FW.qcReasons(v).join(' · ');
      list.push(badge('QC_FAILED', null, { 'data-badge': 'qc-fail', title: reasons || null }));
    }
    if (v?.cta_applied) {
      const link = FW.link(v.resolved_offer_url, '');
      const title = link ? 'Партнерське посилання · ' + link.hostname : 'Партнерське посилання';
      list.push(badge('CTA_APPLIED', null, { 'data-badge': 'cta', title }));
    } else {
      list.push(badge('ORGANIC', null, { 'data-badge': 'organic' }));
    }
    return list;
  };

  FW.videoCard = (v, posts = [], compact = false) => {
    const title = FW.videoName(v);
    const status = FW.videoState(v, posts);
    const state = status !== 'storyboard_hold' && badge(status);
    const networks = [...new Set(posts.map(p => p.platform))];
    const markers = networks.map(name => FW.logo(name, 15));
    const thumb = box('thumb', FW.preview(v, title),
      state && box('thumb-state', state),
      v.has_video && el('span', { class: 'play-chip' }, icon('play', 20)),
      v.duration_sec > 0 && el('span', { class: 'thumb-duration' }, FW.duration(v.duration_sec)));
    const details = compact ? [] : FW.qualityBadges(v);
    const meta = box('video-meta', el('strong', { class: 'clamp', title }, title),
      box('video-brand', small(v.brand_name || FW.label(v.recipe_id, 'Відео')), markers),
      details.length > 0 && row(details));
    return el('button', { type: 'button', class: 'card video-card' + (compact ? ' compact' : ''),
      onclick: () => FW.studio(v.id, posts[0]?.id || v.publication_id) }, thumb, meta);
  };

  FW.exportAll = async () => {
    if (!await FW.confirm('Запланувати всі схвалені відео?',
      'Ферма розподілить готові відео за каналами й збере пакети для ручного експорту. Автопілот зможе опублікувати ролики за розкладом.',
      'Запланувати й експортувати')) return;
    const s = await FW.send('outbox/export', {});
    const warnings = s.warnings || [];
    const result = 'Пакетів для ручної публікації — ' + (s.publications_exported || 0);
    FW.toast(result + (s.publications_failed ? '. Помилок — ' + s.publications_failed : ''), s.publications_failed ? 'bad' : 'ok');
    if (warnings.length) {
      const d = FW.drawer('Зауваження до експорту');
      d.body.append(...warnings.map(w => FW.callout(FW.human(w), 'warn')));
    }
    await Promise.all([FW.refresh(), FW.refreshStudio()]);
  };

  FW.approve = async (v, onDone) => {
    const force = v.qc_status === 'FAILED';
    if (force) {
      const reasons = FW.qcReasons(v);
      const text = 'Перевірка якості виявила зауваження' + (reasons.length ? '. ' + reasons.join(' · ') : '') +
        '. Упевнені, що хочете допустити відео до планування?';
      if (!await FW.confirm('Схвалити попри помилку якості?', text, 'Схвалити все одно', true)) return false;
    }
    await FW.send('variants/' + encodeURIComponent(v.id) + '/approve', { force }, 'Відео схвалено до планування');
    if (onDone) await onDone();
    else await FW.refresh();
    return true;
  };

  function gallery(variants) {
    const list = FW.newest(variants);
    const deliveries = FW.deliveries(D.publications);
    const grid = box('video-grid');
    const field = search('Пошук за хуком або брендом', val => { filter.q = val.trim().toLowerCase(); draw(); }, filter.q);
    const status = select(null, [['', 'Усі статуси'], 'REVIEW_BUFFER', 'READY', 'storyboard_hold', 'MUTATED', 'PENDING', 'SCHEDULED',
      'EXPORTED', 'PUBLISHED', 'ACTION_REQUIRED', 'FAILED', 'CANCELLED'], filter.status,
    { 'aria-label': 'Статус відео', onchange: e => { filter.status = e.target.value; draw(); } });
    const count = small();
    const matches = v => {
      const posts = deliveries.get(v.id) || [];
      if (filter.status && FW.videoState(v, posts) !== filter.status && !posts.some(p => p.status === filter.status)) return false;
      return !filter.q || [FW.videoName(v), v.brand_name, v.script_json].join(' ').toLowerCase().includes(filter.q);
    };
    function draw() {
      const items = list.filter(matches);
      count.textContent = items.length + ' із ' + list.length;
      grid.className = items.length ? 'video-grid' : 'stack';
      if (items.length) return grid.replaceChildren(...items.map(v => FW.videoCard(v, deliveries.get(v.id))));
      grid.replaceChildren(list.length ? empty('search', 'Нічого не знайдено', 'Спробуйте інший запит або скиньте фільтри.',
        btn('Скинути фільтри', () => {
          filter.q = filter.status = status.value = '';
          field.querySelector('input').value = '';
          draw();
        }, 'refresh')) : empty('videos', 'Відео ще немає', 'Створіть перший ролик за темою або додайте інтерв’ю для нарізки.',
        primary('Створити перше відео', () => FW.newVideo())));
    }
    draw();
    return FW.stack(box('split', box('gallery-filters', field, status), count), grid);
  }

  FW.views.videos = async sub => {
    const subnav = FW.subnav('videos', sub, [['', 'Галерея', 'videos'], ['calendar', 'Календар на 7 днів', 'calendar']]);
    const tools = [btn('Запланувати й експортувати', FW.exportAll, 'download'), primary('Створити відео', () => FW.newVideo())];
    if (sub === 'calendar') {
      const host = FW.stack();
      await FW.renderCalendar(host);
      return { tools, body: FW.stack(subnav, host) };
    }
    await FW.load('variants publications brands accounts');
    return { tools, body: FW.stack(subnav, gallery((D.variants || []).filter(v => FW.inBrand(v.brand_id)))) };
  };
})();
