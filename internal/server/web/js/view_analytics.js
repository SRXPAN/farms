'use strict';
(() => {
  const { el, box, row, stack, small, btn, primary, badge, pill, logo, empty, kpi, subnav, drawer, form, field, input, number, area, values, ids, copy, num, date, send, load, data: D } = FW;

  const COHORTS = [[2, '2 год'], [6, '6 год'], [24, '24 год'], [72, '3 д'], [168, '7 д'], [720, '30 д']];

  const sumMetric = (videos, key) => videos.length && videos.some(v => v[key] != null)
    ? videos.reduce((acc, v) => acc + (Number(v[key]) || 0), 0)
    : null;

  function kpiCards(data) {
    const videos = data.videos || [];
    const views = sumMetric(videos, 'views');
    const known = videos.filter(v => v.views != null).length;
    const clicksKnown = videos.some(v => v.clicks_known);
    const clicks = clicksKnown ? videos.reduce((acc, v) => acc + (v.clicks_known ? Number(v.clicks) || 0 : 0), 0) : null;
    const avg = known && views != null ? Math.round(views / known) : null;
    const nonPublic = FW.brand ? 'Публічні ролики бренду' : `Приватні ${num(data.private)} · За посил. ${num(data.unlisted)} · Чернетки ${num(data.drafts)} · Невідомо ${num(data.unknown)}`;

    return box('analytics-kpis',
      kpi('videos', 'Опубліковано', num(videos.length), nonPublic, FW.hint('Враховуються публічні ролики. Інші типи видимості наведено окремо.')),
      kpi('eye', 'Перегляди', num(views), known < videos.length ? `Виміряно ${known} із ${videos.length}` : 'Усі публічні відео'),
      kpi('heart', 'Лайки', num(sumMetric(videos, 'likes')), 'Сума за публічними роликами'),
      kpi('chat', 'Коментарі', num(sumMetric(videos, 'comments')), 'Сума за публічними роликами'),
      kpi('cursor', 'Кліки', num(clicks), clicksKnown ? 'Трекер або ручне введення' : 'Ще немає переходів'),
      kpi('chart', 'Середнє на відео', num(avg), known ? `Середнє по ${known} рол.` : 'Потрібні виміри')
    );
  }

  function anglesSection(data) {
    const brandMap = new Map((D.brands || []).map(b => [b.id, b.name]));
    for (const v of data.videos || []) {
      if (v.brand_id && v.brand) brandMap.set(v.brand_id, v.brand);
    }
    const all = Object.entries(data.angles || {}).flatMap(([brandId, list]) =>
      (list || []).map(a => ({ ...a, brand: brandMap.get(brandId) || 'Бренд' }))
    );
    const top = all.filter(a => a.tier === 'Top');
    const weak = all.filter(a => a.tier === 'Weak');

    const groupCard = (title, items, tone, emptyNote) => box('card stack',
      row(el('h3', {}, title), pill(num(items.length), tone)),
      items.length
        ? box('list', items.map(a => box('angle-item',
          box('grow', el('strong', {}, a.title), small(`${a.brand} · вибірка ${num(a.samples)}`)),
          pill(`${num(a.views)} пер.`, tone)
        )))
        : small(emptyNote)
    );

    return box('stack',
      FW.h('Чого навчається сценарій', small('Порівнюємо перегляди за перші 24 години.')),
      box('angles-split',
        groupCard('Що залітає', top, 'ok', 'Поки замало вимірів для визначення лідерів.'),
        groupCard('Що слабше', weak, 'warn', 'Поки немає сюжетів із низьким охопленням.')
      )
    );
  }

  function clicksControl(v) {
    if (v.tracked) {
      return small(v.synced_at ? `Трекер (${num(v.clicks)}) · ${date(v.synced_at)}` : 'Синхронізація трекера очікується');
    }
    const countInput = number('clicks', v.clicks_known ? v.clicks : '', 0, 9007199254740991, {
      'aria-label': 'Кліки для публікації',
      placeholder: 'Кліки'
    });
    const submit = el('button', { type: 'submit', class: 'btn small' }, 'Зберегти');
    const inline = el('form', { class: 'clicks-inline' }, countInput, submit);
    inline.addEventListener('submit', e => {
      e.preventDefault();
      FW.busy(submit, async () => {
        await send('publications/' + v.id + '/clicks', { clicks: Number(countInput.value) }, 'Кліки збережено');
        FW.refresh();
      });
    });
    return inline;
  }

  function openObservationDrawer(v) {
    const d = drawer('Виміри в Studio · ' + (v.angle || v.topic || v.brand));
    const nowLocal = new Date(Date.now() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    const cohortGrid = box('cohort-grid', COHORTS.map(([h, label]) =>
      box('cohort-cell', small(label), el('strong', {}, num(v.cohorts?.[h])))
    ));
    const meta = values({
      Канал: `${FW.label(v.platform)} · ${v.handle}`,
      Оновлено: v.metrics_checked_at ? date(v.metrics_checked_at) : '—',
      'Помилок збору': v.collection_failures ? num(v.collection_failures) : '0'
    });

    form(d, 'Зберегти зріз', async data => {
      await send('publications/' + v.id + '/observation', {
        observed_at: new Date(data.observed_at).toISOString(),
        views: Number(data.views),
        retention_bp: data.retention ? Math.round(Number(data.retention) * 100) : null,
        subscribers_delta: data.subs ? Number(data.subs) : null
      }, 'Вимір збережено');
    },
    box('stack tight', el('strong', {}, 'Зрізи за віком публікації'), cohortGrid),
    meta,
    ids({ Публікація: v.id, Трекінг: v.tracking_url }),
    field('Час знімка', input('observed_at', nowLocal, { type: 'datetime-local', required: true }),
      'Фактичний час знімка показників у вашому часовому поясі.'),
    FW.fields(
      field('Перегляди', number('views', v.views ?? '', 0)),
      field('Утримання, %', number('retention', v.retention_bp == null ? '' : (v.retention_bp / 100).toFixed(2), 0, 1000, { step: '0.01', required: false })),
      field('Δ підписників', number('subs', v.subscribers_delta ?? '', -1e10, 1e10, { required: false }))
    ));
  }

  function performanceList(videos) {
    if (!videos.length) {
      return box('card', empty('videos', 'Поки немає публічних роликів', 'Після публікації відео з’являться тут разом із переглядами та кліками.'));
    }
    const posts = new Map(D.publications.map(p => [p.id, p.variant_id]));
    const all = new Map(D.variants.map(v => [v.id, v]));
    const sorted = [...videos].sort((a,b) => (b.views ?? -1) - (a.views ?? -1));
    const cards = sorted.map(v => {
      const id = posts.get(v.id);
      const variant = all.get(id);
      const title = v.angle || v.topic || (variant && FW.videoName(variant)) || v.brand || 'Публічне відео';
      const subtitle = [v.brand, v.topic, v.published_at ? date(v.published_at) : null].filter(Boolean).join(' · ');
      const stat = (label, val) => box('perf-stat', small(label), el('strong', {}, val));

      return box('perf-card',
        box('split',
          box('item perf-title',
            id ? el('button', { type: 'button', class: 'perf-cover', 'aria-label': 'Відкрити відео ' + title, onclick: () => FW.studio(id, v.id) },
              variant && (variant.has_cover || variant.has_video) ? FW.preview(variant, title) : FW.icon('play')) : logo(v.platform),
            box('grow', el('strong', {}, title), row(FW.icon(v.platform, 16), small(v.handle + ' · ' + subtitle)))),
          row(clicksControl(v), btn('Виміри (Studio)', () => openObservationDrawer(v), 'clock', 'small'))
        ),
        box('perf-stats',
          stat('Перегляди', num(v.views)),
          stat('Лайки', num(v.likes)),
          stat('Коментарі', num(v.comments)),
          stat('Утримання', v.retention_bp == null ? '—' : num(v.retention_bp / 100) + '%'),
          stat('Δ підписників', num(v.subscribers_delta))
        )
      );
    });
    return box('card stack',
      FW.h('Топ відео за переглядами', small('Кліки без трекера можна ввести вручну.')),
      box('list', cards.slice(0, 5)),
      cards.length > 5 && FW.detail('Інші відео · ' + (cards.length - 5), box('list', cards.slice(5)))
    );
  }

  function shieldView(accounts) {
    if (!accounts.length) {
      return box('card', empty('shield', 'Ще немає підключених каналів', 'Додайте канал, щоб відстежувати зміни охоплення.', primary('Додати канал', () => FW.accountForm())));
    }
    return box('shield-grid', accounts.map(a => box('card stack',
      box('split',
        row(logo(a.platform, 22), stack(el('strong', {}, a.handle), small(`${a.brand} · ${FW.label(a.platform)}`))),
        badge(a.health_status)
      ),
      values({
        'Серія низьких переглядів': num(a.zero_view_streak),
        'Медіана / поріг': `${num(a.baseline)} / ${num(a.threshold)}`,
        Причина: FW.label(a.reason, 'У межах норми'),
        'Пауза до': a.cooldown_until ? date(a.cooldown_until) : '—'
      }),
      a.health_status === 'HEALTHY'
        ? small('Канал працює у штатному режимі.')
        : btn('Зняти паузу', () => FW.resetShield(a), 'shield', 'small')
    )));
  }

  function replyView() {
    const comment = area('comment', '', 4, { required: true, placeholder: 'Вставте коментар глядача, щоб підготувати влучну відповідь…' });
    const output = box('reply-output', small('Чернетка відповіді з’явиться тут.'));
    let latestReply = '';
    const copyBtn = btn('Скопіювати', () => copy(latestReply), 'copy', 'small', { disabled: true });
    const submitBtn = el('button', { type: 'submit', class: 'btn primary' }, FW.icon('chat', 17), 'Згенерувати відповідь');
    const replyForm = el('form', { class: 'stack' },
      field('Коментар глядача', comment, 'Використовується локальна модель (LM Studio) без залучення хмарного API.'),
      row(submitBtn),
      box('stack tight', box('split', el('strong', {}, 'Чернетка відповіді'), copyBtn), output)
    );

    replyForm.addEventListener('submit', e => {
      e.preventDefault();
      const text = comment.value.trim();
      if (!text) return;
      FW.busy(submitBtn, async () => {
        output.replaceChildren(small('Генеруємо відповідь…'));
        try {
          const res = await send('reply', { comment: text });
          latestReply = res.reply || '';
          output.textContent = latestReply || 'Модель повернула порожню відповідь.';
          copyBtn.disabled = !latestReply;
          if (latestReply) FW.toast('Чернетка відповіді готова');
        } catch (err) {
          latestReply = '';
          copyBtn.disabled = true;
          output.replaceChildren(small(FW.errorText(err)));
          throw err;
        }
      });
    });

    return box('card stack', FW.h('Швидка відповідь на коментар'), replyForm);
  }

  FW.views.analytics = async sub => {
    const nav = subnav('analytics', sub, [
      ['', 'Огляд', 'chart'],
      ['money', 'Доходи й витрати', 'wallet'],
      ['health', 'Захист Shield', 'shield'],
      ['reply', 'Відповіді на коментарі', 'chat']
    ]);
    const tools = [
      primary('Оновити статистику', () => send('metrics/collect', {}, 'Збір статистики запущено'), 'refresh')
    ];

    if (sub === 'reply') {
      return { tools, body: stack(nav, replyView()) };
    }
    if (sub === 'money') {
      await load('economics');
      return { tools, body: stack(nav, FW.economics(D.economics)) };
    }
    await load(sub === 'health' ? 'analytics accounts' : 'analytics economics brands accounts publications variants');
    const all = D.analytics || {};
    const data = { ...all, videos: (all.videos || []).filter(v => FW.inBrand(v.brand_id)),
      accounts: (all.accounts || []).filter(a => FW.inBrand(FW.accountBrand(a.id))),
      angles: Object.fromEntries(Object.entries(all.angles || {}).filter(([brand]) => FW.inBrand(brand))) };
    if (sub === 'health') {
      return { tools, body: stack(nav, shieldView(data.accounts || [])) };
    }
    const totals = FW.finances(D.economics);
    const money = box('card money-glance',
      row(FW.icon('wallet'), el('strong', {}, FW.brand ? 'Уся ферма за місяць' : 'За місяць'), small(D.economics.month)),
      row(small('Дохід'), el('strong', {}, FW.money(totals.income))),
      row(small('Витрати'), el('strong', {}, FW.money(totals.cost))),
      row(small('Прибуток'), el('strong', {}, FW.money(totals.profit))),
      el('a', { class: 'text-link', href: '#analytics/money' }, 'До звіту', FW.icon('arrow', 16)));
    const trendCard = box('card stack',
      FW.h('Сумарні перегляди · 14 днів', small((FW.brand ? 'Уся ферма, ' : '') + 'час UTC')),
      (data.videos || []).some(v => v.views != null)
        ? FW.trend?.(data.days)
        : empty('chart', 'Поки немає вимірів', 'Динаміка переглядів з’явиться після збору перших показників.')
    );
    return {
      tools,
      body: stack(
        nav,
        kpiCards(data), money,
        box('pair', trendCard, FW.compare?.(data.videos || [])),
        anglesSection(data),
        performanceList(data.videos || [])
      )
    };
  };
})();
