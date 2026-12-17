'use strict';
// Inspector panel of the feedback loop: reach, money, hooks and the Shield.
(() => {
  const { el, box, btn, primary, badge, small, pill, data: D } = FW;

  FW.inspectors.analytics = {
    idle: n => n.data && D.analytics?.videos?.length ? 'Результати повертаються у сценарії: вдалі сюжети частіше стають новими відео.' : 'Аналітика запрацює після першої публічної публікації.',
    actions: () => [primary('Оновити метрики', () => FW.act('metrics/collect', {}, 'Збір статистики запущено'), 'refresh'),
      btn('Докладно', () => FW.go('analytics'), 'chart')],
    body() {
      const data = D.analytics || {};
      const videos = (data.videos || []).filter(v => FW.inBrand(v.brand_id));
      const total = (key, known = v => v[key] != null) => videos.some(known) ? FW.num(FW.sum(videos.filter(known), key)) : '—';
      const money = FW.finances(D.economics);
      const tile = (name, value) => box('gauge', small(name), el('strong', {}, value));
      const top = videos.filter(v => v.views != null).sort((a, b) => b.views - a.views).slice(0, 5);
      const guarded = (data.accounts || []).filter(a => FW.inBrand(FW.accountBrand(a.id)));
      const variants = new Map((D.publications || []).map(p => [p.id, p.variant_id]));
      return [
        box('gauges', tile('Перегляди', total('views')), tile('Лайки', total('likes')), tile('Кліки', total('clicks', v => v.clicks_known)),
          tile('Дохід', FW.money(money.income)), tile('Витрати', FW.money(money.cost)), tile('Прибуток', FW.money(money.profit))),
        FW.brand && small('Гроші показано за всією фермою.'),
        FW.section('Перегляди за 14 днів · уся ферма', videos.some(v => v.views != null) ? FW.trend(data.days) : small('Графік з’явиться після перших вимірів.')),
        FW.section('Найкращі відео', top.length ? box('lines', top.map(v => FW.rowLine(FW.logo(v.platform, 16), v.angle || v.topic || v.brand, v.handle + ' · ' + FW.date(v.published_at),
          box('row', pill(FW.num(v.views) + ' пер.', 'blue'), variants.has(v.id) && FW.ib('Відкрити відео', 'play', () => FW.studio(variants.get(v.id), v.id)))))) : small('Поки немає вимірів.')),
        FW.section('Захист Shield', guarded.length ? box('lines', guarded.map(a => FW.rowLine(FW.logo(a.platform, 16), a.handle,
          a.health_status === 'HEALTHY' ? 'Охоплення в нормі' : FW.label(a.reason, 'Падіння охоплення') + (a.cooldown_until ? ', пауза до ' + FW.when(a.cooldown_until) : ''),
          a.health_status === 'HEALTHY' ? badge('HEALTHY', 'У нормі') : btn('Зняти паузу', () => FW.resetShield(a), 'shield', 'small')))) : small('Каналів ще немає.'))];
    }
  };
  FW.resetShield = async a => {
    if (!await FW.confirm('Зняти захисну паузу?', `Дозволити автопублікацію для ${a.handle} за чинним розкладом?`, 'Зняти паузу')) return;
    await FW.act('accounts/' + a.id + '/reset-shield', {}, 'Захисну паузу знято');
  };
})();
