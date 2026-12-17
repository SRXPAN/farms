'use strict';
(() => {
  const { el, box, row, stack, btn, primary, badge, callout, empty, search, select, small, logo, link, ids } = FW;
  const qFilter = { q: '', status: '' };

  FW.visibilityChoices = (platform, mode = 'publish') => {
    const p = String(platform || '').toLowerCase();
    if (mode === 'manual_outbox') return ['private'];
    if (mode === 'confirm') {
      return p === 'youtube' ? ['public', 'unlisted', 'private'] : ['public', 'private'];
    }
    if (p === 'youtube') return ['private', 'unlisted', 'public'];
    if (p === 'tiktok' || p === 'instagram') return ['private', 'draft', 'public'];
    return ['private'];
  };

  FW.confirmPostDrawer = (pub, resolve = false, onDone = null) => {
    const d = FW.drawer(resolve ? 'Підтвердити публікацію вручну' : 'Підтвердити ручну публікацію', 'compact');
    const choices = FW.visibilityChoices(pub.platform, 'confirm');
    const current = pub.studio_visibility || pub.default_visibility;
    const defVis = choices.includes(current) ? current : choices[0];
    const hintUrl = pub.platform === 'youtube'
      ? 'https://youtube.com/shorts/...'
      : pub.platform === 'tiktok'
        ? 'https://www.tiktok.com/' + pub.handle + '/video/...'
        : 'https://...';

    FW.form(d, 'Підтвердити публікацію', async data => {
      const payload = { url: data.url, visibility: data.visibility };
      const endpoint = 'publications/' + encodeURIComponent(pub.id) + (resolve ? '/resolve' : '/confirm');
      if (resolve) Object.assign(payload, { action: 'confirm', verified: true });
      await FW.send(endpoint, payload, 'Публікацію підтверджено');
      if (onDone) {
        await onDone();
        return { refresh: false };
      }
    },
    row(logo(pub.platform, 22), stack(el('strong', {}, pub.handle || 'Канал'), small(pub.brand_name || ''))),
    FW.field('Посилання на опубліковане відео',
      FW.input('url', pub.post_url || '', { type: 'url', required: true, placeholder: hintUrl }),
      'Вставте точну HTTPS-адресу допису на платформі.'),
    FW.field('Фактична видимість поста',
      FW.select('visibility', choices, defVis, { required: true }),
      'Для YouTube доступні «Публічне», «За посиланням» і «Приватне». На інших платформах можна вибрати «Публічне» або «Приватне».'),
    ids({ Публікація: pub.id, Відео: pub.variant_id }));
  };

  FW.resolveDrawer = (pub, onDone = null) => {
    const d = FW.drawer('Потрібна перевірка публікації', 'compact');
    const shotLink = pub.screenshot
      ? FW.link(location.origin + '/media/publisher/' + encodeURIComponent(pub.account_id), 'Останній скріншот акаунта', 'image')
      : null;
    const modeNote = pub.publish_mode === 'adb_android'
      ? 'Після перевірки на смартфоні поверніть пристрій у стан підключення та збережіть прив’язку акаунта.'
      : pub.publish_mode === 'camoufox'
        ? 'Після перевірки в Studio відновіть сесію: натисніть ноду каналу на схемі, потім «Увійти».'
        : 'Перевірте статус відео в кабінеті платформи перед повторним експортом.';
    const finish = async () => {
      d.close();
      if (onDone) await onDone();
      else FW.refresh();
    };

    d.body.append(
      row(logo(pub.platform, 24), stack(el('strong', {}, pub.handle || 'Канал'), small(pub.brand_name || '')),
        badge(pub.error_code || pub.status)),
      pub.error_reason && callout(FW.human(pub.error_reason), 'warn', 'alert'),
      callout('Перевірте в кабінеті платформи, чи вже вийшло відео або чернетка, щоб уникнути дубля. ' + modeNote, 'blue', 'info'),
      shotLink,
      stack(
        primary('Підтвердити вручну (URL)', () => {
          d.close();
          FW.confirmPostDrawer(pub, true, onDone);
        }, 'check'),
        btn('Дозволити повтор', async () => {
          const ok = await FW.confirm('Дозволити повтор?',
            'Підтвердьте, що поста та чернетки на платформі немає. Після цього слот повернеться в чергу.',
            'Дозволити повтор');
          if (!ok) return;
          await FW.send('publications/' + encodeURIComponent(pub.id) + '/resolve',
            { action: 'retry', verified: true }, 'Повтор дозволено');
          await finish();
        }, 'refresh'),
        btn('Скасувати слот', async () => {
          const ok = await FW.confirm('Скасувати слот остаточно?',
            'Слот буде скасовано назавжди. Це не видалить відео на платформі, якщо воно вже завантажене.',
            'Скасувати слот', true);
          if (!ok) return;
          await FW.send('publications/' + encodeURIComponent(pub.id) + '/resolve',
            { action: 'cancel', verified: true }, 'Слот скасовано');
          await finish();
        }, 'trash', 'danger')
      ),
      ids({ Публікація: pub.id, Відео: pub.variant_id, Акаунт: pub.account_id })
    );
  };

  FW.pubControl = (pub, opts = {}) => {
    if (!pub) return null;
    const controls = [];
    const done = opts.onDone || (() => FW.refresh());

    if (pub.publish_mode === 'manual_outbox' && (pub.status === 'EXPORTED' || pub.status === 'PUBLISHED')) {
      controls.push(btn('Відкрити папку', async () => {
        await FW.send('publications/' + encodeURIComponent(pub.id) + '/open-folder', {}, 'Папку пакета відкрито у Провіднику');
      }, 'folder', 'small'));
    }
    if (pub.status === 'EXPORTED') {
      controls.push(btn('Підтвердити публікацію', () => FW.confirmPostDrawer(pub, false, opts.onDone), 'check', 'small primary'));
    }

    const sessionAlert = (pub.publish_mode === 'camoufox' || pub.publish_mode === 'adb_android') &&
      pub.session_status === 'ACTION_REQUIRED';
    if (pub.status === 'ACTION_REQUIRED' || sessionAlert) {
      if (pub.screenshot) {
        const sLink = link(location.origin + '/media/publisher/' + encodeURIComponent(pub.account_id), 'Скріншот', 'image');
        if (sLink) controls.push(sLink);
      }
      if (sessionAlert) controls.push(btn('Перевірити канал', () => FW.openNode('acc:' + pub.account_id), 'channels', 'small'));
      if (pub.status === 'ACTION_REQUIRED') {
        controls.push(btn('Вирішити', () => FW.resolveDrawer(pub, opts.onDone), 'alert', 'small primary'));
      }
    } else if (FW.shielded(pub) && ['SCHEDULED', 'EXPORTED'].includes(pub.status)) {
      controls.push(badge('COOLDOWN'), btn('Перевірити захист', () => FW.go('analytics/health'), 'shield', 'small'));
    } else if (['camoufox', 'adb_android'].includes(pub.publish_mode) && ['EXPORTED', 'SCHEDULED'].includes(pub.status)) {
      if (pub.session_status !== 'ACTIVE') {
        controls.push(badge(pub.session_status || 'NEEDS_LOGIN'), btn('До каналу', () => FW.openNode('acc:' + pub.account_id), 'channels', 'small'));
      } else {
        const choices = FW.visibilityChoices(pub.platform, pub.publish_mode);
        const cur = pub.studio_visibility || pub.default_visibility;
        const vis = select(null, choices, choices.includes(cur) ? cur : choices[0], { 'aria-label': 'Видимість публікації' });
        const label = pub.publish_mode === 'adb_android' ? 'Опублікувати (Android)' : 'Опублікувати (Camoufox)';
        controls.push(vis, btn(label, async () => {
          const ok = await FW.confirm('Запустити публікацію?',
            'Канал ' + (pub.handle || '') + ' · видимість: «' + FW.label(vis.value) + '».', 'Опублікувати');
          if (!ok) return;
          await FW.send('publications/' + encodeURIComponent(pub.id) + '/publish',
            { visibility: vis.value }, 'Публікацію запущено');
          await done();
        }, 'send', 'small'));
      }
    }

    if (pub.status === 'FAILED') {
      controls.push(btn('Повторити', async () => {
        await FW.send('retry', { entity: 'publication', id: pub.id, force: false }, 'Публікацію повернуто в чергу');
        await done();
      }, 'refresh', 'small'));
    }
    if (pub.caption_text) controls.push(btn('Копіювати підпис', () => FW.copy(pub.caption_text), 'copy', 'small ghost'));
    if (pub.tracking_url) {
      controls.push(btn('Посилання CTA', () => FW.copy(pub.tracking_url), 'copy', 'small ghost'));
    }
    if (pub.post_url) {
      const pLink = link(pub.post_url, 'Відкрити пост');
      if (pLink) controls.push(pLink);
    }
    return controls.length ? box('row', controls) : null;
  };

  FW.publicationsQueue = (pubs = []) => {
    const listHost = box('stack');
    const qInput = search('Пошук за каналом або брендом', v => { qFilter.q = v.trim().toLowerCase(); draw(); }, qFilter.q);
    const stSelect = select(null, [
      ['', 'Усі статуси'],
      ['ACTION_REQUIRED', 'Потрібна ваша дія'],
      ['EXPORTED', 'Готово в папці'],
      ['SCHEDULED', 'Заплановано'],
      ['PUBLISHING', 'Публікуємо'],
      ['PUBLISHED', 'Опубліковано'],
      ['DRAFT_UPLOADED', 'Збережено в чернетках'],
      ['FAILED', 'Помилка'],
      ['CANCELLED', 'Скасовано']
    ], qFilter.status, { 'aria-label': 'Фільтр статусу публікацій', onchange: e => { qFilter.status = e.target.value; draw(); } });

    function draw() {
      const items = pubs.filter(p => {
        if (qFilter.status && p.status !== qFilter.status) return false;
        if (qFilter.q) {
          const hay = [p.brand_name, p.handle, p.platform, p.caption_text].join(' ').toLowerCase();
          if (!hay.includes(qFilter.q)) return false;
        }
        return true;
      });
      if (!pubs.length) {
        listHost.replaceChildren(empty('send', 'Черга публікацій порожня',
          'Схваліть відео та натисніть «Запланувати й експортувати» у верхній панелі.'));
        return;
      }
      if (!items.length) {
        listHost.replaceChildren(empty('search', 'Немає публікацій за фільтром',
          'Змініть параметри пошуку або виберіть інший статус.'));
        return;
      }
      listHost.replaceChildren(...items.map(p => box('card pub-card',
        box('split',
          row(logo(p.platform, 22),
            stack(row(el('strong', {}, p.brand_name || 'Бренд'), small(p.handle || '')),
              small([FW.date(p.scheduled_at), FW.label(p.publish_mode), FW.label(p.studio_visibility || p.default_visibility, 'Видимість не задана')].join(' · ')))),
          row(badge(p.status), p.variant_id && btn('Студія', () => FW.studio?.(p.variant_id, p.id), 'play', 'small ghost'))),
        (p.error_code || p.error_reason) && callout(
          [p.error_code && FW.label(p.error_code), p.error_reason && FW.human(p.error_reason)].filter(Boolean).join(' · '),
          p.status === 'ACTION_REQUIRED' ? 'warn' : 'bad', 'alert'),
        FW.pubControl(p),
        ids({ Публікація: p.id, Відео: p.variant_id, Акаунт: p.account_id }))));
    }
    draw();

    const section = box('stack',
      box('split', el('h2', {}, 'Черга публікацій'), box('gallery-filters queue-filters', qInput, stSelect, small('Усього · ' + pubs.length))),
      listHost);
    section.id = 'publications-queue';
    return section;
  };
})();
