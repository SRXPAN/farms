'use strict';
// «Підтримка»: what works now, what has stopped and why, what it has cost, and a report for those who can help.
(() => {
  const { el, box, btn, small, num, icon, data: D, sys } = FW;
  let report = null, saved = ''; // the report on the screen: only this one can be saved

  // ---------- now ----------
  function now() {
    const body = box('stack'), panel = FW.panel({ title: 'Зараз', actions: [btn('Черга й події', () => { FW.canvasConsole.open(); FW.go('canvas'); }, null, 'small ghost')] }, body);
    panel.paint = () => {
      const run = FW.run || D.run, busy = Boolean(run?.running), seen = busy || D.autopilot?.running ? FW.activity() : [];
      sys.keep(body, [run, seen.map(a => [a.key, a.label, a.pct && Math.round(a.pct), a.subject]), D.autopilot?.running], () => {
        if (!busy && !D.autopilot?.running) {
          const state = run?.error ? ['alert', FW.errorText(run.error)] : run?.stopped ? ['pause', 'Зупинено, зроблене збережено'] : ['good', 'Готово'];
          return run?.finished_at ? FW.lines(FW.line(state[0], FW.job(run), state[1] + ' · ' + FW.when(run.finished_at))) : el('p', {}, 'Нічого не виконується.');
        }
        const at = seen.find(a => FW.STAGES[a.key]), pct = at?.pct;
        const stop = busy && (run.stopped ? small('Зупиняємо') : run.can_stop && btn('Зупинити', () => FW.stopRun(), 'pause', 'small'));
        return [FW.lines(FW.line(el('i', { class: 'dot pulse blue' }), busy ? FW.job(run) : 'Автопілот', [at && FW.STAGES[at.key], pct != null && Math.round(pct) + '%', at?.subject, busy && 'почато ' + FW.when(run.started_at)].filter(Boolean).join(' · '), stop)),
          el('progress', { 'aria-label': 'Хід роботи', ...(pct != null && { value: pct, max: 100 }) })];
      });
    };
    return panel;
  }

  // ---------- what has stopped ----------
  function stopped() {
    const body = box('stack'), panel = FW.panel({ title: 'Потребує уваги' }, body);
    panel.paint = () => {
      const rows = FW.issues();
      sys.keep(body, rows.map(i => [i.title, i.detail, i.action, i.tone]), () => rows.length ? FW.issueRows(rows.map(i => {
        const tr = FW.uxError?.(i.detail || i.title);
        return tr ? { ...i, detail: `${tr.message} (код: ${tr.code})` } : i;
      })) : el('p', {}, 'Усе гаразд: жодна робота не зупинилася.'));
    };
    return panel;
  }

  // ---------- what it has cost ----------
  const usd = micro => '$' + (micro / 1e6).toLocaleString('uk-UA', { maximumFractionDigits: micro && micro < 1e4 ? 4 : 2 });
  function costs() {
    const body = box('stack'), panel = FW.panel({ title: 'Історія витрат', actions: [btn('Центр витрат', () => FW.spendCenter?.(), 'chart', 'small'), btn('Межі витрат', () => FW.openSystemTab('integrations', 'llm:limits'), null, 'small ghost')] }, body);
    panel.paint = () => {
      const rows = D.support?.costs;
      sys.keep(body, [rows, D.variants?.length], () => {
        if (!rows) return small('Рахуємо');
        if (!rows.length) return el('p', {}, 'Викликів моделі ще не було, тож і витрат немає. Монтаж і голос на цьому комп’ютері безкоштовні.');
        const line = c => {
          const video = (D.variants || []).find(v => v.id === c.variant_id), own = c.local === c.calls;
          const price = own ? 'Безкоштовно' : c.unpriced === c.calls - c.local ? 'Ціна невідома' : (c.unpriced ? 'від ' : '') + usd(c.cost_micro);
          return FW.line('chart', video ? FW.videoName(video) : c.variant_id ? 'Видалене відео' : 'Пошук тем і кадрів, перевірки моделі',
            [FW.date(c.day + 'T12:00:00', { day: 'numeric', month: 'long' }), FW.count(c.calls, 'запит', 'запити', 'запитів'), c.failed > 0 && 'невдалих: ' + num(c.failed), c.tokens > 0 && num(c.tokens) + ' токенів'].filter(Boolean).join(' · '), el('strong', {}, price));
        };
        return [FW.lines(rows.slice(0, 8).map(line)), rows.length > 8 && FW.detail('Раніше · ' + (rows.length - 8), FW.lines(rows.slice(8).map(line)))].filter(Boolean);
      });
    };
    return panel;
  }

  // ---------- the report ----------
  function help() {
    const body = box('stack'), panel = FW.panel({ title: 'Файл для служби підтримки' }, body);
    panel.dataset.key = 'package';
    const look = async () => { report = await FW.send('support/package', {}); saved = ''; panel.paint(); };
    const store = async () => { saved = (await FW.send('support/package/save', { sha256: report.sha256 }, 'Файл збережено')).saved; panel.paint(); };
    panel.paint = () => sys.keep(body, [report?.sha256, saved], () => [
      el('p', {}, 'У файлі версія програми, відомості про комп’ютер, перевірки й причини зупинок. Ключів, текстів, назв брендів і каналів, профілів та адрес там немає.'),
      report && el('pre', { class: 'sup-text', tabindex: 0, 'aria-label': 'Вміст файла' }, report.text),
      saved && FW.lines(FW.line('good', saved.split(/[\\/]/).pop(), saved, btn('Показати в папці', () => FW.send('support/package/show', {}), 'folder', 'small'))),
      small('Програма нікуди його не надсилає. Прочитайте, збережіть і надішліть самі, якщо захочете.'),
      box('row', report ? [!saved && FW.primary('Зберегти файл', store, 'download'), btn('Зібрати знову', look, 'refresh', 'ghost')] : FW.primary('Показати вміст', look, 'script'))
    ].filter(Boolean));
    return panel;
  }

  sys.tabs.support = { render() {
    const parts = [now(), stopped(), costs(), help()], page = box('system-page support-page', parts);
    page.paint = () => parts.forEach(p => p.paint());
    reload();
    return { body: page };
  } };
  // Progress comes in bursts, one drawing per quarter of a second is enough.
  let timer = 0;
  function reload() {
    if (FW.mode === 'system') FW.load('support run variants topics publications sources').then(soon).catch(() => {});
  }
  const soon = () => { timer ||= setTimeout(() => { timer = 0; document.querySelector('.support-page')?.paint(); }, 250); };
  // A finished work is no longer a problem: its row goes away without a click.
  FW.on('run', run => { soon(); if (!run?.running) reload(); });
  FW.on('event', soon);
})();
