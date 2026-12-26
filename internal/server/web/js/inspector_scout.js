'use strict';
// Inspector of the node «Кадри»: one row of actions, the latest stills with one line of counts, the stock of every topic.
(() => {
  const { el, box, btn, section, data: D } = FW;
  const topics = () => (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id)).sort((a, b) => a.shots_clean - b.shots_clean);
  const previews = t => D.topics?.previews?.[t?.id] || [];
  const need = t => t.min_clean_shots || 8;
  const total = t => t.shots_clean + t.shots_rejected + t.shots_untagged;
  // The topic of the stills, the counts and the text scan: the last changed one that has pictures.
  const latest = list => [...list].sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)))
    .find(t => previews(t).length) || list[0];

  // Only the studio knows whether the PP-OCR weights are in place. Redraws within a minute reuse the answer.
  let model = null, askedAt = -Infinity;
  async function askModel() {
    if (Date.now() - askedAt < 60000) return;
    try {
      const reply = await FW.get('studio/node?' + new URLSearchParams({ type: 'scout', brand: FW.brand || '' }));
      model = Boolean(reply.capabilities?.ppocr);
      askedAt = Date.now();
    } catch { model = null; }
  }

  function summary(t) {
    const all = total(t);
    const ocr = all > 0 && t.shots_scanned === all ? 'PP-OCR готово'
      : model === false ? 'PP-OCR: немає моделі' : all > 0 && 'PP-OCR ' + t.shots_scanned + ' з ' + all;
    return el('p', { class: 'scout-summary' }, [t.shots_clean + ' прийнято', t.shots_rejected > 0 && t.shots_rejected + ' брак',
      t.shots_text > 0 && t.shots_text + ' з текстом', t.shots_untagged > 0 && t.shots_untagged + ' без оцінки', ocr].filter(Boolean).join(' · '));
  }

  function stills(node, t) {
    // The «Студія» button in the head opens the topic shown here.
    FW.studioAim = { id: node.id, target: t ? { topic: t.id, brand: t.brand_id } : {} };
    const tiles = previews(t).slice(0, 4).map((id, i) => {
      const title = 'Кадр ' + (i + 1);
      return el('button', { type: 'button', class: 'shot-tile', title, 'data-key': 'shot:' + id, onclick: () => FW.openGallery(t, id) },
        FW.preview({ id, has_thumb: true }, title, 'shot'));
    });
    const name = t && [t.query, FW.brandName(t.brand_id)].filter(Boolean).join(' · ');
    return section('Останні кадри',
      tiles.length ? box('shot-strip quick-shots', tiles) : FW.none(t ? 'Немає мініатюр' : 'Ще немає тем'),
      t && box('scout-facts', el('small', { class: 'ellipsis', title: name }, name), summary(t)));
  }

  const stock = t => el('button', { type: 'button', class: 'stock-row', title: 'Відкрити в студії «Кадри»', 'data-key': 'stock:' + t.id,
    onclick: () => FW.openNodeStudio({ type: 'scout', brand: t.brand_id, topic: t.id }) },
  el('span', { class: 'ellipsis' }, t.query), el('span', { class: 'stock-count' }, t.shots_clean + ' / ' + need(t)),
  el('progress', { max: need(t), value: Math.min(need(t), t.shots_clean), class: t.shots_clean < need(t) ? 'warn' : 'ok', 'aria-hidden': 'true' }));

  async function scan(t) {
    const reply = await FW.act('topics/' + encodeURIComponent(t.id) + '/text-scan', {});
    FW.toast('Перевірено: ' + (reply?.checked ?? 0));
  }

  FW.inspectors.scout = {
    // Every number of the panel, so a mark in the gallery or a finished scan redraws it.
    signature: () => topics().map(t => [t.id, t.query, t.shots_clean, t.shots_rejected, t.shots_untagged, t.shots_scanned, t.shots_text, need(t), previews(t)]),
    // Nothing here can be typed over: an open journal or a focused still never holds a redraw back.
    editable: false,
    actions() {
      const list = topics(), poorest = list[0], shown = latest(list);
      if (!poorest) return [];
      return [
        btn('Шукати кадри', () => FW.scout(poorest), 'play', 'primary', { title: 'Тема з найменшим запасом · ' + poorest.query, 'data-key': 'scout' }),
        btn('Скан тексту', () => scan(shown), 'search', '', { disabled: model === false, 'data-key': 'scan',
          title: model === false ? 'Немає моделі PP-OCR. Встановіть її: scripts/ensure_ppocr.py' : 'Знайти текст на кадрах · ' + shown.query })
      ];
    },
    async body(node) {
      await askModel();
      const list = topics();
      return [stills(node, latest(list)), list.length > 0 && section('Запас кадрів', box('stock-rows', list.map(stock)))];
    }
  };
})();
