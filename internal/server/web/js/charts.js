'use strict';
(() => {
  const { el, box, svg, num, select } = FW;
  const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
  const shortDate = iso => String(iso || '').slice(5).split('-').reverse().join('.');

  FW.trend = days => {
    if (!days?.length) return null;
    const W = 560, H = 204, left = 56, right = 540, top = 22, bottom = 166;
    const spanX = right - left, spanY = bottom - top;
    const peak = Math.max(1, ...days.map(d => Number(d.views) || 0));
    const chart = svg('svg', {
      viewBox: `0 0 ${W} ${H}`,
      class: 'trend-svg',
      role: 'img',
      'aria-label': 'Динаміка переглядів'
    });

    for (const step of [0, 0.5, 1]) {
      const y = bottom - spanY * step;
      chart.append(
        svg('line', { x1: left, x2: right, y1: y, y2: y, class: 'trend-grid' }),
        svg('text', { x: left - 8, y: y + 4, 'text-anchor': 'end', class: 'trend-axis' }, compact.format(Math.round(step * peak)))
      );
    }

    const coords = days.map((d, i) => {
      const views = Number(d.views) || 0;
      const x = days.length < 2 ? (left + right) / 2 : left + (spanX * i) / (days.length - 1);
      const y = bottom - (spanY * views) / peak;
      return { x, y, date: d.date, views };
    });

    if (coords.length >= 2) {
      // Cubic segments stay between adjacent measurements, even at a local peak.
      let d = `M${coords[0].x},${coords[0].y}`;
      for (let i = 1; i < coords.length; i++) {
        const a = coords[i - 1], b = coords[i];
        const gap = (b.x - a.x) / 3;
        const slope = j => {
          if (!j || j === coords.length - 1) return 0;
          const before = coords[j].y - coords[j - 1].y, after = coords[j + 1].y - coords[j].y;
          return before * after <= 0 ? 0 : (2 * before * after) / (before + after);
        };
        d += ` C${a.x + gap},${a.y + slope(i - 1) / 3} ${b.x - gap},${b.y - slope(i) / 3} ${b.x},${b.y}`;
      }
      chart.append(svg('path', { d: d + ` L${right},${bottom} L${left},${bottom} Z`, class: 'trend-area' }),
        svg('path', { d, class: 'trend-line' }));
    }

    const dots = [];
    const tipBg = svg('rect', { x: 0, y: 0, width: 124, height: 34, rx: 6 });
    const tipDate = svg('text', { x: 8, y: 14 });
    const tipVal = svg('text', { x: 8, y: 27 });
    const tip = svg('g', { class: 'trend-tip', hidden: '' }, tipBg, tipDate, tipVal);

    const showTip = (idx, p) => {
      dots.forEach((d, j) => d.setAttribute('class', j === idx ? 'trend-dot active' : 'trend-dot'));
      const label = `${shortDate(p.date)} · ${num(p.views)} пер.`;
      tipDate.textContent = shortDate(p.date);
      tipVal.textContent = `${num(p.views)} пер.`;
      const w = Math.max(96, Math.min(176, label.length * 6.4));
      tipBg.setAttribute('width', String(w));
      const tx = Math.max(left, Math.min(right - w, p.x - w / 2));
      const ty = Math.max(4, p.y - 44);
      tip.setAttribute('transform', `translate(${tx.toFixed(1)},${ty.toFixed(1)})`);
      tip.removeAttribute('hidden');
    };
    const hideTip = () => {
      dots.forEach(d => d.setAttribute('class', 'trend-dot'));
      tip.setAttribute('hidden', '');
    };

    coords.forEach((p, i) => {
      const dot = svg('circle', { cx: p.x.toFixed(1), cy: p.y.toFixed(1), r: 3.75, class: 'trend-dot' });
      dots.push(dot);
      chart.append(dot);
      if (coords.length === 1 || (i % 3 === 0 && i < coords.length - 2) || i === coords.length - 1) {
        chart.append(svg('text', { x: p.x.toFixed(1), y: H - 10, 'text-anchor': 'middle', class: 'trend-axis' }, shortDate(p.date)));
      }
      const hit = svg('circle', {
        cx: p.x.toFixed(1),
        cy: p.y.toFixed(1),
        r: 13,
        tabindex: '0',
        role: 'graphics-symbol',
        'aria-label': `${shortDate(p.date)}: ${num(p.views)} переглядів`,
        class: 'trend-hit'
      });
      hit.append(svg('title', {}, `${p.date} · ${num(p.views)}`));
      hit.addEventListener('pointerenter', () => showTip(i, p));
      hit.addEventListener('focus', () => showTip(i, p));
      hit.addEventListener('pointerleave', hideTip);
      hit.addEventListener('blur', hideTip);
      chart.append(hit);
    });

    chart.append(tip);
    return box('chart-box', chart);
  };

  FW.compare = videos => {
    const mode = select(null, [['brand', 'За брендами'], ['topic', 'За темами']], 'brand', { 'aria-label': 'Групування переглядів' });
    const list = box('bar-list');

    const draw = () => {
      const totals = new Map();
      const names = new Map();
      const byTopic = mode.value === 'topic';
      for (const v of videos || []) {
        const key = byTopic ? JSON.stringify([v.brand_id, v.topic]) : v.brand_id;
        names.set(key, byTopic ? `${v.topic || 'Без теми'} · ${v.brand}` : v.brand);
        if (v.views != null) totals.set(key, (totals.get(key) || 0) + Number(v.views));
      }
      const rows = [...totals.entries()].sort((a, b) => b[1] - a[1]);
      if (!rows.length) {
        list.replaceChildren();
        return;
      }
      const peak = Math.max(1, rows[0][1]);
      list.replaceChildren(...rows.map(([key, value]) => {
        const label = names.get(key) || 'Бренд';
        const bar = svg('svg', { viewBox: '0 0 300 8', preserveAspectRatio: 'none', class: 'bar-svg', 'aria-hidden': 'true' },
          svg('rect', { x: 0, y: 0, width: ((300 * value) / peak).toFixed(2), height: 8, rx: 4, class: 'bar-fill' })
        );
        // A brand row narrows every page to that brand, as the filter in the toolbar does.
        const narrow = !byTopic && !FW.brand && key;
        return el('div', { class: 'bar-row', title: label + ' · ' + num(value) + ' переглядів' + (narrow ? ' · показати лише цей бренд' : ''), tabindex: 0,
          role: narrow ? 'button' : null, 'data-brand': narrow || null,
          onclick: narrow ? () => FW.setBrand(key) : null,
          onkeydown: narrow ? e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); FW.setBrand(key); } } : null },
          el('span', { class: 'ellipsis', title: label }, label),
          el('strong', {}, num(value)),
          box('bar-track', bar)
        );
      }));
    };

    mode.addEventListener('change', draw);
    draw();
    return FW.panel({ title: 'Розподіл', glyph: 'layers', actions: [mode] }, list);
  };
})();
