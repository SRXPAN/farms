'use strict';
// Additional System UI cards: recent changelog + feature badges (Diagnostics) and duplicates/logs tools (Maintenance).
(() => {
  const { el, box, btn, small, badge, num } = FW;
  const MODULES = [
    ['ppocr', 'PP-OCR'],
    ['fastembed_models', 'FastEmbed'],
    ['whisper:vulkan', 'Whisper Vulkan'],
    ['healthchecks', 'Healthchecks'],
    ['backup:restic', 'Restic'],
    ['scrcpy', 'scrcpy']
  ];
  const bytes = value => {
    if (!Number.isFinite(value) || value < 0) return '—';
    const unit = Math.min(4, Math.floor(Math.log2(Math.max(1, value)) / 10));
    return num(value / 1024 ** unit) + ' ' + ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'][unit];
  };

  function moduleChips() {
    const checks = FW.data.doctor?.checks || [];
    const byName = new Map(checks.map(c => [c.name, c]));
    return box('sys-mod-chips', MODULES.map(([key, label]) => {
      const c = byName.get(key);
      const st = c?.status || 'SKIP';
      const tone = st === 'OK' ? 'ok' : st === 'FAIL' ? 'bad' : st === 'WARN' ? 'warn' : '';
      return el('span', { class: 'sys-mod-chip ' + tone, title: c?.detail ? FW.human(c.detail) : label }, label);
    }));
  }

  function changelogCard() {
    const list = box('sys-changelog', small('Завантаження списку змін…'));
    FW.get('system/changelog').then(res => {
      if (!list.isConnected) return;
      const commits = res?.commits || [];
      if (!commits.length) {
        list.replaceChildren(small('Немає даних Git'));
        return;
      }
      list.replaceChildren(...commits.slice(0, 5).map(c => el('div', { class: 'sys-commit' },
        el('code', { class: 'sys-commit-hash' }, c.hash),
        el('span', { class: 'sys-commit-msg ellipsis', title: c.subject }, c.subject),
        el('small', { class: 'sys-commit-date' }, c.date))));
    }).catch(() => { if (list.isConnected) list.replaceChildren(small('Не вдалося прочитати історію змін')); });
    return box('sys-card sys-extras-card',
      FW.row(FW.icon('flow', 17), el('h2', {}, 'Останні оновлення')),
      moduleChips(),
      list);
  }

  function cleanupCard() {
    const resultHost = box('sys-clean-result');
    const dupBtn = btn('Пошук дублів', async () => {
      dupBtn.disabled = true;
      resultHost.replaceChildren(small('Сканування відео…'));
      try {
        let res = await FW.get('media/duplicates-report');
        // The scan runs in the background; each request waits a few seconds and reports the progress.
        while (res?.running) {
          if (!resultHost.isConnected) return;
          resultHost.replaceChildren(small('Сканування відео… ' + num(res.done || 0) + ' з ' + num(res.total || 0)));
          res = await FW.get('media/duplicates-report');
        }
        const groups = res?.groups || [];
        const rest = (res?.pending ? ' · не встигли ' + num(res.pending) : '') + (res?.skipped ? ' · пропущено ' + num(res.skipped) : '');
        if (res?.note) {
          resultHost.replaceChildren(small(res.note));
          return;
        }
        if (!groups.length) {
          resultHost.replaceChildren(FW.row(res?.pending ? badge('WARN', 'Частково') : badge('OK', 'Чисто'),
            small('Перевірено ' + num(res?.total_checked || 0) + ' · дублів не знайдено' + rest)));
        } else {
          resultHost.replaceChildren(
            FW.row(badge('WARN', 'Збіги: ' + num(groups.length)),
              small('Перевірено ' + num(res?.total_checked || 0) + rest + ' · лише звіт, файли не видаляються')),
            FW.lines(groups.slice(0, 10).map(g => FW.line(null,
              (g.a?.id || 'A') + ' ≈ ' + (g.b?.id || 'B'),
              'Збіг ' + num(g.matches || 0) + ' / ' + num(g.frames || 0))))
          );
        }
      } catch (err) {
        resultHost.replaceChildren(small(FW.errorText(err)));
      } finally {
        dupBtn.disabled = false;
      }
    }, 'search', 'small');

    const cleanBtn = btn('Очистити логи', async () => {
      if (!await FW.confirm('Очистити старі логи й аудити?',
        'Видаляться лише застарілі папки аудитів у temp/ та порожні/архівні логи. Активні журнали, БД і футажі залишаться.',
        'Очистити', true)) return;
      cleanBtn.disabled = true;
      try {
        const res = await FW.send('maintenance/logs/clean', {}, r =>
          'Видалено ' + FW.count(r.removed_files || 0, 'файл', 'файли', 'файлів') + ' · ' + bytes(r.freed_bytes || 0));
        resultHost.replaceChildren(small('Очищено ' + num(res?.removed_files || 0) + ' файлів · звільнено ' + bytes(res?.freed_bytes || 0)));
      } catch (err) {
        resultHost.replaceChildren(small(FW.errorText(err)));
      } finally {
        cleanBtn.disabled = false;
      }
    }, 'trash', 'small');

    return FW.section(FW.panelHead({ title: 'Інструменти чистоти', glyph: 'check', actions: [dupBtn, cleanBtn] }),
      small('Звіт дублів працює без видалення. Очищення не чіпає БД, активи та живі логи.'),
      resultHost);
  }

  FW.systemExtras = { changelogCard, cleanupCard };
})();
