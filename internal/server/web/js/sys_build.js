'use strict';
// «Збірка та оновлення»: which build is running, what is new in it and the way to the next one.
(() => {
  const { el, box, small, data: D, sys } = FW;
  const LOG = 'system/changelog';
  const panel = (key, title, ...content) => el('section', { class: 'sys-card', 'data-key': key, tabindex: -1 }, el('h2', {}, title), content);

  function version() {
    const info = D.info || {};
    return FW.values({ Версія: info.version || 'dev', Коміт: [info.git_commit?.slice(0, 12), info.vcs_modified && 'є локальні зміни'].filter(Boolean).join(' · '), 'База даних': info.db_migration,
      Модель: sys.model(info.llm_provider, info.llm_model), 'Локальна модель': info.local_llm_model, Обладнання: info.hardware_device, Кодер: info.ffmpeg_encoder });
  }
  function changes() {
    if (!D[LOG]) return small('Не вдалося прочитати історію змін');
    const commits = (D[LOG].commits || []).slice(0, 8);
    return commits.length ? commits.map(c => box('sys-commit', el('span', { class: 'sys-commit-msg ellipsis', title: c.subject }, c.subject),
      el('small', { class: 'sys-commit-date' }, c.date), el('code', { class: 'sys-commit-hash' }, c.hash))) : small('Немає даних Git');
  }
  // Frankenstein.exe opens the Workbench with ?shell=1. Only its own page can rebuild the core and bring the old one back.
  const update = () => new URLSearchParams(location.search).get('shell') === '1'
    ? [el('p', {}, 'Програма збере нове ядро, перевірить його й перезапуститься. Там само повертають попередню версію і збирають інсталятор.'),
      FW.row(FW.primary('Оновити або повернути версію', () => { location.href = 'http://tauri.localhost/settings.html'; }, 'refresh'))]
    : el('p', {}, 'Оновлення робиться у вікні програми Frankenstein.exe: відкрийте там цю саму вкладку. У браузері доступний лише перегляд.');

  sys.tabs.build = { async render() {
    await Promise.all([FW.load('info'), FW.load(LOG).catch(() => {})]);
    return { body: box('system-page', box('sys-pair', panel('version', 'Збірка', version()),
      panel('update', 'Оновлення', update())), panel('changes', 'Останні зміни', box('sys-changelog', changes()))) };
  } };
})();
