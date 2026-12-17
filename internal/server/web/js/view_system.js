'use strict';
// System mode: diagnostics, disk, backups and the full journal.
(() => {
  const { el, box, btn, small, num, get, data: D } = FW;
  const NAMES = { ffmpeg: 'FFmpeg', ffprobe: 'FFprobe', exiftool: 'ExifTool', git: 'Git', node: 'Node.js', fonts: 'Шрифти', camoufox: 'Camoufox', config: 'Конфігурація',
    gpu: 'Відеокарта', ctranslate2: 'Розпізнавання мови', llm: 'Основна', 'llm:local': 'Локальна', adb: 'ADB', disk: 'Диск', telegram: 'Telegram', autopilot: 'Автопілот',
    'telegram:digest': 'Щоденний звіт', tracker: 'Трекер', 'meta:instagram': 'Instagram API', 'meta:threads': 'Threads API', 'stocks:pexels': 'Pexels', 'stocks:pixabay': 'Pixabay',
    'backup:sync': 'Синхронізація бекапів', 'tts:kokoro': 'Kokoro', 'bgutil:pot': 'PO-token (bgutil)', singbox: 'sing-box' };
  const GROUPS = ['Медіа', 'Моделі', 'Публікація', 'Сховище', 'Інше'];
  const STAGE_NAMES = { collect: 'Збір', produce: 'Виробництво', publish: 'Публікація' };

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
    if (/^(ffmpeg|ffprobe|exiftool|yt-dlp|bgutil:|fonts|gpu|ctranslate2|tts:)/.test(name)) return GROUPS[0];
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

  // Healthy checks are a dot. Only problems explain themselves.
  function doctorPage(info) {
    const groups = new Map(GROUPS.map(name => [name, []]));
    for (const c of D.doctor?.checks || []) groups.get(categoryOf(c.name)).push(c);
    const rank = { FAIL: 0, WARN: 1, OK: 2, SKIP: 3 };
    const row = c => {
      const text = /cannot find|no such file|не вдається знайти/i.test(c.detail) ? 'Файл не знайдено' : FW.human(c.detail);
      const trouble = ['FAIL', 'WARN'].includes(c.status) && text;
      return box('check-row', el('i', { class: 'dot ' + FW.tone(c.status) }),
        box('grow', el('span', { title: FW.human(c.detail) }, checkLabel(c.name)), trouble && el('small', { class: 'ellipsis', title: FW.human(c.detail) }, text)), c.status === 'SKIP' && small('Вимкнено'));
    };
    const build = [info.version, info.git_commit, info.vcs_modified && 'локальні зміни'].filter(Boolean).join(' · ');
    return box('stack sections', ...[info.config_errors?.length && FW.callout(info.config_errors.map(FW.human).join('; '), 'bad'),
      box('doctor-groups', [...groups].filter(([, items]) => items.length).map(([title, items]) => FW.section(title, items.sort((a, b) => rank[a.status] - rank[b.status]).map(row))),
        FW.section('Збірка', FW.values({ Версія: build || 'dev', 'База даних': info.db_migration, Модель: [info.llm_provider, info.llm_model].filter(Boolean).join(' / '),
          'Локальна модель': info.local_llm_model, Кодер: info.ffmpeg_encoder })))].filter(Boolean));
  }

  function servicePage(m) {
    const free = Number(m.free_gb) || 0, total = Number(m.total_gb) || 0;
    const next = D['zero-touch']?.next_digest;
    const head = (title, end) => box('split', el('h3', {}, title), end);
    const leases = m.stage_leases?.length ? m.stage_leases : ['collect', 'produce', 'publish'].map(stage => ({ stage }));
    const dot = on => el('i', { class: 'dot' + (on ? ' ok' : '') });
    return box('stack sections narrow',
      FW.section(head('Диск', btn('Очистити', FW.clean)),
        el('progress', { class: m.blocked ? 'bad' : free < m.min_free_gb * 1.5 ? 'warn' : 'ok', max: 100, value: total ? 100 * free / total : 0, 'aria-label': 'Вільне місце' }),
        small(`Вільно ${num(free)} з ${num(total)} ГБ, поріг ${num(m.min_free_gb)} ГБ`)),
      FW.section(head('Бекапи', btn('Створити бекап', FW.backup)),
        m.backups?.length ? FW.lines(m.backups.map(b => FW.line(null, FW.when(b.at), null, small(((Number(b.bytes) || 0) / 1048576).toFixed(2) + ' МБ')))) : FW.none()),
      FW.section('Етапи та Watchdog', FW.lines(
        ...leases.map(l => FW.line(dot(l.active), STAGE_NAMES[l.stage] || l.stage, null, small(l.active ? 'Активний' : 'Очікує'))),
        FW.line(dot(m.watchdog?.active), 'Watchdog', null, small(m.watchdog?.active ? 'Працює · ' + FW.when(m.watchdog.last_ok_utc) : 'Вимкнено')),
        FW.line(dot(m.singbox?.running), 'sing-box', null, small(m.singbox?.running ? m.singbox.routes + ' маршр.' : 'Вимкнено')))),
      FW.section(head('Telegram', FW.badge(m.telegram || 'вимкнено')), next && small('Звіт ' + FW.when(next))));
  }

  FW.views.system = async sub => {
    const nav = FW.subnav('system', sub, [['', 'Діагностика'], ['maintenance', 'Обслуговування'], ['logs', 'Журнал']]);
    if (sub === 'logs') {
      const { filters, list } = FW.eventList();
      return { nav, tools: filters, body: list };
    }
    if (sub === 'maintenance') {
      await FW.load('maintenance zero-touch');
      return { nav, body: servicePage(D.maintenance || {}) };
    }
    await FW.load('info');
    if (!D.doctor) await FW.diagnose();
    const test = target => async () => {
      const r = (await FW.send('llm/test', { target }))?.result || {};
      FW.toast(`${r.model || 'Модель'} · ${num(r.latency_ms)} мс`);
    };
    const local = D.info?.llm_routing_mode === 'hybrid' || D.info?.local_llm_base_url;
    return { nav, body: doctorPage(D.info || {}), tools: [btn('Тест моделі', test('primary')), local && btn('Тест локальної', test('local')),
      btn('Перевірити', async () => { await FW.diagnose(); await FW.refresh(); }, 'refresh')].filter(Boolean) };
  };
})();
