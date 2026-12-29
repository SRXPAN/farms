'use strict';
// The form «Нове відео»: what the video is about, how it is made and one button that starts it.
(() => {
  const { el, box, icon, data: D } = FW;
  const MAX = 10;
  const MODES = [
    ['steps', 'З перевіркою кроків', 'Спершу лише текст, без пошуку кадрів. Ти читаєш його, схвалюєш і обираєш голос перед монтажем'],
    ['auto', 'Показати готове', 'Програма сама напише й перевірить текст, знайде кадри та змонтує. Відео відкриється для перегляду. Публікація вмикається окремо, у розкладі']
  ];

  const modeCards = () => el('div', { class: 'ns-cards video-modes', role: 'radiogroup', 'aria-label': 'Як робити відео' }, MODES.map(([value, title, note]) =>
    el('label', { class: 'ns-card' }, el('input', { type: 'radio', name: 'mode', value, checked: value === 'steps', 'aria-label': title }), el('strong', {}, title), el('small', {}, note))));

  function stepper(onChange) {
    let n = 1;
    const shown = el('output', { 'aria-live': 'polite' }, '1');
    const step = (title, glyph, by) => el('button', { type: 'button', title, 'aria-label': title, onclick: () => {
      n = Math.max(1, Math.min(MAX, n + by));
      sync();
      onChange(n);
    } }, icon(glyph, 16));
    const less = step('Менше відео', 'minus', -1), more = step('Більше відео', 'plus', 1);
    const sync = () => {
      shown.textContent = String(n);
      FW.off(less, n === 1 && 'Найменше одне відео');
      FW.off(more, n === MAX && 'За один раз не більше ' + MAX);
    };
    sync();
    return { node: el('div', { class: 'stepper', role: 'group' }, less, shown, more), get value() { return n; } };
  }

  FW.videoForm = () => FW.withBrand(async () => {
    await FW.load('topics');
    const options = brand => (D.topics?.topics || []).filter(t => t.brand_id === brand?.id).map(t => ({ id: t.id, label: t.query, topic: t,
      note: t.shots_clean == null ? null : t.shots_clean ? FW.count(t.shots_clean, 'готовий кадр', 'готові кадри', 'готових кадрів') : 'кадрів ще немає' }));
    const d = FW.drawer('Нове відео');
    let offered = '', research;

    const brand = FW.brandField({ fixed: true, onChange: async next => {
      fill(next);
      // A brand made right here has no topics on screen yet, another one may have got them meanwhile.
      await FW.load('topics').catch(() => {});
      if (d.dialog.open && brand.id === next?.id && topic.input.value === offered) fill(next);
    } });
    const topic = FW.combobox({ name: 'topic', label: 'Теми бренду', required: true, maxlength: 120, placeholder: 'Напр. GTA 6', empty: 'Тем ще немає. Напишіть назву першої.',
      create: text => `+ Створити нову тему «${text}»`, onChange: () => sync() });
    const topicField = FW.field('Тема', topic.node);
    topicField.querySelector('label').htmlFor = topic.input.id;
    const genre = FW.genreField('Жанр');
    const format = FW.select('duration_preset', FW.lengthOptions(''), '');
    const show = FW.showField();
    const count = stepper(() => sync());
    const countField = FW.field('Кількість', count.node);
    count.node.setAttribute('aria-labelledby', (countField.querySelector('label').id = count.node.id + '-name'));
    const problem = box('video-problem'), busy = box('video-problem');
    problem.setAttribute('role', 'alert');

    function sync() {
      research?.reset();
      const own = topic.picked?.topic.target_duration_preset, preset = own || brand.brand?.target_duration_preset;
      const text = (own ? 'Як у темі' : 'Як у бренду') + (preset ? ' · ' + FW.label(preset) : '');
      if (format.options[0].textContent !== text) format.options[0].textContent = text;
      const start = d.foot.querySelector('.primary');
      if (start) start.textContent = count.value > 1 ? `Запустити (${count.value})` : 'Запустити';
    }
    function fill(next) {
      const list = options(next);
      offered = list[0]?.label || '';
      topic.set(list, offered);
      sync();
    }

    const angle = FW.area('story_angle', '', 2, { maxlength: 600,
      placeholder: 'Необов\'язково: конкретний факт, кут або ідея, напр. «3 секретні механіки поліції». Якщо порожньо — ШІ обере сюжет сам' });
    research = FW.researchPanel(() => ({ brand_id: brand.id, story_angle: angle.value,
      ...(topic.picked ? { topic_id: topic.picked.id } : { topic_query: topic.input.value.trim() }) }));
    let sent = false;
    FW.form(d, 'Запустити', async v => {
      const known = topic.picked, order = { brand_id: brand.id, story_angle: v.story_angle, mode: v.mode, count: count.value, duration_preset: v.duration_preset, genre: genre.select.value, show_style: show.select.value };
      Object.assign(order, known ? { topic_id: known.id } : { topic_query: v.topic });
      problem.replaceChildren();
      sent = true;
      try {
        if (!await research.verify(false)) {
          research.node.scrollIntoView({ block: 'nearest' });
          return false;
        }
        const reply = await FW.orderVideo(order);
        if (v.mode === 'steps') return { refresh: false, afterClose: () => FW.go('videos/' + reply.topic.id) };
        return {};
      } catch (error) {
        // Everything typed stays in the form next to the reason.
        problem.replaceChildren(FW.callout(FW.errorText(error), 'bad'));
        problem.scrollIntoView({ block: 'nearest' });
        return false;
      } finally { sent = false; }
    },
    busy, brand.node, topicField,
    FW.field('Про що саме це відео', angle), research.node,
    modeCards(), genre.node, show.node, box('video-row', countField, FW.field('Тривалість', format)), problem);

    const start = d.foot.querySelector('.primary');
    const free = () => {
      if (sent) return;
      const running = Boolean(FW.run?.running);
      busy.replaceChildren(...(running ? [FW.callout('Програма зараз працює: ' + FW.job(FW.run) + '. Наступне відео можна запустити, щойно вона закінчить.', 'warn', 'info')] : []));
      FW.off(start, FW.whyBusy());
    };
    d.cleanup(FW.on('run', free));
    d.cleanup(topic.close);
    fill(brand.brand);
    free();
  });
})();
