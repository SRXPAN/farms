'use strict';
// Montage studio: the on-screen host of a brand, the pace of the cuts and the caption accent.
(() => {
  const { el, box } = FW;
  const K = FW.studioKit;
  const KEYS = ['mascot', 'mascot_hue', 'mascot_size_pct', 'mascot_side', 'pace_sec', 'sub_key_color', 'auto_sfx', 'show_style'];
  const pace = v => v === 0 ? 'Вимкнено' : v.toFixed(1).replace('.', ',') + ' с';

  const COLOUR = 'Спершу увімкніть «Кольорові ключові слова»';
  const MOTION = { basic: 'Мало поз: частину емоцій покаже лише обличчя', flat: 'Одне зображення рухається цілим, без міміки, жестів і рота' };

  // Several settings blocks share the footer, so each reports its own unsaved state.
  FW.studioDirty = (ctx, part, dirty) => {
    ctx.dirtyParts = { ...ctx.dirtyParts, [part]: dirty };
    ctx.markExtraDirty?.(Object.values(ctx.dirtyParts).some(Boolean));
  };

  const picture = (url, hue, name) => {
    const img = el('img', { src: url, alt: name, width: 64, height: 76, loading: 'lazy', decoding: 'async' });
    if (hue) img.style.filter = 'hue-rotate(' + hue + 'deg)'; // CSP: only through the CSSOM
    return img;
  };

  FW.renderHostControls = ctx => {
    const brand = ctx.node?.brand_id || '';
    const host = box('stack', K.note(brand ? 'Завантаження...' : 'Оберіть бренд'));
    if (!brand) return K.group('Ведучий', host);
    if (ctx.hostState?.brand !== brand) ctx.hostState = { brand, view: null, files: [], base: null, now: null };
    const st = ctx.hostState;
    const dirty = () => Boolean(st.now) && KEYS.some(k => st.now[k] !== st.base[k]);
    let alive = true;
    ctx.cleanup?.(() => { alive = false; });

    const adopt = view => { st.view = view; st.base = { ...view.settings }; st.now = { ...view.settings }; };
    const load = async (keep = false) => {
      try {
        const [view, own] = await Promise.all([FW.get('studio/host?brand=' + encodeURIComponent(brand)), FW.get('assets/mascots')]);
        if (!alive || ctx.hostState !== st) return;
        const draft = keep && dirty() ? st.now : null;
        adopt(view);
        if (draft) st.now = draft;
        st.files = (own?.files || []).filter(f => f.enabled);
        draw();
        report();
      } catch (err) {
        if (alive) host.replaceChildren(K.note(FW.errorText(err), 'bad'));
      }
    };
    const report = () => FW.studioDirty(ctx, 'host', dirty());
    const set = (key, value, redraw = false) => {
      st.now[key] = value;
      if (redraw) draw();
      report();
    };
    ctx.reloadHost = () => load(true);
    ctx.hostDraw = () => { draw(); report(); };
    if (!st.wired) {
      st.wired = true;
      ctx.onExtraSave?.(async () => {
        if (ctx.hostState !== st || !dirty()) return;
        adopt(await FW.send('studio/host', { brand_id: brand, settings: st.now }, null, 'PUT'));
        ctx.hostDraw();
      });
      ctx.onExtraReset?.(() => {
        if (ctx.hostState !== st || !st.base) return;
        st.now = { ...st.base };
        ctx.hostDraw();
      });
    }

    function draw() {
      const s = st.now, all = st.view.mascots;
      const chosen = id => String(s.mascot === id);
      const option = (id, name, url, hue) => el('button', { type: 'button', class: 'mc-option', 'data-mascot': id || 'off', 'aria-pressed': chosen(id), title: name,
        onclick: () => { set('mascot', id, true); host.querySelector('[data-mascot="' + CSS.escape(id || 'off') + '"]')?.focus(); } },
      url ? picture(url, hue, '') : box('mc-none', FW.icon('close', 20)), el('span', { class: 'ellipsis' }, name));
      const saved = st.view.now, automatic = st.base.mascot === 'auto' && saved;
      const missing = s.mascot.startsWith('file:') && !st.files.some(f => 'file:' + f.name === s.mascot);
      const on = s.mascot !== '';
      const none = !on && 'Спершу оберіть ведучого';
      const side = el('select', { 'aria-label': 'Де стоїть маскот', why: none, onchange: e => set('mascot_side', e.target.value) },
        [['left', 'Ліворуч'], ['right', 'Праворуч']].map(([v, text]) => el('option', { value: v, selected: v === s.mascot_side }, text)));
      const colour = el('input', { type: 'color', value: s.sub_key_color || '#FFB020', 'aria-label': 'Колір ключових слів', why: !s.sub_key_color && COLOUR,
        oninput: e => set('sub_key_color', e.target.value.toUpperCase()) });
      const motion = s.mascot.startsWith('file:') ? 'flat' : (all.find(m => m.id === s.mascot) || (s.mascot === 'auto' && saved) || {}).motion;
      const style = el('select', { 'aria-label': 'Чим пояснювати сцени', onchange: e => set('show_style', e.target.value) },
        FW.SHOW_STYLES.map(([v, text]) => el('option', { value: v, selected: v === (s.show_style || 'auto') }, text)));
      host.replaceChildren(...[
        box('field', el('span', { class: 'ns-label' }, 'Чим пояснювати сцени'), style),
        box('mc-grid', option('auto', automatic ? 'Авто · ' + saved.name : 'Авто', (automatic || all[0])?.url, automatic ? saved.hue : s.mascot_hue),
          all.map(m => option(m.id, m.name, m.url, s.mascot_hue)),
          st.files.map(f => option('file:' + f.name, f.name, f.url, s.mascot_hue)),
          option('', 'Без ведучого')),
        on && MOTION[motion] && K.note(MOTION[motion]),
        s.mascot.startsWith('art_') && !all.some(m => m.id === s.mascot) && K.note('Права на обраний набір відкликано. Оберіть іншого ведучого', 'bad'),
        missing && K.note('Зображення маскота видалено або вимкнено. Оберіть іншого.', 'warn'),
        FW.btn('Бібліотека наборів', () => FW.artLibrary(brand, s.mascot, async id => {
          await load(true);
          if (id && alive && ctx.hostState === st) set('mascot', id, true);
        }), 'plus', 'tonal small', { 'data-art-library': brand }),
        FW.btn('Скинути образ', () => {
          set('mascot', 'auto', false);
          set('mascot_hue', 0, false);
          set('mascot_size_pct', 32, false);
          set('mascot_side', 'right', true);
          FW.toast('Початковий образ повернуто офлайн');
        }, 'refresh', 'link small'),
        FW.btn('Своє зображення', () => ctx.smFocusAssetTab?.('mascots'), 'plus', 'link small'),
        K.slider({ label: 'Відтінок', value: s.mascot_hue, min: 0, max: 359, format: v => v + '°', why: none, onInput: v => {
          set('mascot_hue', v);
          for (const b of host.querySelectorAll('.mc-option:not([data-mascot="auto"]) img')) b.style.filter = 'hue-rotate(' + v + 'deg)';
        } }),
        K.slider({ label: 'Розмір', value: s.mascot_size_pct, min: 20, max: 45, format: v => v + '%', why: none, onInput: v => set('mascot_size_pct', v) }),
        box('field', el('span', { class: 'ns-label' }, 'Місце'), side),
        K.slider({ label: 'Зміна плану кожні', value: s.pace_sec || 1.4, min: 1.4, max: 6, step: .1, format: v => pace(v < 1.5 ? 0 : v),
          onInput: v => set('pace_sec', v < 1.5 ? 0 : Math.round(v * 10) / 10) }),
        K.toggle('Кольорові ключові слова', Boolean(s.sub_key_color), v => { set('sub_key_color', v ? '#FFB020' : ''); FW.off(colour, v ? '' : COLOUR); }),
        box('u3-color-row', el('span', { class: 'ns-label' }, 'Колір ключових слів'), colour),
        K.toggle('Звук на переходах', s.auto_sfx, v => set('auto_sfx', v))
      ].flat(Infinity).filter(Boolean));
    }
    if (st.now) draw(); else load();
    return K.group('Ведучий', host);
  };
})();
