'use strict';
// The window of Telegram: the wizard until a person is linked, then the test, the events, the daily report and the people.
// The core answers with the whole state after every change, the window keeps nothing of its own.
(() => {
  const { el, box, btn, small } = FW, C = FW.connections;
  const EVENTS = { videos: 'Готові відео', posts: 'Публікації', failures: 'Збої створення', autopilot: 'Автопілот' };
  const ZONES = { 'Europe/Kyiv': 'Київ', 'Europe/Warsaw': 'Варшава', 'Europe/Berlin': 'Берлін', 'Europe/Madrid': 'Мадрид', 'Europe/London': 'Лондон', 'Europe/Lisbon': 'Лісабон', 'Europe/Istanbul': 'Стамбул',
    'Asia/Tbilisi': 'Тбілісі', 'Asia/Dubai': 'Дубай', 'Asia/Kolkata': 'Делі', 'Asia/Singapore': 'Сингапур', 'Asia/Tokyo': 'Токіо', 'Australia/Sydney': 'Сідней',
    'America/New_York': 'Нью-Йорк', 'America/Toronto': 'Торонто', 'America/Chicago': 'Чикаго', 'America/Denver': 'Денвер', 'America/Los_Angeles': 'Лос-Анджелес', 'America/Sao_Paulo': 'Сан-Паулу', UTC: 'UTC' };
  const WORDS = { '/status': 'стан ферми', '/devices': 'телефони', '/topics': 'теми', '/stats': 'цифри', '/digest': 'звіт за добу', '/generate': 'створити відео', '/approve': 'схвалити', '/reject': 'відхилити',
    '/publish': 'опублікувати заплановане', '/autopilot': 'увімкнути або вимкнути автопілот', '/reset': 'зняти паузу з каналу', '/backup': 'резервна копія', '/cleanup': 'прибрати старі файли' };
  const when = value => FW.date(value, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' });

  async function open(title, ready = () => {}) {
    const panel = FW.drawer(title, 'module-detail connection telegram');
    ready(panel);
    let view = null, mode = null, screen = '', timer = 0;
    const live = () => panel.dialog.open;

    // ---------- talking to the core ----------
    const show = next => { view = next; if (live()) draw(); };
    const cards = () => C.load().catch(() => {}); // the card on the page repeats the state
    const ask = async (path, body, words) => { show(await FW.send('telegram/' + path, body, words)); cards(); };
    const load = async () => show(await FW.get('telegram'));
    const save = async values => {
      try { await FW.send('integrations', { check: 'telegram', values }, 'Збережено'); } finally { await load(); }
      cards();
    };
    const go = next => { mode = next; draw(); };
    const cancel = () => { mode = null; return ask('link/cancel', {}); };
    const acts = link => ({ cancel, renew: () => ask('link/renew', { id: link.id }),
      confirm: async role => { mode = null; await ask('link/confirm', { id: link.id, role }, link.guest ? 'Людину додано' : 'Підключено'); } });
    const submit = async token => {
      const had = view.connection.on, next = await FW.send('telegram/link', { token });
      if (!live()) return;
      if (!next.link) mode = null;
      show(next);
      if (!next.link && had) FW.toast('Ключ замінено');
      cards();
    };

    // ---------- the parts of a connected bot ----------
    const test = () => {
      const t = view.test, send = btn(t ? 'Надіслати ще раз' : 'Надіслати тест', async () => {
        try { await FW.send('maintenance/telegram/test', {}, r => r.message); } finally { await load(); cards(); }
      }, 'send', t ? 'small' : 'tonal');
      const answer = (text, received, style) => btn(text, () => ask('received', { received }), null, style);
      return FW.section('Перевірка', !t ? el('p', {}, 'Надішліть повідомлення і переконайтеся, що телефон його показав.')
        : box('stack', el('p', {}, 'Telegram прийняв повідомлення ' + when(t.at) + '.'),
          t.received === null ? box('split', el('strong', {}, 'Ви його отримали?'), FW.row(answer('Так, отримав', true, 'small tonal'), answer('Ні', false, 'small')))
            : t.received ? FW.row(FW.badge('OK', 'Ви підтвердили отримання'))
              : FW.callout('Знайдіть чат із ботом ' + (view.connection.account || '') + ' і перевірте, чи не вимкнено в ньому сповіщення. Можливо, у Telegram відкрито інший акаунт: тоді прив’яжіть його кнопкою «Змінити акаунт».', 'warn')),
        FW.row(send));
    };
    const events = () => {
      const how = FW.select('quiet', [['false', 'Усі одразу'], ['true', 'Лише важливі']], String(view.quiet), { id: 'tg-quiet' });
      how.addEventListener('change', () => save({ TELEGRAM_QUIET_MODE: how.value }).catch(oops));
      const kinds = Object.entries(EVENTS).map(([key, name]) => box('split', el('span', {}, name),
        FW.switcher(name, !view.muted.includes(key), on => save({ TELEGRAM_MUTED_EVENTS: Object.keys(EVENTS).filter(k => k === key ? !on : view.muted.includes(k)).join(',') }).then(() => false))));
      return FW.section('Сповіщення', FW.field('Коли надсилати', how), !view.quiet && box('tg-events', kinds),
        small('Важливе надходить завжди: мало місця, пауза каналу, помилка публікації, брак якості, телефон, бекап і ліміт витрат.'));
    };
    const report = () => {
      const d = view.digest, own = Intl.DateTimeFormat().resolvedOptions().timeZone;
      const hour = FW.select('hour', Array.from({ length: 24 }, (_, h) => [String(h), String(h).padStart(2, '0') + ':00']), String(d.hour));
      const zone = FW.select('zone', [['', 'Час цього комп’ютера · ' + own], ...Object.entries(ZONES), ...(d.zone && !ZONES[d.zone] ? [[d.zone, d.zone]] : [])], d.zone);
      hour.addEventListener('change', () => save({ TELEGRAM_DIGEST_HOUR: hour.value }).catch(oops));
      zone.addEventListener('change', () => save({ TELEGRAM_DIGEST_TZ: zone.value }).catch(oops));
      const last = d.last && ({ sent: 'Останній звіт надіслано ' + when(d.last.at) + '.', unsure: 'Telegram не підтвердив звіт за ' + d.last.day.split('-').reverse().join('.') + '. Щоб не надсилати двічі, програма його не повторює.', failed: 'Звіт ще не надіслано, програма повторює спробу.' })[d.last.state];
      return FW.section(box('split', el('h3', {}, 'Щоденний звіт'), FW.switcher('Щоденний звіт', d.enabled, on => save({ TELEGRAM_DIGEST_ENABLED: String(on) }).then(() => false))),
        d.enabled && FW.fields(FW.field('Година', hour), FW.field('Часовий пояс', zone)),
        d.next && el('p', {}, 'Наступний: ' + when(d.next) + ' за часом цього комп’ютера.'), last && small(last),
        FW.row(btn('Надіслати звіт зараз', () => FW.send('telegram/digest', {}, r => r.message).finally(load), null, 'small')));
    };
    const people = () => {
      const change = async (p, role) => {
        const name = p.name || 'номер ' + p.id;
        if (role === 'control' && !await FW.confirm('Дозволити керування?', name + ' зможе з Telegram схвалювати, публікувати, запускати автопілот і прибирати файли. Кожну дію треба підтвердити кнопкою в чаті.', 'Дозволити')) return void draw(true);
        await ask('people', { id: p.id, role }, role ? 'Дозвіл змінено' : 'Команди вимкнено');
      };
      const line = p => {
        const role = FW.select('role-' + p.id, [...(p.owner ? [['', 'Лише сповіщення']] : []), ['view', 'Перегляд'], ['control', 'Керування']], p.role, { 'aria-label': 'Дозвіл · ' + (p.name || p.id) });
        role.addEventListener('change', () => change(p, role.value).catch(oops));
        return FW.line('user', p.name || 'Номер ' + p.id, p.owner ? 'Отримує сповіщення' : 'Лише команди', role, !p.owner && FW.ib('Забрати доступ', 'close', () => change(p, ''), 'small'));
      };
      const list = names => el('ul', { class: 'tg-commands' }, names.map(name => el('li', {}, el('code', {}, name), ' ' + (WORDS[name] || ''))));
      const group = FW.input('chat', '', { placeholder: '-1001234567890', inputmode: 'text', autocomplete: 'off', 'aria-label': 'Номер групи' });
      return FW.section(box('split', el('h3', {}, 'Люди й команди'), btn('Додати людину', () => ask('link', { guest: true }), 'plus', 'small')),
        view.people_error && FW.callout(view.people_error, 'bad'),
        view.people_error && FW.row(btn('Очистити список', () => ask('people', { reset: true }, 'Список очищено'), null, 'small')),
        view.chat === 'group' && el('p', {}, 'Сповіщення отримує група. Команди виконуються лише для людей зі списку, решта учасників не може нічого.'),
        view.people.length > 0 && FW.lines(view.people.map(line)),
        FW.detail('Доступні команди', el('strong', {}, 'Перегляд'), list(view.commands.view), el('strong', {}, 'Керування, з підтвердженням'), list(view.commands.control)),
        FW.detail('Надсилати в групу', el('p', {}, 'Додайте бота до групи та впишіть її номер, він починається з мінуса. Сповіщення бачитимуть усі учасники.'),
          FW.row(group, btn('Перевірити й зберегти', () => save({ TELEGRAM_CHAT_ID: group.value.trim() }), null, 'small'))));
    };
    const computer = () => FW.section('Коли потрібен комп’ютер', el('p', {}, 'Сповіщення, звіт і команди працюють, доки комп’ютер увімкнено, програма запущена і є інтернет. Якщо в годину звіту комп’ютер був вимкнений, звіт надійде після запуску того самого дня.'),
      small('Тижневий звіт AP9 налаштовується для кожного бренду окремо в «Мій тиждень». Посилання зі звіту відкривається лише на цьому ПК (локальна адреса), сервер не відкривається в мережу.'),
      small('Команди, надіслані вимкненому комп’ютеру, Telegram зберігає до доби. Зміни після запуску знову попросять підтвердження.'));
    const farewell = 'Ключ зникне з цього комп’ютера, повідомлення й команди припиняться. Сам бот лишиться в Telegram: видалити його можна в @BotFather командою /deletebot.';
    const disconnect = async () => {
      if (!await FW.confirm('Від’єднати Telegram?', farewell, 'Від’єднати', true)) return;
      const reply = await FW.send('integrations/disconnect', { check: 'telegram' }, 'Від’єднано');
      C.accept(reply);
      mode = null;
      await load();
    };
    const check = async () => {
      const reply = await FW.send('integrations/check', { check: 'telegram' });
      C.accept(reply);
      await load();
      const state = C.stateOf('telegram', reply.connection);
      FW.toast(reply.connection.kind === 'ok' ? 'Підключення працює' : state.text, FW.tone(state.status));
    };

    // ---------- the screen ----------
    const summary = () => {
      const c = view.connection, s = C.stateOf('telegram', c), trouble = !['', 'off', 'waiting'].includes(view.state.kind) && view.state.text;
      return [FW.row(FW.badge(trouble && s.status === 'OK' ? 'WARN' : s.status, trouble && s.status === 'OK' ? 'Потрібна увага' : s.text), c.account && el('strong', {}, c.account)),
        c.on && trouble && FW.callout(trouble, 'warn'), c.on && !trouble && c.kind && c.kind !== 'ok' && FW.callout(c.detail, 'warn'),
        view.fixed && small('Ключ або чат задає змінна середовища Windows, тому змінити їх тут не можна.')].filter(Boolean);
    };
    const main = () => ({ body: [...summary(), !view.fixed && FW.row(btn('Замінити ключ', () => go('replace'), null, 'small'), btn('Змінити акаунт', () => ask('link', {}), null, 'small')), test(), events(), report(), people(), computer(), FW.detail('Про сервіс', FW.integrationsForm.facts(C.info('telegram')))],
      foot: [btn('Від’єднати', disconnect, null, 'ghost danger int-off'), btn('Перевірити', check, 'refresh')] });
    const first = () => {
      const s = FW.telegramLink.start({ go });
      return { ...s, body: [...summary(), ...s.body, FW.integrationsForm.facts(C.info('telegram'))] };
    };
    const oops = error => { FW.toast(FW.errorText(error), 'bad'); if (live()) draw(true); };

    // The same data leaves the screen alone: the focus, an open list and a typed key stay where they are.
    function draw(force = false) {
      const link = view.link, mark = JSON.stringify(link ? [link] : mode ? [mode] : { ...view, link: null });
      if (!force && mark === screen) return;
      const same = screen && !link && !mode && screen.startsWith('{');
      screen = mark;
      const held = same && document.activeElement?.closest('.telegram') && (document.activeElement.getAttribute('aria-label') || document.activeElement.textContent);
      const opened = same ? [...panel.body.querySelectorAll('details[open] > summary')].map(s => s.textContent) : [], top = panel.body.scrollTop;
      const next = link ? FW.telegramLink.link(link, acts(link)) : mode ? FW.telegramLink.key({ mode, view, go, submit }) : view.connection.on ? main() : first();
      panel.body.replaceChildren(...next.body.filter(Boolean));
      panel.foot.replaceChildren(...next.foot.filter(Boolean));
      panel.foot.hidden = !next.foot.length;
      for (const s of panel.body.querySelectorAll('details > summary')) if (opened.includes(s.textContent)) s.parentElement.open = true;
      panel.body.scrollTop = same ? top : 0;
      if (next.focus) next.focus.focus();
      else if (held) [...panel.dialog.querySelectorAll('button, input, summary')].find(n => (n.getAttribute('aria-label') || n.textContent) === held)?.focus({ preventScroll: true });
    }

    // The phone answers at its own pace, so an open window asks again. A closed one asks nothing.
    const watch = async () => {
      if (!live()) return;
      if (!document.hidden && !panel.dialog.querySelector('[aria-busy], [aria-expanded=true]')) {
        const fresh = await FW.get('telegram').catch(() => null);
        if (fresh && live() && !panel.dialog.querySelector('[aria-busy], [aria-expanded=true]')) {
          if (view.link && !fresh.link && !fresh.connection.on) FW.toast('Програму перезапущено, створіть нове посилання', 'warn');
          show(fresh);
        }
      }
      timer = setTimeout(watch, view.link ? 1500 : 4000);
    };
    panel.cleanup(() => { clearTimeout(timer); C.load().catch(() => {}); });
    panel.body.append(FW.skeleton(3));
    try {
      await load();
      timer = setTimeout(watch, 1500);
    } catch (error) {
      if (live()) panel.body.replaceChildren(FW.failure(error, () => { panel.close(); open(title, ready); }));
    }
    return panel;
  }

  FW.telegram = { open };
})();
