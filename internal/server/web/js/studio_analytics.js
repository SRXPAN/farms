'use strict';
// Node Studio for Analytics: winner replication rules, Shadowban Shield threshold
// (merged into the full StudioU3 object), and the conversion funnel SVG.
(() => {
  const { el, box, icon, svg } = FW;
  const K = FW.studioKit;
  const shieldState = new WeakMap();
  const SHIELD_MIN = 5;
  const SHIELD_MAX = 500;
  const tag = (text, title) => el('span', { class: 'sd-tag', title: title || null }, text);
  const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));
  const fmtInt = v => Number.isFinite(Number(v)) ? Math.round(Number(v)).toLocaleString('uk-UA') : '0';
  const fmtUsd = v => Number.isFinite(Number(v)) ? FW.money(Number(v)) : FW.money(0);

  function brandMap(ctx) {
    const list = ctx.caps.brands || ctx.node?.brands || [];
    return new Map(list.map(b => [b.id, b.name || b.id]));
  }

  function brandOptions(ctx) {
    const list = ctx.caps.brands || ctx.node?.brands || [];
    return list.map(b => [b.id, b.name || b.id]);
  }

  function parseNonNegInt(raw) {
    const n = Number(raw);
    return Number.isFinite(n) && n >= 0 ? Math.round(n) : NaN;
  }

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
      'small' + (rule.enabled ? ' primary' : ''),
      { title: rule.enabled ? 'Вимкнути правило' : 'Увімкнути правило', 'aria-pressed': String(Boolean(rule.enabled)) }
    );
    const remove = FW.ib('Видалити правило', 'trash', () => deleteRule(ctx, rule, pairLabel), 'small');
    return box('u3-rule-card',
      box('u3-rule-head', el('strong', { class: 'ellipsis', title: pairLabel }, pairLabel), box('u3-deliv-row', toggle, remove)),
      box('sd-tags',
        tag('24г ≥ ' + fmtInt(rule.min_views_24h), 'Мінімум переглядів за 24 години'),
        tag('48г ≥ ' + fmtInt(rule.min_views_48h), 'Мінімум переглядів за 48 годин')));
  }

  function ruleForm(ctx, opts) {
    if (opts.length < 2) return K.note('Потрібні щонайменше 2 бренди для реплікації', 'warn');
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
      const min24 = parseNonNegInt(v24.value);
      const min48 = parseNonNegInt(v48.value);
      if (Number.isNaN(min24) || Number.isNaN(min48)) return FW.toast('Вкажіть коректний поріг переглядів', 'bad');
      return saveRule(ctx, {
        source_brand_id: src.value,
        target_brand_id: dst.value,
        min_views_24h: min24,
        min_views_48h: min48,
        enabled: en.checked
      });
    };
    return box('u3-rule-card',
      box('u3-sub-grid', FW.field('Джерело', src), FW.field('Ціль', dst)),
      box('u3-sub-grid', FW.field('24г, мін.', v24), FW.field('48г, мін.', v48)),
      box('u3-rule-head',
        el('label', { class: 'u3-deliv-row' }, en, el('span', {}, 'Активне')),
        FW.btn('Зберегти правило', submit, 'plus', 'small primary')));
  }

  function input(ctx) {
    if (!ctx.node.brand_id) return K.empty('Немає бренду', FW.btn('Додати бренд', () => {
      ctx.panel.close();
      FW.brandForm();
    }, 'plus'));
    const rules = ctx.data.rules || [];
    const names = brandMap(ctx);
    const opts = brandOptions(ctx);
    return [
      K.group('Правила реплікації', rules.length
        ? box('stack', rules.map(r => ruleCard(ctx, r, names)))
        : K.empty('Правил реплікації ще немає')),
      K.group('Додати / оновити', ruleForm(ctx, opts))
    ];
  }

  // ---------- Налаштування: Shadowban Shield ----------
  function getShield(ctx) {
    const brandId = ctx.node?.brand_id || '';
    const prev = shieldState.get(ctx);
    if (!prev || prev.brandId !== brandId || prev.node !== ctx.node) {
      const initial = clamp(Math.round(Number(ctx.saved?.shield_min_views) || 50), SHIELD_MIN, SHIELD_MAX);
      const st = { node: ctx.node, brandId, value: initial, saved: initial, full: null, loading: false, status: null, saveBtn: null };
      shieldState.set(ctx, st);
      return st;
    }
    return prev;
  }

  function paintShieldStatus(st, text, tone = '') {
    if (st.status) {
      st.status.textContent = text;
      st.status.className = ('ns-note ' + tone).trim();
    }
    if (st.saveBtn) st.saveBtn.disabled = st.loading || st.value === st.saved;
  }

  async function loadShield(ctx, st, sync) {
    if (!st.brandId) return;
    st.loading = true;
    const ticket = ctx.version;
    paintShieldStatus(st, 'Завантаження…');
    try {
      const full = await FW.get('studio/u3?brand=' + encodeURIComponent(st.brandId));
      if (ticket !== ctx.version || !ctx.panel.dialog.open) return;
      st.full = full;
      const val = clamp(Math.round(Number(full?.shield_min_views) || st.value), SHIELD_MIN, SHIELD_MAX);
      st.saved = val;
      st.value = val;
      sync(val);
      paintShieldStatus(st, 'Актуальне значення збережено', 'ok');
    } catch (error) {
      if (ticket === ctx.version && ctx.panel.dialog.open) paintShieldStatus(st, FW.errorText(error), 'bad');
    } finally {
      st.loading = false;
      if (st.saveBtn) st.saveBtn.disabled = st.value === st.saved;
    }
  }

  async function saveShield(ctx, st) {
    if (!st.brandId) return;
    const val = Math.round(Number(st.value));
    if (!Number.isFinite(val) || val < SHIELD_MIN || val > SHIELD_MAX) {
      FW.toast('Поріг має бути від 5 до 500 переглядів', 'bad');
      return;
    }
    st.loading = true;
    paintShieldStatus(st, 'Збереження…');
    try {
      const fresh = await FW.get('studio/u3?brand=' + encodeURIComponent(st.brandId));
      const merged = { ...(st.full || {}), ...(fresh || {}), shield_min_views: val };
      const saved = await FW.send('studio/u3', { brand_id: st.brandId, settings: merged }, 'Поріг захисту збережено', 'PUT');
      st.full = saved || merged;
      st.saved = val;
      st.value = val;
      paintShieldStatus(st, 'Збережено: ' + val + ' переглядів', 'ok');
      FW.refresh?.().catch(() => {});
    } catch (error) {
      const msg = FW.errorText(error);
      paintShieldStatus(st, msg, 'bad');
      FW.toast(msg, 'bad');
    } finally {
      st.loading = false;
      if (st.saveBtn) st.saveBtn.disabled = st.value === st.saved;
    }
  }

  function settings(ctx) {
    if (!ctx.node.brand_id) return FW.allocatorPanel(ctx);
    const st = getShield(ctx);
    const numInput = FW.number('shield_min_views', st.value, SHIELD_MIN, SHIELD_MAX, {
      step: 1, inputmode: 'numeric', 'aria-label': 'Поріг Shadowban Shield'
    });
    const sliderWrap = K.slider({
      label: 'Мін. переглядів',
      value: st.value,
      min: SHIELD_MIN,
      max: SHIELD_MAX,
      step: 1,
      marks: ['5', '100', '250', '500'],
      onInput: v => {
        st.value = v;
        numInput.value = String(v);
        paintShieldStatus(st, v === st.saved ? 'Актуальне значення збережено' : 'Є незбережені зміни', v === st.saved ? 'ok' : 'warn');
      }
    });
    const rangeInput = sliderWrap.querySelector('input[type="range"]');
    const outLabel = sliderWrap.querySelector('output');
    const sync = v => {
      rangeInput.value = String(v);
      rangeInput.style.setProperty('--fill', ((v - SHIELD_MIN) / (SHIELD_MAX - SHIELD_MIN) * 100) + '%');
      outLabel.textContent = String(v);
      numInput.value = String(v);
    };
    numInput.addEventListener('input', () => {
      if (numInput.value.trim() === '') return;
      const raw = Number(numInput.value);
      if (!Number.isFinite(raw)) return;
      const v = clamp(Math.round(raw), SHIELD_MIN, SHIELD_MAX);
      st.value = v;
      rangeInput.value = String(v);
      rangeInput.style.setProperty('--fill', ((v - SHIELD_MIN) / (SHIELD_MAX - SHIELD_MIN) * 100) + '%');
      outLabel.textContent = String(v);
      paintShieldStatus(st, v === st.saved ? 'Актуальне значення збережено' : 'Є незбережені зміни', v === st.saved ? 'ok' : 'warn');
    });
    st.status = K.note('Перевіряю поріг…');
    st.saveBtn = FW.btn('Зберегти поріг', () => saveShield(ctx, st), 'check', 'small primary', { disabled: st.value === st.saved });
    if (!st.full && !st.loading) loadShield(ctx, st, sync);
    return [FW.allocatorPanel(ctx), K.group('Shadowban Shield',
      sliderWrap,
      FW.field('Точне значення (5–500)', numInput, 'Канал позначається для перевірки, якщо перегляди нижче порогу'),
      box('u3-rule-head', st.status, st.saveBtn))];
  }

  // ---------- Результат: Conversion Funnel SVG ----------
  function funnelSvg(funnel) {
    const views = Number(funnel.views) || 0;
    const clicks = Number(funnel.clicks) || 0;
    const net = Number(funnel.net_usd) || 0;
    const ctr = views > 0 ? (clicks / views * 100).toFixed(1) + '%' : '';
    const nodes = [
      { x: 4, label: 'Перегляди', val: fmtInt(views), sub: '', on: views > 0 },
      { x: 128, label: 'Кліки', val: fmtInt(clicks), sub: ctr ? 'CTR ' + ctr : '', on: clicks > 0 },
      { x: 252, label: 'Прибуток', val: fmtUsd(net), sub: net < 0 ? 'збиток' : '', on: net > 0 }
    ];
    const parts = nodes.map(n => svg('g', { class: 'sd-hop' + (n.on ? ' on' : '') }, ...[
      svg('title', {}, n.label + ' · ' + n.val),
      svg('rect', { x: n.x + 0.5, y: 12.5, width: 103, height: 74, rx: 10 }),
      svg('text', { x: n.x + 52, y: 34, class: 'k' }, n.label),
      svg('text', { x: n.x + 52, y: 56, class: 'v' }, n.val),
      n.sub ? svg('text', { x: n.x + 52, y: 74, class: 'k' }, n.sub) : null].filter(Boolean)));
    const arrows = [
      { x: 108, cls: clicks > 0 ? 'on' : views > 0 ? 'set' : '' },
      { x: 232, cls: net > 0 ? 'on' : clicks > 0 ? 'set' : '' }
    ];
    arrows.forEach(a => parts.push(svg('g', { class: ('sd-link ' + a.cls).trim(), transform: 'translate(' + a.x + ' 50)' },
      svg('path', { d: 'M1 0H14' }), svg('path', { class: 'tip', d: 'M13 -4L19 0L13 4Z' }))));
    return svg('svg', {
      viewBox: '0 0 360 100',
      class: 'u3-funnel',
      role: 'img',
      'aria-label': 'Воронка: Перегляди ' + fmtInt(views) + ' → Кліки ' + fmtInt(clicks) + ' → Прибуток ' + fmtUsd(net)
    }, ...parts);
  }

  function output(ctx) {
    if (!ctx.node.brand_id) return K.empty('Поки немає вимірів');
    const f = ctx.data.funnel || {};
    const views = Number(f.views) || 0;
    const clicks = Number(f.clicks) || 0;
    const revenue = Number(f.revenue_usd) || 0;
    const cost = Number(f.cost_usd) || 0;
    const net = Number(f.net_usd) || 0;
    const ctr = views > 0 ? (clicks / views * 100).toFixed(2) + '%' : '—';
    const roi = cost > 0 ? ((net / cost) * 100).toFixed(1) + '%' : '—';
    return [
      K.group('Воронка конверсії', funnelSvg(f)),
      K.group('Фінанси',
        K.stats(
          K.stat('Дохід', fmtUsd(revenue), revenue > 0 ? 'ok' : ''),
          K.stat('Витрати', fmtUsd(cost)),
          K.stat('Чистий', fmtUsd(net), net > 0 ? 'ok' : net < 0 ? 'bad' : '')),
        box('sd-tags', tag('CTR ' + ctr, 'Частка кліків від переглядів'), tag('ROI ' + roi, 'Окупність витрат')))
    ];
  }

  FW.registerNodeStudio('analytics', {
    title: 'Аналітика', icon: 'chart', input, settings, output, test: false
  });
})();
