'use strict';
// Unified Spend Center (UX5): separates estimates vs actuals, tokens vs money, unknown price vs $0, and retries.
(() => {
  const { el, box, btn, small, num, data: D } = FW;

  const usd = micro => '$' + (micro / 1e6).toLocaleString('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: micro && micro < 1e4 ? 4 : 2 });

  FW.spendCenter = async () => {
    const d = FW.drawer('Центр витрат', 'wide');
    await FW.readDrawer(d, async () => {
      await Promise.all([FW.load('support variants').catch(() => {}), FW.load('integrations').catch(() => {})]);
      const rows = D.support?.costs || [];
      let totalMicro = 0, unpricedCalls = 0, totalTokens = 0, failedCalls = 0, localCalls = 0, paidCalls = 0;
      for (const r of rows) {
        totalMicro += Number(r.cost_micro) || 0;
        unpricedCalls += Number(r.unpriced) || 0;
        totalTokens += Number(r.tokens) || 0;
        failedCalls += Number(r.failed) || 0;
        localCalls += Number(r.local) || 0;
        paidCalls += Math.max(0, (Number(r.calls) || 0) - (Number(r.local) || 0));
      }
      const cfg = D.integrations?.values || {};
      const capUsd = Number(cfg.LLM_MONTHLY_CAP_USD) || 0;
      const dailyTok = Number(cfg.LLM_DAILY_TOKEN_LIMIT) || 0;
      const videoTok = Number(cfg.LLM_VIDEO_TOKEN_LIMIT) || 0;
      const knownSpend = paidCalls === 0 ? '$0 (локально)' : unpricedCalls === paidCalls ? 'Ціна невідома' : (unpricedCalls ? 'від ' : '') + usd(totalMicro);
      const remaining = capUsd > 0 ? (unpricedCalls ? 'Неповні дані' : usd(Math.max(0, Math.round(capUsd * 1e6) - totalMicro))) : 'Ліміт не задано';

      return box('stack',
        FW.kpis(
          FW.kpi('Фактичні витрати', knownSpend),
          FW.kpi('Ліміт на місяць', capUsd > 0 ? '$' + capUsd.toFixed(2) : 'Не задано'),
          FW.kpi('Залишок бюджету', remaining),
          FW.kpi('Токени', num(totalTokens))),
        unpricedCalls > 0 && FW.callout(`Для ${num(unpricedCalls)} платних викликів ціна невідома. Вони не відображаються як $0.`, 'warn'),
        FW.values({
          'Локальні виклики ($0)': num(localCalls),
          'Платні виклики': num(paidCalls),
          'Невдалі / повторні спроби': num(failedCalls),
          'Денний ліміт токенів': dailyTok > 0 ? num(dailyTok) : 'Не задано',
          'Ліміт токенів на відео': videoTok > 0 ? num(videoTok) : 'Не задано',
          'Платний резерв': cfg.LLM_PAID_FALLBACK === 'true' ? 'Увімкнено з вашої згоди' : 'Вимкнено (заборонено мовчки)'
        }),
        small('Грошові ліміти та ліміти токенів контролюються окремо. Платний резервний провайдер не вмикається без явного дозволу.'),
        box('row', btn('Змінити ліміти', () => { d.close(); FW.openSystemTab('integrations', 'llm:limits'); }, 'sliders', 'small')));
    });
  };
})();
