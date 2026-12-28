'use strict';
// «Налаштування»: the router of its tabs, the cards of checks they share (FW.sys) and three jobs other screens call.
(() => {
  const { el, box, small, num, get, data: D } = FW;
  const NAMES = { ffmpeg: 'FFmpeg', ffprobe: 'FFprobe', exiftool: 'ExifTool', 'yt-dlp': 'yt-dlp', git: 'Git', node: 'Node.js', uv: 'uv', fonts: 'Шрифти', camoufox: 'Camoufox', config: 'Конфігурація', '.env': 'Файл .env',
    gpu: 'Відеокарта', ctranslate2: 'Розпізнавання мови', llm: 'Основна модель', 'llm:local': 'Локальна модель', 'llm:limits': 'Межі витрат', voice: 'Озвучка', adb: 'ADB', disk: 'Диск', telegram: 'Telegram', autopilot: 'Автопілот',
    'telegram:digest': 'Щоденний звіт', tracker: 'Трекер', 'meta:instagram': 'Instagram API', 'meta:threads': 'Threads API', 'stocks:pexels': 'Pexels', 'stocks:pixabay': 'Pixabay', 'stocks:commons': 'Wikimedia Commons', 'art:fal': 'Малювання персонажів · fal.ai',
    'backup:plan': 'Розклад копій', 'backup:copy': 'Папка для копій', 'backup:sync': 'Власна команда', 'backup:restic': 'Restic', healthchecks: 'Healthchecks', keys: 'Захист ключів', research: 'Дослідження тем', scrcpy: 'scrcpy', 'whisper:vulkan': 'Whisper Vulkan', autostart: 'Автозапуск', fastembed_models: 'FastEmbed',
    'tts:kokoro': 'Kokoro · US', ppocr: 'PP-OCR', 'yt-dlp:js': 'yt-dlp · JavaScript', 'bgutil:pot': 'Помічник YouTube', singbox: 'sing-box', models_manifest: 'Перелік моделей' };
  const ORDER = [['', 'Огляд'], ['integrations', 'Підключення'], ['components', 'Компоненти і TTS'], ['storage', 'Сховище і служби'],
    ['support', 'Підтримка'], ['logs', 'Журнал'], ['build', 'Збірка та оновлення']];
  const order = () => D.setup?.managed ? [ORDER[0], ['setup', 'Встановлення'], ...ORDER.slice(1)] : ORDER; // a checkout has nothing to install
  const tabs = {};

  const label = name => {
    if (Object.hasOwn(NAMES, name)) return NAMES[name];
    if (name.startsWith('tts:')) {
      const [, engine, lang] = name.split(':');
      return ['Озвучка', lang && FW.label(lang, lang), { local: 'Piper', edge: 'Edge', kokoro: 'Kokoro' }[engine] || engine].filter(Boolean).join(' · ');
    }
    if (name.startsWith('proxy:')) return 'Проксі ' + name.slice(12).replace(/_/g, ' ');
    if (name.startsWith('dir:')) return 'Папка ' + name.slice(4);
    if (name.startsWith('model:')) return 'Модель ' + name.slice(6);
    return name.startsWith('config[') ? 'Конфігурація' : name;
  };
  // The tab where a check is shown and fixed.
  const home = name => /^(llm|voice$|stocks:|bgutil:|telegram$|tracker$|meta:|healthchecks$|research$|backup:|proxy:|keys$)/.test(name) ? 'integrations'
    : /^(disk$|autostart$)/.test(name) ? 'storage' : 'components';
  // «Google Gemini · gemini-3.5-flash»
  const model = (provider, name) => [{ gemini: 'Google Gemini', lmstudio: 'LM Studio', openai: 'OpenAI', ollama: 'Ollama' }[provider] || provider, name].filter(Boolean).join(' · ');
  const bytes = value => {
    if (!Number.isFinite(value) || value < 0) return '—';
    const unit = Math.min(4, Math.floor(Math.log2(Math.max(1, value)) / 10));
    return num(value / 1024 ** unit) + ' ' + ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'][unit];
  };

  // ---------- results of the checks ----------
  const fresh = new Map(); // repeated after a saved key: a full run that started earlier must not overwrite them
  let running = null;
  async function runDoctor() {
    try {
      const doctor = await get('doctor');
      const checks = doctor.checks.map(c => fresh.get(c.name) || c);
      D.doctor = { ...doctor, checks, has_failures: checks.some(c => c.status === 'FAIL') };
      D.doctorFailed = false;
    } catch {
      D.doctor = { checks: [], has_failures: true };
      D.doctorFailed = true;
    }
  }
  FW.diagnose = () => {
    if (!running) {
      fresh.clear();
      running = runDoctor().finally(() => { running = null; FW.emit('health'); });
      FW.emit('health');
    }
    return running;
  };
  const check = name => D.doctor?.checks?.find(c => c.name === name) || fresh.get(name);
  function applyCheck(result) {
    fresh.set(result.name, result);
    if (D.doctor) {
      const checks = D.doctor.checks.map(c => c.name === result.name ? result : c);
      const tts = D.doctor.tts?.map(row => row.kokoro?.name === result.name ? { ...row, kokoro: result } : row);
      D.doctor = { ...D.doctor, checks, tts, has_failures: checks.some(c => c.status === 'FAIL') };
    }
    FW.emit('health');
  }
  // After a changed connection: the new result of its check, then the names of models and services in the header.
  async function settled(name, reply) {
    if (reply.result?.name === name) applyCheck(reply.result);
    else if (!FW.connections.isProxy(name)) await recheck(name).catch(() => {});
    FW.load('info').then(() => FW.emit('health')).catch(() => {});
  }
  async function recheck(name) {
    const { check: result } = await get('doctor?check=' + encodeURIComponent(name));
    if (result?.name === name) applyCheck(result);
  }

  // The state of a check in plain words. A connection answers for itself: a check of the core knows only the form of a key.
  function state(name) {
    if (sys.own?.[name]) return sys.own[name].state();
    if (FW.connections.known(name)) return FW.connections.stateOf(name);
    const c = check(name);
    if (!c) return { status: '', text: D.doctor ? 'Немає даних' : 'Перевіряємо' };
    if (name === 'singbox' && c.status !== 'FAIL') {
      const live = sys.live?.singbox;
      if (live?.running) return { status: 'OK', text: live.routes ? 'Запущено · ' + num(live.routes) + ' маршр.' : 'Запущено' };
      if (c.status === 'OK') return { status: 'SKIP', text: 'Встановлено · Вимкнено' };
    }
    const text = c.status === 'OK' ? 'Готово'
      : c.status === 'WARN' ? 'Застереження' : c.status === 'FAIL' ? 'Помилка'
        : c.required ? 'Пропущено' : /не встановлено|не завантажено/i.test(c.detail) ? 'Не встановлено' : 'Вимкнено';
    return { status: c.status, text };
  }
  // A message of the core without addresses, paths and names of parameters.
  function plain(text) {
    const raw = String(text || '').replace(/\s+на https?:\/\/\S+/gi, '').replace(/\s*\((?:Get|Post) "[^)]*\)/g, '').replace(/https?:\/\/\S+/gi, 'сервер')
      .replace(/quiet=true/g, 'режим тиші').replace(/\bLLM_PROVIDER=(\w+)/g, (_, provider) => model(provider)).replace(/\bLLM_API_KEY\b/g, 'ключ моделі').replace(/\bLLM_MODEL\b/g, 'назва моделі');
    if (/cannot find|no such file|не вдається знайти/i.test(raw)) return 'Файл не знайдено';
    return FW.human(raw).replace(/^…(?=[ :])/, 'Параметр').replace(/(\d+) bytes, (\d+) ms, (\d+) words/, '$1 Б, $2 мс, слів · $3')
      .replace(/^[а-яіїєґ]/, letter => letter.toUpperCase());
  }

  // ---------- one check: a card on the page, a panel with details and its fields ----------
  // form: true shows the fields at once, false never, by default they follow the hints of the core.
  function details(name, { form, help = '' } = {}) {
    // From a card the focus returns to it, from a studio the browser returns it by itself.
    const back = panel => panel.cleanup(() => {
      const card = document.querySelector('#view-system [data-check="' + CSS.escape(name) + '"]');
      (card?.matches('button') ? card : card?.querySelector('button'))?.focus({ preventScroll: true });
    });
    if (sys.own?.[name]) return sys.openOwn(name, label(name), back);
    if (FW.connections.known(name)) return FW.integrationsForm.open(name, label(name), back);
    const panel = FW.drawer(label(name), 'module-detail');
    const summary = el('div', { class: 'stack', 'aria-live': 'polite' }), host = box('int-inline-host');
    panel.body.append(summary);
    const configurable = () => form ?? Boolean(D.doctor?.env_hints?.[name]?.length);
    const again = () => FW.btn('Перевірити', () => recheck(name), 'refresh', 'small');
    const draw = () => {
      const c = check(name), s = state(name);
      const level = sys.programs.label(name) || c && (c.required ? 'Обов’язкова перевірка' : 'Додаткова перевірка');
      keep(summary, [c, s.text, D.setup?.managed], () => [FW.row(FW.badge(s.status, s.text), level && small(level), configurable() && again()),
        help && el('p', {}, help), c && el('p', {}, plain(c.detail)), sys.programs.repair(name, s), ...sys.programs.about(name)].filter(Boolean));
      if (host.isConnected || !configurable()) return;
      panel.body.append(FW.section('Налаштувати', host));
      FW.integrationsForm.mount({ name, host, panel, onSaved: reply => settled(name, reply) });
    };
    draw();
    panel.cleanup(FW.on('health', draw));
    back(panel);
    return panel;
  }

  // Redraws a part of the page only when its data has changed: the focus and the scroll stay where they are.
  function keep(host, value, draw) {
    const mark = JSON.stringify(value);
    if (host.mark === mark) return;
    host.mark = mark;
    host.replaceChildren(...[draw()].flat());
  }

  // The card stands on the page before its result arrives and repaints itself later. note and panel (the options of
  // details) may be functions.
  function card(name, { glyph, note = '', state: say = () => state(name), action, panel } = {}) {
    const status = el('span', { class: 'check-state' }), hint = el('small');
    const main = el('button', { type: 'button', class: 'check-main', 'aria-haspopup': 'dialog',
      onclick: () => details(name, typeof panel === 'function' ? panel() : panel) }, glyph && FW.icon(glyph, 20), el('span', { class: 'check-text' }, el('strong', {}, label(name)), hint), status);
    const node = el('article', { class: 'check-card', 'data-key': name, 'data-check': name }, main, action && box('check-actions', action));
    node.paint = () => {
      const s = say();
      node.dataset.status = s.status;
      keep(status, s, () => FW.badge(s.status, s.text));
      hint.textContent = typeof note === 'function' ? note() : note;
      hint.hidden = !hint.textContent;
      main.setAttribute('aria-label', label(name) + ' · ' + s.text);
    };
    node.paint();
    return node;
  }

  // ---------- live state of the disk, the stages and the services ----------
  async function sync() {
    try {
      await FW.load('maintenance');
      sys.live = D.maintenance;
    } catch { sys.live = null; } // null: asked and failed, undefined: not asked yet
    FW.emit('health');
  }
  FW.on('tick', () => { if (!document.hidden && FW.mode === 'system' && ['', 'storage', 'components'].includes(FW.sub)) sync(); });

  const sys = FW.sys = { tabs, live: undefined, label, home, bytes, model, check, state, plain, details, settled, card, keep, sync, busy: () => Boolean(running) };

  // ---------- jobs used by the schema, the palette and the tabs ----------
  FW.backup = async () => {
    try {
      await FW.send('backup', {}, 'Бекап створено');
      D.backupFailed = false;
    } catch (error) {
      D.backupFailed = new Date().toISOString();
      throw error;
    } finally {
      await FW.refresh();
      FW.emit('health');
    }
  };
  FW.clean = async () => {
    if (!await FW.confirm('Очистити тимчасові файли?', 'Кадри тем, бекапи й активні задачі залишаться.', 'Очистити')) return;
    await FW.act('cleanup', {}, r => FW.human(r.message) || 'Очищено');
  };

  // ---------- router ----------
  let timer = 0;
  // A link leads to one card: scroll to it, focus it and outline it for two seconds. Works once per visit.
  function seek(page) {
    const wanted = FW.anchor?.trim().toLowerCase();
    if (!wanted || !page.isConnected) return;
    const target = [...page.querySelectorAll('[data-key]:not(.chip)')]
      .find(node => [node.dataset.key, label(node.dataset.key)].some(text => text.toLowerCase() === wanted));
    if (!target) {
      if (D.doctor && !running) FW.anchor = ''; // every check is on the page and none of them is the wanted one
      return;
    }
    FW.anchor = '';
    target.scrollIntoView({ block: target.offsetHeight < FW.by('main').clientHeight ? 'center' : 'start' });
    (target.matches('button, [tabindex]') ? target : target.querySelector('button')).focus({ preventScroll: true });
    clearTimeout(timer);
    document.querySelectorAll('.is-lit').forEach(node => node.classList.remove('is-lit'));
    target.classList.add('is-lit');
    timer = setTimeout(() => target.classList.remove('is-lit'), 2000);
  }
  FW.on('health', () => {
    const page = document.querySelector('#view-system .system-page');
    if (!page) return;
    page.paint?.();
    seek(page);
  });

  tabs.logs = { render: () => {
    const { filters, list } = FW.eventList();
    return { tools: filters, body: box('system-page', FW.panel(null, list)) };
  } };

  // A tab draws itself at once from what is known. Its body.paint() brings in every later result without a redraw.
  FW.views.system = async sub => {
    if (!D.setup) await FW.load('setup').catch(() => {});
    const key = order().some(([name]) => name === sub) ? sub : '';
    if (!D.doctor) FW.diagnose();
    if (!D.integrations) FW.connections.load().catch(() => {});
    const page = await tabs[key].render();
    page.body.paint?.();
    setTimeout(() => seek(page.body)); // the shell puts the page on the screen right after this function
    return { ...page, nav: FW.subnav('system', key, order()) };
  };
})();
