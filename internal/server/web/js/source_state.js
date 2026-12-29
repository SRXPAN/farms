'use strict';
// One reading of the imported videos for the card, the inspector and the studio of the node «Джерела».
// The state, the counters and the overdue mark come from the core (db.sourceState), never from here.
(() => {
  const { el, box, icon, btn, ib, data: D } = FW;
  const STATES = { queued: ['У черзі', ''], processing: ['У роботі', 'blue'], ready: ['Готово', 'ok'], failed: ['Збій', 'bad'] };
  const failures = n => FW.count(n, 'збій', 'збої', 'збоїв');

  FW.sourceState = s => {
    const key = STATES[s?.state] ? s.state : 'queued';
    return { key, text: STATES[key][0], tone: STATES[key][1] };
  };
  FW.sourceBadge = s => {
    const { key, text, tone } = FW.sourceState(s);
    return FW.pill(text, tone, { 'data-state': key });
  };
  FW.sourceTitle = s => FW.human(s?.title || '') || FW.label(s?.origin_platform, 'Відео');

  // Why it failed, in plain words, and when it is tried again. «full» adds what to do about a missed retry.
  FW.sourceReason = s => {
    if (s.state !== 'failed') return '';
    if (/UNSUPPORTED_DURATION|перевищує ліміт/i.test(s.error_reason || '')) return 'Довше за ліміт тривалості';
    const code = s.error_code ? FW.label(s.error_code, '') : '', text = s.error_reason ? FW.errorText(s.error_reason) : '';
    return [code, text !== code && text].filter(Boolean).join(' · ');
  };
  FW.sourceRetry = (s, full = false) => s.state !== 'failed' ? ''
    : s.retry_overdue ? 'Повтор прострочено' + (full ? ' · Запустити вручну' : '')
      : s.next_retry_at ? 'Повтор ' + FW.when(s.next_retry_at) : '';

  // ---------- counters ----------
  FW.sourceSummary = () => {
    const sum = D['sources/summary'];
    return sum && !Array.isArray(sum) ? sum : { total: 0, queued: 0, processing: 0, ready: 0, failed: 0, retry_overdue: 0 };
  };
  // The whole import in one word. A failure wins: the head never says «Готово» above a broken video.
  FW.sourcesOverall = (sum = FW.sourceSummary()) => sum.failed ? { text: failures(sum.failed), tone: 'bad' }
    : sum.processing ? { text: 'У роботі', tone: 'blue' }
      : sum.queued ? { text: sum.queued + ' у черзі', tone: 'blue' }
        : sum.ready ? { text: 'Готово', tone: 'ok' } : { text: 'Порожньо', tone: '' };
  FW.sourcesLine = (sum = FW.sourceSummary()) => {
    const waiting = sum.queued + sum.processing;
    if (!sum.total) return 'Черга порожня';
    if (sum.failed) return [failures(sum.failed), sum.ready && sum.ready + ' готово', waiting && waiting + ' у черзі'].filter(Boolean).join(' · ');
    return sum.ready + ' готово · ' + waiting + ' у черзі';
  };
  // Shares of the states in one strip: ready, in work, waiting, failed.
  FW.sourcesBar = (sum = FW.sourceSummary()) => {
    const host = el('div', { class: 'source-bar', role: 'img', 'aria-label': FW.sourcesLine(sum) });
    for (const [key, tone] of [['ready', 'ok'], ['processing', 'blue'], ['queued', 'wait'], ['failed', 'bad']]) {
      if (!sum[key]) continue;
      const part = el('i', { class: tone, 'data-count': sum[key] });
      part.style.flexGrow = sum[key];
      host.append(part);
    }
    return host;
  };

  // ---------- actions ----------
  FW.retrySources = async (ids, done) => {
    await FW.send('sources/retry-failed', { ids, run: true },
      reply => !reply.retried ? 'Немає що повторювати' : reply.started ? 'Повтор запущено' : 'Повернуто в чергу: ' + reply.retried);
    await done?.();
    await FW.refresh();
  };
  FW.removeSource = async (s, done) => {
    if (!await FW.confirm('Видалити відео?', '«' + FW.sourceTitle(s) + '» зникне разом із фрагментами й неопублікованими роликами з нього.', 'Видалити', true)) return;
    await FW.send('sources/' + encodeURIComponent(s.id), undefined, 'Відео видалено', 'DELETE');
    await done?.();
    await FW.refresh();
  };
  // The same three actions in the same order everywhere: retry (only a failure), open, delete.
  FW.sourceActions = (s, { done, compact = false } = {}) => {
    const key = name => ({ 'data-key': name + ':' + s.id }), open = FW.link(s.url, '');
    if (open) {
      open.className = 'btn icon-only ghost small';
      open.replaceChildren(icon('external', 16));
      Object.assign(open, { title: 'Відкрити оригінал', ariaLabel: 'Відкрити оригінал' });
    }
    const retry = () => FW.retrySources([s.id], done), attrs = { title: 'Повторити', 'aria-label': 'Повторити', ...key('retry') };
    const trash = ib('Видалити', 'trash', () => FW.removeSource(s, done), 'small');
    trash.dataset.key = 'delete:' + s.id;
    return box('source-actions', s.state === 'failed' && btn(compact ? null : 'Повторити', retry, 'refresh', compact ? 'icon-only ghost small' : 'small', attrs), open, trash);
  };
  // Checks every active feed and donor and runs the overdue retries.
  FW.refreshSources = () => FW.act('sources/refresh', {}, 'Оновлення джерел запущено');

  FW.NO_DOWNLOADER = 'Завантаження за посиланням не входить до цієї програми. Додайте власне відео або почніть із тексту чи теми';
  // Link to one video. now: starts the queue at once, asked through the checkbox when «choice» is given.
  FW.sourceLinkForm = ({ done, now = false, choice = null } = {}) => {
    const field = el('input', { type: 'url', name: 'source_url', required: true, placeholder: 'Посилання YouTube', 'aria-label': 'Посилання YouTube', 'data-key': 'source-url' });
    const add = el('button', { type: 'submit', class: 'btn' + (choice ? '' : ' icon-only'), title: 'Додати відео', 'aria-label': 'Додати відео' }, choice ? 'Додати' : icon('plus', 16));
    const check = choice && el('input', { type: 'checkbox', checked: now || null, onchange: () => choice(check.checked) });
    const closed = FW.absent('source_link');
    for (const x of [field, add]) FW.off(x, closed && FW.NO_DOWNLOADER);
    const form = el('form', { class: 'source-link-form' }, box('source-link-row', field, add), closed && FW.small(FW.NO_DOWNLOADER),
      check && !closed && el('label', { class: 'check' }, check, el('span', {}, 'Одразу обробити')));
    form.addEventListener('submit', e => {
      e.preventDefault();
      FW.busy(add, async () => {
        const added = await FW.send('sources', { url: field.value.trim() }, reply => reply?.existed ? 'Це відео вже є у списку' : 'Відео додано в чергу');
        field.value = '';
        // A busy farm refuses to start: the video is already in the list, so the panel redraws first.
        const start = check ? check.checked : now;
        if (start) await FW.send('run', { dry_run: false, source_id: added.source.id }, 'Обробку запущено').catch(error => FW.toast(FW.errorText(error), 'bad'));
        await done?.();
        await FW.refresh();
      });
    });
    return form;
  };
})();
