'use strict';
// Node Studio «Джерела»: links, donor channels and feeds that bring material to a brand, the rules of
// their check and every imported video. States of the videos come from source_state.js.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const SHORT = { gamerpower: 'GamerPower', steam_news: 'Steam', hackernews: 'Hacker News', reddit_json: 'Reddit', google_trends_rss: 'Trends' };
  const MONO = { gamerpower: 'GP', steam_news: 'St', hackernews: 'HN', reddit_json: 'Rd', google_trends_rss: 'Tr' };
  const name = p => FW.label(p, SHORT[p] || 'Стрічка');
  const mono = p => el('span', { class: 'st-mono', title: name(p) }, MONO[p] || icon('rss', 14));
  const feedsOf = ctx => ctx.data.feeds || [];
  // The switches of a feed as the draft holds them, the stored state as a fallback.
  const switches = (ctx, f) => ctx.draft.feeds?.[f.id] || { active: f.status === 'ACTIVE', auto_draft: Boolean(f.auto_draft) };
  const safeHref = raw => FW.link(raw, '')?.href || null;
  const siteOf = f => { try { return new URL(f.target).hostname.replace(/^www\./, ''); } catch { return f.target; } };
  const feedName = f => f.provider === 'custom_rss' ? siteOf(f) : name(f.provider);

  // Reads the node again and puts the unsaved changes of the same brand back.
  const reloadKept = async (ctx, selection = {}) => {
    const keep = ctx.changes(), before = ctx.saved.feeds || {}, previous = ctx.node;
    const bodies = () => [...ctx.panel.body.querySelectorAll('.ns-col-body')], tops = bodies().map(b => b.scrollTop);
    await ctx.reload(selection);
    bodies().forEach((b, i) => { b.scrollTop = tops[i] || 0; });
    if (ctx.node === previous || ctx.node?.brand_id !== previous.brand_id || !Object.keys(keep).length) return;
    for (const [k, v] of Object.entries(keep)) {
      if (k !== 'feeds') { ctx.set(k, v); continue; }
      const feeds = structuredClone(ctx.draft.feeds);
      for (const [id, flags] of Object.entries(v)) {
        if (!feeds[id]) continue;
        for (const key of ['active', 'auto_draft']) {
          if (flags[key] !== before[id]?.[key]) feeds[id][key] = flags[key];
        }
      }
      ctx.set('feeds', feeds);
    }
    ctx.redraw();
  };

  // Forms are shared with the canvas.
  FW.studioAdd = async (ctx, kind, provider) => {
    const brand = ctx.node.brand_id;
    let pick;
    const created = async row => {
      if (!ctx.panel.dialog.open || (row?.brand_id || pick?.value) !== brand) return;
      const selection = { feed: '', donor: '' };
      if (row?.id) selection[kind] = row.id;
      await reloadKept(ctx, selection);
    };
    await ({ feed: FW.feedForm, donor: FW.donorForm })[kind](created);
    const top = [...document.querySelectorAll('dialog.drawer[open]')].at(-1);
    pick = top?.querySelector('select[name="brand_id"]');
    if (pick && [...pick.options].some(o => o.value === brand)) pick.value = brand;
    const select = top?.querySelector('select[name="provider"]');
    if (provider && select) {
      select.value = provider;
      select.dispatchEvent(new Event('change'));
    }
  };

  // ---------- Матеріали ----------
  const donorsOf = ctx => (D.channels || []).filter(c => c.brand_id === ctx.node.brand_id);
  const first = (rows, id) => [...rows].sort((a, b) => Number(b.id === id) - Number(a.id === id));
  const removal = (ctx, label, question, note, path, after) => {
    const button = FW.ib('Видалити', 'trash', async () => {
      if (!await FW.confirm(question, note, 'Видалити', true)) return;
      await FW.send(path, undefined, 'Видалено', 'DELETE');
      await after?.();
      await reloadKept(ctx);
      await FW.refresh();
    }, 'small');
    button.setAttribute('aria-label', 'Видалити · ' + label);
    return button;
  };

  const donorRow = (ctx, c) => {
    const paused = c.paused || c.brand_active === false, failed = c.poll_failures > 0;
    const [state, tone] = paused ? ['Пауза', 'warn'] : failed ? ['Збій', 'bad'] : ['Активний', 'ok'];
    const title = FW.donorName(c), href = safeHref(c.channel_url);
    const note = failed && c.retry_at && !paused ? 'Повтор ' + FW.when(c.retry_at) : c.last_polled_at ? 'Перевірено ' + FW.when(c.last_polled_at) : 'Ще не перевірено';
    return el('div', { class: 'st-row st-source', 'data-donor': c.id, 'aria-current': c.id === ctx.target.donor ? 'true' : null },
      icon(['youtube', 'tiktok'].includes(c.platform) ? c.platform : 'film', 16),
      box('st-grow', href ? el('a', { class: 'ellipsis', href, target: '_blank', rel: 'noopener noreferrer', title }, title) : el('strong', { class: 'ellipsis' }, title),
        el('small', { class: 'ellipsis' }, note)),
      FW.pill(state, tone),
      removal(ctx, title, 'Видалити донора?', 'Нові відео з «' + title + '» більше не з’являться. Уже додані залишаться.', 'channels/' + encodeURIComponent(c.id), () => FW.load('channels')));
  };

  const feedRow = (ctx, f) => {
    const s = switches(ctx, f), title = feedName(f);
    const meta = [f.provider !== 'custom_rss' && f.target, f.provider !== 'custom_rss' && f.geo, (f.today ?? 0) + ' сьогодні'].filter(Boolean).join(' · ');
    const toggle = el('button', { type: 'button', class: 'btn switch', role: 'switch', 'aria-checked': String(s.active), 'data-feed': f.id,
      'aria-label': 'Увімкнено · ' + title, title: 'Увімкнути або вимкнути стрічку. Діє після «Зберегти»' });
    toggle.addEventListener('click', () => {
      const active = toggle.getAttribute('aria-checked') !== 'true';
      toggle.setAttribute('aria-checked', String(active));
      row.classList.toggle('st-off', !active);
      ctx.set('feeds', { ...ctx.draft.feeds, [f.id]: { ...switches(ctx, f), active } });
    });
    const row = el('div', { class: 'st-row st-source' + (s.active ? '' : ' st-off'), 'aria-current': f.id === ctx.target.feed ? 'true' : null },
      mono(f.provider),
      box('st-grow', el('strong', { class: 'ellipsis', title: f.target || title }, title),
        f.last_error ? el('small', { class: 'ellipsis st-bad', title: FW.human(f.last_error) }, FW.errorText(f.last_error))
          : el('small', { class: 'ellipsis', title: f.last_polled_at ? 'Перевірено ' + FW.when(f.last_polled_at) : 'Ще не перевірено' }, meta)),
      toggle, removal(ctx, title, 'Видалити стрічку?', '«' + title + '» і її ідеї зникнуть зі списку.', 'feeds/' + encodeURIComponent(f.id)));
    return row;
  };

  // Any RSS, Atom or site address: the core finds the feed of a site itself.
  const customFeed = ctx => {
    const field = el('input', { type: 'text', inputmode: 'url', name: 'custom_rss', required: true, maxlength: 500, placeholder: 'Власний RSS або URL', 'aria-label': 'Власний RSS або URL' });
    const add = el('button', { type: 'submit', class: 'btn icon-only', title: 'Додати стрічку', 'aria-label': 'Додати стрічку' }, icon('plus', 16));
    const form = el('form', { class: 'source-link-row' }, field, add);
    form.addEventListener('submit', e => {
      e.preventDefault();
      FW.busy(add, async () => {
        const brand = ctx.node.brand_id, geo = (D.brands || []).find(b => b.id === brand)?.market_country || 'US';
        const row = await FW.send('feeds', { brand_id: brand, provider: 'custom_rss', target: field.value.trim(), geo, auto_draft: true }, 'Стрічку додано');
        field.value = '';
        await reloadKept(ctx, { feed: row?.id || '', donor: '' });
        await FW.refresh();
      });
    });
    return form;
  };

  const input = ctx => {
    const feeds = first(feedsOf(ctx), ctx.target.feed), donors = first(donorsOf(ctx), ctx.target.donor);
    return [
      K.group('Відео за посиланням', FW.sourceLinkForm({ now: ctx.importNow ?? ctx.draft.auto_process_new !== false,
        choice: on => { ctx.importNow = on; }, done: () => refreshVideos(ctx) })),
      (donors.length > 0 || !FW.absent('source_link')) && K.group('Донорські канали · ' + donors.length,
        !FW.absent('source_link') && box('row', FW.btn('Додати донора', () => FW.studioAdd(ctx, 'donor'), 'plus', 'small')),
        donors.length > 0 && box('st-list', donors.map(c => donorRow(ctx, c)))),
      K.group('Стрічки · ' + feeds.length,
        box('row st-presets', Object.keys(SHORT).map(p => FW.btn(SHORT[p], () => FW.studioAdd(ctx, 'feed', p), 'plus', 'small', { title: 'Додати стрічку · ' + name(p) }))),
        customFeed(ctx),
        feeds.length > 0 && box('st-list', feeds.map(f => feedRow(ctx, f))))
    ];
  };

  // ---------- Налаштування ----------
  const EVERY = [[0, 'Вручну'], [180, 'Кожні 3 год'], [360, 'Кожні 6 год'], [1440, 'Щодня']];
  const LIMIT = [[0, 'Без обмежень'], [15, 'До 15 хв'], [30, 'До 30 хв'], [60, 'До 60 хв']];
  // A value set before the studio knew these choices (.env or an old form) stays visible as one more option.
  const choice = (ctx, key, title, options, label) => {
    const value = Number(ctx.saved[key] ?? 0);
    const list = options.some(([v]) => v === value) ? options : [...options, [value, label(value)]].sort((a, b) => a[0] - b[0]);
    const select = FW.select(key, list, ctx.draft[key]);
    select.addEventListener('change', () => ctx.set(key, Number(select.value)));
    return FW.field(title, select);
  };

  const settings = ctx => {
    const connected = Boolean(ctx.caps.stocks?.bgutil);
    return [
      choice(ctx, 'poll_every_min', 'Перевірка стрічок і донорів', EVERY, v => 'Кожні ' + (v % 60 ? v + ' хв' : v / 60 + ' год')),
      !FW.absent('source_link') && box('st-setting', choice(ctx, 'max_donor_min', 'Макс. тривалість відео-донора', LIMIT, v => 'До ' + v + ' хв'),
        K.note('Довші стрими пропускаються, щоб не перевантажувати транскрипцію')),
      !FW.absent('source_link') && K.toggle('Автоматично обробляти нові відео', ctx.draft.auto_process_new, next => ctx.set('auto_process_new', next)),
      !FW.absent('source_link') && K.group('Підключення', K.systemLine(ctx, 'Помічник YouTube: ' + (connected ? 'підключено' : 'не підключено'), connected ? 'ok' : '', 'bgutil:pot'))
    ];
  };

  // ---------- Результат ----------
  // The videos alone are read again: the settings being edited and the columns stay as they are.
  async function refreshVideos(ctx) {
    const node = ctx.node;
    const reply = await FW.get('studio/node?' + new URLSearchParams({ type: 'sources', brand: node.brand_id }));
    if (!ctx.panel.dialog.open || ctx.node !== node || ctx.saving) return;
    const { sources, summary, items } = ctx.data;
    if (JSON.stringify([sources, summary, items]) === JSON.stringify([reply.output.sources, reply.output.summary, reply.output.items])) return;
    Object.assign(ctx.data, reply.output);
    ctx.redraw('output');
  }
  // A running queue changes the states: follow it while the studio is open.
  const follow = ctx => {
    if (ctx.following) return;
    ctx.following = true;
    const again = () => refreshVideos(ctx).catch(() => {});
    let timer = 0;
    const watch = run => {
      clearInterval(timer);
      timer = run?.running ? setInterval(again, 5000) : 0;
    };
    ctx.cleanup(FW.on('run', run => { watch(run); again(); }));
    ctx.cleanup(() => clearInterval(timer));
    watch(FW.run);
  };

  const FILTERS = [['all', 'Усі', 'total', 'Ще немає відео'], ['queued', 'У черзі', 'queued', 'Черга порожня'], ['processing', 'У роботі', 'processing', 'Зараз нічого не обробляється'],
    ['ready', 'Готові', 'ready', 'Готових відео ще немає'], ['failed', 'Збої', 'failed', 'Збоїв немає']];

  const videoCard = (ctx, s) => {
    const title = FW.sourceTitle(s), retry = FW.sourceRetry(s, true), reason = FW.sourceReason(s);
    const facts = [s.duration_sec > 0 && FW.duration(s.duration_sec), reason].filter(Boolean).join(' · ');
    return el('div', { class: 'st-card', 'data-source': s.id, 'data-state': s.state },
      box('st-row', icon(['youtube', 'tiktok'].includes(s.origin_platform) ? s.origin_platform : 'film', 16),
        el('strong', { class: 'st-grow ellipsis', title }, title), FW.sourceBadge(s)),
      retry && facts && K.note(facts),
      box('st-row st-card-foot', retry ? K.note(retry, s.retry_overdue ? 'bad' : 'warn') : facts && el('small', { class: 'st-grow' }, facts), FW.sourceActions(s, { done: () => refreshVideos(ctx) })));
  };

  const imported = ctx => {
    const all = ctx.data.sources || [], sum = ctx.data.summary || {};
    const now = FILTERS.find(([key]) => key === ctx.sourceFilter) || FILTERS[0];
    const shown = now[0] === 'all' ? all : all.filter(s => s.state === now[0]);
    const failed = all.filter(s => s.state === 'failed').map(s => s.id);
    const clear = async () => {
      if (!await FW.confirm('Прибрати помилки?', 'Збійні відео без фрагментів буде видалено (' + failed.length + ').', 'Прибрати', true)) return;
      await FW.send('sources/clear-failed', { ids: failed }, reply => 'Прибрано: ' + (reply?.deleted ?? 0));
      await refreshVideos(ctx);
      await FW.refresh();
    };
    return K.group('Відео донорів',
      K.chips('Стан відео', FILTERS.map(([key, text, count]) => [key, text, sum[count] ?? 0]), now[0], key => { ctx.sourceFilter = key; ctx.redraw('output'); }),
      failed.length > 0 && box('row', FW.btn('Повторити збійні', () => FW.retrySources(failed, () => refreshVideos(ctx)), 'refresh', 'small'),
        FW.btn('Прибрати помилки', clear, 'trash', 'small')),
      shown.length ? shown.map(s => videoCard(ctx, s)) : K.empty(now[3], !all.length && K.note('Додайте посилання або донора ліворуч')),
      shown.length < (sum[now[2]] ?? 0) && K.note('Показано найновіші ' + shown.length));
  };

  const itemRow = (ctx, feeds, it) => {
    const f = feeds.get(it.feed_id), href = safeHref(it.url), title = it.title || it.summary || '—';
    return box('st-row st-item' + (f && !switches(ctx, f).active ? ' st-dim' : ''),
      mono(f?.provider || it.provider),
      href ? el('a', { class: 'st-grow', href, target: '_blank', rel: 'noopener noreferrer', title }, title) : el('span', { class: 'st-grow' }, title),
      it.status === 'PROMOTED' && el('span', { class: 'st-done', title: FW.label('PROMOTED') }, icon('check', 14)),
      el('small', { class: 'st-when' }, FW.when(it.published_at || it.created_at)));
  };
  // News of the feeds, quiet until opened. A feed chosen on the schema opens it with its own news on top.
  const ideas = ctx => {
    const feeds = new Map(feedsOf(ctx).map(f => [f.id, f])), chosen = feeds.get(ctx.target.feed);
    const items = [...(ctx.data.items || [])].sort((a, b) => Number(b.feed_id === chosen?.id) - Number(a.feed_id === chosen?.id));
    if (!items.length) return null;
    const fold = FW.detail('Свіжі ідеї · ' + items.length, box('st-list', items.map(it => itemRow(ctx, feeds, it))));
    fold.open = ctx.ideasOpen ?? Boolean(chosen);
    fold.addEventListener('toggle', () => { ctx.ideasOpen = fold.open; });
    return fold;
  };

  const output = ctx => {
    follow(ctx);
    return [imported(ctx), ideas(ctx)];
  };

  // Settings change nothing in the list of videos, only a feed switch dims its ideas.
  const update = (ctx, key) => { if (key === 'feeds') ctx.redraw('output'); };

  FW.registerNodeStudio('sources', { title: 'Джерела', icon: 'rss', test: false, input, settings, output, update });
})();
