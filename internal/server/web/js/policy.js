'use strict';
(() => {
  const { box, small } = FW;

  const SETTINGS = {
    target_duration_preset: [
      'Тривалість відео',
      { short_40s: FW.label('short_40s'), rewards_70s: FW.label('rewards_70s') },
      'Визначає обсяг сценарію та кількість сцен для нових роликів.'
    ],
    cta_rotation_mode: [
      'Заклик до дії (CTA)',
      { ratio_80_20: FW.label('ratio_80_20'), always: FW.label('always'), off: FW.label('off') },
      'Перші чотири відео виходять без реклами. У п’ятому буде ваш заклик або посилання.'
    ],
    auto_approve_policy: [
      'Схвалення відео',
      { manual: FW.label('manual'), qc_pass: FW.label('qc_pass') },
      'Після перевірки якості ферма зможе планувати вихід відео без вашої участі.'
    ]
  };

  FW.policyFields = (current = {}, inherit = null) =>
    Object.entries(SETTINGS).map(([name, [label, options, hint]]) => {
      const choices = Object.entries(options);
      if (inherit) {
        const inherited = options[inherit[name]] || FW.label(inherit[name], '');
        choices.unshift(['', 'Як у бренду · ' + inherited]);
      }
      return FW.field(label, FW.select(name, choices, current?.[name] || ''), hint);
    });

  FW.policyEditor = (kind, current, inherit = null, quick = false) => {
    const fields = FW.policyFields(current, inherit);
    const bar = box(quick ? 'quick-policy' : 'policy-bar stack', quick ? fields[0] : fields);
    const inputs = [...bar.querySelectorAll('select')];
    const keys = Object.keys(SETTINGS);
    bar.addEventListener('change', async () => {
      const payload = Object.fromEntries(keys.map(key => [key, current[key] || '']));
      inputs.forEach(input => { payload[input.name] = input.value; input.disabled = true; });
      try {
        await FW.send(kind + '/' + encodeURIComponent(current.id) + '/policy', payload,
          'Правила збережено. Вони діють для нових відео.', 'PUT');
        Object.assign(current, payload);
        const note = bar.querySelector('.rotation');
        if (note) note.replaceChildren(...[FW.ctaSlotNote(current)].filter(Boolean));
        if (!quick) FW.refresh();
      } catch (error) {
        inputs.forEach(input => { input.value = current[input.name] || ''; });
        FW.toast(FW.errorText(error), 'bad');
      } finally {
        inputs.forEach(input => { input.disabled = false; });
      }
    });
    if (!quick) {
      if (kind === 'brands') bar.append(box('rotation', FW.ctaSlotNote(current)));
      bar.append(small('Зміни зберігаються одразу й діють для нових відео.'));
    }
    return bar;
  };

  FW.ctaSlotNote = brand => {
    if (!brand || brand.cta_rotation_mode !== 'ratio_80_20') return null;
    const slot = ((brand.cta_slot || 0) % 5) + 1;
    if (!brand.cta_text && !brand.offer_url) {
      return small('Бренд не має тексту заклику або посилання. Відео виходитимуть без реклами.');
    }
    return small('Наступне відео — ' + slot + ' з 5. Посилання додається до п’ятого.');
  };
})();
