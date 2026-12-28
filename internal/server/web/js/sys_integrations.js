'use strict';
// «Підключення»: the only home of keys and accounts of other services. A card opens its window.
(() => {
  const { el, box, btn, num, data: D, sys, connections: C } = FW;

  const testModel = target => async () => {
    const r = (await FW.send('llm/test', { target }))?.result || {};
    FW.toast(`${r.model || 'Модель'} · ${num(r.latency_ms)} мс`);
  };
  const of = name => D.integrations?.connections?.[name] || {};
  const isOn = name => Boolean(of(name).on);
  // Whose key it is and when it worked. A service that is off says what it is for.
  const note = (name, extra) => () => {
    const c = of(name);
    if (!c.on) return C.info(name).note || C.info(name).gives;
    return [extra?.(), c.account, c.kind === 'ok' ? 'працювало ' + FW.when(c.checked_at) : c.kind ? c.detail : 'Натисніть, щоб перевірити'].filter(Boolean).join(' · ');
  };
  const digest = () => /помилка/.test(sys.live?.telegram) ? 'немає зв’язку з ботом' : D['zero-touch']?.next_digest && 'звіт ' + FW.when(D['zero-touch'].next_digest);
  const card = (name, glyph, { extra, action } = {}) => sys.card(name, { glyph, note: note(name, extra), action });

  function groups() {
    const mainTest = btn('Тест моделі', testModel('primary'), 'bolt', 'small');
    const localTest = btn('Тест локальної', testModel('local'), 'bolt', 'small');
    const notice = btn('Тест сповіщення', () => FW.send('maintenance/telegram/test', {}, r => r.message || 'Тестове сповіщення надіслано'), 'send', 'small');
    const cards = [
      ['models', 'Моделі ШІ', 'Пишуть сценарії, підписи й відповіді.', [
        card('llm', 'script', { extra: () => sys.model(D.info?.llm_provider, D.info?.llm_model), action: mainTest }),
        card('llm:local', 'home', { extra: () => D.info?.local_llm_model, action: localTest })
      ]],
      ['stocks', 'Кадри й факти', 'Звідки програма бере відео та перевіряє сказане.', [
        card('stocks:pexels', 'film'), card('stocks:pixabay', 'film'), card('research', 'search'), card('bgutil:pot', 'chain')
      ]],
      ['publish', 'Публікація і сповіщення', 'Офіційні сервіси платформ, переходи й новини про ферму.', [
        card('telegram', 'send', { action: notice, extra: digest }), card('tracker', 'target'), card('meta:instagram', 'instagram'), card('meta:threads', 'threads'), card('healthchecks', 'bolt')
      ]],
      ['copies', 'Копії в іншому місці', 'Збережуть роботу, якщо зламається диск.', [card('backup:sync', 'share'), card('backup:restic', 'layers')]]
    ];
    const paint = () => {
      cards.flatMap(group => group[3]).forEach(c => c.paint());
      for (const [button, name] of [[mainTest, 'llm'], [localTest, 'llm:local'], [notice, 'telegram']]) button.parentElement.hidden = !isOn(name);
    };
    return { cards, paint };
  }

  // The owner names proxies, so their cards come and go.
  function proxies() {
    const grid = box('check-grid');
    const node = el('section', { class: 'sys-group', 'data-key': 'proxies', tabindex: -1 },
      el('header', { class: 'pg-head' }, box('grow', el('h2', {}, 'Проксі'), FW.small('Окрема адреса в інтернеті для каналу або телефону.')),
        btn('Додати проксі', FW.integrationsForm.addProxy, 'plus')), grid);
    node.paint = () => {
      const names = D.integrations?.proxies || [];
      sys.keep(grid, [names, Boolean(D.integrations)], () => names.length ? names.map(key => card('proxy:' + key, 'globe'))
        : FW.small(D.integrations ? 'Ще немає жодного. Каналам без проксі вистачить вашого інтернету.' : 'Перевіряємо'));
      [...grid.children].forEach(c => c.paint?.());
    };
    return node;
  }

  sys.tabs.integrations = { render() {
    const { cards, paint } = groups(), exits = proxies(), safe = FW.vaultPanel();
    const sections = cards.map(([key, title, text, list]) => el('section', { class: 'sys-group', 'data-key': key, tabindex: -1 },
      el('header', {}, el('h2', {}, title), FW.small(text)), box('check-grid', list)));
    const failed = box('int-failed'), body = box('system-page', failed, sections, exits);
    body.paint = () => {
      paint();
      exits.paint();
      safe.paint();
      // Open or closed keys ask for a decision first, protected ones only inform at the end.
      const first = safe.dataset.state === 'ask';
      if (first ? body.firstElementChild !== safe : body.lastElementChild !== safe) first ? body.prepend(safe) : body.append(safe);
    };
    const load = () => C.load().then(() => failed.replaceChildren()).catch(error => failed.replaceChildren(FW.failure(error, load)));
    load();
    FW.load('info zero-touch').catch(() => {}).then(sys.sync);
    return { body };
  } };
})();
