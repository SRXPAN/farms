'use strict';
// Phone setup spans the three existing studio columns. Only the server advances a step.
(() => {
  const { el, box, icon, studioKit: K } = FW;
  const regions = ['US', 'UK', 'DE', 'FR'];
  const steps = [
    ['USB', 'phone'], ['Автоналаштування', 'sliders'], ['Проксі IP', 'chain'],
    ['Ручний вхід', 'unlock'], ['Авто-прогрів', 'calendar'], ['Автопілот', 'bolt']
  ];
  const stageStep = { detected: 2, provisioned: 3, awaiting_login: 4, warming_up: 5, ready: 6 };
  const marks = {
    ok: ['Готово', 'check'], warn: ['Увага', 'alert'],
    skipped_oem: ['Пропущено OEM', 'info'], fail: ['Помилка', 'alert']
  };
  const checks = {
    adb: 'ADB', identity: 'Модель телефона', battery: 'Заряд і температура', wifi_proxy: 'Проксі Wi-Fi',
    gateway: 'Шлюз sing-box', route: 'Маршрут до ПК', exit: 'Вихідний IP і регіон', profile: 'Профіль моделі',
    brightness: 'Яскравість', stay_on: 'Активний екран', keyboard: 'Клавіатура',
    timezone: 'Часовий пояс', location: 'Геолокація'
  };
  const suggested = region => 'PROXY_' + region + '_1';

  function timeline(o, online) {
    const failed = o.report?.find(c => c.status === 'fail');
    // Gateway checks run before APK setup. The exit probe runs after it.
    const beforeSetup = ['wifi_proxy', 'gateway', 'route'].includes(failed?.key);
    const proxyFailed = beforeSetup || failed?.key === 'exit';
    const active = !online ? 1 : proxyFailed ? 3 : stageStep[o.onboarding_stage];
    const completed = !online ? 0 : beforeSetup ? 1 : o.onboarding_stage === 'ready' ? 6 : active - 1;
    return el('ol', { class: 'sd-steps', 'aria-label': 'Підготовка телефона' }, steps.map(([name, glyph], i) => {
      const current = i + 1 === active, done = i < completed;
      const error = current && failed && online;
      return el('li', { 'data-phone-step': i + 1, 'aria-current': current ? 'step' : null,
        class: error ? 'failed' : done ? 'done' : current ? 'current' : '' },
      el('span', {}, icon(error ? 'alert' : done ? 'check' : glyph, 16)), name);
    }));
  }

  function inventory(apks) {
    if (!apks) return K.note('Список APK недоступний', 'warn');
    return box('sd-apks', el('b', {}, 'APK на ПК'), apks.length ? apks.map(a =>
      el('span', { class: 'sd-tag', 'data-apk': a.name, 'data-present': String(a.present), title: 'tools/apks/' + a.file },
        icon(a.present ? 'check' : 'alert', 14), a.name,
        el('span', { class: 'sr-only' }, a.present ? ' є' : ' відсутній'))) : K.note('Файлів немає'));
  }

  function checklist(rows) {
    if (!rows?.length) return null;
    const fails = rows.filter(c => c.status === 'fail').length;
    const warnings = rows.filter(c => c.status === 'warn').length;
    const skipped = rows.filter(c => c.status === 'skipped_oem').length;
    return el('details', { class: 'sd-report', open: fails > 0 },
      el('summary', {}, 'Звіт підготовки · ' + rows.length,
        fails > 0 && FW.pill('Помилок ' + fails, 'bad'),
        warnings > 0 && FW.pill('Попереджень ' + warnings, 'warn'),
        skipped > 0 && FW.pill('Пропущено OEM ' + skipped)),
      el('ul', {}, rows.map(c => {
        const [label, glyph] = marks[c.status] || ['Невідомо', 'info'];
        return el('li', { 'data-provision-check': c.key, 'data-status': c.status },
          el('b', {}, icon(glyph, 14), label), el('span', {}, checks[c.key] || c.key), c.detail && el('small', {}, c.detail));
      })));
  }

  function warmup(o, online, act) {
    const done = o.warmup_days_done, target = o.warmup_target_days;
    const field = FW.number('warmup_target_days', target, 1, 30, {
      'data-warmup-target': '', 'aria-label': 'Ціль прогріву в днях', step: 1, inputmode: 'numeric',
      onchange: () => {
        if (!field.validity.valid) {
          field.value = target;
          FW.toast('Вкажіть ціле число від 1 до 30', 'bad');
        } else if (field.valueAsNumber !== target) {
          act('warmup-target', { warmup_target_days: field.valueAsNumber });
        }
      }
    });
    const ready = o.onboarding_stage === 'ready';
    const canRun = online && o.onboarding_stage === 'warming_up' && o.manual_login_confirmed;
    return box('sd-warm',
      box('sd-wizard-row', el('label', {}, 'Ціль', field, 'дн.'),
        el('progress', { 'data-warmup-progress': '', 'aria-label': 'Прогрів', value: Math.min(done, target), max: target }),
        el('strong', {}, done + ' / ' + target),
        ready ? FW.pill('Готово до автопілота', 'ok')
          : FW.btn('Прогріти зараз', () => act('warmup-now'), 'play', 'small',
            { 'data-phone-action': 'warmup-now', why: !canRun && (online ? 'Прогрів почнеться після входу в застосунок на телефоні' : OFFLINE) })),
      K.note('Щоденний тест готовності' + (o.last_warmup_at ? ' · ' + FW.when(o.last_warmup_at) : ' · без лайків і підписок')));
  }

  const OFFLINE = 'Телефон не на зв’язку. Підключіть кабель і натисніть «Сканувати»';

  FW.phoneWizard = (ctx, keyPattern, cleanMessage) => {
    const { body, dialog } = ctx.panel, grid = body.querySelector('.ns-grid');
    if (!grid || body.querySelector('[data-phone-wizard]')) return;
    const path = 'devices/' + encodeURIComponent(ctx.target.id) + '/';
    const online = ctx.data.device?.status === 'ONLINE';
    const host = el('section', { class: 'sd-wizard', 'data-phone-wizard': ctx.target.id, 'aria-label': 'Майстер телефона' });
    grid.before(host);
    let reply, apks, region, key, editing = false;
    const current = () => dialog.open && host.isConnected;

    function failure(error) {
      host.replaceChildren(box('sd-wizard-row', K.note(cleanMessage(error), 'bad'),
        FW.btn('Повторити', load, 'refresh', 'small')));
    }

    async function load() {
      host.replaceChildren(K.note('Завантаження майстра…'));
      try {
        [reply, apks] = await Promise.all([FW.get(path + 'onboarding'), FW.get('devices/apks').catch(() => null)]);
        if (!current()) return;
        const code = reply.device.region.toUpperCase().split('-')[0];
        region = regions.includes(code) ? code : 'US';
        key = keyPattern.test(ctx.saved.proxy_env_key) ? ctx.saved.proxy_env_key : suggested(region);
        draw();
      } catch (error) {
        if (current()) failure(error);
      }
    }

    async function act(action, payload = {}) {
      if (!current() || body.inert) return;
      if (ctx.dirty || ctx.test?.running) {
        FW.toast(ctx.dirty ? 'Збережіть або скиньте зміни телефона' : 'Дочекайтесь завершення тесту', 'bad');
        draw();
        return;
      }
      if (action === 'provision' && editing && !await FW.confirm('Повторити підготовку?',
        'Підтвердження входу та прогрес буде скинуто.', 'Підготувати', true)) return;
      if (!current()) return;
      body.inert = true;
      host.setAttribute('aria-busy', 'true');
      const status = el('small', { role: 'status' }, action === 'provision' ? 'Готуємо телефон…' : 'Оновлюємо стан…');
      host.prepend(status);
      try {
        reply = await FW.send(path + action, payload, null, action === 'warmup-target' ? 'PUT' : 'POST');
        if (action === 'provision') editing = false;
      } catch (error) {
        if (!current()) return;
        FW.toast(cleanMessage(error), 'bad');
        // A failed command may still have reserved a port or persisted a partial checklist.
        try { reply = await FW.get(path + 'onboarding'); }
        catch (readError) { failure(readError); return; }
      } finally {
        body.inert = false;
        host.removeAttribute('aria-busy');
        status.remove();
      }
      if (!current()) return;
      draw();
      // Re-read the route and gateway after provisioning, including partial setup.
      if (action === 'provision' && reply.device.managed) await ctx.reload();
    }

    function setup() {
      const proxy = FW.input('wizard_proxy_env_key', key, {
        'data-phone-proxy': '', 'aria-label': 'Ключ проксі', placeholder: suggested(region), maxlength: 86,
        autocomplete: 'off', spellcheck: 'false', oninput: () => {
          if (/[^A-Z0-9_]/i.test(proxy.value)) {
            proxy.value = key;
            FW.toast('Вкажіть назву ключа без пароля та URL', 'bad');
          } else key = proxy.value = proxy.value.toUpperCase();
        }
      });
      const market = FW.select('region', regions.map(r => [r, r]), region, {
        'data-phone-region': '', 'aria-label': 'Регіон', onchange: () => {
          if (!key || key === suggested(region)) key = proxy.value = suggested(market.value);
          region = market.value;
          proxy.placeholder = suggested(region);
        }
      });
      const prepare = () => {
        if (!keyPattern.test(key)) { FW.toast('Вкажіть назву ключа PROXY_…', 'bad'); proxy.focus(); return; }
        return act('provision', { region, proxy_env_key: key });
      };
      return box('sd-wizard-row', market, proxy, FW.btn('Підготувати телефон', prepare, 'bolt', 'tonal',
        { 'data-phone-action': 'provision', why: !online && OFFLINE }),
      editing && FW.btn('Скасувати', () => { editing = false; draw(); }, null, 'small ghost'));
    }

    function actions(o) {
      if (editing || stageStep[o.onboarding_stage] < 4) return setup();
      const login = o.onboarding_stage === 'awaiting_login';
      return box('sd-wizard-row',
        login ? FW.btn('Вхід виконано, почати прогрів', () => act('confirm-login'), 'check', 'tonal',
          { 'data-phone-action': 'confirm-login', why: !online && OFFLINE })
          : FW.pill('Вхід підтверджено · ' + o.region, 'ok'),
        FW.btn('Налаштувати знову', () => { editing = true; draw(); }, 'reset', 'small ghost'));
    }

    function draw() {
      const o = reply.device;
      host.dataset.stage = o.onboarding_stage;
      const profile = o.cloned_profile_from ? 'Профіль застосовано' : reply.profile_available ? 'Є профіль моделі' : 'Немає профілю моделі';
      const guide = el('a', { class: 'text-link', href: '/docs/NEW_PHONE_RUNBOOK.md', target: '_blank',
        rel: 'noopener noreferrer' }, 'Інструкція', icon('external', 14));
      const tip = !online ? 'Під’єднайте вільний телефон через USB' :
        o.onboarding_stage === 'awaiting_login' && !editing ? 'Звірте IP та увійдіть у застосунки на телефоні' : '';
      host.replaceChildren(timeline(o, online),
        box('sd-wizard-row', inventory(apks), FW.pill(profile, o.cloned_profile_from || reply.profile_available ? 'ok' : 'warn'), guide,
          FW.ib('Оновити стан', 'refresh', () => ctx.dirty ? load() : ctx.reload(), 'small')),
        box('sd-wizard-controls', box('sd-wizard-main', actions(o), tip && K.note(tip, online ? '' : 'warn')),
          warmup(o, online, act)));
      const report = checklist(o.report);
      if (report) host.append(report);
    }
    load();
  };
})();
