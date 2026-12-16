'use strict';
(() => {
  const { el, box, row, btn, primary, badge, empty, search, select, icon, small, data: D } = FW;
  const filter = { q: '', status: '', brand: '' };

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
      list.push(badge('CTA_APPLIED', null, { 'data-badge': 'cta', title: v.resolved_offer_url || null }));
    } else {
      list.push(badge('ORGANIC', null, { 'data-badge': 'organic' }));
    }
    return list;
  };

  FW.videoCard = (v, onOpenOrCompact) => {
    const compact = onOpenOrCompact === true;
    const onOpen = typeof onOpenOrCompact === 'function'
      ? onOpenOrCompact
      : () => FW.studio?.(v.id, v.publication_id || null);
    const id = encodeURIComponent(v.id);
    const title = FW.videoName(v);
    let media;
    if (v.has_cover) {
      media = el('img', { loading: 'lazy', src: '/media/variant/' + id + '/cover', alt: title });
    } else if (v.has_video) {
      media = el('video', {
        preload: 'none', muted: true, playsinline: true,
        src: '/media/variant/' + id + '/video'
      });
    } else {
      media = box('thumb-placeholder', icon('film', 28),
        small(FW.label(v.storyboard_hold ? 'storyboard_hold' : v.status)));
    }
    const thumb = box('thumb', media,
      v.duration_sec > 0 && el('span', { class: 'thumb-duration' }, FW.duration(v.duration_sec)));
    const statusBadge = badge(v.status);
    const pubBadge = v.publication_status ? badge(v.publication_status) : null;
    const quality = compact
      ? (v.qc_status === 'FAILED' ? [badge('QC_FAILED', null, { 'data-badge': 'qc-fail' })] : [])
      : FW.qualityBadges(v);
    const meta = box('video-meta',
      el('strong', { class: 'clamp' }, title),
      row(statusBadge, pubBadge, quality),
      small([v.brand_name, !compact && FW.label(v.recipe_id, 'Відео')].filter(Boolean).join(' · ')));
    return el('button', { type: 'button', class: 'card video-card', onclick: () => onOpen(v) }, thumb, meta);
  };

  FW.approve = async (v, onDone) => {
    const force = v.qc_status === 'FAILED';
    if (force) {
      const reasons = FW.qcReasons(v);
      const text = 'Перевірка якості виявила зауваження' + (reasons.length ? ': ' + reasons.join('; ') : '') +
        '. Упевнені, що хочете допустити відео до планування?';
      if (!await FW.confirm('Схвалити попри помилку якості?', text, 'Схвалити все одно', true)) return false;
    }
    await FW.send('variants/' + encodeURIComponent(v.id) + '/approve', { force }, 'Відео схвалено до планування');
    if (onDone) await onDone();
    else FW.refresh();
    return true;
  };

  function gallery(variants, brands) {
    const list = FW.newest(variants);
    const grid = box('video-grid');
    const qInput = search('Пошук за хуком або брендом', val => { filter.q = val.trim().toLowerCase(); draw(); }, filter.q);
    const statusSelect = select(null, [
      ['', 'Усі статуси'],
      ['REVIEW_BUFFER', 'Чекає перевірки'],
      ['READY', 'Готово до публікації'],
      ['MUTATED', 'Готується монтаж'],
      ['PENDING', 'У черзі'],
      ['FAILED', 'Помилка']
    ], filter.status, { 'aria-label': 'Статус відео', onchange: e => { filter.status = e.target.value; draw(); } });
    const brandSelect = select(null, [['', 'Усі бренди'], ...(brands || []).map(b => [b.id, b.name])],
      filter.brand, { 'aria-label': 'Бренд', onchange: e => { filter.brand = e.target.value; draw(); } });

    function draw() {
      const items = list.filter(v => {
        if (filter.status && v.status !== filter.status) return false;
        if (filter.brand && v.brand_id !== filter.brand) return false;
        if (filter.q) {
          const hay = (FW.videoName(v) + ' ' + (v.brand_name || '') + ' ' + (v.script_json || '')).toLowerCase();
          if (!hay.includes(filter.q)) return false;
        }
        return true;
      });
      if (!list.length) {
        grid.replaceChildren(empty('videos', 'Відео ще немає',
          'Створіть перший ролик за темою або додайте відео-донора для нарізки.',
          primary('Створити перше відео', () => FW.newVideo?.())));
        grid.className = 'stack';
        return;
      }
      if (!items.length) {
        grid.replaceChildren(empty('search', 'Нічого не знайдено',
          'Спробуйте змінити пошуковий запит або скинути фільтри.',
          btn('Скинути фільтри', () => {
            filter.q = '';
            filter.status = '';
            filter.brand = '';
            qInput.querySelector('input').value = '';
            statusSelect.value = '';
            brandSelect.value = '';
            draw();
          }, 'refresh')));
        grid.className = 'stack';
        return;
      }
      grid.className = 'video-grid';
      grid.replaceChildren(...items.map(v => FW.videoCard(v)));
    }
    draw();
    return FW.stack(box('split', row(qInput, statusSelect, brandSelect), small('Усього: ' + list.length)), grid);
  }

  FW.tabs.outbox = async sub => {
    const subnav = FW.subnav('outbox', sub, [
      ['', 'Галерея відео', 'videos'],
      ['calendar', 'Календар (7 днів)', 'calendar'],
      ['pipeline', 'Джерела та процес', 'sliders']
    ]);
    const tools = [
      btn('Запланувати й експортувати', async () => {
        const s = await FW.act('outbox/export', {});
        const msg = 'Експортовано: ' + (s.publications_exported || 0) +
          (s.publications_failed ? ', помилок: ' + s.publications_failed : '');
        FW.toast(msg, s.publications_failed ? 'bad' : 'ok');
      }, 'download'),
      primary('Створити відео', () => FW.newVideo?.())
    ];
    if (sub === 'calendar') {
      const host = FW.stack();
      await FW.renderCalendar?.(host);
      return { tools, body: FW.stack(subnav, host) };
    }
    if (sub === 'pipeline') {
      const host = FW.stack();
      await FW.renderPipeline?.(host);
      return { tools, body: FW.stack(subnav, host) };
    }
    await FW.load('variants brands publications');
    return { tools, body: FW.stack(subnav, gallery(D.variants || [], D.brands || [])) };
  };
})();
