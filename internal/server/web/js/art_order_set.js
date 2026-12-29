'use strict';
// The second half of an order: what the cloud does now, how every drawing fits, what to draw again and where the set goes.
(() => {
  const { el, box, btn, row, small } = FW, O = FW.artOrders;

  O.spent = ctx => {
    const o = ctx.order;
    if (!o.max_calls && !o.calls.length) return null;
    return FW.detail('Витрати й межі', FW.values({
      'Надіслано запитів': o.used_calls + ' із ' + o.max_calls, 'Зарезервовано': O.usd(o.used_micro) + ' із ' + O.usd(o.max_micro),
      'Погоджено до': o.until && FW.when(o.until), 'Хмара вільна з': o.closed_at && FW.when(o.closed_at), 'Згод': o.consents.length || '' }),
    small('Це найбільша можлива сума за ціною fal.ai. Скільки списано насправді, видно в кабінеті fal.ai.'),
    FW.link('https://fal.ai/dashboard/usage-billing', 'Відкрити витрати fal.ai'));
  };

  O.progress = ctx => {
    const o = ctx.order, now = o.calls.filter(c => o.state === 'TRIAL' ? c.part === 'trial' : c.part !== 'trial');
    const over = now.filter(c => ['DONE', 'FAILED', 'LOST', 'CANCELED'].includes(c.state)).length;
    const text = { STOP: 'Зупиняємо й чекаємо підтвердження від fal.ai', CHECK: 'Складаємо шари на цьому комп’ютері' }[o.state] || 'Готово ' + over + ' із ' + now.length;
    const stop = btn('Зупинити', ctx.attempt(async () => {
      if (await FW.confirm('Зупинити малювання?', 'Готові малюнки залишаться. Запити, які вже виконуються, fal.ai може встигнути порахувати.', 'Зупинити')) await ctx.act('stop');
    }), 'close', 'ghost');
    return [row(el('strong', { 'aria-live': 'polite' }, text), ['TRIAL', 'BATCH'].includes(o.state) && stop),
      el('progress', { max: now.length || 1, value: over, 'aria-label': 'Прогрес' }), small('Вікно можна закрити. Робота триває, доки відкрита програма, і продовжиться після перезапуску.'),
      o.state !== 'TRIAL' && box('art-choice', now.map(c => box('art-card', c.state === 'DONE' ? O.image(o, c.sha256, name(o, c.part)) : O.placeholder(c), el('span', {}, name(o, c.part)))))].filter(Boolean);
  };
  const name = (o, part) => o.parts.find(p => p.name === part)?.label || 'Варіант';

  // The newest usable drawing of every part, in the order of the list. The core decides the same way for the pack.
  const latest = o => o.parts.map(p => {
    const calls = o.calls.filter(c => c.part === p.name);
    return { part: p, call: calls.findLast(c => c.state === 'DONE' && c.fit !== 'bad') || calls.at(-1) };
  }).filter(x => x.call);

  O.review = ctx => {
    const o = ctx.order, all = latest(o), again = new Set(), stamp = '?v=' + encodeURIComponent(o.neck_y + o.calls.map(c => c.fit).join(''));
    const look = part => '/media/art-order/' + o.id + '/look_' + part + '.jpg' + stamp;
    const redraw = box('stack');
    const offer = () => redraw.replaceChildren(...(again.size ? [O.consent(ctx, () => ({ stage: 'batch', parts: [...again], outfits: o.outfits }), 'Перемалювати · ' + again.size)] : []));
    const cards = all.map(({ part, call }) => {
      const good = call.fit === 'ok', drop = call.fit === 'drop';
      const mark = FW.pill(good ? 'Підходить' : drop ? 'Не беремо' : call.state === 'DONE' ? (call.fit ? 'Брак' : 'Не перевірено') : O.state(call), good ? 'ok' : 'warn');
      const pick = FW.check(part.name, 'Перемалювати', false);
      pick.querySelector('input').onchange = e => { if (e.target.checked) again.add(part.name); else again.delete(part.name); offer(); };
      return el('article', { class: 'art-card', 'data-part': part.name }, good ? el('img', { src: look(part.name), alt: part.label, decoding: 'async' })
        : call.state === 'DONE' ? O.image(o, call.sha256, part.label) : O.placeholder(call), el('strong', {}, part.label), mark, call.reason && small(call.reason), pick,
      (good || drop) && !part.must && btn(drop ? 'Повернути' : 'Не брати', ctx.attempt(() => ctx.act('drop', { call: call.id, drop: !drop })), null, 'ghost small'));
    });
    const neck = FW.input('neck', '', { type: 'range', min: 120, max: 700, 'aria-label': 'Лінія шиї' });
    neck.value = o.neck || o.neck_y || 400; // after the limits, or the browser cuts it to 100
    const line = el('i', { class: 'art-neck' }), place = () => { line.style.top = Number(neck.value) / 7.6 + '%'; };
    neck.oninput = place;
    place();
    const w = O.wishes(ctx, false), rest = o.parts.some(p => !all.some(x => x.part === p)) || o.outfits.length < 3;
    const save = FW.primary(o.edition ? 'Додати нову версію' : 'Додати в бібліотеку', ctx.attempt(async () => {
      const got = await FW.send('studio/art/orders/' + o.id + '/library');
      ctx.library(got.key);
    }));
    FW.off(save, o.lack || (o.state !== 'REVIEW' ? 'Спершу завершіть малювання' : ''));
    const redo = (o.note || o.state === 'STOPPED') && btn('Скласти ще раз', ctx.attempt(() => ctx.act('neck', { neck: o.neck || 0 })), 'refresh', 'tonal');
    return [
      o.state === 'DONE' ? FW.callout('Набір у бібліотеці. Права на нього схвалюють там', 'ok', 'check') : null,
      small('Перегляньте обличчя, жести й одяг. Програма вже перевірила розміри, краї та збіг шарів, але схожість оцінюєте ви.'),
      box('art-choice', cards), redraw, o.lack && FW.callout(o.lack, 'warn'),
      row(o.state === 'DONE' ? btn('Відкрити в бібліотеці', () => ctx.library(o.edition), null, 'primary') : save, redo),
      rest && FW.detail('Домалювати ще', w.node, O.consent(ctx, w.wish, 'Нові малюнки')),
      o.neck_y > 0 && FW.detail('Лінія між головою й тілом', box('art-line', el('img', { src: look('base'), alt: 'Персонаж' }), line), neck,
        row(btn('Скласти з цією лінією', ctx.attempt(() => ctx.act('neck', { neck: Number(neck.value) })), null, 'tonal'), btn('Знайти автоматично', ctx.attempt(() => ctx.act('neck', { neck: 0 })), null, 'ghost'))),
      btn('Видалити замовлення', ctx.attempt(async () => {
        if (!await FW.confirm('Видалити замовлення?', 'Чернетки зникнуть. Набори, вже додані в бібліотеку, залишаться.', 'Видалити', true)) return;
        await FW.send('studio/art/orders/' + o.id, {}, 'Замовлення видалено', 'DELETE');
        await ctx.reload('');
      }), null, 'ghost')
    ].filter(Boolean);
  };
})();
