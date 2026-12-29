'use strict';
// Inspector panels of channels, the manual outbox and brands.
(() => {
  const { el, box, row, btn, badge, lines, line, section, data: D } = FW;
  const ORDER = ['ACTION_REQUIRED', 'NEEDS_HUMAN', 'FAILED', 'PUBLISHING', 'EXPORTED', 'SCHEDULED'];

  function queue(accounts) {
    const own = new Set(accounts.map(a => a.id));
    const list = (D.publications || []).filter(p => own.has(p.account_id) && ORDER.includes(p.status))
      .sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || a.scheduled_at.localeCompare(b.scheduled_at));
    const names = new Map((D.variants || []).map(v => [v.id, FW.videoName(v)]));
    // The next post of a channel has the main button of the panel, see actions below.
    const next = accounts.length === 1 && FW.nextPost([...own]);
    const item = p => line(accounts.length > 1 ? p.platform : null, el('button', { type: 'button', class: 'line-open ellipsis', onclick: () => FW.studio(p.variant_id, p.id) }, names.get(p.variant_id) || 'Відео'),
      [accounts.length > 1 && p.handle, FW.postTime(p)].filter(Boolean).join(' · '),
      p.status !== 'SCHEDULED' && badge(p.status, null, { title: FW.label(p.error_code, '') }), p !== next && FW.pubControl(p));
    return section('Черга', list.length ? lines(list.slice(0, 20).map(item)) : FW.none());
  }

  FW.resetShield = async a => {
    if (await FW.confirm('Зняти паузу захисту?', a.handle + ' знову публікуватиме за розкладом.', 'Зняти')) {
      await FW.act('accounts/' + a.id + '/reset-shield', {}, 'Паузу знято');
    }
  };
  async function testProxy(a) {
    const resp = await fetch('/api/channels/' + encodeURIComponent(a.id) + '/test-proxy', {
      method: 'POST', headers: { 'X-Factory-UI': '1', 'Content-Type': 'application/json' }, mode: 'same-origin', body: '{}'
    });
    const res = await resp.json().catch(() => null);
    if (!resp.ok || !res) throw Error(res?.error || 'Помилка перевірки проксі');
    FW.toast(res.detail || (res.ok ? 'Проксі OK' : 'Помилка проксі'), res.ok ? 'ok' : 'bad');
  }
  FW.inspectors.channel = {
    actions: ({ data: a }) => {
      const login = FW.needsLogin(a), auto = a.publish_mode !== 'manual_outbox', next = FW.nextPost([a.id]);
      // A banned channel leaves only through «Замінити проксі →» in the mission block.
      const banned = a.account_status === 'BANNED';
      return [
        auto && !banned && btn('Опублікувати', () => FW.publishDrawer(next), 'send', login ? '' : 'primary', { title: 'Найближчий пост зараз',
          why: login ? 'Спершу увійдіть у канал' : FW.shielded(a) ? 'Канал на паузі захисту. Її знімають кнопкою «Зняти захист»' : !next && 'У каналу немає запланованого поста' }),
        a.publish_mode === 'camoufox' && !banned && btn('Увійти', () => FW.login(a), 'signIn', login ? 'primary' : ''),
        (a.publish_mode === 'camoufox' || a.proxy_env_key) && btn('Тест проксі', () => testProxy(a), 'chain', '', { why: !a.proxy_env_key && 'Ключ проксі не задано. Його вибирають у студії каналу', title: 'Перевірити з’єднання з проксі' }),
        FW.ib('Змінити', 'edit', () => FW.publisherForm(a))
      ];
    },
    ids: ({ data: a }) => [a.id, a.brand_id],
    body({ data: a }) {
      const device = a.publish_mode === 'adb_android' && FW.deviceOf(a);
      const health = (D.analytics?.accounts || []).find(x => x.id === a.id) || {};
      const started = Date.parse(a.warmup_started_at), days = a.warmup_days || 4;
      const day = Math.min(days, Math.max(1, started ? Math.floor((Date.now() - started) / 86400000) + 1 : 1));
      const warming = a.account_status === 'WARMING_UP';
      // Priority, campaign and ban; a channel inside a phone or the outbox has no card, so the block adds its state.
      const mission = FW.missionNodes?.channelPanel(a.id, !FW.canvas.node('acc:' + a.id));
      return [mission, queue([a]),
        a.last_error_screenshot && section('Знімок помилки', el('img', { class: 'shot-preview', loading: 'lazy', alt: 'Знімок помилки',
          src: '/media/publisher/' + encodeURIComponent(a.id) + '?t=' + encodeURIComponent(a.updated_at) })),
        warming && section('Прогрів', box('meter',
          el('progress', { max: days, value: day, class: 'warn', 'aria-label': 'Прогрів' }),
          el('small', {}, `День ${day} / ${days}`))),
        section('Параметри', FW.values({ Спосіб: FW.label(a.publish_mode), Сесія: ['camoufox', 'adb_android'].includes(a.publish_mode) && FW.label(a.session_status) || null,
          Телефон: device && btn(device.label || device.model, () => FW.openNode('dev:' + device.id), null, 'link') || null,
          Видимість: a.publish_mode !== 'manual_outbox' && FW.label(a.default_visibility) || null, Ліміт: a.max_posts_per_day + '/день',
          Години: a.posting_window_start + '–' + a.posting_window_end, Заклик: FW.label(a.cta_mode), Проксі: a.proxy_env_key && 'Увімкнено',
          Прогрів: warming ? `День ${day} / ${days}` : null,
          Захист: FW.shielded(a) ? 'Пауза до ' + FW.when(health.cooldown_until) : null })),
        section('', row(FW.accountActions(a), FW.shielded(a) && btn('Зняти захист', () => FW.resetShield(a), 'unlock', 'small')))];
    }
  };
  FW.inspectors.outbox = {
    body: n => [queue(n.accounts), section('Канали', lines(n.accounts.map(a => line(a.platform, a.handle, null, btn('Відкрити', () => FW.openNode('acc:' + a.id), null, 'small')))))]
  };

  // ---------- brands ----------
  async function producerGoals(brand) {
    const path = 'brands/' + encodeURIComponent(brand.id) + '/producer-goal';
    const view = await FW.get(path), g = view.goal;
    const d = FW.drawer('Цілі продюсера · ' + brand.name);
    const version = view.revision ? 'Версія ' + view.revision : 'Початкові правила';
    const enabled = FW.check('enabled', 'Враховувати цілі під час планування', g.enabled);
    const metric = FW.select('metric', [
      ['views', 'Перегляди'], ['retention', 'Середня частка перегляду'],
      ['subscribers', 'Приріст підписників'], ['profit', 'Прибуток']
    ], g.metric);
    const daily = FW.number('daily', g.daily, 1, 1000);
    const summary = el('p', { role: 'status' });
    const channels = view.channels.map(ch => {
      const label = FW.check(null, FW.label(ch.platform) + ' · ' + ch.handle, g.channels?.includes(ch.id));
      const note = [ch.mission, ch.reason, ch.limit + ' на день'].join(' · ');
      return { ch, control: label.querySelector('input'), node: box('stack-tight', label, FW.small(note)) };
    });
    const selected = () => channels.filter(item => item.control.checked).map(item => item.ch);
    const update = () => {
      const active = selected().filter(c => c.limit > 0);
      const limit = Math.min(Number(daily.value), active.reduce((sum, c) => sum + c.limit, 0));
      let text = 'До ' + Math.max(0, limit) + ' відео на день до врахування зайнятих місць.';
      if (!limit) text = 'Оберіть активний канал із доступною квотою.';
      const missing = active.filter(c => !c[metric.value]);
      if (metric.value === 'profit') text = 'Ще немає доходу й витрат за роликом. Оберіть інший показник.';
      else if (metric.value !== 'views' && missing.length) {
        text = 'Бракує виміру за 24 год для ' + missing.map(c => c.handle).join(', ') + '. Додайте дані або оберіть перегляди.';
      }
      if (!enabled.querySelector('input').checked) text = 'Планування вимкнено. ' + text;
      summary.textContent = text;
    };
    const save = async payload => {
      try {
        const result = await FW.send(path, { revision: view.revision, ...payload }, null, 'PUT');
        FW.toast('Цілі збережено · версія ' + result.revision, 'ok');
      } catch (e) {
        summary.textContent = e.message;
        summary.scrollIntoView({ block: 'nearest' });
        throw e;
      }
    };
    const reload = btn('Оновити дані', async () => {
      if (await FW.confirm('Відкрити актуальні цілі?', 'Незбережені зміни буде втрачено.', 'Відкрити')) {
        d.close();
        await producerGoals(brand);
      }
    }, 'refresh', 'small');
    const restore = view.revision > 1 && btn('Повернути версію ' + (view.revision - 1), async () => {
      if (!await FW.confirm('Відновити попередні цілі?', 'Попередні правила буде збережено як нову версію.', 'Відновити')) return;
      await save({ restore: view.revision - 1 });
      d.close();
      await producerGoals(brand);
    }, null, 'small');
    const list = value => value.split('\n').map(s => s.trim()).filter(Boolean);
    const form = FW.form(d, 'Зберегти цілі', async v => {
      await save({ goal: {
        enabled: !!v.enabled, metric: v.metric, days: Number(v.days), timezone: v.timezone,
        channels: selected().map(ch => ch.id), daily: Number(v.daily),
        topics: list(v.topics), exclude: list(v.exclude), experiment_pct: Number(v.experiment_pct),
        budget_cents: Math.round(Number(v.budget) * 100)
      } });
      return { refresh: false };
    },
    row(el('strong', {}, version), reload, restore),
    FW.small('Цілі не запускають виробництво, публікації чи витрати.'), enabled,
    FW.field('Основний показник за 24 години', metric),
    FW.fields(FW.field('Днів у плані', FW.number('days', g.days, 1, 31)),
      FW.field('Часовий пояс', FW.input('timezone', g.timezone, { required: true, placeholder: 'Europe/Kyiv' }))),
    el('strong', {}, 'Канали бренду'),
    channels.length ? channels.map(item => item.node) : FW.small('Додайте канал бренду, щоб увімкнути планування.'),
    FW.fields(FW.field('Відео на день', daily), FW.field('Експерименти, %', FW.number('experiment_pct', g.experiment_pct, 0, 100))),
    summary, view.blocked && FW.small(view.blocked),
    FW.field('Бюджет на весь план, USD', FW.number('budget', g.budget_cents / 100, 0, 1000000, { step: '0.01' })),
    FW.small('Нуль дозволяє лише безкоштовні дії. Платні дії з невідомою ціною заблоковано. Ліміти сервісів діють окремо.'),
    FW.field('Бажані теми', FW.area('topics', g.topics?.join('\n'), 2, { placeholder: 'По одній темі на рядок' })),
    FW.field('Що виключити', FW.area('exclude', g.exclude?.join('\n'), 2, { placeholder: 'По одному виключенню на рядок' })));
    form.addEventListener('change', update);
    daily.addEventListener('input', update);
    FW.enhanceSelects?.(d.body);
    update();
  }

  FW.inspectors.brand = {
    actions: ({ data: b }) => {
      const on = b.status === 'ACTIVE';
      return [btn(on ? 'Пауза' : 'Увімкнути', () => FW.act('brands/' + b.id + '/status', { status: on ? 'PAUSED' : 'ACTIVE' }, on ? 'Бренд на паузі' : 'Бренд увімкнено'), on ? 'pause' : 'play')];
    },
    ids: ({ data: b }) => [b.id, b.slug],
    async body({ data: b }) {
      const res = await FW.get('brands/' + encodeURIComponent(b.id) + '/offers').catch(() => ({ offers: [] }));
      const offers = res?.offers || [];
      const offerLine = o => line(null,
        box('stack-tight', FW.link(o.url, o.title) || el('strong', { class: 'ellipsis' }, o.title),
          [o.badge, o.description].filter(Boolean).length ? FW.small([o.badge, o.description].filter(Boolean).join(' · ')) : null),
        null,
        FW.ib('Видалити', 'trash', async () => {
          if (await FW.confirm('Видалити офер?', o.title, 'Видалити', true)) {
            await FW.act('brands/' + encodeURIComponent(b.id) + '/offers/' + encodeURIComponent(o.id), undefined, 'Офер видалено', 'DELETE');
          }
        }, 'small'));
      return [
        section('Нові відео', FW.policyEditor('brands', b)),
        section('AI-продюсер', row(btn('Цілі продюсера', () => producerGoals(b), 'settings', 'small'))),
        section('Посилання для глядачів', offers.length ? lines(offers.map(offerLine)) : FW.small('Новий офер: «Створити» → «Офер»'),
          row(btn('Оновити сторінку', () => FW.act('brands/' + encodeURIComponent(b.id) + '/biopage/build', {}, 'Bio-сторінку зібрано'), 'refresh', 'small'))),
        section('Параметри', FW.values({ Країна: b.market_country, 'Часовий пояс': b.target_timezone, Стиль: b.persona_prompt, Заклик: b.cta_text,
          Посилання: b.offer_url && FW.link(b.offer_url, 'Відкрити') }))
      ];
    }
  };
  FW.inspectors.brands = {
    actions: () => [],
    body: () => {
      const list = D.brands || [];
      if (!list.length) return [FW.none()];
      const accounts = D.accounts || [];
      const topics = D.topics?.topics || [];
      return [lines(list.map(b => {
        const activeAcc = accounts.filter(a => a.brand_id === b.id && a.account_status === 'ACTIVE').length;
        const pilotTopics = topics.filter(t => t.brand_id === b.id && t.autopilot_enabled).length;
        const geo = [b.market_country, b.language].filter(Boolean).join(' / ');
        const sub = [b.niche, FW.count(activeAcc, 'активний канал', 'активні канали', 'активних каналів')].filter(Boolean).join(' · ');
        const on = b.status === 'ACTIVE';
        const toggle = FW.switcher(on ? 'Пауза бренду' : 'Увімкнути бренд', on, async next => {
          await FW.act('brands/' + encodeURIComponent(b.id) + '/status', { status: next ? 'ACTIVE' : 'PAUSED' }, next ? 'Бренд увімкнено' : 'Бренд на паузі');
        });
        const edit = FW.btn(null, () => FW.openNode('brand:' + b.id), 'edit', 'icon-only ghost small', { title: 'Редагувати', 'aria-label': 'Редагувати' });
        const del = FW.btn(null, () => {}, 'trash', 'icon-only ghost small danger', { 'aria-label': 'Видалити', why: 'Бренд не видаляється, щоб не загубити його відео й цифри. Поставте його на паузу' });
        return box('line brand-row',
          box('grow',
            box('brand-meta', el('strong', { class: 'ellipsis' }, b.name), geo && FW.pill(geo), pilotTopics > 0 && FW.pill('Автопілот', 'ok')),
            el('small', { class: 'ellipsis' }, sub)),
          box('row brand-actions', toggle, edit, del));
      }))];
    }
  };
})();
