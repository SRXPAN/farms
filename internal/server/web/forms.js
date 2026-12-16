'use strict';
(() => {
  const { el, box, btn, row } = FW;
  let seq = 0;
  FW.hint = text => {
    const id = 'hint-' + ++seq;
    const toggle = el('button', { type: 'button', class: 'question', 'aria-label': 'Підказка',
      'aria-describedby': id, onclick: e => e.currentTarget.focus() }, '?');
    const tip = el('span', { class: 'tooltip', id, role: 'tooltip' }, text);
    const host = el('span', { class: 'help' }, toggle, tip);
    const align = () => {
      const r = toggle.getBoundingClientRect();
      const bounds = toggle.closest('.drawer-body')?.getBoundingClientRect();
      host.classList.toggle('align-end', r.right > (bounds?.right || window.innerWidth) - 260);
      host.classList.toggle('align-up', r.bottom > (bounds?.bottom || window.innerHeight) - 120);
    };
    toggle.addEventListener('focus', align);
    toggle.addEventListener('mouseenter', align);
    return host;
  };
  FW.input = (name, value = '', attrs = {}) => el('input', { name, value, ...attrs });
  FW.number = (name, value, min = 0, max, attrs = {}) => FW.input(name, value, { type: 'number', required: true, min, max, ...attrs });
  FW.area = (name, value, rows = 3, attrs = {}) => el('textarea', { name, rows, ...attrs }, value || '');
  FW.select = (name, options, value, attrs = {}) => {
    const control = el('select', { name, ...attrs }, options.map(choice => {
      const [id, label] = Array.isArray(choice) ? choice : [choice, FW.label(choice)];
      return el('option', { value: id }, label);
    }));
    if (value != null && Array.from(control.options).some(o => o.value === String(value))) control.value = value;
    return control;
  };
  FW.field = (name, control, hint, note) => {
    if (!control.id) control.id = 'field-' + ++seq;
    return box('field', row(el('label', { for: control.id }, name), hint && FW.hint(hint)), control,
      note && FW.small(note));
  };
  FW.check = (name, label, checked, help) => box('check-field', el('label', { class: 'check' },
    FW.input(name, 'yes', { type: 'checkbox', checked }), label), help && FW.hint(help));
  FW.search = (placeholder, onChange, value = '') => box('search', FW.icon('search', 16),
    FW.input(null, value, { type: 'search', placeholder, 'aria-label': placeholder, oninput: e => onChange(e.target.value) }));
  FW.fields = (...children) => box('fields', children);
  FW.brandSelect = brandID => FW.select('brand_id', FW.data.brands.map(b => [b.id, b.name]), brandID, { required: true });
  FW.brandName = id => FW.data.brands?.find(b => b.id === id)?.name || 'Бренд';
  FW.advanced = (...children) => FW.detail('Розширені налаштування', children);
  FW.readForm = form => Object.fromEntries([...new FormData(form)].map(([key,v]) => [key, String(v).trim()]));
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
        if (await save(FW.readForm(form), form) === false) return;
        d.close();
        FW.refresh();
      });
    });
    d.body.replaceChildren(form);
    d.foot.replaceChildren(btn('Скасувати', d.close), primary);
    return form;
  };
  FW.withBrand = async fn => {
    await FW.load('brands');
    if (!FW.data.brands.length) return FW.brandForm(null, fn);
    return fn();
  };
  FW.create = () => FW.choose('Що створити?', [
    ['film', 'Відео', 'Створіть ролик за темою або з інтерв’ю', FW.newVideo],
    ['bulb', 'Тему', 'Зберіть кадри та ідеї для серії відео', () => FW.topicForm()],
    ['rss', 'Авто-стрічку', 'Стежте за новинами у вашій ніші', FW.feedForm],
    ['channels', 'Канал', 'Виберіть платформу й спосіб публікації', () => FW.accountForm()],
    ['layers', 'Бренд', 'Задайте голос, мову та стиль відео', () => FW.brandForm()]
  ]);
})();
