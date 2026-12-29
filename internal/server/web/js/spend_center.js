'use strict';
// Unified Spend Center (UX5): separates estimates vs actuals, tokens vs money, unknown price vs $0, and retries.
// This month and its limits come from the same numbers the program obeys (/api/llm/spending), the rest from the history.
(() => {
  const { box, btn, small, num, data: D } = FW;

  const usd = micro => '$' + (micro / 1e6).toLocaleString('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: micro && micro < 1e4 ? 4 : 2 });
  const NONE = 'Немає даних';

  FW.spendCenter = async () => {
    const d = FW.drawer('Центр витрат', 'wide');
    await FW.readDrawer(d, async () => {
      await Promise.all([FW.load('support variants').catch(() => {}), FW.load('llm/spending').catch(() => {})]);
      const s = D['llm/spending'], rows = D.support?.costs || [], sum = key => rows.reduce((all, row) => all + (Number(row[key]) || 0), 0);
      const capped = s?.cap_micro != null, unpriced = sum('unpriced'), local = sum('local');
      const spent = !s ? NONE : s.unknown ? (s.month_micro ? 'від ' + usd(s.month_micro) : 'Ціна невідома') : s.month_micro ? usd(s.month_micro) : '$0';
      const left = !s ? NONE : !capped ? 'Ліміт не задано' : s.unknown ? 'Неповні дані' : usd(Math.max(0, s.cap_micro - s.month_micro));

      return box('stack',
        FW.kpis(
          FW.kpi('Витрачено за місяць', spent),
          FW.kpi('Ліміт на місяць', !s ? NONE : capped ? usd(s.cap_micro) : 'Не задано'),
          FW.kpi('Залишок бюджету', left),
          FW.kpi('Токени', num(sum('tokens')))),
        s?.unknown > 0 && FW.callout(`Для ${num(s.unknown)} платних викликів цього місяця ціна невідома. Вони не відображаються як $0.`, 'warn'),
        FW.values({
          'Локальні виклики ($0)': num(local),
          'Платні виклики': num(Math.max(0, sum('calls') - local)) + (unpriced ? ` · без ціни ${num(unpriced)}` : ''),
          'Невдалі / повторні спроби': num(sum('failed')),
          'Денний ліміт токенів': s ? num(s.day_tokens) + ' з ' + num(s.daily_limit) : NONE,
          'Ліміт токенів на відео': s ? num(s.video_limit) : NONE,
          'Платний резерв': !s ? NONE : s.paid_fallback ? 'Увімкнено з вашої згоди' : 'Вимкнено'
        }),
        small('Лише запити до моделей тексту. Суму за малюнки fal.ai показує саме замовлення. Кількість викликів і токенів — за останні роботи. Платний резервний провайдер не вмикається без явного дозволу.'),
        box('row', btn('Змінити ліміти', () => { d.close(); FW.openSystemTab('integrations', 'llm:limits'); }, 'sliders', 'small')));
    });
  };
})();
