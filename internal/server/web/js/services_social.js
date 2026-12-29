'use strict';
// Whose account is connected: the channel of an official service, the term of its key, and every channel that signs in by
// itself. A connection never publishes, and another account waits for the word of the owner.
(() => {
  const { el, box, btn, data: D } = FW;
  const day = value => FW.date(value, { day: 'numeric', month: 'long', year: 'numeric' });

  function term(view) {
    const { until, trouble } = view.key;
    if (!view.renewable) return 'Строк цього ключа програма не бачить: перевірте його в кабінеті Meta. Коли ключ перестане діяти, публікації почекають у черзі.';
    return (until ? 'Ключ діє до ' + day(until) + '. ' : 'Ключ діє до 60 днів. ') +
      (trouble ? 'Продовжити строк поки не вдалося: ' + trouble : 'Програма продовжує строк сама.');
  }

  function official(ctx) {
    const node = el('div', { class: 'stack int-social', 'aria-live': 'polite' });
    const path = 'integrations/channel?check=' + encodeURIComponent(ctx.name);
    let shown = '';
    const draw = view => {
      const c = view.channel, state = ctx.state(), other = c && view.account && !view.confirmed;
      const confirm = btn('Це акаунт цього каналу', async () => {
        if (!await FW.confirm('Публікувати в ' + view.account + '?', `Відео бренду «${c.brand}» виходитимуть в акаунті ${view.account}, хоча канал у програмі названо ${c.handle}.`, 'Підтвердити')) return;
        draw(await FW.send('integrations/channel', { check: ctx.name, channel: c.id, account: view.account }, 'Акаунт підтверджено'));
      }, 'check');
      const renew = btn('Продовжити зараз', async () => draw(await FW.send('integrations/renew', { check: ctx.name }, 'Строк ключа продовжено')), 'refresh', 'small');
      node.replaceChildren(...[
        FW.section('Куди вийдуть відео', c ? FW.values({ 'Бренд': c.brand, 'Канал у програмі': c.handle, 'Підключений акаунт': view.account || 'натисніть «Перевірити»',
          'Видимість': FW.label(c.visibility), 'Чекають у черзі': FW.num(c.waiting) })
          : el('p', {}, 'Жоден канал ще не публікує через цей сервіс. Виберіть спосіб «' + FW.label('official_api') + '» у параметрах каналу.')),
        other && FW.callout('Підключений акаунт має іншу назву, ніж канал. Черга чекає, доки ви не підтвердите, що це той самий канал, або не підключите правильний акаунт.', 'warn'),
        other && box('row', confirm),
        FW.section('Строк ключа', el('p', {}, term(view)), view.renewable && box('row', renew))
      ].filter(Boolean));
      node.hidden = !state.on;
    };
    const paint = () => {
      const state = ctx.state(), mark = JSON.stringify([state.on, state.account, state.checked_at]);
      node.hidden = !state.on;
      if (!state.on || mark === shown) { shown = mark; return; }
      shown = mark;
      FW.get(path).then(draw).catch(error => node.replaceChildren(FW.failure(error, () => { shown = ''; paint(); })));
    };
    return { node, paint };
  }
  FW.extras['meta:instagram'] = FW.extras['meta:threads'] = official;

  // ---------- channels that publish through the browser or a phone ----------
  const auto = () => (D.accounts || []).filter(a => a.publish_mode !== 'manual_outbox' && a.account_status !== 'BANNED');
  const session = a => a.publish_mode === 'official_api' ? null : FW.needsLogin(a) ? ['WARN', 'Потрібен вхід'] : ['OK', 'Вхід виконано'];
  FW.channelsPanel = () => {
    const list = box('lines'), about = FW.small('');
    const node = el('section', { class: 'sys-group', 'data-key': 'channels', tabindex: -1 },
      el('header', {}, el('h2', {}, 'Канали'), about), list);
    node.paint = () => {
      const all = auto();
      about.textContent = FW.absent('camoufox') ? 'Акаунти, куди програма публікує через офіційні сервіси платформ. В інші канали ви публікуєте самі з готової папки.'
        : 'Ваші акаунти, куди програма публікує сама. Паролі лишаються у вікні браузера, програма їх не бачить.';
      FW.sys.keep(list, [Boolean(D.accounts), D.brands?.length, all.map(a => [a.id, a.handle, a.publish_mode, a.session_status, a.default_visibility])], () => all.length ? all.map(a => {
        const state = session(a), brand = (D.brands || []).find(b => b.id === a.brand_id)?.name;
        return FW.line(a.platform, a.handle, [brand, FW.label(a.publish_mode), FW.label(a.default_visibility)].filter(Boolean).join(' · '),
          state && FW.badge(...state),
          a.publish_mode === 'camoufox' && FW.needsLogin(a) ? btn('Увійти', () => FW.login(a), 'signIn', 'small') : btn('Змінити', () => FW.publisherForm(a), null, 'small'));
      }) : FW.small(D.accounts ? 'Жоден канал ще не публікує сам. Спосіб публікації вибирають у параметрах каналу.' : 'Перевіряємо'));
    };
    return node;
  };
})();
