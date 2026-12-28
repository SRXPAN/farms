'use strict';
// «Компоненти і TTS»: every program, model and folder the core checks, and the voices by language.
(() => {
  const { el, box, small, data: D, sys } = FW;
  const GROUPS = [
    ['Медіа і браузер', { camoufox: 'Браузер для входу і публікації', ffmpeg: 'Монтує та кодує відео', ffprobe: 'Читає довжину й розмір відео', exiftool: 'Прибирає приховані дані з файлів', 'yt-dlp': 'Завантажує відео за посиланням',
      'yt-dlp:js': 'Потрібен для відео з YouTube', fonts: 'Написи та субтитри у кадрі', ppocr: 'Знаходить чужі написи у кадрі' }],
    ['Відеокарта і моделі', { gpu: 'Прискорює монтаж і розпізнавання', ctranslate2: 'Перетворює мову на текст', fastembed_models: 'Шукає схожі теми й тексти' }],
    ['Телефони · за потреби', { adb: 'Зв’язок із телефонами', scrcpy: 'Екран телефона на комп’ютері', singbox: 'Проксі для телефонів' }],
    ['Експериментальне', { 'whisper:vulkan': 'Розпізнає мову на відеокарті' }],
    ['Програма', { config: 'Значення параметрів', '.env': 'Файл із ключами й параметрами', autopilot: 'Цикл і захист каналів', 'telegram:digest': 'Коли приходить звіт', uv: 'Запускає допоміжні програми',
      git: 'Потрібен для оновлень', node: 'Потрібен для завантажень' }]
  ];
  const FILTERS = [['all', 'Усі', () => true], ['bad', 'Проблеми', s => ['FAIL', 'WARN'].includes(s)], ['off', 'Вимкнено', s => s === 'SKIP']];
  let filter = 'all';

  // ---------- voices ----------
  const MARK = { OK: 'check', WARN: 'alert', FAIL: 'close', SKIP: 'pause' };
  function voiceButton(c) {
    const hint = sys.label(c.name) + ' · ' + sys.state(c.name).text;
    return el('button', { type: 'button', class: 'voice-check ' + FW.tone(c.status), 'data-key': c.name, 'data-check': c.name, 'data-status': c.status,
      title: hint, 'aria-label': hint, 'aria-haspopup': 'dialog', onclick: () => sys.details(c.name) }, el('span', { class: 'check-mark' }, FW.icon(MARK[c.status], 14)));
  }
  const ENGINES = ['Edge', 'Piper', 'Kokoro'];
  const voices = () => (D.doctor?.tts || []).flatMap(row => ENGINES.map(engine => row[engine.toLowerCase()])).filter(Boolean);
  const matrix = () => {
    const rows = D.doctor?.tts || [];
    if (!rows.length) return small(D.doctor ? 'Немає даних' : 'Перевіряємо голоси');
    return [el('table', { 'aria-label': 'Перевірка озвучення' },
      el('thead', {}, el('tr', {}, ['Мова', ...ENGINES].map(title => el('th', { scope: 'col' }, title)))),
      el('tbody', {}, rows.map(row => el('tr', {}, el('th', { scope: 'row', title: FW.label(row.language) }, row.region_code, small(row.language)),
        ENGINES.map(engine => row[engine.toLowerCase()]).map(c => el('td', {}, c ? voiceButton(c) : el('span', { title: 'Без перевірки' }, '—'))))))),
    small('— Без перевірки')];
  };

  // ---------- modules ----------
  function modules() {
    const cards = new Map(), grids = GROUPS.map(() => box('check-grid small'));
    const add = (name, group, note = '') => {
      cards.set(name, sys.card(name, { note }));
      grids[group].append(cards.get(name));
    };
    GROUPS.forEach(([, names], i) => Object.entries(names).forEach(([name, note]) => add(name, i, note)));
    const sections = GROUPS.map(([title], i) => FW.section(title, grids[i]));
    const chips = box('sys-filters');
    const paint = () => {
      const shown = new Set(voices().map(c => c.name));
      // Folders, weights and anything the core learns to check later get a card here too: no result is ever lost.
      for (const { name } of D.doctor?.checks || []) {
        if (!cards.has(name) && !shown.has(name) && sys.home(name) === 'components') {
          add(name, name.startsWith('tts:') ? 0 : name.startsWith('model') ? 1 : GROUPS.length - 1, name.startsWith('dir:') ? 'Тут програма зберігає свої файли' : '');
        }
      }
      const all = [...cards.values()];
      all.forEach(c => c.paint());
      const counts = FILTERS.map(([key, title, test]) => ({ key, label: title, count: all.filter(c => test(c.dataset.status)).length }));
      if (!counts.find(c => c.key === filter).count) filter = 'all';
      const apply = () => {
        const test = FILTERS.find(([key]) => key === filter)[2];
        all.forEach(c => { c.hidden = !test(c.dataset.status); });
        sections.forEach((section, i) => { section.hidden = ![...grids[i].children].some(c => !c.hidden); });
      };
      sys.keep(chips, counts, () => FW.segments(counts, filter, key => { filter = key; apply(); }, 'Стан модулів'));
      apply();
    };
    return { body: el('section', { class: 'sys-group' }, el('header', { class: 'pg-head' }, el('h2', {}, 'Модулі'), chips), box('module-groups', sections)), paint };
  }

  sys.tabs.components = { render() {
    if (FW.anchor) filter = 'all'; // the wanted card may be outside of the last filter
    const list = modules(), table = box('stack');
    const body = box('system-page system-report', list.body, el('section', { class: 'sys-card voice-matrix', 'data-key': 'tts', tabindex: -1 }, el('h2', {}, 'Озвучення'), table));
    body.paint = () => {
      list.paint();
      sys.keep(table, [D.doctor?.tts, !D.doctor], matrix);
    };
    sys.sync();
    return { body };
  } };
})();
