'use strict';
// Node Studio «Джерела»: the feeds, donor channels and stock libraries that bring ideas to a brand.
// Feed activity and draft creation are staged. Autopilot saves independently.
(() => {
  const { el, box, icon, data: D } = FW;
  const K = FW.studioKit;
  const SHORT = { gamerpower: 'GamerPower', steam_news: 'Steam', hackernews: 'Hacker News', reddit_json: 'Reddit', google_trends_rss: 'Trends' };
  const MONO = { gamerpower: 'GP', steam_news: 'St', hackernews: 'HN', reddit_json: 'Rd', google_trends_rss: 'Tr', pexels: 'Px', pixabay: 'Pb', bgutil: 'PO' };
  const name = p => FW.label(p, ({ pexels: 'Pexels', pixabay: 'Pixabay', bgutil: 'PO-token bgutil' })[p] || SHORT[p] || 'Стрічка');
  const ACTIVE_SRC = new Set(['DOWNLOADING', 'TRANSCRIBING', 'CUTTING', 'RUNNING']);
  const FAILED_SRC = new Set(['FAILED', 'QUARANTINE']);
  const isFailedSource = s => FAILED_SRC.has(s.status) || Boolean(s.error_reason || s.error_code || s.next_retry_at);
  const mono = p => el('span', { class: 'st-mono', title: name(p) }, MONO[p] || icon('rss', 14));
  const feedsOf = ctx => ctx.data.feeds || [];
  // The switches of a feed as the draft holds them, the stored state as a fallback.
  const switches = (ctx, f) => ctx.draft.feeds?.[f.id] || { active: f.status === 'ACTIVE', auto_draft: Boolean(f.auto_draft) };
  const safeHref = raw => {
    try {
      const u = new URL(raw);
      return ['http:', 'https:'].includes(u.protocol) && !u.username && !u.password ? u.href : null;
    } catch { return null; }
  };

  // Reads the node again and puts the unsaved changes of the same brand back.
  const reloadKept = async (ctx, selection = {}) => {
    const keep = ctx.changes(), before = ctx.saved.feeds || {}, previous = ctx.node;
    await ctx.reload(selection);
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
    ctx.redraw('settings');
    ctx.redraw('input');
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

  // ---------- Вхід ----------
  const donorsOf = ctx => (D.channels || []).filter(c => c.brand_id === ctx.node.brand_id);
  const donorRow = (ctx, c) => {
    const selected = c.id === ctx.target.donor;
    const paused = c.paused || c.brand_active === false;
    const tone = paused ? 'warn' : c.poll_failures > 0 ? 'bad' : 'ok';
    const state = paused ? 'Пауза' : c.poll_failures > 0 ? 'Збій' : 'Активний';
    const link = safeHref(c.channel_url);
    const title = FW.donorName(c);
    return el('div', { class: 'st-card', 'aria-current': selected ? 'true' : null },
      box('st-row', icon(['youtube', 'tiktok'].includes(c.platform) ? c.platform : 'film', 16),
        el(link ? 'a' : 'strong', { class: 'st-grow', href: link, target: '_blank', rel: 'noopener noreferrer' }, title),
        FW.pill(state, tone)),
      (selected || ctx.target.donor === true) && K.note([
        selected && 'Вибрано', c.poll_interval_min && 'Кожні ' + c.poll_interval_min + ' хв',
        c.last_polled_at ? FW.when(c.last_polled_at) : 'Ще не опитано'
      ].filter(Boolean).join(' · ')),
      c.retry_at && K.note('Повтор ' + FW.when(c.retry_at), 'warn'));
  };

  const first = (rows, id) => [...rows].sort((a, b) => Number(b.id === id) - Number(a.id === id));
  const providerPicker = ctx => box('row', Object.keys(SHORT).map(p =>
    FW.btn(SHORT[p], () => FW.studioAdd(ctx, 'feed', p), 'plus', 'small', { title: 'Додати стрічку · ' + name(p) })));

  // The only place that takes a link to one video.
  const linkForm = ctx => {
    const field = el('input', { type: 'url', required: true, placeholder: 'https://youtube.com/watch?v=…', 'aria-label': 'YouTube URL' });
    const now = el('input', { type: 'checkbox', checked: ctx.importNow || null, onchange: () => { ctx.importNow = now.checked; } });
    const add = el('button', { type: 'submit', class: 'btn' }, 'Додати');
    const form = el('form', { class: 'st-link-form' }, box('u2-url-row', field, add),
      el('label', { class: 'check', title: 'Запустити обробку черги відразу після додавання' }, now, el('span', {}, 'Одразу обробити')));
    form.addEventListener('submit', e => {
      e.preventDefault();
      FW.busy(add, async () => {
        const res = await FW.send('sources', { url: field.value.trim() });
        FW.toast(res?.existed ? 'Вже в черзі' : 'Додано в чергу');
        field.value = '';
        if (now.checked) await FW.send('run', { dry_run: false }, 'Обробку запущено');
        await reloadKept(ctx);
      });
    });
    return K.group('Відео за посиланням', form);
  };

  const input = ctx => {
    const feeds = feedsOf(ctx);
    const donors = first(donorsOf(ctx), ctx.target.donor);
    const donorGroup = K.group('Донорські канали · ' + donors.length, donors.map(c => donorRow(ctx, c)),
      box('row', FW.btn('Додати канал', () => FW.studioAdd(ctx, 'donor'), 'plus', 'small')));
    const today = FW.sum(feeds, 'today');
    const active = feeds.filter(f => switches(ctx, f).active).length;
    return [
      ctx.target.donor === true && linkForm(ctx),
      ctx.target.donor && donorGroup,
      K.group('Стрічки бренду', K.stats(K.stat('Увімкнено', active + ' / ' + feeds.length),
        K.stat('Ідей сьогодні', today, today > 0 ? 'ok' : ''), K.stat('Усього', FW.sum(feeds, 'total'))),
        active > 5 && K.note('Тест перевіряє перші 5 увімкнених стрічок')),
      K.group('Додати стрічку', providerPicker(ctx)),
      !ctx.target.donor && donorGroup,
      ctx.target.donor !== true && linkForm(ctx)
    ];
  };

  // ---------- Налаштування ----------
  function autopilot(f) {
    const row = K.toggle('Автозапуск тем у роботу', f.auto_autopilot, async enabled => {
      button.disabled = true;
      try {
        const reply = await FW.send('feeds/' + encodeURIComponent(f.id) + '/autopilot', { enabled }, 'Автозапуск збережено', 'PUT');
        f.auto_autopilot = reply.enabled;
      } catch (error) {
        FW.toast(FW.errorText(error), 'bad');
      } finally {
        button.setAttribute('aria-checked', String(!!f.auto_autopilot));
        button.disabled = false;
      }
    });
    const button = row.querySelector('button');
    button.dataset.feedAutopilot = f.id;
    return row;
  }

  const feedCard = (ctx, f) => {
    const flip = (key, next) => {
      ctx.set('feeds', { ...ctx.draft.feeds, [f.id]: { ...switches(ctx, f), [key]: next } });
      card.classList.toggle('st-off', !switches(ctx, f).active);
      if (key === 'active') ctx.redraw('input');
    };
    const meta = [f.target, f.geo].filter(Boolean).join(' · ');
    const s = switches(ctx, f);
    const selected = ctx.target.feed === f.id;
    const label = [name(f.provider), meta].filter(Boolean).join(' · ');
    const previews = (ctx.data.items || []).filter(it => it.feed_id === f.id && (it.title || it.summary)).slice(0, 5);
    const card = el('div', { class: 'st-card' + (s.active ? '' : ' st-off'), role: 'group', 'aria-label': label,
      'aria-current': selected ? 'true' : null },
      el('div', { class: 'st-card-head', title: f.last_polled_at ? 'Опитано ' + FW.when(f.last_polled_at) : null },
        mono(f.provider),
        box('st-grow', el('strong', {}, name(f.provider)), meta && el('small', {}, meta)),
        selected && FW.pill('Вибрано', 'blue'),
        f.last_error && el('i', { class: 'dot bad', title: FW.human(f.last_error) }),
        box('st-today', el('b', {}, f.today ?? 0), el('small', {}, 'сьогодні'))),
      K.toggle('Увімкнено', s.active, next => flip('active', next)),
      K.toggle('Авто-теми', s.auto_draft, next => flip('auto_draft', next)),
      autopilot(f),
      previews.length > 0 && el('ul', { class: 'u2-feed-previews' }, previews.map(it => {
        const text = it.title || it.summary;
        return el('li', { title: text }, text);
      })));
    for (const sw of card.querySelectorAll('[role="switch"]')) {
      sw.setAttribute('aria-label', sw.getAttribute('aria-label') + ' · ' + label);
    }
    return card;
  };

  const settings = ctx => {
    const feeds = first(feedsOf(ctx), ctx.target.feed), keys = ctx.caps.stocks || {};
    return [
      K.group('Стрічки', feeds.length ? feeds.map(f => feedCard(ctx, f)) : K.empty('Немає стрічок', K.note('Оберіть сайт у блоці «Додати стрічку»'))),
      // The switch of the search itself belongs to «Пошук + Vision».
      K.group('Підключення', K.stocksLine(ctx, keys),
        FW.expert() && K.systemLine(ctx, 'PO-token bgutil: ' + (keys.bgutil ? 'підключено' : 'не підключено'), keys.bgutil ? 'ok' : 'warn', 'integrations', 'bgutil:pot'))
    ];
  };

  // ---------- Результат ----------
  const sourceTitle = f => [name(f?.provider), f?.target, f?.geo].filter(Boolean).join(' · ');
  const sample = (f, titles) => box('st-sample', box('st-row', mono(f?.provider), el('strong', { class: 'st-grow' }, sourceTitle(f))),
    titles.length ? el('ul', { class: 'st-titles' }, titles.map(t => el('li', { class: 'st-grow' }, t))) : K.note('Порожньо', 'warn'));

  const itemRow = (ctx, feeds, it) => {
    const f = feeds.get(it.feed_id);
    const on = f ? switches(ctx, f).active : true;
    const href = safeHref(it.url);
    const title = it.title || it.summary || '—';
    return box('st-row st-item' + (on ? '' : ' st-dim'),
      mono(it.provider || f?.provider),
      href ? el('a', { class: 'st-grow', href, target: '_blank', rel: 'noopener noreferrer', title }, title) : el('span', { class: 'st-grow' }, title),
      it.status === 'PROMOTED' && el('span', { class: 'st-done', title: FW.label('PROMOTED') }, icon('check', 14)),
      el('small', { class: 'st-when' }, FW.when(it.published_at || it.created_at)));
  };

  const feedTest = ctx => {
    if (!ctx.test?.checks) return K.testResult(ctx);
    const checks = ctx.test.checks.map(c => ({
      ...c, label: FW.label(c.label, FW.human(c.label)), detail: c.ok ? c.detail : FW.errorText(c.detail)
    }));
    return K.testResult({ test: { ...ctx.test, checks } });
  };

  const sourceErr = s => {
    const code = s.error_code ? FW.label(s.error_code, '') : '';
    const text = s.error_reason ? FW.errorText(s.error_reason) : '';
    return [code, text && text !== code ? text : ''].filter(Boolean).join(' · ');
  };

  const sourceRow = (ctx, s) => {
    const origin = ['youtube', 'tiktok'].includes(s.origin_platform) ? s.origin_platform : 'film';
    const href = safeHref(s.url);
    const title = s.title || s.url || FW.label(s.origin_platform, 'Відео');
    const err = sourceErr(s);
    const failed = isFailedSource(s);
    const statusBadge = failed
      ? FW.badge(s.next_retry_at && !FAILED_SRC.has(s.status) ? 'WARN' : 'FAILED', s.next_retry_at ? 'Тимчас. збій' : 'Помилка')
      : ACTIVE_SRC.has(s.status)
        ? el('span', { class: 'badge blue' }, el('i', { class: 'dot blue pulse' }), FW.label(s.status, s.status))
        : FW.badge(s.status);
    const meta = [
      s.duration_sec > 0 && FW.duration(s.duration_sec),
      s.next_retry_at && 'Повтор ' + FW.when(s.next_retry_at)
    ].filter(Boolean).join(' · ');
    const retryOne = async () => {
      if (FAILED_SRC.has(s.status) || s.status === 'NEEDS_HUMAN') {
        await FW.send('retry', { entity: 'source', id: s.id }, 'Повернуто в чергу');
      } else {
        const res = await FW.send('sources/retry-failed', { ids: [s.id] });
        FW.toast('Повернуто в чергу: ' + (res?.retried ?? 0));
      }
      await reloadKept(ctx);
    };
    return el('div', { class: 'st-card' },
      box('st-row', icon(origin, 16),
        box('st-grow',
          href ? el('a', { class: 'ellipsis', href, target: '_blank', rel: 'noopener noreferrer', title }, title)
            : el('span', { class: 'ellipsis', title }, title),
          meta && el('small', {}, meta)),
        statusBadge),
      err && K.note(err, 'bad'),
      failed && box('u2-actions', FW.btn('Повторити', retryOne, 'refresh', 'small')));
  };

  const imported = ctx => {
    const list = ctx.data.sources || [];
    const failed = list.filter(isFailedSource).length;
    const queued = list.filter(s => !isFailedSource(s) && s.status === 'PENDING').length;
    const active = list.filter(s => !isFailedSource(s) && ACTIVE_SRC.has(s.status)).length;
    // Bulk actions touch only what this list shows (the brand filter applies).
    const failedIDs = () => list.filter(isFailedSource).map(s => s.id);
    const retryFailed = async () => {
      const res = await FW.send('sources/retry-failed', { ids: failedIDs() });
      FW.toast('Повернуто в чергу: ' + (res?.retried ?? 0));
      await reloadKept(ctx);
    };
    const clearFailed = async () => {
      if (!await FW.confirm('Прибрати помилки?', 'Збійні відео без фрагментів буде видалено з черги (' + failed + ').', 'Прибрати', true)) return;
      const res = await FW.send('sources/clear-failed', { ids: failedIDs() });
      FW.toast('Прибрано: ' + (res?.deleted ?? 0));
      await reloadKept(ctx);
    };
    return K.group('Імпорт · ' + list.length,
      K.stats(K.stat('У черзі', queued), K.stat('У роботі', active, active > 0 ? 'warn' : ''), K.stat('Збоїв', failed, failed > 0 ? 'bad' : '')),
      failed > 0 && box('u2-actions',
        FW.btn('Повторити збійні', retryFailed, 'refresh', 'small'),
        FW.btn('Прибрати помилки', clearFailed, 'trash', 'small')),
      list.length ? list.map(s => sourceRow(ctx, s)) : K.note('Черга імпорту порожня'));
  };

  const output = ctx => {
    const feeds = new Map(feedsOf(ctx).map(f => [f.id, f]));
    const data = ctx.test?.data;
    const samples = data && typeof data === 'object' && !Array.isArray(data) ? Object.entries(data) : [];
    const selected = feeds.get(ctx.target.feed);
    const items = ctx.data.items || [];
    const own = selected && items.filter(it => it.feed_id === selected.id);
    const rest = selected ? items.filter(it => it.feed_id !== selected.id) : items;
    const list = rows => box('st-list', rows.map(it => itemRow(ctx, feeds, it)));
    const queue = imported(ctx);
    return [
      feedTest(ctx),
      samples.length > 0 && K.group('Зразки', samples.map(([id, titles]) => sample(feeds.get(id), Array.isArray(titles) ? titles : []))),
      ctx.target.donor === true && queue,
      selected && K.group(sourceTitle(selected),
        K.note(['Усього ' + (selected.total ?? 0), selected.last_polled_at && 'Оновлено ' + FW.when(selected.last_polled_at)].filter(Boolean).join(' · ')),
        selected.last_error && K.note(FW.errorText(selected.last_error), 'bad'),
        own.length ? list(own) : K.note('Свіжих ідей з цієї стрічки немає')),
      rest.length > 0 && K.group((selected ? 'Інші стрічки' : 'Свіжі ідеї') + ' · ' + rest.length, list(rest)),
      !selected && !rest.length && !samples.length && !ctx.data.sources?.length && K.empty('Ще немає ідей',
        K.note(feeds.size ? 'Натисніть «Перевірити», щоб побачити зразки' : 'Додайте стрічку, донора або відео ліворуч')),
      ctx.target.donor !== true && queue
    ];
  };

  FW.registerNodeStudio('sources', { title: 'Джерела', icon: 'rss', input, settings, output });
})();
