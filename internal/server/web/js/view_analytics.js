'use strict';
// Analytics mode: reach, money, Shield and comment replies.
(() => {
  const { el, box, btn, small, lines, line, num, send, data: D } = FW;
  const COHORTS = [[2, '2 год'], [6, '6 год'], [24, '1 д'], [72, '3 д'], [168, '7 д'], [720, '30 д']];
  FW.stat = (name, value, note) => box('stat', el('small', {}, name), el('strong', {}, value), note && el('small', {}, note));
  FW.table = (head, rows) => box('table-scroll', el('table', {}, el('thead', {}, el('tr', {}, head.map(h => el('th', {}, h)))),
    el('tbody', {}, rows.map(cells => el('tr', {}, cells.map(c => el('td', {}, c)))))));

  // One wide card: the totals on top. A total with a history is a tab that draws its line below.
  let metric = 'views';
  function overview(data) {
    const videos = data.videos, days = data.days || [];
    const known = videos.filter(v => v.views != null), clicks = videos.filter(v => v.clicks_known);
    const other = FW.brand ? 0 : data.private + data.unlisted + data.drafts + data.unknown;
    const views = days.map(d => ({ date: d.date, value: Number(d.views) || 0 }));
    const daily = views.slice(1).map((d, i) => ({ date: d.date, value: Math.max(0, d.value - views[i].value) }));
    const farm = FW.brand && 'уся ферма', watched = known.length > 0;
    const lines = { views: [views, 'Перегляди, разом'], daily: [daily, 'Перегляди за день'] };
    const plot = box('metric-plot');
    const tiles = [
      ['Публікації', num(videos.length), other > 0 && 'Не публічні: ' + num(other)],
      ['Перегляди', watched ? num(FW.sum(known, 'views')) : '—', known.length < videos.length && `Виміряно ${known.length} / ${videos.length}`, watched && 'views'],
      ['За добу', watched && daily.length ? '+' + num(daily.at(-1).value) : '—', farm, watched && daily.length && 'daily'],
      ['Середнє', watched ? num(Math.round(FW.sum(known, 'views') / known.length)) : '—'],
      ['Кліки', clicks.length ? num(FW.sum(clicks, 'clicks')) : '—']
    ].map(([name, value, note, key]) => el(key ? 'button' : 'div', { class: 'stat metric', ...(key && { type: 'button', 'data-metric': key, onclick: () => pick(key) }) },
      small(name), el('strong', {}, value), note && el('small', { class: 'metric-note' }, note)));
    function pick(key) {
      metric = key;
      tiles.forEach(t => t.dataset.metric && t.setAttribute('aria-pressed', String(t.dataset.metric === key)));
      const [points, label] = lines[key];
      plot.replaceChildren(small([label, points.length + ' днів', farm].filter(Boolean).join(' · ')), FW.trend(points, { label }));
    }
    if (watched && days.length) pick(metric);
    return box('metric-card', box('metric-tabs', tiles), watched && days.length ? plot : null);
  }
  function angles(data) {
    const all = Object.values(data.angles).flat().filter(Boolean);
    const part = (title, tier) => {
      const items = all.filter(a => a.tier === tier);
      return items.length > 0 && FW.panel({ title }, lines(items.map(a => line(null, a.title, null, el('b', {}, num(a.views))))));
    };
    const parts = [part('Сильні сюжети', 'Top'), part('Слабкі сюжети', 'Weak')].filter(Boolean);
    return parts.length > 0 && box('pg-pair even', parts);
  }

  // One form for the Studio numbers and for clicks without a tracker.
  function observation(v) {
    const now = new Date(Date.now() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    const optional = (name, max, attrs = {}) => FW.number(name, '', attrs.min ?? 0, max, { required: false, ...attrs });
    const clicks = v.tracked ? null : FW.number('clicks', v.clicks_known ? v.clicks : '', 0, 9007199254740991, { required: false });
    FW.form(FW.drawer(v.angle || v.topic || v.handle), 'Зберегти', async data => {
      if (data.views) {
        await send('publications/' + v.id + '/observation', { observed_at: new Date(data.observed_at).toISOString(), views: Number(data.views),
          retention_bp: data.retention ? Math.round(Number(data.retention) * 100) : null, subscribers_delta: data.subs ? Number(data.subs) : null });
      }
      if (data.clicks && Number(data.clicks) !== (v.clicks_known ? v.clicks : null)) await send('publications/' + v.id + '/clicks', { clicks: Number(data.clicks) });
      FW.toast('Вимір збережено');
    },
    box('stats compact', COHORTS.map(([h, label]) => FW.stat(label, num(v.cohorts?.[h])))),
    FW.field('Час виміру', FW.input('observed_at', now, { type: 'datetime-local', required: true })),
    FW.fields(FW.field('Перегляди', optional('views')), clicks && FW.field('Кліки', clicks),
      FW.field('Утримання, %', optional('retention', 1000, { step: '0.01' })), FW.field('Підписники, ±', optional('subs', 1e10, { min: -1e10 }))));
  }
  // Views carry a bar of their share of the best video, the number headers sort the table.
  function videosTable(videos) {
    if (!videos.length) return FW.panel({ title: 'Відео' }, FW.empty('Публічних відео ще немає'));
    const posts = new Map((D.publications || []).map(p => [p.id, p.variant_id]));
    const peak = Math.max(1, ...videos.map(v => Number(v.views) || 0));
    const views = v => {
      const bar = el('i');
      bar.style.setProperty('--w', ((Number(v.views) || 0) / peak).toFixed(3));
      return box('cell-bar', el('span', {}, num(v.views)), v.views != null && bar);
    };
    const value = key => v => v[key] ?? null;
    return FW.panel({ title: 'Відео', note: '14 днів' }, FW.sortTable('analytics-videos', [
      { label: 'Відео', cell: v => box('table-name', FW.icon(v.platform, 16), el('button', { type: 'button', class: 'line-open ellipsis', onclick: () => FW.studio(posts.get(v.id), v.id) }, v.angle || v.topic || v.brand), el('small', {}, v.handle)) },
      { label: 'Перегляди', cell: views, value: value('views') },
      { label: 'Лайки', cell: v => num(v.likes), value: value('likes') },
      { label: 'Коментарі', cell: v => num(v.comments), value: value('comments') },
      { label: 'Утримання', cell: v => v.retention_bp == null ? '—' : num(v.retention_bp / 100) + '%', value: value('retention_bp') },
      { label: 'Кліки', cell: v => v.clicks_known ? num(v.clicks) : '—', value: v => v.clicks_known ? v.clicks : null },
      { label: '', cell: v => FW.ib('Додати вимір', 'edit', () => observation(v), 'small') }], videos, 1));
  }

  // One card per channel: the 24-hour threshold, the baseline and the series of drops behind the decision.
  const cell = (name, value) => el('div', {}, el('small', {}, name), el('b', {}, value == null ? '—' : num(value)));
  const channelCard = a => el('article', { class: 'pg-panel ch-card', 'data-health': FW.tone(a.health_status) || 'ok', 'data-account': a.id },
    box('ch-top', FW.icon(a.platform, 18), box('ch-name', el('strong', { title: a.handle }, a.handle), el('small', {}, FW.label(a.platform))), FW.badge(a.health_status)),
    box('ch-numbers', cell('Медіана', a.baseline), cell('Поріг', a.threshold), cell('Просідання', a.zero_view_streak || 0)),
    a.cooldown_until && small('Пауза до ' + FW.when(a.cooldown_until)),
    box('ch-actions', btn('Канал', () => FW.openNode('acc:' + a.id), 'flow', 'small'), btn('Налаштувати', () => FW.openNodeStudio({ type: 'channel', id: a.id }), 'sliders', 'small')));
  const shield = accounts => accounts.length ? box('pg-channels', accounts.map(channelCard)) : FW.empty('Каналів ще немає');

  function reply() {
    const comment = FW.area('comment', '', 4, { required: true }), answer = FW.area('answer', '', 4, { readonly: true, 'aria-label': 'Відповідь' });
    const submit = el('button', { type: 'submit', class: 'btn primary' }, 'Написати відповідь');
    const result = el('div', { class: 'stack', hidden: true }, answer, box('row', btn('Скопіювати', () => FW.copy(answer.value), 'copy')));
    return FW.panel({ title: 'Відповідь на коментар', note: 'Локальна модель' }, el('form', { class: 'stack narrow', onsubmit: e => {
      e.preventDefault();
      FW.busy(submit, async () => {
        answer.value = (await send('reply', { comment: comment.value.trim() })).reply || '';
        result.hidden = !answer.value;
      });
    } }, FW.field('Коментар', comment), box('row', submit), result));
  }

  FW.views.analytics = async sub => {
    const nav = FW.subnav('analytics', sub, [['', 'Огляд'], ['money', 'Гроші'], ['health', 'Захист'], ['reply', 'Відповіді']]);
    if (sub === 'reply') return { nav, body: reply() };
    if (sub === 'money') return { nav, ...await FW.moneyPage() };
    const studio = btn('Воронка і GeoROI', () => FW.openNodeStudio({ type: 'analytics', brand: FW.brand || '' }), 'sliders');
    studio.title = 'Студія аналітики: воронка, квоти регіонів, авто-клони';
    const weekBtn = FW.brand ? btn('Мій тиждень', () => FW.producerWeek('brands/' + encodeURIComponent(FW.brand) + '/producer-'), 'calendar') : null;
    const tools = [weekBtn, studio, btn('Оновити', () => send('metrics/collect', {}, 'Збір метрик запущено'), 'refresh')].filter(Boolean);
    await FW.load('analytics brands accounts publications variants script/state');
    if (new URLSearchParams(location.search).get('weekly') === '1') {
      history.replaceState(null, '', location.pathname + '#analytics');
      const {brand} = await FW.get('producer-weekly');
      if (brand && D.brands.some(b => b.id === brand)) {
        await FW.producerWeek('brands/' + encodeURIComponent(brand) + '/producer-');
      }
    }
    const all = D.analytics || {};
    const data = { ...all, videos: (all.videos || []).filter(v => FW.inBrand(v.brand_id)), accounts: (all.accounts || []).filter(a => FW.inBrand(FW.accountBrand(a.id))),
      angles: Object.fromEntries(Object.entries(all.angles || {}).filter(([brand]) => FW.inBrand(brand))) };
    if (sub === 'health') return { nav, tools, body: shield(data.accounts) };
    const measured = data.videos.some(v => v.views != null);
    const pickBrandPrompt = !FW.brand && (D.brands || []).length > 1
      ? FW.panel({ title: 'Мій тиждень' }, box('stack',
        el('p', {}, 'У вас кілька проєктів. Виберіть бренд у меню зліва, щоб побачити його тижневі рішення, економіку й витрачений час без змішування даних.'),
        box('row', ...(D.brands || []).slice(0, 6).map(b => btn(b.name, () => FW.setBrand(b.id), null, 'small')))))
      : null;
    const emptyWhy = !data.videos.length ? FW.panel({ title: 'Чому даних ще немає' },
      el('p', {}, 'Тут з’являться перегляди, утримання й тижневі підсумки після перших публікацій і збору метрик. Локальне збереження MP4 не вимагає аналітики.')) : null;
    return { nav, tools, body: box('pg-stack', ...[measured ? box('pg-pair wide', overview(data), FW.compare(data.videos)) : overview(data),
      pickBrandPrompt, emptyWhy,
      FW.brand && await FW.producerReview(FW.brand).catch(() => FW.callout('Огляд продюсера зараз недоступний', 'warn')),
      videosTable(data.videos), await FW.formatResults().catch(() => FW.callout('Порівняння відео зараз недоступне', 'warn')), angles(data)].filter(Boolean)) };
  };
})();
