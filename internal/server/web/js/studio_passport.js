'use strict';
// Video provenance passport (OSS #7) + editor SRT/VTT export buttons inside the video studio drawer.
(() => {
  const { el, box, row, btn, small, badge } = FW;

  // Older packages carry only the text; it described the whole brand, so it stays as written.
  function costText(p) {
    const u = p.llm_usage;
    if (!u) return p.llm_cost;
    if (!u.calls) return 'Невідомо';
    if (u.cost_micro == null) return 'Невідомо · без ціни ' + FW.num(u.unpriced) + ' з ' + FW.num(u.calls);
    return '$' + (u.cost_micro / 1e6).toFixed(4) + ' · ' + FW.count(u.calls, 'виклик', 'виклики', 'викликів');
  }

  function creditLines(shots) {
    if (!Array.isArray(shots) || !shots.length) return [];
    return [...new Set(shots.map(s => s.author || s.license_terms
      ? [s.author || 'Автор невідомий', (s.license_terms || 'умови невідомі').split(' · ')[0]].join(' · ')
      : 'Автор і умови невідомі'))];
  }

  function renderPassportBody(host, v, res) {
    const idEnc = encodeURIComponent(v.id);
    const subsBar = (res?.has_srt || res?.has_vtt || v.has_subs) ? box('row',
      (res?.has_srt || v.has_subs) && el('a', { class: 'btn small', href: '/media/variant/' + idEnc + '/srt', download: 'subs.srt' }, 'SRT'),
      (res?.has_vtt || v.has_subs) && el('a', { class: 'btn small', href: '/media/variant/' + idEnc + '/vtt', download: 'subs.vtt' }, 'VTT')
    ) : null;

    if (!res?.available || !res.passport) {
      host.replaceChildren(
        subsBar ? row(small('Паспорт ще не сформовано'), subsBar) : small('Паспорт ще не сформовано')
      );
      return;
    }

    const p = res.passport;
    const kv = {};
    if (p.script_model) kv['Модель'] = p.script_model;
    if (p.llm_cost) kv['Вартість LLM'] = costText(p);
    if (p.tts_engine || p.voice) kv['Озвучка'] = [p.tts_engine, p.voice].filter(Boolean).join(' · ');
    if (p.encoder) kv['Кодер'] = p.encoder;
    if (Array.isArray(p.shots)) kv['Кадрів'] = FW.num(p.shots.length);
    if (p.replication_origin?.source_brand_id || p.replication_origin?.source_publication_id) {
      kv['Походження'] = 'Клон хіта · ' + (p.replication_origin.source_brand_id || p.replication_origin.source_publication_id);
    }

    if (Array.isArray(p.stage) && p.stage.length) {
      const drawn = p.stage.filter(s => s.type !== 'shot' && s.type !== 'corner').length;
      kv['Сцени'] = FW.num(p.stage.length) + (drawn ? ', без кадру ' + FW.num(drawn) : '');
      kv['Ведучий'] = p.stage.some(s => s.host) ? 'У сценах: ' + FW.num(p.stage.filter(s => s.host).length) : 'Немає';
      const lost = p.stage.filter(s => s.problem).map(s => 'сцена ' + s.scene + ': ' + s.problem);
      if (lost.length) kv['Зауваження до ведучого'] = lost.join('; ');
    } else if (p.mascot_problem) kv['Зауваження до ведучого'] = p.mascot_problem;

    const credits = creditLines(p.shots);
    if (credits.length) kv['Автори кадрів'] = credits.slice(0, 4).join('; ') + (credits.length > 4 ? ' і ще ' + FW.num(credits.length - 4) : '');

    const facts = Array.isArray(p.fact_details) ? p.fact_details : [];
    const sources = Array.isArray(p.fact_sources) ? p.fact_sources : [];
    const jsonText = JSON.stringify(p, null, 2);
    const pre = el('pre', { class: 'passport-json', hidden: true }, jsonText);
    const toggleBtn = btn('Показати JSON', () => {
      pre.hidden = !pre.hidden;
      toggleBtn.textContent = pre.hidden ? 'Показати JSON' : 'Сховати JSON';
    }, 'script', 'small');

    const head = box('row',
      badge(res.source === 'outbox' ? 'OK' : 'SKIP', res.source === 'outbox' ? 'Outbox' : 'Живий'),
      subsBar,
      toggleBtn,
      FW.ib('Копіювати JSON', 'copy', () => FW.copy(jsonText), 'small')
    );

    const factsNode = facts.length
      ? FW.lines(facts.slice(0, 4).map(f => FW.line(null, f.domain || 'Джерело',
        [f.author, f.published_date, f.headline_only ? 'Тільки заголовок' : 'Повний текст'].filter(Boolean).join(' · '))))
      : (sources.length ? small('Джерела: ' + sources.slice(0, 3).map(u => {
        try { return new URL(u).hostname; } catch { return u; }
      }).join(', ')) : null);

    host.replaceChildren(...[
      head,
      Object.keys(kv).length > 0 && FW.values(kv),
      factsNode,
      pre
    ].filter(Boolean));
  }

  FW.passportSection = v => {
    const host = box('stack', small('Завантаження паспорта…'));
    FW.get('variants/' + encodeURIComponent(v.id) + '/passport')
      .then(res => { if (host.isConnected) renderPassportBody(host, v, res); })
      .catch(() => { if (host.isConnected) host.replaceChildren(small('Паспорт недоступний')); });
    return FW.section('Паспорт ролика', host);
  };
})();
