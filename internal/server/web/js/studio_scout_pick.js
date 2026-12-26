'use strict';
// Selection of the «Кадри» gallery: checkboxes, a Shift range and the bar with the bulk actions.
// The bar stands under the scrolling column, so it never covers a card.
(() => {
  const { el, box, btn } = FW;
  const F = FW.scoutFilter;

  // view keeps the selection between two loads of a topic. run(action, ids) does the work.
  FW.scoutPick = ({ view, cards, run, onChange }) => {
    const { picked } = view;
    let visible = [], working = false;
    const count = el('strong', { role: 'status' });
    const act = (label, glyph, action, style = '') => btn(label, async () => {
      if (working) return;
      working = true;
      try { await run(action, visible.filter(id => picked.has(id))); }
      finally { working = false; }
    }, glyph, ('small ' + style).trim());
    const clear = () => {
      const inside = host.contains(document.activeElement), last = cards.get(view.anchor);
      picked.clear();
      paint();
      if (inside) last?.focus();
    };
    const host = el('div', { class: 'u2-pick-bar', role: 'toolbar', hidden: true, 'aria-label': 'Дії з вибраними кадрами' }, count,
      act('У брак', 'close', 'reject'), act('Прийняти', 'check', 'accept'), act('Видалити', 'trash', 'delete', 'danger'),
      btn('Скасувати', clear, null, 'small ghost', { title: 'Зняти вибір · Escape' }));
    const paint = () => {
      for (const [id, card] of cards) card.setPicked(picked.has(id));
      count.textContent = 'Вибрано: ' + picked.size;
      host.hidden = picked.size === 0;
      onChange?.();
    };
    return {
      host, clear,
      get none() { return visible.length === 0; },
      get complete() { return visible.length > 0 && picked.size === visible.length; },
      set(id, on, shift) {
        for (const each of shift ? F.range(visible, view.anchor, id) : [id]) picked[on ? 'add' : 'delete'](each);
        view.anchor = id;
        paint();
      },
      all() {
        visible.forEach(id => picked.add(id));
        paint();
      },
      // What the filter hides leaves the selection too: a bulk action touches only what is on screen.
      keep(ids) {
        visible = ids;
        const shown = new Set(ids);
        for (const id of picked) if (!shown.has(id)) picked.delete(id);
        paint();
      }
    };
  };
})();
