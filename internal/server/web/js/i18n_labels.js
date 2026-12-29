'use strict';
(() => {
  const labels = {
    PENDING: 'У черзі', TRIAGED: 'Перевірено', CLIPPED: 'Оброблено', MUTATED: 'Чекає монтажу',
    REVIEW_BUFFER: 'На перевірці', READY: 'Готово', SCHEDULED: 'Заплановано',
    EXPORTED: 'Є пакет', PUBLISHED: 'Опубліковано', ACTION_REQUIRED: 'Потрібна дія',
    NEEDS_LOGIN: 'Потрібен вхід', COOLDOWN: 'Пауза', SHADOWBAN_SUSPECTED: 'Під наглядом',
    short_40s: '40 с', rewards_70s: '70 с', by_content: 'За змістом',
    ratio_80_20: 'Кожне 5-те', always: 'Завжди', off: 'Ніколи',
    ACTIVE: 'Активний', HEALTHY: 'Норма', PAUSED: 'Пауза', BANNED: 'Заблоковано',
    WARMING_UP: 'Прогрів', VALID: 'Активна', OK: 'Усе гаразд', WARN: 'Увага',
    FAIL: 'Помилка', SKIP: 'Пропущено', UNKNOWN: 'Невідомо', EXPIRED: 'Сплив вхід',
    OFFLINE: 'Офлайн', ONLINE: 'Онлайн', BUSY: 'Зайнято', NEW: 'Нове', DISMISSED: 'Приховано',
    DOWNLOADING: 'Завантаження', TRANSCRIBING: 'Розпізнавання', CUTTING: 'Нарізка',
    SCOUTING: 'Пошук кадрів', MUTATING: 'Сценарій', RENDERING: 'Монтаж',
    RENDERED: 'Змонтовано', VALIDATING: 'Перевірка', PUBLISHING: 'Публікація', PROMOTED: 'Тему додано',
    CANCELLED: 'Скасовано', FAILED: 'Помилка', NEEDS_HUMAN: 'Потрібна перевірка', SUPERSEDED: 'Замінено',
    QUARANTINE: 'Зупинено', PASSED: 'Перевірку пройдено', RUNNING: 'У роботі',
    INVALID: 'Недійсний', NORMAL: 'Норма', NO_BASELINE: 'Замало даних',
    LOW_REACH: 'Мало переглядів', MISSING_24H: 'Немає виміру за добу', RESET: 'Захист скинуто',
    COLLECTOR_ERROR: 'Збій збору', CONTENT_REJECTED: 'Текст відхилено',
    VERIFY_IF_PUBLISHED: 'Перевірте, чи вийшло', DRAFT_UPLOADED: 'Чернетка на платформі',
    INVALID_MEDIA: 'Пошкоджене відео', PROXY_DOWN: 'Проксі недоступний',
    EXTRACTOR_OUTDATED: 'Застарілий завантажувач', TRANSIENT_ERROR: 'Тимчасовий збій',
    TIMEOUT: 'Час вичерпано', UNSUPPORTED_SOURCE: 'Тип не підтримано',
    CAPTCHA: 'Captcha', NO_DATA: 'Немає вимірів',
    IDLE: 'Очікує', DONE: 'Завершено', storyboard_hold: 'Чернетка',
    QC_PASSED: 'Перевірку пройдено', QC_FAILED: 'Брак',
    CTA_APPLIED: 'Є посилання',
    'вимкнено': 'Вимкнено', 'налаштовано': 'Налаштовано', 'активний': 'Активний',
    'помилка зв’язку': 'Помилка зв’язку', "помилка зв'язку": 'Помилка зв’язку',
    manual: 'Вручну', qc_pass: 'Після перевірки',
    manual_outbox: 'Вручну', camoufox: 'Браузер', adb_android: 'Телефон', official_api: 'Meta API',
    multi_scene: 'Монтаж', h264_amf: 'AMD', h264_nvenc: 'NVIDIA',
    bio_link: 'Профіль', search_phrase: 'Пошукова фраза', dm_keyword: 'Слово в повідомленні',
    pinned_comment: 'Коментар', link_sticker: 'Наліпка', none: 'Без заклику',
    youtube: 'YouTube', tiktok: 'TikTok', facebook: 'Facebook', instagram: 'Instagram', x: 'X', threads: 'Threads',
    private: 'Приватне', public: 'Публічне', unlisted: 'За посиланням', draft: 'Чернетка',
    'en-US': 'Англійська · США', 'en-GB': 'Англійська · Британія', 'fr-FR': 'Французька', 'uk-UA': 'Українська', 'pl-PL': 'Польська', 'es-ES': 'Іспанська',
    'de-DE': 'Німецька', 'pt-BR': 'Португальська',
    gamerpower: 'GamerPower', steam_news: 'Новини Steam', hackernews: 'Hacker News',
    reddit_json: 'Reddit', google_trends_rss: 'Google Trends', custom_rss: 'Власний RSS',
    source: 'Джерело', clip: 'Фрагмент', publication: 'Публікація', variant: 'Відео', topic: 'Тема',
    long_talking_basic: 'Фрагмент інтерв’ю', topic_autopilot: 'Відео за темою',
    info: 'Повідомлення', error: 'Помилка', warn: 'Застереження', warning: 'Застереження', debug: 'Діагностика',
    hybrid: 'Гібридний', single: 'Одна модель', local: 'Локальний', cloud: 'Хмарний',
    en: 'Англійська', uk: 'Українська', pl: 'Польська', es: 'Іспанська', de: 'Німецька', pt: 'Португальська',
    long_talking: 'Інтерв’ю', short: 'Коротке відео', long: 'Довге відео',
    STARTED: 'Розпочато', PROGRESS: 'У роботі', COMPLETED: 'Завершено', RETRY: 'Повторна спроба',
    DISABLED: 'Вимкнено', STALE: 'Дані застаріли', BLOCKED: 'Заблоковано', SKIPPED: 'Пропущено',
    REJECTED: 'Відхилено', CLEAN: 'Чистий', SENT: 'Надіслано', PROCESSING: 'Обробка',
    DOWN: 'Недоступний', ARCHIVED: 'В архіві', IN_PROGRESS: 'У роботі', FINISHED: 'Завершено',
    INGESTED: 'Завантажено', DRAFT: 'Чернетка', CANCEL: 'Скасовано'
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
  // The one-line result of a pipeline pass, see runMessage in jobs.go.
  const passResult = (_, sources, clips, videos, exported, failed) => {
    const parts = [['джерел', sources], ['фрагментів', clips], ['відео', videos], ['експортовано', exported], ['збоїв', failed]]
      .filter(([, n]) => n !== '0').map(pair => pair.join(' '));
    return parts.join(', ') || 'нових задач немає';
  };
  // Folders may contain spaces and brackets, the last part ends at the first space or bracket, so
  // the words after a path survive. «шрифти у C:\\…» loses the preposition together with the path.
  const DRIVE = String.raw`\b[a-z]:[\\/](?:(?:(?!\) )[^\\/:"<>|;,\n])+[\\/])*[^\s\\/:"<>|;,()\[\]]*`;
  const pathAfterWord = new RegExp(String.raw`\s+[ув]\s+` + DRIVE, 'gi'), pathAlone = new RegExp(DRIVE, 'gi');
  FW.human = text => String(text ?? '')
    .replace(/sources=(\d+), clips=(\d+), rendered=(\d+), exported=(\d+), failed_exports=(\d+)/, passResult)
    .replace(/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}\uFE0F]/gu, '')
    .replace(keyPattern, '…')
    .replace(pathAfterWord, '')
    .replace(pathAlone, path => /\.\w+$/.test(path) ? 'локальний файл' : 'локальна папка')
    .replace(/(?:[\w.-]+\\)+[\w.-]+/g, 'локальний файл')
    .replace(/\s*\[bundled\]/g, '')
    .replace(/(\d)\.(\d+) GB\b/g, '$1,$2 ГБ').replace(/(\d) GB\b/g, '$1 ГБ')
    .replace(/\b(?:[A-Z]{2,}_[A-Z0-9_]+|[A-Z][A-Z0-9_]{2,})\b/g, code =>
      enumKeys.has(code) ? labels[code] : /^[A-Z]{2,}_[A-Z0-9_]+$/.test(code) ? '…' : code)
    .replace(/(?<![@.\w])[a-z][a-z0-9]+_[a-z0-9_]+\b/g, key => FW.label(key, '…'))
    // What is left of removed identifiers: «(…, 8 сцен)», «(…)», «збережено: …».
    .replace(/\(…,\s*/g, '(').replace(/,\s*…\)/g, ')').replace(/\s*\(…\)/g, '').replace(/:\s*…$/, '')
    .replace(/ {2,}/g, ' ')
    .trim();
  FW.errorText = e => {
    const message = String(e?.message || e || '');
    const raw = message.trim();
    if (/^[A-Z][A-Z0-9_]{2,}$/.test(raw)) return FW.label(raw, 'Не вдалося. Деталі в журналі.');
    if (/failed to fetch|networkerror/i.test(message)) return 'Немає зв’язку з фермою';
    if (/\block\b|\bbusy\b|вже виконується/i.test(message)) return 'Ферма зайнята іншою задачею';
    if (/stale|revision|застаріл/i.test(message)) return 'Дані змінилися, відкрийте знову';
    if (/unique|duplicate/i.test(message)) return 'Такий запис уже є';
    if (/timeout|watchdog/i.test(message)) return 'Час очікування вичерпано';
    const clean = FW.human(message);
    return /[а-яіїєґ]/i.test(clean) ? clean.charAt(0).toUpperCase() + clean.slice(1, 360) : 'Не вдалося. Деталі в журналі.';
  };
  FW.num = n => n == null ? '—' : Number(n).toLocaleString('uk-UA', { maximumFractionDigits: 2 });
  FW.money = n => n == null ? '—' : Number(n).toLocaleString('uk-UA', { style: 'currency', currency: 'USD' });
  FW.date = (value, opts = { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) =>
    !value || isNaN(new Date(value)) ? '—' : new Date(value).toLocaleString('uk-UA', opts);
  FW.clock = value => FW.date(value, { hour: '2-digit', minute: '2-digit' });
  // «сьогодні 14:30», «завтра 09:10», «18 груд., 12:00»
  FW.when = value => {
    const at = new Date(value);
    if (!value || isNaN(at)) return '—';
    const day = new Date(at).setHours(0, 0, 0, 0), today = new Date().setHours(0, 0, 0, 0);
    const name = { 0: 'сьогодні ', 1: 'завтра ', '-1': 'учора ' }[Math.round((day - today) / 86400000)];
    return name ? name + FW.clock(at) : FW.date(at);
  };
  // A post has the hour of its channel. Here the clock of this PC is shown, and it says so when the two differ.
  FW.postTime = p => {
    const at = new Date(p?.scheduled_at), brand = (FW.data?.brands || []).find(b => b.id === (p?.brand_id || FW.accountBrand?.(p?.account_id)));
    if (isNaN(at) || !brand?.target_timezone) return FW.when(p?.scheduled_at);
    const wall = timeZone => at.toLocaleString('sv-SE', { timeZone });
    return FW.when(at) + (wall(brand.target_timezone) === wall(undefined) ? '' : ', час ПК');
  };
  // The real size of the shown frame, never the size it was ordered in.
  FW.frameSize = video => video.videoWidth ? video.videoWidth + ' × ' + video.videoHeight : '';
  FW.plural = (n, one, few, many) => {
    const a = Math.abs(n) % 100, b = a % 10;
    return a > 10 && a < 20 ? many : b === 1 ? one : b > 1 && b < 5 ? few : many;
  };
  FW.count = (n, one, few, many) => FW.num(n) + ' ' + FW.plural(n, one, few, many);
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
