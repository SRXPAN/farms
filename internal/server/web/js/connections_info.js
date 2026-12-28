'use strict';
// What every connection is for, what it receives, who pays and where its key comes from. The words follow the public
// terms of each service. The forms, the cards and the errors of the studios read them from here.
(() => {
  const { btn } = FW;

  // gives: what it opens · need: whether the farm works without it · data: what the service receives · pay: who pays
  // key: [address, name of the link] · how: the way to the key · part: what the farm still does without it
  const MODELS = {
    gemini: { data: 'Теми, факти, тексти сценаріїв і дрібні кадри для підписів. У безкоштовному режимі Google використовує їх для покращення своїх продуктів, у платному — ні.',
      pay: 'Є безкоштовний ліміт. Понад нього платите ви, напряму Google.',
      key: ['https://aistudio.google.com/apikey', 'Де отримати ключ'], how: 'Увійдіть в обліковий запис Google, натисніть «Create API key» і скопіюйте ключ.' },
    openai: { data: 'Теми, факти, тексти сценаріїв і дрібні кадри для підписів.',
      pay: 'Кожен запит платний. Рахунок виставляє OpenAI, окремо від підписки ChatGPT. Для сумісного сервера діють умови його власника.',
      key: ['https://platform.openai.com/api-keys', 'Де отримати ключ'], how: 'Увійдіть у кабінет OpenAI, створіть новий ключ і скопіюйте його. Для сумісного сервера вкажіть його адресу в додаткових налаштуваннях.' },
    lmstudio: { data: 'Нічого. Модель працює на цьому комп’ютері.', pay: 'Безкоштовно, працює на вашій відеокарті.',
      key: ['https://lmstudio.ai/', 'Завантажити LM Studio'], how: 'Відкрийте LM Studio, завантажте модель і запустіть сервер на вкладці «Developer». Ключ не потрібен.' },
    ollama: { data: 'Нічого. Модель працює на цьому комп’ютері.', pay: 'Безкоштовно, працює на вашому комп’ютері.',
      key: ['https://ollama.com/download', 'Завантажити Ollama'], how: 'Встановіть Ollama і завантажте в ній модель. Ключ не потрібен.' }
  };
  const META = { data: 'Ваші відео й підписи до них. Звідти програма читає перегляди та реакції.', pay: 'Безкоштовно.',
    key: ['https://developers.facebook.com/apps/', 'Де отримати ключ'],
    how: 'У кабінеті Meta створіть застосунок, додайте свій акаунт і скопіюйте ключ доступу та номер акаунта. Відео тимчасово лежить у вашому сховищі з адресою https://.' };
  const SERVICES = {
    llm: { note: 'Пише сценарії, підписи й відповіді', gives: 'Сценарії, підписи, відповіді на коментарі й описи кадрів.', need: 'Потрібна. Без неї програма не напише нового сценарію.', by: 'LLM_PROVIDER', kinds: MODELS },
    'llm:local': { ...MODELS.lmstudio, note: 'Підхопить роботу, коли основна недоступна', gives: 'Підписи й прості тексти на цьому комп’ютері. Коли одна з моделей не відповідає, працює інша.',
      need: 'Не обов’язкова. Корисна, якщо основна модель платна.', on: { LLM_ROUTING_MODE: 'hybrid' }, hide: ['LLM_ROUTING_MODE'] },
    'stocks:pexels': { note: 'Безкоштовні відео для ваших тем', gives: 'Пошук і завантаження безкоштовних відео за темою.', need: 'Не обов’язковий. Потрібне хоча б одне джерело кадрів: Pexels, Pixabay або ваші файли.',
      data: 'Лише слова для пошуку відео.', pay: 'Безкоштовно: до 200 запитів на годину і 20 000 на місяць.',
      key: ['https://www.pexels.com/api/', 'Де отримати ключ'], how: 'Увійдіть або створіть обліковий запис Pexels, попросіть ключ і скопіюйте його.' },
    'stocks:pixabay': { note: 'Ще одне джерело безкоштовних відео', gives: 'Пошук і завантаження безкоштовних відео за темою.', need: 'Не обов’язковий. Дає більше кадрів для рідкісних тем.',
      data: 'Лише слова для пошуку відео.', pay: 'Безкоштовно: до 100 запитів на хвилину.',
      key: ['https://pixabay.com/api/docs/', 'Де отримати ключ'], how: 'Увійдіть в обліковий запис Pixabay і відкрийте цю сторінку: ключ з’явиться в описі параметра «key».' },
    research: { note: 'Сайти, яким програма довіряє факти', gives: 'Перевірку фактів перед сценарієм за сайтами, яким ви довіряєте.', need: 'Не обов’язкове. Посилання можна давати й до кожної теми окремо.',
      data: 'Слова для пошуку. Вікіпедія ще отримує вашу пошту: так вона просить представлятися програмам.', pay: 'Безкоштовно.', how: 'Ключ не потрібен. Впишіть адреси сайтів через кому, без https://.' },
    'bgutil:pot': { note: 'Допомагає завантажувати з YouTube без збоїв', gives: 'Менше відмов під час завантаження відео з YouTube.', need: 'Не обов’язковий. Потрібен, лише якщо YouTube відмовляє у завантаженні.',
      data: 'Нічого. Програма-помічник працює на цьому комп’ютері.', pay: 'Безкоштовно.',
      key: ['https://github.com/Brainicism/bgutil-ytdlp-pot-provider', 'Де взяти помічника'], how: 'Запустіть програму-помічника і вставте її адресу.' },
    telegram: { note: 'Повідомить, коли потрібна допомога', gives: 'Повідомлення про готові відео й збої, щоденний звіт і керування з телефону.', need: 'Не обов’язковий. Усе те саме видно в цьому вікні.',
      data: 'Назви відео, стан каналів і повідомлення про збої. Самі відео не надсилаються.', pay: 'Безкоштовно.',
      key: ['https://t.me/BotFather', 'Відкрити BotFather'], how: 'Надішліть BotFather команду /newbot, вигадайте назву й скопіюйте ключ. Потім напишіть своєму боту /start і впишіть номер чату.' },
    tracker: { note: 'Рахує переходи за вашими посиланнями', gives: 'Скільки глядачів перейшло за посиланням під відео і з якого каналу.', need: 'Не обов’язковий. Потрібен, якщо ви додаєте посилання до відео.',
      data: 'Номер відео й адресу, на яку веде посилання. Трекер працює у вашому обліковому записі Cloudflare.', pay: 'Платите ви, напряму Cloudflare. Для невеликих каналів вистачає безкоштовного плану.',
      how: 'Адресу й обидва ключі дає той, хто встановлював трекер. Ключі мають бути різними.' },
    'meta:instagram': { ...META, note: 'Публікація і цифри через офіційний сервіс', gives: 'Публікацію в Instagram і перегляди без браузера.', need: 'Не обов’язковий. Публікувати можна й через браузер або телефон. Працює для одного акаунта Instagram.' },
    'meta:threads': { ...META, note: 'Публікація і цифри через офіційний сервіс', gives: 'Публікацію у Threads і перегляди без браузера.', need: 'Не обов’язковий. Публікувати можна й через браузер або телефон. Працює для одного акаунта Threads.' },
    healthchecks: { note: 'Повідомить, якщо ферма зупинилася', gives: 'Лист або повідомлення, якщо комп’ютер вимкнувся чи ферма зупинилася.', need: 'Не обов’язковий.',
      data: 'Лише сигнал «працює» і час.', pay: 'Є безкоштовний план на 20 перевірок.',
      key: ['https://healthchecks.io/', 'Відкрити Healthchecks'], how: 'Створіть перевірку для роботи ферми, другу для копій, і вставте їхні адреси.' },
    'backup:sync': { gives: 'Копію бази в іншому місці після кожного бекапу.', need: 'Не обов’язкова. Локальні бекапи працюють і без неї.',
      data: 'Копію бази ферми. Ключів у ній немає.', pay: 'Залежить від місця, яке ви обрали.', how: 'Впишіть команду, якою ви копіюєте файли, наприклад rclone.' },
    'backup:restic': { gives: 'Зашифровані копії бази у вашому сховищі restic.', need: 'Не обов’язкові. Локальні бекапи працюють і без них.',
      data: 'Зашифровану копію бази ферми. Ключів у ній немає.', pay: 'Залежить від сховища, яке ви обрали.', key: ['https://restic.net/', 'Відкрити сайт restic'],
      how: 'Встановіть restic, створіть сховище і вкажіть файл із паролем до нього.' }
  };
  const PROXY = { gives: 'Канал або телефон виходить в інтернет з окремої адреси.', need: 'Не обов’язковий. Потрібен, щоб різні акаунти не ділили одну адресу.',
    data: 'Увесь трафік каналу або телефону, якому ви його призначите.', pay: 'Платите ви, власнику проксі.', how: 'Рядок із логіном і паролем дає сервіс, у якого ви купили проксі.' };

  const isProxy = name => String(name).startsWith('proxy:');
  const known = name => isProxy(name) || Object.hasOwn(SERVICES, name);
  const info = (name, values = {}) => {
    if (isProxy(name)) return PROXY;
    const found = SERVICES[name];
    return found?.kinds ? { ...found, ...(found.kinds[values[found.by]] || found.kinds.gemini) } : found;
  };

  // ---------- the last answer of a service in the words of a card ----------
  const ANSWERS = { ok: ['OK', 'Підключено'], bad_key: ['FAIL', 'Ключ не діє'], permission: ['FAIL', 'Бракує дозволів'], limit: ['WARN', 'Ліміт вичерпано'],
    network: ['WARN', 'Немає зв’язку'], setting: ['WARN', 'Потрібне виправлення'], '': ['', 'Не перевірено'] };
  const NEXT = { bad_key: 'Якщо ключ скопійовано правильно, створіть новий у кабінеті.', permission: 'Відкрийте кабінет сервісу, додайте дозволи й перевірте ще раз.', limit: 'Нічого не змінюйте: сервіс запрацює, коли ліміт оновиться.',
    network: 'Перевірте інтернет і повторіть. Ключ міняти не потрібно.', setting: 'Виправте поле і збережіть.' };
  const stateOf = (name, c = FW.data.integrations?.connections?.[name]) => {
    if (!c) return { status: '', text: FW.data.integrations ? 'Немає даних' : 'Перевіряємо' };
    if (!c.on) return name === 'llm' ? { status: 'WARN', text: 'Потрібно підключити' } : { status: 'SKIP', text: 'Не підключено' };
    const [status, text] = ANSWERS[c.kind || ''] || ANSWERS[''];
    return { status, text };
  };
  const load = () => FW.load('integrations').then(() => FW.emit('health'));
  // A reply to a saved, checked or removed key: every open card repaints from it.
  const accept = reply => {
    const D = FW.data;
    if (D.integrations) {
      D.integrations = { ...D.integrations, vault: reply.vault || D.integrations.vault, connections: { ...D.integrations.connections, [reply.check]: reply.connection } };
    }
    FW.emit('health');
    FW.emit('connection', reply.check);
  };

  // ---------- an error of the farm that a connection can fix ----------
  const FIXES = [[/LLM\[local\]/, 'llm:local'], [/LLM\[\w+\]|\bLLM_[A-Z]|модел[ьі] (не прийняла|тексту)/i, 'llm'], [/\bPIXABAY|pixabay.*(ключ|key)/i, 'stocks:pixabay'], [/\bPEXELS|pexels.*(ключ|key)/i, 'stocks:pexels'],
    [/\bTELEGRAM_|telegram не (підключен|налаштован)/i, 'telegram'], [/\bTRACKER_/, 'tracker'], [/\bIG_USER_ID/, 'meta:instagram'], [/\b(META_|THREADS_USER_ID)/, 'meta:threads'], [/захищені ключі|ключі зашифровано/i, 'keys'], [/проксі.*Налаштування → Підключення/i, 'proxies']];
  const PLACES = ['keys', 'proxies']; // parts of the page, not windows
  const fixOf = error => {
    const text = String(error?.message || error || '');
    const [proxy] = text.match(/\bPROXY_[A-Z0-9_]+/) || [];
    return proxy ? 'proxy:' + proxy : FIXES.find(([pattern]) => pattern.test(text))?.[1] || '';
  };
  // The reply of a model in plain words: the status and the raw text of the provider stay in the journal.
  const reason = error => {
    const raw = String(error?.message || error || '');
    const [, status] = raw.match(/LLM\[\w+\](?: HTTP (\d+))?:/) || [null, null];
    if (status === null) {
      const text = FW.errorText(error).replace(/^сценарій \d+\/\d+: /, '');
      return text.charAt(0).toUpperCase() + text.slice(1);
    }
    if (status === undefined) return 'Модель не відповідає. Перевірте, чи вона запущена';
    return { 401: 'Модель не прийняла ключ доступу', 403: 'Модель не прийняла ключ доступу', 404: 'Такої моделі немає в провайдера',
      429: 'Вичерпано ліміт запитів до моделі, спробуйте пізніше' }[status] || 'Модель відповіла помилкою ' + status + '. Спробуйте ще раз';
  };
  // Opens the connection over whatever is on the screen: closing it returns to the unfinished work.
  const open = async name => {
    if (!PLACES.includes(name)) return void FW.sys.details(name);
    const studio = FW.studioActive?.();
    if (studio) {
      await studio.close();
      if (studio.panel.dialog.open) return;
    }
    FW.openSystemTab('integrations', name);
  };
  // error: the text of an error, or the name of a connection that is already known.
  const fixButton = (error, style = 'small') => {
    const name = known(error) || PLACES.includes(error) ? error : fixOf(error);
    return name ? btn('Відкрити підключення', () => open(name), 'chain', style, { 'data-connection': name }) : null;
  };

  FW.connections = { info, isProxy, stateOf, next: kind => NEXT[kind] || '', load, accept, fixOf, reason, open, fixButton, known };
})();
