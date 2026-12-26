'use strict';
// Inspector panels of the first column and of the donor import.
(() => {
  const { el, box, btn, primary, badge, lines, line, link, section, data: D } = FW;
  const stuck = item => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(item.status);
  const remove = (title, path, done, note = '', cls = '') => FW.ib('Видалити', 'trash', async () => {
    if (await FW.confirm(title, note, 'Видалити', true)) await FW.act(path, undefined, done, 'DELETE');
  }, cls);
  const pause = (path, on) => btn(on ? 'Пауза' : 'Увімкнути', () => FW.act(path, { status: on ? 'PAUSED' : 'ACTIVE' }, on ? 'На паузі' : 'Увімкнено', 'PUT'), on ? 'pause' : 'play');
  const every = minutes => minutes % 60 ? minutes + ' хв' : minutes / 60 + ' год';

  FW.inspectors.topic = {
    actions: ({ data: t }) => {
      const count = el('input', { type: 'number', min: 1, max: 5, value: 1, required: true, class: 'count-box', 'aria-label': 'Кількість відео' });
      return [primary('Створити відео', () => count.reportValidity() && FW.generate(t, Number(count.value)), 'play'), count,
        btn('Скаутити', () => FW.scout(t), 'search', '', { title: 'Знайти нові кадри', disabled: t.status === 'SCOUTING' }),
        btn('Чернетка', () => FW.generate(t, 1, true), 'script', '', { title: 'Змінити кадри й текст до монтажу' }),
        FW.ib('Змінити', 'edit', () => FW.topicSettings(t)),
        remove('Видалити тему?', 'topics/' + encodeURIComponent(t.id), 'Тему видалено',
          '«' + t.query + '» зникне разом із кадрами, сценаріями й неопублікованими відео. Тему з опублікованими відео видалити не можна.')];
    },
    ids: ({ data: t }) => [t.id, t.brand_id],
    async body(node) {
      const t = node.data;
      const brand = (D.brands || []).find(b => b.id === t.brand_id);
      const drafts = D.topics?.drafts?.[t.id] || [];
      const videos = FW.videoDeck(FW.newest((D.variants || []).filter(v => v.source_id === 'src_' + t.id)));
      // Older shots without a thumbnail can still supply a decoded video frame.
      const needFrames = t.shots_clean > 0 && !D.topics?.previews?.[t.id]?.length;
      const [angles, frames] = await Promise.all([FW.angleList(t).catch(() => FW.none('Сюжети недоступні')),
        needFrames && FW.shotGrid(t).catch(() => null)]);
      const shotSummary = [
        FW.count(t.shots_clean || 0, 'чистий', 'чисті', 'чистих'),
        t.shots_untagged > 0 && t.shots_untagged + ' без оцінки',
        t.shots_rejected > 0 && t.shots_rejected + ' брак'
      ].filter(Boolean).join(' · ');
      return [
        t.error_reason && FW.callout(FW.errorText(t.error_reason), 'bad'),
        FW.inspectorShots(node, t, frames),
        section('', lines(
          line(null, 'Кадри', shotSummary, btn('Студія', () => FW.studioNode('topic:' + t.id), 'sliders', 'small')),
          line(null, 'Автопілот', `${t.posts_per_day || 1}/день, запас ${t.min_clean_shots || 8}`, FW.topicSwitch(t)),
          line(null, 'Формат', null, FW.policyEditor('topics', t, brand, true)))),
        drafts.length > 0 && section('Чернетки', lines(drafts.map((id, i) => line('script', 'Чернетка ' + (i + 1), null, btn('Редагувати', () => FW.openStory({ id }), null, 'small'))))),
        videos && section('Відео', videos), angles
      ];
    }
  };

  // ---------- news feed ----------
  const pollFeeds = async f => {
    const rep = await FW.act('feeds/poll', { auto_draft: Boolean(f.auto_draft) });
    const added = rep.added ?? 0;
    FW.toast(rep.promoted > 0 ? `Нових ідей: ${added} · тем: ${rep.promoted}` : `Нових ідей: ${added}`);
  };
  const idea = it => line(null, box('stack-tight', it.url && link(it.url, it.title) || el('strong', {}, it.title), FW.small(FW.date(it.published_at || it.created_at))), null,
    it.status === 'PROMOTED' ? it.topic_id && btn('Тема', () => FW.openNode('topic:' + it.topic_id), null, 'small') : [
      btn('У тему', async () => FW.placed('topic')(await FW.act('feeds/items/' + it.id + '/promote', {}, 'Тему створено')), null, 'small'),
      FW.ib('Сховати', 'close', () => FW.act('feeds/items/' + it.id + '/dismiss', {}, 'Сховано'), 'small')]);
  FW.inspectors.feed = {
    actions: ({ data: f }) => [primary('Опитати фід', () => pollFeeds(f), 'refresh'), pause('feeds/' + f.id, f.status === 'ACTIVE'), remove('Видалити стрічку?', 'feeds/' + f.id, 'Стрічку видалено')],
    ids: ({ data: f }) => [f.id],
    body({ data: f }) {
      const items = (D.feeds?.items || []).filter(i => i.feed_id === f.id && i.status !== 'DISMISSED').slice(0, 15);
      return [
        f.last_error && FW.callout(FW.errorText(f.last_error), 'bad'),
        section('Ідеї', items.length ? lines(items.map(idea)) : FW.none()),
        section(box('split', el('h3', {}, 'Параметри'), btn('Студія', () => FW.studioNode('feed:' + f.id), 'sliders', 'small')),
          lines(line(null, 'Авто-теми', null, FW.switcher('Авто-теми', f.auto_draft !== false, next => FW.act('feeds/' + f.id, { auto_draft: next }, next ? 'Авто-теми увімкнено' : 'Авто-теми вимкнено', 'PUT')))),
          FW.values({
            Статус: FW.label(f.status),
            Країна: f.geo,
            Інтервал: every(f.poll_interval_min),
            Опитано: f.last_polled_at ? FW.when(f.last_polled_at) : 'Ще не опитано'
          }))
      ];
    }
  };

  // ---------- donor channel ----------
  FW.donorName = c => String(c.channel_url || '').replace(/^https:\/\/(www\.)?(youtube\.com|tiktok\.com)\/?/, '').replace(/\/(videos|shorts)$/, '') || 'Канал';
  FW.inspectors.donor = {
    actions: ({ data: c }) => [primary('Перевірити', () => FW.act('channels/poll', {}, 'Перевірку запущено'), 'refresh'), pause('channels/' + c.id, !c.paused),
      remove('Видалити канал-донор?', 'channels/' + c.id, 'Канал видалено')],
    ids: ({ data: c }) => [c.id],
    body: ({ data: c }) => [section('', FW.values({ Сторінка: link(c.channel_url, 'Відкрити'), Інтервал: every(c.poll_interval_min),
      Перевірено: c.last_polled_at && FW.when(c.last_polled_at), Збоїв: c.poll_failures || null, Повтор: c.retry_at && FW.when(c.retry_at) }))]
  };

  // ---------- donor import ----------
  FW.sourceForm = () => {
    const d = FW.drawer('Відео за посиланням');
    FW.form(d, 'Додати', async data => {
      const res = await FW.send('sources', { url: data.url });
      FW.toast(res?.existed ? 'Вже в черзі' : 'Додано в чергу');
      if (data.run_now === 'yes') await FW.send('run', { dry_run: false }, 'Обробку запущено');
      return { afterClose: () => FW.openNode('import') };
    },
    FW.field('Посилання', FW.input('url', '', { type: 'url', required: true, placeholder: 'https://www.youtube.com/watch?v=…' }), 'Інтерв’ю або подкаст від 2 хвилин'),
    FW.check('run_now', 'Одразу обробити', true));
  };
  FW.retryNow = (entity, item, onDone) => {
    const next = Date.parse(item.next_retry_at);
    if (!Number.isFinite(next)) return null;
    if (next <= Date.now() && !(entity === 'variant' && ['PENDING', 'MUTATED', 'RENDERED'].includes(item.status))) return null;
    return btn('Повторити зараз', async () => {
      await FW.send('retry-now', { entity, id: item.id }, 'Повтор запущено');
      await onDone?.();
      await FW.refresh();
    }, null, 'small', { title: next > Date.now() ? 'Заплановано ' + FW.when(next) : '' });
  };
  FW.retryButton = (entity, item, onDone) => stuck(item) ? btn('Повторити', async () => {
    await FW.send('retry', { entity, id: item.id, force: false }, 'Повернуто в чергу');
    await onDone?.();
    await FW.refresh();
  }, null, 'small') : FW.retryNow(entity, item, onDone);
  const reason = x => x.error_code ? FW.label(x.error_code, '') : x.error_reason && FW.human(x.error_reason);

  // Video slots of topics are stored as clips too, but they have nothing to do with the import.
  FW.donorClips = () => (D.clips || []).filter(c => !c.source_id.startsWith('src_top_'));
  FW.inspectors.import = {
    actions: () => [primary('Обробити чергу', () => FW.act('run', { dry_run: false }, 'Обробку запущено'), 'play'),
      btn('Пробний запуск', () => FW.act('run', { dry_run: true }, 'Пробний запуск'), null, '', { title: 'Без змін у файлах і базі' }), FW.ib('Відео за посиланням', 'plus', FW.sourceForm)]
      .map((b, i) => { b.disabled = i < 2 && Boolean(FW.run?.running); return b; }),
    async body() {
      await FW.load('run');
      const sources = D.sources || [], clips = FW.donorClips();
      const failed = sources.filter(s => ['FAILED', 'QUARANTINE'].includes(s.status)).length;
      const queued = sources.filter(s => s.status === 'PENDING').length;
      const readyTone = failed ? 'bad' : queued ? 'warn' : 'ok';
      const readyText = failed ? failed + ' збоїв' : queued ? queued + ' у черзі' : 'Готово';
      const retryFailed = async () => {
        const res = await FW.act('sources/retry-failed', {});
        FW.toast('Повернуто: ' + (res?.retried ?? 0));
      };
      const clearFailed = async () => {
        if (!await FW.confirm('Очистити збійні відео?', 'Збійні відео без фрагментів буде видалено (' + failed + ').', 'Очистити', true)) return;
        const res = await FW.act('sources/clear-failed', {});
        FW.toast('Прибрано: ' + (res?.deleted ?? 0));
      };
      const recovery = failed > 0 && FW.row(
        btn('Повторити збої', retryFailed, 'refresh', 'small'),
        btn('Очистити збої', clearFailed, 'trash', 'small danger'));
      const source = s => line(s.origin_platform, box('stack-tight', link(s.url, s.title || FW.label(s.origin_platform, 'Відео')),
        FW.small([s.duration_sec && FW.duration(s.duration_sec), reason(s)].filter(Boolean).join(' · '))), null, badge(s.status), [FW.retryButton('source', s),
        remove('Видалити джерело?', 'sources/' + encodeURIComponent(s.id), 'Джерело видалено', 'Разом із ним зникнуть фрагменти й неопубліковані відео з нього.', 'small')]);
      const clip = c => line(null, FW.duration(c.start_ms / 1000) + ' – ' + FW.duration(c.end_ms / 1000), reason(c), badge(c.status), FW.retryButton('clip', c));
      const list = clips.length > 0 && FW.detail('Фрагменти · ' + clips.length, lines(clips.slice(0, 60).map(clip)));
      if (list) list.open = clips.some(stuck);
      const last = FW.runSummary(FW.run || D.run);
      return [
        last && section('Останній запуск', last),
        section(box('split', el('h3', {}, 'Черга'), FW.pill(readyText, readyTone)),
          recovery,
          sources.length ? lines(sources.slice(0, 30).map(source)) : FW.none()),
        list
      ];
    }
  };
})();
