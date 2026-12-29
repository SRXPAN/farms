'use strict';
// A new host from a cloud model: reference, trial drawings, choice, estimate and consent, the set, the library.
// The core keeps the order, so this window only shows its state. Nothing is sent before a consent with its price.
(() => {
  const { el, box, btn, row, small } = FW;
  const STEPS = ['Референс', 'Пробні варіанти', 'Вибір', 'Оцінка й згода', 'Партія', 'Бібліотека'];
  const WORKS = ['TRIAL', 'BATCH', 'CHECK', 'STOP'];
  const API = 'studio/art/orders';
  const O = FW.artOrders = {};
  O.usd = micro => (micro / 1e6).toLocaleString('uk-UA', { style: 'currency', currency: 'USD', maximumFractionDigits: 3 });
  O.image = (order, sha, alt) => el('img', { src: '/media/art-order/' + order.id + '/' + sha + '.png', alt, decoding: 'async' });
  O.working = order => WORKS.includes(order.state);
  O.trials = order => order.calls.filter(c => c.part === 'trial');

  const stepOf = o => {
    if (!o) return 0;
    const drawn = o.calls.some(c => c.part !== 'trial');
    switch (o.state) {
      case 'DRAFT': return 0;
      case 'TRIAL': return 1;
      case 'BATCH': case 'CHECK': return 4;
      case 'REVIEW': case 'DONE': return 5;
      default: return drawn ? 5 : o.base ? 3 : O.trials(o).length ? 2 : 0;
    }
  };
  const steps = now => el('ol', { class: 'cr-steps fr-steps art-steps', 'aria-label': 'Кроки' }, STEPS.map((name, i) =>
    el('li', { 'data-state': i === now ? 'now' : i < now ? 'done' : 'next', 'aria-current': i === now ? 'step' : null }, el('span', {}, i < now ? FW.icon('check', 14) : i + 1), name)));

  // The only button that spends. It repeats the numbers of the core, which refuses any other.
  O.consent = (ctx, wish, title) => {
    const place = box('stack art-consent');
    const count = btn('Порахувати вартість', async () => {
      const body = wish();
      if (!body) return;
      const q = await FW.send(API + '/' + ctx.order.id + '/quote', body), refs = ctx.order.refs.length;
      const rights = body.stage === 'trial' && refs ? FW.check('rights', 'Маю права на додані зображення й дозволяю передати їх fal.ai', false) : null;
      const go = FW.primary('Намалювати · до ' + O.usd(q.most_micro), ctx.attempt(async () => {
        if (rights && !rights.querySelector('input').checked) throw Error('Підтвердьте права на зображення');
        await ctx.act('agree', { ...body, calls: q.calls, micro: q.most_micro, rights: Boolean(rights) });
      }));
      place.replaceChildren(FW.section(title, FW.values({
        'Орієнтовно': O.usd(q.likely_micro), 'Не більше': O.usd(q.most_micro) + ' за сьогоднішньою ціною fal.ai',
        'Запитів': 'до ' + q.calls + (q.spare ? ', з них ' + q.spare + ' запасних для браку' : ''), 'Час': 'до ' + q.minutes + ' хвилин',
        'Куди': 'fal.ai, модель FLUX.2 klein 4B', 'Що передаємо': body.stage === 'trial' ? 'Опис' + (refs ? ' і зображень: ' + refs : '') : 'Вибраний малюнок і завдання до нього' })),
      small('Програма не надішле більше запитів, ніж погоджено, навіть після перезапуску. Втрачений запит теж рахується. Остаточну суму показує кабінет fal.ai, він списує її з поповненого балансу. Програма просить fal.ai видалити файли за добу.'),
      rights || '', row(go, btn('Змінити', () => place.replaceChildren(count), null, 'ghost')));
      go.focus();
    }, null, 'tonal');
    place.append(count);
    count.addEventListener('click', () => ctx.note());
    return place;
  };

  // ---------- 1. reference ----------
  function reference(ctx) {
    const o = ctx.order, busy = !ctx.connected;
    const name = FW.input('name', o?.name || '', { maxlength: 40, placeholder: 'Наприклад, Дракон Іскра', required: true });
    const look = FW.area('look', o?.look || '', 3, { maxlength: 500, placeholder: 'Хто це, колір, особливі риси, настрій. Англійською модель розуміє точніше.' });
    if (!o) {
      const kept = ctx.typed ||= { name: '', look: '' }; // a key can be connected in the middle of typing
      for (const input of [name, look]) { input.value = kept[input.name]; input.oninput = () => { kept[input.name] = input.value; }; }
    }
    const refs = o?.refs || [], count = FW.select(null, [1, 2, 3, 4, 5, 6].map(n => [n, n]), 4);
    const save = async (keep = refs) => {
      const body = { brand_id: ctx.brand, name: name.value, look: look.value, refs: keep };
      ctx.show(o ? await FW.send(API + '/' + o.id, body, null, 'PUT') : await FW.send(API, body), false);
      return ctx.order;
    };
    const file = FW.input('reference', '', { type: 'file', accept: 'image/png,image/jpeg', hidden: true });
    const add = btn('Додати зображення', () => file.click(), 'plus', 'tonal');
    FW.off(add, refs.length >= 3 ? 'Не більше трьох зображень' : '');
    file.onchange = ctx.attempt(async () => {
      const picked = file.files[0];
      if (!picked) return;
      file.value = '';
      add.disabled = true;
      try {
        const order = await save();
        const res = await fetch('/api/' + API + '/' + order.id + '/reference', { method: 'POST', headers: { 'X-Factory-UI': '1' }, body: picked });
        const reply = await res.json();
        if (!res.ok) throw Error(reply.error);
        ctx.show(reply);
      } finally { add.disabled = false; }
    });
    const pictures = refs.map(sha => box('art-ref', O.image(o, sha, 'Референс'), FW.ib('Прибрати', 'close', ctx.attempt(async () => { await save(refs.filter(r => r !== sha)); ctx.draw(); }))));
    const next = o && !busy ? O.consent(ctx, () => ({ stage: 'trial', count: Number(count.value) }), 'Пробні варіанти')
      : FW.primary('Далі', ctx.attempt(async () => { await save(); ctx.draw(); }), 'right');
    if (o) for (const input of [name, look]) input.onchange = ctx.attempt(async () => { await save(); ctx.draw(); });
    return [
      FW.field('Ім’я персонажа', name), FW.field('Опис', look),
      box('field', el('span', { class: 'ns-label' }, 'Референс, якщо є'), row(pictures, add, file), small('До трьох ваших малюнків PNG або JPG. Програма прибере з копії дані про місце й камеру. Фото людей не додавайте.')),
      o && FW.field('Скільки варіантів', count), next];
  }

  // ---------- 2–3. trials ----------
  const WAIT = { PLANNED: 'Чекає', SENDING: 'Надсилається', SENT: 'Малюється', UNKNOWN: 'Звіряємо з fal.ai' };
  O.state = c => WAIT[c.state] || { DONE: 'Готово', FAILED: 'Не вийшло', LOST: 'Результат невідомий', CANCELED: 'Зупинено' }[c.state];
  O.placeholder = c => box('art-empty', FW.icon({ FAILED: 'alert', LOST: 'alert', CANCELED: 'close' }[c.state] || 'refresh', 22), el('span', {}, O.state(c)), c.reason && small(c.reason));

  function trials(ctx, choose) {
    const o = ctx.order;
    return box('art-choice', O.trials(o).map((c, i) => {
      if (c.state !== 'DONE') return box('art-card', O.placeholder(c));
      const label = 'Варіант ' + (i + 1);
      return el('button', { type: 'button', class: 'art-card', why: !choose && 'Основу вже обрано', 'aria-pressed': String(o.base === c.sha256),
        onclick: ctx.attempt(() => ctx.act('pick', { call: c.id })) }, O.image(o, c.sha256, label), el('span', {}, label));
    }));
  }
  function more(ctx) {
    const count = FW.select(null, [1, 2, 3, 4].map(n => [n, n]), 2);
    return FW.detail('Намалювати ще варіанти', FW.field('Скільки', count), O.consent(ctx, () => ({ stage: 'trial', count: Number(count.value) }), 'Ще варіанти'));
  }

  // ---------- 4. what to draw ----------
  O.wishes = (ctx, start) => {
    const o = ctx.order, made = new Set(o.calls.filter(c => c.state === 'DONE' && c.fit !== 'bad').map(c => c.part));
    const boxes = [], groups = box('art-groups');
    for (const group of [...new Set(o.parts.filter(p => p.group !== 'Одяг').map(p => p.group))]) {
      groups.append(box('stack', el('strong', {}, group), o.parts.filter(p => p.group === group && !made.has(p.name)).map(p => {
        const check = FW.check(p.name, p.label + (p.must ? ' · потрібно' : ''), p.must || start && p.basic), input = check.querySelector('input');
        FW.off(input, p.must ? 'Без цієї частини персонаж не зберегти' : '');
        boxes.push(input);
        return check;
      })));
    }
    const fixed = o.outfits.length, clothes = [0, 1, 2].slice(fixed).map(i => FW.input('outfit', '', { maxlength: 30, placeholder: ['червоний шарф', 'синя куртка', 'білий халат'][i], 'aria-label': 'Одяг ' + (i + 1) }));
    if (clothes.length) groups.append(box('stack', el('strong', {}, 'Одяг'), clothes));
    return { node: groups, wish: () => {
      const outfits = [...o.outfits, ...clothes.map(i => i.value.trim()).filter(Boolean)];
      return { stage: 'batch', parts: [...boxes.filter(b => b.checked).map(b => b.name), ...outfits.slice(fixed).map((_, i) => 'outfit_' + (fixed + i + 1))], outfits };
    } };
  };
  function setUp(ctx) {
    const w = O.wishes(ctx, true);
    return [trials(ctx, true), FW.section('Що намалювати', w.node), O.consent(ctx, w.wish, 'Набір персонажа'), more(ctx)];
  }

  function body(ctx) {
    const o = ctx.order, step = stepOf(o);
    if (step === 0) return reference(ctx);
    if (step === 5) return O.review(ctx);
    if (step === 4) return O.progress(ctx);
    if (step === 3) return setUp(ctx);
    return [trials(ctx, step === 2), o.state === 'TRIAL' ? O.progress(ctx) : null, step === 2 && O.trials(o).some(c => c.state === 'DONE') && small('Натисніть на персонажа, з якого малювати весь набір.'), step === 2 && more(ctx)];
  }

  FW.artOrder = (brand, library) => {
    const d = FW.drawer('Намалювати нового персонажа', 'wide art-library art-order');
    const note = el('div', { role: 'status' }), main = box('stack');
    let seen = '', timer = 0;
    const ctx = { brand, order: null, connected: true, list: [], library: key => { d.close(); library(key); } };
    ctx.note = (text = '', tone = 'bad', error) => note.replaceChildren(...[text && FW.callout(text, tone), error && FW.connections.fixButton(error)].filter(Boolean));
    ctx.attempt = fn => async (...args) => { ctx.note(); try { await fn(...args); } catch (e) { ctx.note(FW.errorText(e), 'bad', e); } };
    ctx.show = (order, paint = true) => { ctx.order = order; seen = JSON.stringify(order); if (paint) ctx.draw(); };
    ctx.act = async (action, values = {}) => ctx.show(await FW.send(API + '/' + ctx.order.id + '/' + action, values));
    ctx.draw = () => {
      if (!d.dialog.open) return;
      const o = ctx.order, top = d.body.scrollTop;
      const pick = ctx.list.length > 0 && FW.select(null, [['', 'Новий персонаж'], ...ctx.list.map(x => [x.id, x.name + ' · ' + FW.date(x.created_at)])], o?.id || '', { 'aria-label': 'Замовлення' });
      if (pick) pick.onchange = ctx.attempt(() => open(pick.value));
      main.replaceChildren(...[row(FW.pill('Експериментально', 'warn'), pick), steps(stepOf(o)),
        !ctx.connected && FW.callout('Для малювання потрібен ключ fal.ai. Готові персонажі працюють без нього', 'warn'),
        !ctx.connected && row(btn('Підключити fal.ai', () => FW.connections.open('art:fal'), 'chain', 'tonal')),
        o?.note && FW.callout(o.note, 'warn'),
        o?.state === 'STOPPED' && FW.callout('Роботу зупинено. fal.ai підтвердив: активних запитів немає', 'ok', 'check'), ...body(ctx).flat(), o && O.spent(ctx)].filter(Boolean));
      d.body.scrollTop = top;
      clearTimeout(timer);
      if (o && O.working(o)) timer = setTimeout(watch, 1500);
    };
    const watch = async () => {
      if (!d.dialog.open || !ctx.order) return;
      try {
        const order = await FW.get(API + '/' + ctx.order.id);
        if (JSON.stringify(order) !== seen) { ctx.show(order); return; }
      } catch (e) { ctx.note(FW.errorText(e)); }
      timer = setTimeout(watch, 2000);
    };
    const open = async id => {
      ctx.note();
      if (id) { ctx.show(await FW.get(API + '/' + id)); return; }
      ctx.order = null;
      ctx.draw();
    };
    ctx.reload = async id => {
      const data = await FW.get(API + '?brand=' + encodeURIComponent(brand));
      ctx.list = data.items;
      ctx.connected = data.connected;
      await open(id ?? data.items.find(x => x.state !== 'DONE')?.id ?? '');
    };
    d.cleanup(() => clearTimeout(timer));
    d.cleanup(FW.on('connection', ctx.attempt(async () => {
      ctx.connected = (await FW.get(API + '?brand=' + encodeURIComponent(brand))).connected;
      ctx.draw();
    })));
    d.body.append(main);
    main.append(FW.skeleton());
    d.foot.append(note, btn('Закрити', d.close));
    ctx.attempt(() => ctx.reload())();
  };
})();
