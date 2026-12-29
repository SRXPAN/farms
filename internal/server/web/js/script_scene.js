'use strict';
// The picture of one scene: the line, the idea behind it, the recommended shot with its reason, the
// alternatives and one more search. The text, its approval and the voice stay as they are.
(() => {
  const { el, box, icon } = FW;
  const PATH = 'studio/script/footage';
  const KINDS = { event: 'Запис самої події', archive: 'Архівний запис', illustration: 'Ілюстрація', reconstruction: 'Реконструкція', scheme: 'Схема або цифри', host: 'Пояснення ведучого' };
  const LABELS = { illustration: 'Ілюстрація', archive: 'Архів', reconstruction: 'Реконструкція' };
  const sec = n => FW.num(Math.round(n * 10) / 10) + ' с';
  // A thumbnail may be gone while the clip still works.
  const image = (id, media) => media?.[id]?.has_thumb ? el('img', { src: '/media/shot/' + encodeURIComponent(id) + '/thumb', alt: '', loading: 'lazy' }) : box('fr-bare', icon('film', 20));
  const labelOf = p => p?.label && LABELS[p.label] + (p.label === 'archive' && p.year ? ', ' + p.year : '');

  // One line under a scene in the list of the studio.
  FW.sceneLine = (scene, open) => {
    const p = scene?.pick, [state, tone] = FW.sceneState(p);
    if (!p) return null;
    return el('button', { type: 'button', class: 'fr-line', title: 'Відкрити кадри сцени', onclick: open }, FW.pill(state, tone),
      el('small', {}, [p.reason, labelOf(p) && 'у відео буде підпис «' + labelOf(p) + '»'].filter(Boolean).join(' · ')));
  };

  const wanted = v => {
    const n = v.need || {}, rows = [['Що показати', v.visual], ['Вид кадру', KINDS[n.kind]], ['У кадрі', (n.objects || []).join(', ')], ['Дія', n.action], ['Місце', n.place],
      ['Час', n.time], ['Не показувати', (n.avoid || []).join(', ')], ['Якщо немає', n.kind === 'illustration' ? '' : n.similar ? 'Можна схожий кадр із підписом' : 'Схожий кадр не підходить']];
    return el('dl', { class: 'tx-promise' }, rows.filter(([, text]) => text).map(([name, text]) => [el('dt', {}, name), el('dd', {}, text)]));
  };

  FW.sceneInspector = ({ variant, scene, changed }) => {
    const K = FW.studioKit, d = FW.drawer('Кадр сцени ' + scene, 'fr-inspector');
    const query = '?' + new URLSearchParams({ variant, scene });
    let view = null, own = false, mine = false, error = '';
    const order = extra => ({ variant_id: variant, revision: view.revision, scene, ...extra });
    const load = async () => { view = await FW.get(PATH + query); draw(); };
    const after = async () => { await load(); await changed?.(); };

    const put = async id => {
      try {
        await FW.send(PATH, order({ shot_id: id, own }), 'Кадр замінено. Текст і озвучка лишилися', 'PUT');
        error = '';
      } catch (e) {
        error = FW.errorText(e); // somebody else changed the script: show its fresh state
      }
      await after();
    };
    const find = async () => {
      error = '';
      mine = true;
      try {
        await FW.send(PATH + '/find', order({}), 'Шукаємо кадри для сцени ' + scene);
      } catch (e) {
        mine = false;
        error = FW.errorText(e);
        await load();
      }
      draw();
    };
    const choice = c => {
      const now = view.pick?.shot === c.shot_id, state = c.state === 'ok' ? 'ok' : c.state === 'review' ? 'warn' : '';
      const where = !now && c.scene > 0 && 'уже в сцені ' + c.scene;
      return el('li', { class: 'fr-choice', 'aria-current': now ? 'true' : null }, image(c.shot_id, view.media),
        box('fr-text', el('strong', { class: 'ellipsis', title: c.title }, c.title), el('small', { class: state }, where || c.reason || 'підходить'),
          el('small', {}, [sec(c.sec), c.score != null && 'збіг ' + FW.num(Math.round(c.score * 100) / 100)].filter(Boolean).join(' · '))),
        box('fr-acts', FW.footageRights.button(c.shot_id, c.rights, after),
          now ? FW.pill('У відео', 'ok') : FW.btn('Взяти', () => put(c.shot_id), 'check', 'small', { why: !view.revision ? 'Кадр змінюють у незмонтованому тексті' : c.scene > 0 ? 'Кадр уже в сцені ' + c.scene : !c.usable ? c.reason || 'Кадр не підходить цій сцені' : FW.whyBusy() })));
    };
    function draw() {
      if (!view || !d.dialog.open) return;
      const p = view.pick, [state, tone] = FW.sceneState(p), busy = Boolean(FW.run?.running), first = p?.shot || view.choices.find(c => c.state === 'ok' && !c.scene)?.shot_id;
      const rest = view.choices.filter(c => c.shot_id !== first), top = view.choices.find(c => c.shot_id === first);
      const mark = FW.input('own', 'yes', { type: 'checkbox', checked: own, onchange: e => { own = e.target.checked; } });
      d.body.replaceChildren(...[
        el('p', { class: 'fr-words' }, view.narration), wanted(view),
        error && FW.callout(error, 'bad'), !view.revision && FW.callout('Відео вже заплановане або монтується, кадр змінити не можна', 'warn'),
        K.group('Рекомендований кадр', box('st-row', FW.pill(state, tone), el('small', {}, p?.by === 'stage' ? 'сцена ' + sec(view.sec) + ' · кадр не потрібен' : p ? 'є ' + sec(p.have_sec) + ' · сцена ' + sec(view.sec) + ' · із запасом ' + sec(view.want_sec) : 'сцена ' + sec(view.sec))),
          p?.reason && K.note(p.reason, tone === 'ok' ? '' : 'warn'), labelOf(p) && K.note('У відео буде підпис «' + labelOf(p) + '»'),
          top ? el('ul', { class: 'fr-list' }, choice(top)) : p?.shot ? box('fr-choice', image(p.shot, view.media)) : p?.by !== 'stage' && K.note('У бібліотеці немає кадру, який пояснює цю сцену')),
        K.group('Інші кадри', rest.length ? el('ul', { class: 'fr-list' }, rest.map(choice)) : K.note('Інших кадрів немає')),
        view.need?.kind !== 'illustration' && rest.length > 0 && el('label', { class: 'check' }, mark, 'Кадр, який я беру, показує саму подію')
      ].filter(Boolean));
      d.foot.replaceChildren(FW.btn('Вигляд сцени', () => FW.stageEditor({ variant, scene, changed: after }), 'user', '', { title: 'Кадр, ведучий, схема або реакція' }), FW.btn(busy && mine ? 'Шукаємо…' : 'Знайти інший', find, 'search', 'tonal', {
        why: busy ? 'Ферма зайнята: ' + FW.job(FW.run) : !view.revision && 'Відео вже заплановане або монтується, кадр змінити не можна', title: 'Один додатковий пошук лише для цієї сцени' }));
    }
    d.body.append(K.note('Завантаження…'));
    d.cleanup(FW.on('run', async run => {
      if (run.running || !mine) return draw();
      mine = false;
      if (run.error) error = FW.errorText(Error(run.error));
      await after().catch(() => {});
    }));
    load().catch(e => d.body.replaceChildren(FW.callout(FW.errorText(e), 'bad')));
  };
})();
