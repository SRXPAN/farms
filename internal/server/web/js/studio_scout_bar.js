'use strict';
// Node Studio «Кадри»: the summary of the chosen topic on the left, the filters, the sorting and
// the actions above the wall on the right.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit, F = FW.scoutFilter;
  const topicPath = topic => 'topics/' + encodeURIComponent(topic.id);

  // ---------- summary of the topic ----------
  const searching = topic => Boolean(FW.run?.running) || (D.topics?.topics || []).find(t => t.id === topic.id)?.status === 'SCOUTING';
  const summary = (topic, shots, need) => {
    const sum = F.summary(shots, need), rows = [
      ['Відеоджерела', FW.num(sum.sources)],
      ['Кадрів прийнято', sum.accepted + ' / ' + sum.need + ' · ' + (sum.missing ? 'Бракує ' + sum.missing : 'Достатньо'), sum.missing ? 'warn' : 'ok'],
      ['Кадрів із текстом', FW.num(sum.withText)]
    ];
    const card = el('dl', { class: 'u2-summary', 'aria-label': 'Підсумок теми ' + topic.query },
      rows.map(([label, value, tone = '']) => box('u2-summary-row', el('dt', {}, label), el('dd', { class: tone || null }, value))));
    const scout = FW.btn('Шукати кадри', async () => { await FW.scout(topic); syncScout(); }, 'search', 'tonal', { title: 'Запустити пошук кадрів для теми' });
    // The press itself unlocks the button in the end, so the running search locks it once more.
    const syncScout = () => queueMicrotask(() => { if (!scout.hasAttribute('aria-busy')) FW.off(scout, searching(topic) ? 'Пошук кадрів цієї теми вже триває' : ''); });
    syncScout();
    return { nodes: K.group(null, card, box('u2-actions', scout)), syncScout };
  };

  // ---------- own clips ----------
  const uploadFiles = async (reload, topic, fileList, zone, label, own) => {
    const files = Array.from(fileList || []);
    const mp4s = files.filter(f => /\.mp4$/i.test(f.name) || f.type === 'video/mp4');
    if (!mp4s.length) {
      if (files.length) FW.toast('Підтримуються лише файли .mp4', 'bad');
      return;
    }
    let uploaded = 0;
    const idle = label.textContent;
    zone.setAttribute('aria-busy', 'true');
    try {
      for (const file of mp4s) {
        label.textContent = mp4s.length > 1 ? `Завантаження ${uploaded + 1}/${mp4s.length}…` : 'Завантаження…';
        const fd = new FormData();
        fd.append('own', own.checked ? '1' : '');
        fd.append('file', file);
        const res = await fetch('/api/' + topicPath(topic) + '/shots/upload', { method: 'POST', headers: { 'X-Factory-UI': '1' }, body: fd });
        const body = await res.json().catch(() => null);
        if (!res.ok) throw Error(body?.error || 'Не вдалося завантажити кадр.');
        uploaded++;
      }
      FW.toast(uploaded === 1 ? 'Кадр завантажено' : `Завантажено кадрів: ${uploaded}`);
    } catch (err) {
      FW.toast(FW.errorText(err), 'bad');
    } finally {
      zone.removeAttribute('aria-busy');
      label.textContent = idle;
    }
    if (uploaded > 0) await reload();
  };

  const dropZone = (reload, topic) => {
    const inputEl = el('input', { type: 'file', accept: '.mp4,video/mp4', multiple: true, hidden: true });
    const label = el('span', {}, 'Додати MP4'), own = FW.input('own', 'yes', { type: 'checkbox' });
    const zone = el('div', { class: 'u2-drop', role: 'button', tabindex: 0, title: 'Виберіть або перетягніть сюди файли .mp4', 'aria-label': 'Завантажити MP4 кадр' },
      FW.icon('film', 16), label, inputEl);
    const pickFile = () => { if (!zone.hasAttribute('aria-busy')) inputEl.click(); };
    zone.addEventListener('click', e => { if (e.target !== inputEl) pickFile(); });
    zone.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pickFile(); } });
    inputEl.addEventListener('change', () => { uploadFiles(reload, topic, [...inputEl.files], zone, label, own); inputEl.value = ''; });
    zone.addEventListener('dragover', e => { e.preventDefault(); zone.classList.add('over'); });
    zone.addEventListener('dragleave', e => { if (!zone.contains(e.relatedTarget)) zone.classList.remove('over'); });
    zone.addEventListener('drop', e => {
      e.preventDefault();
      zone.classList.remove('over');
      if (!zone.hasAttribute('aria-busy')) uploadFiles(reload, topic, e.dataTransfer?.files, zone, label, own);
    });
    return box('u2-gallery-acts', zone, el('label', { class: 'check', title: 'Без цього кадри чекатимуть підтвердження прав' }, own, 'Це мої кадри'),
      FW.btn('Ілюстрація', () => FW.illustrationForm(topic, reload), 'image', 'small', { title: 'Додати власне зображення з підтвердженням прав' }));
  };

  // ---------- filters and actions above the wall ----------
  const chips = (label, items, view, key, changed) => {
    const host = K.chips(label, items.map(([id, name]) => [id, name, '']), view[key], value => { view[key] = value; changed(); });
    host.sync = counts => {
      for (const chip of host.children) {
        const id = chip.dataset.key, on = view[key] === id;
        chip.querySelector('small').textContent = '(' + counts[id] + ')';
        chip.setAttribute('aria-pressed', String(on));
        chip.classList.toggle('is-empty', counts[id] === 0);
        if (id === 'pending') chip.hidden = !counts[id] && !on;
      }
    };
    return host;
  };

  const gallery = ({ ctx, topic, view, shots, cards, wall, reload, pickAll }) => {
    const thr = () => ctx.draft.hash_distance ?? F.DISTANCE;
    let onChange = () => {};
    const changed = () => onChange();

    const statusTabs = chips('Статус кадрів', [['all', 'Усі'], ['accepted', F.STATUS.accepted], ['rejected', F.STATUS.rejected],
      ['pinned', 'На старті'], ['pending', F.STATUS.pending]], view, 'status', changed);
    statusTabs.classList.add('u2-status-tabs');
    const textTabs = chips('Текст на кадрі', [['all', 'Усі'], ['clean', F.TEXT.clean], ['text', F.TEXT.text], ['hud', F.TEXT.hud],
      ['captions', F.TEXT.captions], ['duplicate', 'Дубль'], ['unscanned', F.TEXT.unscanned]], view, 'text', changed);
    textTabs.classList.add('u2-text-tabs');

    const search = FW.search('Пошук за тегами…', value => { view.query = value; changed(); }, view.query);
    const donors = [['all', 'Усі джерела'], ...F.sources(shots)];
    if (!donors.some(([key]) => key === view.source)) view.source = 'all';
    const source = FW.select(null, donors, view.source, { 'aria-label': 'Джерело кадрів', class: 'u2-pick-source',
      onchange: () => { view.source = source.value; changed(); } });
    const order = FW.select(null, Object.entries(F.SORTS).map(([key, [name]]) => [key, name]), view.sort, { 'aria-label': 'Порядок кадрів', class: 'u2-pick-order',
      onchange: () => { view.sort = order.value; changed(); } });

    const clearRejected = async () => {
      const rejected = shots.filter(s => s.is_clean === false).length;
      if (!rejected || !await FW.confirm('Очистити брак?', 'Буде видалено відхилених кадрів: ' + rejected + '.', 'Очистити', true)) return;
      const res = await FW.send(topicPath(topic) + '/shots/clear-rejected', {});
      FW.toast('Прибрано браку: ' + (res?.deleted ?? 0) + (res?.skipped ? ' · зайнято ' + res.skipped : ''));
      await FW.refresh?.();
      await reload();
    };
    const runScan = async rescan => {
      const res = await FW.send(topicPath(topic) + '/text-scan', { rescan });
      FW.toast('Перевірено · ' + (res?.checked ?? 0) + (res?.skipped ? ' · пропущено ' + res.skipped : ''));
      await FW.refresh?.();
      await reload();
    };
    const acts = box('u2-gallery-acts'), scanned = el('small', { title: 'Скільки кадрів перевірено на текст' });
    const drop = dropZone(reload, topic);
    const syncActs = () => {
      const unscanned = shots.filter(s => F.text(s) === 'unscanned'), checked = shots.length - unscanned.length;
      const missing = unscanned.filter(s => s.thumb).length, rejected = shots.filter(s => s.is_clean === false).length;
      scanned.textContent = 'PP-OCR · ' + (!ctx.caps.ppocr && !checked ? 'без моделі' : checked + '/' + shots.length);
      acts.replaceChildren(...[
        ctx.caps.ppocr && missing > 0 && FW.btn('Знайти текст · ' + missing, () => runScan(false), 'search', 'small', { title: 'Перевірити PP-OCR кадри без оцінки' }),
        ctx.caps.ppocr && checked > 0 && FW.btn('Знайти текст знову', () => runScan(true), 'refresh', 'small', { title: 'Перевірити всі кадри PP-OCR знову' }),
        shots.length > 0 && FW.btn('Очистити брак', clearRejected, 'trash', 'small danger', { why: rejected === 0 && 'Відхилених кадрів немає',
          title: 'Видалити відхилені кадри (' + rejected + ')' }),
        drop
      ].filter(Boolean));
    };

    const shown = el('small', { role: 'status' });
    const all = FW.btn('Вибрати всі за фільтром', () => pickAll(), 'check', 'small ghost u2-pick-all');
    const nothing = K.empty('За цим фільтром кадрів немає', FW.btn('Скинути фільтри', () => {
      Object.assign(view, F.fresh(), { sort: view.sort });
      search.querySelector('input').value = '';
      source.value = 'all';
      changed();
      statusTabs.firstChild.focus();
    }));

    return {
      nodes: shots.length
        ? [box('u2-gallery-bar', statusTabs, textTabs, box('u2-gallery-tools', search, source, order), acts),
          K.group(null, box('u2-wall-head', el('h4', { class: 'ns-group-title ellipsis', title: topic.query }, topic.query), shown, scanned, all), wall, nothing)]
        : [acts, K.empty('Кадрів для цієї теми ще немає', K.note('Натисніть «Шукати кадри» або додайте свій MP4'))],
      set onChange(fn) { onChange = fn; },
      syncActs,
      // Draws the counts, the order and what is visible. Returns the visible IDs in the order on screen.
      sync() {
        // The last shot got its verdict: that chip is gone, and so is its filter.
        if (view.status === 'pending' && !shots.some(s => F.status(s) === 'pending')) view.status = 'all';
        const counts = F.counts(shots, view, thr());
        statusTabs.sync(counts.status);
        textTabs.sync(counts.text);
        const ids = F.apply(shots, view, thr()).map(s => s.id), visible = new Set(ids);
        const wraps = F.sort(shots, view.sort).map(s => cards.get(s.id).wrap);
        if (wraps.some((wrap, i) => wall.children[i] !== wrap)) wall.replaceChildren(...wraps);
        for (const [id, card] of cards) card.wrap.hidden = !visible.has(id);
        shown.textContent = ids.length === shots.length ? FW.count(ids.length, 'кадр', 'кадри', 'кадрів') : 'Показано ' + ids.length + ' з ' + shots.length;
        wall.hidden = ids.length === 0;
        nothing.hidden = ids.length > 0;
        return ids;
      },
      syncAll(complete, empty) { FW.off(all, empty ? 'Кадрів ще немає' : complete ? 'Усі кадри вже вибрано' : ''); }
    };
  };

  FW.scoutBar = { summary, gallery };
})();
