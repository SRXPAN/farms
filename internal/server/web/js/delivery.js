'use strict';
// Actions of one publication: send, confirm, resolve.
(() => {
  const { box, btn, primary, select, link } = FW;
  const path = pub => 'publications/' + encodeURIComponent(pub.id);
  // Nobody knows yet whether the post is online.
  FW.unresolved = pub => ['ACTION_REQUIRED', 'NEEDS_HUMAN'].includes(pub?.status);

  FW.visibilityChoices = (platform, mode = 'publish') => {
    if (mode === 'manual_outbox') return ['private'];
    if (mode === 'official_api') return ['public'];
    if (mode === 'confirm') return platform === 'youtube' ? ['public', 'unlisted', 'private'] : ['public', 'private'];
    return { youtube: ['private', 'unlisted', 'public'], tiktok: ['private', 'draft', 'public'], instagram: ['private', 'draft', 'public'] }[platform] || ['private'];
  };

  const EXAMPLES = { youtube: 'https://youtube.com/shorts/…', tiktok: 'https://www.tiktok.com/@…/video/…' };
  FW.confirmPostDrawer = (pub, resolve = false, onDone = null) => {
    const choices = FW.visibilityChoices(pub.platform, 'confirm');
    const current = pub.studio_visibility || pub.default_visibility;
    FW.form(FW.drawer('Опубліковано · ' + pub.handle), 'Підтвердити', async data => {
      const payload = { url: data.url, visibility: data.visibility, ...(resolve ? { action: 'confirm', verified: true } : {}) };
      await FW.send(path(pub) + (resolve ? '/resolve' : '/confirm'), payload, 'Пост підтверджено');
      await onDone?.();
    },
    FW.field('Посилання на пост', FW.input('url', pub.post_url || '', { type: 'url', required: true, placeholder: EXAMPLES[pub.platform] || 'https://…' })),
    FW.field('Видимість', FW.select('visibility', choices, choices.includes(current) ? current : choices[0], { required: true })));
  };

  FW.resolveDrawer = (pub, onDone = null) => {
    const d = FW.drawer('Перевірте пост · ' + pub.handle);
    const finish = async (action, message) => {
      await FW.send(path(pub) + '/resolve', { action, verified: true }, message);
      d.close();
      await onDone?.();
      await FW.refresh();
    };
    d.body.append(...[pub.error_code && FW.callout(FW.label(pub.error_code, ''), 'bad'),
      pub.screenshot && link(location.origin + '/media/publisher/' + encodeURIComponent(pub.account_id), 'Знімок екрана', 'image'),
      FW.lines(
        FW.line('check', 'Пост вийшов', null, primary('Вказати посилання', () => { d.close(); FW.confirmPostDrawer(pub, true, onDone); })),
        FW.line('refresh', 'Поста й чернетки немає', null, btn('Повторити', async () => {
          if (await FW.confirm('Повторити публікацію?', 'Якщо пост уже є на платформі, вийде дубль.', 'Повторити')) await finish('retry', 'Повернуто в розклад');
        })),
        FW.line('close', 'Більше не публікувати', null, btn('Скасувати слот', async () => {
          if (await FW.confirm('Скасувати слот назавжди?', 'Пост на платформі, якщо він є, залишиться.', 'Скасувати слот', true)) await finish('cancel', 'Слот скасовано');
        }, null, 'danger')))].filter(Boolean));
  };

  FW.publishDrawer = (pub, onDone = FW.refresh) => {
    const choices = FW.visibilityChoices(pub.platform, pub.publish_mode);
    const current = pub.studio_visibility || pub.default_visibility;
    const d = FW.drawer('Опублікувати зараз', 'confirm');
    const visibility = select('visibility', choices, choices.includes(current) ? current : choices[0]);
    // The last look before viewers see it: whose video, in which account and by which way.
    const account = (FW.data.accounts || []).find(a => a.id === pub.account_id);
    const brand = pub.brand_name || (FW.data.brands || []).find(b => b.id === account?.brand_id)?.name;
    d.body.append(FW.values({ 'Бренд': brand, 'Акаунт': FW.label(pub.platform) + ' · ' + pub.handle, 'Спосіб': FW.label(pub.publish_mode || account?.publish_mode) }), FW.field('Видимість', visibility));
    d.foot.append(btn('Скасувати', d.close), primary('Опублікувати', async () => {
      await FW.send(path(pub) + '/publish', { visibility: visibility.value }, 'Публікацію запущено');
      d.close();
      await onDone();
    }));
  };

  // Only what makes sense in the current state. Returns null when there is nothing to do.
  FW.pubControl = (pub, onDone = null) => {
    const done = async () => { await onDone?.(); await FW.refresh(); };
    const controls = [];
    if (FW.unresolved(pub)) controls.push(btn('Вирішити', () => FW.resolveDrawer(pub, onDone), null, 'small'));
    else if (pub.status === 'FAILED') controls.push(FW.retryButton('publication', pub, onDone));
    else if (pub.status === 'EXPORTED') {
      controls.push(btn('Папка', () => FW.send(path(pub) + '/open-folder', {}, 'Папку відкрито'), 'folder', 'small'),
        btn('Підтвердити', () => FW.confirmPostDrawer(pub, false, onDone), null, 'small'));
    }
    if (pub.post_url) controls.push(link(pub.post_url, 'Пост'));
    if (pub.tracking_url && pub.status === 'EXPORTED') controls.push(FW.ib('Скопіювати посилання заклику', 'copy', () => FW.copy(pub.tracking_url), 'small'));
    const api = pub.publish_mode === 'official_api'; // a key in .env, no session to sign in to
    const automatic = (api || ['camoufox', 'adb_android'].includes(pub.publish_mode) && pub.session_status === 'ACTIVE') && ['EXPORTED', 'SCHEDULED'].includes(pub.status);
    if (automatic && !FW.shielded(pub)) {
      controls.push(FW.ib('Опублікувати зараз', 'send', () => FW.publishDrawer(pub, done), 'small'));
    }
    return controls.length ? box('row', controls) : null;
  };
})();
