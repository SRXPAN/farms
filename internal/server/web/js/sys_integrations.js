'use strict';
// «Інтеграції та ключі»: the only home of API keys. A card opens its form.
(() => {
  const { el, box, btn, num, data: D, sys } = FW;

  const testModel = target => async () => {
    const r = (await FW.send('llm/test', { target }))?.result || {};
    FW.toast(`${r.model || 'Модель'} · ${num(r.latency_ms)} мс`);
  };
  const hasLocal = () => D.info?.llm_routing_mode === 'hybrid' || Boolean(D.info?.local_llm_base_url);

  function groups() {
    const localTest = btn('Тест локальної', testModel('local'), 'bolt', 'small');
    const notice = btn('Тест сповіщення', () => FW.send('maintenance/telegram/test', {}, r => r.message || 'Тестове сповіщення надіслано'), 'send', 'small');
    const keyed = { form: true };
    const cards = [
      ['models', 'Моделі ШІ', 'Пишуть сценарії, підписи й відповіді.', [
        sys.card('llm', { glyph: 'script', note: () => sys.model(D.info?.llm_provider, D.info?.llm_model) || 'Без неї програма не напише сценарій',
          panel: () => D.info?.llm_local ? { form: false, help: 'Модель працює на цьому комп’ютері, ключ для неї не потрібен.' } : keyed,
          action: btn('Тест моделі', testModel('primary'), 'bolt', 'small') }),
        sys.card('llm:local', { glyph: 'home', action: localTest,
          note: () => hasLocal() ? D.info.local_llm_model || 'Працює поруч з основною' : 'Запасна модель на цьому комп’ютері, ключ не потрібен',
          state: () => D.info && !hasLocal() ? { status: 'SKIP', text: 'Вимкнено' } : sys.state('llm:local'),
          panel: { form: false, help: 'Ключ для локальної моделі не потрібен. Її вмикають адресою сервера й гібридним режимом у файлі .env.' } })
      ]],
      ['stocks', 'Стоки та парсинг', 'Звідки програма бере кадри й факти.', [
        sys.card('stocks:pexels', { glyph: 'film', note: 'Безкоштовні відео для ваших тем', panel: keyed }),
        sys.card('stocks:pixabay', { glyph: 'film', note: 'Ще одне джерело безкоштовних відео', panel: keyed }),
        sys.card('research', { glyph: 'search', note: 'Сайти, яким програма довіряє факти', panel: keyed }),
        sys.card('bgutil:pot', { glyph: 'chain', note: 'Допомагає завантажувати з YouTube без збоїв', panel: keyed })
      ]],
      ['publish', 'Публікація та трекінг', 'Сповіщення, кліки й офіційні сервіси платформ.', [
        sys.card('telegram', { glyph: 'send', panel: keyed, action: notice,
          note: () => /помилка/.test(sys.live?.telegram) ? 'Немає зв’язку з ботом'
            : D['zero-touch']?.next_digest ? 'Наступний звіт ' + FW.when(D['zero-touch'].next_digest) : 'Повідомить, коли потрібна допомога' }),
        sys.card('tracker', { glyph: 'target', note: 'Рахує переходи за вашими посиланнями', panel: keyed }),
        sys.card('meta:instagram', { glyph: 'instagram', note: 'Публікація і цифри через офіційний сервіс', panel: keyed }),
        sys.card('meta:threads', { glyph: 'threads', note: 'Публікація і цифри через офіційний сервіс', panel: keyed }),
        sys.card('healthchecks', { glyph: 'bolt', note: 'Повідомить, якщо ферма зупинилася', panel: keyed })
      ]]
    ];
    const paint = () => {
      cards.flatMap(group => group[3]).forEach(c => c.paint());
      localTest.parentElement.hidden = !hasLocal();
      if (!notice.hasAttribute('aria-busy')) {
        notice.disabled = sys.check('telegram')?.status === 'SKIP';
        notice.title = notice.disabled ? 'Спершу додайте ключ бота' : '';
      }
    };
    return { cards, paint };
  }

  sys.tabs.integrations = { render() {
    const { cards, paint } = groups();
    const body = box('system-page', cards.map(([key, title, note, list]) => el('section', { class: 'sys-group', 'data-key': key, tabindex: -1 },
      el('header', {}, el('h2', {}, title), FW.small(note)), box('check-grid', list))));
    body.paint = paint;
    FW.load('info zero-touch').catch(() => {}).then(sys.sync);
    return { body };
  } };
})();
