'use strict';
// «Огляд»: goal-aware readiness (UX1/F02). Missing optional LLM or backups never turns a healthy local farm red/yellow.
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

  // Real faults that block local video creation vs optional capabilities shown quietly below.
  function splitIssues() {
    const errors = D.info?.config_errors || [];
    const rank = { FAIL: 0, SKIP: 1, WARN: 2 };
    const blocking = (D.doctor?.checks || [])
      .filter(c => (c.status === 'FAIL' || c.status === 'WARN' || c.status === 'SKIP' && c.required) && !(errors.length && c.name === 'config') && !FW.modelCheck(c.name))
      .sort((a, b) => rank[a.status] - rank[b.status])
      .map(c => ({ key: c.name, tab: sys.home(c.name), tone: c.status === 'FAIL' ? 'bad' : 'warn', title: sys.label(c.name), note: sys.plain(c.detail), action: 'Виправити' }));
    if (errors.length) blocking.unshift({ key: 'config', tab: 'components', tone: 'bad', title: 'Помилка в налаштуваннях', note: errors.map(sys.plain).join(' · '), action: 'Виправити' });
    if (sys.live?.blocked && !blocking.some(i => i.key === 'disk')) {
      blocking.unshift({ key: 'disk', tab: 'storage', tone: 'bad', title: 'Мало місця на диску', note: 'Вільно ' + num(sys.live.free_gb) + ' ГБ', action: 'Звільнити' });
    }
    const optional = [];
    if (D.info?.model_off) {
      optional.push({ key: 'llm', tab: 'integrations', tone: '', title: 'Модель тексту не підключено', note: 'Для власного тексту не потрібна. Додайте, щоб писати сценарії з теми', action: 'Підключити' });
    }
    if (FW.backupDue()) {
      optional.push({ key: 'backups', tab: 'storage', tone: '', title: 'Резервна копія даних', note: sys.live?.last_backup ? 'Остання ' + FW.when(sys.live.last_backup) : 'Можна налаштувати за бажання', action: 'Відкрити' });
    }
    return { blocking, optional };
  }

  function healthPanel() {
    const glyph = box('sys-health-icon'), title = el('h2', { role: 'status' }), note = small(''), list = box('lines sys-issues');
    const optWrap = box('sys-optional', small('Додаткові можливості'), box('lines'));
    const run = FW.primary('Перевірити систему', () => Promise.all([FW.diagnose(), sys.sync(), FW.load('info'), FW.readiness?.load('own_text', FW.brand)]), 'refresh');
    const panel = el('section', { class: 'sys-card sys-health', 'data-key': 'health', tabindex: -1 },
      box('sys-health-head', glyph, box('grow', title, note), run), list, optWrap);
    panel.paint = () => {
      const checks = D.doctor?.checks || [], busy = sys.busy(), { blocking, optional } = splitIssues();
      const wanted = checks.filter(c => (c.status !== 'SKIP' || c.required) && !FW.modelCheck(c.name)), ready = wanted.filter(c => c.status === 'OK').length;
      const off = checks.length - wanted.length;
      const hasFail = blocking.some(i => i.tone === 'bad');
      const [name, tone, head] = busy ? ['refresh', '', 'Перевіряємо систему']
        : D.doctorFailed ? ['alert', 'bad', 'Перевірка не вдалася']
          : blocking.length ? ['alert', hasFail ? 'bad' : 'warn', 'Потребує уваги']
            : ['good', 'ok', D.info?.model_off ? 'Можна створити відео' : 'Усе працює'];
      panel.dataset.state = busy ? 'busy' : tone;
      sys.keep(glyph, name + tone, () => el('span', { class: tone }, icon(name, 28)));
      if (title.textContent !== head) title.textContent = head;
      note.textContent = checks.length ? `${num(ready)} з ${num(wanted.length)} готові` + (off ? ` · ще ${num(off)} необов’язкових вимкнено` : '')
        : busy ? 'Це триває кілька секунд' : 'Спробуйте ще раз';
      FW.off(run, busy ? 'Перевірка вже триває' : '');
      list.hidden = !blocking.length;
      sys.keep(list, blocking, () => blocking.map(i => box('line', el('i', { class: 'dot ' + i.tone }), box('grow', el('strong', {}, i.title), i.note && small(i.note)),
        btn(i.action, () => FW.openSystemTab(i.tab, i.key), null, 'small', { 'aria-label': i.action + ': ' + i.title, 'data-fix': i.key }))));
      optWrap.hidden = !optional.length;
      const optList = optWrap.lastElementChild;
      sys.keep(optList, optional, () => optional.map(i => box('line', el('i', { class: 'dot' }), box('grow', el('strong', {}, i.title), i.note && small(i.note)),
        btn(i.action, () => FW.openSystemTab(i.tab, i.key), null, 'small ghost', { 'aria-label': i.action + ': ' + i.title, 'data-fix': i.key }))));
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
