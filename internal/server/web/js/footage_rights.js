'use strict';
// Rights of footage: what the page of a source allows and what the owner confirmed for this brand.
// One decision covers every shot cut from the same source.
(() => {
  const { el, box } = FW;
  const path = id => 'shots/' + encodeURIComponent(id) + '/rights';
  const tone = p => p.allowed ? 'ok' : 'warn';
  const NOTES = { own: 'Знято вами', contract: 'Лист чи договір', press: 'Офіційні, для медіа', license: 'Покупка на стоці' };

  function openRights(id, done) {
    const d = FW.drawer('Права на кадри');
    d.body.append(FW.studioKit.note('Завантаження…'));
    FW.get(path(id)).then(r => draw(d, id, r, done)).catch(error => d.body.replaceChildren(FW.callout(FW.errorText(error), 'bad')));
  }
  function draw(d, id, r, done) {
    const K = FW.studioKit, g = r.grant && r.grant.kind !== 'denied' ? r.grant : null;
    let kind = g?.kind || 'own';
    d.body.replaceChildren();
    const proof = FW.input('proof', g?.proof || '', { maxlength: 500, placeholder: 'https:// або номер договору' });
    const proofField = FW.field('Доказ', proof);
    const paint = () => { proof.required = kind !== 'own'; proofField.querySelector('label').textContent = kind === 'own' ? 'Доказ, якщо є' : 'Доказ'; };
    const cards = K.choices('Підстава', r.kinds.map(([value, title]) => ({ value, title, note: NOTES[value] })), kind, v => { kind = v; paint(); }, { columns: 2 });
    const checks = r.platforms.map(p => el('label', { class: 'check' }, FW.input('platform', p, { type: 'checkbox', checked: !g?.platforms?.length || g.platforms.includes(p) }), FW.label(p)));
    const credit = FW.input('attribution', 'yes', { type: 'checkbox', checked: Boolean(g?.attribution) });
    paint();
    const change = (body, text) => async () => {
      await FW.send(path(id), body, text, 'PUT');
      d.close();
      await done?.();
    };
    FW.form(d, 'Зберегти', async (_, form) => {
      const picked = [...d.body.querySelectorAll('input[name="platform"]')].filter(x => x.checked).map(x => x.value);
      if (checks.length && !picked.length) throw Error('Виберіть хоча б одну платформу');
      await FW.send(path(id), { kind, proof: proof.value.trim(), platforms: picked.length === checks.length ? [] : picked, attribution: credit.checked }, 'Права збережено', 'PUT');
      await done?.();
      return { refresh: false };
    },
    FW.callout([r.permit.title, r.permit.reason].filter(Boolean).join(': ') + ' · ' + FW.count(r.shots, 'кадр', 'кадри', 'кадрів') + ' із цього джерела', r.permit.allowed ? '' : 'warn'),
    r.license && el('small', { class: 'muted' }, 'Умови на сторінці: ' + r.license), cards, proofField,
    checks.length > 0 && el('div', { class: 'stack', role: 'group', 'aria-label': 'Де можна публікувати' }, el('span', { class: 'ns-label' }, 'Де можна публікувати'), checks),
    el('label', { class: 'check' }, credit, 'Вказувати автора в підписі'));
    d.foot.prepend(...[r.grant && FW.btn('За умовами сторінки', change({ kind: '' }, 'Рішення скасовано'), 'reset', 'ghost'),
      r.grant?.kind !== 'denied' && FW.btn('Заборонити', change({ kind: 'denied' }, 'Кадри цього джерела заборонено'), 'lock', 'danger')].filter(Boolean));
  }

  // The state of the rights as a button. It reads them itself when nobody has given them.
  FW.footageRights = { open: openRights, tone,
    button: (id, permit, done) => FW.btn(permit.title, () => openRights(id, done), permit.allowed ? 'check' : 'alert', 'small ar-state' + (permit.allowed ? '' : ' warn'),
      { title: permit.reason || 'Змінити права' }),
    line: (id, done) => {
      const host = el('span');
      const load = () => FW.get(path(id)).then(r => host.replaceChildren(FW.footageRights.button(id, r.permit, async () => { await load(); await done?.(); }))).catch(() => {});
      load();
      return host;
    } };
})();
