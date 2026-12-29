'use strict';
// One card of the «Кадри» gallery: the picture with its plates, the saved status, tags and actions.
(() => {
  const { el, box, icon } = FW;
  const F = FW.scoutFilter, H = FW.scoutHints;
  const TONES = { accepted: 'ok', rejected: 'bad', pending: 'warn' };
  const sec = ms => ((Number(ms) || 0) / 1000).toFixed(1) + ' с';

  // act: { open, mark(clean), pin, remove, pick(on, range) }
  const create = (s, draft, act) => {
    const fig = FW.studioKit.thumb(s.thumb, '', '', {});
    fig.classList.add('st-shot');
    H.draw(fig, s);
    const marks = box('u2-shot-marks');
    fig.append(marks, el('span', { class: 'time-plate' }, sec(s.duration_ms)));

    const show = el('button', { type: 'button', class: 'u2-shot-open', onclick: e => (e.shiftKey ? act.pick(true, true) : act.open()) },
      el('span', { class: 'st-play', 'aria-hidden': 'true' }, icon('play', 24)));
    const check = el('input', { type: 'checkbox', 'aria-label': 'Вибрати кадр', onclick: e => act.pick(check.checked, e.shiftKey) });
    const state = el('span', { class: 'badge' }), why = el('small', { class: 'ellipsis' });
    const tags = (s.visual_tags || []).join(', ') || (F.isStock(s) ? F.PLATFORMS[s.source] : '');
    const wrap = box('u2-shot-wrap',
      box('u2-shot-pic', fig, show, el('span', { class: 'u2-shot-check' }, check, el('span', { 'aria-hidden': 'true' }, icon('check', 16)))));

    const action = (title, glyph, fn, attrs = {}) => {
      const button = el('button', { type: 'button', class: 'btn icon-only small ghost', title, 'aria-label': title, ...attrs }, icon(glyph, 16));
      button.addEventListener('click', () => FW.busy(button, fn));
      return button;
    };
    const reject = action('У брак', 'close', () => act.mark(false));
    const accept = action('Прийняти', 'check', () => act.mark(true));
    const pin = action('На старт', 'pin', act.pin);
    wrap.append(box('u2-shot-state', state, why), box('u2-shot-foot', el('small', { class: 'ellipsis', title: tags || null }, tags),
      box('u2-shot-btns', accept, reject, pin, action('Видалити', 'trash', act.remove))));

    // The status is the saved one. What the unsaved limits would skip is only a quiet note beside it.
    const sync = draftNow => {
      const key = F.status(s), reasons = F.doubts(s, draftNow), note = reasons.join(', ');
      const about = [F.STATUS[key] + (s.manual ? ' вручну' : ''), H.title(s, draftNow.hash_distance), note && 'За поточними межами: ' + note].filter(Boolean).join(' · ');
      wrap.classList.toggle('rejected', key === 'rejected');
      state.className = 'badge';
      state.replaceChildren(el('i', { class: 'dot ' + TONES[key] }), F.STATUS[key], s.manual && key !== 'pending' ? el('small', {}, '· вручну') : '');
      why.textContent = note;
      why.title = note ? 'За поточними межами: ' + note : '';
      show.title = about;
      show.setAttribute('aria-label', 'Переглянути кадр · ' + sec(s.duration_ms) + ' · ' + about);
      accept.hidden = key === 'accepted';
      reject.hidden = key === 'rejected';
      // A shot without a verdict needs both answers and cannot be pinned yet.
      pin.hidden = key === 'pending';
      pin.title = s.pin_hook ? 'Зняти з початку відео' : 'На старт';
      FW.off(pin, s.pin_hook ? '' : key !== 'accepted' ? 'На старт: спершу прийміть кадр' : s.usage_count >= 3 ? 'На старт: кадр уже використано тричі' : '');
      pin.setAttribute('aria-label', pin.title);
      pin.setAttribute('aria-pressed', String(Boolean(s.pin_hook)));
      marks.replaceChildren(...[
        s.pin_hook && el('span', { class: 'st-plate', title: 'Закріплено на старт' }, icon('pin', 12), 'Старт'),
        s.usage_count > 0 && el('span', { class: 'st-plate', title: 'Використано у відео' }, '×' + s.usage_count)
      ].filter(Boolean));
    };
    sync(draft);
    return { shot: s, wrap, sync, focus: () => show.focus({ preventScroll: true }),
      setPicked: on => { check.checked = on; wrap.classList.toggle('picked', on); } };
  };

  FW.scoutCard = { create, sec, TONES };
})();
