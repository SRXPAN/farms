'use strict';
(() => {
  const { el, box, row, stack, small, btn, primary, badge, callout, empty, subnav, detail, values, copy, confirm, num, date, get, load, data: D } = FW;

  const CHECK_NAMES = {
    ffmpeg: 'FFmpeg (відео)',
    ffprobe: 'FFprobe (аналіз медіа)',
    exiftool: 'ExifTool (метадані)',
    'yt-dlp': 'yt-dlp (завантажувач)',
    uv: 'uv (Python-середовище)',
    git: 'Git',
    node: 'Node.js',
    fonts: 'Шрифти субтитрів',
    camoufox: 'Браузер Camoufox',
    '.env': 'Файл налаштувань (.env)',
    config: 'Перевірка конфігурації',
    gpu: 'Відеокарта (GPU)',
    ctranslate2: 'Розпізнавання мови (CTranslate2)',
    llm: 'Основна AI-модель',
    'llm:local': 'Локальна AI-модель',
    adb: 'Android Debug Bridge (ADB)',
    scrcpy: 'Екран смартфонів (scrcpy)',
    disk: 'Місце на диску (Disk Guard)',
    telegram: 'Telegram-бот',
    autopilot: 'Автопілот',
    'telegram:digest': 'Щоденний звіт у Telegram',
    tracker: 'Трекер переходів',
    'meta:instagram': 'Meta API · Instagram',
    'meta:threads': 'Meta API · Threads',
    'stocks:pexels': 'Фото/відео база Pexels',
    'stocks:pixabay': 'Фото/відео база Pixabay',
    'backup:sync': 'Зовнішня синхронізація бекапів',
    'tts:kokoro': 'Синтез мови Kokoro'
  };

  const checkLabel = FW.checkLabel = name => {
    if (Object.hasOwn(CHECK_NAMES, name)) return CHECK_NAMES[name];
    if (name.startsWith('tts:')) {
      const [, engine, lang] = name.split(':');
      const provider = engine === 'local' ? 'Piper' : engine === 'edge' ? 'Edge' : engine;
      return ['Озвучка', lang && FW.label(lang, lang), provider].filter(Boolean).join(' · ');
    }
    if (name.startsWith('dir:')) return 'Папка · ' + name.slice(4);
    if (name.startsWith('config[')) return 'Параметр конфігурації';
    return FW.human(name) || 'Інша перевірка';
  };

  function categoryOf(name) {
    if (/^(ffmpeg|ffprobe|exiftool|yt-dlp|fonts|gpu|ctranslate2|tts:)/.test(name)) return 'Відео та Звук';
    if (/^(llm|stocks:)/.test(name)) return 'ШІ-моделі';
    if (/^(camoufox|adb|scrcpy|meta:|tracker|telegram)/.test(name)) return 'Публікація';
    if (/^(disk|backup:|dir:)/.test(name)) return 'Диск і Бекапи';
    return 'Інше';
  }

  FW.diagnose = async () => {
    try {
      const report = await get('doctor');
      D.doctor = report;
      D.doctorFailed = false;
    } catch {
      D.doctor = { checks: [], has_failures: true };
      D.doctorFailed = true;
    }
    FW.emit('health');
    return D.doctor;
  };

  FW.backup = async () => {
    try {
      const reply = await FW.act('backup', {}, 'Резервну копію створено');
      D.backupFailed = false;
      FW.emit('health');
      return reply;
    } catch (err) {
      D.backupFailed = new Date().toISOString();
      FW.emit('health');
      throw err;
    }
  };

  FW.clean = async () => {
    const ok = await confirm(
      'Очистити тимчасові файли?',
      'Видалимо прострочені тимчасові файли й папки вже опублікованих роликів, для яких минув строк зберігання. Активні задачі, кадри тем і резервні копії залишаться на диску.',
      'Очистити'
    );
    if (!ok) return false;
    return FW.act('cleanup', {}, r => FW.human(r.message) || 'Тимчасові файли очищено');
  };

  function doctorView(doc, info) {
    const checks = doc?.checks || [];
    const groups = new Map([
      ['Відео та Звук', []],
      ['ШІ-моделі', []],
      ['Публікація', []],
      ['Диск і Бекапи', []],
      ['Інше', []]
    ]);
    for (const c of checks) groups.get(categoryOf(c.name)).push(c);

    const cards = [];
    for (const [title, items] of groups) {
      if (!items.length) continue;
      const rank = { FAIL: 0, WARN: 1, OK: 2, SKIP: 3 };
      items.sort((a, b) => rank[a.status] - rank[b.status]);
      const rows = items.map(c => {
        const label = el('span', {}, checkLabel(c.name));
        const marker = badge(c.status);
        if (!c.detail) return box('check-row', label, marker);
        const summary = el('summary', { class: 'check-row' }, label, marker, FW.icon('down', 14));
        return el('details', {}, summary, small(FW.human(c.detail)));
      });
      cards.push(box('card stack', el('h3', {}, title), box('check-list', rows)));
    }

    const llmSummary = [FW.label(info.llm_routing_mode, info.llm_routing_mode), info.llm_provider, info.llm_model]
      .filter(Boolean).join(' · ');
    const copyLine = (label, value) => value
      ? box('copy-line', small(label), el('code', {}, value), FW.ib('Скопіювати', 'copy', () => copy(value)))
      : null;

    const buildCard = box('card stack',
      FW.h('Версія і конфігурація'),
      values({
        Версія: info.version || 'dev',
        'Git-коміт': info.git_commit || '—',
        'Стан коду': info.vcs_modified == null ? '—' : info.vcs_modified ? 'Є локальні зміни' : 'Чистий коміт',
        'Міграція БД': info.db_migration || '—',
        'Режим AI': llmSummary || '—',
        'Локальний AI': info.local_llm_model ? `${info.local_llm_model}` : 'Не використовується',
        'Обладнання / кодек': [info.hardware_device, info.ffmpeg_encoder].filter(Boolean).join(' · ') || '—'
      }),
      (info.env_path || info.root) && detail('Шляхи та середовище',
        copyLine('Файл .env', info.env_path),
        copyLine('Коренева папка', info.root),
        copyLine('Адреса моделі', info.llm_base_url),
        copyLine('Локальна модель', info.local_llm_base_url),
        small(info.llm_local ? 'Локальне з’єднання' : info.llm_key_set ? 'Ключ моделі задано' : 'Ключ моделі не задано')
      )
    );

    const errBanner = info.config_errors?.length
      ? callout('Помилки конфігурації: ' + info.config_errors.map(FW.human).join('; '), 'bad', 'alert')
      : null;

    return stack(
      errBanner,
      cards.length ? box('doctor-groups', cards) : box('card', empty('settings', 'Перевірки ще не виконані', 'Натисніть «Перевірити ще раз», щоб запустити діагностику.',
        btn('Перевірити ще раз', async () => { await FW.diagnose(); FW.refresh(); }, 'refresh'))),
      buildCard
    );
  }

  function maintenanceView(m) {
    const total = Number(m?.total_gb) || 0;
    const free = Number(m?.free_gb) || 0;
    const minFree = Number(m?.min_free_gb) || 0;
    const freePct = total > 0 ? Math.max(0, Math.min(100, 100 * free / total)) : 0;
    const diskTone = m?.blocked ? 'bad' : (minFree > 0 && free < minFree * 1.5 ? 'warn' : 'ok');

    const diskCard = box('card disk-guard',
      FW.h('Диск і місце (Disk Guard)', FW.pill(m?.blocked ? 'Заблоковано' : diskTone === 'warn' ? 'Мало місця' : 'Достатньо місця', diskTone, true)),
      m?.blocked && callout(`Нові задачі на паузі: вільно ${num(free)} ГБ при мінімальному порозі ${num(minFree)} ГБ.`, 'bad', 'alert'),
      total > 0 && el('progress', { class: 'disk-bar ' + diskTone, max: 100, value: freePct, 'aria-label': 'Вільне місце на диску' }),
      box('split',
        small(`Вільно ${num(free)} ГБ` + (total > 0 ? ` із ${num(total)} ГБ (${num(freePct)}%)` : '')),
        small(`Мінімальний поріг: ${num(minFree)} ГБ`)
      )
    );

    const tgCard = box('card stack',
      FW.h('Telegram-бот', badge(m?.telegram || 'вимкнено')),
      small('Сповіщення про нові відео, критичні збої й щоденний звіт.'),
      small(D['zero-touch']?.next_digest ? 'Наступний звіт ' + FW.when(D['zero-touch'].next_digest) : 'Щоденний звіт вимкнено.'),
      detail('Як налаштувати', small('У файлі .env укажіть TELEGRAM_BOT_TOKEN і TELEGRAM_CHAT_ID. Збережіть файл та перезапустіть Workbench.'))
    );

    const backups = m?.backups || [];
    const backupCard = box('card stack',
      FW.h('Резервні копії та очищення',
        row(
          btn('Очистити тимчасові файли', () => FW.clean(), 'trash'),
          primary('Зробити бекап', () => FW.backup(), 'download')
        )
      ),
      small(m?.last_backup ? 'Остання резервна копія: ' + date(m.last_backup) : 'Резервних копій ще немає.'),
      backups.length
        ? box('list', backups.map(b => box('backup-row',
          el('strong', {}, date(b.at)),
          small(((Number(b.bytes) || 0) / 1048576).toFixed(2) + ' МБ')
        )))
        : empty('disk', 'Копій поки немає', 'Натисніть «Зробити бекап», щоб зберегти стан бази даних.')
    );

    return stack(diskCard, tgCard, backupCard);
  }

  // Row counts by state: the same numbers as `factory status`.
  function queueSummary() {
    const counts = D.status?.report?.counts || {};
    const names = { sources: 'Джерела', source_clips: 'Фрагменти', variants: 'Відео', publications: 'Публікації', brands: 'Бренди', platform_accounts: 'Канали' };
    return box('card stack', FW.h('Уся черга за станами'), box('list', Object.entries(names).map(([key, title]) => {
      const pairs = Object.entries(counts[key] || {});
      return box('split', el('strong', {}, title), pairs.length
        ? row(pairs.map(([state, count]) => badge(state, FW.label(state) + ' · ' + num(count)))) : small('Поки немає'));
    })));
  }
  function problems() {
    const list = D.status?.report?.problems || [];
    return list.length ? box('card stack', FW.h('Задачі зі збоями', FW.pill(num(list.length), 'bad')), box('list', list.map(p => box('item',
      box('grow', el('strong', {}, FW.label(p.entity) + ' · ' + FW.label(p.status)), el('small', { class: 'clamp' }, p.error_code ? FW.label(p.error_code, 'Перевірте деталі') : p.error_reason ? FW.errorText(p.error_reason) : FW.when(p.updated_at))),
      btn('Розібратися', () => FW.problem(p), null, 'small'))))) : null;
  }

  FW.views.system = async sub => {
    const nav = subnav('system', sub, [
      ['', 'Діагностика', 'settings'],
      ['maintenance', 'Диск, бекапи, Telegram', 'disk'],
      ['queue', 'Черга', 'layers'],
      ['logs', 'Журнал подій', 'paper']
    ]);
    if (sub === 'queue') {
      await load('status run');
      return { tools: FW.runActions(), body: stack(nav, problems(), queueSummary(), box('card stack', FW.h('Останній запуск'), FW.runSummary(FW.run || D.run))) };
    }

    if (sub === 'logs') {
      return { tools: [], body: stack(nav, FW.eventList()) };
    }
    if (sub === 'maintenance') {
      await load('maintenance zero-touch');
      return { tools: [], body: stack(nav, maintenanceView(D.maintenance || {})) };
    }

    await load('info');
    if (!D.doctor) await FW.diagnose();
    const info = D.info || {};
    const hasLocal = FW.hasLocalModel();
    const tools = [
      btn('Тест моделі', () => FW.testModel('primary'), 'compass'),
      btn('Тест локальної', () => FW.testModel('local'), 'server', '', {
        disabled: !hasLocal,
        title: hasLocal ? 'Перевірити локальну модель LM Studio' : 'Доступно в гібридному режимі моделей'
      }),
      primary('Перевірити ще раз', async () => {
        await FW.diagnose();
        FW.toast(D.doctorFailed ? 'Не вдалося отримати діагностику' : 'Діагностику оновлено', D.doctorFailed ? 'bad' : 'ok');
        FW.refresh();
      }, 'refresh')
    ];
    return { tools, body: stack(nav, doctorView(D.doctor, info)) };
  };
})();
