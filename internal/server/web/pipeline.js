'use strict';
(() => {
  const { el, box, row, stack, btn, primary, badge, callout, empty, small, detail, link, ids, data: D } = FW;

  function retryButtons(entity, item) {
    const canRetry = ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(item.status);
    const list = [];
    if (canRetry) {
      list.push(btn('Повторити', () => FW.act('retry', { entity, id: item.id, force: false }, 'Повернуто в чергу'), 'refresh', 'small'));
    } else if (item.next_retry_at) {
      list.push(btn('Повторити зараз', () => FW.act('retry-now', { entity, id: item.id }, 'Запущено повторну обробку'), 'play', 'small'));
    }
    return list.length ? row(list) : null;
  }

  async function openTopicVideo() {
    await FW.load('topics brands');
    const topics = D.topics?.topics || [];
    if (!topics.length) {
      return FW.withBrand(() => {
        if (FW.topicForm) return FW.topicForm();
        FW.toast('Спочатку створіть тему у розділі «Ідеї та Авто-теми»', 'bad');
        FW.go('topics');
      });
    }
    const d = FW.drawer('Створити відео за темою', 'compact');
    const countEl = FW.number('count', 1, 1, 5);
    const modeEl = FW.select('mode', [['video', 'Змонтувати готове відео'], ['draft', 'Створити лише чернетку кадрівки']], 'video', {
      onchange: () => {
        const draft = modeEl.value === 'draft';
        countEl.disabled = draft;
        if (draft) countEl.value = 1;
      }
    });
    FW.form(d, 'Запустити створення', async data => {
      const draft = data.mode === 'draft';
      const count = draft ? 1 : Math.min(5, Math.max(1, Number(data.count) || 1));
      await FW.send('topics/' + encodeURIComponent(data.topic_id) + '/generate', { count, draft },
        draft ? 'Створюємо чернетку кадрівки' : 'Запущено створення відео');
      FW.refresh();
    },
    FW.field('Тема', FW.select('topic_id', topics.map(t => [t.id, t.query + ' · ' + FW.brandName(t.brand_id)]), topics[0].id, { required: true })),
    FW.field('Режим', modeEl, 'Чернетка дозволяє змінити кадри й озвучку до рендера.'),
    FW.field('Кількість роликів (1–5)', countEl));
  }

  function openSourceVideo() {
    const d = FW.drawer('Додати відео-донора', 'compact');
    FW.form(d, 'Додати джерело', async data => {
      const res = await FW.send('sources', { url: data.url });
      FW.toast(res?.existed ? 'Таке джерело вже є в черзі' : 'Джерело додано в чергу');
      if (data.run_now === 'yes') {
        await FW.send('run', { dry_run: false }, 'Запущено обробку черги');
      }
      FW.refresh();
    },
    FW.field('Посилання на відео (YouTube, TikTok, Instagram, X)',
      FW.input('url', '', { type: 'url', required: true, placeholder: 'https://www.youtube.com/watch?v=...' }),
      'Оптимально підходять інтерв’ю або подкасти тривалістю від 2 хвилин.'),
    FW.check('run_now', 'Одразу запустити обробку черги', true));
  }

  FW.newVideo = () => FW.choose('Як створити відео?', [
    ['bulb', 'За темою (авто-кадри та озвучка)', 'Оберіть тему — система підбере чисті кадри, напише сценарій і змонтує відео', openTopicVideo],
    ['film', 'З інтерв’ю або подкасту (URL)', 'Додайте посилання на відео-донора, щоб нарізати вертикальні кліпи', openSourceVideo]
  ]);

  function sourceCard(src) {
    const triage = FW.json(src.triage_json, {});
    const dur = src.duration_sec ? (Math.round(src.duration_sec / 60 * 10) / 10) + ' хв' : '';
    const lang = triage.language ? FW.label(triage.language) : '';
    const wpm = triage.words_per_min ? Math.round(triage.words_per_min) + ' слів/хв' : '';
    return box('card stack tight',
      box('split',
        el('strong', { class: 'clamp' }, src.title || FW.label(src.origin_platform, 'Джерело')),
        badge(src.status)),
      small([FW.label(src.origin_platform), FW.label(src.source_type, ''), dur, lang, wpm].filter(Boolean).join(' · ')),
      link(src.url, 'Відкрити посилання'),
      (src.error_code || src.error_reason) && callout(
        [src.error_code && FW.label(src.error_code), src.error_reason && FW.human(src.error_reason)].filter(Boolean).join(' · '),
        'bad', 'alert'),
      retryButtons('source', src),
      ids({ Джерело: src.id }));
  }

  function clipItem(c) {
    const win = FW.duration((c.start_ms || 0) / 1000) + ' → ' + FW.duration((c.end_ms || 0) / 1000);
    const sec = ((c.end_ms - c.start_ms) / 1000).toFixed(1) + ' с';
    return box('item',
      box('grow',
        row(el('strong', {}, win + ' (' + sec + ')'), badge(c.status)),
        small(c.hook_score != null ? 'Оцінка хука: ' + c.hook_score.toFixed(2) : 'Оцінка хука відсутня'),
        (c.error_code || c.error_reason) && small(FW.human(c.error_reason || FW.label(c.error_code))),
        ids({ Фрагмент: c.id, Джерело: c.source_id })),
      retryButtons('clip', c));
  }

  function variantCard(v) {
    return box('card stack tight',
      box('split',
        el('strong', { class: 'clamp' }, FW.videoName(v)),
        badge(v.storyboard_hold ? 'storyboard_hold' : v.status)),
      row(FW.qualityBadges?.(v), v.publication_status && badge(v.publication_status)),
      small([v.brand_name, v.duration_sec > 0 && FW.duration(v.duration_sec)].filter(Boolean).join(' · ')),
      (v.error_code || v.error_reason) && callout(
        [v.error_code && FW.label(v.error_code), v.error_reason && FW.human(v.error_reason)].filter(Boolean).join(' · '),
        'bad', 'alert'),
      row(btn('Студія', () => FW.studio?.(v.id, v.publication_id), 'play', 'small ghost'),
        FW.editButton?.(v), retryButtons('variant', v)),
      ids({ Варіант: v.id, Фрагмент: v.clip_id, Джерело: v.source_id }));
  }

  FW.renderPipeline = async host => {
    await FW.load('sources clips variants run');
    const sources = D.sources || [];
    const clips = D.clips || [];
    const variants = D.variants || [];
    const running = !!D.run?.running;

    const urlInput = FW.input('url', '', {
      type: 'url', required: true, placeholder: 'https://www.youtube.com/watch?v=... (інтерв’ю > 2 хв)'
    });
    const addBtn = el('button', { type: 'submit', class: 'btn primary' }, 'Додати джерело');
    const sourceForm = el('form', { class: 'row', onsubmit: e => {
      e.preventDefault();
      FW.busy(addBtn, async () => {
        const res = await FW.send('sources', { url: urlInput.value.trim() });
        FW.toast(res?.existed ? 'Джерело вже є в черзі' : 'Джерело додано в чергу');
        urlInput.value = '';
        FW.refresh();
      });
    } }, box('grow', urlInput), addBtn);

    const runBtn = primary('Запустити обробку', () => FW.send('run', { dry_run: false }, 'Обробку черги розпочато'), 'play');
    runBtn.disabled = running;
    const controlsCard = box('card stack',
      FW.h('Керування процесом',
        row(
          btn('Пробний запуск (Dry-Run)', () => FW.send('run', { dry_run: true }, 'Пробний запуск розпочато'), 'compass', '', { disabled: running }),
          runBtn
        )),
      sourceForm,
      FW.runSummary ? FW.runSummary(D.run) : null
    );

    const sourcesNode = box('stack',
      FW.h('Джерела-донори', small(sources.length ? 'Усього: ' + sources.length : '')),
      sources.length ? box('pipe-grid', sources.map(sourceCard))
        : empty('film', 'Донорів ще немає', 'Додайте посилання вище, щоб нарізати кліпи з подкастів або інтерв’ю.'));

    const clipsDetail = detail('Нарізані фрагменти · ' + clips.length,
      clips.length ? box('list', clips.map(clipItem)) : small('Фрагментів ще немає.'));
    if (clips.some(c => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(c.status))) clipsDetail.open = true;

    const variantsNode = box('stack',
      FW.h('Варіанти відео', small(variants.length ? 'Усього: ' + variants.length : '')),
      variants.length ? box('pipe-grid', FW.newest(variants).map(variantCard))
        : empty('videos', 'Варіантів ще немає', 'Запустіть обробку джерела або створіть відео за темою.'));

    host.replaceChildren(
      controlsCard,
      sourcesNode,
      clipsDetail,
      variantsNode,
      FW.logPanel ? FW.logPanel() : null
    );
  };

  FW.refreshPipeline = () => {
    if (FW.route === 'outbox/pipeline') FW.refresh();
  };
})();
