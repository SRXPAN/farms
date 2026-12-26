'use strict';
// Pure rules of the «Кадри» gallery: status, text check, filter counts, sorting and the topic summary.
// No DOM here, tests/scout_filter.test.mjs runs this file alone.
(() => {
  const STATUS = { accepted: 'Прийнято', rejected: 'Брак', pending: 'Без оцінки' };
  const TEXT = { clean: 'Без тексту', text: 'З текстом', hud: 'HUD', captions: 'Субтитри', unscanned: 'Не перевірено' };
  const PLATFORMS = { pexels: 'Pexels', pixabay: 'Pixabay', youtube: 'YouTube', tiktok: 'TikTok', local: 'Свій файл' };
  const DISTANCE = 6; // the default of the server
  const RESERVE = 8;
  const fresh = () => ({ status: 'all', text: 'all', source: 'all', query: '', sort: 'new' });

  const status = s => (s.is_clean === true ? 'accepted' : s.is_clean === false ? 'rejected' : 'pending');
  const text = s => {
    if (s.ocr_status === 'clean' || s.ocr_status === 'unscanned') return s.ocr_status;
    if (s.ocr_status === 'text_detected') return 'text';
    return !s.text_hint ? 'unscanned' : Number(s.text_hint.hits) > 0 ? 'text' : 'clean';
  };
  // HUD and captions are kinds of «З текстом», so they are counted in both chips.
  const kind = s => (text(s) === 'text' && ['hud', 'captions'].includes(s.text_hint?.label) ? s.text_hint.label : text(s));
  const isDup = (s, thr = DISTANCE) =>
    s.text_hint?.label === 'duplicate' || (Number.isInteger(s.hash_distance) && s.hash_distance >= 0 && s.hash_distance <= thr);
  const isStock = s => s.source === 'pexels' || s.source === 'pixabay';

  const statusFits = (s, key) => key === 'all' || (key === 'pinned' ? Boolean(s.pin_hook) : status(s) === key);
  const textFits = (s, key, thr) => key === 'all' || (key === 'duplicate' ? isDup(s, thr) : text(s) === key || kind(s) === key);
  const sourceKey = s => s.source_id || 'from:' + (s.source || 'local');
  const restFits = (s, view) => {
    if (view.source !== 'all' && sourceKey(s) !== view.source) return false;
    const query = view.query.trim().toLowerCase();
    return !query || [...(s.visual_tags || []), s.source || ''].join(' ').toLowerCase().includes(query);
  };

  // A number on a chip is what one click on it will show, with the other filters left as they are.
  const counts = (shots, view, thr) => {
    const out = {
      status: { all: 0, accepted: 0, rejected: 0, pinned: 0, pending: 0 },
      text: { all: 0, clean: 0, text: 0, hud: 0, captions: 0, duplicate: 0, unscanned: 0 }
    };
    for (const s of shots) {
      if (!restFits(s, view)) continue;
      if (textFits(s, view.text, thr)) for (const key of Object.keys(out.status)) out.status[key] += statusFits(s, key);
      if (statusFits(s, view.status)) for (const key of Object.keys(out.text)) out.text[key] += textFits(s, key, thr);
    }
    return out;
  };

  const newest = (a, b) => String(b.created_at || '').localeCompare(String(a.created_at || ''));
  const length = s => Number(s.duration_ms) || 0;
  const SORTS = {
    new: ['Новіші', newest],
    text: ['Спочатку з текстом', (a, b) => (text(b) === 'text') - (text(a) === 'text') || newest(a, b)],
    short: ['Коротші → довші', (a, b) => length(a) - length(b) || newest(a, b)],
    long: ['Довші → коротші', (a, b) => length(b) - length(a) || newest(a, b)]
  };
  const sort = (shots, key) => [...shots].sort((SORTS[key] || SORTS.new)[1]);
  const matches = (s, view, thr) => statusFits(s, view.status) && textFits(s, view.text, thr) && restFits(s, view);
  const apply = (shots, view, thr) => sort(shots.filter(s => matches(s, view, thr)), view.sort);

  // Every donor of the topic as [key, label]. Equal names get a number, or they could not be told apart.
  const sources = shots => {
    const names = new Map();
    for (const s of shots) {
      const key = sourceKey(s);
      if (!names.get(key)?.title) names.set(key, { title: s.source_title, label: s.source_title || PLATFORMS[s.source] || s.source || PLATFORMS.local });
    }
    const total = {}, seen = {};
    for (const { label } of names.values()) total[label] = (total[label] || 0) + 1;
    return [...names].map(([key, { label }]) => [key, total[label] > 1 ? label + ' · ' + (seen[label] = (seen[label] || 0) + 1) : label]);
  };

  // IDs between two shots in the order on screen. Without a visible anchor only the target is taken.
  const range = (ids, from, to) => {
    const a = ids.indexOf(from), b = ids.indexOf(to);
    if (b < 0) return [];
    return a < 0 ? [to] : ids.slice(Math.min(a, b), Math.max(a, b) + 1);
  };

  // Why the unsaved limits would skip the shot. The saved status stays as it is.
  const doubts = (s, draft) => {
    const out = [];
    if (s.is_clean !== false) {
      if (s.duration_ms < draft.shot_min_ms) out.push('надто короткий');
      if (s.duration_ms > draft.shot_max_ms) out.push('надто довгий');
      if (draft.stock_search === false && isStock(s)) out.push('стоки вимкнено');
    }
    if (isDup(s, draft.hash_distance)) out.push('дубль');
    return out;
  };

  const summary = (shots, need) => {
    const accepted = shots.filter(s => status(s) === 'accepted'), min = need > 0 ? need : RESERVE;
    return { sources: new Set(shots.map(sourceKey)).size, accepted: accepted.length, need: min, missing: Math.max(0, min - accepted.length),
      acceptedMs: accepted.reduce((sum, s) => sum + length(s), 0), withText: shots.filter(s => text(s) === 'text').length };
  };

  FW.scoutFilter = { STATUS, TEXT, PLATFORMS, SORTS, DISTANCE, fresh, status, text, kind, isDup, isStock, counts, sort, matches, apply, sources, sourceKey, range, doubts, summary };
})();
