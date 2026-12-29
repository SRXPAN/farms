'use strict';
// Delivery overrides are independent of the weekly schedule and the warm-up draft.
(() => {
  const { el, box, btn, icon, studioKit: K } = FW;

  // The next automatic video of the brand against the chosen length: one line while they agree, one reason when not.
  FW.quotaPreset = (data, sec) => {
    if (data.geo_paused) return K.note('Регіони на паузі', 'warn');
    const slot = data.next_slot;
    if (!slot) return null;
    const tiktok = slot.platform === 'tiktok', name = tiktok ? 'TikTok' : 'Shorts', mark = icon(tiktok ? 'tiktok' : 'youtube', 17);
    if (slot.sec === sec) return box('sc-slot', mark, el('span', {}, 'Наступний · ' + name), el('strong', {}, sec + ' с'));
    return box('sc-slot sc-slot-hint', mark, box('st-grow', el('strong', {}, 'Обмеження слоту ' + name + ': ' + slot.sec + ' с'),
      K.note(slot.note + '. Чернетки пишуться на ' + sec + ' с' + (slot.reason === 'lock' ? '. Відео на ' + sec + ' с на цей канал не піде' : ''))));
  };

  function inherited(q) {
    if (!q.region_code) return 'Виберіть регіон';
    if (!q.enabled) return q.region_code + ' на паузі';
    if (q.global_mode === 'manual') return 'Вручну для всіх';
    if (q.region_mode === 'manual') return 'Вручну для ' + q.region_code;
    return '';
  }

  FW.quotaSettings = (ctx, paintRamp) => {
    let q = ctx.data.allocation;
    const key = 'max_posts_per_day';
    const slider = K.slider({ label: 'Постів на день', value: ctx.draft[key], min: 1, max: ctx.caps.max_posts || 20,
      onInput: v => { ctx.set(key, v); paintRamp(); } });
    if (!q) return K.group('Ліміт', slider);

    const root = box('geo-quota'), top = box('geo-row'), bar = box('geo-row'), formats = box('geo-row');
    const hint = el('small', { class: 'geo-hint' });
    root.append(top, hint, bar, slider, formats);
    const save = async patch => {
      if (root.inert || ctx.saving) return;
      const panel = ctx.panel.body;
      const node = ctx.node;
      panel.inert = true;
      try {
        const path = 'channels/' + encodeURIComponent(ctx.data.account.id) + '/allocation';
        const updated = await FW.send(path, patch, 'Квоту збережено', 'PUT');
        if (ctx.node !== node || !root.isConnected) return;
        const keepDraft = ctx.draft[key] !== ctx.saved[key] && !patch.lock_daily_limit;
        q = ctx.data.allocation = updated;
        ctx.saved[key] = updated[key];
        ctx.set(key, keepDraft ? ctx.draft[key] : updated[key]);
        const range = slider.querySelector('input');
        range.value = ctx.draft[key];
        range.dispatchEvent(new Event('input'));
        FW.refresh?.().catch(() => {});
      } catch (e) {
        FW.toast(FW.errorText(e), 'bad');
      } finally {
        panel.inert = false;
        if (root.isConnected) render();
      }
    };
    const mode = manual => save({ allocation_mode: manual ? 'manual' : 'auto',
      lock_daily_limit: manual ? ctx.draft[key] : 0, lock_format_sec: manual ? q.format_sec : 0 });

    const region = () => !q.region_code && 'Спершу виберіть регіон каналу';
    function lockButton(field, label, value, locked) {
      // Releasing just one value on a manual channel keeps the other one fixed.
      const toggle = () => {
        const patch = { [field]: locked ? 0 : value() };
        if (q.allocation_mode === 'manual') {
          patch.allocation_mode = 'auto';
          if (field === 'lock_daily_limit') patch.lock_format_sec = q.format_sec;
          else patch.lock_daily_limit = ctx.draft[key];
        }
        return save(patch);
      };
      return btn(locked ? 'Вручну' : 'Авто', toggle, locked ? 'lock' : 'unlock', 'small geo-lock', {
        'aria-label': label, 'aria-pressed': String(locked), why: region(),
        'data-geo-lock': field, title: locked ? 'Зняти замок' : 'Зафіксувати значення' });
    }

    function render() {
      const manual = q.allocation_mode === 'manual', fixed = !!(q.lock_daily_limit || q.lock_format_sec);
      const opts = q.markets.map(code => [code, code]);
      if (!q.region_code) opts.unshift(['', 'Регіон']);
      const market = FW.select('region_code', opts, q.region_code, { 'aria-label': 'Регіон каналу',
        onchange: e => save({ region_code: e.target.value }) });
      const modeButton = (label, active, next, glyph) => btn(label, () => mode(next), glyph, 'small', {
        'data-quota-mode': next ? 'manual' : 'auto', 'aria-pressed': String(active), why: region() });
      top.replaceChildren(market, box('geo-switch',
        modeButton('Авто (ROI)', !manual && !fixed, false), modeButton('Вручну', manual, true, 'lock')));
      hint.textContent = inherited(q);
      hint.hidden = !hint.textContent;
      bar.replaceChildren(el('strong', {}, 'Ліміт'),
        lockButton('lock_daily_limit', 'Фіксація ліміту', () => ctx.draft[key], manual || q.lock_daily_limit > 0));
      const seconds = [40, 70].map(n => btn(n + ' с', () => save({ lock_format_sec: n }), null, 'small', {
        'data-format-sec': n, why: region(), 'aria-pressed': String(q.format_sec === n),
        title: 'Зафіксувати ' + n + ' с' }));
      formats.replaceChildren(el('strong', {}, 'Формат'), box('geo-switch', seconds),
        lockButton('lock_format_sec', 'Фіксація формату', () => q.format_sec, manual || q.lock_format_sec > 0));
    }
    render();
    return K.group('Ліміт і формат', root);
  };
})();
