'use strict';
// One home for every kind of creation. A brand is added in the brand menu on the left, a topic and a phone by their
// cards on the schema, everything else in «Створити». Other screens never open a form of their own: they lead here.
(() => {
  const { by, el, btn, small, icon, data: D } = FW;

  // Keep existing #add-menu entries compatible with operator workflow and existing Playwright specs.
  FW.createItems = () => [
    ['videos', 'Відео', () => FW.videoForm()], ['script', 'Відео з мого тексту', () => FW.go('videos/start')], ['channels', 'Канал', () => FW.accountForm()],
    ['globe', 'Офер', () => FW.offerQuickForm()], ...(FW.absent('camoufox') ? [] : [['chain', 'Проксі', () => FW.proxyQuickForm()]])
  ];
  // The palette finds every kind by name and opens the same forms.
  FW.creations = () => [...FW.createItems(), ['bulb', 'Тема', () => FW.topicForm()], ['layers', 'Бренд', () => FW.brandForm()],
    ...(FW.absent('adb_android') ? [] : [['phone', 'Телефон', () => FW.scanForm()]])];

  // Visual two-route chooser for buyers and empty libraries (UX2/F07).
  FW.creationChooser = () => {
    const modelOff = Boolean(D.info?.model_off);
    const localCard = el('button', { type: 'button', class: 'ux-route-card', onclick: () => FW.go('videos/start') },
      el('strong', {}, icon('script', 16), ' З мого тексту'),
      small('Працює на цьому ПК. Публікації й платних запитів не буде'));
    const aiCard = el('button', { type: 'button', class: 'ux-route-card', onclick: () => {
      if (modelOff) FW.openSystemTab('integrations', 'llm');
      else FW.videoForm();
    } },
    el('strong', {}, icon('bolt', 16), ' З теми за допомогою ШІ'),
    small(modelOff ? 'Потрібна локальна або хмарна модель тексту' : 'Сценарій і добір кадрів через налаштовану модель'));
    return FW.box('ux-route-cards', localCard, aiCard);
  };

  FW.openCreationChooser = () => {
    const d = FW.drawer('Створити відео');
    d.body.append(el('p', {}, 'Оберіть спосіб створення ролика:'), FW.creationChooser());
  };

  const PLACES = {
    brand: () => FW.brandMenu.open(by('brand-new')),
    topic: () => FW.canvas.point('add:topic'),
    phone: () => FW.canvas.point('add:phone'),
    channel: () => FW.createMenu.open('Канал'),
    video: () => FW.createMenu.open('Відео')
  };
  // Shows where a thing is created: the entry gets the focus, the card on the schema lights up.
  FW.showPlace = kind => {
    FW.closeAll();
    PLACES[kind]();
  };
  FW.placeButton = kind => btn('Показати, де додати', () => FW.showPlace(kind), 'target');
})();
