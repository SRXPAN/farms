'use strict';
// How the brand speaks: line by line or in one recording, the voice of the guest, and the dictionary of names.
(() => {
  const { el, box } = FW;
  const K = FW.studioKit;
  const LIMIT = 100;

  FW.voiceSpeech = ctx => {
    const d = ctx.draft, voices = (ctx.caps.voices || []).filter(v => v.id !== d.voice_id);
    const guest = FW.select('guest_voice_id', [['', 'Підібрати самостійно'], ...voices.map(v => [v.id, v.name])], d.guest_voice_id || '');
    guest.addEventListener('change', () => ctx.set('guest_voice_id', guest.value));
    return [
      K.group('Як озвучувати', K.segmented('Як озвучувати', [['auto', 'Авто'], ['lines', 'По репліках'], ['whole', 'Одним записом']], d.voice_mode || 'auto', v => ctx.set('voice_mode', v)),
        K.toggle('Темп за роллю', d.voice_roles, on => ctx.set('voice_roles', on), { hint: 'гачок швидше' }),
        K.toggle('Звіряти голос', d.voice_check, on => ctx.set('voice_check', on), { hint: 'Whisper, довше' }),
        FW.field('Голос гостя в діалозі', guest)),
      K.group('Словник вимови', dictionary(ctx))
    ];
  };

  function dictionary(ctx) {
    const host = box('vd-list');
    const reply = el('p', { class: 'ns-note vd-reply', role: 'status' });
    // Unfinished rows stay on the screen and never reach the draft.
    const rows = (ctx.draft.pronunciation || []).map(e => ({ ...e }));
    const push = () => ctx.set('pronunciation', rows.filter(r => r.word.trim() && r.say.trim()).map(r => ({ word: r.word.trim(), say: r.say.trim() })));
    const hear = async row => {
      const out = await FW.send('studio/voice/say', { brand_id: ctx.node.brand_id, text: row.word, pronunciation: row.say.trim() ? [{ word: row.word.trim(), say: row.say.trim() }] : [] });
      await FW.voiceListen(ctx, ctx.draft.tts_engine, ctx.draft.voice_id, row.word, null, { speech: { pronunciation: row.say.trim() ? [{ word: row.word.trim(), say: row.say.trim() }] : [] } });
      reply.textContent = '«' + row.word + '» диктор скаже як «' + out.say + '»';
    };
    const draw = focus => {
      host.replaceChildren(...rows.map((row, i) => {
        const word = el('input', { value: row.word, maxlength: 60, placeholder: 'Rockstar', 'aria-label': 'Слово ' + (i + 1), oninput: e => { row.word = e.target.value; push(); } });
        const say = el('input', { value: row.say, maxlength: 60, placeholder: 'Рокстар', 'aria-label': 'Вимова ' + (i + 1), oninput: e => { row.say = e.target.value; push(); } });
        if (focus === i) queueMicrotask(() => word.focus());
        return box('vd-row', word, el('span', { class: 'muted', 'aria-hidden': 'true' }, '→'), say,
          FW.ib('Прослухати слово', 'play', () => { if (row.word.trim()) return hear(row); }, 'small'),
          FW.ib('Прибрати слово', 'trash', () => { rows.splice(i, 1); push(); draw(); }, 'small'));
      }));
      if (!rows.length) host.append(K.note('Додайте назву, яку диктор читає неправильно'));
    };
    draw();
    const add = FW.btn('Додати слово', () => {
      if (rows.length >= LIMIT) return FW.toast('У словнику вже ' + LIMIT + ' слів', 'bad');
      rows.push({ word: '', say: '' });
      draw(rows.length - 1);
    }, 'plus', 'small');
    return box('vd', host, box('u2-actions', add), reply);
  }
})();
