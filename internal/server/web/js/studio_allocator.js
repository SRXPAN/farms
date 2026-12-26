'use strict';
// A single global allocation view lives inside Analytics. Preview never writes a quota.
(() => {
  const { el, box, btn, icon, studioKit: K } = FW;
  const labels = { youtube: 'Shorts', tiktok: 'TikTok' };
  const platforms = Object.keys(labels);
  const number = n => n == null ? '—' : n.toLocaleString('uk-UA', {
    notation: Math.abs(n) > 9999 ? 'compact' : 'standard', maximumSignificantDigits: 4
  });
  const switcher = (mode, change) => box('geo-switch', ['auto', 'manual'].map(m =>
    btn(m === 'auto' ? 'Авто' : 'Вручну', () => mode !== m && change(m), m === 'manual' ? 'lock' : null,
      'small', { 'aria-pressed': String(mode === m), 'data-geo-mode': m })));

  function pairCell(plan, region, platform) {
    const matches = d => d.region_code === region.region_code && d.platform === platform;
    const pair = plan.pairs.find(matches);
    const entries = plan.decisions.filter(matches);
    const sum = key => entries.reduce((n, d) => n + d[key], 0);
    const sec = platform === 'youtube' ? region.default_shorts_format : region.default_tiktok_format;
    const quota = entries.length ? sum('old_limit') + ' → ' + sum('recommended_limit') : '—';
    const score = pair?.profit_score;
    const title = [labels[platform], 'Чистий RPM · ' + number(pair?.net_rpm),
      'Медіана за 72 год · ' + number(pair?.median_72h), 'Захист ×' + number(pair?.shield),
      'Квота → порада · ' + quota, ...entries.map(d => d.reason)].join('\n');
    return el('span', { class: 'geo-pair', title, 'data-platform': platform },
      el('b', { class: score == null ? 'muted' : score > 0 ? 'gain' : score < 0 ? 'loss' : '' }, number(score)),
      el('small', {}, quota, ' · ', sec, ' с'));
  }

  function editor(reg, regions, save) {
    const input = (key, label, min, max) => FW.field(label, FW.number(key, reg[key], min, max, { step: 1 }));
    const format = (key, label) => FW.field(label, FW.select(key, [[40, '40 с'], [70, '70 с']], reg[key]));
    const sources = regions.filter(r => r.region_code !== reg.region_code).map(({ region_code: code }) =>
      el('label', {}, el('input', { name: 'auto_replicate_from', type: 'checkbox', value: code,
        checked: reg.auto_replicate_from.includes(code) }), code));
    const submit = el('button', { type: 'submit', class: 'btn small', 'data-geo-save': reg.region_code },
      icon('check', 15), 'Зберегти ' + reg.region_code);
    const form = el('form', { class: 'geo-editor', oninput: () => { form.dataset.dirty = '1'; } },
      box('geo-fields', FW.field('Стан', FW.select('enabled', [['yes', 'Активний'], ['no', 'Пауза']], reg.enabled ? 'yes' : 'no')),
        FW.field('Режим', FW.select('mode', [['auto', 'Авто'], ['manual', 'Вручну']], reg.mode))),
      box('geo-fields three', input('min_daily_posts', 'Мін. / добу', 1, 20), input('max_daily_posts', 'Макс. / добу', 1, 20),
        input('manual_weight_pct', 'Вага, %', 0, 100)),
      box('geo-fields', format('default_shorts_format', 'Shorts'), format('default_tiktok_format', 'TikTok')),
      box('geo-from', el('small', {}, 'Хіти з'), sources),
      box('geo-row', btn('Повернути як було', () => {
        form.replaceWith(editor(reg, regions, save));
      }, 'reset', 'small ghost'), submit));
    form.onsubmit = e => {
      e.preventDefault();
      const values = new FormData(form), patch = {};
      for (const [k, old] of Object.entries(reg)) {
        let v = values.get(k);
        if (k === 'auto_replicate_from') v = values.getAll(k);
        else if (v == null) continue;
        else if (typeof old === 'number') v = Number(v);
        else if (k === 'enabled') v = v === 'yes';
        if (JSON.stringify(v) !== JSON.stringify(old)) patch[k] = v;
      }
      if (Number(values.get('min_daily_posts')) > Number(values.get('max_daily_posts'))) {
        return FW.toast('Мінімум перевищує максимум', 'bad');
      }
      if (!Object.keys(patch).length) {
        delete form.dataset.dirty;
        form.closest('details').open = false;
        return;
      }
      save(patch, form);
    };
    return form;
  }

  function regionRow(plan, reg, save) {
    const code = reg.region_code;
    const paused = !reg.enabled, manual = reg.mode === 'manual';
    const label = paused ? 'Пауза' : manual ? 'Вручну' : 'Авто';
    const summary = el('summary', { class: 'geo-line', 'aria-label': 'Налаштувати ' + code },
      el('span', { class: 'geo-market' }, el('b', {}, code),
        el('small', { class: paused || manual ? 'fixed' : 'live' },
          paused || manual ? icon(paused ? 'pause' : 'lock', 11) : el('i', { class: 'dot ok' }), label)),
      platforms.map(p => pairCell(plan, reg, p)), icon('right', 14));
    return el('details', { class: 'geo-region', 'data-region': code }, summary, editor(reg, plan.regions, save));
  }

  function shareRow(label, count, actualPct, targetPct) {
    const pct = Math.max(0, Math.min(100, Number(actualPct) || 0));
    const bar = el('span', { class: 'mission-bar', role: 'progressbar', 'aria-label': label,
      'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-valuenow': Math.round(pct) });
    const fill = el('i');
    fill.style.width = pct.toFixed(1) + '%';
    bar.append(fill);
    return box('geo-row',
      el('small', {}, label),
      bar,
      el('small', { class: 'num' }, `${pct.toFixed(1)}% / ${targetPct}% · ${count}`));
  }

  function shareTelemetry(report) {
    if (!report) return null;
    const rows = box('geo-decision',
      box('geo-row', el('b', {}, 'Частка 70/20/10'), FW.small(`${report.total || 0} публ. · ${report.window_days || 14} дн.`)),
      shareRow('Лідери', report.leaders || 0, report.leaders_pct, report.target_leaders_pct || 70),
      shareRow('Репліки', report.replicas || 0, report.replicas_pct, report.target_replicas_pct || 20),
      shareRow('Пульс', report.pulse || 0, report.pulse_pct, report.target_pulse_pct || 10),
      report.drift_warning ? K.note(report.drift_warning, 'warn') : null,
      shareCorrection(report.correction));
    return rows;
  }

  // What the measured share did to today's slots, on the channels the allocator steers itself.
  function shareCorrection(c) {
    if (!c) return null;
    if (!c.enough) {
      return FW.small(`Слоти клонів зміняться за фактом від ${c.required} публікацій на каналах автопідбору. Зараз ${c.published}.`);
    }
    return box('geo-correction',
      box('geo-row', el('b', {}, 'Слоти клонів сьогодні'),
        el('small', { class: 'num' }, c.base_slots + ' → ' + c.slots)),
      FW.small(`Канали автопідбору: публікацій ${c.published}, реплік ${c.replicas}, за планом ${c.planned}`));
  }

  function decisions(plan, history = false) {
    const rows = history ? plan.history : plan.decisions;
    const name = new Map(plan.channels.map(a => [a.account_id, a.handle]));
    return el('details', { class: 'geo-more' }, el('summary', {}, history ? 'Останні рішення' : 'План каналів',
      el('small', {}, rows.length)), rows.length ? rows.map(d =>
      box('geo-decision', box('geo-row', el('b', { class: 'ellipsis' }, d.region_code, ' · ',
        labels[d.platform], ' · ', name.get(d.account_id) || 'Канал'), d.overridden_by_manual && icon('lock', 14)),
      box('geo-row', FW.small((history ? FW.date(d.date) + ' · ' : '') +
        d.old_limit + ' → ' + d.new_limit + ' / добу · ' + d.format_sec + ' с'),
        d.replication_slots > 0 && FW.small('Клони · ' + d.replication_slots)),
      d.overridden_by_manual && FW.small('Порада · ' + d.recommended_limit + ' / добу · ' + d.recommended_format_sec + ' с'),
      FW.small(d.reason))) : K.note(history ? 'Ще немає рішень' : 'Немає каналів'));
  }

  FW.allocatorPanel = ctx => {
    const host = box('geo-panel', K.note('Розрахунок квот…'));
    let busy = false;
    async function run(action, form) {
      if (busy) return;
      const drafts = [...host.querySelectorAll('form[data-dirty]')].filter(x => x !== form)
        .map(x => [x.closest('details').dataset.region, x]);
      const unsaved = drafts[0]?.[1];
      if (!form && unsaved) {
        unsaved.closest('details').open = true;
        unsaved.querySelector('button').focus();
        return FW.toast('Спершу збережіть регіон', 'warn');
      }
      busy = true;
      host.inert = true;
      try {
        const preview = await action?.();
        const plan = preview || await FW.get('allocator/state');
        if (ctx.panel.dialog.open && host.isConnected) {
          render(plan);
          for (const [region, draft] of drafts) {
            const row = host.querySelector('[data-region="' + region + '"]');
            row.querySelector('form').replaceWith(draft);
            row.open = true;
          }
        }
      } catch (e) {
        if (!host.isConnected) return;
        if (host.querySelector('.geo-table')) FW.toast(FW.errorText(e), 'bad');
        else host.replaceChildren(K.note(FW.errorText(e), 'bad'), btn('Спробувати ще', () => run(), 'refresh', 'small'));
      } finally {
        busy = false;
        host.inert = false;
      }
    }

    function render(plan) {
      const mode = next => run(async () => { await FW.send('allocator/mode', { mode: next }, 'Режим збережено', 'PUT'); });
      const edit = code => (patch, form) => run(async () => {
        await FW.send('allocator/regions/' + code, patch, code + ' · Збережено', 'PUT');
      }, form);
      const preview = () => run(() => FW.send('allocator/preview', {}, 'План оновлено'));
      const apply = () => run(async () => {
        await FW.send('allocator/apply', {}, plan.mode === 'manual' ? 'Поради записано' : 'План застосовано');
        FW.refresh?.().catch(() => {});
      });
      const matrix = box('geo-table',
        box('geo-line geo-header', el('span', {}, 'ProfitScore'), platforms.map(p =>
          el('span', {}, icon(p, 14), labels[p]))),
        plan.regions.map(r => regionRow(plan, r, edit(r.region_code))));
      host.replaceChildren(box('geo-row', el('strong', {}, 'ROI-автопідбір'), switcher(plan.mode, mode)),
        box('geo-row', FW.small(plan.window_days + ' днів'), btn('Перерахувати', preview, 'refresh', 'small',
          { 'data-geo-preview': '', title: 'Без запису в базу' }),
        btn(plan.mode === 'manual' ? 'Записати' : 'Застосувати', apply, 'check', 'small', { 'data-geo-apply': '' })),
        matrix, FW.small('Квота → порада за добу · базовий формат'),
        shareTelemetry(plan.share_report),
        box('geo-folds', decisions(plan), decisions(plan, true),
          el('details', { class: 'geo-more' }, el('summary', {}, 'Заплановані регіони',
            el('small', {}, plan.planned.map(p => p.region_code).join(' · '))),
          plan.planned.map(p => box('geo-row', el('b', {}, p.region_code), FW.small(p.locale), FW.small(p.timezone))))));
    }
    run();
    return host;
  };
})();
