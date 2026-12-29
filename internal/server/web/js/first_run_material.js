'use strict';
// The fourth step of the first video: a ready text and, when there are any, clips of the author.
(() => {
  const { el, box, btn, primary, small, icon, num } = FW;
  const K = () => FW.firstRunKit;
  const DRAFT = 'fastcore.first-run.unsaved';
  let typed = null, timer = 0, writing = null; // typed is on the screen and not in the core yet
  let base = null; // the words of the core under the typed ones: another window may have changed them since
  const words = v => ({ title: v.title || '', text: v.text || '' });
  const body = value => ({ ...value, was_title: base?.title, was_text: base?.text });
  let of = ''; // the video these words were typed for
  const store = value => FW.store.write(DRAFT, value && { ...value, base, of });
  const hold = value => {
    if (!typed) of = K().view().variant || '';
    typed = { ...typed, ...value };
  };
  let state = ['', ''];
  // A page can be drawn and thrown away, so the line that is really on the screen is found every time.
  function draw(kept) {
    kept.dataset.state = state[0];
    kept.replaceChildren(small({ saving: 'Зберігаємо…', saved: 'Збережено', failed: `Не збережено. ${state[1]}. Текст лишився тут`, conflict: `Не збережено. ${state[1]}. Ваш текст лишився тут` }[state[0]] || ''),
      ...(state[0] === 'failed' ? [btn('Повторити', () => keep().catch(() => {}), 'refresh', 'small')] : state[0] === 'conflict' ? [btn('Показати збережений', theirs, 'refresh', 'small'), btn('Залишити мій', mine, null, 'small')] : []));
  }
  const say = (...next) => { state = next; document.querySelectorAll('.fr-kept[role=status]').forEach(draw); };

  const spoken = text => text.split(/\s+/).filter(w => /[\p{L}\p{N}]/u.test(w)).length;
  async function keep() {
    clearTimeout(timer);
    while (writing) await writing.catch(() => {}); // two writes never cross
    if (!typed) return;
    const sent = typed;
    say('saving');
    try {
      base = words(await (writing = K().put('', body(sent), 'PUT')));
      if (typed === sent) typed = null;
      store(null);
      say(typed ? 'saving' : 'saved');
    } catch (error) {
      store(typed);
      say(error.status === 409 ? 'conflict' : 'failed', FW.errorText(error).replace(/\.$/, ''));
      throw error;
    } finally { writing = null; }
  }
  // The person decides whose text stays when two windows have changed it.
  async function theirs() {
    typed = null;
    store(null);
    state = ['', ''];
    K().stay();
    await FW.refresh();
  }
  async function mine() {
    base = words(await FW.get('first-run'));
    await keep().catch(() => {});
  }
  const later = value => {
    hold(value);
    say('saving');
    clearTimeout(timer);
    timer = setTimeout(() => keep().catch(() => {}), 250); // the line under the text tells about a failure
  };
  // The last words are sent even when the window is being closed.
  window.addEventListener('pagehide', () => {
    if (typed) fetch('/api/first-run', { method: 'PUT', keepalive: true, headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body(typed)) });
  });

  async function send(files, own, say) {
    for (const [i, file] of files.entries()) {
      if (!/\.mp4$/i.test(file.name)) throw Error(`«${file.name}» не MP4. Збережіть його як MP4 і додайте ще раз`);
      if (file.size > 50 * 2 ** 20) throw Error(`«${file.name}» більший за 50 МБ. Обріжте його або зменште якість`);
      say(`Перевіряємо ${i + 1} з ${files.length}`);
      const form = new FormData();
      form.append('own', own ? '1' : '');
      form.append('file', file);
      const res = await fetch('/api/first-run/clips', { method: 'POST', headers: { 'X-Factory-UI': '1' }, body: form });
      const body = await res.json().catch(() => null);
      if (!res.ok) throw Error(body?.error || 'Не вдалося додати кліп');
    }
  }

  function clips(v) {
    const pick = el('input', { type: 'file', accept: '.mp4,video/mp4', multiple: true, hidden: true, 'aria-label': 'Файли MP4' });
    const own = FW.check('own', 'Це мої кліпи або я маю дозвіл їх використовувати', v.clips.length > 0), state = small('');
    const add = btn('Додати MP4', () => {
      if (own.querySelector('input').checked) return pick.click();
      own.querySelector('input').focus();
      FW.toast('Спершу підтвердьте права на кліпи', 'bad');
    }, 'film');
    pick.addEventListener('change', () => FW.busy(add, async () => {
      try {
        await keep();
        await send([...pick.files], true, text => { state.textContent = text; });
      } finally {
        state.textContent = '';
        pick.value = '';
        K().stay();
        await FW.refresh();
      }
    }));
    const drop = id => async () => { await keep(); await K().put('', { shots: v.shots.filter(x => x !== id) }, 'PUT'); K().stay(); await FW.refresh(); };
    const rows = v.clips.map((c, i) => el('li', { class: 'line' }, c.lost ? icon('alert', 20) : el('img', { class: 'fr-thumb', src: '/media/shot/' + encodeURIComponent(c.id) + '/thumb', alt: '' }),
      box('grow', el('strong', {}, c.lost ? 'Файл зник' : c.title || 'Кліп ' + (i + 1)), small(c.lost ? 'Приберіть його і додайте ще раз' : num(c.sec) + ' с')),
      btn('Прибрати', drop(c.id), null, 'small ghost', { 'aria-label': 'Прибрати кліп ' + (c.title || i + 1) })));
    return box('stack fr-clips', el('h4', {}, 'Кліпи'), small('Необов’язково. Програма покаже їх по черзі, а решту тексту розповість намальований ведучий.'),
      rows.length > 0 && el('ul', { class: 'lines' }, rows), own, box('row', add, state), pick);
  }

  function step() {
    const v = K().view(), voice = v.voices.find(x => x.language === v.language) || { words: [0, 9999] }, [min, max] = voice.words;
    if (typed && !writing && of !== (v.variant || '')) { // another video has begun, the unwritten words stay with theirs
      clearTimeout(timer);
      store(typed);
      typed = null;
      state = ['', ''];
    }
    const left = !typed && FW.store.read(DRAFT, null), same = left && left.of === (v.variant || '');
    if (!typed) base = same ? left.base : words(v);
    if (same) {
      of = left.of;
      typed = { title: left.title ?? words(v).title, text: left.text ?? words(v).text };
      state = ['failed', 'Минулого разу текст не вдалося записати'];
    }
    const now = { title: v.title, text: v.text, ...typed };
    const title = FW.input('title', now.title, { maxlength: 120, placeholder: 'Її побачать на початку відео', autocomplete: 'off' });
    const text = FW.area('text', now.text, 9, { maxlength: 6000, placeholder: 'Напишіть усе, що має сказати голос. Програма не змінить жодного слова.' });
    const count = small(''), kept = box('fr-kept'), foot = M().foot('', ...[]);
    const go = primary(v.variant ? 'Зробити відео знову' : 'Створити відео', async () => {
      hold({ title: title.value, text: text.value });
      await keep();
      await K().make();
    }, 'film');
    foot.append(go);
    kept.setAttribute('role', 'status');
    draw(kept);
    const busy = Boolean(FW.run?.running);
    const sync = () => {
      const words = spoken(text.value), sec = Math.round(words / min * 24);
      const why = !title.value.trim() ? 'Напишіть назву' : words < min ? `Додайте тексту: слів ${num(words)}, потрібно від ${num(min)}` : words > max ? `Скоротіть текст: слів ${num(words)}, поміститься до ${num(max)}` : busy ? 'Програма зараз зайнята: ' + FW.job(FW.run) : '';
      count.textContent = `Слів: ${num(words)} · приблизно ${num(sec)} с. Підійде від ${num(min)} до ${num(max)} слів`;
      foot.firstElementChild.textContent = why;
      FW.off(go, why);
    };
    title.addEventListener('input', () => { later({ title: title.value }); sync(); });
    text.addEventListener('input', () => { later({ text: text.value }); sync(); });
    // While a question is open the step may be drawn anew: the words then go to the fields that are on the screen now.
    const fill = async value => {
      [title.value, text.value] = [value.title, value.text];
      later(value);
      sync(); // the text is there, whether the core has already written it or not
      if (text.isConnected) return;
      K().stay();
      await FW.refresh();
    };
    const sample = btn('Взяти готовий приклад', async () => {
      if (text.value.trim() && text.value !== voice.sample_text && !await FW.confirm('Замінити ваш текст прикладом?', 'Те, що ви написали, зникне.', 'Замінити')) return;
      await fill({ title: voice.sample_title, text: voice.sample_text });
      await keep();
    }, 'script', 'small');
    // Words that were not written belong to their own video: they are offered, not put into another one.
    const other = left && !same && (left.text || left.title) && box('fr-kept', small('Лишився незбережений текст іншого відео: «' + String(left.title || left.text).slice(0, 60) + '»'),
      btn('Вставити', async () => {
        if (text.value.trim() && !await FW.confirm('Замінити текст на незбережений?', 'Те, що зараз у полі, зникне.', 'Замінити')) return;
        other.remove();
        await fill({ title: left.title ?? title.value, text: left.text ?? text.value });
      }, null, 'small'), btn('Прибрати', () => { store(null); other.remove(); }, null, 'small ghost'));
    sync();
    return K().frame('material', box('cr-card cr-form', K().intro('Що розповість відео?', 'Вставте свій текст або візьміть приклад, щоб лише спробувати.'),
      box('row', sample), other, FW.field('Назва', title), FW.field('Текст', text), count, kept, clips(v), foot));
  }
  const M = () => FW.maker;
  FW.firstRunMaterial = { step };
})();
