'use strict';
// The brand of a form. With one brand on screen the form simply says whose it is; for the whole farm
// it asks, and a missing brand is added without leaving the form.
(() => {
  const { el, box, data: D } = FW;
  const NEW = '+new';
  FW.brandTitle = b => [b?.name, b?.market_country].filter(Boolean).join(' · ');

  // { node, id, brand }. fixed: a badge without «Змінити». onChange(brand) runs after every choice.
  FW.brandField = ({ fixed = false, onChange } = {}) => {
    const all = () => D.brands || [];
    let id = (all().find(b => b.id === FW.brand) || all().find(b => b.status === 'ACTIVE') || all()[0])?.id || '';
    const host = box('brand-context');
    const field = { node: host, get id() { return id; }, get brand() { return all().find(b => b.id === id); } };
    const choose = next => {
      if (next === id) return;
      id = next;
      onChange?.(field.brand);
    };

    function context() {
      const hidden = el('input', { type: 'hidden', name: 'brand_id', value: id });
      host.dataset.mode = fixed ? 'badge' : 'line';
      if (fixed) return host.replaceChildren(hidden, FW.brandAvatar(field.brand), el('strong', { class: 'ellipsis' }, FW.brandTitle(field.brand)));
      const change = el('button', { type: 'button', class: 'btn link small', onclick: () => {
        list(true);
      } }, 'Змінити');
      return host.replaceChildren(hidden, el('span', { class: 'ellipsis' }, 'Бренд: ', el('strong', {}, FW.brandTitle(field.brand))), change);
    }
    function list(focus) {
      const options = [...all().map(b => [b.id, b.name + (b.status === 'ACTIVE' ? '' : ' · пауза')]), [NEW, '+ Створити бренд']];
      const select = FW.select('brand_id', options, id, { required: true });
      select.addEventListener('change', () => {
        if (select.value !== NEW) return choose(select.value);
        // The choice goes back at once: a cancelled form leaves everything as it was. The form opens after the
        // list has closed, so the focus returns to this field.
        select.value = id;
        return setTimeout(() => FW.brandForm(async created => {
          await FW.load('brands');
          if (!host.isConnected) return;
          choose(created.id);
          list(true);
        }));
      });
      host.dataset.mode = 'select';
      host.replaceChildren(FW.field('Бренд', select));
      if (!focus) return;
      FW.enhanceSelects?.(host); // the focus belongs to the visible button, not to the select behind it
      select.focus();
    }
    if (FW.brandNow()) context();
    else list();
    return field;
  };
})();
