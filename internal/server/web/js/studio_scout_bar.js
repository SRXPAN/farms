'use strict';
// Widgets of Node Studio «Пошук + Vision»: the quick topic field on the left,
// the gallery filter and the batch actions on the right.
(() => {
  const { el, box, data: D } = FW;
  const K = FW.studioKit;

  let filterKey = 'all';
  let filterTopic = '';
  let searchQuery = '';

  const H = FW.scoutHints;
  const shotLabel = (s, thr) => {
    if (H.isDup(s, thr)) return 'duplicate';
    const st = H.ocrState(s);
    return st === 'clean' ? 'clear' : st === 'text_detected' ? s.text_hint?.label || 'text' : 'unscanned';
  };

  // One field for a quick topic. The full form lives in «+ Створити», the import by link in «Джерела».
  const topicBar = (ctx, topic, shots) => {
    const running = Boolean(FW.run?.running) || (D.topics?.topics || []).find(t => t.id === topic?.id)?.status === 'SCOUTING';
    // An empty topic offers the search in the middle of the result, so the button is not repeated here.
    const scout = topic && shots.length > 0 && FW.btn('Шукати кадри', () => FW.scout(topic), 'search', 'tonal', {
      disabled: running, title: 'Запустити пошук кадрів для теми'
    });
    const field = el('input', { type: 'text', placeholder: 'Нова тема', 'aria-label': 'Нова тема', maxlength: 120, required: true });
    field.addEventListener('input', () => field.setCustomValidity(/^\s*https?:\/\//i.test(field.value) ? 'Посилання додавайте у вікні «Джерела»' : ''));
    const add = el('button', { type: 'submit', class: 'btn' }, 'Додати');
    const form = el('form', { class: 'u2-url-row' }, field, add);
    form.addEventListener('submit', e => {
      e.preventDefault();
      const query = field.value.trim();
      if (!query) { field.focus(); return; }
      FW.busy(add, async () => {
        const created = await FW.send('topics', { brand_id: ctx.node.brand_id, query, modifiers: [] }, 'Тему створено');
        await FW.load('topics').catch(() => {});
        const keep = ctx.changes();
        await ctx.reload(created?.id ? { topic: created.id } : {});
        for (const [key, value] of Object.entries(keep)) ctx.set(key, value);
        if (Object.keys(keep).length) ctx.redraw('settings');
      });
    });
    return K.group(null, form, scout && box('u2-actions', scout));
  };

  FW.scoutBar = {
    topicBar,

    galleryBar({ ctx, topic, shots, cards, wall, onFilterEmpty }) {
      const id = topic?.id || '';
      if (filterTopic !== id) {
        filterTopic = id;
        filterKey = 'all';
        searchQuery = '';
      }
      const thr = () => ctx.draft?.hash_distance ?? 6;
      const match = s => {
        const lbl = shotLabel(s, thr());
        if (filterKey === 'clear' && lbl !== 'clear') return false;
        if (filterKey === 'text' && lbl !== 'text') return false;
        if (filterKey === 'hud' && lbl !== 'hud') return false;
        if (filterKey === 'captions' && lbl !== 'captions') return false;
        if (filterKey === 'duplicate' && lbl !== 'duplicate') return false;
        if (filterKey === 'rejected' && s.is_clean !== false) return false;
        if (filterKey === 'unscanned' && lbl !== 'unscanned') return false;
        if (filterKey === 'pinned' && !s.pin_hook) return false;
        if (searchQuery) {
          const hay = [...(s.visual_tags || []), s.source || ''].join(' ').toLowerCase();
          if (!hay.includes(searchQuery)) return false;
        }
        return true;
      };

      const emptyNote = K.note('За цим фільтром кадрів немає');
      emptyNote.hidden = true;
      const tabHost = box('u2-filter-tabs');
      const batchRow = box('u2-batch-row');

      const applyFilter = () => {
        let visible = 0;
        for (const [, shot, wrap] of cards) {
          const show = match(shot);
          wrap.hidden = !show;
          if (show) visible++;
        }
        if (wall) wall.hidden = visible === 0 && shots.length > 0;
        emptyNote.hidden = !(shots.length > 0 && visible === 0);
        onFilterEmpty?.(visible);
      };

      const clearRejected = async () => {
        const rejectedCount = shots.filter(s => s.is_clean === false).length;
        if (!topic || rejectedCount === 0) return;
        const ok = await FW.confirm(
          'Очистити брак?',
          'Буде видалено відхилених кадрів: ' + rejectedCount + '.',
          'Очистити', true
        );
        if (!ok) return;
        const res = await FW.send('topics/' + encodeURIComponent(topic.id) + '/shots/clear-rejected', {});
        const msg = 'Прибрано браку: ' + (res?.deleted ?? 0) + (res?.skipped ? ' · зайнято ' + res.skipped : '');
        FW.toast(msg);
        await FW.refresh?.();
        await ctx.reload();
      };

      const runScan = async rescan => {
        if (!topic) return;
        const res = await FW.send('topics/' + encodeURIComponent(topic.id) + '/text-scan', { rescan });
        FW.toast('Перевірено · ' + (res?.checked ?? 0) + (res?.skipped ? ' · пропущено ' + res.skipped : ''));
        await FW.refresh?.();
        await ctx.reload();
      };

      const syncBar = () => {
        const t = thr();
        const total = shots.length;
        const cnt = { clear: 0, text: 0, hud: 0, captions: 0, duplicate: 0, unscanned: 0 };
        let rejectedCount = 0, pinnedCount = 0, rawUnscanned = 0, missingCount = 0;
        for (const s of shots) {
          const lbl = shotLabel(s, t);
          if (lbl in cnt) cnt[lbl]++;
          if (s.is_clean === false) rejectedCount++;
          if (s.pin_hook) pinnedCount++;
          if (H.ocrState(s) === 'unscanned') {
            rawUnscanned++;
            if (s.thumb) missingCount++;
          }
        }
        const checkedCount = total - rawUnscanned;

        const next = K.chips('Фільтр кадрів', [
          ['all', 'Усі', total], ['clear', 'Чистий', cnt.clear], ['text', 'Текст', cnt.text], ['hud', 'HUD', cnt.hud],
          ['captions', 'Субтитри', cnt.captions], ['duplicate', 'Дубль', cnt.duplicate], ['rejected', 'Брак', rejectedCount],
          ['unscanned', 'Не перевірено', cnt.unscanned], ['pinned', 'На старті', pinnedCount]
        ], filterKey, key => { filterKey = key; applyFilter(); });
        for (const chip of next.children) chip.classList.toggle('is-empty', chip.lastChild.textContent === '0');
        const focused = tabHost.contains(document.activeElement);
        tabHost.replaceChildren(next);
        if (focused) next.querySelector('[aria-pressed="true"]').focus();

        const ocrLabel = !ctx.caps.ppocr && !checkedCount
          ? 'PP-OCR · без моделі'
          : 'PP-OCR · ' + checkedCount + '/' + total;
        batchRow.replaceChildren(...[
          el('span', { class: 'u2-ocr-stat' }, ocrLabel),
          topic && ctx.caps.ppocr && missingCount > 0 && FW.btn('Знайти текст · ' + missingCount, () => runScan(false), 'search', 'small', {
            title: 'Перевірити PP-OCR кадри без оцінки'
          }),
          topic && ctx.caps.ppocr && checkedCount > 0 && FW.btn('Знайти текст знову', () => runScan(true), 'refresh', 'small', {
            title: 'Перевірити всі кадри PP-OCR знову'
          }),
          topic && FW.btn('Очистити брак', clearRejected, 'trash', 'small danger', {
            disabled: rejectedCount === 0,
            title: rejectedCount ? 'Видалити відхилені кадри (' + rejectedCount + ')' : 'Відхилених кадрів немає'
          })
        ].filter(Boolean));
        applyFilter();
      };

      const searchInput = el('input', {
        type: 'search', value: searchQuery, placeholder: 'Пошук за тегами…', 'aria-label': 'Пошук за тегами'
      });
      searchInput.addEventListener('input', () => {
        searchQuery = searchInput.value.trim().toLowerCase();
        applyFilter();
      });

      if (wall) wall._refreshFilter = syncBar;
      syncBar();
      return [box('u2-gallery-bar', tabHost, box('u2-gallery-tools', box('search', FW.icon('search', 16), searchInput), batchRow)), emptyNote];
    }
  };
})();
