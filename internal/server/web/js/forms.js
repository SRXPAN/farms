'use strict';
// Fields and the standard "form in a drawer" flow. A hint is a tooltip of its field, never a text on screen.
(() => {
  const { el, box, btn } = FW;
  let seq = 0;
  FW.input = (name, value = '', attrs = {}) => el('input', { name, value, ...attrs });
  FW.number = (name, value, min = 0, max, attrs = {}) => FW.input(name, value, { type: 'number', required: true, min, max, ...attrs });
  FW.area = (name, value, rows = 3, attrs = {}) => el('textarea', { name, rows, ...attrs }, value || '');
  FW.select = (name, options, value, attrs = {}) => {
    const control = el('select', { name, ...attrs }, options.map(choice => {
      const [id, label] = Array.isArray(choice) ? choice : [choice, FW.label(choice)];
      return el('option', { value: id }, label);
    }));
    if (value != null && Array.from(control.options).some(o => o.value === String(value))) control.value = value;
    FW.enhanceSelect?.(control);
    return control;
  };
  FW.field = (name, control, hint) => {
    if (!control.id) control.id = 'field-' + ++seq;
    if (hint) control.title = hint;
    return box('field', el('label', { for: control.id, title: hint }, name), control);
  };
  FW.check = (name, label, checked, hint) => el('label', { class: 'check', title: hint },
    FW.input(name, 'yes', { type: 'checkbox', checked }), label);
  FW.search = (placeholder, onChange, value = '') => box('search', FW.icon('search', 16),
    FW.input(null, value, { type: 'search', placeholder, 'aria-label': placeholder, oninput: e => onChange(e.target.value) }));
  FW.fields = (...children) => box('fields', children);
  FW.brandSelect = brandID => FW.select('brand_id', FW.data.brands.map(b => [b.id, b.name]), brandID || FW.brand, { required: true });
  FW.brandName = id => FW.data.brands?.find(b => b.id === id)?.name || 'Бренд';
  FW.advanced = (...children) => {
    const node = FW.detail('Більше налаштувань', children);
    node.open = true;
    return node;
  };
  FW.readForm = form => Object.fromEntries([...new FormData(form)].map(([key, v]) => [key, String(v).trim()]));
  FW.form = (d, text, save, ...fields) => {
    const form = el('form', { class: 'stack', id: 'editor-' + ++seq }, fields);
    const primary = el('button', { class: 'btn primary', type: 'submit', form: form.id }, text);
    form.addEventListener('invalid', event => {
      for (let node = event.target.parentElement; node && node !== form; node = node.parentElement) {
        if (node.tagName === 'DETAILS') node.open = true;
      }
    }, true);
    form.addEventListener('submit', event => {
      event.preventDefault();
      FW.busy(primary, async () => {
        const result = await save(FW.readForm(form), form);
        if (result === false) return;
        // Finish replacing the old page before its controls become interactive again.
        if (result?.refresh !== false) await FW.refresh();
        if (!d.dialog.open) return;
        d.close();
        await result?.afterClose?.();
      });
    });
    d.body.replaceChildren(form);
    // What a person typed is not lost by Escape or a click past the window. The fields are remembered at the first touch:
    // some of them are filled after the window opens.
    const now = () => JSON.stringify([...new FormData(form)].map(([key, value]) => [key, value.name ?? value]));
    let opened = null;
    for (const touch of ['pointerdown', 'keydown', 'paste', 'drop']) form.addEventListener(touch, () => { opened ??= now(); }, true);
    FW.unsaved(d, () => opened !== null && now() !== opened);
    d.foot.replaceChildren(btn('Скасувати', d.close), primary);
    return form;
  };
  // «Перевірити» without a chosen video measures the newest one on the screen, whichever brand it belongs to.
  FW.checkNewest = async () => {
    // The canvas can be interactive before the initial list arrives.
    if (!Array.isArray(FW.data.variants)) {
      const brand = FW.brand, route = FW.route;
      await FW.load('variants');
      if (brand !== FW.brand || route !== FW.route) return;
    }
    const v = (FW.data.variants || []).find(x => FW.inBrand(x.brand_id) && x.has_video);
    if (!v) return FW.toast('Ще немає змонтованого відео', 'warn');
    return FW.act('studio/qc-check', { variant_id: v.id, brand_id: v.brand_id }, 'Перевірено: ' + FW.videoName(v));
  };
  FW.withBrand = async fn => {
    await FW.load('brands');
    if (FW.data.brands.length) return fn();
    FW.toast('Спершу додайте бренд', 'warn');
    return FW.showPlace('brand');
  };
})();
