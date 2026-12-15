'use strict';
(function () {
  const { el, api } = FW;
  let doctorLoaded = false;
  function renderConfig(info) {
    const hybrid = info.llm_routing_mode === 'hybrid';
    const rows = [
      ['Factory', 'v' + info.version + ' · ' + (info.git_commit || 'невідомий коміт')],
      ['vcs.modified', String(info.vcs_modified ?? 'невідомо')],
      ['Міграція БД', info.db_migration || '—'],
      ['Маршрутизація', hybrid ? 'hybrid: extract_clips → хмара, caption → локально (з fallback)' : 'single: усі задачі → один провайдер'],
      [hybrid ? 'Cloud LLM' : 'LLM провайдер', (info.llm_provider || '—') + ' · ' + (info.llm_model || '—')],
      ['Endpoint', info.llm_base_url || '—'],
      ['Режим', info.llm_local ? 'локальна модель (GPU_LOCK)' : 'хмара (без GPU_LOCK)'],
      ['API-ключ', info.llm_key_set ? 'задано' : 'не задано'],
    ];
    if (hybrid) {
      rows.push(['Local LLM', 'lmstudio · ' + (info.local_llm_model || '—') + ' (GPU_LOCK)'], ['Local endpoint', info.local_llm_base_url || '—']);
    }
    rows.push(['HARDWARE_DEVICE', info.hardware_device || '—'], ['FFMPEG_ENCODER', info.ffmpeg_encoder || '—'], ['.env', info.env_path]);
    document.getElementById('llm-test-btn').textContent = hybrid ? 'Тест Cloud LLM' : 'Тест LLM';
    document.getElementById('llm-test-local-btn').hidden = !hybrid;
    const kv = document.getElementById('config-kv');
    kv.replaceChildren(...rows.flatMap(([k, v]) => [el('dt', { text: k }), el('dd', { text: v })]));
    const errs = document.getElementById('config-errors');
    errs.replaceChildren(...(info.config_errors || []).map((e) => el('li', { text: e })));
  }

  async function runDoctor(btn) {
    const list = document.getElementById('doctor-list');
    list.replaceChildren(el('li', { class: 'muted', text: 'Виконується factory doctor…' }));
    await FW.busy(btn, async () => {
      const res = await api('GET', '/api/doctor');
      const cls = { OK: 'ok', WARN: 'warn', FAIL: 'bad', SKIP: 'skip' };
      list.replaceChildren(...res.checks.map((c) =>
        el('li', {}, el('span', { class: 'dot ' + (cls[c.status] || ''), title: c.status }),
          el('strong', { text: c.name }), el('span', { class: 'muted', text: c.detail }))));
      if (res.has_failures) FW.toast('Doctor знайшов обов\'язкові помилки (червоні пункти)', 'error');
    });
  }

  async function testLLM(btn) {
    const out = document.getElementById('llm-test-out');
    const target = btn.dataset.target;
    const label = target === 'local' ? 'Local LLM' : 'Cloud/основна LLM';
    out.textContent = label + ': запит до моделі…';
    await FW.busy(btn, async () => {
      const res = await api('POST', '/api/llm/test', { target });
      if (res.ok) {
        out.textContent = '✓ ' + label + ': ' + res.result.provider + ' / ' + res.result.model + ' — ' + res.result.latency_ms + ' мс';
        FW.toast(label + ' відповідає коректно', 'ok');
      } else {
        out.textContent = '✗ ' + label + ': ' + res.error;
        FW.toast(label + ': ' + res.error, 'error');
      }
    });
  }

  function renderCounts(counts) {
    const entities = ['sources', 'source_clips', 'variants', 'publications', 'brands', 'platform_accounts'];
    const rows = entities.filter((e) => counts && counts[e]).map((e) => ({ e, m: counts[e] }));
    FW.mount('counts', FW.table([
      { label: 'Сутність', render: (r) => r.e },
      { label: 'Статуси', render: (r) => (Object.keys(r.m).length === 0 ? el('span', { class: 'muted', text: '0' })
        : el('div', { class: 'row wrap' }, Object.entries(r.m).map(([s, n]) => el('span', {}, FW.badge(s), ' ', String(n))))) },
    ], rows, 'Ще немає даних — додайте бренди та донора'));
    const published = (counts && counts.publications && counts.publications.PUBLISHED) || 0;
    document.getElementById('gate-text').textContent = published + ' / 20 public';
    document.getElementById('gate-bar').style.width = Math.min(100, (published / 20) * 100) + '%';
  }

  function renderProblems(problems) {
    FW.mount('problems', FW.table([
      { label: 'Сутність', render: (p) => p.entity },
      { label: 'ID', render: (p) => el('span', { class: 'mono', text: p.id }) },
      { label: 'Статус', render: (p) => FW.badge(p.status) },
      { label: 'Причина', cls: 'err', render: (p) => FW.errText(p.error_code, p.error_reason) },
      { label: '', render: (p) => p.status === 'ACTION_REQUIRED'
        ? el('a', { href: '#outbox', text: 'Перевірити в Outbox' }) : FW.retryButton(p.entity, p.id) },
    ], problems, 'Проблемних задач немає'));
  }

  async function maintenance() {
    const status = document.getElementById('maintenance-status');
    try {
      const m = await api('GET', '/api/maintenance');
      const last = m.last_backup ? FW.fmtTime(m.last_backup) : 'немає';
      status.textContent = 'Telegram · ' + m.telegram + '  |  Бекап · ' + last + '  |  ' +
        m.free_gb.toFixed(1) + ' GiB вільно' + (m.blocked ? ' · Disk Guard блокує запуск' : '');
      status.classList.toggle('err', m.blocked);
    } catch (e) { status.textContent = e.message; }
  }

  async function show() {
    FW.autopilot();
    maintenance();
    if (FW.info) renderConfig(FW.info);
    if (!doctorLoaded) { doctorLoaded = true; runDoctor(document.getElementById('doctor-btn')); }
    try {
      const st = await api('GET', '/api/status');
      renderCounts(st.report.counts);
      renderProblems(st.report.problems);
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  setInterval(() => { if (FW.current === 'dashboard' && !document.hidden) maintenance(); }, 30000);
  FW.on('info', (info) => renderConfig(info));
  document.addEventListener('DOMContentLoaded', () => {
    for (const action of ['backup', 'cleanup']) {
      document.getElementById(action + '-btn').addEventListener('click', (e) => FW.busy(e.target, async () => {
        if (action === 'cleanup' && !confirm('Очистити прострочені файли temp і старі пакети PUBLISHED в Outbox?')) return;
        try {
          const result = await api('POST', '/api/' + action, {});
          FW.toast(result.message, 'ok');
        } finally { await maintenance(); }
      }));
    }
    document.getElementById('doctor-btn').addEventListener('click', (e) => runDoctor(e.target));
    document.getElementById('llm-test-btn').addEventListener('click', (e) => testLLM(e.target));
    document.getElementById('llm-test-local-btn').addEventListener('click', (e) => testLLM(e.target));
  });
  FW.registerTab('dashboard', show);
})();
