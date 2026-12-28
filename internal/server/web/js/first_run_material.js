'use strict';
// The fourth step of the first video: a ready text and, when there are any, clips of the author.
(() => {
  const { el, box, btn, primary, small, icon, num } = FW;
  const K = () => FW.firstRunKit;
  let typed = null, timer = 0; // what is on the screen and not in the core yet

  const spoken = text => text.split(/\s+/).filter(w => /[\p{L}\p{N}]/u.test(w)).length;
  async function keep() {
    clearTimeout(timer);
    if (!typed) return;
    const sent = typed;
    await K().put('', sent, 'PUT');
    if (typed === sent) typed = null;
  }
  const later = value => {
    typed = { ...typed, ...value };
    clearTimeout(timer);
    timer = setTimeout(() => keep().catch(() => {}), 250);
  };
  // The last words are sent even when the window is being closed.
  window.addEventListener('pagehide', () => {
    if (typed) fetch('/api/first-run', { method: 'PUT', keepalive: true, headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(typed) });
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
    const now = { title: v.title, text: v.text, ...typed };
    const title = FW.input('title', now.title, { maxlength: 120, placeholder: 'Її побачать на початку відео', autocomplete: 'off' });
    const text = FW.area('text', now.text, 9, { maxlength: 6000, placeholder: 'Напишіть усе, що має сказати голос. Програма не змінить жодного слова.' });
    const count = small(''), foot = M().foot('', ...[]);
    const go = primary(v.variant ? 'Зробити відео знову' : 'Створити відео', async () => {
      typed = { ...typed, title: title.value, text: text.value };
      await keep();
      await K().make();
    }, 'film');
    foot.append(go);
    const busy = Boolean(FW.run?.running);
    const sync = () => {
      const words = spoken(text.value), sec = Math.round(words / min * 24);
      const why = !title.value.trim() ? 'Напишіть назву' : words < min ? `Додайте тексту: слів ${num(words)}, потрібно від ${num(min)}` : words > max ? `Скоротіть текст: слів ${num(words)}, поміститься до ${num(max)}` : busy ? 'Програма зараз зайнята: ' + FW.job(FW.run) : '';
      count.textContent = `Слів: ${num(words)} · приблизно ${num(sec)} с. Підійде від ${num(min)} до ${num(max)} слів`;
      foot.firstElementChild.textContent = why;
      go.disabled = Boolean(why);
    };
    title.addEventListener('input', () => { later({ title: title.value }); sync(); });
    text.addEventListener('input', () => { later({ text: text.value }); sync(); });
    const sample = btn('Взяти готовий приклад', async () => {
      if (text.value.trim() && text.value !== voice.sample_text && !await FW.confirm('Замінити ваш текст прикладом?', 'Те, що ви написали, зникне.', 'Замінити')) return;
      title.value = voice.sample_title;
      text.value = voice.sample_text;
      later({ title: title.value, text: text.value });
      await keep();
      sync();
    }, 'script', 'small');
    sync();
    return K().frame('material', box('cr-card cr-form', K().intro('Що розповість відео?', 'Вставте свій текст або візьміть приклад, щоб лише спробувати.'),
      box('row', sample), FW.field('Назва', title), FW.field('Текст', text), count, clips(v), foot));
  }
  const M = () => FW.maker;
  FW.firstRunMaterial = { step };
})();
