'use strict';
// Inspector panels of the production line and of analytics.
(() => {
  const { el, box, btn, primary, lines, line, section, data: D } = FW;
  const variants = () => (D.variants || []).filter(v => FW.inBrand(v.brand_id));
  // Work order, not creation order: an edited video comes first again.
  const recent = list => [...list].sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
  const open = v => FW.ib('Відкрити відео', 'play', () => FW.studio(v.id, v.publication_id), 'small');

  function meta(...items) {
    const title = items.filter(Boolean).join(' · ');
    return el('small', { class: 'ellipsis', title }, title);
  }

  // Keep the action and the journal usable while FFmpeg prepares the result.
  function result(node, target, title, content) {
    const studio = btn('Відкрити студію', () => FW.openNodeStudio(node, target), 'external', 'small inspector-studio');
    const card = box('section inspector-result result-' + node.id.split(':')[0],
      box('split', el('h3', { class: 'ellipsis', title }, title), studio), content);
    card.addEventListener('focusin', () => card.classList.add('editing'));
    card.addEventListener('focusout', () => card.classList.remove('editing'));
    return card;
  }

  const shotIDs = topic => D.topics?.previews?.[topic?.id] || [];
  FW.inspectorShots = (node, topic, fallback) => {
    const local = node.type === 'topic';
    const target = topic ? { topic: topic.id, brand: topic.brand_id } : {};
    if (fallback) return result(node, target, 'Матеріали', fallback);
    const thumbs = shotIDs(topic).slice(0, 4).map((id, i) => {
      const title = 'Кадр ' + (i + 1);
      return el('button', { type: 'button', class: 'shot-tile', title, onclick: () => FW.openGallery(topic, id) },
        FW.preview({ id, has_thumb: true }, title, 'shot'));
    });
    const details = local ? FW.row(
      topic.shots_clean > 0 && btn('Усі', () => FW.openGallery(topic), null, 'small'),
      btn('Знайти', () => FW.scout(topic), 'search', 'small'))
      : topic && meta(topic.query, FW.brandName(topic.brand_id));
    return result(node, target, local ? 'Кадри · ' + topic.shots_clean : 'Останні кадри', [
      thumbs.length ? box('shot-strip quick-shots', thumbs) : FW.none(topic ? 'Немає мініатюр' : 'Ще немає тем'), details
    ]);
  };

  function studioSummary(node, brandId, title, render) {
    const host = box('quick-content', el('small', { role: 'status' }, 'Завантаження…'));
    const card = box('section', el('h3', {}, title), host);
    const load = async () => {
      try {
        const res = await FW.get('studio/node?' + new URLSearchParams({ type: node.id, brand: brandId || '' }));
        if (!card.isConnected || card.closest('[inert], [hidden]')) return;
        host.replaceChildren(render(res));
      } catch {
        if (card.isConnected) host.replaceChildren(FW.none('Немає даних'));
      }
    };
    queueMicrotask(load);
    return card;
  }

  FW.inspectors.scout = {
    body(node) {
      const topics = (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id)).sort((a, b) => a.shots_clean - b.shots_clean);
      const latest = recent(topics).find(t => shotIDs(t).length) || topics[0];
      const readyTopics = topics.filter(t => t.shots_clean >= (t.min_clean_shots || 8)).length;
      const totalClean = FW.sum(topics, 'shots_clean');
      const totalUntagged = FW.sum(topics, 'shots_untagged');
      const ocr = studioSummary(node, latest?.brand_id || FW.brand, 'Пошук і PP-OCR', res => {
        const hasOCR = Boolean(res.capabilities?.ppocr);
        const target = latest || (res.input?.topics || [])[0];
        const scanText = async () => {
          const reply = await FW.act('topics/' + encodeURIComponent(target.id) + '/text-scan', {});
          FW.toast('Перевірено: ' + (reply?.checked ?? 0));
        };
        return box('stack-tight',
          FW.values({
            'Готових тем': readyTopics + ' / ' + topics.length,
            'Чистих кадрів': totalClean,
            'Без оцінки': totalUntagged || null,
            'PP-OCR': hasOCR ? 'Готово' : 'Немає моделі'
          }),
          FW.row(
            target && btn('Скан тексту', scanText, 'search', 'small', { disabled: !hasOCR }),
            btn('Студія кадрів', () => FW.studioNode('scout'), 'sliders', 'small')));
      });
      return [FW.inspectorShots(node, latest), ocr, topics.length > 0 && section('Запас кадрів', lines(topics.map(t => {
        const need = t.min_clean_shots || 8;
        return line(null, t.query, box('meter', el('progress', { max: need, value: Math.min(need, t.shots_clean), class: t.shots_clean < need ? 'warn' : 'ok', 'aria-label': 'Запас кадрів' }),
          el('small', {}, t.shots_clean + ' / ' + need)), FW.ib('Кадри', 'grid', () => FW.openGallery(t), 'small'), btn('Знайти', () => FW.scout(t), null, 'small'));
      })))];
    }
  };

  FW.inspectors.script = {
    actions: node => {
      const topic = (D.topics?.topics || []).find(t => FW.inBrand(t.brand_id) && t.shots_clean > 0) || (D.topics?.topics || []).find(t => FW.inBrand(t.brand_id));
      return [
        primary('Студія сценарію', () => FW.studioNode('script'), 'sliders'),
        topic ? btn('Нова чернетка', () => FW.generate(topic, 1, true), 'play')
          : btn('Запуск черги', () => FW.act('run', { dry_run: false }, 'Обробку запущено'), 'play', '', { disabled: Boolean(FW.run?.running) })
      ];
    },
    body(node) {
      const hook = v => FW.human(FW.json(v.script_json).hook_text).trim();
      const stories = recent(variants()).filter(v => v.storyboard_hold || hook(v));
      const latest = stories.find(hook);
      const drafts = stories.filter(v => v !== latest && v.storyboard_hold);
      const rest = stories.filter(v => v !== latest && !v.storyboard_hold).slice(0, 8);
      const edit = v => FW.editButton(v) || open(v);
      const item = v => line(null, FW.videoName(v), v.brand_name, edit(v));
      const scenes = FW.json(latest?.script_json).scenes?.length;
      const preview = result(node, latest ? { brand: latest.brand_id } : {}, latest?.storyboard_hold ? 'Чернетка' : 'Останній сценарій',
        latest ? [el('p', { class: 'quick-hook clamp', title: hook(latest) }, hook(latest)),
          box('split', meta(latest.brand_name, scenes && FW.count(scenes, 'сцена', 'сцени', 'сцен')), edit(latest))] : FW.none('Ще немає сценарію'));
      const llm = studioSummary(node, latest?.brand_id || FW.brand, 'Стан LLM', res => {
        const c = res.capabilities || {}, s = res.settings || {};
        const model = s.script_engine === 'local' ? c.local_model : s.script_engine === 'cloud' ? c.cloud_model : (c.primary_model || c.cloud_model || c.local_model);
        return FW.values({
          Маршрут: FW.label(s.script_engine === 'auto' ? c.routing : s.script_engine, 'Авто'),
          Модель: model || 'Не задано',
          Чернеток: stories.filter(v => v.storyboard_hold).length
        });
      });
      return [preview, llm, drafts.length > 0 && section('Чернетки', lines(drafts.map(item))), rest.length > 0 && section('Попередні', lines(rest.map(item)))];
    }
  };

  // A response belongs to a single mounted panel. Switching nodes invalidates it.
  function mediaResult(node, pick, title, render) {
    const target = { brand: FW.brand || pick?.brand_id || '' };
    const host = box('quick-content', el('small', { role: 'status' }, 'Завантаження…'));
    const card = result(node, target, title, host);
    const load = async () => {
      host.setAttribute('aria-busy', 'true');
      try {
        const res = await FW.get('studio/node?' + new URLSearchParams({ type: node.id, brand: target.brand }));
        if (!card.isConnected || card.closest('[inert], [hidden]')) return;
        target.brand = res.brand_id || target.brand;
        host.replaceChildren(render(res, target));
      } catch {
        if (card.isConnected) host.replaceChildren(box('split', FW.none('Немає даних'), btn('Повторити', load, 'refresh', 'small')));
      } finally {
        host.removeAttribute('aria-busy');
      }
    };
    queueMicrotask(load);
    return card;
  }

  // A panel closes before its children leave the DOM. Leaving the canvas also hides a mounted panel.
  class InspectorAudio extends HTMLElement {
    connectedCallback() {
      const panel = this.closest('#inspector'), canvas = this.closest('#view-canvas');
      this.watcher = new MutationObserver(() => {
        if (panel.inert || canvas.hidden) this.stop();
      });
      this.watcher.observe(panel, { attributes: true, attributeFilter: ['inert'] });
      this.watcher.observe(canvas, { attributes: true, attributeFilter: ['hidden'] });
    }
    disconnectedCallback() { this.stop(); }
    stop() {
      this.watcher?.disconnect();
      const audio = this.querySelector('audio[src]');
      if (!audio) return;
      audio.pause();
      audio.removeAttribute('src');
      audio.load();
    }
  }
  customElements.define('inspector-audio', InspectorAudio);

  const manifest = v => FW.json(v.render_manifest);
  const ENGINES = { piper: 'Piper', kokoro: 'Kokoro', edge: 'Edge', 'edge-tts': 'Edge' };
  function voicePreview(res) {
    const s = res.settings || {}, c = res.capabilities || {};
    const provider = ENGINES[s.tts_engine] || FW.label(c.provider, 'Авто');
    const vad = s.vad_trim ? 'Silero VAD · ' + (s.vad_pause_ms || 300) + ' мс' : 'Silero VAD · вимкнено';
    const info = FW.row(FW.pill(provider, 'blue'), FW.pill(vad, s.vad_trim ? 'ok' : ''));
    const last = res.output?.last;
    if (!last) return box('quick-content', info, FW.none('Ще немає озвучки'));
    const label = last.kind === 'mix' ? 'Звук відео' : 'Озвучка';
    const summary = meta(FW.brandName(res.brand_id), ENGINES[last.engine], last.duration_ms > 0 && FW.duration(last.duration_ms / 1000));
    if (!last.audio || last.kind === 'metadata') return box('quick-content', info, FW.none('Аудіофайл недоступний'), summary);
    const wave = last.peaks?.length && FW.svg('svg', { class: 'quick-wave', viewBox: '0 0 960 96', preserveAspectRatio: 'none', 'aria-hidden': 'true' },
      FW.svg('path', { d: FW.studioMedia.bars(last.peaks) }));
    const audio = el('audio', { src: last.audio, controls: true, preload: 'auto', 'aria-label': label,
      onplay: e => e.target.classList.add('editing'), onpause: e => e.target.classList.remove('editing'),
      onerror: e => { if (e.target.hasAttribute('src')) e.target.replaceWith(FW.none('Аудіофайл недоступний')); } });
    const v = variants().find(item => item.id === last.variant_id);
    const script = res.input?.script;
    const caption = v ? FW.videoName(v) : script?.variant_id === last.variant_id && script?.lines?.[0];
    return el('inspector-audio', {}, info, box('split', el('strong', {}, label), summary), caption && meta(caption), wave || null, audio);
  }

  FW.inspectors.voice = {
    body(node) {
      const all = recent(variants());
      const waiting = all.filter(v => v.status === 'MUTATED' && !v.storyboard_hold).slice(0, 8);
      const done = all.filter(v => v.tts_duration_sec > 0).slice(0, 8);
      const pick = all.find(v => v.has_video || v.tts_duration_sec > 0) || waiting[0];
      return [mediaResult(node, pick, 'Останній запис', voicePreview),
        waiting.length > 0 && section('Черга', lines(waiting.map(v => line(null, FW.videoName(v), v.brand_name, FW.retryButton('variant', v))))),
        done.length > 0 && section('Останні', lines(done.map(v => line(null, FW.videoName(v),
          [ENGINES[manifest(v).tts_engine] || manifest(v).tts_engine, FW.duration(v.tts_duration_sec)].filter(Boolean).join(' · '), open(v)))))];
    }
  };

  function renderAssetsPreview(res) {
    const a = res.capabilities?.assets || {};
    const enc = FW.label(res.capabilities?.encoder, res.capabilities?.encoder || 'Авто');
    return box('quick-content', FW.values({
      Кодер: enc,
      Музика: a.music ?? 0,
      SFX: a.sfx ?? 0,
      Меми: a.memes ?? 0,
      Накладки: a.overlays ?? 0
    }));
  }

  FW.inspectors.render = {
    body(node) {
      const all = recent(variants());
      const broken = all.filter(v => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(v.status) || v.next_retry_at).slice(0, 8);
      return [
        mediaResult(node, all[0], 'Активи монтажу', renderAssetsPreview),
        section('', FW.videoDeck(all) || FW.none()),
        broken.length > 0 && section('Збої', lines(broken.map(v => line(null, FW.videoName(v), v.error_reason && FW.human(v.error_reason), FW.retryButton('variant', v)))))
      ];
    }
  };

  const CHECKS = { file: 'Файл', resolution: 'Розмір', duration: 'Тривалість', audio: 'Звук', opening: 'Старт',
    freeze: 'Зависання', picture: 'Чорний екран', sync: 'Синхронність', tail: 'Фінал', subtitles: 'Субтитри' };
  const rejectVideo = id => FW.act('variants/' + encodeURIComponent(id) + '/reject', {}, 'Відправлено на переробку');
  const checkVideo = (id, brandId) => FW.act('studio/qc-check', { variant_id: id, brand_id: brandId || '' }, 'Замір QC оновлено');
  function qcPreview(res, target) {
    const sel = res.output?.selected;
    if (!sel) return FW.none('Ще немає відео');
    target.variant = sel.variant_id;
    const checks = sel.report?.checks || [];
    const failed = sel.qc_status === 'FAILED' || sel.report?.reasons?.length || checks.some(c => c.ok === false);
    const passed = sel.qc_status === 'PASSED' && checks.length && checks.every(c => c.ok === true);
    const status = failed ? FW.pill('Брак', 'bad') : passed ? FW.pill('Придатне', 'ok') : FW.pill('Не перевірено');
    // Older videos only have a duration. Each light needs its own recorded verdict.
    const lights = Object.entries(CHECKS).map(([name, label]) => {
      const check = checks.find(c => c.name === name);
      const tone = check?.ok === true ? 'ok' : check?.ok === false ? 'bad' : '';
      const state = tone === 'ok' ? 'Гаразд' : tone === 'bad' ? 'Брак' : 'Не перевірено';
      const title = name === 'freeze' && tone ? (check.ok ? 'Зависань немає' : 'Кадр завмер') : check?.detail || state;
      return el('span', { class: 'quick-light ' + tone, 'data-check': name, title },
        el('i', { class: 'dot ' + tone }), el('span', { class: 'ellipsis' }, label), el('span', { class: 'sr-only' }, ' · ' + state));
    });
    const still = sel.first_frame || sel.cover;
    const image = still && el('img', { src: still, alt: sel.first_frame ? 'Перший кадр' : 'Обкладинка', decoding: 'async',
      onerror: e => e.target.remove() });
    const v = variants().find(item => item.id === sel.variant_id);
    const canReject = ['REVIEW_BUFFER', 'READY'].includes(sel.status);
    return box('quick-content', box('split', status, meta(v ? FW.videoName(v) : FW.brandName(res.brand_id))),
      box('quick-qc', image, box('quick-lights', lights)),
      FW.row(
        sel.video && btn('Перевірити ролик', () => checkVideo(sel.variant_id, res.brand_id), 'refresh', 'small'),
        canReject && btn('На переробку', () => rejectVideo(sel.variant_id), 'close', 'small danger')));
  }

  FW.inspectors.qc = {
    body(node) {
      const all = recent(variants());
      const review = all.filter(v => v.status === 'REVIEW_BUFFER').sort((a, b) => (b.qc_status === 'FAILED') - (a.qc_status === 'FAILED'));
      const pick = all.find(v => v.has_video) || all.find(v => ['PASSED', 'FAILED'].includes(v.qc_status));
      return [mediaResult(node, pick, 'Останнє відео', qcPreview),
        review.length ? section('На перевірці', FW.videoDeck(review) || FW.none('Відео недоступне'),
          FW.row(review[0].has_video && btn('Перевірити ролик', () => checkVideo(review[0].id, review[0].brand_id), 'refresh', 'small'),
            btn('На переробку', () => rejectVideo(review[0].id), 'close', 'small danger')))
          : FW.none('Нічого на перевірку')];
    }
  };

  function cloneDrawer(hit) {
    const targets = (D.brands || []).filter(b => b.id !== hit.brand_id && b.status === 'ACTIVE');
    if (!targets.length) return FW.toast('Додайте інший активний бренд', 'bad');
    FW.form(FW.drawer('Клонувати хіт'), 'Клонувати', async data => {
      const res = await FW.send('replication/clone', { source_publication_id: hit.publication_id, target_brand_id: data.target_brand_id });
      FW.toast(res?.reused ? 'Клон уже існує' : 'Хіт клоновано');
    }, FW.field('Цільовий бренд', FW.select('target_brand_id', targets.map(b => [b.id, `${b.name} (${FW.label(b.language)})`]), targets[0].id, { required: true })));
  }

  // Rules of the autopilot: hits of one brand are cloned into another without a click.
  function ruleDrawer() {
    const brands = (D.brands || []).filter(b => b.status === 'ACTIVE'), options = brands.map(b => [b.id, `${b.name} (${FW.label(b.language)})`]);
    FW.form(FW.drawer('Авто-клони'), 'Зберегти', async data => {
      if (data.source_brand_id === data.target_brand_id) throw Error('Оберіть два різні бренди');
      await saveRule({ ...data, min_views_24h: Number(data.min_views_24h), min_views_48h: Number(data.min_views_48h), enabled: true }, 'Правило збережено');
    },
    FW.fields(FW.field('Хіти з', FW.select('source_brand_id', options, FW.brand || options[0][0], { required: true })),
      FW.field('Клон у', FW.select('target_brand_id', options, options.find(([id]) => id !== (FW.brand || options[0][0]))[0], { required: true }))),
    FW.fields(FW.field('Переглядів за добу', FW.number('min_views_24h', 5000, 1, 1e9)), FW.field('Після 48 год (когорта 72 год)', FW.number('min_views_48h', 10000, 1, 1e9))));
  }
  const saveRule = (r, message) => FW.send('replication/rules', { source_brand_id: r.source_brand_id, target_brand_id: r.target_brand_id,
    min_views_24h: r.min_views_24h, min_views_48h: r.min_views_48h, enabled: r.enabled }, message);
  function ruleSection(rules) {
    const possible = (D.brands || []).filter(b => b.status === 'ACTIVE').length > 1;
    if (!possible && !rules.length) return null;
    const name = r => FW.brandName(r.source_brand_id) + ' → ' + FW.brandName(r.target_brand_id);
    return section(box('split', el('h3', {}, 'Авто-клони'), possible && btn('Правило', ruleDrawer, 'plus', 'small')),
      rules.length ? lines(rules.map(r => line(null, name(r), `Від ${FW.num(r.min_views_24h)} за добу, ${FW.num(r.min_views_48h)} згодом`,
        FW.switcher('Авто-клони ' + name(r), r.enabled, on => saveRule({ ...r, enabled: on }, on ? 'Правило ввімкнено' : 'Правило вимкнено')),
        FW.ib('Видалити', 'trash', async () => {
          if (await FW.confirm('Видалити правило?', name(r), 'Видалити', true)) await FW.act('replication/rules/' + r.id, undefined, 'Правило видалено', 'DELETE');
        }, 'small')))) : FW.none());
  }

  // Only the totals + GeoROI overview. Charts, money and tables live in the Analytics mode.
  FW.inspectors.analytics = {
    actions: () => [
      primary('Відкрити аналітику', () => FW.go('analytics'), 'chart'),
      btn('Алокатор GeoROI', () => FW.studioNode('analytics'), 'globe'),
      FW.ib('Оновити метрики', 'refresh', () => FW.act('metrics/collect', {}, 'Збір метрик запущено'))
    ],
    async body() {
      const videos = (D.analytics?.videos || []).filter(v => FW.inBrand(v.brand_id));
      const total = (key, known = v => v[key] != null) => videos.some(known) ? FW.num(FW.sum(videos.filter(known), key)) : null;
      const [repData, ruleData, allocData] = await Promise.all([
        FW.get('replication/hits').catch(() => ({ hits: [], replications: [] })),
        FW.get('replication/rules').catch(() => ({ rules: [] })),
        FW.get('allocator/state').catch(() => null)
      ]);
      if (allocData) D.allocator = allocData;
      const rules = (ruleData?.rules || []).filter(r => !FW.brand || [r.source_brand_id, r.target_brand_id].includes(FW.brand));
      const brandHits = (repData?.hits || []).filter(h => FW.inBrand(h.brand_id));
      const hitIDs = new Set(brandHits.map(h => h.publication_id));
      const hits = brandHits.slice(0, 6);
      const reps = (repData?.replications || []).filter(r => !FW.brand || r.target_brand_id === FW.brand || hitIDs.has(r.source_publication_id));
      const canClone = hit => (D.brands || []).some(b => b.id !== hit.brand_id && b.status === 'ACTIVE');
      const repBadge = r => r.status === 'CREATED' ? FW.pill('Створено', 'ok') : FW.badge(r.status, null, { title: r.error_reason ? FW.human(r.error_reason) : '' });
      const geoSection = allocData && section(
        box('split', el('h3', {}, 'GeoROI'),
          btn(allocData.mode === 'manual' ? 'Увімкнути Авто' : 'Режим Вручну', async () => {
            const next = allocData.mode === 'manual' ? 'auto' : 'manual';
            await FW.act('allocator/mode', { mode: next }, 'Режим збережено', 'PUT');
          }, allocData.mode === 'manual' ? 'unlock' : 'lock', 'small')),
        lines((allocData.regions || []).map(r => {
          const modeTxt = !r.enabled ? 'Пауза' : r.mode === 'manual' ? 'Вручну' : 'Авто';
          const tone = !r.enabled ? 'warn' : r.mode === 'manual' ? 'blue' : 'ok';
          const pair = (allocData.pairs || []).find(p => p.region_code === r.region_code);
          const note = [r.min_daily_posts + '–' + r.max_daily_posts + '/день', pair?.profit_score != null && 'Score ' + FW.num(pair.profit_score)].filter(Boolean).join(' · ');
          return line('globe', r.region_code, note, FW.pill(modeTxt, tone));
        })));
      return [
        section('', FW.values({ Публікації: videos.length, Перегляди: total('views'), Кліки: total('clicks', v => v.clicks_known) })),
        geoSection,
        section('Хіти', hits.length ? lines(hits.map(h => line(h.platform, h.angle_title || h.brand_name,
          [h.brand_name, FW.num(h.views) + ' · ' + (h.age_hours ?? 0) + 'г'].join(' · '),
          btn('Клонувати', () => cloneDrawer(h), null, 'small', { disabled: !canClone(h) })))) : FW.none()),
        reps.length > 0 && FW.detail('Клони · ' + reps.length, lines(reps.map(r =>
          line(null, FW.brandName(r.target_brand_id), FW.label(r.target_language, r.target_language), repBadge(r))))),
        ruleSection(rules)
      ];
    }
  };
})();
