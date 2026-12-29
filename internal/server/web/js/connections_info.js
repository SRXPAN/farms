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
      key: ['https://lmstudio.ai/download', 'Завантажити LM Studio для Windows'], how: 'Відкрийте LM Studio, завантажте модель і запустіть сервер на вкладці «Developer». Ключ не потрібен. Назву моделі програма знайде сама.' },
    ollama: { data: 'Нічого, якщо модель завантажено на цей комп’ютер. Моделі «cloud» отримують те саме, що й інші хмарні сервіси.', pay: 'Безкоштовно. Моделі з позначкою «cloud» працюють на серверах Ollama й витрачають її ліміт, тому програма вважає їх платними.',
      key: ['https://ollama.com/download/windows', 'Завантажити Ollama для Windows'], how: 'Встановіть Ollama і завантажте в ній модель. Ключ не потрібен.' }
  };
  const META = { data: 'Ваші відео й підписи до них. Відео Meta завантажує сама з вашого сховища в інтернеті.', pay: 'Безкоштовно. Сховище для відео ваше.',
    key: ['https://developers.facebook.com/apps/', 'Відкрити кабінет Meta'], need: 'Не обов’язковий. Публікувати можна й через браузер або телефон. Працює для одного акаунта.',
    without: ['camoufox', 'Не обов’язковий. Готове відео можна опублікувати самостійно. Працює для одного акаунта.'],
    off: 'Ключ зникне з цього комп’ютера, а черга цього акаунта зупиниться. Доступ застосунку видаліть і в налаштуваннях акаунта на самій платформі.' };
  const SERVICES = {
    llm: { note: 'Пише сценарії, підписи й відповіді', gives: 'Сценарії, перевірку фактів і описи кадрів. Підписи теж пише вона, якщо немає локальної моделі.', need: 'Потрібна. Без неї програма не напише нового сценарію.', by: 'LLM_PROVIDER', kinds: MODELS },
    'llm:local': { ...MODELS.lmstudio, note: 'Пише підписи безкоштовно на цьому ПК', gives: 'Підписи й прості тексти без витрат. Якщо основна модель не відповідає, сценарії теж пише локальна. Описи кадрів завжди робить основна.',
      need: 'Не обов’язкова. Корисна, якщо основна модель платна. Платну замість локальної програма бере лише з вашого дозволу.', on: { LLM_ROUTING_MODE: 'hybrid' }, hide: ['LLM_ROUTING_MODE'] },
    'stocks:commons': { builtin: true, note: 'Архівні відео й фото без ключа', gives: 'Відео й фотографії з відкритого архіву для окремих сцен.', need: 'Працює саме. Вимкнути пошук у бібліотеках можна в студії «Пошук кадрів» кожного бренду.',
      data: 'Лише слова для пошуку і вашу пошту, якщо вона є в «Дослідженні тем».', pay: 'Безкоштовно. Автора й ліцензію кожного файла програма зберігає разом із кадром.', key: ['https://commons.wikimedia.org/wiki/Commons:Reusing_content_outside_Wikimedia', 'Умови використання'], how: 'Ключ не потрібен.' },
    'stocks:pexels': { note: 'Безкоштовні відео для ваших тем', gives: 'Пошук і завантаження безкоштовних відео за темою.', need: 'Не обов’язковий. Без нього кадри дають Wikimedia Commons, Pixabay, YouTube і ваші файли.',
      without: ['source_link', 'Не обов’язковий. Без нього кадри дають Wikimedia Commons, Pixabay і ваші файли.'],
      data: 'Лише слова для пошуку відео.', pay: 'Безкоштовно: до 200 запитів на годину і 20 000 на місяць.',
      key: ['https://www.pexels.com/api/', 'Де отримати ключ'], how: 'Увійдіть або створіть обліковий запис Pexels, попросіть ключ і скопіюйте його.' },
    'stocks:pixabay': { note: 'Ще одне джерело безкоштовних відео', gives: 'Пошук і завантаження безкоштовних відео за темою.', need: 'Не обов’язковий. Дає більше кадрів для рідкісних тем.',
      data: 'Лише слова для пошуку відео.', pay: 'Безкоштовно: до 100 запитів на хвилину.',
      key: ['https://pixabay.com/api/docs/', 'Де отримати ключ'], how: 'Увійдіть в обліковий запис Pixabay і відкрийте цю сторінку: ключ з’явиться в описі параметра «key».' },
    'art:fal': { note: 'Малює нового ведучого в хмарі', gives: 'Новий персонаж за описом або вашим малюнком: обличчя, рухи рота, жести й одяг. Поки що експериментально.', need: 'Не обов’язковий. Готові персонажі працюють без нього.',
      data: 'Опис персонажа й лише ті малюнки, які ви погодили. Програма просить fal.ai видалити файли за добу, текст запиту fal.ai зберігає до 90 днів.', pay: 'Платно, напряму fal.ai, з поповненого балансу. Перед кожною партією програма показує ціну й просить згоду.',
      key: ['https://fal.ai/dashboard/keys', 'Де отримати ключ'], how: 'Створіть обліковий запис fal.ai, поповніть баланс на невелику суму, створіть ключ із набором прав «API» і скопіюйте його.' },
    research: { note: 'Сайти, яким програма довіряє факти', gives: 'Перевірку фактів перед сценарієм за сайтами, яким ви довіряєте.', need: 'Не обов’язкове. Посилання можна давати й до кожної теми окремо.',
      data: 'Слова для пошуку. Вікіпедія і Wikimedia Commons ще отримують вашу пошту: так вони просять представлятися програмам.', pay: 'Безкоштовно.', how: 'Ключ не потрібен. Впишіть адреси сайтів через кому, без https://.' },
    'bgutil:pot': { note: 'Допомагає завантажувати з YouTube без збоїв', gives: 'Менше відмов під час завантаження відео з YouTube.', need: 'Не обов’язковий. Потрібен, лише якщо YouTube відмовляє у завантаженні.',
      data: 'Нічого. Програма-помічник працює на цьому комп’ютері.', pay: 'Безкоштовно.',
      key: ['https://github.com/Brainicism/bgutil-ytdlp-pot-provider', 'Де взяти помічника'], how: 'Запустіть програму-помічника і натисніть «Знайти помічника».' },
    telegram: { note: 'Повідомить, коли потрібна допомога', gives: 'Повідомлення про готові відео й збої, щоденний звіт і, якщо дозволите, керування з телефону.', need: 'Не обов’язковий. Усе те саме видно в цьому вікні.',
      data: 'Назви відео, стан каналів і повідомлення про збої. Самі відео не надсилаються.', pay: 'Безкоштовно.' },
    tracker: { note: 'Рахує переходи за вашими посиланнями', gives: 'Скільки глядачів перейшло за посиланням під відео і з якого каналу.', need: 'Не обов’язковий. Потрібен, якщо ви додаєте посилання до відео.',
      data: 'Номер відео й адресу, на яку веде посилання. Трекер працює у вашому обліковому записі Cloudflare.', pay: 'Платите ви, напряму Cloudflare. Для невеликих каналів вистачає безкоштовного плану.',
      key: ['https://developers.cloudflare.com/workers/get-started/guide/', 'Як запустити Worker'], how: 'Трекер — невелика програма у вашому обліковому записі Cloudflare. Натисніть «Створити ключі» нижче і додайте їх у Worker, потім впишіть його адресу.' },
    'meta:instagram': { ...META, note: 'Публікація через офіційний сервіс', gives: 'Публікацію в Instagram без браузера.',
      how: 'Потрібен професійний акаунт. Створіть застосунок, відкрийте «Instagram → API setup with Instagram business login», додайте акаунт і натисніть «Generate token». Дозволи: instagram_business_basic та instagram_business_content_publish.' },
    'meta:threads': { ...META, note: 'Публікація через офіційний сервіс', gives: 'Публікацію у Threads без браузера.',
      how: 'Створіть застосунок із Threads API, додайте свій акаунт тестувальником і отримайте довготривалий ключ. Дозволи: threads_basic та threads_content_publish. Ключ Instagram для Threads не підходить.' },
    healthchecks: { note: 'Повідомить, якщо ферма зупинилася', gives: 'Лист або повідомлення, якщо комп’ютер вимкнувся чи ферма зупинилася.', need: 'Не обов’язковий.',
      data: 'Лише сигнал «працює» і час.', pay: 'Є безкоштовний план на 20 перевірок.',
      key: ['https://healthchecks.io/', 'Відкрити Healthchecks'], how: 'Створіть перевірку для роботи ферми, другу для копій, і вставте їхні адреси.' },
    'backup:copy': { note: 'Найпростіше: інший диск або папка хмари', gives: 'Копію бази на іншому диску або в папці, яку синхронізує ваша хмара. Кожну копію програма звіряє з оригіналом.', need: 'Радимо. Без неї поломка диска забере і базу, і всі копії.',
      data: 'Копію бази ферми. Ключів, відео та входів у канали в ній немає. Копія не зашифрована.', pay: 'Безкоштовно. За місце в хмарі платите ви, якщо воно платне.',
      how: 'Виберіть папку на зовнішньому диску або папку OneDrive, Google Drive чи Dropbox на цьому комп’ютері.', off: 'Нові копії туди більше не надходитимуть. Уже зроблені залишаться.' },
    'backup:sync': { note: 'Для тих, хто має власний скрипт', gives: 'Запуск вашої команди після кожного бекапу.', need: 'Не обов’язкова. Для більшості вистачає папки або restic.',
      data: 'Те, що передасть ваша команда. Програма дає їй адресу файла копії.', pay: 'Залежить від місця, яке ви обрали.', how: 'Впишіть команду, якою ви копіюєте файли, наприклад rclone. Вона працює з вашими правами на цьому комп’ютері і має закінчитися за 2 хвилини.', off: 'Програма більше не запускатиме вашу команду.' },
    'backup:restic': { note: 'Зашифровані копії на диску або в хмарі', gives: 'Зашифровані копії бази у вашому сховищі.', need: 'Не обов’язкові. Потрібні, якщо копія лежатиме там, куди мають доступ інші.',
      data: 'Зашифровану копію бази ферми. Ключів у ній немає.', pay: 'restic безкоштовний. За місце в хмарі платите ви.', key: ['https://github.com/restic/restic/releases/latest', 'Завантажити restic'],
      how: 'Завантажте архів «windows_amd64» і розпакуйте його, впишіть папку або адресу сховища і натисніть «Створити сховище». Пароль програма придумає сама.', off: 'Нові копії туди більше не надходитимуть. Сховище і файл із паролем залишаться: без пароля старі копії не відкрити.' }
  };
  const PROXY = { gives: 'Канал або телефон виходить в інтернет з окремої адреси.', need: 'Не обов’язковий. Потрібен, щоб різні акаунти не ділили одну адресу.',
    data: 'Увесь трафік каналу або телефону, якому ви його призначите.', pay: 'Платите ви, власнику проксі.', how: 'Рядок із логіном і паролем дає сервіс, у якого ви купили проксі.' };

  const isProxy = name => String(name).startsWith('proxy:');
  const known = name => isProxy(name) || Object.hasOwn(SERVICES, name);
  const info = (name, values = {}) => {
    if (isProxy(name)) return PROXY;
    let found = SERVICES[name];
    // The installed program lacks some ways of work, and its words must not promise them.
    if (found?.without && FW.absent(found.without[0])) found = { ...found, need: found.without[1] };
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
    [/\bFAL_API|ключ(а|ем)? fal\.ai|fal\.ai.*ключ/i, 'art:fal'], [/\bTELEGRAM_|telegram не (підключен|налаштован)/i, 'telegram'], [/\bTRACKER_/, 'tracker'], [/\bTHREADS_/, 'meta:threads'], [/\b(IG_USER_ID|META_)|ключ(а|ем)? Meta|сховищ[іеа] .*відео|інший акаунт: @/i, 'meta:instagram'], [/захищені ключі|ключі зашифровано/i, 'keys'], [/проксі.*Налаштування → Підключення/i, 'proxies'],
    [/\bADB не встановлено/, 'adb'], [/scrcpy не /, 'scrcpy'], [/не знайдено sing-box/, 'singbox']];
  const PLACES = ['keys', 'proxies']; // parts of the page, not windows
  const fixOf = error => {
    const text = String(error?.message || error || '');
    const [proxy] = text.match(/\bPROXY_[A-Z0-9_]+/) || [];
    return proxy ? 'proxy:' + proxy : FIXES.find(([pattern]) => pattern.test(text))?.[1] || '';
  };
  // The reply of a model in plain words: the status and the raw text of the provider stay in the journal.
  const reason = error => {
    const raw = String(error?.message || error || '');
    if (/перехід на платну модель не дозволено/.test(raw)) return 'Локальна модель не відповідає. Запустіть LM Studio або дозвольте платну модель у підключенні';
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
    return name ? btn(FW.sys.programs.has(name) ? 'Відкрити налаштування' : 'Відкрити підключення', () => open(name), 'chain', style, { 'data-connection': name }) : null;
  };

  FW.connections = { info, isProxy, stateOf, next: (kind, detail = '') => /цьому комп’ютері/.test(detail) ? '' : NEXT[kind] || '', load, accept, fixOf, reason, open, fixButton, known };
})();
