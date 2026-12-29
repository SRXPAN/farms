'use strict';
// The data of a drawn explanation. An author fills words and numbers, the core checks every one of them
// against the text and the sources, and the renderer draws it. There is no free drawing here.
(() => {
  const { el, box } = FW;
  const KINDS = { title: 'Думка', fact: 'Картка факту', number: 'Велике число', compare: 'Порівняння двох', bars: 'Діаграма', timeline: 'Події за часом',
    quote: 'Цитата', object: 'Предмет', route: 'Маршрут' };
  const SHAPES = { bus: 'Автобус', car: 'Авто', house: 'Будинок', person: 'Людина', phone: 'Телефон', book: 'Книга', clock: 'Годинник', coin: 'Монета',
    tree: 'Дерево', bridge: 'Міст', document: 'Документ', bulb: 'Лампа', lever: 'Важіль', drop: 'Промінь у краплі' };
  const TINTS = { blue: 'Синій', teal: 'Бірюзовий', green: 'Зелений', amber: 'Бурштиновий', red: 'Червоний', violet: 'Фіолетовий' };
  const ROWS = { compare: [2, 2], bars: [2, 6], timeline: [2, 5], route: [2, 5] };
  const VALUE = { timeline: 'Час', route: 'Час, якщо є' };
  const pairs = map => Object.entries(map);

  FW.GRAPHICS = KINDS;
  // graphic is changed in place; changed() runs after every edit.
  FW.stageGraphic = (graphic, changed) => {
    const g = graphic, host = box('stack sg-graphic');
    const text = (key, label, maxlength, placeholder = '') => FW.field(label, FW.input(null, g[key] || '', { maxlength, placeholder, 'data-key': key,
      oninput: e => { g[key] = e.target.value; changed(); } }));
    const choose = (key, label, map) => FW.field(label, FW.select(null, pairs(map), g[key], { 'data-key': key, onchange: e => { g[key] = e.target.value; changed(); } }));
    const add = () => { g.items.push({ label: '', value: '' }); draw(); host.querySelectorAll('.sg-item')[g.items.length - 1]?.querySelector('input')?.focus(); changed(); };

    function items() {
      const [low, high] = ROWS[g.kind], value = VALUE[g.kind] || 'Число';
      g.items ||= [];
      while (g.items.length < low) g.items.push({ label: '', value: '' });
      g.items.length = Math.min(g.items.length, high);
      return box('sg-items', g.items.map((item, n) => box('sg-item',
        FW.input(null, item.label, { maxlength: 28, placeholder: 'Назва', 'aria-label': 'Назва ' + (n + 1), oninput: e => { item.label = e.target.value; changed(); } }),
        FW.input(null, item.value || '', { maxlength: 18, placeholder: value, 'aria-label': value + ' ' + (n + 1), oninput: e => { item.value = e.target.value; changed(); } }),
        el('label', { class: 'check', title: 'Виділити стрілкою або кольором' }, FW.input(null, 'yes', { type: 'checkbox', checked: Boolean(item.mark), 'aria-label': 'Виділити ' + (n + 1),
          onchange: e => { item.mark = e.target.checked; changed(); } }), 'Виділити'),
        g.items.length > low && FW.ib('Прибрати', 'close', () => { g.items.splice(n, 1); draw(); changed(); }, 'small'))),
      g.items.length < high && FW.btn('Додати рядок', add, 'plus', 'link small'));
    }
    const FIELDS = {
      title: () => [text('text', 'Думка', 140)],
      fact: () => [text('title', 'Заголовок, якщо треба', 60), text('text', 'Факт', 140)],
      number: () => [box('fields', text('value', 'Число', 18, '09:00–12:00'), text('unit', 'Одиниця', 24)), text('text', 'Пояснення', 140)],
      quote: () => [text('text', 'Точні слова', 140), text('from', 'Хто це сказав', 48)],
      object: () => [choose('shape', 'Предмет', SHAPES), text('text', 'Підпис', 60)],
      rows: () => [text('title', 'Заголовок, якщо треба', 60), items()]
    };
    function draw() {
      if (g.kind === 'object') g.shape ||= 'bus';
      host.replaceChildren(FW.field('Що намалювати', FW.select(null, pairs(KINDS), g.kind, { 'data-key': 'kind', onchange: e => {
        const { tint } = g, title = g.title;
        for (const key of Object.keys(g)) delete g[key];
        Object.assign(g, { kind: e.target.value, tint, title });
        draw();
        changed();
      } })), ...(FIELDS[g.kind] || FIELDS.rows)(), choose('tint', 'Колір', { '': 'Авто', ...TINTS }));
    }
    draw();
    return host;
  };
})();
