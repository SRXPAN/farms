'use strict';
// «Захист ключів»: where the keys of this farm lie, how to protect them, give them to the background service and go back.
(() => {
  const { el, box, btn, data: D } = FW;

  FW.vaultPanel = () => {
    const host = box('stack');
    const node = el('section', { class: 'sys-card vault-panel', 'data-key': 'keys', 'data-check': 'keys', tabindex: -1 }, FW.panelHead({ title: 'Захист ключів', glyph: 'lock' }), host);
    const act = async (action, title) => {
      const reply = await FW.send('vault', { action }, r => title || r.message);
      if (D.integrations) D.integrations = { ...D.integrations, vault: reply.vault };
      await FW.connections.load();
      FW.load('info').then(() => FW.emit('health')).catch(() => {});
    };
    const protect = v => [
      FW.callout(FW.count(v.open, 'ключ лежить', 'ключі лежать', 'ключів лежать') + ' відкритим текстом у файлі налаштувань. Його може прочитати будь-яка програма або людина за цим комп’ютером.', 'warn'),
      el('p', {}, 'Windows зашифрує ключі для вашого облікового запису. Програма звірить перенесене з оригіналом і лише тоді зітре відкриту копію. Повернути все назад можна тут само.'),
      FW.row(btn('Захистити ключі', () => act('protect'), 'lock', 'tonal'))];
    const closed = v => [
      FW.callout(v.closed.charAt(0).toUpperCase() + v.closed.slice(1), 'bad'),
      el('p', {}, v.damaged ? 'Введіть ключі заново. Пошкоджений файл лишиться поруч, програма його не видаляє.'
        : 'Увійдіть у Windows під обліковим записом, у якому додавали ключі, або введіть їх заново. Старий файл збережеться для його власника.'),
      FW.row(btn('Ввести ключі заново', async () => {
        if (await FW.confirm('Почати з порожнього сховища?', 'Усі підключення з ключами вимкнуться, доки ви не введете ключі ще раз. Відео, канали й розклад лишаться.', 'Почати заново', true)) await act('start-over');
      }, null, 'tonal'))];
    const back = async () => {
      if (await FW.confirm('Повернути ключі у відкритий файл?', 'Ключі знову лежатимуть звичайним текстом у файлі налаштувань. Це потрібно лише для старішої версії програми.', 'Повернути', true)) await act('unprotect');
    };
    // A service of Windows and a task without a session run as somebody else and cannot open the keys of the owner.
    const service = v => {
      const headless = D.maintenance?.autostart?.headless;
      if (!headless && !v.service) return null;
      return box('split', box('grow', el('strong', {}, 'Доступ для фонової служби'),
        FW.small(v.service ? 'Служба читає власну зашифровану копію. Її можуть відкрити також адміністратори цього комп’ютера.'
          : 'Ферма працює як служба Windows без вашого входу. Без цього дозволу вона не запуститься.')),
      FW.switcher('Доступ для фонової служби', v.service, on => act(on ? 'service-on' : 'service-off')));
    };
    const kept = v => [
      el('p', {}, 'Ключі зашифровано для вашого облікового запису Windows. Їх немає в налаштуваннях, резервних копіях, журналі й діагностиці.'),
      service(v), FW.detail('Повернення до відкритого файла', el('p', {}, 'Старіші версії програми не вміють читати захищені ключі.'), FW.row(btn('Повернути ключі у файл', back, null, 'small')))];
    const empty = () => [el('p', {}, 'Ключів ще немає. Коли ви додасте перший, Windows зашифрує його для вашого облікового запису.')];

    node.paint = () => {
      const v = D.integrations?.vault;
      node.hidden = !v || !v.supported;
      if (node.hidden) return;
      node.dataset.state = v.closed || v.open ? 'ask' : 'calm';
      FW.sys.keep(host, [v, D.maintenance?.autostart?.headless], () => (v.closed ? closed(v) : v.open ? protect(v) : v.used ? kept(v) : empty()).filter(Boolean));
    };
    return node;
  };
})();
