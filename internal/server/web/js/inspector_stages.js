'use strict';
// Inspector panels of the production line: footage, script, voice, montage and quality control.
(() => {
  const { el, box, row, btn, primary, badge, small, pill, ids, data: D } = FW;
  const variants = () => FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id)));
  // Montage order, not creation order: an edited video comes first again.
  const rendered = list => [...list].sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
  const ownTopics = () => (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));

  // ---------- footage ----------
  FW.inspectors.scout = {
    idle: () => 'Пошук запускається з теми або автоматично, коли чистих кадрів замало.',
    actions: () => [btn('Нова тема', () => FW.topicForm(), 'plus')],
    body() {
      const topics = ownTopics().sort((a, b) => a.shots_clean - b.shots_clean);
      return [FW.section('Запас кадрів за темами', topics.length ? box('lines', topics.map(t => {
        const need = t.min_clean_shots || 8;
        const bar = el('progress', { max: need, value: Math.min(need, t.shots_clean), class: t.shots_clean < need ? 'warn' : 'ok', 'aria-label': 'Запас кадрів' });
        return FW.rowLine(null, t.query, box('stack tight', small([FW.count(t.shots_clean, 'чистий кадр', 'чисті кадри', 'чистих кадрів'),
          t.shots_rejected > 0 && 'відхилено ' + t.shots_rejected, t.shots_untagged > 0 && 'чекають перевірки ' + t.shots_untagged].filter(Boolean).join(' · ')), bar),
        row(FW.ib('Галерея кадрів', 'grid', () => FW.openGallery(t)), btn('Знайти', () => FW.scout(t), 'search', 'small')));
      })) : small('Додайте тему, щоб почати збирати кадри.')),
      FW.section('Як це працює', small('Ферма завантажує відео без звуку, ріже їх на плани від 2 до 5 секунд. Vision відкидає кадри з текстом і водяними знаками. Ваша оцінка в галереї завжди важливіша.'))];
    }
  };

  // ---------- script ----------
  async function testModel(target) {
    const r = (await FW.send('llm/test', { target }))?.result || {};
    FW.toast(`Модель відповідає: ${r.provider || target} / ${r.model || '—'} (${FW.num(r.latency_ms)} мс)`);
  }
  FW.testModel = testModel;
  FW.hasLocalModel = () => D.info?.llm_routing_mode === 'hybrid' || Boolean(D.info?.local_llm_base_url);
  FW.inspectors.script = {
    idle: () => 'Сценарії створюються для тем і вдалих фрагментів інтерв’ю.',
    actions: () => [primary('Створити відео', FW.newVideo), btn('Перевірити модель', () => testModel('primary'), 'compass'),
      FW.hasLocalModel() && btn('Перевірити локальну', () => testModel('local'), 'server')],
    body() {
      const info = D.info || {};
      const all = variants();
      const drafts = all.filter(v => v.storyboard_hold);
      const recent = all.filter(v => !v.storyboard_hold && FW.json(v.script_json).hook_text).slice(0, 8);
      const angles = Object.entries(D.analytics?.angles || {}).filter(([brand]) => FW.inBrand(brand)).flatMap(([, list]) => list || []);
      const line = v => FW.rowLine(FW.icon('script'), FW.videoName(v), v.brand_name, FW.editButton(v) || btn('Студія', () => FW.studio(v.id, v.publication_id), 'play', 'small ghost'));
      const angleLine = a => FW.rowLine(null, a.title, 'Вибірка ' + FW.num(a.samples), pill(FW.num(a.views) + ' пер.', a.tier === 'Top' ? 'ok' : 'warn'));
      return [drafts.length > 0 && FW.section('Чернетки кадрівки', box('lines', drafts.map(line))),
        FW.section('Останні сценарії', recent.length ? box('lines', recent.map(line)) : small('Сценаріїв ще немає.')),
        FW.section(box('split', el('h3', {}, 'Чого навчила аналітика'), FW.hint('Сюжети, які набрали найбільше й найменше переглядів за добу, потрапляють у підказку для нового сценарію.')),
          angles.length ? box('lines', angles.map(angleLine)) : small('Для висновків потрібні виміри публікацій за першу добу.')),
        FW.section('Модель', FW.values({ Режим: FW.label(info.llm_routing_mode, info.llm_routing_mode), Основна: [info.llm_provider, info.llm_model].filter(Boolean).join(' / '),
          Локальна: info.local_llm_model || null, Ключ: info.llm_local ? 'Не потрібен' : info.llm_key_set ? 'Задано' : 'Не задано' }))];
    }
  };

  // ---------- voice ----------
  const manifest = v => FW.json(v.render_manifest);
  const ENGINES = { piper: 'Piper (локально)', kokoro: 'Kokoro (локально)', edge: 'Microsoft Edge', 'edge-tts': 'Microsoft Edge' };
  FW.inspectors.voice = {
    idle: () => 'Голос створюється автоматично після сценарію.',
    actions: () => [btn('Перевірити голоси', async () => { await FW.diagnose(); await FW.refreshInspector(true); FW.toast('Перевірку голосів завершено'); }, 'refresh')],
    body() {
      const checks = (D.doctor?.checks || []).filter(c => c.name.startsWith('tts:'));
      const voiced = variants().filter(v => v.tts_duration_sec > 0 || manifest(v).voice).slice(0, 8);
      const waiting = variants().filter(v => v.status === 'MUTATED' && !v.storyboard_hold);
      return [waiting.length > 0 && FW.section('Чекають на озвучку', box('lines', waiting.slice(0, 8).map(v => FW.rowLine(FW.icon('clock'), FW.videoName(v), v.brand_name, FW.retryButton('variant', v))))),
        FW.section('Останні озвучки', voiced.length ? box('lines', voiced.map(v => {
          const m = manifest(v);
          return FW.rowLine(FW.icon('mic'), FW.videoName(v), [ENGINES[m.tts_engine] || m.tts_engine, v.tts_duration_sec && FW.duration(v.tts_duration_sec)].filter(Boolean).join(' · '),
            btn('Слухати', () => FW.studio(v.id, v.publication_id), 'play', 'small ghost'));
        })) : small('Озвучених роликів ще немає.')),
        FW.section('Доступні рушії', checks.length ? box('lines', checks.map(c => FW.rowLine(null, FW.checkLabel(c.name), null, badge(c.status)))) : small('Натисніть «Перевірити голоси».'))];
    }
  };

  // ---------- montage ----------
  FW.inspectors.render = {
    idle: () => 'Готові ролики з’являються нижче. Новий монтаж почнеться після озвучки.',
    actions: () => FW.runActions(),
    async body() {
      await FW.load('run');
      const all = variants();
      const stuck = all.filter(v => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(v.status) || v.next_retry_at).slice(0, 8);
      return [FW.section('Останні ролики', FW.videoDeck(rendered(all), 'Змонтовані ролики з’являться тут.')),
        stuck.length > 0 && FW.section('Не змонтовано', box('ideas', stuck.map(v => box('idea', box('split', el('strong', { class: 'clamp' }, FW.videoName(v)), badge(v.status)),
          v.error_reason && small(FW.human(v.error_reason)), row(FW.retryButton('variant', v), btn('Студія', () => FW.studio(v.id), 'videos', 'small ghost')))))),
        FW.section('Останній запуск', FW.runSummary(FW.run || D.run)),
        FW.section('Обладнання', FW.values({ Кодер: FW.encoderName(D.info?.ffmpeg_encoder), Обчислення: D.info?.hardware_device, Формат: '1080 × 1920, 30 кадрів/с' }))];
    }
  };
  FW.encoderName = e => ({ auto: 'Автоматичний вибір', h264_amf: 'AMD (h264_amf)', h264_nvenc: 'NVIDIA (h264_nvenc)', libx264: 'Процесор (libx264)' })[e] || e;

  // ---------- quality ----------
  FW.inspectors.qc = {
    idle: n => n.tone === 'warn' ? 'Відео чекають на ваше схвалення.' : 'Усі готові ролики перевірено.',
    actions: () => [primary('Запланувати схвалені', FW.exportAll, 'calendar'), btn('Усі відео', () => FW.go('videos'), 'videos')],
    body() {
      const all = variants();
      const review = all.filter(v => v.status === 'REVIEW_BUFFER').sort((a, b) => (b.qc_status === 'FAILED') - (a.qc_status === 'FAILED'));
      const passed = rendered(all.filter(v => v.status !== 'REVIEW_BUFFER' && v.has_video));
      return [FW.section(box('split', el('h3', {}, 'Чекають на вас'), pill(FW.num(review.length), review.length ? 'warn' : 'ok')),
        FW.videoDeck(review, 'Нових відео на перевірку немає.')),
      FW.section('Перевірені', FW.videoDeck(passed, 'Перевірених роликів ще немає.')),
      FW.section('Що перевіряє ферма', small('Тривалість, чорні кадри, зависання, гучність, синхронність звуку й субтитрів. Ролик із зауваженням не потрапить у розклад без вашого рішення.')),
      review.length > 0 && ids({ Відео: review[0].id })];
    }
  };
})();
