'use strict';
(() => {
  const { el, box, row, stack, small, btn, logo, pill, detail, drawer, form, field, input, number, hint, empty, num, date, send, get, busy } = FW;

  const usd = (n, divisor = 100) => n == null ? '—' :
    (Number(n) / divisor).toLocaleString('uk-UA', {
      style: 'currency',
      currency: 'USD',
      maximumFractionDigits: divisor === 100 ? 2 : 6
    });

  FW.finances = econ => {
    const accounts = econ?.accounts || [];
    if (!accounts.length) return { profit: null, cost: null, income: null };
    const revenue = FW.sum(accounts, 'cpa_cents') + FW.sum(accounts, 'payout_cents');
    const rates = FW.sum(accounts, 'proxy_cents') + FW.sum(accounts, 'fixed_cents');
    const complete = !econ.unknown && accounts.every(a => a.fixed_cents != null && a.proxy_cents != null && !a.unknown_api);
    const valid = complete && !econ.stale && !econ.unmatched && accounts.every(a => a.profit_micro != null && !a.stale);
    return {
      income: revenue / 100,
      cost: complete ? (rates * 10000 + econ.api_micro) / 1e6 : null,
      profit: valid ? (FW.sum(accounts, 'profit_micro') - Number(econ.unallocated_micro || 0)) / 1e6 : null
    };
  };

  function openCostsDrawer(a, month, reload) {
    const d = drawer('Витрати каналу · ' + a.handle);
    form(d, 'Зберегти витрати', async f => {
      await send('accounts/' + a.id + '/costs', {
        month,
        proxy_cents: Math.round(Number(f.proxy) * 100),
        fixed_cents: Math.round(Number(f.fixed) * 100)
      }, 'Витрати збережено', 'PUT');
      await reload(month);
      return { refresh: false };
    },
    small('Місяць звіту: ' + month + '. Діє з обраного місяця до наступної зміни ставки.'),
    field('Проксі, $/міс.', number('proxy', a.proxy_cents == null ? '' : (a.proxy_cents / 100).toFixed(2), 0, 1000000, { step: '0.01' }),
      'Щомісячна вартість проксі для цього каналу у доларах.'),
    field('Інші витрати, $/міс.', number('fixed', a.fixed_cents == null ? '' : (a.fixed_cents / 100).toFixed(2), 0, 1000000, { step: '0.01' }),
      'Інші постійні витрати каналу (номер, підписка, сервіси) у доларах.'));
  }

  function openPayoutDrawer(a, month, reload) {
    const d = drawer('Фіксація виплати · ' + a.handle);
    form(d, 'Зберегти виплату', async f => {
      if (!Number(f.amount)) {
        FW.toast('Вкажіть ненульову суму виплати.', 'bad');
        return false;
      }
      await send('accounts/' + a.id + '/payouts', {
        month,
        reference: f.reference,
        cents: Math.round(Number(f.amount) * 100)
      }, 'Виплату збережено');
      await reload(month);
      return { refresh: false };
    },
    small('Місяць звіту: ' + month + '. Вносьте фактичні виплати партнерської програми або монетизації.'),
    field('Код виплати', input('reference', '', {
      required: true,
      pattern: '[a-z0-9_\\-]{1,64}',
      placeholder: 'yt_2026_01'
    }), 'Унікальний код операції (латиниця, цифри, _ або -, без персональних даних).'),
    field('Сума, $', number('amount', '', -1000000, 1000000, { step: '0.01' }),
      'Сума виплати у доларах. Для коригування або повернення можна вказати від’ємне значення.'));
  }

  function openSettleDrawer(u, month, reload) {
    const d = drawer('Уточнити вартість виклику AI');
    form(d, 'Зафіксувати суму', async f => {
      if (!await FW.confirm('Зафіксувати вартість?', 'Сума ' + f.amount + ' USD. Її можна внести лише один раз.', 'Зафіксувати')) return false;
      await send('usage/settle', {
        id: u.id,
        micro: Math.round(Number(f.amount) * 1e6)
      }, 'Вартість зафіксовано');
      await reload(month);
      return { refresh: false };
    },
    FW.values({
      Модель: u.model + (u.success ? '' : ' (HTTP-збій)'),
      Час: date(u.at),
      Токени: `${num(u.input)} / ${num(u.output)}`
    }),
    field('Фактична сума, $', number('amount', '', 0, 10000, { step: '0.000001' }),
      'Вкажіть фактичну вартість у USD з кабінету провайдера. Сума фіксується один раз.'));
  }

  function channelCard(a, month, reload) {
    const warnings = [];
    if (a.stale > 0) warnings.push(pill('Перевірте трекер', 'warn', true));
    if (a.unknown_api > 0) warnings.push(pill('Уточніть AI', 'warn', true));

    const stat = (label, val) => box('perf-stat', small(label), el('strong', {}, val));
    const profitText = a.profit_micro == null ? '—' : usd(a.profit_micro, 1e6);
    const roiText = a.roi == null ? '—' : num(a.roi) + '%';

    return box('card stack',
      box('split',
        row(logo(a.platform, 32), stack(el('strong', {}, a.handle), small(FW.label(a.platform)))),
        warnings.length ? row(warnings) : null
      ),
      box('pl-numbers',
        stat('Відео / із закликом / з трекером', `${num(a.posts)} / ${num(a.cta)} / ${num(a.tracked)}`),
        stat('Кліки / Конверсії / Поверн.', `${num(a.clicks)} / ${num(a.conversions)} / ${num(a.refunds)}`),
        stat('CPA / Виплати', `${usd(a.cpa_cents)} / ${usd(a.payout_cents)}`),
        stat('Проксі / Інші', `${usd(a.proxy_cents)} / ${usd(a.fixed_cents)}`),
        stat('Витрати AI', usd(a.api_micro, 1e6)),
        stat('Прибуток / ROI', `${profitText} · ${roiText}`)
      ),
      row(
        btn('Витрати', () => openCostsDrawer(a, month, reload), 'sliders', 'small'),
        btn('Виплата', () => openPayoutDrawer(a, month, reload), 'wallet', 'small')
      )
    );
  }

  function unpricedBlock(d, reload) {
    if (!d.unknown) return null;
    const rows = (d.unpriced || []).map(u => box('item',
      box('grow',
        el('strong', {}, u.model + (u.success ? '' : ' · збій HTTP')),
        small(`${date(u.at)} · Вхід / вихід: ${num(u.input)} / ${num(u.output)}`)
      ),
      btn('Уточнити вартість', () => openSettleDrawer(u, d.month, reload), 'edit', 'small')
    ));
    return detail(`Потребують звірки з рахунком AI · ${num(d.unknown)}`,
      small('Фіксуйте фактичну вартість за виклик один раз (показано до 100 запитів без ціни).'),
      box('list', rows)
    );
  }

  FW.economics = d => {
    const root = box('card stack');
    root.id = 'economics';

    const render = report => {
      const monthInput = el('input', {
        type: 'month',
        'aria-label': 'Місяць звіту',
        value: report.month,
        min: '2020-01',
        max: new Date().toISOString().slice(0, 7)
      });

      const reload = async m => {
        const next = await get('economics?month=' + encodeURIComponent(m || report.month));
        render(next);
      };

      monthInput.addEventListener('change', () => {
        if (monthInput.value && monthInput.validity.valid) {
          busy(monthInput, () => reload(monthInput.value));
        }
      });

      const { profit, income, cost } = FW.finances(report);
      const totals = box('econ-summary',
        box('econ-stat', small('Врахований дохід'), el('strong', {}, FW.money(income)), small('Виплати й партнерські події')),
        box('econ-stat', small('Витрати'), el('strong', {}, FW.money(cost)), small(cost == null ? 'Потрібні ставки та ціни' : 'Канали й запити до ШІ')),
        box('econ-stat',
          row(small('Чистий прибуток'), hint('Розраховується, коли для всіх каналів задані витрати, звірені виклики AI та синхронізований трекер.')),
          el('strong', {}, profit == null ? 'Не підтверджено' : FW.money(profit))
        )
      );
      const summary = box('econ-summary',
        box('econ-stat', small('Витрати на ШІ'), el('strong', {}, usd(report.api_micro, 1e6)),
          small(`${num(report.calls)} викликів`)),
        box('econ-stat', small('Токени (вхід / вихід)'), el('strong', {}, `${num(report.input)} / ${num(report.output)}`),
          small(`Спільні AI: ${usd(report.unallocated_micro, 1e6)}`)),
        box('econ-stat', small('Трекер'), el('strong', {}, report.last_sync ? date(report.last_sync) : 'Немає синхронізації'),
          small(`Застарілих: ${num(report.stale)} · без відео: ${num(report.unmatched)}`))
      );

      const accounts = report.accounts || [];
      const cards = accounts.length
        ? box('pl-grid', accounts.map(a => channelCard(a, report.month, reload)))
        : empty('wallet', 'Ще немає каналів для обліку', 'Додайте канал, щоб вести облік витрат і доходу.', FW.primary('Додати канал', () => FW.accountForm()));

      root.replaceChildren(
        FW.h('Доходи та витрати · USD', monthInput),
        totals,
        detail('Запити до ШІ та стан трекера', summary),
        cards,
        small('Витрати за повний місяць діють до наступної зміни ставки. Прибуток і ROI потребують підтверджених витрат та актуального трекера.'),
        ...[unpricedBlock(report, reload)].filter(Boolean)
      );
    };

    render(d || { month: new Date().toISOString().slice(0, 7), accounts: [], unpriced: [] });
    return root;
  };
})();
