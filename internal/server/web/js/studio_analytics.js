'use strict';
// Node Studio for Analytics: winner replication rules, Shadowban Shield threshold
// (saved via the standard studio footer), daily mini-chart, top videos, and conversion funnel SVG.
(() => {
  const { el, box, icon, svg, data: D } = FW;
  const K = FW.studioKit;
  const shieldState = new WeakMap();
  const SHIELD_MIN = 5;
  const SHIELD_MAX = 500;
  const tag = (text, title) => el('span', { class: 'sd-tag', title: title || null }, text);
  const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));
  const fmtInt = v => Number.isFinite(Number(v)) ? Math.round(Number(v)).toLocaleString('uk-UA') : '0';
  const fmtUsd = v => Number.isFinite(Number(v)) ? FW.money(Number(v)) : FW.money(0);
  const compact = new Intl.NumberFormat('uk-UA', { notation: 'compact', maximumFractionDigits: 1 });
  const shortDate = iso => String(iso || '').slice(5).split('-').reverse().join('.');

  const brandMap = ctx => new Map((ctx.caps.brands || ctx.node?.brands || []).map(b => [b.id, b.name || b.id]));
  const brandOptions = ctx => (ctx.caps.brands || ctx.node?.brands || []).map(b => [b.id, b.name || b.id]);
  const parseNonNegInt = raw => { const n = Number(raw); return Number.isFinite(n) && n >= 0 ? Math.round(n) : NaN; };

  // ---------- Вхід: Winner Replication Rules ----------
  async function saveRule(ctx, payload, doneMessage) {
    try {
      await FW.send('replication/rules', payload, doneMessage || 'Правило збережено');
      if (ctx.panel.dialog.open) await ctx.reload();
    } catch (error) {
      FW.toast(FW.errorText(error), 'bad');
    }
  }

  async function deleteRule(ctx, rule, label) {
    if (!await FW.confirm('Видалити правило реплікації?', label, 'Видалити', true)) return;
    try {
      await FW.send('replication/rules/' + encodeURIComponent(rule.id), undefined, 'Правило видалено', 'DELETE');
      if (ctx.panel.dialog.open) await ctx.reload();
    } catch (error) {
      FW.toast(FW.errorText(error), 'bad');
    }
  }

  function ruleCard(ctx, rule, names) {
    const srcName = names.get(rule.source_brand_id) || rule.source_brand_id;
    const dstName = names.get(rule.target_brand_id) || rule.target_brand_id;
    const pairLabel = srcName + ' → ' + dstName;
    const toggle = FW.btn(
      rule.enabled ? 'Увімкнено' : 'Вимкнено',
      () => saveRule(ctx, {
        source_brand_id: rule.source_brand_id,
        target_brand_id: rule.target_brand_id,
        min_views_24h: Number(rule.min_views_24h) || 0,
        min_views_48h: Number(rule.min_views_48h) || 0,
        enabled: !rule.enabled
      }, rule.enabled ? 'Правило вимкнено' : 'Правило увімкнено'),
      rule.enabled ? 'check' : 'pause',
      'small',
      { title: rule.enabled ? 'Вимкнути правило' : 'Увімкнути правило', 'aria-pressed': String(Boolean(rule.enabled)) }
    );
    const remove = FW.ib('Видалити правило', 'trash', () => deleteRule(ctx, rule, pairLabel), 'small');
    return box('u3-rule-card',
      box('u3-rule-head', el('strong', { class: 'ellipsis', title: pairLabel }, pairLabel), box('u3-deliv-row', toggle, remove)),
      box('sd-tags',
        tag('24г ≥ ' + fmtInt(rule.min_views_24h), 'Мінімум переглядів за 24 години'),
        tag('48–72г ≥ ' + fmtInt(rule.min_views_48h), 'Мінімум переглядів після 48 годин: вимір когорти 72 год або останній після 48 год')));
  }

  function ruleForm(ctx, opts) {
    const srcDef = ctx.node?.brand_id && opts.some(([id]) => id === ctx.node.brand_id) ? ctx.node.brand_id : opts[0][0];
    const dstDef = opts.find(([id]) => id !== srcDef)?.[0] || opts[0][0];
    const src = FW.select('source_brand_id', opts, srcDef, { 'aria-label': 'Бренд-джерело' });
    const dst = FW.select('target_brand_id', opts, dstDef, { 'aria-label': 'Цільовий бренд' });
    const v24 = FW.number('min_views_24h', 5000, 0, 100000000, { step: 100, placeholder: '5000' });
    const v48 = FW.number('min_views_48h', 10000, 0, 100000000, { step: 100, placeholder: '10000' });
    const en = el('input', { type: 'checkbox', name: 'enabled', checked: true });
    const submit = () => {
      if (!src.value || !dst.value) return FW.toast('Оберіть обидва бренди', 'bad');
      if (src.value === dst.value) return FW.toast('Бренд-джерело і ціль мають відрізнятися', 'bad');
      const min24 = parseNonNegInt(v24.value), min48 = parseNonNegInt(v48.value);
      if (Number.isNaN(min24) || Number.isNaN(min48)) return FW.toast('Вкажіть коректний поріг переглядів', 'bad');
      return saveRule(ctx, { source_brand_id: src.value, target_brand_id: dst.value, min_views_24h: min24, min_views_48h: min48, enabled: en.checked });
    };
    const card = box('u3-rule-card',
      box('u3-sub-grid', FW.field('Джерело', src), FW.field('Ціль', dst)),
      box('u3-sub-grid', FW.field('24г, мін.', v24), FW.field('48–72г, мін.', v48, 'Вимір когорти 72 год або останній після 48 год')),
      box('u3-rule-head', el('label', { class: 'u3-deliv-row' }, en, el('span', {}, 'Активне')), FW.btn('Зберегти правило', submit, 'plus', 'small')));
    FW.enhanceSelects?.(card);
    return card;
  }

  function input(ctx) {
    if (!ctx.node.brand_id) return K.empty('Немає бренду', FW.btn('Новий бренд', () => { ctx.panel.close(); FW.brandForm(); }, 'plus'));
    const rules = ctx.data.rules || [], names = brandMap(ctx), opts = brandOptions(ctx);
    // Replication needs a pair, so the only hint here is the missing brand.
    if (!rules.length && opts.length < 2) return K.group('Правила реплікації', K.empty('Потрібен ще один бренд', FW.btn('Новий бренд', () => FW.brandForm(async () => {
      await FW.load('brands');
      if (ctx.panel.dialog.open) await ctx.reload();
    }), 'plus')));
    return [
      K.group('Правила реплікації', rules.length ? box('stack', rules.map(r => ruleCard(ctx, r, names))) : K.empty('Правил реплікації ще немає')),
      opts.length > 1 && K.group('Додати / оновити', ruleForm(ctx, opts))
    ];
  }

  // ---------- Налаштування: Shadowban Shield ----------
  function getShield(ctx) {
    const brandId = ctx.node?.brand_id || '';
    const prev = shieldState.get(ctx);
    if (!prev || prev.brandId !== brandId || prev.node !== ctx.node) {
      const initial = clamp(Math.round(Number(ctx.saved?.shield_min_views) || 50), SHIELD_MIN, SHIELD_MAX);
      const st = { node: ctx.node, brandId, value: initial, saved: initial, full: null, loading: false, status: null, sync: null };
      shieldState.set(ctx, st);
      return st;
    }
    return prev;
  }

  function paintShieldStatus(ctx, st, text, tone = '') {
    if (st.status) {
      st.status.textContent = text;
      st.status.className = ('ns-note ' + tone).trim();
    }
    ctx.markExtraDirty?.(st.value !== st.saved);
  }

  async function loadShield(ctx, st) {
    if (!st.brandId) return;
    st.loading = true;
    const ticket = ctx.version;
    paintShieldStatus(ctx, st, 'Завантаження…');
    try {
      const full = await FW.get('studio/u3?brand=' + encodeURIComponent(st.brandId));
      if (ticket !== ctx.version || !ctx.panel.dialog.open) return;
      st.full = full;
      const val = clamp(Math.round(Number(full?.shield_min_views) || st.value), SHIELD_MIN, SHIELD_MAX);
      st.saved = val;
      st.value = val;
      st.sync?.(val);
      paintShieldStatus(ctx, st, 'Актуальне значення збережено', 'ok');
    } catch (error) {
      if (ticket === ctx.version && ctx.panel.dialog.open) paintShieldStatus(ctx, st, FW.errorText(error), 'bad');
    } finally {
      st.loading = false;
    }
  }

  async function saveShield(ctx, st) {
    if (!st.brandId || st.value === st.saved) return;
    const val = Math.round(Number(st.value));
    if (!Number.isFinite(val) || val < SHIELD_MIN || val > SHIELD_MAX) {
      throw Error('Поріг має бути від 5 до 500 переглядів');
    }
    st.loading = true;
    paintShieldStatus(ctx, st, 'Збереження…');
    try {
      const fresh = await FW.get('studio/u3?brand=' + encodeURIComponent(st.brandId));
      const merged = { ...(st.full || {}), ...(fresh || {}), shield_min_views: val };
      const saved = await FW.send('studio/u3', { brand_id: st.brandId, settings: merged }, null, 'PUT');
      st.full = saved || merged;
      st.saved = val;
      st.value = val;
      paintShieldStatus(ctx, st, 'Збережено: ' + val + ' переглядів', 'ok');
    } catch (error) {
      paintShieldStatus(ctx, st, FW.errorText(error), 'bad');
      throw error;
    } finally {
      st.loading = false;
    }
  }

  function settings(ctx) {
    if (!ctx.node.brand_id) return FW.allocatorPanel(ctx);
    const st = getShield(ctx);
    const numInput = FW.number('shield_min_views', st.value, SHIELD_MIN, SHIELD_MAX, {
      step: 1, inputmode: 'numeric', 'aria-label': 'Поріг Shadowban Shield'
    });
    const sliderWrap = K.slider({
      label: 'Мін. переглядів', value: st.value, min: SHIELD_MIN, max: SHIELD_MAX, step: 1,
      marks: ['5', '100', '250', '500'],
      onInput: v => {
        st.value = v;
        numInput.value = String(v);
        paintShieldStatus(ctx, st, v === st.saved ? 'Актуальне значення збережено' : 'Є незбережені зміни', v === st.saved ? 'ok' : 'warn');
      }
    });
    const rangeInput = sliderWrap.querySelector('input[type="range"]');
    const outLabel = sliderWrap.querySelector('output');
    const sync = v => {
      rangeInput.value = String(v);
      K.paintRange(rangeInput);
      outLabel.textContent = String(v);
      numInput.value = String(v);
    };
    st.sync = sync;
    numInput.addEventListener('input', () => {
      if (numInput.value.trim() === '') return;
      const raw = Number(numInput.value);
      if (!Number.isFinite(raw)) return;
      const v = clamp(Math.round(raw), SHIELD_MIN, SHIELD_MAX);
      st.value = v;
      sync(v);
      paintShieldStatus(ctx, st, v === st.saved ? 'Актуальне значення збережено' : 'Є незбережені зміни', v === st.saved ? 'ok' : 'warn');
    });
    st.status = K.note(st.full ? 'Актуальне значення збережено' : 'Перевіряю поріг…', st.full ? 'ok' : '');
    ctx.onExtraSave?.(() => saveShield(ctx, st));
    ctx.onExtraReset?.(() => {
      st.value = st.saved;
      sync(st.saved);
      paintShieldStatus(ctx, st, 'Актуальне значення збережено', 'ok');
    });
    if (!st.full && !st.loading) loadShield(ctx, st);
    return [FW.allocatorPanel(ctx), K.group('Shadowban Shield',
      sliderWrap,
      FW.field('Точне значення (5–500)', numInput, 'Канал позначається для перевірки, якщо перегляди нижче порогу'),
      st.status)];
  }

  // ---------- Результат: Daily chart, Top videos, Conversion Funnel ----------
  // Drawn at the real width of the column, so the text keeps its size on every screen.
  function fitted(draw) {
    const host = el('div');
    let width = 0;
    new ResizeObserver(([entry]) => {
      const next = Math.round(entry.contentRect.width);
      if (next < 1 || next === width) return;
      width = next;
      host.replaceChildren(draw(Math.max(280, width)));
    }).observe(host);
    host.append(draw(360));
    return host;
  }

  function dailyChartSvg(days, W) {
    const H = 148, left = 56, right = W - 8, top = 12, bottom = 120;
    const spanX = right - left, spanY = bottom - top;
    const list = Array.isArray(days) ? days : [];
    const vals = list.map(d => Math.max(0, Number(d.views) || 0));
    const maxVal = vals.length ? Math.max(...vals) : 0;
    const hasData = list.length > 0 && maxVal > 0;
    const parts = [];
    for (const step of [0, 0.5, 1]) {
      const y = bottom - spanY * step;
      const label = hasData ? compact.format(Math.round(step * maxVal)) : '0';
      if (step === 0 || hasData || step === 1) {
        parts.push(svg('line', { x1: left, x2: right, y1: y, y2: y, class: 'trend-grid' }));
        parts.push(svg('text', { x: left - 6, y: y + 4, 'text-anchor': 'end', class: 'trend-axis' }, label));
      }
    }
    if (!hasData) {
      parts.push(svg('line', { x1: left, x2: right, y1: bottom, y2: bottom, class: 'u3-zero-line' }));
      parts.push(svg('text', { x: (left + right) / 2, y: H - 6, 'text-anchor': 'middle', class: 'trend-axis' }, 'Немає вимірів за 14 днів'));
    } else {
      const pts = list.map((d, i) => {
        const x = list.length < 2 ? (left + right) / 2 : left + (spanX * i) / (list.length - 1);
        const y = bottom - (spanY * (Math.max(0, Number(d.views) || 0))) / maxVal;
        return { x, y, date: d.date, views: Number(d.views) || 0 };
      });
      if (pts.length >= 2) {
        const line = pts.map((p, i) => (i ? 'L' : 'M') + p.x.toFixed(1) + ',' + p.y.toFixed(1)).join(' ');
        parts.push(svg('path', { d: line + ` L${right},${bottom} L${left},${bottom} Z`, class: 'trend-area' }));
        parts.push(svg('path', { d: line, class: 'trend-line' }));
      }
      pts.forEach((p, i) => {
        if (i === 0 || i === pts.length - 1) {
          parts.push(svg('text', { x: p.x.toFixed(1), y: H - 6, 'text-anchor': i ? 'end' : 'start', class: 'trend-axis' }, shortDate(p.date)));
        }
        parts.push(svg('circle', { cx: p.x.toFixed(1), cy: p.y.toFixed(1), r: i === pts.length - 1 ? 3.5 : 2.2, class: i === pts.length - 1 ? 'trend-dot active' : 'trend-dot' },
          svg('title', {}, shortDate(p.date) + ' · ' + fmtInt(p.views))));
      });
    }
    return svg('svg', { viewBox: `0 0 ${W} ${H}`, class: 'u3-mini-chart', role: 'img', 'aria-label': 'Динаміка переглядів' }, ...parts);
  }

  function topVideosList(videos) {
    if (!videos.length) return K.empty('Опублікованих відео ще немає');
    const posts = new Map((D.publications || []).map(p => [p.id, p.variant_id]));
    const top = [...videos].sort((a, b) => (Number(b.views) || 0) - (Number(a.views) || 0) || (Number(b.clicks) || 0) - (Number(a.clicks) || 0)).slice(0, 5);
    return box('u3-top-list', top.map(v => {
      const title = v.angle || v.topic || v.handle || 'Відео';
      const variantId = posts.get(v.id);
      const metrics = [v.views != null ? fmtInt(v.views) + ' пер.' : '0 пер.', v.clicks_known ? fmtInt(v.clicks) + ' кл.' : ''].filter(Boolean).join(' · ');
      return el('button', { type: 'button', class: 'u3-top-row', disabled: !variantId, title: title + ' · ' + metrics,
        onclick: () => variantId && FW.studio(variantId, v.id) },
      icon(v.platform || 'videos', 14),
      el('span', { class: 'ellipsis' }, title),
      el('b', {}, metrics));
    }));
  }

  function funnelSvg(funnel, W) {
    const views = Number(funnel.views) || 0, clicks = Number(funnel.clicks) || 0, net = Number(funnel.net_usd) || 0;
    const ctr = views > 0 ? (clicks / views * 100).toFixed(1) + '%' : '';
    const nodes = [
      { label: 'Перегляди', val: fmtInt(views), sub: '', on: views > 0 },
      { label: 'Кліки', val: fmtInt(clicks), sub: ctr ? 'CTR ' + ctr : '', on: clicks > 0 },
      { label: 'Прибуток', val: fmtUsd(net), sub: net < 0 ? 'збиток' : '', on: net > 0 }
    ];
    const gap = 28, w = (W - 2 * gap) / 3;
    nodes.forEach((n, i) => { n.x = i * (w + gap); });
    const parts = nodes.map(n => svg('g', { class: 'sd-hop' + (n.on ? ' on' : '') }, ...[
      svg('title', {}, n.label + ' · ' + n.val),
      svg('rect', { x: n.x, y: 0, width: w, height: 80, rx: 12 }),
      svg('text', { x: n.x + w / 2, y: 24, class: 'k' }, n.label),
      svg('text', { x: n.x + w / 2, y: 46, class: 'v' }, n.val),
      n.sub ? svg('text', { x: n.x + w / 2, y: 66, class: 'k' }, n.sub) : null].filter(Boolean)));
    [{ x: w + 4, cls: clicks > 0 ? 'on' : views > 0 ? 'set' : '' }, { x: 2 * w + gap + 4, cls: net > 0 ? 'on' : clicks > 0 ? 'set' : '' }]
      .forEach(a => parts.push(svg('g', { class: ('sd-link ' + a.cls).trim(), transform: 'translate(' + a.x + ' 40)' },
        svg('path', { d: 'M1 0H14' }), svg('path', { class: 'tip', d: 'M13 -4L19 0L13 4Z' }))));
    return svg('svg', { viewBox: `0 0 ${W} 80`, class: 'u3-funnel', role: 'img',
      'aria-label': 'Воронка: Перегляди ' + fmtInt(views) + ' → Кліки ' + fmtInt(clicks) + ' → Прибуток ' + fmtUsd(net) }, ...parts);
  }

  function output(ctx) {
    if (!ctx.node.brand_id) return K.empty('Поки немає вимірів');
    if (!D.analytics && !ctx._analyticsLoading) {
      ctx._analyticsLoading = true;
      FW.load('analytics').then(() => { ctx._analyticsLoading = false; if (ctx.panel.dialog.open) ctx.redraw('output'); })
        .catch(() => { ctx._analyticsLoading = false; });
    }
    const f = ctx.data.funnel || {};
    const views = Number(f.views) || 0, clicks = Number(f.clicks) || 0;
    const revenue = Number(f.revenue_usd) || 0, cost = Number(f.cost_usd) || 0, net = Number(f.net_usd) || 0;
    const ctr = views > 0 ? (clicks / views * 100).toFixed(2) + '%' : '—';
    const roi = cost > 0 ? ((net / cost) * 100).toFixed(1) + '%' : '—';
    const brandVideos = (D.analytics?.videos || []).filter(v => !ctx.node.brand_id || v.brand_id === ctx.node.brand_id);
    const days = brandVideos.length > 0 ? (D.analytics?.days || []) : [];
    return [
      K.group('Динаміка переглядів', fitted(w => dailyChartSvg(days, w))),
      K.group('Топ відео', topVideosList(brandVideos)),
      K.group('Воронка конверсії', fitted(w => funnelSvg(f, w))),
      K.group('Фінанси',
        K.stats(K.stat('Дохід', fmtUsd(revenue), revenue > 0 ? 'ok' : ''), K.stat('Витрати', fmtUsd(cost)),
          K.stat('Чистий', fmtUsd(net), net > 0 ? 'ok' : net < 0 ? 'bad' : '')),
        box('sd-tags', tag('CTR ' + ctr, 'Частка кліків від переглядів'), tag('ROI ' + roi, 'Окупність витрат')))
    ];
  }

  FW.registerNodeStudio('analytics', {
    title: 'Аналітика', icon: 'chart', input, settings, output, test: false
  });
})();
