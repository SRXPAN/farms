'use strict';
// The first video without a single service: check the PC, install the parts, name the brand, give a text, watch, save.
// The address is #videos/start. The core keeps every step, so a closed window goes on from the same place.
(() => {
  const { el, box, btn, primary, small, icon, num, data: D } = FW;
  const STEPS = [['pc', 'Комп’ютер'], ['parts', 'Компоненти'], ['brand', 'Бренд і мова'], ['material', 'Матеріал'], ['result', 'Перегляд'], ['save', 'Збереження']];
  const at = key => STEPS.findIndex(([k]) => k === key);
  const M = FW.maker;
  let shown = null; // the step a person has opened, null follows the core
  let paint = null;

  const view = () => D['first-run'] || {};
  const put = async (path, body, method = 'POST') => { D['first-run'] = await FW.send('first-run' + path, body, null, method); return view(); };
  const open = key => { shown = key; return FW.refresh(); };
  const next = async (path, body, method) => { await put(path, body, method); shown = null; await FW.refresh(); };

  // ---------- frame ----------
  function frame(key, ...body) {
    const v = view(), now = at(key), reached = v.step === 'result' && v.video?.state === 'ready' ? at('save') : at(v.step), steps = STEPS.map(([k, name], i) => {
      const go = i !== now && (i <= reached || i < now);
      return el('li', { 'data-state': i === now ? 'now' : i < reached || v.step === 'save' && v.saved ? 'done' : 'next', 'aria-current': i === now ? 'step' : null },
        el('span', {}, i < reached && i !== now ? icon('check', 14) : i + 1),
        go ? el('button', { type: 'button', class: 'text-link', onclick: () => open(k) }, name) : name);
    });
    const skip = btn(v.done ? 'Закрити' : 'Пропустити', async () => {
      if (!v.done && !await FW.confirm('Пропустити перше відео?', 'Усе введене збережеться. Повернутися можна через «Створити» → «Відео з мого тексту».', 'Пропустити')) return;
      await put('', { hidden: true }, 'PUT');
      FW.go(v.done ? 'videos' : 'canvas');
    }, null, 'ghost');
    const helpBtn = btn('Допомога', () => {
      const d = FW.drawer('Як це працює');
      d.body.append(el('p', {}, 'Цей майстер створює вертикальне відео прямо на вашому комп’ютері без ключів, каналів і оплати.'),
        el('p', {}, 'Кожен крок автоматично зберігається. Якщо закрити вікно, наступного разу ви продовжите з того самого місця.'),
        el('p', {}, 'Існуючі файли в папці експорту ніколи не перезаписуються.'));
      d.foot.append(primary('Зрозуміло', () => d.close()));
    }, 'help', 'ghost small');
    return { body: box('create first-run', el('header', { class: 'cr-head' }, box('fr-title', el('h2', {}, v.done ? 'Відео з мого тексту' : 'Перше відео'), box('row', helpBtn, skip)),
      el('ol', { class: 'cr-steps fr-steps' }, steps)), body) };
  }
  const intro = (title, text) => box('cr-intro', el('h3', {}, title), text && el('p', {}, text));

  // ---------- 1. this PC ----------
  function pcStep() {
    const setup = D.setup || {}, bad = (setup.pc || []).filter(r => r.level === 'bad'), card = FW.setupKit.computer();
    paint = () => card.paint();
    paint();
    return frame('pc', box('cr-card', intro('Перше відео з вашого тексту', 'Працює на цьому ПК. Публікації й платних запитів не буде.'),
      bad.length > 0 && FW.callout('Програма може працювати повільно або з помилками: ' + bad.map(r => r.title.toLowerCase()).join(', '), 'warn'),
      el('p', { class: 'fr-note' }, 'Ключі, канали й платні сервіси не потрібні. Спершу подивіться, чи вистачає ресурсів.'),
      FW.detail('Технічні деталі', box('setup-page', card)),
      M.foot('', primary('Далі', () => next('', { pc_seen: true }, 'PUT'), 'right'))));
  }

  // ---------- 2. components ----------
  function partsStep() {
    const v = view();
    if (!D.setup?.managed) {
      const ready = v.step !== 'parts';
      return frame('parts', box('cr-card', intro(ready ? 'Усі компоненти на місці' : 'Бракує компонентів', ready ? 'Голос і монтаж працюють на цьому комп’ютері.' : 'Це робоча копія: її програми встановлює розробник.'),
        M.foot('', ready && primary('Далі', () => open('brand'), 'right'))));
    }
    const cards = FW.setupKit.install(), go = primary('Далі', () => next('', {}, 'PUT'), 'right'), foot = M.foot('', go);
    paint = () => {
      cards.forEach(c => c.paint());
      const voice = (D.setup.parts || []).some(p => p.language && p.condition === 'ready');
      FW.off(go, !D.setup.complete || !voice ? 'Спершу встановіть основу й один голос' : '');
      foot.firstElementChild.textContent = go.disabled ? 'Далі можна йти, щойно буде готова основа й один голос' : 'Усе готово';
      foot.dataset.tone = go.disabled ? '' : 'ok';
    };
    paint();
    return frame('parts', box('cr-card', intro('Встановіть компоненти', 'Вони потрібні один раз. Закрити програму можна будь-коли: завантажене збережеться.'), box('setup-page fr-parts', cards), foot));
  }

  // ---------- 3. brand and language ----------
  const langName = id => FW.label(id).split(' · ')[0] + (id === 'en-GB' ? ' (Британія)' : id === 'en-US' ? ' (США)' : '');
  const VOICE = { local: 'Голос читає на цьому комп’ютері', online: 'Голос читає онлайн-служба Microsoft Edge: їй надсилається текст', '': 'Для цієї мови немає голосу' };
  function brandStep() {
    const v = view(), brands = (D.brands || []).filter(b => b.status === 'ACTIVE' && v.voices.some(x => x.language === b.language));
    const voices = v.voices.filter(x => x.voice);
    const wanted = v.language || voices.find(x => x.voice === 'local' && x.language === 'uk-UA')?.language || voices.find(x => x.voice === 'local')?.language || voices[0]?.language;
    const pick = FW.select('brand', [...brands.map(b => [b.id, b.name + ' · ' + langName(b.language)]), ['', 'Новий бренд']], v.brand || (brands.length ? brands[0].id : ''), {});
    const name = FW.input('name', '', { required: true, maxlength: 80, placeholder: 'Наприклад, Моя кухня', autocomplete: 'off' });
    const lang = FW.select('language', voices.map(x => [x.language, langName(x.language)]), wanted, {});
    const note = el('p', { class: 'fr-note', role: 'status' }), fresh = box('stack', FW.field('Назва проєкту', name, 'Наприклад, Моя кухня. У професійному режимі називається брендом'), FW.field('Мова озвучки', lang));
    const sampleAudio = el('audio', { hidden: true });
    const listen = btn('Слухати голос', async () => {
      // The voice this very video will have: of the chosen project, or the usual one of the language of a new project.
      const res = await FW.send('studio/tts-preview', pick.value ? { brand_id: pick.value, saved: true } : { language: lang.value });
      sampleAudio.src = res.audio;
      await sampleAudio.play();
    }, 'play', 'small ghost');
    const sync = () => {
      const own = brands.find(b => b.id === pick.value);
      fresh.hidden = Boolean(own);
      note.textContent = VOICE[own && v.online.includes(own.id) ? 'online' : v.voices.find(x => x.language === (own?.language || lang.value))?.voice || ''];
    };
    pick.addEventListener('change', sync);
    lang.addEventListener('change', sync);
    sync();
    const go = async () => {
      if (!pick.value && !name.value.trim()) { name.focus(); return FW.toast('Напишіть назву бренду', 'bad'); }
      await next('/brand', pick.value ? { brand_id: pick.value } : { name: name.value, language: lang.value });
      FW.load('brands').then(FW.syncBrands).catch(() => {});
    };
    name.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); save.click(); } });
    const save = primary('Далі', go, 'right');
    return frame('brand', box('cr-card cr-form', intro('Для якого проєкту це відео?', 'Проєкт зберігає мову, голос і вигляд ваших відео.'),
      brands.length > 0 && FW.field('Проєкт', pick), fresh, box('row', listen, sampleAudio), note, M.foot('', save)));
  }

  // ---------- 5. watching ----------
  function resultStep() {
    const v = view(), film = v.video;
    const edit = () => btn('Змінити текст', () => open('material'), 'edit');
    if (!film) return FW.firstRunMaterial.step();
    const id = v.variant, again = primary('Повторити', make, 'refresh');
    if (film.state === 'working') {
      const stop = btn('Зупинити', () => FW.stopRun(), 'pause', '', { why: !FW.run?.can_stop && 'Цей крок не можна перервати. Зачекайте, доки він закінчиться' });
      return frame('result', M.working('Робимо відео', [['voice', 'Озвучуємо текст'], ['render', 'Монтуємо відео'], ['qc', 'Перевіряємо якість']], 'Зазвичай це одна-дві хвилини. Вікно можна закрити: програма продовжить із готової частини.', stop));
    }
    if (film.state === 'failed') {
      return frame('result', box('cr-card', FW.uxErrorCard ? FW.uxErrorCard(film.reason, { language: v.language, title: 'Відео не вийшло', onRetry: make, extraActions: [edit()] })
        : M.message('alert', 'Відео не вийшло', FW.connections.reason(film.reason), again, FW.connections.fixButton(film.reason, ''), edit())));
    }
    if (film.state !== 'ready') return frame('result', M.message('pause', 'Роботу зупинено', 'Готові частини збережено. Можна продовжити з того самого місця.', primary('Продовжити', make, 'play'), edit()));
    const row = { ...(D.variants || []).find(x => x.id === id), id, has_video: true };
    const openReview = btn('Текст і хвиля', async () => {
      const d = FW.drawer('Перегляд відео', 'wide vr-drawer');
      let cleanup = null;
      d.cleanup(() => cleanup?.());
      const draw = () => FW.readDrawer(d, () => FW.videoReview(row, {
        hostCleanup: fn => { cleanup = fn; }, onReload: () => { cleanup?.(); return draw(); },
        onAnother: () => { d.close(); put('', { restart: true }, 'PUT').then(() => { shown = null; FW.refresh(); }); }
      }));
      await draw();
    }, 'script', 'small');
    const player = M.player(row), size = el('small', { class: 'muted' });
    player.addEventListener('loadedmetadata', e => { size.textContent = 'Кадр ' + FW.frameSize(e.target); }, true);
    return frame('result', box('cr-split', box('cr-card cr-form', intro('Подивіться своє відео', [film.sec && num(Math.round(film.sec)) + ' с', FW.sys.bytes(film.bytes)].filter(Boolean).join(' · ')), size,
      el('p', {}, 'Якщо щось не так, змініть текст або кліпи: відео зробиться знову, другого не з’явиться.'),
      M.foot('', edit(), openReview, primary('Далі: зберегти', () => open('save'), 'right'))), player));
  }
  async function make() {
    await put('/make', {});
    shown = 'result';
    FW.track(await FW.get('run'));
    await FW.refresh();
  }

  // ---------- 6. saving ----------
  function saveStep() {
    const v = view(), saved = v.saved && v.saved_of === v.variant;
    const folder = btn('Змінити папку', async () => { await put('/folder', {}); shown = 'save'; await FW.refresh(); }, 'folder');
    const store = async () => { await put('/save', {}); shown = 'save'; FW.toast('Відео збережено'); await FW.refresh(); };
    if (!saved) {
      return frame('save', box('cr-card', intro('Куди зберегти відео?', 'Програма покладе туди MP4, субтитри, обкладинку й підпис. Наявні файли вона не замінює.'),
        FW.lines(FW.line('folder', 'Папка', v.target || 'Не вибрано', folder)), M.foot('', btn('Назад до перегляду', () => open('result')), primary('Зберегти MP4', store, 'download'))));
    }
    const FILE_LABELS = { written: 'записано', existing: 'вже є', preserved_user_file: 'залишено файл користувача', missing_source: 'відсутнє джерело', failed: 'не вдалося записати' };
    const savedFiles = Array.isArray(v.saved_files) ? v.saved_files : [];
    const hasFailedSidecar = savedFiles.some(f => f.status === 'failed');
    const more = async () => { await put('', { restart: true }, 'PUT'); shown = null; await FW.refresh(); };
    return frame('save', box('cr-card', intro('Відео збережено', 'Відкрийте його у звичайному програвачі або надішліть, куди потрібно.'),
      FW.lines(FW.line('good', v.saved.split(/[\\/]/).pop(), v.saved, folder),
        ...savedFiles.map(f => FW.line(f.status === 'failed' ? 'alert' : 'check', f.name || f.ext, [FILE_LABELS[f.status] || f.status, f.detail].filter(Boolean).join(' · ')))),
      M.foot('', btn(hasFailedSidecar ? 'Дозберегти файли' : 'Зберегти ще раз', store, 'download', 'ghost'), btn('Ще одне відео', more, 'bolt'), primary('Показати в папці', () => FW.send('first-run/show', {}), 'folder'))),
    box('cr-card', intro('Що ще вміє програма', 'Це не обов’язково і нічого не змінить у вашому відео.'), FW.lines(
      FW.line('script', 'Писати тексти й шукати кадри', 'Потрібна модель тексту: безкоштовна на цьому ПК або хмарна', btn('Підключення', () => FW.openSystemTab('integrations', 'llm'), null, 'small')),
      FW.absent('camoufox') ? FW.line('send', 'Готувати дописи за розкладом', 'Програма складе відео й підпис у папку, а в канал ви завантажите їх самі', btn('Відкрити відео', () => FW.go('videos/' + v.variant), null, 'small'))
        : FW.line('send', 'Публікувати за розкладом', 'Додайте канал і схваліть відео', btn('Відкрити відео', () => FW.go('videos/' + v.variant), null, 'small')))));
  }

  const PAGES = { pc: pcStep, parts: partsStep, brand: brandStep, material: () => FW.firstRunMaterial.step(), result: resultStep, save: saveStep };
  FW.firstRunKit = { frame, intro, put, open, make, view, stay: () => { shown = 'material'; } };

  FW.firstRunPage = async () => {
    paint = null;
    await Promise.all([FW.load('first-run setup brands variants'), FW.load('run').then(() => { FW.run ||= D.run; }).catch(() => {})]);
    const v = view();
    if (v.hidden) FW.send('first-run', { hidden: false }, null, 'PUT').catch(() => {});
    // An opened step that is not reachable any more gives way to the real one.
    const key = shown && at(shown) <= Math.max(at(v.step), shown === 'save' && v.video?.state === 'ready' ? at('save') : 0) ? shown : v.step;
    if (key === 'parts' || key === 'pc') FW.setupKit.follow();
    return PAGES[key]();
  };
  FW.on('health', () => paint?.());
  FW.stopRun = async () => {
    await FW.send('run/stop', {}, 'Зупиняємо, зроблене збережеться');
    await FW.refresh();
  };

  // An installed copy without a video opens here. Somebody who has begun comes back to the same step.
  FW.firstRunOpens = v => !v.hidden && !v.done && (v.started || !(D.brands || []).length);
})();
