'use strict';
// «Збірка та оновлення»: running core build, desktop shell updates, live job progress and recent changes.
(() => {
  const { el, box, small, icon, data: D, sys } = FW;
  const LOG = 'system/changelog';
  const KIND_TITLE = { core: 'Оновлення програми', rollback: 'Повернення версії', shell: 'Збірка інсталятора' };
  const STEP_STATE = { pending: 'очікує', active: 'триває', done: 'готово', failed: 'помилка' };
  const rtf = new Intl.RelativeTimeFormat('uk', { numeric: 'auto' });

  const WINDOW = 'Доступно у вікні Frankenstein.exe, а не в браузері', SOURCE = 'На цьому комп’ютері немає вихідного коду програми';
  const opts = { tests: false, adapters: false, adaptersTouched: false };
  let logOpen = false;

  const desk = () => FW.desktop || null;
  const hasTauri = () => Boolean(desk()?.available?.());

  function ago(unix) {
    if (!Number.isFinite(unix) || unix <= 0) return '';
    const diff = Math.round(unix - Date.now() / 1000);
    for (const [unit, size] of [['year', 31536000], ['month', 2592000], ['day', 86400], ['hour', 3600], ['minute', 60]]) {
      if (Math.abs(diff) >= size) return rtf.format(Math.round(diff / size), unit);
    }
    return rtf.format(diff, 'second');
  }

  function fileVal(path, when) {
    if (!path) return when || '';
    return el('span', { class: 'build-file-val' }, FW.ids(path), when && small(when));
  }

  function optRow(title, desc, checked, onToggle, why) {
    return box('build-opt',
      box('build-opt-text', el('strong', {}, title), small(desc)),
      FW.switcher(title, checked, onToggle, why));
  }

  function stepItem(step) {
    const state = ['pending', 'active', 'done', 'failed'].includes(step.state) ? step.state : 'pending';
    const mark = el('span', { class: 'build-step-icon', 'aria-hidden': 'true' },
      state === 'done' ? icon('check', 12) : state === 'failed' ? icon('close', 12) : null);
    return el('li', { class: 'build-step is-' + state },
      mark,
      el('span', { class: 'build-step-label' }, step.name || ''),
      el('span', { class: 'sr-only' }, STEP_STATE[state] || ''));
  }

  // Without an answer of the shell a card says why, never «Перевіряємо» for good.
  const waiting = problem => problem ? FW.pill(problem.old ? 'Оновіть оболонку' : 'Немає зв’язку', 'bad') : FW.pill('Перевіряємо', '');

  function coreBadge(tauri, dInfo, running, problem) {
    if (running) return FW.pill('Триває оновлення', 'blue');
    if (!tauri) return FW.pill('Перегляд', '');
    if (!dInfo) return waiting(problem);
    if (!dInfo.source) return FW.pill('Без вихідного коду', '');
    if (dInfo.code_changed) return FW.pill('Є зміни в коді', 'warn');
    if (dInfo.build_newer) return FW.pill('Є нова збірка', 'warn');
    return FW.pill('Актуально', 'ok');
  }

  function shellBadge(tauri, dInfo, problem) {
    if (!tauri) return FW.pill('Перегляд', '');
    if (!dInfo) return waiting(problem);
    if (dInfo.shell_changed) return FW.pill('Є зміни', 'warn');
    return dInfo.source ? FW.pill('Актуальна', 'ok') : FW.pill('Без вихідного коду', '');
  }

  function commitList() {
    const dInfo = desk()?.info;
    const raw = Array.isArray(D[LOG]?.commits) && D[LOG].commits.length
      ? D[LOG].commits
      : Array.isArray(dInfo?.recent_commits) ? dInfo.recent_commits : null;
    if (!raw) return small('Не вдалося прочитати історію змін');
    const commits = raw.slice(0, 8);
    if (!commits.length) return small('Немає даних Git');
    return box('build-commits', commits.map(c => el('div', { class: 'build-commit' },
      el('code', { class: 'build-commit-hash' }, c.hash || ''),
      el('span', { class: 'build-commit-msg ellipsis', title: c.subject || '' }, c.subject || ''),
      el('small', { class: 'build-commit-date' }, c.date || ''))));
  }

  function createView() {
    const coreHeadBadge = box('build-head-badge');
    const coreNote = box('build-note-host');
    const coreVals = box('build-vals-host');
    const coreOpts = box('build-opts-host');
    const coreActions = box('build-actions-host');
    const coreCard = el('section', { class: 'sys-card build-card', 'data-key': 'version', tabindex: -1 },
      box('build-card-head', el('h2', {}, 'Ядро та оновлення'), coreHeadBadge),
      coreNote, coreVals, coreOpts, coreActions);

    const shellHeadBadge = box('build-head-badge');
    const shellVals = box('build-vals-host');
    const shellActions = box('build-actions-host');
    const appPaths = box('build-vals-host');
    const appOpts = box('build-opts-host');
    const appActions = box('build-actions-host');
    // The buyer of an installed copy gets ready versions, the developer of a checkout builds them here.
    const buyer = FW.updates.managed() ? FW.updatesCard() : null;
    const shellCard = buyer ? el('section', { class: 'sys-card build-card', 'data-key': 'update', tabindex: -1 },
      el('h2', {}, 'Програма'), coreVals, appPaths, appOpts, appActions)
      : el('section', { class: 'sys-card build-card', 'data-key': 'update', tabindex: -1 },
        box('build-card-head', el('h2', {}, 'Оболонка та десктоп'), shellHeadBadge),
        shellVals, shellActions,
        box('build-sub',
          el('h3', {}, 'Програма'),
          appPaths, appOpts, appActions));

    const jobTitle = el('h2', {}, 'Хід оновлення');
    const jobBadge = box('build-head-badge');
    const jobSteps = el('ol', { class: 'build-steps', 'aria-label': 'Кроки оновлення' });
    const jobResult = el('p', { class: 'build-result', role: 'status', 'aria-live': 'polite' });
    const jobLog = el('pre', { class: 'build-log', tabindex: '0', 'aria-label': 'Журнал збірки' });
    const jobDetails = el('details', { class: 'details build-log-wrap' },
      el('summary', {}, icon('down', 16), 'Показати журнал збірки'),
      jobLog);
    jobDetails.open = logOpen;
    jobDetails.addEventListener('toggle', () => { logOpen = jobDetails.open; });
    const jobCard = el('section', { class: 'sys-card build-card build-job', hidden: true },
      box('build-card-head', jobTitle, jobBadge),
      jobSteps, jobResult, jobDetails);

    const changesHost = box('build-changes-host');
    const changesCard = el('section', { class: 'sys-card build-card', 'data-key': 'changes', tabindex: -1 },
      el('h2', {}, 'Останні зміни'),
      changesHost);

    const problemHost = box('build-problem', { hidden: true });
    const body = box('system-page build-page', problemHost, box('sys-pair build-pair', buyer || coreCard, shellCard), !buyer && jobCard, !buyer && changesCard);

    function paintProblem(problem) {
      problemHost.hidden = !problem;
      sys.keep(problemHost, problem, () => problem ? [FW.callout(problem.text, 'bad'),
        FW.btn('Повторити', () => Promise.all([desk().refreshInfo(), desk().refreshJob()]), 'refresh')] : []);
    }

    function paintCore(tauri, dInfo, running, problem) {
      const serverInfo = D.info || {};
      const stale = (dInfo?.adapters || []).filter(a => a.stale);
      if (tauri && dInfo && !opts.adaptersTouched) opts.adapters = stale.length > 0;
      const canUpdate = Boolean(tauri && dInfo?.source && dInfo?.owns_core);
      const why = !tauri ? WINDOW : running ? 'Оновлення вже триває' : !dInfo ? 'Чекаємо відповіді оболонки' : !dInfo.source ? SOURCE : canUpdate ? '' : 'Ядро запустила інша програма. Закрийте її та відкрийте Frankenstein.exe';

      const badgeKey = running ? 'run' : !tauri ? 'web' : !dInfo ? 'load' + (problem?.text || '') : !dInfo.source ? 'nosrc'
        : dInfo.code_changed ? 'code' : dInfo.build_newer ? 'newer' : 'ok';
      sys.keep(coreHeadBadge, badgeKey, () => coreBadge(tauri, dInfo, running, problem));

      const noteText = tauri && dInfo && !dInfo.source
        ? 'Оновлення працює для ферми з вихідним кодом (go.mod). Задайте FRANKENSTEIN_ROOT на папку репозиторію.'
        : tauri && dInfo && !dInfo.owns_core
          ? 'Ядро запущене поза програмою. Зупиніть його там, де запускали, і перезапустіть Frankenstein.exe.'
          : '';
      sys.keep(coreNote, noteText, () => noteText ? FW.callout(noteText) : []);
      coreNote.hidden = !noteText;

      const commitHash = dInfo?.core_commit || serverInfo.git_commit?.slice(0, 12);
      const builtAgo = dInfo?.core_built ? ago(dInfo.core_built) : '';
      const commitLine = [commitHash, builtAgo && 'зібрано ' + builtAgo, serverInfo.vcs_modified && 'є локальні зміни'].filter(Boolean).join(' · ');
      const changedAgo = dInfo?.code_changed ? ago(dInfo.code_changed) : '';
      const valsKey = [serverInfo.version, commitLine, dInfo?.code_changed, dInfo?.code_file, changedAgo,
        Boolean(tauri && dInfo?.source), serverInfo.db_migration, serverInfo.llm_provider,
        serverInfo.llm_model, serverInfo.local_llm_model, serverInfo.hardware_device, serverInfo.ffmpeg_encoder];
      sys.keep(coreVals, valsKey, () => FW.values({
        Версія: serverInfo.version || dInfo?.core_version || 'dev',
        Коміт: commitLine,
        'Зміни коду': tauri && dInfo?.code_changed
          ? fileVal(dInfo.code_file, changedAgo)
          : (tauri && dInfo?.source ? 'Без змін' : ''),
        'База даних': serverInfo.db_migration,
        'Основна модель': sys.model(serverInfo.llm_provider, serverInfo.llm_model),
        'Локальна модель': serverInfo.local_llm_model,
        Обладнання: [serverInfo.hardware_device, serverInfo.ffmpeg_encoder].filter(Boolean).join(' · ')
      }));

      const optsKey = [tauri, canUpdate, running, opts.tests, opts.adapters, stale.length];
      sys.keep(coreOpts, optsKey, () => box('build-opts',
        optRow('Перевірити тестами', 'Go-тести перед заміною', opts.tests, on => { opts.tests = on; }, why),
        optRow('Середовища адаптерів', stale.length ? 'Потрібно оновити: ' + stale.length : 'Усі актуальні',
          opts.adapters, on => { opts.adaptersTouched = true; opts.adapters = on; }, why || !stale.length && 'Усі середовища вже актуальні')));

      const actKey = [tauri, canUpdate, running, Boolean(dInfo?.prev)];
      sys.keep(coreActions, actKey, () => [
        box('build-actions',
          FW.primary('Оновити програму', () => desk().act('update_core', { options: { tests: opts.tests, adapters: opts.adapters } }), 'refresh'),
          tauri && dInfo?.prev && FW.btn('Повернути попередню', async () => {
            if (!await FW.confirm('Повернути попередню версію?', 'Ядро перезапуститься зі збереженої попередньої збірки.', 'Повернути', true)) return;
            await desk().act('update_rollback');
          })),
        !tauri && el('small', { class: 'build-note' }, 'Доступно у вікні Frankenstein.exe')
      ].filter(Boolean));
      const btns = coreActions.querySelectorAll('.btn');
      btns.forEach(b => FW.off(b, why));
    }

    function paintShell(tauri, dInfo, running, problem) {
      const serverInfo = D.info || {};
      const badgeKey = !tauri ? 'web' : !dInfo ? 'load' + (problem?.text || '') : dInfo.shell_changed ? 'changed' : dInfo.source ? 'ok' : 'nosrc';
      sys.keep(shellHeadBadge, badgeKey, () => shellBadge(tauri, dInfo, problem));

      const shellAgo = dInfo?.shell_changed ? ago(dInfo.shell_changed) : '';
      const instAgo = dInfo?.installer_built ? ago(dInfo.installer_built) : '';
      const valsKey = [tauri, Boolean(dInfo), dInfo?.shell_version, dInfo?.shell_changed, dInfo?.shell_file, shellAgo, Boolean(dInfo?.source), Boolean(dInfo?.installer), instAgo];
      sys.keep(shellVals, valsKey, () => FW.values({
        Версія: dInfo?.shell_version ? 'Frankenstein.exe · ' + dInfo.shell_version : 'Frankenstein.exe',
        'Зміни оболонки': tauri && dInfo?.shell_changed
          ? fileVal(dInfo.shell_file, shellAgo)
          : (tauri && dInfo?.source ? 'Без змін' : ''),
        Інсталятор: tauri && dInfo
          ? (dInfo.installer ? (instAgo ? 'зібрано ' + instAgo : 'готовий') : 'ще не зібрано')
          : ''
      }));

      const canBuildShell = Boolean(tauri && dInfo?.source && !running);
      const actKey = [tauri, Boolean(dInfo?.installer), canBuildShell];
      sys.keep(shellActions, actKey, () => box('build-actions',
        tauri && dInfo?.installer && FW.btn('Встановити оновлення', () => desk().invoke('open_installer'), 'download'),
        FW.btn('Зібрати інсталятор', () => desk().act('update_shell'), 'layers', '', { why: canBuildShell ? '' : !tauri ? WINDOW : running ? 'Збірка вже триває' : SOURCE })));

      const rootPath = dInfo?.root || serverInfo.root || '';
      const corePath = dInfo?.core_path || '';
      sys.keep(appPaths, [rootPath, corePath], () => {
        const entries = {};
        if (rootPath) entries['Папка ферми'] = FW.ids(rootPath);
        if (corePath) entries['Збірка ядра'] = FW.ids(corePath);
        return Object.keys(entries).length ? FW.values(entries) : [];
      });
      appPaths.hidden = !rootPath && !corePath;

      const autoOn = Boolean(dInfo?.autostart);
      sys.keep(appOpts, [tauri, autoOn], () => box('build-opts',
        optRow('Автозапуск із Windows', 'Одразу в системний трей', autoOn, async on => {
          const saved = await desk().invoke('set_autostart', { on });
          if (desk().info) desk().info.autostart = Boolean(saved);
          return Boolean(saved) === on;
        }, !tauri && WINDOW)));

      sys.keep(appActions, [tauri], () => [
        box('build-actions',
          FW.btn('Відкрити логи', () => desk().invoke('open_folder', { which: 'logs' }), 'script', 'small', { why: !tauri && WINDOW }),
          FW.btn('Відкрити папку ферми', () => desk().invoke('open_folder', { which: 'root' }), 'folder', 'small', { why: !tauri && WINDOW })),
        !tauri && el('small', { class: 'build-note' }, 'Доступно у вікні Frankenstein.exe')
      ].filter(Boolean));
    }

    function paintJob(job) {
      const show = Boolean(job && (job.running || job.kind));
      jobCard.hidden = !show;
      if (!show) return;
      const title = KIND_TITLE[job.kind] || 'Оновлення програми';
      if (jobTitle.textContent !== title) jobTitle.textContent = title;
      const stateKey = job.running ? 'run' : job.error ? 'bad' : 'ok';
      sys.keep(jobBadge, stateKey, () => job.running ? FW.pill('Триває', 'blue') : job.error ? FW.pill('Помилка', 'bad') : FW.pill('Готово', 'ok'));

      const steps = Array.isArray(job.steps) ? job.steps : [];
      sys.keep(jobSteps, steps, () => steps.map(stepItem));

      const msg = job.error || job.done || '';
      if (jobResult.textContent !== msg) jobResult.textContent = msg;
      jobResult.className = 'build-result' + (job.error ? ' bad' : job.done ? ' ok' : '');
      jobResult.hidden = !msg;

      const content = Array.isArray(job.log) ? job.log.join('\n') : '';
      if (jobLog.textContent !== content) {
        const atBottom = jobLog.scrollHeight - jobLog.scrollTop - jobLog.clientHeight < 24;
        jobLog.textContent = content;
        if (atBottom || job.running) jobLog.scrollTop = jobLog.scrollHeight;
      }
      if (jobDetails.open !== logOpen) jobDetails.open = logOpen;
    }

    function paintChanges() {
      const dInfo = desk()?.info;
      const list = Array.isArray(D[LOG]?.commits) && D[LOG].commits.length ? D[LOG].commits : dInfo?.recent_commits;
      sys.keep(changesHost, list || null, commitList);
    }

    body.paint = () => {
      const tauri = hasTauri();
      const dInfo = desk()?.info || null;
      const job = desk()?.job || null;
      const running = Boolean(desk()?.updating || job?.running);
      const problem = tauri ? desk().problem : null;
      paintProblem(problem);
      buyer?.paint();
      paintCore(tauri, dInfo, running, problem);
      paintShell(tauri, dInfo, running, problem);
      paintJob(job);
      paintChanges();
    };
    return body;
  }

  FW.on('desktop', () => {
    const page = document.querySelector('#view-system .build-page');
    page?.paint?.();
  });

  sys.tabs.build = {
    async render() {
      // The answer of the shell repaints the page when it comes; a slow one never holds the tab.
      if (hasTauri()) Promise.all([desk().refreshInfo(), desk().refreshJob()]);
      await Promise.all([FW.load('info'), FW.updates.sync(), FW.load(LOG).catch(() => {})]);
      return { body: createView() };
    }
  };
})();
