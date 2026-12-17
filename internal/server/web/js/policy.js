'use strict';
// Rules of new videos: length, call to action and approval. A topic may inherit them from its brand.
(() => {
  const { box, small } = FW;
  const SETTINGS = {
    target_duration_preset: ['Тривалість', ['short_40s', 'rewards_70s']],
    cta_rotation_mode: ['Заклик', ['ratio_80_20', 'always', 'off']],
    auto_approve_policy: ['Схвалення', ['manual', 'qc_pass']]
  };
  const choices = (name, inherit) => [...(inherit ? [['', 'Як у бренду · ' + FW.label(inherit[name], '')]] : []), ...SETTINGS[name][1].map(id => [id, FW.label(id)])];

  FW.policyFields = (current = {}, inherit = null) => Object.entries(SETTINGS).map(([name, [label]]) =>
    FW.field(label, FW.select(name, choices(name, inherit), current[name] || '')));

  // Saved on change. Quick mode shows the length only.
  FW.policyEditor = (kind, current, inherit = null, quick = false) => {
    const bar = quick ? box('policy-quick', FW.select('target_duration_preset', choices('target_duration_preset', inherit), current.target_duration_preset || '', { 'aria-label': 'Тривалість' }))
      : box('stack', FW.policyFields(current, inherit));
    const inputs = [...bar.querySelectorAll('select')];
    bar.addEventListener('change', async () => {
      const payload = Object.fromEntries(Object.keys(SETTINGS).map(key => [key, current[key] || '']));
      inputs.forEach(input => { payload[input.name] = input.value; input.disabled = true; });
      try {
        await FW.send(kind + '/' + encodeURIComponent(current.id) + '/policy', payload, 'Збережено', 'PUT');
        Object.assign(current, payload);
        if (!quick) await FW.refresh();
      } catch (error) {
        inputs.forEach(input => { input.value = current[input.name] || ''; });
        FW.toast(FW.errorText(error), 'bad');
      } finally {
        inputs.forEach(input => { input.disabled = false; });
      }
    });
    if (kind === 'brands' && current.cta_rotation_mode === 'ratio_80_20') {
      bar.append(small(current.cta_text || current.offer_url ? `Наступне: ${(current.cta_slot || 0) % 5 + 1} з 5` : 'Немає тексту або посилання заклику'));
    }
    return bar;
  };
})();
