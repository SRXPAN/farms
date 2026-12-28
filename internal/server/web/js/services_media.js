'use strict';
// A trial search in the window of a source: the owner sees the origin, the author and the terms before the farm uses it.
(() => {
  const { el, box, btn, small } = FW, C = FW.connections;
  const HINT = { research: 'наприклад, Київська Русь', 'stocks:commons': 'англійською, наприклад river fog' };

  const outside = (href, text) => el('a', { href, target: '_blank', rel: 'noopener noreferrer' }, text);
  const result = item => box('line', FW.icon('film', 16), box('grow', outside(item.page, item.title || 'Без назви'),
    small([item.author && 'Автор: ' + item.author, item.seconds && FW.num(Math.round(item.seconds)) + ' с'].filter(Boolean).join(' · ')),
    item.terms ? outside(item.terms, item.licence) : small(item.licence)));

  function search(ctx) {
    const query = FW.input('trial', '', { type: 'search', placeholder: HINT[ctx.name] || 'наприклад, ранкове місто', 'aria-label': 'Що шукати', maxlength: 100 });
    const out = el('div', { class: 'stack', 'aria-live': 'polite' });
    const go = btn('Шукати', async () => {
      if (query.value.trim().length < 2) { query.focus(); return; }
      out.replaceChildren(FW.skeleton(2));
      try {
        const reply = await FW.send('integrations/search', { check: ctx.name, query: query.value, values: ctx.typed() });
        out.replaceChildren(...(reply.items.length ? [FW.lines(...reply.items.map(result))] : [el('p', {}, 'Нічого не знайдено. Спробуйте інші слова.')]), small(reply.detail));
      } catch (error) {
        const kind = error.reply?.kind;
        out.replaceChildren(FW.callout(FW.errorText(error), kind === 'bad_key' || kind === 'permission' ? 'bad' : 'warn'), ...(kind === 'limit' ? [el('p', {}, C.next(kind))] : []));
      }
    }, 'search');
    query.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); go.click(); } });
    const node = FW.section('Спробувати пошук', box('int-find', query, go), out);
    node.classList.add('int-trial');
    return { node };
  }
  for (const name of ['stocks:pexels', 'stocks:pixabay', 'stocks:commons', 'research']) FW.extras[name] = search;
})();
