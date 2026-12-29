'use strict';
// Inspector panels of the first column and of the donor import.
(() => {
  const { el, box, btn, primary, badge, lines, line, link, section, data: D } = FW;
  const stuck = item => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(item.status);
  const remove = (title, path, done, note = '', cls = '') => FW.ib('Видалити', 'trash', async () => {
    if (await FW.confirm(title, note, 'Видалити', true)) await FW.act(path, undefined, done, 'DELETE');
  }, cls);
  const pause = (path, on) => btn(on ? 'Пауза' : 'Увімкнути', () => FW.act(path, { status: on ? 'PAUSED' : 'ACTIVE' }, on ? 'На паузі' : 'Увімкнено', 'PUT'), on ? 'pause' : 'play');
  const every = minutes => !minutes ? 'Вручну' : minutes % 60 ? minutes + ' хв' : minutes / 60 + ' год';

  // ---------- news feed ----------
  FW.pollFeed = async f => {
    const rep = await FW.act('feeds/poll', { feed_id: f.id });
    if (rep.errors?.length) throw Error('Стрічка не відповіла: ' + rep.errors[0]);
    const added = rep.added ?? 0;
    FW.toast(rep.promoted > 0 ? `Нових ідей: ${added} · тем: ${rep.promoted}` : `Нових ідей: ${added}`);
  };
  const idea = it => line(null, box('stack-tight', it.url && link(it.url, it.title) || el('strong', {}, it.title), FW.small(FW.date(it.published_at || it.created_at))), null,
    it.status === 'PROMOTED' ? it.topic_id && btn('Тема', () => FW.openNode('topic:' + it.topic_id), null, 'small') : [
      btn('У тему', async () => FW.placed('topic')(await FW.act('feeds/items/' + it.id + '/promote', {}, 'Тему створено')), null, 'small'),
      FW.ib('Сховати', 'close', () => FW.act('feeds/items/' + it.id + '/dismiss', {}, 'Сховано'), 'small')]);
  // Topics made from this feed go to work without a click.
  const autopilot = f => {
    const button = FW.switcher('Автозапуск тем у роботу', f.auto_autopilot, async enabled => {
      f.auto_autopilot = (await FW.act('feeds/' + encodeURIComponent(f.id) + '/autopilot', { enabled }, enabled ? 'Автозапуск увімкнено' : 'Автозапуск вимкнено', 'PUT')).enabled;
    });
    button.dataset.feedAutopilot = f.id;
    return button;
  };
  FW.inspectors.feed = {
    actions: ({ data: f }) => [primary('Опитати фід', () => FW.pollFeed(f), 'refresh'), pause('feeds/' + f.id, f.status === 'ACTIVE'), remove('Видалити стрічку?', 'feeds/' + f.id, 'Стрічку видалено')],
    ids: ({ data: f }) => [f.id],
    body({ data: f }) {
      const items = (D.feeds?.items || []).filter(i => i.feed_id === f.id && i.status !== 'DISMISSED').slice(0, 15);
      return [
        f.last_error && FW.callout(FW.errorText(f.last_error), 'bad'),
        section('Ідеї', items.length ? lines(items.map(idea)) : FW.none()),
        section('Параметри',
          lines(line(null, 'Авто-теми', null, FW.switcher('Авто-теми', f.auto_draft !== false, next => FW.act('feeds/' + f.id, { auto_draft: next }, next ? 'Авто-теми увімкнено' : 'Авто-теми вимкнено', 'PUT'))),
            line(null, 'Автозапуск тем у роботу', null, autopilot(f))),
          FW.values({
            Статус: FW.label(f.status),
            Адреса: f.provider === 'custom_rss' ? link(f.target, f.target) || f.target : null,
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
    const { run } = await FW.send('retry', { entity, id: item.id, force: false });
    if (run) FW.track(run, true);
    else FW.toast('Повернуто в чергу');
    await onDone?.();
    await FW.refresh();
  }, null, 'small') : FW.retryNow(entity, item, onDone);
  const reason = x => x.error_code ? FW.label(x.error_code, '') : x.error_reason && FW.human(x.error_reason);

  // Video slots of topics are stored as clips too, but they have nothing to do with the import.
  FW.donorClips = () => (D.clips || []).filter(c => !c.source_id.startsWith('src_top_'));
  // A redraw puts the half-typed link and the caret back, so the panel never waits for the field.
  const typed = { text: '', caret: 0 };
  function linkField() {
    const form = FW.sourceLinkForm({ now: true, done: () => {
      typed.text = '';
      document.querySelectorAll('#inspector input[name="source_url"]').forEach(field => { field.value = ''; });
    } });
    const field = form.querySelector('input');
    field.value = typed.text;
    field.addEventListener('focus', () => field.setSelectionRange(typed.caret, typed.caret), { once: true });
    for (const type of ['input', 'keyup', 'click']) {
      field.addEventListener(type, () => Object.assign(typed, { text: field.value, caret: field.selectionStart ?? field.value.length }));
    }
    return form;
  }

  const RANK = { failed: 0, processing: 1, queued: 2, ready: 3 };
  const imports = () => [...(D.sources || [])].sort((a, b) => (RANK[a.state] ?? 2) - (RANK[b.state] ?? 2));
  const importRow = s => {
    const title = FW.sourceTitle(s), why = [s.duration_sec > 0 && FW.duration(s.duration_sec), FW.sourceReason(s)].filter(Boolean).join(' · ');
    const retry = FW.sourceRetry(s);
    return el('div', { class: 'import-row', 'data-source': s.id },
      box('import-head', FW.icon(['youtube', 'tiktok'].includes(s.origin_platform) ? s.origin_platform : 'film', 16),
        el('strong', { class: 'import-title', title }, title), FW.sourceBadge(s)),
      box('import-foot', box('import-facts', why && el('small', {}, why), retry && el('small', { class: s.retry_overdue ? 'import-late' : '' }, retry)),
        FW.sourceActions(s, { compact: true })));
  };
  async function clearFailed(ids) {
    if (!await FW.confirm('Очистити збійні відео?', 'Збійні відео без фрагментів зникнуть зі списку (' + ids.length + ').', 'Очистити', true)) return;
    await FW.act('sources/clear-failed', { ids }, reply => 'Прибрано: ' + reply.deleted);
  }
  const keyed = (detail, key) => {
    detail.firstElementChild.dataset.key = key;
    return detail;
  };

  FW.inspectors.import = {
    // Every number and row of the panel. An open journal or a focused field never holds a redraw back.
    signature: () => [FW.sourceSummary(), Boolean(FW.run?.running), FW.run?.finished_at,
      (D.sources || []).map(s => [s.id, s.title, s.duration_sec, s.state, s.retry_overdue, s.next_retry_at, s.error_code, s.error_reason]),
      FW.donorClips().map(c => [c.id, c.status, c.error_code])],
    editable: false,
    // «Обробити чергу» lives in the strip under the schema, the dry run in the palette.
    actions: () => [btn('Оновити джерела', FW.refreshSources, 'play', 'primary', { 'data-key': 'refresh', why: FW.whyBusy(),
      title: 'Перевірити стрічки й донорів, повторити прострочені збої' })],
    async body() {
      await FW.load('run');
      const all = imports(), clips = FW.donorClips(), sum = FW.sourceSummary(), overall = FW.sourcesOverall(sum);
      const failed = all.filter(s => s.state === 'failed').map(s => s.id);
      const clip = c => line(null, FW.duration(c.start_ms / 1000) + ' – ' + FW.duration(c.end_ms / 1000), reason(c), badge(c.status), FW.retryButton('clip', c));
      const list = clips.length > 0 && keyed(FW.detail('Фрагменти · ' + clips.length, lines(clips.slice(0, 60).map(clip))), 'clips');
      if (list) list.open = clips.some(stuck);
      const run = FW.run || D.run, last = FW.runSummary(run);
      return [
        section('Додати відео', linkField()),
        section(box('split', el('h3', {}, 'Імпорт і черга'), FW.pill(overall.text, overall.tone, { 'data-import-state': overall.tone })),
          sum.total > 1 && box('import-total', FW.sourcesBar(sum), el('small', {}, FW.sourcesLine(sum))),
          failed.length > 1 && box('import-bulk',
            btn('Повторити збої', () => FW.retrySources(failed), 'refresh', 'small', { 'data-key': 'retry-all' }),
            btn('Очистити збої', () => clearFailed(failed), 'trash', 'small danger', { 'data-key': 'clear-all' })),
          all.length ? box('import-rows', all.slice(0, 30).map(importRow)) : FW.none('Ще немає відео донорів'),
          all.length > 30 && FW.small('Ще ' + (all.length - 30) + ' у студії')),
        list,
        last && keyed(FW.detail('Останній запуск' + (run.error && !run.running ? ' · Помилка' : ''), last), 'last-run')
      ];
    }
  };
})();
