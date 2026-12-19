'use strict';
// Analytics mode: reach, money, Shield and comment replies.
(() => {
  const { el, box, btn, lines, line, section, num, send, data: D } = FW;
  const COHORTS = [[2, '2 год'], [6, '6 год'], [24, '1 д'], [72, '3 д'], [168, '7 д'], [720, '30 д']];
  FW.stat = (name, value, note) => box('stat', el('small', {}, name), el('strong', {}, value), note && el('small', {}, note));
  FW.table = (head, rows) => box('table-scroll', el('table', {}, el('thead', {}, el('tr', {}, head.map(h => el('th', {}, h)))),
    el('tbody', {}, rows.map(cells => el('tr', {}, cells.map(c => el('td', {}, c)))))));

  function totals(data) {
    const videos = data.videos;
    const known = videos.filter(v => v.views != null), clicks = videos.filter(v => v.clicks_known);
    const other = FW.brand ? 0 : data.private + data.unlisted + data.drafts + data.unknown;
    return box('stats', FW.stat('Публікації', num(videos.length), other > 0 && 'Не публічні: ' + num(other)),
      FW.stat('Перегляди', known.length ? num(FW.sum(known, 'views')) : '—', known.length < videos.length && `Виміряно ${known.length} / ${videos.length}`),
      FW.stat('Середнє', known.length ? num(Math.round(FW.sum(known, 'views') / known.length)) : '—'),
      FW.stat('Кліки', clicks.length ? num(FW.sum(clicks, 'clicks')) : '—'));
  }
  function angles(data) {
    const all = Object.values(data.angles).flat().filter(Boolean);
    const part = (title, tier) => {
      const items = all.filter(a => a.tier === tier);
      return items.length > 0 && section(title, lines(items.map(a => line(null, a.title, null, el('b', {}, num(a.views))))));
    };
    const parts = [part('Сильні сюжети', 'Top'), part('Слабкі сюжети', 'Weak')].filter(Boolean);
    return parts.length > 0 && box('pair', parts);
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
  function videosTable(videos) {
    if (!videos.length) return FW.empty('Публічних відео ще немає');
    const posts = new Map((D.publications || []).map(p => [p.id, p.variant_id]));
    return FW.table(['Відео', 'Перегляди', 'Лайки', 'Коментарі', 'Утримання', 'Кліки', ''], videos.map(v => [
      box('table-name', FW.icon(v.platform, 16), el('button', { type: 'button', class: 'line-open ellipsis', onclick: () => FW.studio(posts.get(v.id), v.id) }, v.angle || v.topic || v.brand), el('small', {}, v.handle)),
      num(v.views), num(v.likes), num(v.comments), v.retention_bp == null ? '—' : num(v.retention_bp / 100) + '%', v.clicks_known ? num(v.clicks) : '—',
      FW.ib('Додати вимір', 'edit', () => observation(v), 'small')]));
  }

  const shield = accounts => accounts.length ? lines(accounts.map(a => line(a.platform, a.handle, [a.baseline != null && 'Медіана ' + num(a.baseline), a.threshold != null && 'Поріг ' + num(a.threshold),
    a.zero_view_streak > 0 && FW.count(a.zero_view_streak, 'просідання', 'просідання', 'просідань'), a.cooldown_until && 'До ' + FW.when(a.cooldown_until)].filter(Boolean).join(' · '),
  FW.badge(a.health_status), btn('Канал', () => FW.openNode('acc:' + a.id), null, 'small')))) : FW.empty('Каналів ще немає');

  function reply() {
    const comment = FW.area('comment', '', 4, { required: true }), answer = FW.area('answer', '', 4, { readonly: true, 'aria-label': 'Відповідь' });
    const submit = el('button', { type: 'submit', class: 'btn primary' }, 'Написати відповідь');
    const result = el('div', { class: 'stack', hidden: true }, answer, box('row', btn('Скопіювати', () => FW.copy(answer.value), 'copy')));
    return el('form', { class: 'stack narrow', onsubmit: e => {
      e.preventDefault();
      FW.busy(submit, async () => {
        answer.value = (await send('reply', { comment: comment.value.trim() })).reply || '';
        result.hidden = !answer.value;
      });
    } }, FW.field('Коментар', comment), box('row', submit), result);
  }

  FW.views.analytics = async sub => {
    const nav = FW.subnav('analytics', sub, [['', 'Огляд'], ['money', 'Гроші'], ['health', 'Захист'], ['reply', 'Відповіді']]);
    if (sub === 'reply') return { nav, body: reply() };
    if (sub === 'money') return { nav, ...await FW.moneyPage() };
    const tools = [btn('Оновити', () => send('metrics/collect', {}, 'Збір метрик запущено'), 'refresh')];
    await FW.load('analytics brands accounts publications variants');
    const all = D.analytics || {};
    const data = { ...all, videos: (all.videos || []).filter(v => FW.inBrand(v.brand_id)), accounts: (all.accounts || []).filter(a => FW.inBrand(FW.accountBrand(a.id))),
      angles: Object.fromEntries(Object.entries(all.angles || {}).filter(([brand]) => FW.inBrand(brand))) };
    if (sub === 'health') return { nav, tools, body: shield(data.accounts) };
    const measured = data.videos.some(v => v.views != null);
    return { nav, tools, body: box('stack sections', ...[totals(data),
      measured && box('pair', section(FW.brand ? '14 днів · уся ферма' : '14 днів', FW.trend(data.days)), FW.compare(data.videos)),
      videosTable([...data.videos].sort((a, b) => (b.views ?? -1) - (a.views ?? -1))), angles(data)].filter(Boolean)) };
  };
})();
