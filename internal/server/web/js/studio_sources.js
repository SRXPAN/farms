'use strict';
// Node Studio «Джерела»: the feeds, donor channels and stock libraries that bring ideas to a brand.
// Switches change the draft only; the headlines of a paused feed dim at once.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const SHORT = { gamerpower: 'GamerPower', steam_news: 'Steam', hackernews: 'Hacker News', reddit_json: 'Reddit', google_trends_rss: 'Trends' };
  const MONO = { gamerpower: 'GP', steam_news: 'St', hackernews: 'HN', reddit_json: 'Rd', google_trends_rss: 'Tr', pexels: 'Px', pixabay: 'Pb' };
  const name = p => FW.label(p, SHORT[p] || p || 'Стрічка');
  const mono = p => el('span', { class: 'st-mono', title: name(p) }, MONO[p] || String(p || '?').slice(0, 2));
  const feedsOf = ctx => ctx.data.feeds || [];
  // The switches of a feed as the draft holds them, the stored state as a fallback.
  const switches = (ctx, f) => ctx.draft.feeds?.[f.id] || { active: f.status === 'ACTIVE', auto_draft: Boolean(f.auto_draft) };
  const safeHref = raw => {
    try {
      const u = new URL(raw);
      return ['http:', 'https:'].includes(u.protocol) && !u.username && !u.password ? u.href : null;
    } catch { return null; }
  };

  // A form opened above a studio offers the studio's brand first.
  FW.studioFormBrand = brandID => {
    const top = [...document.querySelectorAll('dialog.drawer[open]')].at(-1);
    const pick = top?.querySelector('select[name="brand_id"]');
    if (pick && [...pick.options].some(o => o.value === brandID)) pick.value = brandID;
  };

  // New feed: the form opens above the studio; unsaved switches survive the reload.
  const addFeed = ctx => async () => {
    const keep = ctx.changes();
    await FW.feedForm(async () => {
      await ctx.reload();
      if (!ctx.node || !Object.keys(keep).length) return;
      for (const [k, v] of Object.entries(keep)) ctx.set(k, k === 'feeds' ? { ...ctx.draft.feeds, ...v } : v);
      ctx.redraw('settings');
    });
    FW.studioFormBrand(ctx.node?.brand_id);
  };

  // ---------- Вхід ----------
  const handle = raw => {
    try {
      const u = new URL(raw);
      return decodeURIComponent(u.pathname.split('/').find(p => p.startsWith('@')) || u.hostname);
    } catch { return String(raw || '—'); }
  };
  const donorRow = c => {
    const tone = c.paused ? 'warn' : c.poll_failures > 0 ? 'bad' : 'ok';
    const state = c.paused ? 'Пауза' : c.poll_failures > 0 ? 'Збій опитування' : 'Активний';
    return box('st-row', el('span', { class: 'st-plat' }, icon(['youtube', 'tiktok'].includes(c.platform) ? c.platform : 'film', 16)),
      el('span', { class: 'ellipsis', title: c.channel_url }, handle(c.channel_url)), el('i', { class: 'dot ' + tone, title: state }));
  };

  const input = ctx => {
    const feeds = feedsOf(ctx);
    const donors = (Array.isArray(D.channels) ? D.channels : []).filter(c => c.brand_id === ctx.node.brand_id);
    const today = FW.sum(feeds, 'today');
    return [
      K.stats(K.stat('Активні стрічки', feeds.filter(f => f.status === 'ACTIVE').length),
        K.stat('Ідей сьогодні', today, today > 0 ? 'ok' : ''), K.stat('Усього', FW.sum(feeds, 'total'))),
      box('st-actions', FW.btn('Стрічка', addFeed(ctx), 'plus')),
      donors.length > 0 && K.group('Донори · ' + donors.length, box('st-list', donors.map(donorRow)))
    ];
  };

  // ---------- Налаштування ----------
  const feedCard = (ctx, f) => {
    const flip = (key, next) => {
      ctx.set('feeds', { ...ctx.draft.feeds, [f.id]: { ...switches(ctx, f), [key]: next } });
      card.classList.toggle('st-off', !switches(ctx, f).active);
    };
    const meta = [f.target, f.geo].filter(Boolean).join(' · ');
    const s = switches(ctx, f);
    const card = box('st-card' + (s.active ? '' : ' st-off'),
      el('div', { class: 'st-card-head', title: f.last_polled_at ? 'Опитано ' + FW.when(f.last_polled_at) : null },
        mono(f.provider),
        box('st-grow', el('strong', { class: 'ellipsis' }, name(f.provider)), meta && el('small', { class: 'ellipsis' }, meta)),
        f.last_error && el('i', { class: 'dot bad', title: FW.human(f.last_error) }),
        box('st-today', el('b', {}, f.today ?? 0), el('small', {}, 'сьогодні'))),
      K.toggle('Увімкнено', s.active, next => flip('active', next)),
      K.toggle('Авто-теми', s.auto_draft, next => flip('auto_draft', next)));
    return card;
  };

  const stockCard = (id, title, has) => box('st-card' + (has ? '' : ' st-off'),
    box('st-card-head', mono(id), box('st-grow', el('strong', {}, title), el('small', {}, has ? 'Ключ є' : 'Немає ключа')),
      el('i', { class: 'dot' + (has ? ' ok' : ''), 'aria-hidden': 'true' })));

  const settings = ctx => {
    const feeds = feedsOf(ctx);
    const keys = ctx.caps.stocks || {};
    const any = Boolean(keys.pexels || keys.pixabay);
    return [
      K.group('Стрічки · ' + feeds.length, feeds.length ? feeds.map(f => feedCard(ctx, f)) : K.empty('Немає стрічок')),
      K.group(null, K.toggle('Стоки', ctx.draft.stock_search, v => ctx.set('stock_search', v), { disabled: !any }),
        box('st-pair', stockCard('pexels', 'Pexels', keys.pexels), stockCard('pixabay', 'Pixabay', keys.pixabay)))
    ];
  };

  // ---------- Результат ----------
  const sample = (f, titles) => box('st-sample', box('st-row', mono(f?.provider), el('strong', { class: 'ellipsis' }, name(f?.provider))),
    titles.length ? el('ul', { class: 'st-titles' }, titles.map(t => el('li', { class: 'ellipsis', title: t }, t))) : K.note('Порожньо', 'warn'));

  const itemRow = (ctx, feeds, it) => {
    const f = feeds.get(it.feed_id);
    const on = f ? switches(ctx, f).active : true;
    const href = safeHref(it.url);
    const title = it.title || it.summary || '—';
    return box('st-row st-item' + (on ? '' : ' st-dim'),
      mono(it.provider || f?.provider),
      href ? el('a', { class: 'ellipsis', href, target: '_blank', rel: 'noopener noreferrer', title }, title) : el('span', { class: 'ellipsis', title }, title),
      it.status === 'PROMOTED' && el('span', { class: 'st-done', title: FW.label('PROMOTED') }, icon('check', 14)),
      el('small', { class: 'st-when' }, FW.when(it.published_at || it.created_at)));
  };

  const output = ctx => {
    const feeds = new Map(feedsOf(ctx).map(f => [f.id, f]));
    const data = ctx.test?.data;
    const samples = data && typeof data === 'object' && !Array.isArray(data) ? Object.entries(data) : [];
    const items = ctx.data.items || [];
    return [
      K.testResult(ctx),
      samples.length > 0 && K.group('Зразки', samples.map(([id, titles]) => sample(feeds.get(id), Array.isArray(titles) ? titles : []))),
      items.length ? K.group('Свіжі ідеї · ' + items.length, box('st-list', items.map(it => itemRow(ctx, feeds, it)))) : K.empty('Ще немає ідей')
    ];
  };

  FW.registerNodeStudio('sources', { title: 'Джерела', icon: 'rss', input, settings, output });
})();
