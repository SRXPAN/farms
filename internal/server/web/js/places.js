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
