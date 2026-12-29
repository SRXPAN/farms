'use strict';
// Checked facts before a script: the panel in «Нове відео» and in the studio «Сценарій».
// A check stores the policy and the sources of the topic. It never starts production.
(() => {
  const { el, box, icon } = FW;
  const kinds = [['auto', 'Автоматично'], ['explain', 'Пояснення'], ['news', 'Новина'], ['hypothesis', 'Гіпотеза'], ['fiction', 'Вигадка']];
  const labels = { supported: 'Є доказ', attributed: 'Заява', uncertain: 'Сумнів', unverified: 'Без підтвердження',
    conflict: 'Суперечність', superseded: 'Виправлено' };
  const confirmed = c => ['supported', 'attributed'].includes(c.status);
  const when = value => FW.date(value, { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
  const day = value => FW.date(value.length === 10 ? value + 'T12:00:00' : value, { day: '2-digit', month: '2-digit', year: 'numeric' });
  // The browser opens the page on the quoted sentence.
  const fragment = quote => '#:~:text=' + encodeURIComponent(quote).replace(/-/g, '%2D');

  const claim = (c, sources) => box('e1-claim', el('strong', { class: confirmed(c) ? 'ok' : 'warn' }, labels[c.status]), el('p', {}, c.text),
    el('small', {}, [c.reason, c.event_date && 'подія ' + day(c.event_date)].filter(Boolean).join(' · ')),
    c.proofs.map(p => {
      const s = sources.get(p.source);
      return s?.source_url.startsWith('https://') && box('e1-source',
        el('a', { href: s.source_url + fragment(p.quote), target: '_blank', rel: 'noreferrer noopener', title: 'Відкрити доказ у джерелі' }, s.domain),
        el('small', {}, s.published_date ? 'опубліковано ' + day(s.published_date) : 'без дати публікації'), c.status === 'conflict' && el('p', {}, p.quote));
    }));

  const result = report => {
    const sources = new Map((report.sources || []).map(s => [s.id, s]));
    const claims = report.claims || [], good = claims.filter(confirmed), rest = claims.filter(c => !confirmed(c));
    const kind = kinds.find(([key]) => key === report.kind)?.[1];
    const valid = Date.parse(report.valid_until) > Date.now();
    return box('e1-result', el('strong', {}, kind + ' · ' + (!report.ready ? 'Потрібні докази' : valid ? 'Можна готувати текст' : 'Дані оновляться перед сценарієм')),
      el('small', {}, 'Перевірено ' + when(report.as_of) + ' · діє до ' + when(report.valid_until)),
      report.kind === 'fiction' && el('p', {}, 'Перша сцена й підпис назвуть історію вигаданою.'),
      (report.warnings || []).map(w => el('p', { class: 'warn' }, w)),
      (report.warnings || []).some(w => w.includes('Підключення')) && el('button', { type: 'button', class: 'btn link',
        onclick: () => FW.connections.open('research') }, 'Відкрити налаштування джерел →'),
      good.map(c => claim(c, sources)),
      rest.length > 0 && el('details', { class: 'details e1-rest', open: !report.ready }, el('summary', {}, icon('down', 16), 'Не потрапить у сценарій · ' + rest.length), rest.map(c => claim(c, sources))));
  };

  FW.evidence = result; // the frozen evidence of a finished video

  // The studio redraws its columns often: one panel lives as long as its topic is chosen.
  const studios = new WeakMap();
  FW.researchForStudio = (ctx, topic_id) => {
    const brand_id = ctx.node.brand_id, key = brand_id + '/' + topic_id;
    let kept = studios.get(ctx);
    if (kept?.key !== key) studios.set(ctx, kept = { key, node: FW.researchPanel(() => ({ brand_id, topic_id }), true).node });
    return kept.node;
  };

  FW.researchPanel = (read, studio = false) => {
    const enabled = FW.check(null, 'Перевіряти джерела перед сценарієм', false);
    const check = enabled.querySelector('input');
    const status = el('div', { class: 'e1-status', 'aria-live': 'polite' });
    const title = el('span', {}, 'Дослідження теми');
    const panel = el('details', { class: 'details e1-panel' }, el('summary', {}, icon('down', 16), title));
    const fields = box('e1-fields');
    let revision = 0, selection, serial = 0, pending, previewID, stateError;
    let kind, links, wiki, days;
    const run = el('button', { type: 'button', class: 'btn tonal' });
    const off = el('button', { type: 'button', class: 'btn' }, 'Вимкнути для теми');

    const show = data => {
      kind = FW.select(null, kinds, data?.kind || 'auto');
      links = FW.area(null, (data?.urls || []).join('\n'), 2, { placeholder: 'https://…', maxlength: 6200 });
      wiki = FW.check(null, 'Пошук MediaWiki за публічною темою', data?.wiki === true);
      days = FW.number(null, data?.days || 0, 0, 3650);
      run.textContent = revision ? 'Повторити' : 'Перевірити';
      off.hidden = !revision;
      fields.replaceChildren(FW.field('Тип матеріалу', kind), FW.field('Період у днях · 0 автоматично', days),
        FW.field('Додати джерело', links), el('small', {}, 'До 6 публічних HTTPS-адрес, кожна з нового рядка. Без параметрів доступу.'),
        wiki, el('small', {}, 'Перевірка зберігає тему й джерела. Готове відео залишиться на перегляді.'), box('e1-actions', run, off));
    };
    const blank = () => {
      revision = 0;
      check.checked = false;
      FW.off(check, '');
      fields.hidden = !studio;
      status.replaceChildren();
      title.textContent = 'Дослідження теми';
      show(null);
    };
    const display = report => {
      check.checked = true;
      FW.off(check, 'Дослідження цієї теми вже є. Прибрати його можна кнопкою «Вимкнути для теми» нижче');
      fields.hidden = false;
      run.textContent = 'Повторити';
      off.hidden = false;
      title.textContent = 'Дослідження · ' + (report.ready ? 'перевірено' : 'потрібні докази');
      status.replaceChildren(result(report));
    };
    const reset = () => {
      const req = read();
      const key = JSON.stringify([req.brand_id, req.topic_id, req.topic_query]);
      if (key === selection) return;
      // Links typed before the topic got its final name stay, but never move to another brand.
      const keep = selection && !revision && !previewID && JSON.parse(selection)[0] === req.brand_id;
      selection = key;
      const n = ++serial;
      previewID = stateError = pending = null;
      if (keep) status.replaceChildren();
      else blank();
      if (!req.topic_id || !req.brand_id) return;
      pending = FW.get('research?' + new URLSearchParams({ brand_id: req.brand_id, topic_id: req.topic_id })).then(data => {
        if (n !== serial || !data.revision) return;
        revision = data.revision;
        show(data.settings);
        display(data.report);
      }).catch(e => {
        if (n === serial) { stateError = e; fail(e); }
      });
    };
    const fail = e => { const text = FW.errorText(e); status.replaceChildren(FW.callout(text.charAt(0).toUpperCase() + text.slice(1), 'bad')); panel.open = true; };

    const verify = async refresh => {
      reset();
      const n = serial;
      await pending;
      if (n !== serial) return false;
      if (stateError) throw stateError;
      if (!refresh && !check.checked) return true;
      if (run.disabled) return false;
      const req = read();
      if (!req.topic_id && !req.topic_query) throw Error('Спочатку введіть тему');
      if (previewID) { req.topic_id = previewID; delete req.topic_query; }
      const settings = { kind: kind.value, days: Number(days.value), wiki: wiki.querySelector('input').checked,
        urls: links.value.split(/\r?\n/).map(x => x.trim()).filter(Boolean) };
      run.disabled = off.disabled = true;
      status.textContent = 'Перевіряємо джерела…';
      try {
        const res = await FW.send('research', { ...req, settings, revision, refresh });
        if (n !== serial) return false;
        revision = res.revision;
        previewID = res.topic_id;
        display(res.report);
        if (!res.report.ready) panel.open = true;
        if (refresh) status.scrollIntoView({ block: 'nearest' });
        return res.report.ready;
      } catch (e) {
        if (n === serial) {
          fail(e);
          // Another window was faster: take its revision and keep everything typed here.
          if (/джерела змінилися/.test(e.message) && req.topic_id) {
            const now = await FW.get('research?' + new URLSearchParams({ brand_id: req.brand_id, topic_id: req.topic_id })).catch(() => null);
            if (now && n === serial) revision = now.revision;
          }
        }
        throw e;
      } finally { run.disabled = off.disabled = false; }
    };
    run.onclick = () => verify(true).catch(() => {});
    off.onclick = async () => {
      const req = read(), topic_id = previewID || req.topic_id, n = serial;
      if (!await FW.confirm('Вимкнути дослідження теми?', 'Нові сценарії теми писатимуться без перевірки джерел. Докази готових відео залишаться.', 'Вимкнути')) return;
      try {
        await FW.send('research/off', { brand_id: req.brand_id, topic_id, revision }, 'Дослідження вимкнено');
        if (n === serial) blank();
      } catch (e) { if (n === serial) fail(e); }
    };
    check.onchange = () => { fields.hidden = !check.checked; };
    if (!studio) panel.append(enabled);
    panel.append(...(studio ? [status, fields] : [fields, status]));
    if (studio) reset();
    return { node: panel, reset, verify };
  };
})();
