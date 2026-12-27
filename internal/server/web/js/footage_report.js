'use strict';
// Studio «Кадри»: is there enough footage for the next video, whose rights are not settled, which scenes
// of the newest text still have no picture. Everything is counted by the core.
(() => {
  const { el, box } = FW;
  const STATES = { ok: ['Є кадр', 'ok'], review: ['Перевірте', 'warn'], short: ['Замало секунд', 'warn'], missing: ['Немає кадру', 'bad'] };
  const sec = n => FW.num(n) + ' с';
  const row = (label, value, tone) => box('u2-summary-row', el('dt', {}, label), el('dd', { class: tone || null }, value));

  FW.sceneState = pick => pick?.by === 'stage' ? ['Намальовано', 'ok'] : STATES[pick?.state] || ['Ще не обрано', ''];
  FW.footageReport = (topic, reload) => {
    const K = FW.studioKit, host = box('stack');
    const draw = r => {
      const lack = r.short_clean_sec > 0 ? ['Бракує ' + sec(r.short_clean_sec), 'bad'] : r.short_fresh_sec > 0 ? ['Нових бракує ' + sec(r.short_fresh_sec), 'warn']
        : r.to_reserve_sec > 0 ? ['До запасу ' + sec(r.to_reserve_sec), 'warn'] : ['Достатньо', 'ok'];
      const stock = K.group('Запас на наступне відео', el('dl', { class: 'u2-summary', 'aria-label': 'Запас кадрів у секундах' },
        row('Потрібно', sec(r.target_sec)), row('Можна використати', sec(r.clean_sec)), row('Ще не показували', sec(r.fresh_sec)), row('Стан', ...lack)));
      const rights = r.rights.length > 0 && K.group('Права не підтверджено · ' + r.rights.length, K.note('Автоматично ці кадри не беруться'),
        el('ul', { class: 'fr-list' }, r.rights.slice(0, 8).map(s => el('li', {}, box('fr-text', el('span', { class: 'ellipsis', title: s.title }, s.title),
          el('small', {}, FW.count(s.shots, 'кадр', 'кадри', 'кадрів') + ' · ' + sec(s.sec))), FW.footageRights.button(s.shot_id, s.rights, reload)))),
        r.rights.length > 8 && K.note('І ще джерел: ' + (r.rights.length - 8)));
      const ready = r.scenes.filter(s => s.state === 'ok').length;
      const scenes = r.scenes.length > 0 && K.group('Сцени відео · ' + ready + ' з ' + r.scenes.length, el('ol', { class: 'fr-list' }, r.scenes.map(s => {
        const [text, tone] = FW.sceneState(s);
        return el('li', {}, el('button', { type: 'button', class: 'fr-scene', onclick: () => FW.sceneInspector({ variant: r.variant_id, scene: s.scene, changed: reload }) },
          el('strong', {}, s.scene), box('fr-text', el('span', { class: 'ellipsis', title: s.text }, s.text), el('small', {}, s.by === 'stage' ? 'без кадру · ' + sec(s.sec) : FW.num(s.have_sec) + ' з ' + sec(s.sec))), FW.pill(text, tone)));
      })));
      host.replaceChildren(...[stock, scenes, rights].filter(Boolean));
    };
    FW.get('topics/' + encodeURIComponent(topic.id) + '/footage').then(draw).catch(error => host.replaceChildren(FW.callout(FW.errorText(error), 'bad')));
    return host;
  };
})();
