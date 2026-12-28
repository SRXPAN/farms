'use strict';
// «Огляд»: what the farm does right now and only those checks that need a person.
(() => {
  const { el, box, btn, small, num, icon, data: D, sys } = FW;
  const STAGES = [['collect', 'Збір', 'download'], ['produce', 'Виробництво', 'film'], ['publish', 'Публікація', 'send'], ['gpu', 'GPU Lock', 'bolt']];

  const tile = ([key, title, glyph]) => {
    const note = el('small', { role: 'status' });
    const node = el('div', { class: 'sys-card core-tile', 'data-stage': key, 'data-key': key, tabindex: -1, title: key === 'gpu' ? 'Блокування GPU в поточному процесі' : null },
      box('core-icon', icon(glyph, 20)), el('strong', {}, title), note);
    node.paint = () => {
      const m = sys.live, gpu = key === 'gpu';
      const active = gpu ? m?.gpu_lock?.active : m?.leases_known ? m.stage_leases?.find(l => l.stage === key)?.active : null;
      const state = active == null ? 'unknown' : active ? 'active' : 'idle';
      const text = active == null ? (m === undefined ? 'Перевіряємо' : 'Немає даних') : gpu ? (active ? 'Зайнято' : 'Вільно') : active ? 'У роботі' : 'Очікує';
      node.dataset.state = state;
      if (note.textContent !== text) note.textContent = text;
    };
    return node;
  };

  // { key, tab, tone, title, note }: a check that stops or limits the work, never an optional part that is simply off.
  function issues() {
    const errors = D.info?.config_errors || [];
    const rank = { FAIL: 0, SKIP: 1, WARN: 2 };
    const list = (D.doctor?.checks || [])
      .filter(c => (c.status === 'FAIL' || c.status === 'WARN' || c.status === 'SKIP' && c.required) && !(errors.length && c.name === 'config') && !FW.modelCheck(c.name))
      .sort((a, b) => rank[a.status] - rank[b.status])
      .map(c => ({ key: c.name, tab: sys.home(c.name), tone: c.status === 'FAIL' ? 'bad' : 'warn', title: sys.label(c.name), note: sys.plain(c.detail) }));
    if (errors.length) list.unshift({ key: 'config', tab: 'components', tone: 'bad', title: 'Помилка в налаштуваннях', note: errors.map(sys.plain).join(' · ') });
    if (D.info?.model_off) list.push({ key: 'llm', tab: 'integrations', tone: 'warn', title: 'Модель тексту не підключено', note: 'Відео з вашого тексту працюють і без неї. Вона потрібна, щоб програма сама писала сценарії' });
    if (sys.live?.blocked && !list.some(i => i.key === 'disk')) list.unshift({ key: 'disk', tab: 'storage', tone: 'bad', title: 'Мало місця на диску', note: 'Вільно ' + num(sys.live.free_gb) + ' ГБ' });
    if (FW.backupDue()) list.push({ key: 'backups', tab: 'storage', tone: 'warn', title: 'Давно не було копії даних', note: sys.live?.last_backup ? 'Остання ' + FW.when(sys.live.last_backup) : 'Ще немає жодної' });
    return list;
  }

  function healthPanel() {
    const glyph = box('sys-health-icon'), title = el('h2', { role: 'status' }), note = small(''), list = box('lines sys-issues');
    const run = FW.primary('Перевірити систему', () => Promise.all([FW.diagnose(), sys.sync(), FW.load('info')]), 'refresh');
    const panel = el('section', { class: 'sys-card sys-health', 'data-key': 'health', tabindex: -1 },
      box('sys-health-head', glyph, box('grow', title, note), run), list);
    panel.paint = () => {
      const checks = D.doctor?.checks || [], busy = sys.busy(), found = issues();
      const wanted = checks.filter(c => (c.status !== 'SKIP' || c.required) && !FW.modelCheck(c.name)), ready = wanted.filter(c => c.status === 'OK').length;
      const off = checks.length - wanted.length;
      const [name, tone, head] = busy ? ['refresh', '', 'Перевіряємо систему'] : D.doctorFailed ? ['alert', 'bad', 'Перевірка не вдалася']
        : found.length ? ['alert', found.some(i => i.tone === 'bad') ? 'bad' : 'warn', 'Потребує уваги'] : ['good', 'ok', 'Усе працює'];
      panel.dataset.state = busy ? 'busy' : tone;
      sys.keep(glyph, name + tone, () => el('span', { class: tone }, icon(name, 28)));
      if (title.textContent !== head) title.textContent = head;
      note.textContent = checks.length ? `${num(ready)} з ${num(wanted.length)} готові` + (off ? ` · ще ${num(off)} необов’язкових вимкнено` : '')
        : busy ? 'Це триває кілька секунд' : 'Спробуйте ще раз';
      run.disabled = busy;
      list.hidden = !found.length;
      sys.keep(list, found, () => found.map(i => box('line', el('i', { class: 'dot ' + i.tone }), box('grow', el('strong', {}, i.title), i.note && small(i.note)),
        btn('Виправити', () => FW.openSystemTab(i.tab, i.key), null, 'small', { 'aria-label': 'Виправити: ' + i.title, 'data-fix': i.key }))));
    };
    return panel;
  }

  sys.tabs[''] = { render() {
    const parts = [...STAGES.map(tile), healthPanel()];
    const body = box('system-page', box('core-tiles', parts.slice(0, 4)), parts[4]);
    body.paint = () => parts.forEach(part => part.paint());
    sys.sync();
    FW.load('info').then(() => FW.emit('health')).catch(() => {});
    return { body };
  } };
})();
