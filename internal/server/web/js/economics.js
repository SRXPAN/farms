'use strict';
(() => {
  const { el, box, small, btn, num, date, send, stat } = FW;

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

  const cents = v => Math.round(Number(v) * 100);
  function costsForm(a, month, reload) {
    FW.form(FW.drawer('Витрати · ' + a.handle), 'Зберегти', async f => {
      await send('accounts/' + a.id + '/costs', { month, proxy_cents: cents(f.proxy), fixed_cents: cents(f.fixed) }, 'Витрати збережено', 'PUT');
      reload(month);
    },
    FW.field('Проксі, $/міс', FW.number('proxy', a.proxy_cents == null ? '' : (a.proxy_cents / 100).toFixed(2), 0, 1000000, { step: '0.01' })),
    FW.field('Інше, $/міс', FW.number('fixed', a.fixed_cents == null ? '' : (a.fixed_cents / 100).toFixed(2), 0, 1000000, { step: '0.01' }), 'Діє з ' + month + ' до наступної зміни'));
  }
  function payoutForm(a, month, reload) {
    FW.form(FW.drawer('Виплата · ' + a.handle), 'Зберегти', async f => {
      if (!Number(f.amount)) { FW.toast('Вкажіть суму', 'bad'); return false; }
      await send('accounts/' + a.id + '/payouts', { month, reference: f.reference, cents: cents(f.amount) }, 'Виплату збережено');
      reload(month);
    },
    FW.field('Сума, $', FW.number('amount', '', -1000000, 1000000, { step: '0.01' }), 'Від’ємна сума — повернення'),
    FW.field('Код операції', FW.input('reference', '', { required: true, pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'yt_2026_01' }), 'Латиниця, цифри, _ і -'));
  }
  function settleForm(u, month, reload) {
    FW.form(FW.drawer('Вартість виклику'), 'Зафіксувати', async f => {
      if (!await FW.confirm('Зафіксувати ' + f.amount + ' USD?', 'Змінити суму потім не можна.', 'Зафіксувати')) return false;
      await send('usage/settle', { id: u.id, micro: Math.round(Number(f.amount) * 1e6) }, 'Вартість зафіксовано');
      reload(month);
    },
    FW.values({ Модель: u.model, Час: date(u.at), Токени: `${num(u.input)} / ${num(u.output)}` }), FW.field('Сума, $', FW.number('amount', '', 0, 10000, { step: '0.000001' })));
  }

  let month = '';
  FW.moneyPage = async () => {
    const report = await FW.get('economics' + (month ? '?month=' + encodeURIComponent(month) : ''));
    const reload = m => { month = m; }; // the form refreshes the page itself
    const picker = el('input', { type: 'month', 'aria-label': 'Місяць', value: report.month, min: '2020-01', max: new Date().toISOString().slice(0, 7),
      onchange: e => { if (e.target.value && e.target.validity.valid) { reload(e.target.value); FW.refresh(); } } });
    const { profit, income, cost } = FW.finances(report);
    const accounts = report.accounts || [];
    const pending = FW.sum(accounts, 'pending_cents');
    const rows = accounts.map(a => [box('table-name', FW.icon(a.platform, 16), el('span', { class: 'ellipsis' }, a.handle)), num(a.posts), num(a.clicks), num(a.conversions), usd(a.cpa_cents + a.payout_cents),
      a.rpm_usd == null ? '—' : usd(Math.round(a.rpm_usd * 100)),
      a.proxy_cents == null || a.fixed_cents == null ? '—' : usd(a.proxy_cents + a.fixed_cents), usd(a.api_micro, 1e6), usd(a.profit_micro, 1e6), a.roi == null ? '—' : num(a.roi) + '%',
      box('table-actions', btn('Витрати', () => costsForm(a, report.month, reload), null, 'small'), btn('Виплата', () => payoutForm(a, report.month, reload), null, 'small'))]);
    const body = box('stack sections', ...[
      box('stats', stat('Дохід', FW.money(income)), stat('Витрати', FW.money(cost)), stat('Прибуток', FW.money(profit)), stat('ШІ', usd(report.api_micro, 1e6))),
      pending > 0 && FW.detail('Очікують підтвердження · ' + usd(pending),
        FW.lines(accounts.filter(a => a.pending_cents > 0).map(a => FW.line(null, a.handle, usd(a.pending_cents))))),
      report.stale > 0 && small('Дані трекера неповні'),
      rows.length ? FW.table(['Канал', 'Відео', 'Кліки', 'Конверсії', 'Дохід', 'RPM', 'Витрати', 'ШІ', 'Прибуток', 'ROI', ''], rows) : FW.empty('Каналів ще немає'),
      report.unknown > 0 && FW.detail('Виклики без ціни · ' + num(report.unknown), FW.lines((report.unpriced || []).map(u =>
        FW.line(null, u.model, date(u.at), btn('Вказати', () => settleForm(u, report.month, reload), null, 'small'))))),
      report.last_sync && small('Трекер: ' + FW.when(report.last_sync))].filter(Boolean));
    body.id = 'economics';
    return { tools: [picker], body };
  };
})();
