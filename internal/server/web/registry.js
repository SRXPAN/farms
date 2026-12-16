'use strict';
(() => {
  const { el, box, row, btn, small, badge, pill, data: D } = FW;

  const LANGS = ['en-US', 'uk-UA', 'pl-PL', 'es-ES', 'de-DE', 'pt-BR'];
  const PLATFORMS = ['youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x'];
  const CTA_MODES = ['bio_link', 'search_phrase', 'dm_keyword', 'pinned_comment', 'link_sticker', 'none'];

  FW.brandForm = (brand = null, onDone = null) => {
    const d = FW.drawer('Новий бренд');
    const nameInput = FW.input('name', brand?.name || '', { required: true, placeholder: 'Напр. Field Notes' });
    const slugInput = FW.input('slug', brand?.slug || '', {
      required: true, pattern: '[a-z0-9_\\-]{1,64}', placeholder: 'field_notes'
    });
    let slugTouched = Boolean(brand?.slug);
    slugInput.addEventListener('input', () => { slugTouched = true; });
    nameInput.addEventListener('input', () => {
      if (slugTouched) return;
      const auto = nameInput.value.toLowerCase().replace(/[^a-z0-9_-]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 64);
      if (auto) slugInput.value = auto;
    });

    const basic = FW.fields(
      FW.field('Назва бренду', nameInput),
      FW.field('Коротка адреса (slug)', slugInput,
        'Лише малі латинські літери, цифри, дефіс або підкреслення (до 64 символів).'),
      FW.field('Ніша', FW.input('niche', brand?.niche || '', { required: true, placeholder: 'tech, gaming, finance' })),
      FW.field('Мова відео та донорів', FW.select('language', LANGS.map(l => [l, FW.label(l, l)]), brand?.language || 'en-US'),
        'Канали-донори й теми шукатимуться та озвучуватимуться цією мовою.'),
      FW.field('Країна ринку', FW.input('market_country', brand?.market_country || 'US', {
        required: true, maxlength: 2, pattern: '[A-Za-z]{2}'
      })),
      FW.field('Часовий пояс (IANA)', FW.input('target_timezone', brand?.target_timezone || 'America/New_York', {
        required: true, placeholder: 'Europe/Kyiv'
      }), 'Визначає локальні вікна публікацій у календарі, наприклад Europe/Kyiv або America/New_York.')
    );

    const policyDefaults = {
      target_duration_preset: brand?.target_duration_preset || 'short_40s',
      cta_rotation_mode: brand?.cta_rotation_mode || 'ratio_80_20',
      auto_approve_policy: brand?.auto_approve_policy || 'manual'
    };

    FW.form(d, 'Створити бренд', async v => {
      const created = await FW.send('brands', {
        slug: v.slug,
        name: v.name,
        niche: v.niche,
        language: v.language,
        market_country: (v.market_country || 'US').toUpperCase(),
        target_timezone: v.target_timezone || 'UTC',
        persona_prompt: v.persona_prompt,
        cta_text: v.cta_text,
        offer_url: v.offer_url,
        target_duration_preset: v.target_duration_preset,
        cta_rotation_mode: v.cta_rotation_mode,
        auto_approve_policy: v.auto_approve_policy,
        auto_approve: v.auto_approve_policy === 'qc_pass'
      }, b => 'Бренд «' + b.name + '» створено');
      if (onDone) setTimeout(() => onDone(created), 0);
    },
    basic,
    FW.advanced(
      FW.field('Персона / стиль сценаріїв', FW.area('persona_prompt', brand?.persona_prompt || '', 2, {
        placeholder: 'Лаконічний та практичний оглядач'
      }), 'Тон голосу та подача для ШІ-сценариста.'),
      FW.fields(
        FW.field('Текст заклику (CTA)', FW.input('cta_text', brand?.cta_text || '', { placeholder: 'Посилання у профілі' })),
        FW.field('Посилання (Offer URL)', FW.input('offer_url', brand?.offer_url || '', { type: 'url', placeholder: 'https://…' }))
      ),
      FW.fields(...FW.policyFields(policyDefaults))
    ));
  };

  FW.accountForm = (brandId = null, onDone = null) => FW.withBrand(async () => {
    await FW.load('devices');
    const d = FW.drawer('Новий канал');
    const platSel = FW.select('platform', PLATFORMS.map(p => [p, FW.label(p)]), 'youtube', { required: true });
    const pub = FW.publisherFields({}, () => platSel.value);
    platSel.addEventListener('change', pub.sync);

    FW.form(d, 'Підключити канал', async v => {
      const created = await FW.send('accounts', {
        brand_id: v.brand_id,
        platform: v.platform,
        handle: v.handle,
        max_posts_per_day: Number(v.max_posts_per_day) || 2,
        posting_window_start: v.posting_window_start || '09:00',
        posting_window_end: v.posting_window_end || '21:00',
        cta_mode: v.cta_mode || 'bio_link',
        ...pub.read()
      }, a => 'Канал ' + a.handle + ' підключено');
      if (onDone) setTimeout(() => onDone(created), 0);
    },
    FW.fields(
      FW.field('Бренд', FW.brandSelect(brandId)),
      FW.field('Платформа', platSel)
    ),
    FW.field('Ім’я каналу (handle)', FW.input('handle', '', { required: true, placeholder: '@mychannel' })),
    FW.fields(...pub.basic),
    FW.advanced(
      ...pub.advanced,
      FW.fields(
        FW.field('Макс. публікацій на день', FW.number('max_posts_per_day', 2, 1, 20)),
        FW.field('Режим заклику (CTA)', FW.select('cta_mode', CTA_MODES.map(c => [c, FW.label(c)]), 'bio_link'))
      ),
      FW.fields(
        FW.field('Вікно постингу з', FW.input('posting_window_start', '09:00', { pattern: '[0-2][0-9]:[0-5][0-9]', required: true })),
        FW.field('Вікно постингу до', FW.input('posting_window_end', '21:00', { pattern: '[0-2][0-9]:[0-5][0-9]', required: true }))
      )
    ));
  });

  function showScreenshot(account) {
    const d = FW.drawer('Скріншот помилки · ' + account.handle, 'wide');
    d.body.append(
      FW.small('Останній знімок стану браузера або Android-пристрою під час публікації.'),
      el('img', {
        class: 'shot-preview-img',
        src: '/media/publisher/' + encodeURIComponent(account.id),
        alt: 'Останній скріншот помилки публікації'
      })
    );
  }

  function warmupPill(a) {
    if (a.account_status !== 'WARMING_UP') return null;
    const total = a.warmup_days || 4;
    const day = a.warmup_started_at
      ? Math.min(total, Math.max(1, Math.floor((Date.now() - Date.parse(a.warmup_started_at)) / 86400000) + 1))
      : 0;
    return pill('Прогрів: день ' + day + '/' + total, 'warn', true);
  }

  function accountCard(a, devMap) {
    const needsLogin = FW.needsLogin?.(a);
    const shielded = FW.shielded?.(a);
    const dev = a.device_id ? devMap[a.device_id] : null;
    const canPause = ['ACTIVE', 'WARMING_UP'].includes(a.account_status);
    const canResume = ['NEW', 'COOLDOWN', 'NEEDS_HUMAN'].includes(a.account_status);
    const canPub = ['youtube', 'tiktok', 'instagram'].includes(a.platform);

    const primary = a.publish_mode === 'camoufox' && a.account_status === 'ACTIVE'
      ? btn('Увійти в акаунт', () => FW.login(a), 'signIn', needsLogin ? 'small primary' : 'small')
      : canPub ? btn('Налаштувати публікацію', () => FW.publisherForm(a), 'sliders', 'small') : null;

    const secondaryPub = a.publish_mode === 'camoufox' && a.account_status === 'ACTIVE'
      ? btn('Налаштувати публікацію', () => FW.publisherForm(a), 'sliders', 'small')
      : null;

    const ban = async () => {
      if (!await FW.confirm('Позначити канал як заблокований?',
        'Заплановані публікації для ' + a.handle + ' буде автоматично перенесено на інший активний канал цього бренду.',
        'Заблокувати', true)) return;
      await FW.act('accounts/' + a.id + '/action', { action: 'ban' }, 'Канал позначено як заблокований');
    };

    return box('account-card' + (a.account_status !== 'ACTIVE' ? ' paused' : ''),
      box('split',
        row(FW.logo(a.platform, 22), box('stack tight', el('strong', {}, a.handle), small(FW.label(a.platform)))),
        badge(a.account_status)),
      row(
        pill(FW.label(a.publish_mode), ''),
        ['camoufox', 'adb_android'].includes(a.publish_mode) && badge(a.session_status),
        shielded && badge(a.health_status),
        warmupPill(a)
      ),
      small('Ліміт: ' + a.max_posts_per_day + '/день · ' + a.posting_window_start + '–' + a.posting_window_end + ' · CTA: ' + FW.label(a.cta_mode)),
      a.publish_mode === 'adb_android' && a.device_id && small('Пристрій: ' + (dev ? (dev.label || dev.serial) : 'Android') + (a.app_package ? ' · ' + a.app_package : '')),
      a.last_error_screenshot && row(btn('Скріншот помилки', () => showScreenshot(a), 'image', 'small ghost')),
      box('account-foot',
        primary,
        secondaryPub,
        canPause && btn('Пауза', () => FW.act('accounts/' + a.id + '/action', { action: 'pause' }, 'Канал на паузі'), 'pause', 'small'),
        canResume && btn('Відновити', () => FW.act('accounts/' + a.id + '/action', { action: 'resume' }, 'Канал активовано'), 'play', 'small'),
        a.account_status !== 'BANNED' && btn('Бан', ban, 'alert', 'small danger ghost')
      ),
      FW.ids({ Акаунт: a.id, Бренд: a.brand_id, Пристрій: a.device_id }));
  }

  function brandBlock(b, accounts, devMap) {
    const active = b.status === 'ACTIVE';
    const meta = [FW.label(b.language, b.language), b.market_country, b.target_timezone, b.niche].filter(Boolean).join(' · ');
    const toggleStatus = () => FW.act('brands/' + b.id + '/status', { status: active ? 'PAUSED' : 'ACTIVE' },
      active ? 'Бренд поставлено на паузу' : 'Бренд активовано');

    const accBlock = accounts.length
      ? box('accounts-grid', accounts.map(a => accountCard(a, devMap)))
      : box('shot-placeholder',
        el('span', {}, 'До цього бренду ще не підключено жодного каналу.'),
        btn('Додати канал', () => FW.accountForm(b.id), 'plus', 'small primary'));

    return box('card brand-block',
      box('brand-head',
        row(FW.avatar(b.name), box('stack tight', el('h3', {}, b.name), small(meta))),
        row(badge(b.status),
          btn(active ? 'Пауза' : 'Відновити', toggleStatus, active ? 'pause' : 'play', 'small'),
          btn('Додати канал', () => FW.accountForm(b.id), 'plus', 'small'))),
      box('brand-policy',
        FW.policyEditor?.('brands', b.id, b, () => FW.refresh()),
        FW.ctaSlotNote?.(b)),
      accBlock,
      FW.ids({ Бренд: b.id, Slug: b.slug }));
  }

  FW.tabs.registry = async () => {
    await FW.load('brands accounts devices');
    const brands = D.brands || [];
    const accounts = D.accounts || [];
    const devMap = Object.fromEntries((D.devices?.devices || []).map(d => [d.id, d]));

    const body = brands.length
      ? box('stack', brands.map(b => brandBlock(b, accounts.filter(a => a.brand_id === b.id), devMap)))
      : FW.empty('layers', 'Брендів ще немає', 'Створіть перший бренд — задайте мову, нішу та політику CTA, а потім підключіть канали.',
        FW.primary('Створити перший бренд', () => FW.brandForm()));

    return {
      tools: [
        btn('Додати бренд', () => FW.brandForm(), 'layers'),
        FW.primary('Додати канал', () => FW.accountForm())
      ],
      body
    };
  };
})();
