'use strict';
(function () {
  const { el, api, busy, table, fmtTime } = FW;
  const usd = (n, divisor = 100) => n == null ? '—' :
    (n / divisor).toLocaleString('uk-UA', { style: 'currency', currency: 'USD', maximumFractionDigits: divisor === 100 ? 2 : 6 });
  const num = n => n == null ? '—' : n.toLocaleString('uk-UA');
  const section = (title, ...content) => el('article', { class: 'card' }, el('h2', { text: title }), ...content);
  const note = text => el('p', { class: 'muted small', text });
  const field = (name, title, opts = {}) => el('label', {}, title, el('input', {
    name, type: 'number', required: true, min: 0, step: 1, ...opts
  }));
  function editor(label, controls, submit) {
    const button = el('button', { type: 'submit', class: 'btn small', text: 'Зберегти' });
    const form = el('form', { class: 'row wrap' }, controls, button);
    form.onsubmit = e => {
      e.preventDefault();
      const f = Object.fromEntries(new FormData(form));
      busy(button, async () => { await submit(f); FW.toast('Збережено', 'ok'); });
    };
    return el('details', {}, el('summary', { text: label }), form);
  }

  FW.observations = (videos, refresh) => section('Перегляди за віком публікації',
    note('Пропуски означають відсутність виміру. У Studio вкажіть фактичний час знімка у вашому часовому поясі.'),
    table([
      { label: 'Відео', render: v => el('div', {}, v.id, note(v.handle + ' · ' +
        (v.collection_failures ? 'помилок ' + v.collection_failures : fmtTime(v.metrics_checked_at)))) },
      ...[2, 6, 24, 72, 168, 720].map(h => ({ label: h >= 168 ? h / 24 + ' д' : h + ' год', render: v => num(v.cohorts[h]) })),
      { label: 'Утримання', render: v => v.retention_bp == null ? '—' : num(v.retention_bp / 100) + '%' },
      { label: 'Δ підписників', render: v => num(v.subscribers_delta) },
      { label: 'Джерело', render: v => editor('Studio', [
        field('at', 'Час', { type: 'datetime-local' }), field('views', 'Перегляди'),
        field('retention', 'Утримання, %', { step: '0.01', max: 1000, required: false }),
        field('subs', 'Δ підписників', { min: -1e10, required: false })
      ], async f => {
        await api('POST', '/api/publications/' + v.id + '/observation', {
          observed_at: new Date(f.at).toISOString(), views: Number(f.views),
          retention_bp: f.retention ? Math.round(Number(f.retention) * 100) : null,
          subscribers_delta: f.subs ? Number(f.subs) : null
        });
        await refresh();
      }) }
    ], videos, 'Поки немає публічних відео.'));

  function rates(a, month, save) {
    const path = '/api/accounts/' + a.id;
    const steps = { step: '0.01', max: 1000000 };
    return el('div', {},
      editor('Витрати', [
        field('proxy', 'Проксі, $/міс.', { ...steps, value: a.proxy_cents == null ? '' : a.proxy_cents / 100 }),
        field('fixed', 'Інші, $/міс.', { ...steps, value: a.fixed_cents == null ? '' : a.fixed_cents / 100 })
      ], f => save('PUT', path + '/costs', { month, proxy_cents: Math.round(f.proxy * 100), fixed_cents: Math.round(f.fixed * 100) })),
      editor('Виплата', [
        field('reference', 'Унікальний код, без персональних даних', { type: 'text', pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'yt_2026_01' }),
        field('amount', 'Сума, $', { ...steps, min: -1000000 })
      ], f => save('POST', path + '/payouts', { month, reference: f.reference, cents: Math.round(f.amount * 100) })));
  }

  function unknown(d, save) {
    if (!d.unknown) return null;
    return el('details', {}, el('summary', { text: 'Потребують звірки з рахунком API · ' + d.unknown }),
      note('Фіксуйте фактичну суму за кожен виклик один раз. Показано до 100 незвірених запитів.'),
      table([
        { label: 'Час', render: u => fmtTime(u.at) },
        { label: 'Модель', render: u => u.model + (u.success ? '' : ' · збій HTTP') },
        { label: 'Вхід / вихід', render: u => num(u.input) + ' / ' + num(u.output) },
        { label: 'Звірка', render: u => editor('Уточнити', [field('amount', 'API, $', { step: '0.000001', max: 10000 })], async f => {
          if (!confirm('Зафіксувати ' + f.amount + ' USD за запит №' + u.id + '?')) throw Error('Звірку скасовано');
          await save('POST', '/api/usage/settle', { id: u.id, micro: Math.round(f.amount * 1e6) });
        }) }
      ], d.unpriced));
  }

  FW.economics = d => {
    const month = el('input', { type: 'month', 'aria-label': 'Місяць звіту', value: d.month,
      min: '2020-01', max: new Date().toISOString().slice(0, 7) });
    const refresh = async m => {
      const next = await api('GET', '/api/economics?month=' + encodeURIComponent(m));
      root.replaceWith(FW.economics(next));
    };
    const save = async (method, path, body) => { await api(method, path, body); await refresh(d.month); };
    month.onchange = () => { if (month.value && month.validity.valid) busy(month, () => refresh(month.value)); };
    const root = section('Доходи та витрати · USD',
      el('div', { class: 'row wrap' }, month, note('UTC · API ' + usd(d.api_micro, 1e6) + ' · викликів ' + num(d.calls) +
        ' · токени вхід / вихід ' + num(d.input) + ' / ' + num(d.output) + ' · спільні без каналу ' + usd(d.unallocated_micro, 1e6))),
      note('Трекер · остання синхронізація ' + fmtTime(d.last_sync) + ' · застарілі джерела ' + d.stale +
        ' · без відповідної публікації ' + d.unmatched + '. Кліки тут враховують лише переходи через трекер.'),
      table([
        { label: 'Канал', render: a => el('div', {}, a.platform, ' ', a.handle,
          a.stale ? note('Перевірте трекер') : '', a.unknown_api ? note('Уточніть API') : '') },
        { label: 'Public / CTA / із трекером', render: a => [a.posts, a.cta, a.tracked].join(' / ') },
        { label: 'Кліки / конверсії / повернення', render: a => [a.clicks, a.conversions, a.refunds].join(' / ') },
        { label: 'CPA / платформа', render: a => usd(a.cpa_cents) + ' / ' + usd(a.payout_cents) },
        { label: 'Проксі / інші', render: a => usd(a.proxy_cents) + ' / ' + usd(a.fixed_cents) },
        { label: 'API', render: a => usd(a.api_micro, 1e6) },
        { label: 'Прибуток', render: a => usd(a.profit_micro, 1e6) },
        { label: 'ROI', render: a => a.roi == null ? '—' : num(a.roi) + '%' },
        { label: 'Облік', render: a => rates(a, d.month, save) }
      ], d.accounts, 'Додайте акаунт для обліку витрат.'),
      note('Показано внесені виплати й отримані події. Витрати за повний місяць діють до зміни ставки. ' +
        'Прибуток і ROI потребують підтверджених витрат та актуальної синхронізації. Нульові витрати не дають визначеного ROI.'),
      unknown(d, save));
    root.id = 'economics';
    return root;
  };
})();
