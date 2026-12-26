'use strict';
// The form «Новий бренд»: a human name, the audience and the creative rules. The core makes the code of the brand itself.
(() => {
  const { el, box } = FW;

  // The usual market of every language. The first four are the ready buttons of the form.
  const MARKETS = {
    'en-US': ['US', 'America/New_York'], 'en-GB': ['UK', 'Europe/London'], 'de-DE': ['DE', 'Europe/Berlin'], 'fr-FR': ['FR', 'Europe/Paris'],
    'es-ES': ['ES', 'Europe/Madrid'], 'pl-PL': ['PL', 'Europe/Warsaw'], 'uk-UA': ['UA', 'Europe/Kyiv'], 'pt-BR': ['BR', 'America/Sao_Paulo']
  };
  const LANGS = Object.keys(MARKETS), READY = LANGS.slice(0, 4), OTHER = 'other';
  const COUNTRIES = { US: 'США', UK: 'Британія', DE: 'Німеччина', FR: 'Франція' };
  // «Англійська», or «Англійська (Британія)» when the country of the audience is another one.
  const speech = (lang, country) => {
    const [name, region] = FW.label(lang).split(' · ');
    return region && MARKETS[lang][0] !== country ? `${name} (${region})` : name;
  };

  // Who watches: a ready market sets everything at once, «Інша» opens the code of the country and the time zone.
  function audience() {
    let market = READY[0];
    const language = FW.select('language', LANGS, market, { required: true });
    const country = FW.input(null, MARKETS[market][0], { required: true, maxlength: 2, pattern: '[A-Za-z]{2}', placeholder: 'UA', autocomplete: 'off' });
    const zone = FW.input(null, MARKETS[market][1], { required: true, placeholder: 'Europe/Kyiv', autocomplete: 'off' });
    const own = [country, zone], edited = new Set();
    own.forEach(input => input.addEventListener('input', () => edited.add(input)));
    const manual = FW.fields(FW.field('Код країни', country, 'Дві латинські літери'), FW.field('Часовий пояс', zone, 'Напр. Europe/Kyiv'));
    const hint = el('p', { class: 'brand-market', role: 'status' });
    const details = box('brand-market-host');

    function sync() {
      if (market === OTHER) {
        // The usual market of the language, until the person writes another one.
        own.forEach((input, i) => { if (!edited.has(input)) input.value = MARKETS[language.value][i]; });
        if (!manual.isConnected) details.replaceChildren(manual);
        return;
      }
      const [code, timezone] = MARKETS[market];
      hint.textContent = [speech(language.value, code), COUNTRIES[code], timezone].join(' · ');
      if (!hint.isConnected) details.replaceChildren(hint);
    }
    const pick = FW.studioKit.segmented('Для глядачів з', [...READY.map(lang => [lang, MARKETS[lang][0]]), [OTHER, 'Інша']], market, next => {
      market = next;
      if (next !== OTHER) language.value = next;
      sync();
    });
    pick.classList.add('brand-geo');
    language.addEventListener('change', sync);
    details.append(hint);
    sync();
    return {
      nodes: [box('field', el('span', { class: 'brand-geo-title' }, 'Для глядачів з'), pick, details), FW.field('Мова', language)],
      read() {
        const [code, timezone] = market === OTHER ? own.map(input => input.value.trim()) : MARKETS[market];
        return { language: language.value, market_country: code.toUpperCase(), target_timezone: timezone };
      }
    };
  }

  FW.brandForm = (onDone = b => FW.openNode('brand:' + b.id)) => {
    const viewers = audience();
    const [length, call, approval] = FW.policyFields({ target_duration_preset: 'short_40s', cta_rotation_mode: 'ratio_80_20', auto_approve_policy: 'manual' });
    const d = FW.drawer('Новий бренд');
    const FIELDS = ['name', 'niche', 'persona_prompt', 'custom_instruction', 'cta_text', 'offer_url', 'target_duration_preset', 'cta_rotation_mode', 'auto_approve_policy'];
    FW.form(d, 'Створити', async v => {
      const values = Object.fromEntries(FIELDS.map(key => [key, v[key] || '']));
      const created = await FW.send('brands', { ...values, ...viewers.read(), auto_approve: v.auto_approve_policy === 'qc_pass' }, 'Бренд створено');
      return { afterClose: () => onDone(created) };
    },
    FW.field('Назва', FW.input('name', '', { required: true, placeholder: 'Field Notes', autocomplete: 'off' })),
    FW.field('Про що відео', FW.input('niche', '', { required: true, placeholder: 'Подорожі' })),
    ...viewers.nodes,
    FW.fields(length, approval),
    FW.advanced(
      FW.field('Стиль сценарію', FW.area('persona_prompt', '', 2, { placeholder: 'Лаконічний оглядач' })),
      FW.field('Додаткові правила', FW.area('custom_instruction', '', 2, { maxlength: 400, placeholder: 'Без сленгу, ціни лише в доларах' }), 'Діють для кожного сценарію бренду'),
      call, FW.fields(FW.field('Текст заклику', FW.input('cta_text')), FW.field('Посилання', FW.input('offer_url', '', { type: 'url', placeholder: 'https://…' })))));
    FW.enhanceSelects?.(d.body);
  };
})();
