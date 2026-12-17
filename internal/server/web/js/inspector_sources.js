'use strict';
// Inspector panels of the first column and of the two entries of the pipeline.
(() => {
  const { el, box, row, stack, btn, primary, badge, callout, small, pill, detail, link, ids, data: D } = FW;

  // ---------- new videos ----------
  async function openTopicVideo() {
    await FW.load('topics brands');
    const topics = (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));
    if (!topics.length) return FW.topicForm();
    const d = FW.drawer('Створити відео за темою', 'compact');
    const count = FW.number('count', 1, 1, 5);
    const mode = FW.select('mode', [['video', 'Змонтувати готове відео'], ['draft', 'Створити лише чернетку кадрівки']], 'video', {
      onchange: () => {
        count.disabled = mode.value === 'draft';
        if (count.disabled) count.value = 1;
      }
    });
    FW.form(d, 'Запустити створення', async data => {
      const draft = data.mode === 'draft';
      await FW.send('topics/' + encodeURIComponent(data.topic_id) + '/generate',
        { count: draft ? 1 : Number(data.count) || 1, draft }, draft ? 'Створюємо чернетку кадрівки' : 'Запущено створення відео');
    },
    FW.field('Тема', FW.select('topic_id', topics.map(t => [t.id, t.query + ' · ' + FW.brandName(t.brand_id)]), topics[0].id, { required: true })),
    FW.field('Режим', mode, 'Чернетка дозволяє змінити кадри й озвучку до рендера.'),
    FW.field('Кількість роликів (1–5)', count));
  }
  FW.sourceForm = () => {
    const d = FW.drawer('Додати відео-донора', 'compact');
    FW.form(d, 'Додати джерело', async data => {
      const res = await FW.send('sources', { url: data.url });
      FW.toast(res?.existed ? 'Таке джерело вже є в черзі' : 'Джерело додано в чергу');
      if (data.run_now === 'yes') await FW.send('run', { dry_run: false }, 'Запущено обробку черги');
      return { afterClose: () => FW.openNode('import') };
    },
    FW.field('Посилання на відео (YouTube, TikTok, Instagram, X)',
      FW.input('url', '', { type: 'url', required: true, placeholder: 'https://www.youtube.com/watch?v=...' }),
      'Найкраще підходять інтерв’ю або подкасти тривалістю від 2 хвилин.'),
    FW.check('run_now', 'Одразу запустити обробку черги', true));
  };
  FW.newVideo = () => FW.choose('Як створити відео?', [
    ['bulb', 'За темою', 'Ферма підбере чисті кадри, напише сценарій, озвучить і змонтує відео', openTopicVideo],
    ['film', 'З інтерв’ю або подкасту', 'Додайте посилання, щоб нарізати вертикальні фрагменти', FW.sourceForm]
  ]);

  // ---------- topic ----------
  const topicVideos = t => FW.newest((D.variants || []).filter(v => v.source_id === 'src_' + t.id));
  FW.inspectors.topic = {
    idle: n => n.data.shots_clean ? 'Кадри зібрано. Можна створювати відео.' : 'Почніть із пошуку чистих кадрів.',
    actions: ({ data: t }) => {
      const count = el('input', { type: 'number', min: 1, max: 5, value: 1, required: true, class: 'count-box', 'aria-label': 'Кількість відео' });
      return [primary('Створити відео', () => count.reportValidity() && FW.generate(t, Number(count.value)), 'play'), count,
        btn('Знайти кадри', () => FW.scout(t), 'search'),
        btn('Лише кадрівка', () => FW.generate(t, 1, true), 'script', '', { title: 'Створити чернетку, щоб змінити кадри й текст до монтажу' })];
    },
    async body({ data: t }) {
      const brand = (D.brands || []).find(b => b.id === t.brand_id);
      const drafts = D.topics?.drafts?.[t.id] || [];
      const [shots, angles] = await Promise.all([FW.shotGrid(t), FW.angleList(t)]);
      const format = FW.policyEditor('topics', t, brand, true);
      return [
        FW.section('Керування', box('split', box('grow', el('strong', {}, 'Автопілот теми'),
          small(FW.count(t.posts_per_day || 1, 'відео', 'відео', 'відео') + ' на добу, запас від ' + FW.count(t.min_clean_shots || 8, 'кадру', 'кадрів', 'кадрів'))),
        FW.topicSwitch(t)), format, btn('Усі налаштування теми', () => FW.topicSettings(t), 'settings', 'small')),
        drafts.length > 0 && FW.section('Чернетки кадрівки', box('lines', drafts.map((id, i) => FW.rowLine(FW.icon('script'), 'Сценарій ' + (i + 1), 'Чекає на редагування',
          btn('Редагувати кадрівку', () => FW.openStory({ id, brand_name: brand?.name }), 'edit', 'small'))))),
        shots, angles,
        FW.section('Відео за темою', FW.videoDeck(topicVideos(t), 'Перші ролики з’являться тут після монтажу.')),
        FW.brandRow(t.brand_id)];
    }
  };

  // ---------- news feed ----------
  FW.pollFeeds = async () => {
    const rep = await FW.act('feeds/poll', { auto_draft: false });
    FW.toast('Оновлено стрічок — ' + (rep.polled ?? 0) + ', нових ідей — ' + (rep.added ?? 0));
  };
  function feedItem(it) {
    const meta = [FW.date(it.published_at || it.created_at), it.status !== 'NEW' && FW.label(it.status)].filter(Boolean).join(' · ');
    return box('idea', it.url && link(it.url, it.title) || el('strong', {}, it.title), small(meta),
      it.summary && el('small', { class: 'clamp' }, it.summary),
      it.status === 'PROMOTED' ? it.topic_id && btn('Показати тему', () => FW.openNode('topic:' + it.topic_id), 'bulb', 'small')
        : row(btn('Зробити темою', async () => {
          const topic = await FW.act('feeds/items/' + it.id + '/promote', {}, t => 'Створено тему «' + t.query + '»');
          FW.placed('topic')(topic);
        }, 'bulb', 'small primary'), btn('Сховати', () => FW.act('feeds/items/' + it.id + '/dismiss', {}, 'Ідею приховано'), 'close', 'small ghost')));
  }
  FW.inspectors.feed = {
    idle: n => n.state + '.',
    actions: ({ data: f }) => {
      const active = f.status === 'ACTIVE';
      return [primary('Оновити зараз', FW.pollFeeds, 'refresh'),
        btn(active ? 'Пауза' : 'Відновити', () => FW.act('feeds/' + f.id, { status: active ? 'PAUSED' : 'ACTIVE' },
          active ? 'Стрічку поставлено на паузу' : 'Стрічку відновлено', 'PUT'), active ? 'pause' : 'play'),
        btn('Видалити', async () => {
          if (!await FW.confirm('Видалити стрічку?', 'Стрічка більше не даватиме ідей. Уже створені теми залишаться.', 'Видалити', true)) return;
          await FW.act('feeds/' + f.id, undefined, 'Стрічку видалено', 'DELETE');
        }, 'trash', 'danger ghost')];
    },
    body({ data: f }) {
      const items = (D.feeds?.items || []).filter(i => i.feed_id === f.id).slice(0, 15);
      return [FW.section('Свіжі ідеї', items.length ? box('ideas', items.map(feedItem)) : small('Нових ідей немає. Натисніть «Оновити зараз».')),
        FW.section('Параметри', FW.values({ Джерело: FW.label(f.provider), Фільтр: f.target, Країна: f.geo,
          'Перевірка кожні': f.poll_interval_min + ' хв', 'Остання перевірка': f.last_polled_at ? FW.date(f.last_polled_at) : 'Ще не було' })),
        FW.brandRow(f.brand_id), ids({ Стрічка: f.id })];
    }
  };

  // ---------- donor channel ----------
  FW.donorName = c => String(c.channel_url || '').replace(/^https:\/\/(www\.)?(youtube\.com|tiktok\.com)\/?/, '').replace(/\/(videos|shorts)$/, '') || 'Канал-донор';
  FW.inspectors.donor = {
    idle: n => n.state + '.',
    actions: ({ data: c }) => [primary('Перевірити зараз', () => FW.act('channels/poll', {}, 'Перевірку каналів запущено'), 'refresh'),
      btn(c.paused ? 'Відновити' : 'Пауза', () => FW.act('channels/' + c.id, { status: c.paused ? 'ACTIVE' : 'PAUSED' },
        c.paused ? 'Перевірку каналу відновлено' : 'Канал поставлено на паузу', 'PUT'), c.paused ? 'play' : 'pause'),
      btn('Видалити', async () => {
        if (!await FW.confirm('Видалити канал-донор?', 'Ферма більше не стежитиме за цим каналом. Завантажені відео залишаться.', 'Видалити', true)) return;
        await FW.act('channels/' + c.id, undefined, 'Канал видалено', 'DELETE');
      }, 'trash', 'danger ghost')],
    body: ({ data: c }) => [FW.section('Параметри', link(c.channel_url, 'Відкрити канал'),
      FW.values({ Платформа: FW.label(c.platform), 'Перевірка кожні': c.poll_interval_min + ' хв',
        'Остання перевірка': c.last_polled_at ? FW.date(c.last_polled_at) : 'Ще не було', 'Невдалих перевірок': c.poll_failures || null,
        'Наступна спроба': c.retry_at && FW.date(c.retry_at) })),
    FW.section('Що далі', small('Нові відео каналу потрапляють у чергу імпорту, де ферма обирає найкращі фрагменти.'),
      btn('Черга імпорту', () => FW.openNode('import'), 'download', 'small')),
    FW.brandRow(c.brand_id), ids({ Канал: c.id })]
  };

  // ---------- donor import ----------
  FW.retryNow = (entity, item, onDone) => {
    const next = Date.parse(item.next_retry_at);
    if (!Number.isFinite(next)) return null;
    const due = next <= Date.now(), variant = entity === 'variant';
    if (due && !(variant && ['PENDING', 'MUTATED', 'RENDERED'].includes(item.status))) return null;
    const hint = variant ? 'Запуститься лише цей ролик.' : 'Очікування припиниться й почнеться обробка загальної черги.';
    return row(small(due ? 'Готово до повтору' : 'Наступна спроба · ' + FW.when(next)), btn('Повторити зараз', async () => {
      if (!variant && !await FW.confirm('Повторити обробку зараз?', hint, 'Запустити')) return;
      await FW.send('retry-now', { entity, id: item.id }, 'Запущено повторну обробку');
      await onDone?.();
      await FW.refresh();
    }, 'play', 'small primary', { title: hint }));
  };
  FW.retryButton = (entity, item) => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(item.status)
    ? btn('Повторити', () => FW.act('retry', { entity, id: item.id, force: false }, 'Повернуто в чергу'), 'refresh', 'small')
    : FW.retryNow(entity, item);
  const trouble = x => (x.error_code || x.error_reason) && callout(
    [x.error_code && FW.label(x.error_code), x.error_reason && FW.human(x.error_reason)].filter(Boolean).join(' · '), 'bad', 'alert');

  function sourceLine(s) {
    const t = FW.json(s.triage_json);
    const meta = [FW.label(s.origin_platform), s.duration_sec && FW.duration(s.duration_sec), t.language && FW.label(t.language, ''),
      t.words_per_min && Math.round(t.words_per_min) + ' слів/хв'].filter(Boolean).join(' · ');
    return box('idea', box('split', el('strong', { class: 'clamp' }, s.title || FW.label(s.origin_platform, 'Джерело')), badge(s.status)), small(meta),
      trouble(s), row(link(s.url, 'Оригінал'), FW.retryButton('source', s)));
  }
  function clipLine(c) {
    return box('idea', box('split', el('strong', {}, FW.duration(c.start_ms / 1000) + ' – ' + FW.duration(c.end_ms / 1000)), badge(c.status)),
      c.hook_score != null && small('Оцінка хука ' + c.hook_score.toFixed(2)), trouble(c), FW.retryButton('clip', c));
  }
  FW.runActions = () => {
    const busy = Boolean(FW.run?.running);
    return [primary('Обробити чергу', () => FW.act('run', { dry_run: false }, 'Обробку черги розпочато'), 'play'),
      btn('Пробний запуск', () => FW.act('run', { dry_run: true }, 'Пробний запуск розпочато'), 'compass', '', { title: 'Перевірити чергу без змін у файлах і базі' })]
      .map(b => { b.disabled = busy; return b; });
  };
  FW.inspectors.import = {
    idle: () => 'Черга донорів чекає на обробку.',
    actions: () => [...FW.runActions(), btn('Додати відео', FW.sourceForm, 'plus')],
    async body() {
      await FW.load('run');
      const sources = D.sources || [], clips = D.clips || [];
      const bad = clips.filter(c => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(c.status));
      const list = detail('Нарізані фрагменти · ' + clips.length, clips.length ? box('ideas', clips.slice(0, 60).map(clipLine)) : small('Фрагментів ще немає.'));
      list.open = bad.length > 0;
      return [FW.section('Останній запуск', FW.runSummary(FW.run || D.run)),
        FW.section(box('split', el('h3', {}, 'Відео-донори'), pill(FW.num(sources.length))),
          sources.length ? box('ideas', sources.slice(0, 30).map(sourceLine)) : small('Додайте посилання на інтерв’ю або подкаст, щоб нарізати з нього ролики.')),
        stack(list)];
    }
  };
})();
