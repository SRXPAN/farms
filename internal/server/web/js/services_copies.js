'use strict';
// Copies in another place: a copy at once, a trial restore, the storage of restic and the keys of the tracker.
(() => {
  const { el, box, btn, num, small, data: D } = FW;

  // ---------- a trial restore: what is inside of the newest copy ----------
  function trialButton(place, out) {
    return btn('Перевірити відновлення', async () => {
      out.replaceChildren(FW.skeleton(1, 'Відновлюємо копію в окрему папку'));
      try {
        const t = await FW.send('maintenance/copies/try', { place });
        out.replaceChildren(FW.callout('Копія від ' + FW.when(t.at) + ' справна. З неї можна відновитися.', 'ok', 'check'),
          FW.values({ 'Бренди': num(t.brands), 'Теми': num(t.topics), 'Відео': num(t.videos), 'Публікації': num(t.posts), 'Розмір': FW.sys.bytes(t.bytes) }),
          ...(t.gone > 0 ? [FW.callout('Готових відео без файла на цьому ПК: ' + num(t.gone) + '. Копія зберігає базу, а не самі файли відео.', 'warn')] : []),
          small('Програма відкрила копію в окремій папці й прибрала її. Робоча база не змінилася.'));
      } catch (error) {
        out.replaceChildren(FW.callout(FW.errorText(error), 'bad'));
      }
    }, 'refresh');
  }
  // One place may fail while the others have their copy: the reason stays in the window, above the next step.
  const copyNow = (reload, out) => btn('Зробити копію зараз', async () => {
    out.replaceChildren();
    try { await FW.backup(); } catch (error) {
      out.replaceChildren(FW.callout(FW.errorText(error).replace(/^[а-яіїєґ]/, letter => letter.toUpperCase()), 'warn'));
    } finally { await reload(); }
  }, 'download');

  function copies(ctx) {
    const out = el('div', { class: 'stack', 'aria-live': 'polite' });
    const node = FW.section('Чи врятує копія', box('row', copyNow(FW.connections.load, out), ctx.name !== 'backup:sync' && trialButton(ctx.name, out)), out);
    const paint = () => { node.hidden = !ctx.state().on; };
    paint();
    return { node, paint };
  }
  FW.extras['backup:copy'] = FW.extras['backup:sync'] = copies;

  // ---------- restic: the storage and the file with its password ----------
  FW.extras['backup:restic'] = ctx => {
    const common = copies(ctx), trouble = el('div', { class: 'stack', 'aria-live': 'polite' });
    const create = btn('Створити сховище', async () => {
      trouble.replaceChildren();
      try {
        await FW.send('maintenance/copies/restic', { check: ctx.name, values: ctx.typed() }, 'Сховище готове');
        await FW.connections.load();
        await ctx.reload();
      } catch (error) {
        trouble.replaceChildren(FW.callout(FW.errorText(error), 'warn'));
      }
    }, 'plus');
    const secret = FW.section('Пароль сховища',
      el('p', {}, 'Без цього пароля копії не відкрити ніколи, навіть нам. Збережіть його в менеджері паролів або надрукуйте: файл лежить на тому самому комп’ютері, що й база.'),
      box('row', btn('Показати файл із паролем', () => FW.send('maintenance/copies/password', {}, 'Відкрито папку з файлом'), 'folder')));
    const paint = () => {
      common.paint();
      secret.hidden = !ctx.state().on;
      create.hidden = ctx.state().on && ctx.state().kind === 'ok';
    };
    const node = box('stack', box('row', create), trouble, secret, common.node);
    paint();
    return { node, paint };
  };

  // ---------- the schedule ----------
  const every = hours => ({ 6: 'кожні 6 годин', 12: 'кожні 12 годин', 24: 'щодня', 72: 'раз на 3 дні', 168: 'раз на тиждень' })[hours] || 'кожні ' + num(hours) + ' год';
  FW.copyPlan = {
    state() {
      const m = D.maintenance;
      if (!m) return { status: '', text: 'Перевіряємо' };
      if (!FW.backupDue()) return { status: 'OK', text: 'Діє' };
      const failed = Date.parse(D.backupFailed) > Date.parse(m.last_backup || 0);
      return { status: 'WARN', text: failed ? 'Остання копія з помилкою' : 'Давно не було копії' };
    },
    note() {
      const m = D.maintenance;
      return m ? [`Копія ${every(m.backup_every_hours)}`, m.last_backup && 'остання ' + FW.when(m.last_backup)].filter(Boolean).join(' · ') : 'Коли програма зберігає базу';
    },
    body() {
      const m = D.maintenance;
      if (!m) return [];
      const out = el('div', { class: 'stack', 'aria-live': 'polite' });
      return [FW.values({ 'Остання копія': m.last_backup ? FW.when(m.last_backup) : 'ще немає', 'Зберігається': num(m.keep_copies) }),
        box('row', copyNow(() => FW.load('maintenance').then(() => FW.emit('health')), out), trialButton('local', out)), out,
        FW.detail('Перехід на інший комп’ютер', el('p', {}, 'Копія містить бренди, теми, сценарії, розклад і статистику. Готові відео, ключі та входи в канали в неї не потрапляють.'),
          el('p', {}, 'На новому комп’ютері встановіть програму, покладіть файл копії в папку «Бекапи» і відновіть його в «Сховище і служби». Потім введіть ключі заново: захищені ключі відкриває лише ваш обліковий запис Windows на цьому комп’ютері. У канали YouTube і TikTok увійдіть ще раз, Telegram прив’яжіть знову.'))];
    },
    saved: () => FW.load('maintenance').then(() => FW.emit('health'))
  };

  // ---------- the tracker: three different keys made here ----------
  const NAMES = { TRACKER_PULL_TOKEN: 'Ключ читання переходів', TRACKER_SIGNING_SECRET: 'Ключ підпису посилань', TRACKER_POSTBACK_TOKEN: 'Ключ для партнерських мереж' };
  const fresh = () => btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(36)))).replace(/\+/g, '-').replace(/\//g, '_');
  FW.extras.tracker = ctx => {
    const out = el('div', { class: 'stack', 'aria-live': 'polite' });
    const make = btn('Створити ключі', async () => {
      if (ctx.state().on && !await FW.confirm('Створити нові ключі?', 'Поточні ключі діятимуть, доки ви не збережете нові. Нові потрібно спершу додати у Worker, інакше старі посилання й підрахунок зупиняться.', 'Створити')) return;
      const keys = Object.fromEntries(Object.keys(NAMES).map(name => [name, fresh()]));
      for (const [name, value] of Object.entries(keys)) ctx.set(name, value);
      out.replaceChildren(el('p', {}, 'Додайте кожен ключ у Worker: «Settings → Variables and Secrets → Add», тип «Secret». Назва й значення мають збігатися точно. Після закриття цього вікна ключі вже не показуються.'),
        FW.lines(...Object.keys(keys).map(name => FW.line('lock', NAMES[name], name, btn('Назва', () => FW.copy(name), 'copy', 'small'), btn('Ключ', () => FW.copy(keys[name]), 'copy', 'small')))));
    }, 'plus');
    return { node: FW.section('Ключі трекера', el('p', {}, 'Програма створить три різні ключі на цьому комп’ютері. Їх треба один раз додати у ваш Worker.'), box('row', make), out) };
  };
})();
