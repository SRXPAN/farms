'use strict';
// Rights of music and effects: the owner's confirmation per file, and free CC0 audio from Wikimedia Commons.
(() => {
  const { el, box } = FW;
  const K = FW.studioKit;
  const LICENSES = [
    ['youtube_audio_library', 'Бібліотека YouTube', 'Лише для YouTube'],
    ['cc0', 'CC0', 'Для всіх платформ'],
    ['purchased', 'Куплена ліцензія', 'Для всіх платформ'],
    ['own', 'Власний запис', 'Для всіх платформ']
  ];
  const nameOf = id => LICENSES.find(l => l[0] === id)?.[1] || 'Підтверджено';
  const path = (kind, name) => 'assets/' + encodeURIComponent(kind) + '/' + encodeURIComponent(name) + '/rights';
  const isAudio = kind => kind === 'music' || kind === 'sfx';
  const time = s => Math.floor(s / 60) + ':' + String(Math.round(s) % 60).padStart(2, '0');

  function openRights(kind, item, done) {
    const d = FW.drawer('Права на файл');
    const rights = item.rights || item.draft || {};
    let license = rights.license || 'youtube_audio_library';
    const cards = K.choices('Підстава', LICENSES.map(([value, title, note]) => ({ value, title, note })), license, v => { license = v; }, { columns: 2 });
    FW.form(d, 'Зберегти', async values => {
      await FW.send(path(kind, item.name), { license, title: values.title, author: values.author, source: values.source,
        confirmed: values.confirmed === 'yes' }, 'Права збережено');
      await done();
      return { refresh: false };
    },
    el('strong', { class: 'ellipsis', title: item.name }, item.name), cards,
    FW.field('Назва', FW.input('title', rights.title || '', { maxlength: 300 })),
    FW.field('Автор', FW.input('author', rights.author || '', { maxlength: 300 })),
    FW.field('Посилання на джерело', FW.input('source', rights.source || '', { maxlength: 300, placeholder: 'https://' })),
    el('label', { class: 'check ar-confirm' }, FW.input('confirmed', 'yes', { type: 'checkbox', required: true }),
      'Я маю право використовувати цей файл у відео з монетизацією'));
    if (item.rights) {
      d.foot.prepend(FW.btn('Скасувати права', async () => {
        await FW.send(path(kind, item.name), undefined, 'Права скасовано', 'DELETE');
        d.close();
        await done();
      }, null, 'danger'));
    }
  }

  // The state of one file in the list. Without rights the montage ignores the file.
  FW.audioRightsButton = (kind, item, done) => {
    if (!isAudio(kind)) return null;
    const g = item.rights;
    const only = g?.platforms?.includes('youtube') ? ' · лише YouTube' : '';
    return FW.btn(g ? nameOf(g.license) + only : 'Підтвердити права', () => openRights(kind, item, done), g ? 'good' : 'alert',
      'small ar-state' + (g ? '' : ' warn'), { title: g ? 'Змінити права' : 'Без підтвердження файл не потрапить у відео' });
  };

  FW.openFreeAudio = (kind, done) => {
    const d = FW.drawer(kind === 'sfx' ? 'Вільні звуки' : 'Вільна музика');
    const query = FW.input('q', '', { type: 'search', required: true, minlength: 2, maxlength: 80,
      placeholder: kind === 'sfx' ? 'whoosh, click, bell' : 'techno, ambient, piano', 'aria-label': 'Пошук англійською' });
    const list = box('stack ar-results', K.note('Записи CC0 з Wikimedia Commons. Пишіть запит англійською.'));
    const go = el('button', { type: 'submit', class: 'btn primary' }, 'Знайти');
    const quiet = () => list.querySelectorAll('audio').forEach(a => { a.pause(); a.removeAttribute('src'); a.load(); });
    const row = track => {
      const src = '/media/free-audio?title=' + encodeURIComponent(track.title);
      const audio = el('audio', { controls: true, preload: 'none', src, 'aria-label': track.name });
      audio.addEventListener('play', () => list.querySelectorAll('audio').forEach(a => { if (a !== audio) a.pause(); }));
      const add = FW.btn('Додати', async button => {
        await FW.send('free-audio', { kind, title: track.title }, 'Додано: ' + track.name);
        await done();
        button.replaceChildren('Додано');
        setTimeout(() => { FW.off(button, 'Цей запис уже у вашій бібліотеці'); }); // after FW.busy releases it
      }, 'plus', 'small');
      return box('ar-track', box('row', el('strong', { class: 'ellipsis', title: track.name }, track.name),
        el('small', { class: 'muted' }, time(track.seconds)), add),
      track.author && el('small', { class: 'muted ellipsis' }, track.author), audio);
    };
    // The one sound the program makes by itself: it is added as a file and still waits for the owner's word.
    const builtin = kind === 'sfx' && box('ar-track', box('row', el('strong', { class: 'ellipsis' }, 'Звук переходу'),
      el('small', { class: 'muted' }, 'створює програма'),
      FW.btn('Додати', async () => {
        const made = await FW.send('builtin-sound', {});
        d.close();
        await done();
        openRights('sfx', { name: made.name, draft: { license: 'own', title: 'Звук переходу', author: 'Програма' } }, done);
      }, 'plus', 'small', { 'aria-label': 'Додати звук переходу' })));
    const form = el('form', { class: 'row ar-search' }, query, go);
    form.addEventListener('submit', event => {
      event.preventDefault();
      FW.busy(go, async () => {
        quiet();
        list.replaceChildren(FW.skeleton());
        try {
          const found = (await FW.get('free-audio?kind=' + kind + '&q=' + encodeURIComponent(query.value.trim()))).tracks || [];
          list.replaceChildren(...(found.length ? found.map(row) : [K.note('Нічого не знайдено. Спробуйте інше слово.')]));
        } catch (error) {
          list.replaceChildren(K.note(FW.errorText(error), 'bad'));
        }
      });
    });
    d.cleanup(quiet);
    d.body.append(...[builtin, form, list].filter(Boolean));
    query.focus();
  };
  FW.freeAudioButton = (kind, done) => isAudio(kind)
    ? FW.btn(kind === 'sfx' ? 'Знайти вільні звуки' : 'Знайти вільну музику', () => FW.openFreeAudio(kind, done), 'search', 'small') : null;
})();
