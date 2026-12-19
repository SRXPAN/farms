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
    FW.fields(FW.field('Переглядів за добу', FW.number('min_views_24h', 5000, 1, 1e9)), FW.field('Від 48 годин', FW.number('min_views_48h', 10000, 1, 1e9))));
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

  // Only the totals. Charts, money and tables live in the Analytics mode.
  FW.inspectors.analytics = {
    actions: () => [primary('Відкрити аналітику', () => FW.go('analytics'), 'chart')],
    async body() {
      const videos = (D.analytics?.videos || []).filter(v => FW.inBrand(v.brand_id));
      const total = (key, known = v => v[key] != null) => videos.some(known) ? FW.num(FW.sum(videos.filter(known), key)) : null;
      const [repData, ruleData] = await Promise.all([FW.get('replication/hits').catch(() => ({ hits: [], replications: [] })),
        FW.get('replication/rules').catch(() => ({ rules: [] }))]);
      const rules = (ruleData?.rules || []).filter(r => !FW.brand || [r.source_brand_id, r.target_brand_id].includes(FW.brand));
      const brandHits = (repData?.hits || []).filter(h => FW.inBrand(h.brand_id));
      const hitIDs = new Set(brandHits.map(h => h.publication_id));
      const hits = brandHits.slice(0, 6);
      const reps = (repData?.replications || []).filter(r => !FW.brand || r.target_brand_id === FW.brand || hitIDs.has(r.source_publication_id));
      const canClone = hit => (D.brands || []).some(b => b.id !== hit.brand_id && b.status === 'ACTIVE');
      const repBadge = r => r.status === 'CREATED' ? FW.pill('Створено', 'ok') : FW.badge(r.status, null, { title: r.error_reason ? FW.human(r.error_reason) : '' });
      return [
        section('', FW.values({ Публікації: videos.length, Перегляди: total('views'), Кліки: total('clicks', v => v.clicks_known) })),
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
