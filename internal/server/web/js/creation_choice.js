'use strict';
// Two ways to make a video (UX2/F07). What each one needs, costs and sends out is told before the choice.
(() => {
  const { el, box, btn, small, icon } = FW;
  const usd = micro => '$' + (micro / 1e6).toLocaleString('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  // The last answer of the service. Nobody has asked it yet: that is told too.
  const ANSWERS = { ok: 'відповідала', bad_key: 'ключ не підійшов', permission: 'доступ закрито', network: 'не відповіла', limit: 'ліміт вичерпано', setting: 'потрібно виправити налаштування' };

  function price(s) {
    if (!s) return 'Вартість зараз невідома: не вдалося прочитати ліміти';
    if (!s.paid) return 'Текст пише модель на цьому ПК, без оплати' + (s.paid_fallback ? '. Якщо вона не відповість, запрацює платний резерв, який ви дозволили' : '');
    const spent = s.unknown ? 'частина витрат цього місяця без відомої ціни' : 'цього місяця витрачено ' + usd(s.month_micro || 0);
    return `Платна модель ${s.model}: ${s.priced ? spent : 'ціну не задано, тому суму наперед не видно'}, ` + (s.cap_micro != null ? 'ліміт ' + usd(s.cap_micro) : 'ліміту в доларах немає');
  }
  const sent = s => s && !s.paid && !s.paid_fallback ? 'Тема й текст не залишають цей ПК. Факти й кадри програма шукає в інтернеті за темою' :
    'Сервіс моделі отримає тему, опис бренду, знайдені факти, сценарій і мініатюри кадрів';

  FW.creationChooser = () => {
    const own = el('button', { type: 'button', class: 'ux-route-card', 'data-way': 'own', onclick: () => { FW.closeAll(); FW.go('videos/start'); } });
    const ai = el('button', { type: 'button', class: 'ux-route-card', 'data-way': 'topic' });
    const draw = (card, glyph, name, tone, state, ...lines) => {
      card.dataset.state = tone;
      card.replaceChildren(el('strong', {}, icon(glyph, 16), ' ' + name), el('span', { class: 'ux-ready-pill ' + ({ ready: 'ok', blocked: 'warn', failed: 'warn' }[tone] || '') },
        icon({ ready: 'check', wait: 'refresh' }[tone] || 'alert', 14), state), ...lines.filter(Boolean).map(text => small(text)));
    };
    const drawOwn = (tone, state, why) => draw(own, 'script', 'З мого тексту', tone, state, why, 'Без моделі й ключа. Платних запитів і публікацій не буде');
    const drawAI = (...args) => draw(ai, 'bolt', 'З теми за допомогою ШІ', ...args);
    const ready = goal => FW.get('readiness?goal=' + goal + (FW.brand ? '&brand=' + encodeURIComponent(FW.brand) : ''));

    async function ownState() {
      drawOwn('wait', 'Перевіряємо…');
      try {
        const v = await ready('own_text');
        drawOwn(v.status, v.title, v.status === 'ready' ? '' : v.reason);
      } catch { drawOwn('failed', 'Стан перевірити не вдалося', 'Відкрийте майстер: він покаже, чого бракує'); }
    }
    async function topicState() {
      drawAI('wait', 'Перевіряємо…');
      ai.onclick = () => FW.toast('Ще перевіряємо модель', 'warn');
      try {
        const v = await ready('topic_ai'), next = v.next_action || {};
        if (v.status !== 'ready') {
          drawAI('blocked', v.title, v.reason, 'Натисніть, щоб відкрити потрібне налаштування');
          ai.onclick = () => { FW.closeAll(); if (next.tab) FW.openSystemTab(next.tab, next.key || ''); else FW.go(next.route || 'system'); };
          return;
        }
        const [money, model] = await Promise.all([FW.get('llm/spending').catch(() => null), FW.get('integrations?check=llm').then(x => x.connection).catch(() => null)]);
        const kind = model?.kind, works = kind === 'ok';
        drawAI(works ? 'ready' : 'failed', works ? v.title : kind ? 'Модель: ' + (ANSWERS[kind] || 'останній раз не відповіла') : 'Модель налаштовано, але ще не перевірено',
          v.next_action?.tab === 'setup' && v.reason, price(money), sent(money));
        ai.onclick = () => { FW.closeAll(); FW.videoForm(); };
      } catch (error) {
        drawAI('failed', 'Стан перевірити не вдалося', FW.errorText(error), 'Натисніть, щоб перевірити ще раз');
        ai.onclick = topicState;
      }
    }
    ownState();
    topicState();
    return box('ux-route-cards', own, ai);
  };

  FW.openCreationChooser = () => {
    const d = FW.drawer('Створити відео');
    d.body.append(el('p', {}, 'Оберіть спосіб створення ролика:'), FW.creationChooser());
    d.foot.append(btn('Скасувати', () => d.close()));
  };
})();
