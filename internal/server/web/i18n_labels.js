'use strict';
(() => {
  const labels = {
    PENDING: 'У черзі', TRIAGED: 'Оброблено', CLIPPED: 'Оброблено', MUTATED: 'Готується монтаж',
    REVIEW_BUFFER: 'Чекає перевірки', READY: 'Готово до публікації', SCHEDULED: 'Заплановано',
    EXPORTED: 'Готово в папці', PUBLISHED: 'Опубліковано', ACTION_REQUIRED: 'Потрібна ваша дія',
    NEEDS_LOGIN: 'Потрібен вхід', COOLDOWN: 'Захисна пауза', SHADOWBAN_SUSPECTED: 'Захисна пауза',
    short_40s: 'Коротке (~40 с · Shorts / CPA)', rewards_70s: 'Довге (~70 с · TikTok Rewards)',
    ratio_80_20: 'Розумна 80/20 (кожен 5-й з посиланням)', always: 'У кожному відео', off: 'Без посилань',
    ACTIVE: 'Активний', HEALTHY: 'Активний', PAUSED: 'На паузі', BANNED: 'Заблоковано',
    WARMING_UP: 'Прогрів', VALID: 'Вхід виконано', OK: 'Усе гаразд', WARN: 'Є зауваження',
    FAIL: 'Помилка', SKIP: 'Пропущено', UNKNOWN: 'Немає даних', EXPIRED: 'Час входу сплив',
    OFFLINE: 'Немає зв’язку', ONLINE: 'Підключено', BUSY: 'Зайнято', NEW: 'Нове', DISMISSED: 'Приховано',
    DOWNLOADING: 'Завантажуємо', TRANSCRIBING: 'Розпізнаємо мову', CUTTING: 'Нарізаємо фрагменти',
    SCOUTING: 'Шукаємо кадри', MUTATING: 'Створюємо сценарій', RENDERING: 'Монтуємо',
    RENDERED: 'Змонтовано', VALIDATING: 'Перевіряємо', PUBLISHING: 'Публікуємо', PROMOTED: 'Тему додано',
    CANCELLED: 'Скасовано', FAILED: 'Помилка', NEEDS_HUMAN: 'Потрібна перевірка', SUPERSEDED: 'Замінено',
    QUARANTINE: 'Відкладено після помилки', PASSED: 'Перевірку пройдено', RUNNING: 'У роботі',
    INVALID: 'Недійсний', NORMAL: 'Охоплення в нормі', NO_BASELINE: 'Замало даних для порівняння',
    LOW_REACH: 'Падіння охоплення', MISSING_24H: 'Немає виміру за добу', RESET: 'Захист скинуто',
    COLLECTOR_ERROR: 'Не вдалось оновити статистику', CONTENT_REJECTED: 'Платформа відхилила матеріал',
    VERIFY_IF_PUBLISHED: 'Перевірте, чи вийшло відео', DRAFT_UPLOADED: 'Збережено в чернетках',
    INVALID_MEDIA: 'Пошкоджене або непідтримуване відео', PROXY_DOWN: 'Проксі недоступний',
    EXTRACTOR_OUTDATED: 'Потрібне оновлення завантажувача', TRANSIENT_ERROR: 'Тимчасовий збій, буде повтор',
    TIMEOUT: 'Перевищено час очікування', UNSUPPORTED_SOURCE: 'Непідтримуваний тип джерела',
    CAPTCHA: 'Платформа вимагає перевірку (Captcha)', NO_DATA: 'Немає вимірів',
    IDLE: 'Очікує', DONE: 'Завершено', storyboard_hold: 'Чернетка кадрівки',
    QC_PASSED: 'Перевірку пройдено', QC_FAILED: 'Помилка якості',
    CTA_APPLIED: 'З посиланням', ORGANIC: 'Органічне',
    'вимкнено': 'Вимкнено', 'налаштовано': 'Налаштовано', 'активний': 'Активний',
    'помилка зв’язку': 'Помилка зв’язку', "помилка зв'язку": 'Помилка зв’язку',
    manual: 'Перевіряю самостійно', qc_pass: 'Автоматично після перевірки якості',
    manual_outbox: 'Ручний експорт', camoufox: 'Браузер Camoufox', adb_android: 'Смартфон Android',
    bio_link: 'Посилання у профілі', search_phrase: 'Фраза для пошуку', dm_keyword: 'Ключове слово в повідомленні',
    pinned_comment: 'У закріпленому коментарі', link_sticker: 'Наліпка з посиланням', none: 'Без заклику',
    youtube: 'YouTube', tiktok: 'TikTok', facebook: 'Facebook', instagram: 'Instagram', x: 'X', threads: 'Threads',
    private: 'Приватне', public: 'Публічне', unlisted: 'За посиланням', draft: 'Чернетка',
    'en-US': 'Англійська', 'uk-UA': 'Українська', 'pl-PL': 'Польська', 'es-ES': 'Іспанська',
    'de-DE': 'Німецька', 'pt-BR': 'Португальська',
    gamerpower: 'GamerPower', steam_news: 'Новини Steam', hackernews: 'Hacker News',
    reddit_json: 'Reddit', google_trends_rss: 'Google Trends',
    source: 'Джерело', clip: 'Фрагмент', publication: 'Публікація', variant: 'Відео', topic: 'Тема',
    long_talking_basic: 'Фрагмент інтерв’ю', topic_autopilot: 'Відео за темою',
    info: 'Повідомлення', error: 'Помилка', warn: 'Застереження', warning: 'Застереження', debug: 'Діагностика',
    hybrid: 'Гібридний', local: 'Локальний', cloud: 'Хмарний'
  };
  FW.label = (value, fallback = 'Немає даних') => {
    if (value === null || value === undefined || value === '') return fallback;
    const str = String(value);
    for (const key of [str, str.toLowerCase(), str.toUpperCase()]) {
      if (Object.hasOwn(labels, key)) return labels[key];
    }
    return fallback;
  };
  FW.tone = value => {
    const v = String(value ?? '');
    if (/^(FAIL|FAILED|NEEDS_HUMAN|QUARANTINE|BANNED|INVALID|ACTION_REQUIRED|error|INVALID_MEDIA|PROXY_DOWN|EXTRACTOR_OUTDATED|UNSUPPORTED_SOURCE|CONTENT_REJECTED|COLLECTOR_ERROR|QC_FAILED|помилка зв’язку|помилка зв'язку)$/.test(v)) return 'bad';
    if (/^(PAUSED|WARMING_UP|WARN|warning|warn|EXPIRED|NEEDS_LOGIN|REVIEW_BUFFER|COOLDOWN|SHADOWBAN_SUSPECTED|TRANSIENT_ERROR|TIMEOUT|CAPTCHA|VERIFY_IF_PUBLISHED|LOW_REACH|MISSING_24H|OFFLINE)$/.test(v)) return 'warn';
    if (/^(OK|HEALTHY|PASSED|VALID|ACTIVE|ONLINE|PUBLISHED|READY|EXPORTED|PROMOTED|NORMAL|DONE|RESET|QC_PASSED|активний)$/.test(v)) return 'ok';
    if (/ING$|^SCHEDULED$|^BUSY$|^RENDERED$|^налаштовано$|^DRAFT_UPLOADED$/.test(v)) return 'blue';
    return '';
  };
  // Operational messages can include database keys, file names and adapter states.
  // Keep the readable part in the UI. Identifiers have their own copy control.
  const enumKeys = new Set(Object.keys(labels).filter(k => /^[A-Z][A-Z0-9_]{2,}$/.test(k)));
  enumKeys.add('CONTENT_REJECTED');
  enumKeys.add('VERIFY_IF_PUBLISHED');
  const keyPattern = /\b(?:var|pub|src|shot|clip|acc|br|brand|topic|top|job|dev|chn|feed|fi|item|evt|ang|angle|tsk)_[a-z0-9_-]+/gi;
  FW.human = text => String(text ?? '')
    .replace(/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}\uFE0F]/gu, '')
    .replace(keyPattern, '…')
    .replace(/[a-z]:[\\/][^\n"<>]*/gi, 'локальний файл')
    .replace(/\b(?:[A-Z]{2,}_[A-Z0-9_]+|[A-Z][A-Z0-9_]{2,})\b/g, code =>
      enumKeys.has(code) ? labels[code] : /^[A-Z]{2,}_[A-Z0-9_]+$/.test(code) ? '…' : code)
    .replace(/\b[a-z][a-z0-9]+_[a-z0-9_]+\b/g, key => FW.label(key, '…'))
    .replace(/ {2,}/g, ' ')
    .trim();
  FW.errorText = e => {
    const message = String(e?.message || e || '');
    const raw = message.trim();
    if (/^[A-Z][A-Z0-9_]{2,}$/.test(raw)) return FW.label(raw, 'Не вдалося виконати дію. Перевірте журнал подій у розділі «Система і Пристрої».');
    if (/failed to fetch|networkerror/i.test(message)) return 'Немає зв’язку з фермою. Перевірте, чи запущена програма.';
    if (/lock|busy|вже виконується/i.test(message)) return 'Ферма зайнята. Дочекайтеся завершення поточної роботи.';
    if (/stale|revision|застаріл/i.test(message)) return 'Дані змінилися. Відкрийте редактор знову.';
    if (/unique|duplicate/i.test(message)) return 'Такий запис уже існує. Перевірте назву й налаштування.';
    if (/timeout|watchdog/i.test(message)) return 'Операція триває занадто довго. Спробуйте ще раз.';
    const clean = FW.human(message);
    return /[а-яіїєґ]/i.test(clean) ? clean.slice(0, 360) : 'Не вдалося виконати дію. Перевірте журнал подій у розділі «Система і Пристрої».';
  };
  FW.num = n => n == null ? '—' : Number(n).toLocaleString('uk-UA', { maximumFractionDigits: 2 });
  FW.money = n => n == null ? '—' : Number(n).toLocaleString('uk-UA', { style: 'currency', currency: 'USD' });
  FW.date = (value, opts = { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) =>
    !value || isNaN(new Date(value)) ? '—' : new Date(value).toLocaleString('uk-UA', opts);
  FW.clock = value => FW.date(value, { hour: '2-digit', minute: '2-digit' });
  FW.duration = seconds => {
    const s = Math.round(seconds);
    return s >= 0 && seconds != null ? Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0') : '—';
  };
  FW.json = (value, fallback = {}) => {
    if (typeof value !== 'string') return value || fallback;
    try { return JSON.parse(value) || fallback; } catch { return fallback; }
  };
  FW.sum = (rows, key) => rows.reduce((acc, row) => acc + (Number(row[key]) || 0), 0);
})();
