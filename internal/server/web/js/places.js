'use strict';
// One home for every kind of creation. A brand is added in the brand menu on the left, a topic and a phone by their
// cards on the schema, everything else in «Створити». Other screens never open a form of their own: they lead here.
(() => {
  const { by, el, btn, data: D } = FW;

  // Exactly the kinds without a card «+» on the schema. Feeds, donors and imports live in the studio «Джерела».
  FW.createItems = () => [
    ['videos', 'Відео', () => FW.videoForm()], ['channels', 'Канал', () => FW.accountForm()],
    ['globe', 'Офер', () => FW.offerQuickForm()], ['chain', 'Проксі', () => FW.proxyQuickForm()]
  ];
  // The palette finds every kind by name and opens the same forms.
  FW.creations = () => [...FW.createItems(), ['bulb', 'Тема', () => FW.topicForm()], ['layers', 'Бренд', () => FW.brandForm()], ['phone', 'Телефон', () => FW.scanForm()]];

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

  // ---------- «Створити» → «Відео» ----------
  FW.videoForm = async () => {
    await FW.load('topics brands');
    const topics = (D.topics?.topics || []).filter(t => FW.inBrand(t.brand_id));
    const d = FW.drawer('Нове відео');
    if (!topics.length) {
      d.body.append(FW.callout('Відео робиться за темою. Додайте першу тему на схемі, у ноді «Ідеї».', '', 'bulb'));
      d.foot.append(btn('Закрити', d.close), FW.placeButton('topic'));
      return;
    }
    const many = new Set(topics.map(t => t.brand_id)).size > 1;
    const topic = FW.select('topic_id', topics.map(t => [t.id, many ? t.query + ' · ' + FW.brandName(t.brand_id) : t.query]), topics[0].id, { required: true });
    const chosen = () => topics.find(t => t.id === topic.value);
    // By steps the person reads the text and picks the voice. Alone the program does everything up to the review.
    const alone = btn('Зробити без моєї участі', async () => {
      await FW.act('topics/' + encodeURIComponent(chosen().id) + '/make', {}, 'Відео вже робиться');
      d.close();
    }, 'bolt');
    FW.form(d, 'Зробити відео', async () => {
      const picked = chosen();
      return { refresh: false, afterClose: () => FW.startVideo(picked) };
    },
    FW.field('Тема', topic),
    el('p', {}, 'Програма знайде кадри й напише текст. Ви перевірите його та виберете голос.'),
    FW.section('Або без ваших кроків', el('p', {}, 'Програма сама вибере голос і змонтує відео. Ви побачите його вже готовим.'), alone));
    const busy = Boolean(FW.run?.running);
    if (busy) {
      d.body.prepend(FW.callout('Програма зараз працює: ' + FW.job(FW.run) + '. Наступне відео можна почати, щойно вона закінчить.', 'warn', 'info'));
      for (const b of [alone, d.foot.querySelector('.primary')]) b.disabled = true;
    }
    FW.enhanceSelects?.(d.body);
  };
})();
