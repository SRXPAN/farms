'use strict';
(function () {
  const { el } = FW;
  const svg = (tag, attrs, text) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
    if (text !== undefined) node.textContent = text;
    return node;
  };
  const number = value => value.toLocaleString('uk-UA');
  const short = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
  FW.trend = days => {
    const chart = svg('svg', { viewBox: '0 0 540 194', role: 'img', 'aria-label': 'Перегляди за 14 днів' });
    const peak = Math.max(1, ...days.map(d => d.views));
    const points = [];
    for (const step of [0, .5, 1]) {
      const y = 158 - 140 * step;
      chart.append(svg('line', { x1: 68, x2: 516, y1: y, y2: y, stroke: 'var(--border)' }),
        svg('text', { x: 60, y: y + 4, 'text-anchor': 'end' }, short.format(step * peak)));
    }
    days.forEach(({ date, views }, i) => {
      const x = 68 + 448 * i / (days.length - 1);
      const y = 158 - 140 * views / peak;
      points.push(x + ',' + y);
      const dot = svg('circle', { cx: x, cy: y, r: 4, fill: 'var(--accent)' });
      dot.append(svg('title', {}, date + ' · ' + number(views)));
      chart.append(dot);
      if (i % 3 === 0 && i < days.length - 2 || i === days.length - 1) {
        chart.append(svg('text', { x, y: 181, 'text-anchor': 'middle' }, date.slice(5).split('-').reverse().join('.')));
      }
    });
    chart.append(svg('polyline', { fill: 'none', stroke: 'var(--accent)', 'stroke-width': 2.5, points: points.join(' '), 'pointer-events': 'none' }));
    return chart;
  };

  FW.compare = videos => {
    const mode = el('select', { 'aria-label': 'Групування' }, el('option', { text: 'Бренди' }), el('option', { text: 'Теми' }));
    const host = el('div', { class: 'bars' });
    mode.onchange = () => {
      const totals = new Map();
      const names = new Map();
      for (const v of videos) {
        const key = mode.selectedIndex ? JSON.stringify([v.brand_id, v.topic]) : v.brand_id;
        names.set(key, mode.selectedIndex ? (v.topic || 'Без теми') + ' · ' + v.brand : v.brand);
        if (v.views !== null) totals.set(key, (totals.get(key) || 0) + v.views);
      }
      const rows = [...totals].sort((a, b) => b[1] - a[1]);
      if (!rows.length) { host.replaceChildren('Поки немає вимірів'); return; }
      const peak = Math.max(1, rows[0][1]);
      host.replaceChildren(...rows.map(([key, value]) => {
        const chart = svg('svg', { viewBox: '0 0 300 10', preserveAspectRatio: 'none', 'aria-hidden': true });
        chart.append(svg('rect', { x: 0, y: 0, width: 300 * value / peak, height: 10, rx: 3, fill: 'var(--accent)' }));
        return el('div', {}, el('span', { text: names.get(key), title: names.get(key) }), chart, el('strong', { text: number(value) }));
      }));
    };
    mode.onchange();
    return el('article', { class: 'card' }, el('div', { class: 'card-head' }, el('h2', { text: 'Перегляди за групами' }), mode), host);
  };
})();
