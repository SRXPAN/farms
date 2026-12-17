'use strict';
// Inspector panels of the production line and of analytics.
(() => {
  const { el, box, btn, primary, lines, line, section, data: D } = FW;
  const variants = () => (D.variants || []).filter(v => FW.inBrand(v.brand_id));
  // Work order, not creation order: an edited video comes first again.
  const recent = list => [...list].sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
  const open = v => FW.ib('Відкрити відео', 'play', () => FW.studio(v.id, v.publication_id), 'small');

  FW.inspectors.scout = {
    body() {
      const topics = (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id)).sort((a, b) => a.shots_clean - b.shots_clean);
      return [section('', topics.length ? lines(topics.map(t => {
        const need = t.min_clean_shots || 8;
        return line(null, t.query, box('meter', el('progress', { max: need, value: Math.min(need, t.shots_clean), class: t.shots_clean < need ? 'warn' : 'ok', 'aria-label': 'Запас кадрів' }),
          el('small', {}, t.shots_clean + ' / ' + need)), FW.ib('Кадри', 'grid', () => FW.openGallery(t), 'small'), btn('Знайти', () => FW.scout(t), null, 'small'));
      })) : FW.none())];
    }
  };

  FW.inspectors.script = {
    body() {
      const drafts = variants().filter(v => v.storyboard_hold);
      const rest = recent(variants().filter(v => !v.storyboard_hold && FW.json(v.script_json).hook_text)).slice(0, 8);
      const item = v => line(null, FW.videoName(v), v.brand_name, FW.editButton(v) || open(v));
      return [drafts.length > 0 && section('Чернетки', lines(drafts.map(item))), section('Останні', rest.length ? lines(rest.map(item)) : FW.none())];
    }
  };

  const manifest = v => FW.json(v.render_manifest);
  const ENGINES = { piper: 'Piper', kokoro: 'Kokoro', edge: 'Edge', 'edge-tts': 'Edge' };
  FW.inspectors.voice = {
    body() {
      const waiting = variants().filter(v => v.status === 'MUTATED' && !v.storyboard_hold).slice(0, 8);
      const done = recent(variants().filter(v => v.tts_duration_sec > 0)).slice(0, 8);
      return [waiting.length > 0 && section('Черга', lines(waiting.map(v => line(null, FW.videoName(v), v.brand_name, FW.retryButton('variant', v))))),
        section('Останні', done.length ? lines(done.map(v => line(null, FW.videoName(v),
          [ENGINES[manifest(v).tts_engine] || manifest(v).tts_engine, FW.duration(v.tts_duration_sec)].filter(Boolean).join(' · '), open(v)))) : FW.none())];
    }
  };

  FW.inspectors.render = {
    body() {
      const broken = variants().filter(v => ['FAILED', 'QUARANTINE', 'NEEDS_HUMAN'].includes(v.status) || v.next_retry_at).slice(0, 8);
      return [section('', FW.videoDeck(recent(variants())) || FW.none()),
        broken.length > 0 && section('Збої', lines(broken.map(v => line(null, FW.videoName(v), v.error_reason && FW.human(v.error_reason), FW.retryButton('variant', v)))))];
    }
  };

  FW.inspectors.qc = {
    body() {
      const review = variants().filter(v => v.status === 'REVIEW_BUFFER').sort((a, b) => (b.qc_status === 'FAILED') - (a.qc_status === 'FAILED'));
      return [section('', FW.videoDeck(review) || FW.none('Нічого на перевірку'))];
    }
  };

  // Only the totals. Charts, money and tables live in the Analytics mode.
  FW.inspectors.analytics = {
    actions: () => [primary('Відкрити аналітику', () => FW.go('analytics'), 'chart')],
    body() {
      const videos = (D.analytics?.videos || []).filter(v => FW.inBrand(v.brand_id));
      const total = (key, known = v => v[key] != null) => videos.some(known) ? FW.num(FW.sum(videos.filter(known), key)) : null;
      return [section('', FW.values({ Публікації: videos.length, Перегляди: total('views'), Кліки: total('clicks', v => v.clicks_known) }))];
    }
  };
})();
