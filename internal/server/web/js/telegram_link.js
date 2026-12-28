'use strict';
// The way from no bot to a linked person: create or bring a bot, open the one-time link, confirm the account here. Every
// screen returns { body, foot, focus }; the window of telegram.js shows it. The code and its picture never hold the key.
(() => {
  const { el, box, btn, icon, small } = FW;
  const outside = (href, title, style = '') => el('a', { class: 'btn ' + style, href, target: '_blank', rel: 'noopener noreferrer' }, title, icon('external', 16));
  const time = value => FW.date(value, { hour: '2-digit', minute: '2-digit' });
  const step = (title, ...rest) => el('li', {}, el('strong', {}, title), ...rest);

  function qr(rows) {
    if (!rows?.length) return null;
    const n = rows.length + 8;
    const path = rows.flatMap((row, y) => [...row].map((dark, x) => dark === '1' ? 'M' + (x + 4) + ' ' + (y + 4) + 'h1v1h-1z' : '')).join('');
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), modules = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    for (const [key, value] of Object.entries({ viewBox: '0 0 ' + n + ' ' + n, class: 'tg-qr', role: 'img', 'aria-label': 'QR-код із посиланням на бота', 'shape-rendering': 'crispEdges' })) svg.setAttribute(key, value);
    modules.setAttribute('d', path);
    svg.append(modules);
    return svg;
  }

  // ---------- the choice ----------
  function start({ go }) {
    const cards = [['create', 'plus', 'Створити бота', 'Покажемо кожен крок. Потрібен лише Telegram'], ['have', 'send', 'У мене є бот', 'Вставте його ключ і прив’яжіть свій акаунт']]
      .map(([mode, glyph, title, note]) => {
        return el('button', { type: 'button', class: 'tg-way', onclick: () => go(mode) }, icon(glyph, 20), box('grow', el('strong', {}, title), small(note)));
      });
    return { body: [box('tg-ways', cards), el('p', {}, 'Бот спершу лише надсилатиме повідомлення. Команди з телефону ви дозволите окремо, якщо захочете.')], foot: [] };
  }

  // ---------- the key ----------
  function key({ mode, view, go, submit }) {
    const trouble = box('int-trouble');
    const input = el('input', { id: 'tg-key', name: 'token', type: 'password', autocomplete: 'new-password', spellcheck: 'false', placeholder: '123456789:AAE…' });
    const next = el('button', { type: 'submit', class: 'btn primary', form: 'tg-key-form' }, 'Далі');
    const field = box('field', el('label', { for: 'tg-key' }, 'Ключ бота'), FW.integrationsForm.secretInput(input));
    const form = el('form', { id: 'tg-key-form', class: 'stack', autocomplete: 'off', onsubmit: event => {
      event.preventDefault();
      if (!input.value.trim()) return void input.focus();
      FW.busy(next, async () => {
        trouble.replaceChildren();
        try {
          await submit(input.value.trim());
        } catch (error) {
          const kept = error.reply?.kept;
          trouble.replaceChildren(FW.callout(FW.errorText(error), error.reply?.kind === 'network' ? 'warn' : 'bad'), ...(kept ? [el('p', {}, 'Попереднє підключення працює далі.')] : []));
          input.focus();
        }
      });
    } }, field, trouble);
    const lead = {
      create: [
        el('ol', { class: 'tg-steps' },
          step('Відкрийте BotFather', el('p', {}, 'Це офіційний бот Telegram, який створює інших ботів.'), outside('https://t.me/BotFather', 'Відкрити @BotFather', 'small')),
          step('Надішліть йому /newbot', FW.row(btn('Скопіювати команду', () => FW.copy('/newbot'), 'copy', 'small'))),
          step('Напишіть назву', el('p', {}, 'Будь-яку, наприклад «Моя ферма». Її видно вгорі чату.')),
          step('Напишіть ім’я бота', el('p', {}, 'Від 5 до 32 латинських літер, цифр або «_», у кінці обов’язково «bot», наприклад my_farm_bot. Якщо ім’я зайняте, спробуйте інше.')),
          step('Скопіюйте ключ', el('p', {}, 'BotFather надішле рядок на зразок 123456789:AAE… Вставте його нижче.')))],
      have: [el('p', {}, 'Ключ показує @BotFather: надішліть /mybots, оберіть бота й натисніть «API Token». Бот має бути лише для цієї програми.'), FW.row(outside('https://t.me/BotFather', 'Відкрити @BotFather', 'small'))],
      replace: [el('p', {}, 'Вставте новий ключ того самого бота або ключ іншого. Нинішнє підключення працює, доки нове не підтверджено.')]
    }[mode];
    return { body: [...lead, form, small('Програма ніколи не просить номер телефону, пароль або код входу в Telegram.')],
      foot: [btn('Назад', () => go(null)), next], focus: mode === 'create' ? null : input, title: view.connection.on ? 'Замінити ключ' : '' };
  }

  // ---------- the link ----------
  function open(link, { cancel }) {
    const who = link.guest ? 'Надішліть посилання людині або покажіть їй код.' : 'Наведіть камеру телефону на код або відкрийте посилання на цьому комп’ютері.';
    return { body: [
      el('h3', {}, link.guest ? 'Нова людина для @' + link.bot.username : 'Відкрийте @' + link.bot.username + ' у Telegram'),
      box('tg-link', qr(link.qr), box('stack', el('p', {}, who), el('p', {}, 'У чаті з ботом натисніть «Запустити».'),
        FW.row(outside(link.url, 'Відкрити в Telegram', 'primary'), btn('Скопіювати', () => FW.copy(link.url), 'copy')))),
      box('tg-wait', el('i', { class: 'dot live' }), el('span', { role: 'status' }, 'Чекаємо на Telegram. Посилання одноразове й діє до ' + time(link.expires_at) + '.')),
      link.trouble && FW.callout(link.trouble, 'warn'),
      FW.detail('Кнопки «Запустити» немає', el('p', {}, 'Напишіть боту цей рядок:'), FW.row(el('code', { class: 'tg-code' }, link.command), FW.ib('Скопіювати рядок', 'copy', () => FW.copy(link.command), 'small')))
    ].filter(Boolean), foot: [btn('Скасувати', cancel)] };
  }

  function found(link, { confirm, renew }) {
    const a = link.found;
    const role = link.guest && FW.select('role', [['view', 'Перегляд'], ['control', 'Керування']], 'view');
    const yes = btn(link.guest ? 'Додати' : 'Так, це я', () => confirm(role ? role.value : ''), null, 'primary');
    return { body: [
      el('h3', {}, link.guest ? 'Це та людина?' : 'Це ви?'),
      box('tg-person', icon('user', 24), box('grow', el('strong', {}, a.name || 'Без імені'), small([a.username && '@' + a.username, 'номер ' + a.id].filter(Boolean).join(' · ')))),
      el('p', {}, link.guest ? 'Ця людина зможе писати боту команди.' : 'Бот надсилатиме повідомлення про ферму лише в цей акаунт.'),
      role && FW.field('Що дозволити', role),
      role && small('Перегляд показує стан, теми й цифри. Керування ще й змінює: кожну таку дію людина підтверджує кнопкою.')
    ].filter(Boolean), foot: [btn('Ні, інший акаунт', renew), yes], focus: yes };
  }

  function expired(link, { cancel, renew }) {
    const again = btn('Нове посилання', renew, null, 'primary');
    return { body: [FW.callout('Час посилання вийшов. Нічого не змінено.', 'warn'), el('p', {}, 'Створіть нове: ключ вводити ще раз не потрібно.')], foot: [btn('Скасувати', cancel), again], focus: again };
  }

  FW.telegramLink = { start, key, link: (link, acts) => ({ open, found, expired })[link.stage](link, acts) };
})();
