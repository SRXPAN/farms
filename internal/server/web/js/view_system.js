'use strict';
// System mode: diagnostics, disk, backups and the full journal.
(() => {
  const { el, box, btn, small, num, get, data: D } = FW;
  const NAMES = { ffmpeg: 'FFmpeg', ffprobe: 'FFprobe', exiftool: 'ExifTool', git: 'Git', node: 'Node.js', fonts: 'Шрифти', camoufox: 'Camoufox', config: 'Конфігурація',
    gpu: 'Відеокарта', ctranslate2: 'Розпізнавання мови', llm: 'Основна модель', 'llm:local': 'Локальна модель', adb: 'ADB', disk: 'Диск', telegram: 'Telegram', autopilot: 'Автопілот',
    'telegram:digest': 'Щоденний звіт', tracker: 'Трекер', 'meta:instagram': 'Instagram API', 'meta:threads': 'Threads API', 'stocks:pexels': 'Pexels', 'stocks:pixabay': 'Pixabay',
    'backup:sync': 'Зовнішній бекап', 'backup:restic': 'Бекап Restic', healthchecks: 'Healthchecks', scrcpy: 'scrcpy', 'whisper:vulkan': 'Whisper Vulkan', autostart: 'Автозапуск', fastembed_models: 'FastEmbed', 'tts:kokoro': 'Kokoro · US', ppocr: 'Написи · PP-OCR', 'yt-dlp:js': 'yt-dlp · JavaScript', 'bgutil:pot': 'PO-token (bgutil)', singbox: 'sing-box' };
  const GROUPS = ['Медіа', 'Моделі та джерела', 'Публікація', 'Сховище', 'Система'];
  const CORE = [
    ['collect', 'Збір', 'download'], ['produce', 'Виробництво', 'film'],
    ['publish', 'Публікація', 'send'], ['gpu', 'GPU Lock', 'bolt']
  ];
  const BUCKETS = [['cache', 'Кеш'], ['footage', 'Футажі'], ['profiles', 'Профілі'], ['backups', 'Бекапи'], ['other', 'Інше']];
  const bytes = value => {
    if (!Number.isFinite(value) || value < 0) return '—';
    const unit = Math.min(4, Math.floor(Math.log2(Math.max(1, value)) / 10));
    return num(value / 1024 ** unit) + ' ' + ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'][unit];
  };

  function storageChart(usage, total) {
    const bar = FW.svg('svg', { class: 'storage-bar', width: '100%', height: 12, 'aria-hidden': 'true' });
    const legend = box('storage-legend');
    let offset = 0;
    for (const [key, title] of BUCKETS) {
      const share = total ? usage[key] / total * 100 : 0;
      const hint = title + ' · ' + bytes(usage[key]) + ' · ' + num(share) + '%';
      bar.append(FW.svg('rect', { x: offset + '%', width: share + '%', height: '100%', 'data-bucket': key }, FW.svg('title', {}, hint)));
      legend.append(el('div', { 'data-bucket': key, title: hint }, small(title), el('strong', {}, bytes(usage[key]))));
      offset += share;
    }
    return [bar, legend];
  }

  function paintStorage(panel, snapshot) {
    const usage = snapshot?.bytes;
    const valid = usage && BUCKETS.every(([key]) => Number.isFinite(usage[key]) && usage[key] >= 0);
    const total = valid ? BUCKETS.reduce((sum, [key]) => sum + usage[key], 0) : null;
    panel.nextScan = Date.now() + (valid ? 30000 : 10000);
    panel.querySelector('.storage-total').textContent = bytes(total);
    panel.querySelector('.storage-time').textContent = valid ? 'Замір о ' + FW.clock(snapshot.measured_at) : '';
    panel.querySelector('.storage-chart').replaceChildren(...(valid ? storageChart(usage, total) : [
      FW.row(small('Розмір недоступний'), btn('Повторити', () => scan(panel), 'refresh', 'small'))
    ]));
  }
  async function scan(panel) {
    panel.nextScan = Infinity;
    const request = panel.scan = get('maintenance/storage');
    const snapshot = await request.catch(() => null);
    if (request === panel.scan) paintStorage(panel, snapshot);
  }
  async function clearCache(panel) {
    if (!await FW.confirm('Очистити тимчасові?', 'Видалити лише JSON-файли кешу завершених задач? Футажі, профілі й бекапи залишаться.', 'Очистити тимчасові', true)) return;
    try {
      await FW.send('maintenance/cache', {}, r => 'Видалено ' + FW.count(r.files, 'файл', 'файли', 'файлів') + ' · ' + bytes(r.bytes));
    } finally {
      if (panel.isConnected) await Promise.all([scan(panel), syncLive(panel)]);
    }
  }

  function cockpit(m, snapshot) {
    const tiles = CORE.map(([key, title, glyph]) => el('div', { class: 'sys-card core-tile', 'data-stage': key,
      title: key === 'gpu' ? 'Блокування GPU в поточному процесі' : null },
      box('core-icon', FW.icon(glyph, 19)), el('strong', {}, title), el('small', { role: 'status' })));
    const panel = box('system-cockpit', box('sys-card storage-panel',
      box('split', box('storage-heading', el('h2', {}, 'Робочі папки'), el('strong', { class: 'storage-total' })),
        btn('Очистити тимчасові', () => clearCache(panel), 'trash', 'cache-clear')),
      box('storage-chart'),
      box('split storage-meta', el('small', { class: 'volume-free' }), el('small', { class: 'storage-time' })),
      el('small', { class: 'storage-scope' }, 'Тимчасові задачі · БД і футажі збережені')),
      box('core-tiles', tiles));
    paintStorage(panel, snapshot);
    paintLive(panel, m);
    return panel;
  }

  function paintLive(panel, m) {
    const free = panel.querySelector('.volume-free');
    free.textContent = m ? 'Вільно на диску · ' + num(m.free_gb) + ' ГБ' : 'Диск недоступний';
    free.classList.toggle('bad', !!m?.blocked);
    for (const tile of panel.querySelectorAll('.core-tile')) {
      const gpu = tile.dataset.stage === 'gpu';
      const stage = m?.leases_known ? m.stage_leases?.find(l => l.stage === tile.dataset.stage) : null;
      const active = gpu ? m?.gpu_lock?.active : stage?.active;
      const state = active == null ? 'unknown' : active ? 'active' : 'idle';
      if (tile.dataset.state === state) continue;
      tile.dataset.state = state;
      tile.querySelector('small').textContent = active == null ? 'Немає даних' : gpu ? active ? 'Зайнято' : 'Вільно' : active ? 'У роботі' : 'Очікує';
    }
  }
  async function maintenance() {
    try { await FW.load('maintenance'); return D.maintenance; }
    catch { return null; }
  }
  async function syncLive(panel) {
    const m = await maintenance();
    if (!panel.isConnected) return;
    paintLive(panel, m);
    FW.emit('health');
  }
  FW.on('tick', () => {
    if (document.hidden || FW.mode !== 'system') return;
    const panel = document.querySelector('#view-system:not([hidden]) .system-cockpit');
    if (!panel) return;
    syncLive(panel);
    if (Date.now() >= panel.nextScan) scan(panel);
  });

  function checkLabel(name) {
    if (Object.hasOwn(NAMES, name)) return NAMES[name];
    if (name.startsWith('tts:')) {
      const [, engine, lang] = name.split(':');
      return ['Озвучка', lang && FW.label(lang, lang), { local: 'Piper', edge: 'Edge' }[engine] || engine].filter(Boolean).join(' · ');
    }
    if (name.startsWith('dir:')) return 'Папка ' + name.slice(4);
    return name.startsWith('config[') ? 'Конфігурація' : name;
  }
  function categoryOf(name) {
    if (/^(ffmpeg|ffprobe|exiftool|yt-dlp|ppocr|bgutil:|fonts|gpu|ctranslate2|tts:)/.test(name)) return GROUPS[0];
    if (/^(llm|stocks:)/.test(name)) return GROUPS[1];
    if (/^(camoufox|adb|scrcpy|singbox|meta:|tracker|telegram)/.test(name)) return GROUPS[2];
    return /^(disk|backup:|dir:)/.test(name) ? GROUPS[3] : GROUPS[4];
  }

  FW.diagnose = async () => {
    try {
      D.doctor = await get('doctor');
      D.doctorFailed = false;
    } catch {
      D.doctor = { checks: [], has_failures: true };
      D.doctorFailed = true;
    }
    FW.emit('health');
  };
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

  const STATUS = { OK: ['Готово', 'check'], WARN: ['Застереження', 'alert'], FAIL: ['Помилка', 'close'], SKIP: ['Вимкнено', 'pause'] };
  const hints = name => (D.doctor?.env_hints?.[name] || []).filter(key => /^[A-Z][A-Z0-9_]*$/.test(key));
  const result = c => c.status === 'SKIP' && c.required ? 'Пропущено' : STATUS[c.status][0];
  function singboxInfo(c) {
    const sb = D.maintenance?.singbox;
    if (sb?.running) return { status: 'OK', text: 'Запущено', detail: sb.routes ? 'Запущено · ' + num(sb.routes) + ' маршр.' : 'Запущено' };
    if (c.status === 'OK') return { status: 'SKIP', text: 'Встановлено · Вимкнено', detail: 'Встановлено · Вимкнено' };
    return { status: c.status, text: result(c), detail: result(c) };
  }
  const effectiveStatus = c => c.name === 'singbox' ? singboxInfo(c).status : c.status;

  function applyCheck(check) {
    const doctor = D.doctor;
    if (!check?.name || !doctor?.checks?.some(c => c.name === check.name)) return check;
    const checks = doctor.checks.map(c => c.name === check.name ? check : c);
    const tts = doctor.tts?.map(row => row.kokoro?.name === check.name ? { ...row, kokoro: check } : row);
    D.doctor = { ...doctor, checks, tts, has_failures: checks.some(c => c.status === 'FAIL') };
    FW.emit('health');
    return check;
  }

  async function recheck(name) {
    const { check } = await get('doctor?check=' + encodeURIComponent(name));
    if (check?.name !== name || !D.doctor?.checks?.some(c => c.name === name)) throw Error('Оновіть діагностику');
    return applyCheck(check);
  }

  function openConfig(c) {
    FW.integrationsForm.open({
      checkName: c.name,
      title: 'Налаштувати · ' + checkLabel(c.name),
      subtitle: c.detail ? FW.human(String(c.detail)) : '',
      onSaved: res => {
        if (res?.result?.name === c.name) applyCheck(res.result);
        else recheck(c.name).catch(() => {});
      }
    });
  }

  function details(c) {
    const panel = FW.drawer(checkLabel(c.name), 'module-detail');
    const summary = el('div', { class: 'stack', 'aria-live': 'polite' });
    const describe = check => {
      const info = check.name === 'singbox' ? singboxInfo(check) : null;
      const status = info ? info.status : check.status;
      const badgeText = info ? info.detail : result(check);
      const raw = String(check.detail || '').replace(/https?:\/\/\S+/gi, 'сервер').replace(/quiet=true/g, 'режим тиші');
      const text = /cannot find|no such file|не вдається знайти/i.test(raw) ? 'Файл не знайдено' : FW.human(raw);
      summary.replaceChildren(FW.row(FW.badge(status, badgeText), small(check.required ? 'Обов’язкова перевірка' : 'Додаткова перевірка')),
        el('p', {}, text.replace(/^… /, 'Параметр ').replace(/(\d+) bytes, (\d+) ms, (\d+) words/, '$1 Б, $2 мс, слів · $3')));
    };
    describe(c);
    panel.body.append(summary);
    const keys = hints(c.name);
    if (!keys.length) return;
    const formHost = box('int-inline-host');
    panel.body.append(FW.section('Налаштувати', formHost));
    panel.cleanup(() => {
      const target = document.querySelector('#view-system [data-check="' + CSS.escape(c.name) + '"]');
      (target?.matches('button') ? target : target?.querySelector('button'))?.focus({ preventScroll: true });
    });
    FW.integrationsForm.mount({
      checkName: c.name,
      title: checkLabel(c.name),
      bodyHost: formHost,
      footHost: panel.foot,
      cancelLabel: 'Закрити',
      showStatus: false,
      panel,
      onSaved: async res => {
        const check = res?.result?.name === c.name ? applyCheck(res.result) : await recheck(c.name);
        describe(check);
      }
    });
  }

  function checkButton(c, voice = false) {
    const info = !voice && c.name === 'singbox' ? singboxInfo(c) : null;
    const status = info ? info.status : c.status;
    const label = checkLabel(c.name), hint = label + ' · ' + (info ? info.detail : result(c));
    const mark = el('span', { class: 'check-mark' }, FW.icon(STATUS[status][1], 14));
    if (voice) {
      return el('button', { type: 'button', class: 'voice-check ' + FW.tone(status), 'data-check': c.name,
        'data-status': status, title: hint, 'aria-label': hint, 'aria-haspopup': 'dialog', onclick: () => details(c) }, mark);
    }
    const configurable = hints(c.name).length > 0;
    const text = info ? el('span', { class: 'check-label' }, el('span', {}, label), el('small', { class: 'check-sub' }, info.text))
      : el('span', {}, label);
    const main = el('button', { type: 'button', class: 'check-main', 'aria-label': hint, 'aria-haspopup': 'dialog',
      onclick: () => details(c) }, mark, text, !configurable && FW.icon('right', 14));
    const envBtn = configurable && el('button', { type: 'button', class: 'btn small icon-only ghost check-env',
      title: 'Налаштувати', 'aria-label': 'Налаштувати · ' + label, 'aria-haspopup': 'dialog',
      onclick: () => openConfig(c) }, FW.icon('settings', 14));
    return el('div', { class: 'check-row ' + FW.tone(status), 'data-check': c.name, 'data-status': status, title: hint },
      main, envBtn);
  }

  function voiceMatrix() {
    const engines = ['Edge', 'Piper', 'Kokoro'];
    const rows = (D.doctor.tts || []).map(row => el('tr', {},
      el('th', { scope: 'row', title: FW.label(row.language) }, row.region_code, el('small', {}, row.language)),
      engines.map(engine => {
        const c = row[engine.toLowerCase()];
        return el('td', {}, c ? checkButton(c, true) : el('span', { title: 'Без перевірки' }, '—'));
      })));
    return box('sys-card voice-matrix', FW.row(FW.icon('mic', 17), el('h2', {}, 'Озвучення')),
      rows.length ? el('table', { 'aria-label': 'Перевірка озвучення' },
        el('thead', {}, el('tr', {}, ['Мова', ...engines].map(title => el('th', { scope: 'col' }, title)))), el('tbody', {}, rows)) : small('Немає даних'),
      small('— Без перевірки'));
  }

  function modules(checks, selected) {
    const grid = box('module-groups'), filters = box('module-filters');
    const rank = { FAIL: 0, WARN: 1, SKIP: 2, OK: 3 };
    const choices = [
      ['Усі', checks],
      ['Проблеми', checks.filter(c => rank[effectiveStatus(c)] < 2)],
      ['Вимкнено', checks.filter(c => effectiveStatus(c) === 'SKIP')]
    ];
    const show = index => {
      const items = choices[index][1];
      [...filters.children].forEach((b, i) => b.setAttribute('aria-pressed', String(i === index)));
      grid.replaceChildren();
      for (const group of GROUPS) {
        const list = items.filter(c => categoryOf(c.name) === group)
          .sort((a, b) => rank[effectiveStatus(a)] - rank[effectiveStatus(b)]);
        if (list.length) grid.append(FW.section(group, box('module-tiles', list.map(c => checkButton(c)))));
      }
    };
    choices.forEach(([label, items], i) => filters.append(el('button', { type: 'button', 'data-filter': i, disabled: !items.length, onclick: () => show(i) },
      label, el('span', {}, num(items.length)))));
    show(choices[selected][1].length ? selected : 0);
    return box('sys-card modules', box('split', el('h2', {}, 'Модулі'), filters), grid);
  }

  function doctorPage(info) {
    const build = [info.version, info.git_commit, info.vcs_modified && 'локальні зміни'].filter(Boolean).join(' · ');
    const buildInfo = box('sys-card build-info', FW.row(FW.icon('layers', 17), el('h2', {}, 'Збірка')),
      FW.values({ Версія: build || 'dev', 'База даних': info.db_migration, Модель: [info.llm_provider, info.llm_model].filter(Boolean).join(' / '),
        'Локальна модель': info.local_llm_model, Обладнання: info.hardware_device, Кодер: info.ffmpeg_encoder }),
      // Inside Frankenstein.exe (?shell=1) the app's own settings page rebuilds and restarts the core.
      new URLSearchParams(location.search).get('shell') === '1' &&
        btn('Оновити програму', () => { location.href = 'http://tauri.localhost/settings.html'; }, 'refresh'));
    const report = box('system-report');
    report.draw = () => {
      report.doctor = D.doctor;
      report.singboxRunning = Boolean(D.maintenance?.singbox?.running);
      if (!D.doctor) return report.replaceChildren(FW.skeleton(3, 'Перевіряємо програму. Це триває кілька секунд.'));
      const checks = D.doctor.checks.filter(c => !c.name.startsWith('tts:'));
      const selected = Number(report.querySelector('[data-filter][aria-pressed=true]')?.dataset.filter) || 0;
      report.replaceChildren(checks.length ? modules(checks, selected) : FW.callout('Діагностика недоступна', 'bad'), FW.stack(voiceMatrix(), buildInfo, FW.systemExtras?.changelogCard()));
    };
    report.draw();
    return FW.stack(!!info.config_errors?.length && FW.callout(info.config_errors.map(FW.human).join(' · '), 'bad'), report);
  }
  FW.on('health', () => {
    const report = document.querySelector('#view-system .system-report');
    const sbRunning = Boolean(D.maintenance?.singbox?.running);
    if (report && (report.doctor !== D.doctor || report.singboxRunning !== sbRunning)) report.draw();
  });

  async function toggleService(svc, action) {
    const label = svc === 'watchdog' ? 'Watchdog' : 'sing-box';
    try {
      await FW.send('maintenance/' + svc, { action }, label + (action === 'start' ? ' запущено' : ' зупинено'));
    } finally {
      await FW.load('maintenance').catch(() => {});
      FW.emit('health');
      await FW.refresh().catch(() => {});
    }
  }
  async function restoreBackup(snap) {
    if (!snap?.name) return;
    if (!await FW.confirm('Відновити бекап?', 'Базу даних буде повернуто до знімка ' + FW.when(snap.at) + '. Перед цим створиться страхувальна копія.', 'Відновити', true)) return;
    try {
      await FW.send('maintenance/backup/restore', { name: snap.name }, r => r.message || 'Бекап відновлено');
    } finally {
      await FW.load('maintenance').catch(() => {});
      FW.emit('health');
      await FW.refresh().catch(() => {});
    }
  }

  function servicePage(m) {
    if (!m) return FW.empty('Стан служб недоступний', btn('Оновити', FW.refresh, 'refresh'));
    const free = m.free_gb, total = m.total_gb;
    const next = D['zero-touch']?.next_digest;
    const head = (title, glyph, ...end) => FW.panelHead({ title, glyph, actions: end });
    const dot = on => el('i', { class: 'dot' + (on ? ' ok' : '') });
    const wdOn = Boolean(m.watchdog?.active), sbOn = Boolean(m.singbox?.running);
    const wdNote = wdOn ? (m.watchdog.last_ok_utc ? 'Працює · ' + FW.when(m.watchdog.last_ok_utc) : 'Працює') : 'Вимкнено';
    const sbNote = sbOn ? (m.singbox.routes ? 'Запущено · ' + num(m.singbox.routes) + ' маршр.' : 'Запущено')
      : m.singbox?.binary_installed ? 'Встановлено · Вимкнено' : 'Вимкнено';
    const as = m.autostart || {}, asOn = as.mode && as.mode !== 'none', asLabel = as.label || 'Не налаштовано';
    const asBadge = as.warning ? FW.badge('WARN', 'Конфлікт') : as.headless ? FW.badge('SKIP', 'Без GUI') : asOn ? FW.badge('OK', 'З сесією') : FW.badge('SKIP', 'Немає');
    const asNote = el('small', { class: 'ellipsis', title: as.warning || as.detail || asLabel }, as.warning ? asLabel + ' · конфлікт автозапусків' : asLabel);
    return box('system-service',
      FW.section(head('Диск', 'folder', btn('Очистити', FW.clean)),
        el('progress', { class: m.blocked ? 'bad' : free < m.min_free_gb * 1.5 ? 'warn' : 'ok', max: 100, value: total ? 100 * free / total : 0, 'aria-label': 'Вільне місце' }),
        small(`Вільно ${num(free)} з ${num(total)} ГБ, поріг ${num(m.min_free_gb)} ГБ`)),
      FW.section(head('Бекапи', 'download',
        btn('Відкрити папку', () => FW.send('maintenance/backup/open', {}, r => r.message || 'Відкрито папку backups'), 'folder', 'small'),
        btn('Створити бекап', FW.backup)),
        m.backups?.length ? FW.lines(m.backups.map(b => FW.line(null, FW.when(b.at), bytes(b.bytes),
          b.name && btn('Відновити', () => restoreBackup(b), 'reset', 'small')))) : FW.none()),
      FW.section(head('Служби', 'settings'), FW.lines(
        FW.line(el('i', { class: 'dot' + (as.warning ? ' warn' : asOn ? ' ok' : '') }), 'Автозапуск', asNote, asBadge),
        FW.line(dot(wdOn), 'Watchdog', wdNote, btn(wdOn ? 'Зупинити' : 'Запустити', () => toggleService('watchdog', wdOn ? 'stop' : 'start'), wdOn ? 'pause' : 'play', 'small')),
        FW.line(dot(sbOn), 'sing-box', sbNote, btn(sbOn ? 'Зупинити' : 'Запустити', () => toggleService('singbox', sbOn ? 'stop' : 'start'), sbOn ? 'pause' : 'play', 'small')))),
      FW.section(head('Telegram', 'send', FW.badge(m.telegram || 'вимкнено'),
        btn('Тест сповіщення', () => FW.send('maintenance/telegram/test', {}, r => r.message || 'Тестове сповіщення надіслано'), 'send', 'small')),
        next && small('Звіт ' + FW.when(next))),
      FW.systemExtras?.cleanupCard());
  }

  FW.views.system = async sub => {
    // A newcomer gets the settings and the check of the program; the rest belongs to the expert mode.
    const nav = FW.subnav('system', sub, [['', 'Загальні'], ['checks', 'Діагностика'], ['maintenance', 'Обслуговування'], ['logs', 'Журнал']]
      .filter(([route]) => FW.expert() || ['', 'checks', sub].includes(route)));
    if (!sub) return { nav, body: await FW.settingsPage(openConfig) };
    if (sub === 'logs') {
      const { filters, list } = FW.eventList();
      return { nav, tools: filters, body: FW.panel({ title: 'Події', glyph: 'flow' }, list) };
    }
    const service = sub === 'maintenance';
    if (!D.doctor) FW.diagnose(); // slow: the report fills in when it arrives
    const [m, storage] = await Promise.all([maintenance(), get('maintenance/storage').catch(() => null), FW.load(service ? 'zero-touch' : 'info')]);
    const body = box('stack system-page', cockpit(m, storage), service ? servicePage(m) : doctorPage(D.info || {}));
    if (service) return { nav, body };
    const test = target => async () => {
      const r = (await FW.send('llm/test', { target }))?.result || {};
      FW.toast(`${r.model || 'Модель'} · ${num(r.latency_ms)} мс`);
    };
    const local = D.info?.llm_routing_mode === 'hybrid' || D.info?.local_llm_base_url;
    return { nav, body, tools: [btn('Тест моделі', test('primary')), local && btn('Тест локальної', test('local')),
      btn('Перевірити', async () => { await FW.diagnose(); await FW.refresh(); }, 'refresh')].filter(Boolean) };
  };
})();
