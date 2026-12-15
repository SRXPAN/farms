'use strict';
// Monetization settings shared by brands and topics, and the verdict badges of a video.
(function () {
  const { el, api } = FW;
  const SETTINGS = {
    target_duration_preset: ['Тривалість', { short_40s: '40 с · Shorts', rewards_70s: '70 с · TikTok Rewards' }],
    cta_rotation_mode: ['CTA', { ratio_80_20: '80/20', always: 'У кожному ролику', off: 'Без CTA' }],
    auto_approve_policy: ['Схвалення', { manual: 'Вручну', qc_pass: 'Автоматично після QC' }],
  };
  const parse = (text) => { try { return JSON.parse(text || '{}'); } catch (_) { return {}; } };

  // A topic passes its brand to offer "inherit" as the first choice.
  FW.policyFields = (values = {}, brand) => Object.entries(SETTINGS).map(([name, [label, options]]) => {
    const list = Object.entries(options);
    if (brand) list.unshift(['', 'Як у бренду · ' + options[brand[name]]]);
    return el('label', {}, label, el('select', { name }, list.map(([value, text]) =>
      el('option', { value, text, selected: value === (values[name] || '') }))));
  });

  FW.policyEditor = function (path, values, brand) {
    const box = el('div', { class: 'row wrap policy' }, FW.policyFields(values, brand));
    const inputs = [...box.querySelectorAll('select')];
    let saved = inputs.map((x) => x.value);
    box.onchange = async () => {
      inputs.forEach((x) => { x.disabled = true; });
      try {
        await api('PUT', path, Object.fromEntries(inputs.map((x) => [x.name, x.value])));
        saved = inputs.map((x) => x.value);
        FW.toast('Збережено. Діє для нових роликів', 'ok');
      } catch (e) {
        inputs.forEach((x, i) => { x.value = saved[i]; });
        FW.toast(e.message, 'error');
      } finally { inputs.forEach((x) => { x.disabled = false; }); }
    };
    return box;
  };

  FW.qcReasons = (v) => (v.qc_status === 'FAILED' ? parse(v.qc_report).reasons || [] : []);
  FW.qualityBadges = function (v) {
    const out = [];
    if (v.qc_status === 'PASSED') {
      const checks = (parse(v.qc_report).checks || []).map((c) => c.detail);
      out.push(el('span', { class: 'badge ok', text: 'QC PASS', title: checks.join('\n') }));
    } else if (v.qc_status === 'FAILED') {
      out.push(el('span', { class: 'badge bad', text: 'QC FAIL', title: FW.qcReasons(v).join('\n') }));
    }
    if (!/^(PENDING|MUTATING)$/.test(v.status)) {
      out.push(v.cta_applied
        ? el('span', { class: 'badge run', text: 'CTA', title: v.resolved_offer_url || 'Заклик до дії без посилання' })
        : el('span', { class: 'badge', text: 'Organic', title: 'Без заклику до дії та посилання' }));
    }
    return out;
  };

  FW.zeroTouchLine = (z) => el('p', { class: 'muted small zero-touch' },
    el('strong', { text: 'Zero-Touch' }), ' · тем на автопілоті ' + z.topics + ', без ручного схвалення ' + z.hands_off + ' · ',
    z.next_digest ? 'звіт у Telegram ' + FW.fmtTime(z.next_digest) : 'щоденний звіт вимкнено (TELEGRAM_QUIET_MODE)');
})();
