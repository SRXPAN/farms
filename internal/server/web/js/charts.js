'use strict';
// Charts of the analytics page: one line over days and bars of brands or topics.
(() => {
  const { el, box, svg, num, select } = FW;
  const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
  const shortDate = iso => String(iso || '').slice(5).split('-').reverse().join('.');
  // Round steps for the axis: 1, 2 or 5 of a power of ten, whole numbers only.
  function ticks(peak) {
    const rough = peak / 4, power = 10 ** Math.floor(Math.log10(Math.max(rough, 1)));
    const step = Math.max(1, [1, 2, 5, 10].map(n => n * power).find(n => n >= rough));
    return Array.from({ length: Math.ceil(peak / step) + 1 }, (_, i) => i * step);
  }

  // points: [{ date, value }], oldest first. The drawing follows the width of its card, the text keeps its size.
  FW.trend = (points, { label = 'Перегляди', words = ['перегляд', 'перегляди', 'переглядів'] } = {}) => {
    if (!points?.length) return null;
    const host = box('chart-box');
    const draw = W => {
      const H = 240, left = 8, right = W - 52, top = 16, bottom = H - 36;
      const steps = ticks(Math.max(1, ...points.map(p => p.value))), peak = steps.at(-1);
      const chart = svg('svg', { viewBox: `0 0 ${W} ${H}`, height: H, class: 'trend-svg', role: 'img', 'aria-label': label + ' за ' + points.length + ' днів' });
      for (const value of steps) {
        const y = bottom - (bottom - top) * value / peak;
        chart.append(svg('line', { x1: left, x2: right, y1: y, y2: y, class: 'trend-grid' }),
          svg('text', { x: right + 10, y: y + 4, class: 'trend-axis' }, value < 10000 ? num(value) : compact.format(value)));
      }
      const gap = points.length < 2 ? 0 : (right - left) / (points.length - 1);
      const coords = points.map((p, i) => ({ ...p, x: gap ? left + gap * i : (left + right) / 2, y: bottom - (bottom - top) * p.value / peak }));
      if (gap) {
        const d = coords.map((p, i) => (i ? 'L' : 'M') + p.x.toFixed(1) + ',' + p.y.toFixed(1)).join(' ');
        chart.append(svg('path', { d: d + ` L${right},${bottom} L${left},${bottom} Z`, class: 'trend-area' }), svg('path', { d, class: 'trend-line' }));
      }
      const every = Math.max(1, Math.ceil(points.length / Math.max(2, Math.floor((right - left) / 76))));
      coords.forEach((p, i) => {
        if ((points.length - 1 - i) % every) return;
        chart.append(svg('text', { x: p.x.toFixed(1), y: H - 10, 'text-anchor': !i && gap ? 'start' : i === points.length - 1 && gap ? 'end' : 'middle', class: 'trend-axis' }, shortDate(p.date)));
      });

      const line = svg('line', { y1: top, y2: bottom, class: 'trend-cross', hidden: '' });
      const dot = svg('circle', { r: 5, class: 'trend-dot' }), last = coords.at(-1);
      const back = svg('rect', { width: 0, height: 48, rx: 8 }), value = svg('text', { x: 12, y: 21, class: 'trend-value' }), day = svg('text', { x: 12, y: 38 });
      const tip = svg('g', { class: 'trend-tip', hidden: '' }, back, value, day);
      const rest = () => {
        dot.setAttribute('cx', last.x); dot.setAttribute('cy', last.y);
        line.setAttribute('hidden', ''); tip.setAttribute('hidden', '');
      };
      const show = p => {
        dot.setAttribute('cx', p.x); dot.setAttribute('cy', p.y);
        line.setAttribute('x1', p.x); line.setAttribute('x2', p.x);
        line.removeAttribute('hidden'); tip.removeAttribute('hidden');
        value.textContent = num(p.value) + ' ' + FW.plural(p.value, ...words);
        day.textContent = FW.date(p.date + 'T00:00:00', { weekday: 'short', day: 'numeric', month: 'long' });
        const w = Math.max(value.getComputedTextLength(), day.getComputedTextLength()) + 24;
        back.setAttribute('width', w);
        tip.setAttribute('transform', `translate(${Math.max(left, Math.min(right - w, p.x + 12 + w > right ? p.x - w - 12 : p.x + 12)).toFixed(1)},${Math.max(4, Math.min(bottom - 56, p.y - 60)).toFixed(1)})`);
      };
      rest();
      chart.append(line, dot);
      // The whole column of a day answers to the pointer, not only its point.
      coords.forEach(p => {
        const from = gap ? Math.max(left, p.x - gap / 2) : left, to = gap ? Math.min(right, p.x + gap / 2) : right;
        const hit = svg('rect', { x: from.toFixed(1), y: top, width: Math.max(1, to - from).toFixed(1), height: bottom - top, tabindex: '0', role: 'graphics-symbol',
          'aria-label': `${shortDate(p.date)}: ${num(p.value)} ${FW.plural(p.value, ...words)}`, class: 'trend-hit' });
        hit.addEventListener('pointerenter', () => show(p));
        hit.addEventListener('focus', () => show(p));
        hit.addEventListener('pointerleave', rest);
        hit.addEventListener('blur', rest);
        chart.append(hit);
      });
      chart.append(tip);
      host.replaceChildren(chart);
    };
    let width = 0;
    new ResizeObserver(([entry]) => {
      const next = Math.round(entry.contentRect.width);
      if (next < 80 || next === width) return;
      width = next;
      draw(width);
    }).observe(host);
    return host;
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
    return FW.panel({ title: 'Розподіл', actions: [mode] }, list);
  };
})();
