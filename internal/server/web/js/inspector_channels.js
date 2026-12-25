'use strict';
// Inspector panels of channels, the manual outbox and brands.
(() => {
  const { el, box, row, btn, primary, badge, lines, line, section, data: D } = FW;
  const ORDER = ['ACTION_REQUIRED', 'NEEDS_HUMAN', 'FAILED', 'PUBLISHING', 'EXPORTED', 'SCHEDULED'];

  function queue(accounts) {
    const own = new Set(accounts.map(a => a.id));
    const list = (D.publications || []).filter(p => own.has(p.account_id) && ORDER.includes(p.status))
      .sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || a.scheduled_at.localeCompare(b.scheduled_at));
    const names = new Map((D.variants || []).map(v => [v.id, FW.videoName(v)]));
    // The next post of a channel has the main button of the panel, see actions below.
    const next = accounts.length === 1 && FW.nextPost([...own]);
    const item = p => line(accounts.length > 1 ? p.platform : null, el('button', { type: 'button', class: 'line-open ellipsis', onclick: () => FW.studio(p.variant_id, p.id) }, names.get(p.variant_id) || 'Відео'),
      [accounts.length > 1 && p.handle, FW.when(p.scheduled_at)].filter(Boolean).join(' · '),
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
      return [
        auto && btn('Опублікувати', () => FW.publishDrawer(next), 'send', login ? '' : 'primary', { title: 'Найближчий пост зараз', disabled: login || FW.shielded(a) || !next }),
        a.publish_mode === 'camoufox' && btn('Увійти', () => FW.login(a), 'signIn', login ? 'primary' : ''),
        (a.publish_mode === 'camoufox' || a.proxy_env_key) && btn('Тест проксі', () => testProxy(a), 'chain', '', { disabled: !a.proxy_env_key, title: a.proxy_env_key ? 'Перевірити з’єднання з проксі' : 'Ключ проксі не задано' }),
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
      return [queue([a]),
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
  function offerForm(b) {
    FW.form(FW.drawer('Новий офер'), 'Зберегти', async data => {
      await FW.send('brands/' + encodeURIComponent(b.id) + '/offers', {
        title: data.title,
        url: data.url,
        badge: data.badge,
        description: data.description,
        active: true
      }, 'Офер додано');
    },
    FW.field('Назва', FW.input('title', '', { required: true, maxlength: 80, placeholder: 'VPN зі знижкою' })),
    FW.field('Посилання', FW.input('url', '', { type: 'url', required: true, pattern: 'https://.+', placeholder: 'https://…' }), 'Лише HTTPS'),
    FW.field('Мітка', FW.input('badge', '', { maxlength: 24, placeholder: 'ТОП' })),
    FW.field('Опис', FW.input('description', '', { maxlength: 160 })));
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
        section(box('split', el('h3', {}, 'Офери (Bio)'), row(
          btn('Додати', () => offerForm(b), 'plus', 'small'),
          btn('Зібрати Bio', () => FW.act('brands/' + encodeURIComponent(b.id) + '/biopage/build', {}, 'Bio-сторінку зібрано'), null, 'small'))),
          offers.length ? lines(offers.map(offerLine)) : FW.none()),
        section('Параметри', FW.values({ Країна: b.market_country, 'Часовий пояс': b.target_timezone, Стиль: b.persona_prompt, Заклик: b.cta_text,
          Посилання: b.offer_url && FW.link(b.offer_url, 'Відкрити') }))
      ];
    }
  };
  FW.inspectors.brands = {
    actions: () => [primary('Новий бренд', () => FW.brandForm(), 'plus')],
    body: () => [(D.brands || []).length ? lines(D.brands.map(b => line(null, b.name, b.niche, b.status !== 'ACTIVE' && badge('PAUSED'),
      btn('Відкрити', () => FW.openNode('brand:' + b.id), null, 'small')))) : FW.none()]
  };
})();
