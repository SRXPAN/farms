'use strict';
// How one scene is shown: the view, the emotion, the place and the size of the host, its prop and the data of
// a scheme. The picture on the left is one real frame from the renderer. The text and the voice stay.
(() => {
  const { el, box, icon } = FW;
  const PATH = 'studio/stage';
  const TYPES = [['shot', 'Лише кадр', 'Кадр на весь екран'], ['corner', 'Кадр і ведучий', 'Ведучий у куті'], ['host', 'Ведучий', 'На весь екран'],
    ['scheme', 'Схема', 'Дані та ведучий'], ['reaction', 'Реакція', 'Ведучий крупно'], ['dialogue', 'Діалог', 'Два персонажі']];
  const EMOTIONS = { neutral: 'Спокій', curious: 'Цікавість', shock: 'Подив', humor: 'Жарт', thinking: 'Роздум', serious: 'Серйозність',
    anger: 'Злість', suspicion: 'Підозра', delight: 'Захват', sadness: 'Сум' };
  const POSES = { idle: 'Стоїть', wave: 'Махає', point: 'Показує', cheer: 'Радіє', think: 'Думає', shrug: 'Знизує плечима', hold: 'Тримає' };
  const MOTION = { full: '', basic: 'У цього персонажа мало поз: частину емоцій він покаже лише обличчям',
    flat: 'Це одне зображення: воно рухається цілим, без міміки, жестів і рота' };
  const nameOf = type => (TYPES.find(([id]) => id === type) || [])[1] || 'Лише кадр';

  FW.stageLine = show => [nameOf(show?.type), show?.type === 'scheme' && FW.GRAPHICS[show.graphic?.kind], EMOTIONS[show?.emotion]].filter(Boolean).join(' · ');

  // The zones are the same as on the monitor of the montage.
  const zones = () => {
    const safe = box('sm-safe', ['top', 'bottom', 'right'].map(z => el('i', { class: 'sm-zone ' + z })),
      box('sm-social', ['heart', 'comment', 'share'].map(name => icon(name, 22))), box('sm-caption', el('i'), el('i')));
    safe.hidden = true;
    return safe;
  };

  FW.stageEditor = ({ variant, scene, changed }) => {
    const K = FW.studioKit, d = FW.drawer('Вигляд сцени ' + scene, 'sg-editor');
    let view = null, row = null, show = null, base = '', timer = 0, ticket = 0, drawing = false;
    const image = el('img', { alt: 'Справжній кадр сцени', hidden: true }), wait = el('span', { class: 'sg-wait', role: 'status' }, 'Малюємо кадр…');
    const safe = zones(), phone = box('sm-phone', image, wait, safe), note = box('sg-note'), form = box('stack'), problem = box('sg-problem');
    note.setAttribute('aria-live', 'polite');
    problem.setAttribute('role', 'alert');
    const dirty = () => Boolean(show) && JSON.stringify(show) !== base;

    // One frame at a time: a change made meanwhile is drawn right after it.
    async function paint() {
      if (drawing || !show || !d.dialog.open) return;
      const mine = ticket;
      drawing = true;
      wait.hidden = false;
      try {
        const f = await FW.send(PATH + '/frame', { variant_id: variant, scene, show });
        if (mine === ticket) {
          image.src = f.image;
          image.hidden = false;
          const texts = [f.problem, f.fallback, show.type !== 'shot' && f.host && MOTION[f.motion]].filter(Boolean);
          note.replaceChildren(...texts.map((t, n) => K.note(t, t === f.problem || t === f.fallback ? 'warn' : '')));
        }
      } catch (e) {
        if (mine === ticket) {
          image.hidden = true;
          note.replaceChildren(K.note(FW.errorText(e), 'bad'));
        }
      }
      drawing = false;
      wait.hidden = mine === ticket;
      if (mine !== ticket) later(0);
    }
    const later = (ms = 500) => { clearTimeout(timer); timer = setTimeout(paint, ms); };
    const touched = () => { ticket++; FW.off(save, dirty() ? '' : 'Змін немає'); later(); };
    const set = (values, redraw) => {
      Object.assign(show, values);
      if (redraw) draw();
      touched();
    };

    function choose(type) {
      if (type === 'scheme') show.graphic ||= structuredClone(row.offer) || { kind: 'title', text: '' };
      if (type === 'dialogue') show.turns ||= structuredClone(row.turns) || [];
      show.type = type;
      draw();
      form.querySelector('input[value="' + type + '"]')?.focus();
      touched();
    }
    // Drawings of the library: a gesture brings its own pose, a look belongs to the emotion.
    const PICKS = [['pose', 'Жест із набору'], ['expression', 'Вираз із набору'], ['outfit', 'Одяг на все відео']];
    const layerOf = role => (view.layers || []).find(f => f.role === role && show.layers?.includes(f.name));
    const pickLayer = (role, name) => {
      const f = view.layers.find(l => l.name === name), rest = (show.layers || []).filter(n => n !== layerOf(role)?.name);
      set({ layers: f ? [...rest, f.name] : rest, ...(role === 'pose' && f ? { pose: f.poses[0], prop: f.poses[0] === 'hold' ? show.prop : '' } : {}),
        ...(role === 'expression' && f ? { emotion: f.tags[0] } : {}) }, true);
    };
    const wardrobe = () => PICKS.map(([role, label]) => {
      const list = (view.layers || []).filter(f => f.role === role);
      return list.length > 0 && FW.field(label, FW.select(null, [['', 'Автоматично'], ...list.map(f => [f.name, [f.name.slice(0, -4).replaceAll('_', ' '), POSES[f.poses?.length === 1 && f.poses[0]] || EMOTIONS[f.tags?.[0]]].filter(Boolean).join(' · ')])],
        layerOf(role)?.name || '', { 'data-key': 'layer-' + role, onchange: e => pickLayer(role, e.target.value) }));
    }).filter(Boolean);
    const dialogue = () => K.group('Хто говорить', show.turns.length < 2 ? K.note('Для діалогу потрібно щонайменше два речення', 'warn')
      : el('ol', { class: 'sg-turns' }, show.turns.map((t, n) => el('li', {}, el('p', {}, t.text),
        K.segmented('Хто каже репліку ' + (n + 1), [['a', view.host || 'Ведучий'], ['b', 'Гість']], t.who, v => { t.who = v; touched(); })))),
    K.segmented('Гість', [['', 'Інший персонаж'], ['twin', 'Такий самий, іншого кольору']], show.guest || '', v => set({ guest: v })),
    view.talks ? K.note('Гість говорить іншим голосом') : K.note('Для мови бренду немає другого голосу, тому відео чекатиме, доки ви не повернете монолог', 'warn'));

    function draw() {
      const host = show.type !== 'shot', off = host && !view.host, corner = show.type === 'corner';
      const cards = K.choices('Вигляд', TYPES.map(([value, title, text]) => ({ value, title, note: text, why: !view.host && !['shot', 'scheme'].includes(value) && value !== show.type && 'Спершу увімкніть ведучого в студії «Монтаж»' })),
        show.type, choose, { columns: 3 });
      const facts = Object.values(row.facts || {});
      form.replaceChildren(...[
        el('p', { class: 'fr-words' }, row.text), facts.length > 0 && K.group('Докази сцени', facts.map(f => K.note(f))),
        K.group('Вигляд', cards), off && K.note('Маскота вимкнено. Увімкніть його в налаштуваннях монтажу', show.type === 'scheme' ? '' : 'bad'),
        show.type === 'scheme' && K.group('Дані схеми', FW.stageGraphic(show.graphic, touched)), show.type === 'dialogue' && dialogue(),
        host && !off && K.group('Ведучий', box('fields',
          FW.field('Емоція', FW.select(null, Object.entries(EMOTIONS), show.emotion, { 'data-key': 'emotion', onchange: e => set({ emotion: e.target.value }) })),
          FW.field('Поза', FW.select(null, [['', 'За емоцією'], ...Object.entries(POSES)], show.pose || '', { 'data-key': 'pose', onchange: e => set({ pose: e.target.value }) })), wardrobe()),
        show.type !== 'dialogue' && K.segmented('Місце ведучого', [['', corner ? 'Як у бренду' : 'Авто'], ['left', 'Ліворуч'], ['right', 'Праворуч']], show.side || '', v => set({ side: v })),
        corner && K.toggle('Свій розмір', Boolean(show.size_pct), on => set({ size_pct: on ? view.size_pct : 0 }, true)),
        corner && show.size_pct > 0 && K.slider({ label: 'Розмір', value: show.size_pct, min: 20, max: 45, format: v => v + '%', onInput: v => set({ size_pct: v }) }),
        K.segmented('Предмет у руці', [['', 'Без предмета'], ['card', 'Картка'], ['lens', 'Лупа']], show.prop || '', v => set({ prop: v })),
        ['corner', 'scheme'].includes(show.type) && K.toggle('Без ведучого не показувати', Boolean(show.must), on => set({ must: on })),
        ['corner', 'scheme'].includes(show.type) && K.note('Якщо ведучий зникне або закриє важливе, відео повернеться до вас'))
      ].flat().filter(Boolean));
    }
    const save = FW.btn('Зберегти', async () => {
      problem.replaceChildren();
      try {
        await FW.send(PATH, { variant_id: variant, revision: view.revision, scene, show }, 'Вигляд сцени змінено. Текст і озвучка лишилися', 'PUT');
      } catch (e) {
        problem.replaceChildren(FW.callout(FW.errorText(e), 'bad'));
        const fresh = await FW.get(PATH + '?variant=' + encodeURIComponent(variant)).catch(() => null);
        if (fresh) view = fresh; // the draft of the author stays, the next save meets the fresh video
        return;
      }
      d.close();
      await changed?.();
    }, null, 'primary');
    save.disabled = true;
    d.cleanup(() => clearTimeout(timer));
    d.body.append(K.note('Завантаження…'));
    d.foot.replaceChildren(FW.btn('Скасувати', d.close), save);
    FW.get(PATH + '?variant=' + encodeURIComponent(variant)).then(v => {
      if (!d.dialog.open) return;
      view = v;
      row = v.scenes[scene - 1];
      show = structuredClone(row.show);
      base = JSON.stringify(show);
      draw();
      d.body.replaceChildren(box('sg-body', box('sg-preview', phone,
        K.segmented('Безпечна зона', [['', 'Без сітки'], ['tiktok', 'TikTok'], ['shorts', 'Shorts']], '', z => { safe.hidden = !z; safe.className = 'sm-safe ' + z; }), note), box('stack', problem,
        !v.revision && FW.callout('Відео вже заплановане або монтується, вигляд змінити не можна', 'warn'), form)));
      if (!v.revision) form.inert = true;
      paint();
    }).catch(e => d.body.replaceChildren(FW.callout(FW.errorText(e), 'bad')));
  };

  // The scenes of a video in the montage studio. The list also holds a video that is not rendered yet.
  FW.stageScenes = ctx => {
    const K = FW.studioKit, brand = ctx.node?.brand_id || '', host = box('stack sg-scenes');
    if (!brand) return host;
    let alive = true;
    ctx.cleanup(() => { alive = false; });
    const load = async () => {
      const { videos } = await FW.get(PATH + '/videos?brand=' + encodeURIComponent(brand));
      if (!alive) return;
      const pick = videos.find(v => v.id === ctx.stagePick) || videos.find(v => v.id === ctx.data.last?.variant_id) || videos[0];
      if (!pick) return host.replaceChildren(K.note(FW.run?.running ? 'Програма зараз працює. Вигляд сцен можна змінити після завершення' : 'Вигляд сцен можна змінити у відео зі сценарієм за жанром, доки його не заплановано'));
      const view = await FW.get(PATH + '?variant=' + encodeURIComponent(pick.id));
      if (!alive) return;
      const run = async () => {
        await FW.send('studio/script/approve', { variant_id: pick.id, revision: view.revision }, 'Монтаж запущено. Озвучка не повторюється, якщо текст той самий');
        await load();
      };
      const running = Boolean(FW.run?.running), choice = videos.length > 1 && FW.select(null, videos.map(v => [v.id, v.title || 'Без назви']), pick.id, { 'aria-label': 'Яке відео змінити',
        onchange: e => { ctx.stagePick = e.target.value; load().catch(fail); } });
      host.replaceChildren(...[choice || el('strong', { class: 'ellipsis', title: pick.title }, pick.title || 'Без назви'),
        el('ol', { class: 'fr-list' }, view.scenes.map(s => el('li', {}, el('button', { type: 'button', class: 'fr-scene', title: 'Змінити вигляд сцени', 'data-stage-scene': s.scene,
          onclick: () => FW.stageEditor({ variant: pick.id, scene: s.scene, changed: load }) }, el('strong', {}, s.scene),
        box('fr-text', el('span', { class: 'ellipsis', title: s.text }, s.text), el('small', {}, FW.stageLine(s.show))))))),
        pick.held && box('u2-actions', FW.btn('Змонтувати', run, 'film', 'tonal', { why: running ? FW.whyBusy() : !view.revision && 'Цей ролик уже не можна перемонтувати',
          title: 'Повторити графіку, монтаж і перевірку' }))].filter(Boolean));
    };
    const fail = e => { if (alive) host.replaceChildren(K.note(FW.errorText(e), 'bad')); };
    ctx.cleanup(FW.on('run', r => { if (!r.running) load().catch(fail); }));
    host.append(K.note('Завантаження…'));
    load().catch(fail);
    return host;
  };
})();
