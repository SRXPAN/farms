'use strict';
(() => {
  const { el, stack, row, small, btn, field } = FW;
  const metric = { views: 'Перегляди', retention: 'Частка перегляду', subscribers: 'Приріст підписників', profit: 'Прибуток' };
  const caption = r => r ? (r.topic || r.gap) + (r.pinned ? ' · закріплено' : '') : 'Немає місця';

  function compare(prev, plan) {
    const before = new Map(prev.rows.map(r => [r.key, r]));
    const after = new Map(plan.rows.map(r => [r.key, r]));
    const changes = [];
    if (prev.goal_revision !== plan.goal_revision) changes.push(small('Зміна мети · ' + prev.goal_revision + ' → ' + plan.goal_revision));
    if (prev.blocked !== plan.blocked) changes.push(small(plan.blocked || 'Планування доступне'));
    for (const key of new Set([...before.keys(), ...after.keys()])) {
      const a = before.get(key), b = after.get(key), r = b || a;
      if (JSON.stringify(a) === JSON.stringify(b)) continue;
      const label = v => a && b && caption(a) === caption(b)
        ? [caption(v), v.angle, v.format, v.why, v.evidence].filter(Boolean).join(' · ') : caption(v);
      changes.push(stack(small(r.day + ' · ' + r.channel), el('span', {}, label(a) + ' → ' + label(b))));
    }
    const panel = FW.drawer('Версії ' + prev.revision + ' → ' + plan.revision);
    panel.body.append(...(changes.length ? changes : [small('Пропозиції не змінилися.')]));
    if (plan.change.reason) panel.body.append(small('Причина · ' + plan.change.reason));
  }

  FW.producerPlan = async path => {
    const orders = path.replace(/producer-plan$/, 'producer-orders');
    const statuses = { queued: 'У черзі', writing: 'Запис сценарію', draft: 'Створено сценарій', cancelled: 'Скасовано', failed: 'Не вдалося написати' };
    const WRITE = { queued: 'Написати сценарій', writing: 'Відновити після переривання', failed: 'Спробувати ще раз' };
    const first = await FW.get(path);
    const d = FW.drawer('План на тиждень');
    // The writing goes on in the background: its end shows by itself, unless a choice is being made here.
    d.cleanup(FW.on('run', async run => {
      if (run.running || d.body.querySelector('input:checked')) return;
      const view = await FW.get(path).catch(() => null);
      if (view && d.dialog?.open !== false) show(view);
    }));
    function show(view) {
      const p = view.current;
      const save = async (action, key, reason) => {
        const result = await FW.send(path, { action, key, reason, revision: p?.revision || 0,
          goal_revision: view.goal_revision }, null, 'PUT');
        show(result);
      };
      function explain(r, replace) {
        const title = replace ? 'Замінити' : 'Відхилити';
        const dialog = FW.drawer(title + ' · ' + r.topic);
        const reason = FW.area('reason', '', 3);
        reason.maxLength = 300;
        dialog.body.append(small(replace ? 'Виберемо наступну вільну тему за пріоритетом. Решта рядків залишиться без змін.'
          : 'Місце залишиться порожнім до перерахунку.'), field('Причина', reason));
        dialog.foot.append(btn(title, async () => {
          if (!reason.value.trim()) { reason.focus(); throw Error('Вкажіть причину.'); }
          await save(replace ? 'replace' : 'reject', r.key, reason.value);
          dialog.close();
        }, null, 'primary'));
      }
      d.foot.replaceChildren(btn(p ? 'Перерахувати решту' : 'Скласти план', () => save('generate'), null, 'primary'));
      d.body.replaceChildren(small('Розрахунок охоплює до 7 днів від завтра. Схвалення резервує місця. Запис сценарію запускається окремо на локальній моделі без платних запитів і публікації.'));
      const base = path.replace(/plan$/, '');
      d.body.append(row(btn('Тижневий звіт', () => FW.producerWeek(base), null, 'small'),
        btn('Сигнали тем', () => FW.producerSignals(base), null, 'small'),
        btn('Економіка', () => FW.producerMoney(base), null, 'small')));
      if (!p) {
        d.body.append(el('strong', {}, 'Перший план'), small('Франк перевірить мету, календар і кадри для кожної теми. Закріплені пропозиції можна зберегти під час перерахунку.'));
        return;
      }
      const n = p.rows.filter(r => r.topic_id).length;
      d.body.append(stack(el('strong', {}, 'Версія ' + p.revision + ' · ' + metric[p.metric]),
        small((p.start === p.end ? p.start : p.start + ' — ' + p.end) + ' · ' + p.timezone),
        el('span', {}, 'Пропозицій ' + n + ' · Вільних без теми ' + (p.rows.length - n))));
      if (view.previous) d.body.append(row(btn('Порівняти версії', () => compare(view.previous, p), null, 'small')));
      if (view.goal_revision !== p.goal_revision) d.body.append(el('strong', {}, 'Мету змінено. Перерахуйте план.'));
      if (p.blocked) d.body.append(el('strong', {}, p.blocked));
      const current = new Map(view.orders.filter(o => o.revision === p.revision).map(o => [o.key, o]));
      const reserved = [...current.values()].some(o => !['cancelled', 'failed'].includes(o.state));
      const refresh = async () => show(await FW.get(path));
      if (view.orders.length) {
        d.body.append(row(el('strong', {}, 'Завдання · ' + view.orders.length), btn('Оновити стан', refresh, null, 'small'),
          btn('Експерименти A/B', () => FW.producerTrials(path, refresh), null, 'small')));
        for (const o of view.orders) {
          const target = orders + '/' + encodeURIComponent(o.id);
          const card = stack(el('strong', {}, o.topic + (o.trial_arm ? ' · ' + o.trial_arm : '') + ' · ' + statuses[o.state]),
            small('Версія ' + o.revision + ' · ' + o.key.slice(0, 10) + ' · ' + (p.rows.find(r => r.account === o.account)?.channel || o.account)),
            el('details', {}, el('summary', {}, 'Дані завдання'), small(o.topic_id + ' → ' + o.id)));
          if (o.variant) card.append(small(o.variant + ' · QC ' + (o.qc || 'очікується')),
            small(o.publications.length ? o.publications.join(', ') : 'Публікацію не створено'));
          if (WRITE[o.state]) {
            const actions = row(), stale = o.goal_revision !== view.goal_revision || o.state === 'failed' && o.revision !== p.revision;
            if (!stale || o.state === 'writing') actions.append(btn(WRITE[o.state], async () => {
              await FW.send(target + '/write');
              await refresh();
            }, null, 'small'));
            else card.append(small('План або мету змінено. Скасуйте завдання й перерахуйте план.'));
            if (o.state === 'failed') card.append(small('Причина в розділі «Підтримка». Якщо модель не відповіла, увімкніть її та спробуйте ще раз.'));
            if (o.state !== 'writing') actions.append(btn('Скасувати завдання', async () => {
              await FW.send(target, {}, 'Резерв звільнено', 'DELETE');
              await refresh();
            }, null, 'small'));
            card.append(actions);
          }
          d.body.append(card);
        }
      }
      const PICK = 'Спершу позначте «До виробництва» біля потрібних тем';
      const selected = new Set();
      const approve = btn('Схвалити обрані', async () => {
        await FW.send(orders, { revision: p.revision, goal_revision: p.goal_revision, keys: [...selected] }, 'Завдання збережено');
        await refresh();
      }, null, 'primary');
      FW.off(approve, PICK);
      if (p.goal_revision === view.goal_revision && p.rows.some(r => r.topic_id && !current.has(r.key))) d.foot.prepend(approve);
      for (const r of p.rows) {
        const card = stack(small(r.day + ' · ' + r.channel), el('strong', {}, caption(r)));
        if (r.topic_id) {
          const info = [r.series, r.rubric, r.format].filter(Boolean).join(' · ');
          if (r.rule) card.append(small('Заплановане правило · почати із запитання. Чинність перевіряється перед запуском.'));
          card.append(el('span', {}, r.angle), small(info), small(r.why));
          if (r.evidence) card.append(small('Вимір · ' + r.evidence));
          card.append(small('Гіпотеза · перевірити цей ракурс за показником «' + metric[p.metric] + '».'));
          const actions = row(btn(r.pinned ? 'Відкріпити' : 'Закріпити', () => save(r.pinned ? 'unpin' : 'pin', r.key), null, 'small'));
          if (!r.pinned) actions.append(btn('Замінити', () => explain(r, true), null, 'small'),
            btn('Відхилити', () => explain(r, false), null, 'small'));
          if (current.has(r.key)) card.append(small(statuses[current.get(r.key).state]));
          else {
            if (p.goal_revision === view.goal_revision) {
              const choose = FW.check(null, 'До виробництва · ' + r.topic, false);
              choose.addEventListener('change', e => {
                if (e.target.checked) selected.add(r.key);
                else selected.delete(r.key);
                FW.off(approve, selected.size ? '' : PICK);
                approve.textContent = 'Схвалити обрані' + (selected.size ? ' · ' + selected.size : '');
              });
              card.append(choose);
            }
            if (!reserved) card.append(actions);
          }
        }
        d.body.append(card);
      }
    }
    show(first);
  };
})();
