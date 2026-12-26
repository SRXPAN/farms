'use strict';
// «Сховище і служби»: one block for the disk, the background services and the backups.
(() => {
  const { el, box, btn, small, num, data: D, sys } = FW;
  const BUCKETS = [['cache', 'Кеш'], ['footage', 'Футажі'], ['profiles', 'Профілі'], ['backups', 'Бекапи'], ['other', 'Інше']];
  const panel = (key, title, actions, ...content) => el('section', { class: 'sys-card', 'data-key': key, tabindex: -1 }, FW.panelHead({ title, actions }), content);
  const wait = m => m === undefined ? 'Перевіряємо' : 'Немає даних';

  // ---------- working folders and the disk ----------
  let measured = null; // the last measurement: a redraw of the page shows it while the next one runs
  function chart({ bytes: usage }, total) {
    const bar = FW.svg('svg', { class: 'storage-bar', width: '100%', height: 12, 'aria-hidden': 'true' }), legend = box('storage-legend');
    let offset = 0;
    for (const [key, title] of BUCKETS) {
      const share = total ? usage[key] / total * 100 : 0, hint = title + ' · ' + sys.bytes(usage[key]) + ' · ' + num(share) + '%';
      bar.append(FW.svg('rect', { x: offset + '%', width: share + '%', height: '100%', 'data-bucket': key }, FW.svg('title', {}, hint)));
      legend.append(el('div', { 'data-bucket': key, title: hint }, small(title), el('strong', {}, sys.bytes(usage[key]))));
      offset += share;
    }
    return [bar, legend];
  }

  function diskPanel() {
    const total = el('strong', { class: 'storage-total' }, '…'), at = small(''), usage = box('storage-chart'), free = box('storage-free'), found = box('sys-clean-result');
    const paintUsage = () => {
      const sum = measured && BUCKETS.reduce((acc, [key]) => acc + measured.bytes[key], 0);
      total.textContent = measured ? sys.bytes(sum) : '…';
      at.textContent = measured ? 'Замір о ' + FW.clock(measured.measured_at) : '';
      usage.replaceChildren(...(measured ? chart(measured, sum) : [small('Вимірюємо робочі папки')]));
    };
    let request = null;
    const scan = async () => {
      node.nextScan = Date.now() + 30000;
      const mine = request = FW.get('maintenance/storage');
      const result = await mine.catch(() => null);
      if (mine !== request) return;
      measured = result && BUCKETS.every(([key]) => result.bytes?.[key] >= 0) ? result : null;
      paintUsage();
      if (!measured) usage.replaceChildren(FW.row(small('Розмір недоступний'), btn('Повторити', scan, 'refresh', 'small')));
    };

    const clearCache = async () => {
      if (!await FW.confirm('Очистити кеш?', 'Видалити лише JSON-файли кешу завершених задач? Футажі, профілі й бекапи залишаться.', 'Очистити кеш', true)) return;
      try {
        await FW.send('maintenance/cache', {}, r => 'Видалено ' + FW.count(r.files, 'файл', 'файли', 'файлів') + ' · ' + sys.bytes(r.bytes));
      } finally { await Promise.all([scan(), sys.sync()]); }
    };
    const cleanLogs = async () => {
      if (!await FW.confirm('Очистити старі логи й аудити?', 'Видаляться лише застарілі папки аудитів у temp/ та порожні й архівні логи. Активні журнали, БД і футажі залишаться.', 'Очистити логи', true)) return;
      await FW.send('maintenance/logs/clean', {}, r => 'Видалено ' + FW.count(r.removed_files || 0, 'файл', 'файли', 'файлів') + ' · ' + sys.bytes(r.freed_bytes || 0));
      await scan();
    };
    const findCopies = async () => {
      const step = res => found.replaceChildren(small('Порівнюємо відео… ' + num(res?.done || 0) + ' з ' + num(res?.total || 0)));
      found.replaceChildren(small('Порівнюємо відео…'));
      try {
        // The scan runs in the background; each request waits a few seconds and reports the progress.
        let res = await FW.get('media/duplicates-report');
        while (res?.running) {
          if (!found.isConnected) return;
          step(res);
          res = await FW.get('media/duplicates-report');
        }
        if (res?.groups?.length) await FW.load('variants').catch(() => {});
        found.replaceChildren(...report(res));
      } catch (error) { found.replaceChildren(small(FW.errorText(error))); }
    };

    const job = (title, note, button) => FW.line(null, title, small(note), button);
    const node = panel('disk', 'Робочі папки та диск', [at, total], usage, free, el('div', { class: 'lines' },
      job('Кеш', 'Службові файли завершених задач', btn('Очистити кеш', clearCache, null, 'cache-clear')),
      job('Тимчасові файли', 'Залишки обробки, кадри й бекапи зберігаються', btn('Очистити тимчасові', FW.clean)),
      job('Однакові відео', 'Лише звіт, нічого не видаляється', btn('Знайти дублі', findCopies)),
      job('Старі логи й аудити', 'Живі журнали не зачіпаються', btn('Очистити логи', cleanLogs))), found);
    node.dataset.check = 'disk';
    node.nextScan = 0;
    paintUsage();
    node.paint = () => {
      const m = sys.live;
      sys.keep(free, m && [m.free_gb.toFixed(1), m.total_gb, m.min_free_gb, m.blocked], () => !m ? small(wait(m)) : [
        el('progress', { class: m.blocked ? 'bad' : m.free_gb < m.min_free_gb * 1.5 ? 'warn' : 'ok', max: 100, value: m.total_gb ? 100 * m.free_gb / m.total_gb : 0, 'aria-label': 'Вільне місце' }),
        el('small', { class: m.blocked ? 'volume-free bad' : 'volume-free' }, `Вільно ${num(m.free_gb)} з ${num(m.total_gb)} ГБ · ${m.blocked ? 'менше за поріг' : 'робота зупиниться, коли залишиться'} ${num(m.min_free_gb)} ГБ`)]);
      if (Date.now() >= node.nextScan) scan();
    };
    return node;
  }
  const copyName = item => {
    if (item?.kind === 'source') return 'Донорське відео';
    const video = (D.variants || []).find(v => v.id === item?.id);
    return FW.human(FW.json(video?.script_json).hook_text).trim() || 'Відео';
  };
  function report(res) {
    const checked = 'Перевірено ' + num(res?.total_checked || 0), groups = res?.groups || [];
    const rest = (res?.pending ? ' · не встигли ' + num(res.pending) : '') + (res?.skipped ? ' · пропущено ' + num(res.skipped) : '');
    if (res?.note) return [small(res.note)];
    if (!groups.length) return [FW.row(res?.pending ? FW.badge('WARN', 'Частково') : FW.badge('OK', 'Чисто'), small(checked + ' · дублів не знайдено' + rest))];
    return [FW.row(FW.badge('WARN', 'Збіги: ' + num(groups.length)), small(checked + rest)),
      FW.lines(groups.slice(0, 10).map(g => FW.line(null, copyName(g.a) + ' ≈ ' + copyName(g.b), 'Збіг ' + num(g.matches || 0) + ' / ' + num(g.frames || 0),
        FW.ids(g.a?.id, g.b?.id))))];
  }

  // ---------- services ----------
  // The switch shows what the core reports, never what was pressed: a failed start leaves it off.
  function service(key, title, read) {
    const dot = el('i', { class: 'dot' }), note = small('');
    const toggle = btn(null, async () => {
      const start = toggle.getAttribute('aria-checked') !== 'true';
      try { await FW.send('maintenance/' + key, { action: start ? 'start' : 'stop' }, title + (start ? ' запущено' : ' зупинено')); }
      finally { await sys.sync(); }
    }, null, 'switch', { role: 'switch', 'aria-label': title, 'aria-checked': 'false' });
    const path = key === 'singbox' && btn('Вказати шлях', () => sys.details('singbox', { form: true }), null, 'small');
    const node = el('div', { class: 'line', 'data-key': key, 'data-check': key, tabindex: -1 }, dot, box('grow', el('strong', {}, title), note), path, toggle);
    node.paint = () => {
      const m = sys.live, s = m ? read(m) : { note: wait(m), locked: true };
      dot.className = 'dot' + (s.on ? ' ok' : '');
      if (note.textContent !== s.note) note.textContent = s.note;
      toggle.setAttribute('aria-checked', String(Boolean(s.on)));
      if (!toggle.hasAttribute('aria-busy')) toggle.disabled = Boolean(s.locked);
      if (path) path.hidden = !s.missing;
    };
    return node;
  }
  function autostart() {
    const node = el('div', { class: 'line', 'data-key': 'autostart', 'data-check': 'autostart', tabindex: -1 });
    node.paint = () => sys.keep(node, sys.live ? sys.live.autostart : wait(sys.live), () => {
      const as = sys.live?.autostart || {}, on = as.mode && as.mode !== 'none';
      const note = !sys.live ? wait(sys.live) : as.warning ? sys.plain(as.warning) : on ? as.label : 'Не налаштовано. Вмикається у вікні програми Frankenstein.exe.';
      return [el('i', { class: 'dot' + (as.warning ? ' warn' : on ? ' ok' : '') }), box('grow', el('strong', {}, 'Автозапуск'), small(note)),
        sys.live && (as.warning ? FW.badge('WARN', 'Конфлікт') : as.headless ? FW.badge('SKIP', 'Без вікна') : FW.badge(on ? 'OK' : 'SKIP', on ? 'Після входу' : 'Вимкнено'))].filter(Boolean);
    });
    return node;
  }
  const watchdog = ({ watchdog: w = {} }) => ({ on: w.active, note: w.active
    ? ['Працює', w.last_ok_utc && 'позначка ' + FW.when(w.last_ok_utc), w.restarts > 0 && 'перезапусків ' + num(w.restarts)].filter(Boolean).join(' · ')
    : 'Вимкнено. Відмічає, що ферма жива' });
  const singbox = ({ singbox: s = {} }) => s.running ? { on: true, note: s.routes ? 'Запущено · ' + num(s.routes) + ' маршр.' : 'Запущено' }
    : !s.binary_installed ? { locked: true, missing: true, note: 'Не встановлено. Дає телефонам проксі через Wi-Fi' }
      : !s.configured ? { locked: true, note: 'Встановлено. Додайте проксі до телефона' } : { note: 'Встановлено · Вимкнено' };

  // ---------- backups ----------
  async function restore(snap) {
    if (!await FW.confirm('Відновити бекап?', 'Базу даних буде повернуто до знімка ' + FW.when(snap.at) + '. Перед цим створиться страхувальна копія.', 'Відновити', true)) return;
    try {
      await FW.send('maintenance/backup/restore', { name: snap.name }, r => r.message || 'Бекап відновлено');
    } finally {
      await FW.refresh().catch(() => {});
      FW.emit('health');
    }
  }
  function backups() {
    const list = box('lines backup-list');
    const node = panel('backups', 'Бекапи', [
      btn('Відкрити папку', () => FW.send('maintenance/backup/open', {}, r => r.message || 'Відкрито папку backups'), 'folder'),
      FW.primary('Створити бекап', FW.backup, 'plus')], list);
    node.paint = () => sys.keep(list, sys.live ? sys.live.backups : wait(sys.live), () => {
      const items = sys.live?.backups || [];
      if (!items.length) return small(sys.live ? 'Ще немає жодної копії' : wait(sys.live));
      return items.map(b => FW.line(null, FW.when(b.at), sys.bytes(b.bytes),
        b.name && btn('Відновити', () => restore(b), null, 'small', { 'aria-label': 'Відновити копію ' + FW.when(b.at) })));
    });
    return node;
  }

  sys.tabs.storage = { render() {
    const keyed = { form: true };
    const services = [service('watchdog', 'Watchdog', watchdog), service('singbox', 'sing-box', singbox), autostart()];
    const outside = [sys.card('backup:sync', { glyph: 'share', note: 'Ваша команда копіює кожен бекап в інше місце', panel: keyed }),
      sys.card('backup:restic', { glyph: 'layers', note: 'Зашифроване сховище з історією копій', panel: keyed })];
    const disk = diskPanel(), copies = backups();
    const body = box('system-page', disk, box('sys-pair', copies, box('stack',
      panel('services', 'Фонові служби', [], box('lines', services)), box('check-grid small', outside))));
    body.paint = () => [disk, copies, ...services, ...outside].forEach(part => part.paint());
    sys.sync();
    return { body };
  } };
})();
