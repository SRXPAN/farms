'use strict';
// Measured subtitles and tempo of the last montage: every warning opens the video at its moment, and another
// font or size is measured before it is saved.
(() => {
  const { el, box, icon } = FW;
  const K = FW.studioKit;

  const LISTS = [['flashes', 'Блимає', n => (n.ms / 1000).toLocaleString('uk-UA', { maximumFractionDigits: 2 }) + ' с'],
    ['fast', 'Зашвидко читати', n => Math.round(n.cps) + ' зн/с'], ['splits', 'Розірване словосполучення', () => ''], ['covers', 'Закриває важливе', () => '']];

  function report(ctx, c, total) {
    const seek = at => { if (total) ctx.smMonitor?.seek(Math.min(0.999, at / total)); };
    const notes = LISTS.flatMap(([key, title, value]) => (c[key] || []).map(n => ({ at: n.at_ms, title: [title, value(n)].filter(Boolean).join(' · '), text: n.text })))
      .sort((a, b) => a.at - b.at);
    const rows = notes.slice(0, 12).map(n => el('button', { type: 'button', class: 'mc-note', title: 'Показати у відео', onclick: () => seek(n.at) },
      el('b', {}, K.time(n.at)), el('span', { class: 'ellipsis' }, '«' + n.text + '»'), el('small', { class: 'muted' }, n.title)));
    return [K.stats(K.stat('Титрів', c.count), K.stat('Коротші 0,5 с', c.flashes?.length || 0, c.flashes?.length ? 'warn' : ''),
      K.stat('Найшвидше, зн/с', Math.round(c.max_cps)), K.stat('Ширина рядка', Math.round(c.widest_px / c.room_px * 100) + '%', c.widest_px > c.room_px ? 'bad' : '')),
    rows.length ? box('mc-notes', rows) : K.note('Титри встигають прочитати', 'ok'),
    notes.length > 12 && K.note('Ще ' + (notes.length - 12))];
  }

  FW.montageCheck = (ctx, last, total) => {
    const m = last.manifest || {}, saved = m.captions;
    const starts = [];
    for (const c of m.cuts || []) if (c.scene && !starts.some(s => s.scene === c.scene)) starts.push(c);
    const go = starts.length > 1 && K.group('Дивитися зі сцени', box('mc-scenes', starts.map(c => {
      const role = FW.BEAT_NAMES?.[m.beats?.[c.scene - 1]?.id];
      return el('button', { type: 'button', class: 'btn small', title: [role, K.time(c.start_ms)].filter(Boolean).join(' · '),
        onclick: () => ctx.smMonitor?.playFrom(c.start_ms / total) }, icon('play', 14), String(c.scene));
    })), m.drift_ms > 250 && K.note('Кадри відходять від голосу на ' + m.drift_ms + ' мс', 'warn'));
    if (!saved) return [go];
    const host = box('mc-report', report(ctx, saved, total));
    const label = el('small', { class: 'muted', role: 'status' });
    const again = FW.btn('Виміряти з новим стилем', async () => {
      const s = ctx.u3?.state || {};
      const next = await FW.send('studio/captions', { variant_id: last.variant_id, sub_font: s.sub_font, sub_size: Number(s.sub_size) });
      host.replaceChildren(...report(ctx, next, total).filter(Boolean));
      label.textContent = 'Зараз ' + saved.count + ' титрів, після змін ' + next.count;
    }, 'refresh', 'small', { title: 'Порахувати титри з шрифтом і розміром на екрані, не зберігаючи їх' });
    return [go, K.group('Титри', host, box('u2-actions', again, label))];
  };
})();
