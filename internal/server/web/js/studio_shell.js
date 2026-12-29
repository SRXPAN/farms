'use strict';
// Node Studio draws input, settings and results in three content-sized columns.
// Renderers register per node type (studio_*.js). The shell owns loading, the brand, saving,
// the node test and closing; a renderer only draws its three columns from ctx.
(() => {
  const { el, box, icon } = FW;
  const renderers = new Map();
  const BRAND_WIDE = new Set(['sources', 'scout', 'script', 'voice', 'render', 'qc', 'analytics']);

  // renderer: { title, icon, input(ctx), settings(ctx), output(ctx), update?(ctx, key), valid?(ctx), test?: false }
  FW.registerNodeStudio = (type, renderer) => renderers.set(type, renderer);

  // Which studio a canvas card opens, with the parameters of its request.
  FW.studioTarget = node => {
    if (!node || node.type === 'ghost') return null;
    const [kind, key] = String(node.id).split(':');
    const brandOf = item => item?.brand_id || FW.brand || '';
    // Manual destinations open their actual channel, including the weekly schedule.
    const manual = node.accounts?.[0];
    const target = {
      feed: () => ({ type: 'sources', brand: brandOf(node.data), feed: key }),
      import: () => ({ type: 'sources', brand: FW.brand || '', donor: true }),
      outbox: () => manual && ({ type: 'channel', id: manual.id, manual: true }),
      analytics: () => ({ type: 'analytics', brand: FW.brand || '' }),
      donor: () => ({ type: 'sources', brand: brandOf(node.data), donor: key }),
      topic: () => ({ type: 'scout', brand: brandOf(node.data), topic: key }),
      acc: () => ({ type: 'channel', id: key }),
      dev: () => ({ type: 'phone', id: key })
    }[kind]?.() || (['scout', 'script', 'voice', 'render', 'qc'].includes(node.id) ? { type: node.id, brand: FW.brand || '' } : null);
    return target && renderers.has(target.type) ? target : null;
  };
  FW.hasNodeStudio = node => Boolean(FW.studioTarget(node));

  let active = null;
  FW.openNodeStudio = (nodeOrTarget, extra = {}) => {
    const target = nodeOrTarget?.type && renderers.has(nodeOrTarget.type) && !nodeOrTarget.col ? nodeOrTarget : FW.studioTarget(nodeOrTarget);
    if (!target) return false;
    if (active?.panel.dialog.open) {
      if (active.saving) return false;
      if (active.dirty) {
        const previous = active;
        previous.close().then(() => { if (!previous.panel.dialog.open && !active) FW.openNodeStudio(target, extra); });
        return true;
      }
      active.panel.close();
    }
    // Close the overlay left by the first click, so the next card is reachable on return.
    FW.closeInspector?.();
    const r = renderers.get(target.type);
    const panel = FW.drawer(r.title, 'node-studio');
    const ctx = makeContext(panel, r, { ...target, ...extra });
    active = ctx;
    panel.cleanup(() => { ctx.cleanups.forEach(fn => { try { fn(); } catch { /* closing */ } }); if (active === ctx) active = null; });
    // The operator's ways out ask before unsaved settings are dropped. Navigation (FW.closeAll) does not.
    const guarded = async () => {
      if (ctx.saving) return;
      if (ctx.dirty && panel.dialog.open && !await FW.confirm('Закрити без збереження?', '', 'Закрити', true)) return;
      ctx.dirty = false;
      panel.close();
    };
    panel.dialog.querySelector('.drawer-head button').replaceWith(FW.ib('Закрити', 'close', guarded));
    const beyond = e => {
      const box = panel.dialog.getBoundingClientRect();
      return e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom;
    };
    panel.dialog.addEventListener('cancel', e => { e.preventDefault(); e.stopImmediatePropagation(); guarded(); }, { capture: true });
    panel.dialog.addEventListener('click', e => { if (e.target === panel.dialog && beyond(e)) { e.stopImmediatePropagation(); guarded(); } }, { capture: true });
    ctx.close = guarded;
    ctx.cleanup(FW.on('connection', () => ctx.recheck()));
    saveBar(ctx);
    ctx.reload();
    return true;
  };

  function query(t) {
    const q = new URLSearchParams({ type: t.type });
    for (const k of ['id', 'brand', 'topic', 'variant']) if (t[k]) q.set(k, t[k]);
    return 'studio/node?' + q;
  }

  function makeContext(panel, r, target) {
    const ctx = {
      panel, renderer: r, target, node: null, draft: {}, saved: {}, test: null, dirty: false, dirtyExtra: false,
      saveHandlers: [], resetHandlers: [], cleanups: [], kit: FW.studioKit,
      data: {}, version: 0, saving: false,
      get caps() { return ctx.node?.capabilities || {}; },
      get input() { return ctx.node?.input || {}; },
      get valid() { return r.valid?.(ctx) !== false; },
      get output() { return ctx.node?.output || {}; },
      get brand() { return (ctx.node?.brands || []).find(b => b.id === ctx.node.brand_id) || null; },
      cleanup: fn => ctx.cleanups.push(fn),
      onExtraSave: fn => { if (typeof fn === 'function' && !ctx.saveHandlers.includes(fn)) ctx.saveHandlers.push(fn); },
      onExtraReset: fn => { if (typeof fn === 'function' && !ctx.resetHandlers.includes(fn)) ctx.resetHandlers.push(fn); },
      markExtraDirty(dirty = true) {
        ctx.dirtyExtra = Boolean(dirty);
        ctx.dirty = ctx.dirtyExtra || JSON.stringify(ctx.draft) !== JSON.stringify(ctx.saved);
        paintFoot(ctx);
      },
      // Draft change: the result column redraws (or the renderer patches it in place).
      set(key, value) {
        if (ctx.saving) return;
        ctx.version++;
        const oldTest = ctx.test;
        ctx.test = null;
        ctx.draft[key] = value;
        ctx.dirty = ctx.dirtyExtra || JSON.stringify(ctx.draft) !== JSON.stringify(ctx.saved);
        if (r.update) r.update(ctx, key);
        if (!r.update || oldTest) drawColumn(ctx, 'output');
        paintFoot(ctx);
      },
      changes() {
        const out = {};
        for (const [k, v] of Object.entries(ctx.draft)) if (JSON.stringify(v) !== JSON.stringify(ctx.saved[k])) out[k] = v;
        return out;
      },
      async reload(next = {}) {
        if (ctx.saving) return;
        const ticket = ++ctx.version;
        Object.assign(ctx.target, next);
        ctx.smStop?.();
        ctx.smStopVideo?.();
        panel.body.replaceChildren(FW.skeleton(3));
        try {
          const response = await FW.get(query(ctx.target));
          if (ticket !== ctx.version || !panel.dialog.open) return;
          accept(ctx, response);
          draw(ctx);
        } catch (error) {
          if (ticket === ctx.version && panel.dialog.open) panel.body.replaceChildren(FW.failure(error, () => ctx.reload()));
        }
      },
      async save() {
        const settings = ctx.changes();
        if ((!Object.keys(settings).length && !ctx.dirtyExtra) || ctx.saving || !ctx.valid) return;
        if (ctx.test?.running) {
          ctx.test = null;
          drawColumn(ctx, 'output');
          paintFoot(ctx);
        }
        ctx.version++;
        ctx.saving = true;
        paintSave(ctx);
        panel.body.inert = true;
        const header = panel.dialog.querySelector('.drawer-head');
        header.inert = true;
        try {
          for (const fn of ctx.saveHandlers) await fn();
          if (Object.keys(settings).length) {
            const body = { type: ctx.target.type, id: ctx.target.id || '', brand_id: ctx.node.brand_id, settings,
              topic: ctx.data.topic_id || '', variant: ctx.data.selected?.variant_id || '' };
            const reply = await FW.send('studio/node/settings', body, 'Збережено', 'PUT');
            if (panel.dialog.open) {
              accept(ctx, reply);
              draw(ctx);
            }
          } else {
            FW.toast('Збережено');
            ctx.dirtyExtra = false;
            ctx.dirty = false;
            if (panel.dialog.open) draw(ctx);
          }
          FW.refresh?.().catch(() => {});
        } finally {
          ctx.saving = false;
          header.inert = panel.body.inert = false;
          paintSave(ctx);
        }
      },
      async runTest(extra = {}) {
        if (ctx.test?.running || ctx.saving || !ctx.valid) return;
        const ticket = ++ctx.version;
        ctx.test = { running: true };
        drawColumn(ctx, 'output');
        paintFoot(ctx);
        let result;
        try {
          // A studio that shows one selected video tests that video, not the newest one.
          const scope = ctx.data.selected?.variant_id ? { variant_id: ctx.data.selected.variant_id } : {};
          result = await FW.send('studio/test-node', { type: ctx.target.type, id: ctx.target.id || '', brand_id: ctx.node.brand_id,
            topic: ctx.data.topic_id || '', settings: { ...ctx.draft, ...scope, ...extra } });
        } catch (error) {
          result = { ok: false, checks: [{ label: 'Перевірка', ok: false, detail: FW.errorText(error) }] };
        }
        if (!panel.dialog.open || ticket !== ctx.version) return;
        ctx.test = result;
        drawColumn(ctx, 'output');
        paintFoot(ctx);
        return ctx.test;
      },
      // A service was connected over the open studio: only what it can do is read again, the draft stays.
      async recheck() {
        try {
          const next = await FW.get(query(ctx.target));
          if (!panel.dialog.open || !ctx.node || ctx.saving || next.brand_id !== ctx.node.brand_id) return;
          ctx.node.capabilities = next.capabilities;
          if (ctx.dirtyExtra) return;
          const body = panel.body.querySelector('[data-column="settings"] .ns-col-body'), top = body?.scrollTop;
          drawColumn(ctx, 'settings');
          if (body) body.scrollTop = top;
        } catch { /* the studio keeps what it knew */ }
      },
      redraw: column => column ? drawColumn(ctx, column) : draw(ctx)
    };
    return ctx;
  }

  function accept(ctx, node) {
    ctx.node = node;
    ctx.test = null;
    ctx.data = { ...node.input, ...node.output };
    ctx.panel.dialog.dataset.studio = node.type;
    ctx.saved = structuredClone(node.settings || {});
    ctx.draft = structuredClone(node.settings || {});
    ctx.dirty = false;
    ctx.dirtyExtra = false;
    ctx.saveHandlers = [];
    ctx.resetHandlers = [];
    if (ctx.target.type !== 'channel' && ctx.target.type !== 'phone') ctx.target.brand = node.brand_id;
  }

  // ---------- layout ----------
  const COLUMNS = [['input', 'Матеріали'], ['settings', 'Налаштування'], ['output', 'Результат']];

  // The state of the settings, undo and the only main action of a studio stay in the header.
  // The buttons live as long as the window: a slider never rebuilds them under the pointer.
  function saveBar(ctx) {
    const { dialog } = ctx.panel;
    const state = el('span', { class: 'ns-state', role: 'status' });
    const reset = FW.btn('Скинути', () => {
      ctx.version++;
      ctx.test = null;
      ctx.preview = null;
      ctx.draft = structuredClone(ctx.saved);
      ctx.dirty = false;
      ctx.dirtyExtra = false;
      for (const fn of ctx.resetHandlers) fn();
      draw(ctx);
    }, null, 'ghost ns-reset', { title: 'Повернути збережені значення' });
    // Not FW.btn: its busy state would enable the button again right after a successful save.
    const save = el('button', { type: 'button', class: 'btn primary ns-save', title: 'Зберегти · Ctrl+S',
      onclick: () => ctx.save().catch(error => FW.toast(FW.errorText(error), 'bad')) }, 'Зберегти');
    ctx.bar = { host: box('ns-bar', state, reset, save), state, reset, save };
    ctx.bar.host.hidden = true;
    dialog.querySelector('.drawer-head h2').after(ctx.bar.host);
    const shortcut = e => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.code !== 'KeyS' || [...document.querySelectorAll('dialog[open]')].at(-1) !== dialog) return;
      e.preventDefault();
      if (!save.disabled && !ctx.bar.host.hidden) save.click();
    };
    document.addEventListener('keydown', shortcut);
    ctx.cleanup(() => document.removeEventListener('keydown', shortcut));
  }

  function paintSave(ctx) {
    const { state, reset, save } = ctx.bar;
    const mode = ctx.saving ? 'saving' : ctx.dirty ? 'dirty' : 'saved';
    if (state.dataset.state !== mode) {
      state.dataset.state = mode;
      state.replaceChildren(mode === 'saved' ? icon('check', 16) : el('i', { class: 'dot ' + (mode === 'dirty' ? 'warn' : 'blue pulse') }),
        el('span', {}, { saving: 'Зберігаємо…', dirty: 'Є незбережені зміни', saved: 'Збережено' }[mode]));
    }
    reset.hidden = !ctx.dirty;
    FW.off(save, ctx.saving ? 'Зберігаємо зміни' : !ctx.dirty ? 'Усе вже збережено: змін немає' : !ctx.valid ? 'Спершу виправте позначені поля' : '');
  }

  function head(ctx) {
    const { panel, node, renderer: r } = ctx;
    const title = panel.dialog.querySelector('.drawer-head h2');
    const brands = node.brands || [];
    const picker = BRAND_WIDE.has(node.type) && brands.length > 1 && FW.select(null, brands.map(b => [b.id, b.name]), node.brand_id,
      { 'aria-label': 'Бренд', class: 'ns-brand' });
    if (picker) picker.onchange = async () => {
      if (ctx.dirty && !await FW.confirm('Змінити бренд без збереження?', '', 'Змінити', true)) { picker.value = node.brand_id; return; }
      ctx.reload({ brand: picker.value, topic: '', variant: '', feed: '', donor: '' });
    };
    title.replaceChildren(...[el('span', { class: 'node-icon' }, icon(r.icon || 'sliders', 20)), el('span', { class: 'ns-title' }, r.name?.(ctx) || r.title),
      !picker && ctx.brand && el('small', { class: 'ellipsis' }, ctx.brand.name), picker].filter(Boolean));
  }

  function draw(ctx) {
    if (!ctx.panel.dialog.open) return;
    head(ctx);
    const bare = !ctx.node.brand_id && BRAND_WIDE.has(ctx.node.type) && ctx.node.type !== 'analytics';
    ctx.bar.host.hidden = bare;
    if (bare) {
      ctx.panel.body.replaceChildren(FW.studioKit.empty('Немає бренду', FW.placeButton('brand')));
      return;
    }
    const grid = box('ns-grid', COLUMNS.map(([key, label]) => el('section', { class: 'ns-col ns-' + key, 'data-column': key, 'aria-label': label },
      el('header', { class: 'ns-col-head' }, el('h3', {}, label)), box('ns-col-body'),
      key === 'output' && el('footer', { class: 'ns-col-foot' }))));
    ctx.panel.body.replaceChildren(grid);
    // Renderers register their save handlers while drawing, so the header is painted last.
    for (const [key] of COLUMNS) drawColumn(ctx, key);
    paintFoot(ctx);
    ctx.renderer.drawn?.(ctx, grid);
  }

  function drawColumn(ctx, key) {
    const col = ctx.panel.body.querySelector(`[data-column="${key}"] .ns-col-body`);
    if (!col) return;
    try {
      const parts = [ctx.renderer[key]?.(ctx)].flat(Infinity).filter(Boolean);
      col.replaceChildren(...parts);
    } catch (error) {
      col.replaceChildren(FW.callout(FW.errorText(error), 'bad'));
    }
  }

  function paintFoot(ctx) {
    paintSave(ctx);
    const out = ctx.panel.body.querySelector('[data-column="output"] .ns-col-foot');
    if (!out) return;
    const testable = ctx.renderer.test !== false, running = Boolean(ctx.test?.running);
    out.replaceChildren(...[
      ctx.test && !running && FW.pill(ctx.test.ok ? 'Усе гаразд' : 'Є проблеми', ctx.test.ok ? 'ok' : 'bad'),
      testable && FW.btn(running ? 'Перевіряємо…' : 'Перевірити', () => ctx.runTest(), 'play', 'tonal',
        { why: running ? 'Перевірка вже триває' : !ctx.valid && 'Спершу виправте позначені поля', 'aria-busy': running ? 'true' : null })
    ].filter(Boolean));
  }

  FW.studioActive = () => active;
})();
