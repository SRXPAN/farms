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
      'Режим 80/20 додає посилання лише до кожного п’ятого відео для кращого охоплення.'
    ],
    auto_approve_policy: [
      'Схвалення відео',
      { manual: FW.label('manual'), qc_pass: FW.label('qc_pass') },
      'Автоматичне схвалення одразу передає ролики з пройденим QC у чергу публікацій.'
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

  FW.policyEditor = (kind, id, current = {}, inherit = null, onSaved = null) => {
    if (typeof inherit === 'function') {
      onSaved = inherit;
      inherit = null;
    }
    if (!inherit && current?.inherit) inherit = current.inherit;
    const bar = box('policy-bar', FW.policyFields(current, inherit));
    const inputs = [...bar.querySelectorAll('select')];
    let saved = inputs.map(x => x.value);

    bar.addEventListener('change', async () => {
      const payload = Object.fromEntries(inputs.map(x => [x.name, x.value]));
      inputs.forEach(x => { x.disabled = true; });
      try {
        await FW.send(kind + '/' + id + '/policy', payload, 'Політику збережено. Діє для нових відео', 'PUT');
        saved = inputs.map(x => x.value);
        onSaved?.(payload);
      } catch (err) {
        inputs.forEach((x, i) => { x.value = saved[i]; });
        FW.toast(FW.errorText(err), 'bad');
      } finally {
        inputs.forEach(x => { x.disabled = false; });
      }
    });
    return bar;
  };

  FW.ctaSlotNote = brand => {
    if (!brand || brand.cta_rotation_mode !== 'ratio_80_20') return null;
    const slot = ((brand.cta_slot || 0) % 5) + 1;
    if (!brand.cta_text && !brand.offer_url) {
      return small('Ротація 80/20: наступний ролик ' + slot + ' з 5 (додайте CTA-текст або Offer URL у бренд, щоб активувати посилання).');
    }
    return small('Ротація 80/20: наступний ролик ' + slot + ' з 5 · посилання додається у кожному 5-му.');
  };
})();
