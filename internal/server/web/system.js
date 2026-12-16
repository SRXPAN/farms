'use strict';
(() => {
  const { el, box, row, stack, small, btn, primary, badge, callout, empty, subnav, detail, values, copy, confirm, num, date, send, get, load, data: D } = FW;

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

  function checkLabel(name) {
    if (Object.hasOwn(CHECK_NAMES, name)) return CHECK_NAMES[name];
    if (name.startsWith('tts:')) return 'Озвучка · ' + name.slice(4);
    if (name.startsWith('dir:')) return 'Папка · ' + name.slice(4);
    if (name.startsWith('config[')) return 'Параметр конфігурації';
    return name;
  }

  function categoryOf(name) {
    if (/^(ffmpeg|ffprobe|exiftool|yt-dlp|fonts|gpu|ctranslate2|tts:)/.test(name)) return 'Відео та Звук';
    if (/^(llm|stocks:)/.test(name)) return 'ШІ-моделі';
    if (/^(camoufox|adb|scrcpy|meta:|tracker)/.test(name)) return 'Публікація';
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
    FW.sidebar();
    FW.updateAttention?.();
    return D.doctor;
  };

  FW.backup = async () => {
    try {
      const reply = await FW.act('backup', {}, r => r.message || 'Резервну копію створено');
      D.backupFailed = false;
      FW.updateAttention?.();
      return reply;
    } catch (err) {
      D.backupFailed = true;
      FW.updateAttention?.();
      throw err;
    }
  };

  FW.clean = async () => {
    const ok = await confirm(
      'Очистити тимчасові файли?',
      'Буде видалено тимчасові робочі файли та прострочений кеш експорту. Активні проєкти й готові ролики залишаться без змін.',
      'Очистити'
    );
    if (!ok) return false;
    return FW.act('cleanup', {}, r => r.message || 'Тимчасові файли очищено');
  };

  async function testLLM(target) {
    const res = await send('llm/test', { target });
    const r = res?.result || {};
    FW.toast(`AI відповідає: ${r.provider || target} / ${r.model || '—'} (${num(r.latency_ms)} мс)`);
  }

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
      const rows = items.map(c => {
        const tone = FW.tone(c.status);
        return box('check-row',
          el('i', { class: 'dot ' + (tone === 'blue' ? '' : tone) }),
          box('check-meta', el('strong', {}, checkLabel(c.name)), small(FW.human(c.detail))),
          badge(c.status)
        );
      });
      cards.push(box('card stack', el('h3', {}, title), box('list', rows)));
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
        copyLine('Коренева папка', info.root)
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
    const usedPct = total > 0 ? Math.max(0, Math.min(100, Math.round(((total - free) / total) * 100))) : 0;
    const diskTone = m?.blocked ? 'bad' : (minFree > 0 && free < minFree * 1.5 ? 'warn' : 'ok');

    const diskCard = box('card disk-guard',
      FW.h('Диск і місце (Disk Guard)', badge(m?.blocked ? 'FAIL' : 'OK', m?.blocked ? 'Заблоковано' : 'Достатньо місця')),
      m?.blocked && callout(`Нові задачі на паузі: вільно ${num(free)} ГБ при мінімальному порозі ${num(minFree)} ГБ.`, 'bad', 'alert'),
      el('progress', { class: 'disk-bar ' + diskTone, max: 100, value: usedPct, 'aria-label': 'Використано місця на диску' }),
      box('split',
        small(`Вільно ${num(free)} ГБ` + (total > 0 ? ` із ${num(total)} ГБ (зайнято ${usedPct}%)` : '')),
        small(`Мінімальний поріг: ${num(minFree)} ГБ`)
      )
    );

    const tgCard = box('card stack',
      FW.h('Telegram-бот', badge(m?.telegram || 'вимкнено')),
      small('Стан сповіщень та щоденного звіту (налаштовується через TELEGRAM_BOT_TOKEN та TELEGRAM_CHAT_ID у .env).')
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

  FW.tabs.system = async sub => {
    const nav = subnav('system', sub, [
      ['', 'Стан системи (Doctor)', 'settings'],
      ['maintenance', 'Обслуговування', 'disk'],
      ['devices', 'Android-пристрої', 'phone'],
      ['logs', 'Журнал подій', 'paper']
    ]);

    if (sub === 'logs') {
      return { tools: [], body: stack(nav, FW.eventList(false)) };
    }
    if (sub === 'devices') {
      const devView = await (FW.renderDevices ? FW.renderDevices() : { tools: [], body: empty('phone', 'Пристрої недоступні') });
      return { tools: devView.tools || [], body: stack(nav, devView.body) };
    }
    if (sub === 'maintenance') {
      await load('maintenance');
      return { tools: [], body: stack(nav, maintenanceView(D.maintenance || {})) };
    }

    await load('info');
    if (!D.doctor) await FW.diagnose();
    const info = D.info || {};
    const hasLocal = info.llm_routing_mode === 'hybrid' || !!info.local_llm_base_url;
    const tools = [
      btn('Тест LLM', () => testLLM('primary'), 'compass'),
      btn('Тест Local LLM', () => testLLM('local'), 'server', '', {
        disabled: !hasLocal,
        title: hasLocal ? 'Перевірити локальну модель LM Studio' : 'Доступно у гібридному режимі маршрутизації (hybrid)'
      }),
      primary('Перевірити ще раз', async () => {
        await FW.diagnose();
        FW.toast('Діагностику оновлено');
        FW.refresh();
      }, 'refresh')
    ];
    return { tools, body: stack(nav, doctorView(D.doctor, info)) };
  };
})();
