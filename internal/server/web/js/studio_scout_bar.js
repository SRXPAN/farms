'use strict';
// Auxiliary widgets for Node Studio «Пошук + Vision»: Left Column topic/sources/stocks
// controls and Right Column gallery filter & batch action strip.
(() => {
  const { el, box, btn, data: D } = FW;
  const K = FW.studioKit;

  let stocksCache = null;
  let filterKey = 'all';
  let filterTopic = '';
  let searchQuery = '';

  const ocrState = s => {
    if (s.ocr_status === 'unscanned' || s.ocr_status === 'clean' || s.ocr_status === 'text_detected') {
      return s.ocr_status;
    }
    if (!s.text_hint) return 'unscanned';
    return Number(s.text_hint.hits) > 0 ? 'text_detected' : 'clean';
  };

  const readStocksStatus = ctx => {
    if (stocksCache) return stocksCache;
    if (!ctx.caps.stocks) return { pexels: false, pixabay: false };
    const checks = D.doctor?.checks || [];
    const byName = n => checks.find(c => c.name === n);
    const px = byName('stocks:pexels');
    const pb = byName('stocks:pixabay');
    if (px || pb) return { pexels: px?.status === 'OK', pixabay: pb?.status === 'OK' };
    return null;
  };

  const stockStatusRow = (name, connected) => {
    const tone = connected === true ? 'ok' : connected === false ? 'warn' : '';
    const text = connected === true ? 'Підключено' : connected === false ? 'Не підключено' : 'Перевірка…';
    return box('u2-stock-row',
      el('i', { class: 'dot' + (tone ? ' ' + tone : ''), 'aria-hidden': 'true' }),
      el('strong', { class: 'u2-stock-name' }, name),
      el('small', { class: 'u2-stock-state' + (tone ? ' ' + tone : '') }, text));
  };

  const stocksWidget = ctx => {
    const card = box('u2-scout-card');
    const rowsHost = box('u2-stock-rows');
    const renderRows = st => {
      rowsHost.replaceChildren(
        stockStatusRow('Pexels', st ? st.pexels : null),
        stockStatusRow('Pixabay', st ? st.pixabay : null)
      );
    };
    const status = readStocksStatus(ctx);
    renderRows(status);
    if (!status && ctx.caps.stocks) {
      Promise.all([
        FW.get('doctor?check=stocks:pexels').catch(() => null),
        FW.get('doctor?check=stocks:pixabay').catch(() => null)
      ]).then(([px, pb]) => {
        if (!card.isConnected) return;
        stocksCache = { pexels: px?.check?.status === 'OK', pixabay: pb?.check?.status === 'OK' };
        renderRows(stocksCache);
      });
    }

    const defaultProvider = status?.pexels && !status?.pixabay ? 'pixabay' : 'pexels';
    const providerSel = el('select', { name: 'provider', 'aria-label': 'Провайдер стоків' },
      el('option', { value: 'pexels', selected: defaultProvider === 'pexels' }, 'Pexels'),
      el('option', { value: 'pixabay', selected: defaultProvider === 'pixabay' }, 'Pixabay'));
    const keyInput = el('input', {
      type: 'password', name: 'key', autocomplete: 'off', required: true, minlength: 6, maxlength: 256,
      placeholder: 'API-ключ…', 'aria-label': 'API-ключ'
    });
    const saveBtn = el('button', { type: 'submit', class: 'btn small primary' }, FW.icon('check', 14), 'Зберегти ключ');
    const form = el('form', { class: 'u2-stock-form', hidden: true },
      box('u2-stock-inputs', providerSel, keyInput),
      box('u2-actions', saveBtn));

    const toggleBtn = FW.btn('Додати ключ →', () => {
      const opening = form.hidden;
      form.hidden = !opening;
      toggleBtn.setAttribute('aria-expanded', String(opening));
      if (opening) keyInput.focus();
    }, 'plus', 'small', { 'aria-expanded': 'false' });

    form.addEventListener('submit', e => {
      e.preventDefault();
      if (!form.reportValidity()) return;
      FW.busy(saveBtn, async () => {
        const res = await FW.send('studio/stocks/key', {
          provider: providerSel.value,
          key: keyInput.value.trim()
        }, 'Ключ стоків збережено');
        stocksCache = res?.stocks || null;
        keyInput.value = '';
        form.hidden = true;
        toggleBtn.setAttribute('aria-expanded', 'false');
        FW.diagnose?.();
        const changes = ctx.changes();
        await ctx.reload();
        for (const [k, v] of Object.entries(changes)) ctx.set(k, v);
      });
    });

    card.append(rowsHost, box('u2-actions', toggleBtn), form);
    return K.group('Ключі стоків', card);
  };

  const recentSources = ctx => {
    if (!D.sources && !ctx._loadingSources) {
      ctx._loadingSources = true;
      FW.load('sources clips variants').then(() => {
        if (ctx.panel.dialog.open) ctx.redraw('input');
      }).catch(() => {});
    }
    const brandId = ctx.node?.brand_id;
    const brandSourceIDs = new Set();
    if (brandId) {
      const clipToSource = new Map((D.clips || []).map(c => [c.id, c.source_id]));
      for (const v of D.variants || []) {
        if (v.brand_id === brandId) {
          const sid = clipToSource.get(v.clip_id);
          if (sid) brandSourceIDs.add(sid);
        }
      }
    }
    const list = [...(D.sources || [])].sort((a, b) => {
      const aMatch = brandSourceIDs.has(a.id) ? 1 : 0;
      const bMatch = brandSourceIDs.has(b.id) ? 1 : 0;
      if (aMatch !== bMatch) return bMatch - aMatch;
      return String(b.updated_at || b.created_at || '').localeCompare(String(a.updated_at || a.created_at || ''));
    }).slice(0, 4);

    if (!list.length) {
      return K.group('Останні завантаження',
        box('u2-scout-card',
          K.note('Немає завантажених джерел'),
          box('u2-actions', FW.btn('Додати відео', () => FW.sourceForm(), 'plus', 'small'))));
    }
    const rows = list.map(s => {
      const title = s.title || s.url || FW.label(s.origin_platform, 'Джерело');
      const tone = FW.tone(s.status);
      const state = FW.label(s.status, 'У черзі');
      return box('u2-source-item u2-src-row',
        el('i', { class: 'dot' + (tone ? ' ' + tone : ''), title: state, 'aria-hidden': 'true' }),
        el('span', { class: 'ellipsis u2-source-title', title }, title),
        el('small', { class: 'u2-source-status' + (tone ? ' ' + tone : '') }, state));
    });
    return K.group('Останні завантаження', box('u2-scout-card', rows));
  };

  const quickTopicBar = (ctx, topic) => {
    const busy = Boolean(FW.run?.running);
    const scouting = topic && ((D.topics?.topics || []).find(t => t.id === topic.id)?.status === 'SCOUTING' || busy);
    const scoutBtn = topic && FW.btn('Шукати кадри', () => FW.scout(topic), 'play', 'small primary', {
      disabled: Boolean(scouting),
      title: 'Запустити пошук кадрів для теми'
    });
    const modalBtn = FW.btn('Додати тему', () => FW.studioAdd(ctx, 'topic'), 'plus', 'small');

    const input = el('input', {
      type: 'text', placeholder: 'Нова тема або URL…', 'aria-label': 'Нова тема або URL', maxlength: 300
    });
    const addSubmit = el('button', { type: 'submit', class: 'btn small' }, FW.icon('plus', 14), 'Додати');
    const form = el('form', { class: 'u2-url-row' }, input, addSubmit);
    form.addEventListener('submit', e => {
      e.preventDefault();
      const val = input.value.trim();
      if (!val) { input.focus(); return; }
      FW.busy(addSubmit, async () => {
        if (/^https?:\/\//i.test(val)) {
          const res = await FW.send('sources', { url: val });
          FW.toast(res?.existed ? 'Вже в черзі' : 'Додано в чергу');
          input.value = '';
          await FW.load('sources').catch(() => {});
          ctx.redraw('input');
        } else {
          const created = await FW.send('topics', {
            brand_id: ctx.node.brand_id, query: val, modifiers: []
          }, 'Тему створено');
          input.value = '';
          await FW.load('topics').catch(() => {});
          await ctx.reload(created?.id ? { topic: created.id } : {});
        }
      });
    });

    return K.group('Швидкі дії',
      box('u2-scout-card',
        box('u2-actions', scoutBtn, modalBtn),
        form));
  };

  FW.scoutBar = {
    leftWidgets(ctx, topic) {
      return [
        quickTopicBar(ctx, topic),
        recentSources(ctx),
        stocksWidget(ctx)
      ];
    },

    galleryBar({ ctx, topic, shots, cards, wall, onFilterEmpty }) {
      const id = topic?.id || '';
      if (filterTopic !== id) {
        filterTopic = id;
        filterKey = 'all';
        searchQuery = '';
      }
      const total = shots.length;
      const cleanCount = shots.filter(s => s.is_clean === true).length;
      const rejectedCount = shots.filter(s => s.is_clean === false).length;
      const unscannedCount = shots.filter(s => ocrState(s) === 'unscanned').length;
      const textCount = shots.filter(s => ocrState(s) === 'text_detected').length;
      const pinnedCount = shots.filter(s => Boolean(s.pin_hook)).length;
      const checkedCount = total - unscannedCount;
      const missingCount = shots.filter(s => ocrState(s) === 'unscanned' && s.thumb).length;

      const match = s => {
        if (filterKey === 'clean' && s.is_clean !== true) return false;
        if (filterKey === 'rejected' && s.is_clean !== false) return false;
        if (filterKey === 'unscanned' && ocrState(s) !== 'unscanned') return false;
        if (filterKey === 'text' && ocrState(s) !== 'text_detected') return false;
        if (filterKey === 'pinned' && !s.pin_hook) return false;
        if (searchQuery) {
          const hay = [...(s.visual_tags || []), s.source || ''].join(' ').toLowerCase();
          if (!hay.includes(searchQuery)) return false;
        }
        return true;
      };

      const emptyNote = K.note('За цим фільтром кадрів немає');
      emptyNote.hidden = true;
      const applyFilter = () => {
        let visible = 0;
        for (const [, shot, wrap] of cards) {
          const show = match(shot);
          wrap.hidden = !show;
          if (show) visible++;
        }
        if (wall) wall.hidden = visible === 0 && total > 0;
        emptyNote.hidden = !(total > 0 && visible === 0);
        onFilterEmpty?.(visible);
      };

      const tabs = [
        ['all', 'Усі · ' + total],
        ['clean', 'Чисті · ' + cleanCount],
        ['rejected', 'Брак · ' + rejectedCount],
        ['unscanned', 'Не перевірені · ' + unscannedCount],
        ['text', 'З текстом · ' + textCount],
        ['pinned', 'Закріплені · ' + pinnedCount]
      ];
      const tabButtons = [];
      const tabHost = box('u2-filter-tabs', tabs.map(([key, label]) => {
        const b = FW.btn(label, () => {
          filterKey = key;
          for (const item of tabButtons) item.setAttribute('aria-pressed', String(item === b));
          applyFilter();
        }, null, 'small ghost', { 'aria-pressed': String(filterKey === key) });
        tabButtons.push(b);
        return b;
      }));
      tabHost.setAttribute('role', 'group');
      tabHost.setAttribute('aria-label', 'Фільтр кадрів');

      const searchInput = el('input', {
        type: 'search', value: searchQuery, placeholder: 'Пошук за тегами…', 'aria-label': 'Пошук за тегами'
      });
      searchInput.addEventListener('input', () => {
        searchQuery = searchInput.value.trim().toLowerCase();
        applyFilter();
      });

      const clearRejected = async () => {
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

      const scanMissing = async () => {
        if (!topic) return;
        const res = await FW.send('topics/' + encodeURIComponent(topic.id) + '/text-scan', {});
        FW.toast('Перевірено · ' + (res?.checked ?? 0) + (res?.skipped ? ' · пропущено ' + res.skipped : ''));
        await FW.refresh?.();
        await ctx.reload();
      };

      const ocrLabel = !ctx.caps.ppocr && !checkedCount
        ? 'PP-OCR · без моделі'
        : 'PP-OCR · ' + checkedCount + '/' + total;

      const batchRow = box('u2-batch-row',
        el('strong', { class: 'u2-ocr-stat' }, ocrLabel),
        topic && FW.btn('Очистити брак', clearRejected, 'trash', 'small danger', {
          disabled: rejectedCount === 0,
          title: rejectedCount ? 'Видалити відхилені кадри (' + rejectedCount + ')' : 'Відхилених кадрів немає'
        }),
        topic && ctx.caps.ppocr && missingCount > 0 && FW.btn('Доперевірити решту ' + missingCount, scanMissing, 'search', 'small'));

      queueMicrotask(applyFilter);
      return [box('u2-gallery-bar', tabHost, box('u2-gallery-tools', searchInput), batchRow), emptyNote];
    },

    openShotModal({ ctx, shot, topic, verdict, ocrState: state, hintLabel, sec }) {
      const d = FW.drawer('Кадр · ' + sec(shot.duration_ms), 'u2-shot-modal');
      const stage = box('u2-shot-stage');
      const video = el('video', {
        class: 'u2-shot-video', controls: true, autoplay: true, muted: true, playsinline: true, loop: true,
        poster: shot.thumb || '', src: '/media/shot/' + encodeURIComponent(shot.id) + '/video'
      });
      video.muted = true;
      const poster = shot.thumb ? el('img', { class: 'u2-shot-poster', src: shot.thumb, alt: 'Кадр', hidden: true }) : null;
      video.addEventListener('error', () => {
        video.hidden = true;
        if (poster) poster.hidden = false;
      });
      stage.append(video, poster || '');
      const h = shot.text_hint || {};
      if (state === 'unscanned') {
        stage.append(el('span', { class: 'st-text-tag unverified' }, 'Не перевірено'));
      } else if (state === 'clean') {
        stage.append(el('span', { class: 'st-text-tag clean' }, 'Чистий 0/' + (h.frames ?? 3)));
      } else {
        const labels = { captions: 'Титри?', hud: 'HUD?', text: 'Текст' };
        stage.append(el('span', { class: 'st-text-tag flagged' }, labels[h.label] || 'Текст',
          el('small', {}, (h.hits ?? 0) + '/' + (h.frames ?? 3))));
        if (h.boxes?.length) {
          const drawBoxes = (w, ht) => {
            if (!w || !ht || stage.querySelector('.u2-modal-regions')) return;
            const rects = h.boxes.map(([x, y, x2, y2]) => FW.svg('rect', {
              x: x * w / 1000, y: y * ht / 1000, width: (x2 - x) * w / 1000, height: (y2 - y) * ht / 1000,
              rx: 2, 'vector-effect': 'non-scaling-stroke'
            }));
            stage.append(FW.svg('svg', {
              class: 'u2-modal-regions', 'aria-hidden': 'true',
              viewBox: '0 0 ' + w + ' ' + ht, preserveAspectRatio: 'xMidYMid meet'
            }, ...rects));
          };
          video.addEventListener('loadedmetadata', () => drawBoxes(video.videoWidth, video.videoHeight), { once: true });
          if (poster) {
            if (poster.complete) drawBoxes(poster.naturalWidth, poster.naturalHeight);
            else poster.addEventListener('load', () => drawBoxes(poster.naturalWidth, poster.naturalHeight), { once: true });
          }
        }
      }
      d.cleanup(() => {
        video.pause();
        video.removeAttribute('src');
        video.load();
      });

      const statusTone = shot.is_clean === true ? 'ok' : shot.is_clean === false ? 'bad' : 'warn';
      const sourceText = shot.source === 'pexels' ? 'Pexels' : shot.source === 'pixabay' ? 'Pixabay' : shot.source || 'Локальний';
      const meta = [
        FW.pill(verdict || 'Без оцінки', statusTone),
        el('span', {}, hintLabel),
        el('span', {}, 'Джерело: ' + sourceText),
        Number.isInteger(shot.hash_distance) && shot.hash_distance >= 0 && el('span', {}, 'dhash ' + shot.hash_distance),
        shot.usage_count > 0 && el('span', {}, 'Використано ×' + shot.usage_count)
      ].filter(Boolean);
      const tags = Array.isArray(shot.visual_tags) && shot.visual_tags.length > 0
        && box('u2-shot-tags-list', shot.visual_tags.map(t => el('span', { class: 'u2-shot-tag' }, t)));
      d.body.append(stage, box('u2-shot-info', box('u2-shot-info-row', meta), tags || null), FW.ids(shot.id));

      const markShot = async clean => {
        await FW.send('shots/' + encodeURIComponent(shot.id) + '/mark', { clean },
          clean ? 'Кадр позначено чистим' : 'Кадр відправлено у брак');
        d.close();
        await ctx.reload();
      };
      const pinShot = async () => {
        const next = !shot.pin_hook;
        await FW.send('shots/' + encodeURIComponent(shot.id) + '/pin', { pinned: next },
          next ? 'Кадр закріплено на старт' : 'Закріплення знято');
        d.close();
        await ctx.reload();
      };
      d.foot.append(
        btn('Позначити чистим', () => markShot(true), 'check', shot.is_clean === true ? 'small primary' : 'small', { disabled: shot.is_clean === true }),
        btn('У брак', () => markShot(false), 'close', shot.is_clean === false ? 'small danger solid' : 'small danger', { disabled: shot.is_clean === false }),
        btn(shot.pin_hook ? 'Зняти хук' : 'Закріпити хук', pinShot, 'pin', shot.pin_hook ? 'small primary' : 'small', {
          'aria-pressed': String(Boolean(shot.pin_hook)),
          disabled: !shot.pin_hook && (shot.is_clean !== true || shot.usage_count >= 3)
        }),
        topic && btn('Відкрити галерею', () => { d.close(); FW.openGallery(topic, shot.id); }, 'external', 'small ghost')
      );
    }
  };
})();
