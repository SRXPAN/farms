'use strict';
// Footage of a topic: inline gallery, full gallery with verdicts and the topic settings form.
(() => {
  const { el, box, row, btn, small, pill, data: D } = FW;

  FW.openGallery = (topic, initial = null) => {
    const d = FW.drawer('Галерея кадрів · ' + topic.query, 'wide');
    let player = null, changed = false;
    d.cleanup(() => {
      player?.pause();
      player?.removeAttribute('src');
      if (changed) FW.refresh();
    });
    const load = () => FW.readDrawer(d, async () => {
      const shots = await FW.get('topics/' + topic.id + '/shots');
      player?.pause();
      player = el('video', { class: 'shot-player', muted: true, loop: true, controls: true, hidden: true });
      player.muted = true;
      const play = sh => {
        if (!sh.has_video) return FW.toast('Відеофайл кадру недоступний', 'bad');
        player.hidden = false;
        player.src = '/media/shot/' + encodeURIComponent(sh.id) + '/video';
        player.play().catch(() => {});
      };
      if (!shots.length) {
        return FW.empty('film', 'Кадрів ще немає', 'Запустіть пошук, щоб знайти матеріал для відео за цією темою.',
          FW.primary('Знайти кадри', async () => { d.close(); await FW.scout(topic); }, 'search'));
      }
      const grid = box('shot-gallery', shots.map(sh => {
        const state = sh.is_clean === null ? 'untagged' : sh.is_clean ? 'clean' : 'bad';
        const name = { clean: 'Чистий', bad: 'Відхилений', untagged: 'Без тегів' }[state] + (sh.manual ? ' · вручну' : '');
        const mark = async clean => {
          await FW.send('shots/' + sh.id + '/mark', { clean }, clean ? 'Кадр позначено як чистий' : 'Кадр прибрано зі сценаріїв');
          changed = true;
          await load();
        };
        const remove = async () => {
          if (!await FW.confirm('Видалити кадр?', 'Файл кадру буде стерто з диска без можливості відновлення.', 'Видалити', true)) return;
          await FW.send('shots/' + sh.id, undefined, 'Кадр видалено', 'DELETE');
          changed = true;
          await load();
        };
        return box('shot-card ' + state,
          el('button', { type: 'button', class: 'shot-thumb-btn', title: 'Переглянути кадр без звуку', onclick: () => play(sh) },
            FW.preview(sh, (sh.visual_tags || []).join(', ') || 'Кадр теми', 'shot')),
          box('split', pill(name, { clean: 'ok', bad: 'bad' }[state] || '', true), small(((sh.duration_ms || 0) / 1000).toFixed(1) + ' с · ×' + (sh.usage_count || 0))),
          small((sh.visual_tags || []).join(', ') || 'Без візуальних тегів'),
          row(state === 'clean' ? btn('Поганий', () => mark(false), 'close', 'small danger') : btn('Добрий', () => mark(true), 'check', 'small'),
            btn('Видалити', remove, 'trash', 'small ghost')));
      }));
      const target = initial && shots.find(s => s.id === initial);
      initial = null;
      if (target?.has_video) queueMicrotask(() => play(target));
      return FW.stack(FW.callout('Натисніть на кадр, щоб програти без звуку. Позначка «Поганий» виключає кадр назавжди: модель її не перезапише.', 'blue', 'info'), player, grid);
    });
    load();
  };

  // A dozen clean shots right in the inspector.
  FW.shotGrid = async topic => {
    const shots = (await FW.get('topics/' + topic.id + '/shots')).filter(s => s.is_clean);
    const title = box('split', el('h3', {}, 'Чисті кадри · ' + shots.length),
      btn('Уся галерея', () => FW.openGallery(topic), 'grid', 'link'));
    return FW.section(title, shots.length
      ? box('shot-strip', shots.slice(0, 9).map(s => el('button', { type: 'button', class: 'shot-tile', title: (s.visual_tags || []).join(', ') || 'Переглянути кадр',
        onclick: () => FW.openGallery(topic, s.id) }, FW.preview(s, 'Кадр теми', 'shot'))))
      : small('Запустіть пошук, і ферма збере відео без водяних знаків і тексту.'));
  };

  FW.angleList = async topic => {
    const angles = await FW.get('topics/' + topic.id + '/angles');
    return FW.detail('Історія сюжетів · ' + angles.length, angles.length
      ? el('ol', { class: 'angle-list' }, angles.map(a => el('li', {}, el('strong', {}, a.angle_title),
        a.hook_summary && el('span', {}, a.hook_summary), small(FW.date(a.used_at)))))
      : small('Для цієї теми ще немає сюжетів.'));
  };

  // ---------- topic actions ----------
  const path = t => 'topics/' + encodeURIComponent(t.id);
  FW.scout = t => FW.act(path(t) + '/scout', {}, 'Пошук кадрів запущено');
  FW.generate = (t, count = 1, draft = false) => FW.act(path(t) + '/generate', { count, draft }, draft ? 'Створення кадрівки запущено' : 'Створення відео розпочато');

  const automation = (t, enabled) => ({ autopilot_enabled: enabled, posts_per_day: t.posts_per_day || 1,
    min_clean_shots: t.min_clean_shots || 8, share_footage: !!t.share_footage });
  FW.topicSwitch = t => FW.switcher('Автопілот теми ' + t.query, !!t.autopilot_enabled, async next => {
    await FW.act(path(t) + '/autopilot', automation(t, next), next ? 'Автопілот теми увімкнено' : 'Автопілот теми на паузі', 'PUT');
  });

  FW.topicSettings = t => {
    const d = FW.drawer('Налаштування теми');
    const brand = (D.brands || []).find(b => b.id === t.brand_id) || {};
    const before = automation(t, !!t.autopilot_enabled);
    FW.form(d, 'Зберегти зміни', async values => {
      const auto = { autopilot_enabled: !!values.enabled, posts_per_day: Number(values.posts_per_day),
        min_clean_shots: Number(values.min_clean_shots), share_footage: !!values.share_footage };
      const policy = { target_duration_preset: values.target_duration_preset, cta_rotation_mode: values.cta_rotation_mode,
        auto_approve_policy: values.auto_approve_policy };
      const policyChanged = Object.entries(policy).some(([k, v]) => (t[k] || '') !== v);
      if (policyChanged) {
        await FW.send(path(t) + '/policy', policy, null, 'PUT');
        Object.assign(t, policy);
      }
      if (Object.entries(auto).some(([k, v]) => before[k] !== v)) {
        try {
          await FW.send(path(t) + '/autopilot', auto, null, 'PUT');
        } catch (error) {
          if (policyChanged) await FW.refresh();
          FW.toast((policyChanged ? 'Формат збережено. ' : '') + 'Автопілот не оновлено. ' + FW.errorText(error), 'bad');
          return false;
        }
      }
      FW.toast('Налаштування теми збережено');
    }, row(FW.avatar(brand.name), box('grow', el('h3', {}, t.query), small(FW.brandName(t.brand_id)))),
    ...FW.policyFields(t, brand),
    FW.check('enabled', 'Автопілот теми', before.autopilot_enabled, 'Ферма планує відео за цією темою, коли працює загальний автопілот.'),
    FW.fields(
      FW.field('Відео на добу', FW.number('posts_per_day', before.posts_per_day, 1, 20),
        'Скільки відео за цією темою створювати на добу. Ліміти каналів також діють.'),
      FW.field('Запас чистих кадрів', FW.number('min_clean_shots', before.min_clean_shots, 1, 500),
        'Якщо кадрів менше, ферма шукатиме нові.')),
    FW.advanced(
      FW.check('share_footage', 'Спільні кадри', before.share_footage, 'Дозволити цій темі брати кадри, які першим знайшов інший бренд.'),
      FW.values({ Мова: FW.label(t.language), 'Пошукові фрази': (t.search_modifiers || []).join(' · ') }),
      FW.ids({ Тема: t.id, Бренд: t.brand_id })));
  };
})();
