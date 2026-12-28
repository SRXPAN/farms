'use strict';
(() => {
  const { el, row, small, stack, field, fields, btn } = FW;
  const metrics = { views: 'Перегляди', retention: 'Утримання, в. п.', subscribers: 'Приріст підписників' };
  const labels = { A: 'твердження', B: 'запитання' };
  const rules = 'A — твердження з крапкою. B — запитання зі знаком питання. Перевіряємо текст вступу за кінцевим знаком.';
  const method = 'Порівнюємо середню різницю B − A у парах. Вищий результат кращий. Завершення у вказаний день без дострокового вибору переможця.';

  function create(base, goal, jobs, done) {
    const d = FW.drawer('Новий експеримент');
    const g = goal.goal;
    const checks = jobs.map(o => {
      const ch = goal.channels.find(c => c.id === o.account);
      return FW.check('story', [o.topic, ch?.handle, o.key.slice(0, 10), o.preset].join(' · '), false);
    });
    const quota = Math.floor(goal.effective_daily * Math.min(g.days, 7) * g.experiment_pct / 100);
    const count = el('strong', {}, 'Вибрано 0');
    const picked = () => jobs.filter((_, i) => checks[i].querySelector('input').checked).map(o => o.id);
    for (const c of checks) c.addEventListener('change', () => { count.textContent = 'Вибрано ' + picked().length; });
    FW.form(d, 'Зафіксувати й розподілити', async v => {
      await FW.send(base + 'trials', { hypothesis: v.hypothesis, metric: g.metric, minimum: Number(v.minimum),
        per_arm: Number(v.per_arm), deadline: v.deadline, hours: Number(v.hours), orders: picked() }, 'Групи зафіксовано');
      return { refresh: false, afterClose: done };
    }, el('strong', {}, 'Форма вступу'), small(rules),
    field('Гіпотеза', FW.area('hypothesis', '', 3, { required: true, maxlength: 500 })),
    fields(field('Мінімальний приріст · ' + metrics[g.metric], FW.number('minimum', '', 0.0001, g.metric === 'retention' ? 100 : undefined, { step: 'any' })),
      field('Сюжетів на групу', FW.number('per_arm', '', 1, 3500))),
    fields(field('Вік відео', FW.select('hours', [['24', '24 год'], ['72', '72 год'], ['168', '7 діб']], '24')),
      field('Дата завершення', FW.input('deadline', '', { required: true, type: 'date' }))),
    small(method + ' Часовий пояс · ' + g.timezone + '.'),
    small('Розмір вибірки задає автор. Наявність місць не гарантує статистичної точності.'),
    count, small('Ліміт за метою · ' + quota + ' місць (' + g.experiment_pct + '%). Попередні тести теж займають ліміт.'),
    small('Вибирайте парами для одного каналу, жанру, рубрики й тривалості. Кожен сюжет можна призначити один раз.'),
    ...checks);
  }

  FW.producerTrials = async (path, refresh) => {
    const base = path.replace(/plan$/, '');
    const [trials, plan, goal] = await Promise.all([FW.get(base + 'trials'), FW.get(path), FW.get(base + 'goal')]);
    const d = FW.drawer('Експерименти A/B');
    const jobs = plan.orders.filter(o => !o.trial_arm && o.state === 'queued' && o.goal_revision === goal.revision);
    const names = new Map(plan.orders.map(o => [o.id, o.topic]));
    if (!goal.goal.experiment_pct || !goal.effective_daily) d.body.append(small('У налаштуваннях мети увімкніть доступні канали й задайте частку експериментів до схвалення тем.'));
    else if (jobs.length < 2) d.body.append(small('Потрібні щонайменше два схвалені сюжети в черзі без призначеного тесту.'));
    else d.foot.append(btn('Новий експеримент', () => create(base, goal, jobs, async () => {
      d.close();
      await refresh();
      await FW.producerTrials(path, refresh);
    }), null, 'primary'));
    if (!trials.length) d.body.append(small('Експериментів поки немає. Розподіліть сюжети перед записом сценаріїв.'));
    for (const t of trials) {
      const p = t.protocol;
      const card = stack(el('strong', {}, p.hypothesis), small(rules),
        small(metrics[p.metric] + ' · приріст від ' + p.minimum + ' · ' + p.hours + ' год'),
        small('До ' + p.deadline + ' · ' + p.timezone + ' · по ' + p.per_arm + ' на групу'), small(method));
      for (const arm of ['A', 'B']) {
        card.append(el('strong', {}, arm + ' · ' + labels[arm]),
          small('Втрати ' + t.losses[arm] + ' · Відхилення ' + t.deviations[arm]));
        for (const m of t.members.filter(v => v.arm === arm)) {
          card.append(stack(el('span', {}, 'Пара ' + m.pair + ' · ' + (names.get(m.order) || m.order)),
            small([m.day, m.genre, goal.channels.find(c => c.id === m.account)?.handle || m.account].filter(Boolean).join(' · ')),
            small(m.publication ? 'Знімок · ' + (labels[m.actual] || 'невідомо') + ' · ' + m.hook : 'Знімка публікації ще немає'),
            (m.loss || m.deviation) && small([m.loss, m.deviation].filter(Boolean).join(' · '))));
        }
      }
      card.append(row(btn('Оцінити результат', () => FW.producerEffect(base, t.id), null, 'small')));
      d.body.append(card);
    }
  };
})();
