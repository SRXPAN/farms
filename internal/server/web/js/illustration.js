'use strict';
// One ready picture of the owner for a topic. The basis for its use is asked together with the file, and the
// video always calls such a picture an illustration.
(() => {
  const { box } = FW;
  FW.illustrationForm = (topic, reload) => {
    const K = FW.studioKit, d = FW.drawer('Власна ілюстрація');
    d.body.append(K.note('Завантаження…'));
    FW.get('rights/kinds').then(kinds => {
      let kind = kinds[0][0];
      const file = FW.input('file', '', { type: 'file', accept: '.png,.jpg,.jpeg,.webp,image/png,image/jpeg,image/webp', required: true });
      const proof = FW.input('proof', '', { maxlength: 500, placeholder: 'https:// або номер договору' }), proofField = FW.field('Доказ', proof), problem = box('stack');
      problem.setAttribute('role', 'alert');
      const paint = () => { proof.required = kind !== 'own'; proofField.querySelector('label').textContent = kind === 'own' ? 'Доказ, якщо є' : 'Доказ'; };
      paint();
      FW.form(d, 'Додати', async () => {
        const body = new FormData();
        body.append('kind', kind);
        body.append('proof', proof.value.trim());
        body.append('file', file.files[0]);
        problem.replaceChildren();
        const res = await fetch('/api/topics/' + encodeURIComponent(topic.id) + '/illustration', { method: 'POST', headers: { 'X-Factory-UI': '1' }, body });
        const reply = await res.json().catch(() => null);
        if (!res.ok) {
          problem.replaceChildren(FW.callout(reply?.error || 'Не вдалося додати ілюстрацію', 'bad'));
          return false;
        }
        FW.toast('Ілюстрацію додано. Оберіть її в потрібній сцені');
        await reload();
        return { refresh: false };
      }, FW.field('Зображення PNG, JPG або WebP, до 20 МБ', file),
      K.choices('Підстава', kinds.map(([value, title]) => ({ value, title })), kind, v => { kind = v; paint(); }, { columns: 2 }), proofField,
      K.note('У відео буде підпис «Ілюстрація»'), problem);
    }).catch(e => d.body.replaceChildren(FW.callout(FW.errorText(e), 'bad')));
  };
})();
