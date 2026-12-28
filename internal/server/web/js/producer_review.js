'use strict';
(() => {
  const { el, box, btn, small, stack, field, fields } = FW;
  const title = g => [g.handle, FW.label(g.platform), g.genre ? FW.genreName(g.genre) : 'Без жанру'].join(' · ');
  const metricNames = { views: 'Перегляди', retention: 'Частка перегляду', subscribers: 'Приріст підписників' };
  const styles = { shots: 'Відеоряд', mixed: 'Змішана подача', host: 'Ведучий' };
  const display = (m, n) => n == null ? '—' : m === 'retention' ? FW.num(n / 100) + ' %' : FW.num(n);
  const moment = date => new Date(date).toLocaleString('uk-UA', { timeZone: 'UTC', dateStyle: 'short', timeStyle: 'short' });
  const date = ts => new Date(ts).toLocaleDateString('uk-UA', { timeZone: 'UTC', month: 'short', day: 'numeric' });
  const safeLink = (url, name) => /^https?:\/\//i.test(url) && FW.link(url, name);

  function evidence(data, group) {
    const d = FW.drawer('Публікації · ' + group.handle);
    d.body.append(el('strong', {}, title(group)), small(metricNames[data.metric] + ' · ' + data.hours + ' год · час UTC'));
    group.weeks.forEach((week, i) => {
      d.body.append(el('strong', {}, moment(data.ends[i]) + ' – ' + moment(data.ends[i + 1])));
      if (!week.posts?.length) d.body.append(small('Публікацій немає'));
      for (const p of week.posts || []) {
        const name = p.title || 'Відео від ' + moment(p.posted);
        const value = p.value == null ? 'Немає виміру' : display(data.metric, p.value);
        d.body.append(box('stack-tight', safeLink(p.url, name) || el('span', {}, name),
          small([styles[p.style], 'Вихід ' + moment(p.posted), p.observed && 'Вимір ' + moment(p.observed)].filter(Boolean).join(' · ')),
          el('strong', {}, value)));
      }
    });
  }

  function render(data) {
    const pending = data.waiting ? ' · очікуємо на виміри для ' + data.waiting + ' відео' : '';
    const content = stack(small('Зріз ' + moment(data.at) + ' UTC' + pending));
    if (!data.groups.length) {
      content.append(el('p', {}, data.waiting ? 'Перші відео ще не досягли кінця вікна вимірювання.' :
        'Для першої вибірки опублікуйте відкрите відео, зберіть показники потрібного віку й дочекайтеся завершення вікна вимірювання.'));
      return content;
    }
    const headings = data.ends.slice(1).map((end, i) => (i === 0 ? 'База · ' : '') + date(data.ends[i]) + ' – ' + date(end));
    content.append(FW.table(['Канал і жанр', ...headings, 'Джерела'], data.groups.map(g => [
      title(g), ...g.weeks.map(w => box('stack-tight', el('strong', {}, display(data.metric, w.median)),
        small(w.n + ' вим. · ' + w.missing + ' проп.'))),
      btn('Публікації', () => evidence(data, g), null, 'small')
    ])));
    content.append(small('Медіани за три тижні. Під кожною вказано кількість вимірів і пропусків. Окремі канали не об’єднуються.'));
    const signals = data.groups.filter(g => g.decline || g.repeated);
    for (const g of signals) {
      const observed = [g.decline && 'медіана падала два тижні поспіль', g.repeated && 'переважає одна подача'].filter(Boolean).join(', ');
      content.append(box('stack-tight', el('strong', {}, title(g)), el('span', {}, 'Спостереження · ' + observed),
        g.decline && g.repeated && small('Гіпотеза · варто перевірити іншу подачу. Причина спаду ще невідома.')));
    }
    content.append(FW.detail('Як читати сигнали', small('Потрібні принаймні три виміри щотижня без пропусків. Для спаду медіана має знизитися двічі щонайменше на 15 %. Для повторюваності одна подача займає від 75 % кожного тижня. Це спостереження. Результати запланованих експериментів тут відсутні.')));
    return content;
  }

  async function memory(base) {
    const path = base + 'memory';
    const rows = await FW.get(path);
    const d = FW.drawer('Пам’ять бренду');
    if (!rows.length) {
      d.body.append(FW.empty('Створіть першу тему бренду, щоб записати рубрику та наступний випуск.'));
      return;
    }
    const edit = note => {
      const panel = FW.drawer('Нотатки · ' + note.query);
      FW.form(panel, 'Зберегти нотатки', async v => {
        await FW.send(path, { topic_id: note.topic_id, revision: note.revision, rubric: v.rubric,
          series: v.series, promise: v.promise, rejected: v.rejected.split('\n').map(s => s.trim()).filter(Boolean) },
        'Нотатки збережено', 'PUT');
        return { refresh: false, afterClose: async () => { d.close(); await memory(base); } };
      },
      field('Рубрика', FW.input('rubric', note.rubric, { maxlength: 80 })),
      field('Серія', FW.input('series', note.series, { maxlength: 80 })),
      small('Одна назва серії об’єднує історію ракурсів цих тем у межах бренду.'),
      field('Що обіцяли глядачам', FW.area('promise', note.promise, 3, { maxlength: 300 })),
      small('Очистіть поле, коли виконаєте обіцянку.'),
      field('Відхилені ракурси', FW.area('rejected', note.rejected.join('\n'), 4)),
      small('До 30 ракурсів по одному на рядок. Сценарист перевіряє їх для всієї серії.'));
    };
    for (const n of rows) {
      d.body.append(stack(el('strong', {}, n.query), small([n.rubric, n.series].filter(Boolean).join(' · ') || 'Поза серією'),
        n.last && box('stack-tight', small('Останній випуск · ' + date(n.last_at)), safeLink(n.last_url, n.last) || el('span', {}, n.last)),
        n.promise && el('span', {}, 'Обіцянка · ' + n.promise),
        n.rejected.length > 0 && small('Відхилено · ' + n.rejected.length),
        FW.row(btn('Редагувати нотатки', () => edit(n), null, 'small'))));
    }
  }

  FW.producerReview = async brand => {
    const base = 'brands/' + encodeURIComponent(brand) + '/producer-';
    const view = await FW.get(base + 'goal');
    const chosen = view.goal.channels || [];
    const account = FW.select(null, [['', 'Усі канали окремо'], ...view.channels.map(c => [c.id, c.handle + ' · ' + FW.label(c.platform)])],
      chosen.length === 1 ? chosen[0] : '');
    const metric = FW.select(null, Object.entries(metricNames), view.goal.metric);
    const cutoff = FW.input(null, '', { type: 'date', max: new Date().toISOString().slice(0, 10) });
    const body = box('pg-stack');
    let seq = 0, hours = 24;
    async function update() {
      const token = ++seq;
      const params = new URLSearchParams({ hours, account: account.value, metric: metric.value });
      if (cutoff.value) params.set('at', new Date(Math.min(Date.now(), Date.parse(cutoff.value + 'T23:59:59.999Z'))).toISOString());
      body.replaceChildren(FW.skeleton());
      try {
        const data = await FW.get(base + 'review?' + params);
        if (token === seq) body.replaceChildren(render(data));
      } catch (e) {
        if (token === seq) body.replaceChildren(FW.failure(e, update));
      }
    }
    const ages = FW.studioKit.segmented('Вік для огляду', [['24', '24 год'], ['72', '72 год'], ['168', '7 діб']], '24',
      value => { hours = Number(value); update(); });
    for (const control of [account, metric, cutoff]) control.addEventListener('change', update);
    const panel = FW.panel({ title: 'Огляд продюсера', actions: [
      btn('План на тиждень', () => FW.producerPlan(base + 'plan'), null, 'small'),
      btn('Пам’ять бренду', () => memory(base), null, 'small')] },
      box('pg-stack fmt-body', fields(field('Канал', account), field('Показник', metric)), fields(field('Дата зрізу · UTC', cutoff), box('field', small('Вік відео'), ages)), body));
    await update();
    return panel;
  };
})();
