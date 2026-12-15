'use strict';
(function () {
  const { api, el, action, busy } = FW;
  const fmt = n => n == null ? '—' : n.toLocaleString('uk-UA');
  const card = (title, ...children) => el('article', { class: 'card' }, el('h2', { text: title }), ...children);
  function kpis(videos) {
    const sum = field => videos.length && videos.every(v => v[field] == null) ? null :
      videos.reduce((n, v) => n + (v[field] || 0), 0);
    const known = videos.filter(v => v.views != null).length;
    const items = [['Опубліковано · public', videos.length], ['Перегляди', sum('views')], ['Лайки', sum('likes')],
      ['Коментарі', sum('comments')], ['Кліки · відомі', videos.some(v => v.clicks_known) ? videos.reduce((n, v) => n + (v.clicks_known ? v.clicks : 0), 0) : null], ['Середнє на відео', known ? Math.round(sum('views') / known) : null]];
    return el('div', { class: 'kpis card' }, items.map(([label, value]) => el('div', {},
      el('span', { class: 'muted small', text: label }), el('strong', { text: fmt(value) }))));
  }

  function editClicks(v) {
    if (v.tracked) return el('div', {}, v.clicks_known ? fmt(v.clicks) : '—',
      el('div', { class: 'muted small', text: v.synced_at ? 'Трекер · ' + FW.fmtTime(v.synced_at) : 'Синхронізація недоступна' }));
    const input = el('input', { type: 'number', min: 0, value: v.clicks_known ? v.clicks : '', required: true, 'aria-label': 'Кліки ' + v.id });
    const submit = el('button', { class: 'btn small', text: 'Зберегти' });
    const form = el('form', { class: 'row clicks' }, input, submit);
    form.onsubmit = e => {
      e.preventDefault();
      busy(submit, async () => {
        await api('POST', '/api/publications/' + v.id + '/clicks', { clicks: Number(input.value) });
        FW.toast('Кліки збережено', 'ok');
        await show();
      });
    };
    return form;
  }

  function performance(videos) {
    return card('Ефективність роликів',
      el('p', { class: 'muted small', text: 'Останній зріз кожної публікації. Середнє враховує лише відео з вимірами. Ручний ввід доступний лише для посилань без трекера.' }),
      FW.table([
        { label: 'Відео', render: v => el('div', {}, v.angle || v.id,
          el('div', { class: 'muted small', text: (v.angle ? v.id + ' · ' : '') + FW.fmtTime(v.published_at) })) },
        { label: 'Бренд / тема', render: v => [v.brand, v.topic].filter(Boolean).join(' · ') },
        { label: 'Акаунт', render: v => v.platform + ' ' + v.handle },
        ...[['Перегляди', 'views'], ['Лайки', 'likes'], ['Коментарі', 'comments']].map(([label, key]) => ({
          label, cls: 'numeric', render: v => fmt(v[key])
        })),
        { label: 'Кліки', render: editClicks }
      ], videos, 'Після публікації тут з’являться ролики.'));
  }

  function rankings(data) {
    const names = new Map(data.videos.map(v => [v.brand_id, v.brand]));
    const rows = Object.entries(data.angles).flatMap(([id, group]) => (group || []).map(a => ({ ...a, brand: names.get(id) })));
    return card('Top & Weak Angles · Gemini · 24 год', FW.table([
      { label: 'Бренд', render: a => a.brand },
      { label: 'Група', render: a => el('span', { class: 'badge ' + (a.tier === 'Top' ? 'ok' : 'wait'), text: a.tier }) },
      { label: 'Кут', render: a => a.title },
      { label: 'Середні перегляди', cls: 'numeric', render: a => fmt(a.views) },
      { label: 'Вибірка', render: a => a.samples }
    ], rows, 'Потрібні метрики тематичних роликів.'));
  }

  function shield(accounts) {
    return card('Shadowban Shield', FW.table([
      { label: 'Акаунт', render: a => el('div', {}, a.brand, el('div', { class: 'muted small', text: a.platform + ' ' + a.handle })) },
      { label: 'Стан', render: a => FW.badge(a.health_status) },
      { label: 'Серія низьких переглядів', render: a => a.zero_view_streak },
      { label: 'Медіана / поріг', render: a => fmt(a.baseline) + ' / ' + fmt(a.threshold) },
      { label: 'Причина', render: a => ({ NORMAL: 'У межах норми', RESET: 'Скинуто', NO_DATA: 'Немає даних',
        NO_BASELINE: 'Мала вибірка', EXPIRED: 'Пауза минула', LOW_REACH: 'Падіння охоплення',
        MISSING_24H: 'Немає виміру за 24 год', COLLECTOR_ERROR: 'Збій збору' })[a.reason] || a.reason },
      { label: 'Пауза до', render: a => FW.fmtTime(a.cooldown_until) },
      { label: '', render: a => a.health_status === 'HEALTHY' ? '' : action('Скинути паузу', async () => {
        if (!confirm('Дозволити автопублікацію для ' + a.handle + ' за чинним розкладом?')) return;
        await api('POST', '/api/accounts/' + a.id + '/reset-shield', {});
        await show();
      }) }
    ], accounts, 'Ще немає акаунтів.'));
  }

  async function show() {
    await busy(null, async () => {
      const [data, report] = await Promise.all([api('GET', '/api/analytics'), api('GET', '/api/economics')]);
      FW.mount('metrics', el('div', {}, kpis(data.videos),
        el('p', { class: 'muted small', text: 'Поза публічними KPI · private ' + data.private +
          ' · unlisted ' + data.unlisted + ' · draft ' + data.drafts + ' · видимість невідома ' + data.unknown }),
        el('div', { class: 'grid two' },
          card('Сумарні перегляди · 14 днів, UTC', data.videos.some(v => v.views != null) ? FW.trend(data.days) : 'Поки немає вимірів'),
          FW.compare(data.videos)),
        performance(data.videos), FW.observations(data.videos, show), FW.economics(report), rankings(data), shield(data.accounts)));
    });
  }
  document.getElementById('collect').onclick = e => busy(e.target, async () => {
    FW.track(await api('POST', '/api/metrics/collect', {}));
  });
  const form = document.getElementById('draft-form');
  form.onsubmit = e => {
    e.preventDefault();
    const output = document.getElementById('draft');
    output.textContent = 'Генерація…';
    const input = form.querySelector('textarea');
    busy(form.querySelector('button'), async () => {
      try {
        const data = await api('POST', '/api/reply', { comment: input.value.trim() });
        output.textContent = data.reply;
      } catch (err) { output.textContent = err.message; }
    });
  };
  FW.registerTab('analytics', show);
})();
