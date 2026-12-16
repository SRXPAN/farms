'use strict';
(() => {
  const { el, box, row, btn, small, badge, pill, icon, data: D } = FW;

  FW.topicForm = onDone => FW.withBrand(async () => {
    if (!D.topics?.default_modifiers) await FW.load('topics');
    const d = FW.drawer('Нова тема');
    const mods = (D.topics?.default_modifiers || []).join('\n');
    const brandSel = FW.select('brand_id', D.brands.map(b => [b.id, b.name + ' · ' + FW.label(b.language, b.language)]), null, { required: true });
    FW.form(d, 'Створити тему', async v => {
      const created = await FW.send('topics', {
        brand_id: v.brand_id,
        query: v.query,
        modifiers: v.modifiers.split('\n').map(s => s.trim()).filter(Boolean)
      }, t => 'Тему «' + t.query + '» створено');
      if (onDone) setTimeout(() => onDone(created), 0);
    },
    FW.field('Бренд', brandSel, 'Мова озвучки та пошуку кадрів береться з налаштувань бренду.'),
    FW.field('Назва теми', FW.input('query', '', { required: true, maxlength: 120, placeholder: 'Напр. GTA 6 або ШІ-агенти' }),
      'Короткий пошуковий запит для збору футажу та ідей відео.'),
    FW.advanced(FW.field('Модифікатори пошуку', FW.area('modifiers', mods, 4),
      'По одному в рядку. Додаються до запиту, щоб знаходити чисті кадри без логотипів і тексту.')));
  });

  function openGallery(topic, initialShotId = null) {
    const d = FW.drawer('Галерея шотів · ' + topic.query, 'wide');
    let player = null;
    d.cleanup(() => {
      if (player) {
        player.pause();
        player.removeAttribute('src');
      }
    });

    const load = () => FW.readDrawer(d, async () => {
      const shots = await FW.get('topics/' + topic.id + '/shots');
      player = el('video', { class: 'shot-player', muted: true, loop: true, controls: true, hidden: true });
      const playShot = sh => {
        if (!sh.has_video) return FW.toast('Відеофайл кадру недоступний', 'bad');
        player.hidden = false;
        player.src = '/media/shot/' + encodeURIComponent(sh.id) + '/video';
        player.play().catch(() => {});
      };
      if (!shots.length) {
        return FW.empty('film', 'Кадрів ще немає', 'Запустіть пошук кадрів, щоб нарізати чисті шоти для цієї теми.',
          FW.primary('Знайти кадри', async () => {
            d.close();
            await FW.act('topics/' + topic.id + '/scout', {}, 'Пошук кадрів запущено');
          }, 'search'));
      }
      const grid = box('shot-gallery', shots.map(sh => {
        const state = sh.is_clean === null ? 'untagged' : sh.is_clean ? 'clean' : 'bad';
        const stateText = { clean: 'Чистий', bad: 'Відхилений', untagged: 'Без тегів' }[state] + (sh.manual ? ' · вручну' : '');
        const stateTone = state === 'clean' ? 'ok' : state === 'bad' ? 'bad' : '';
        const thumb = sh.has_thumb
          ? el('img', { src: '/media/shot/' + encodeURIComponent(sh.id) + '/thumb', loading: 'lazy',
            alt: (sh.visual_tags || []).join(', ') || 'Кадр теми' })
          : box('shot-thumb-missing', icon('film', 24));
        const mark = async clean => {
          await FW.send('shots/' + sh.id + '/mark', { clean }, clean ? 'Кадр позначено як чистий' : 'Кадр прибрано зі сценаріїв');
          await load();
          FW.refresh();
        };
        const remove = async () => {
          if (!await FW.confirm('Видалити кадр?', 'Файл кадру буде стерто з диска без можливості відновлення.', 'Видалити', true)) return;
          await FW.send('shots/' + sh.id, undefined, 'Кадр видалено', 'DELETE');
          await load();
          FW.refresh();
        };
        return box('shot-card ' + state,
          el('button', { type: 'button', class: 'shot-thumb-btn', title: 'Переглянути кадр без звуку',
            onclick: () => playShot(sh) }, thumb),
          box('split', pill(stateText, stateTone, true),
            small(((sh.duration_ms || 0) / 1000).toFixed(1) + ' с · ×' + (sh.usage_count || 0))),
          small((sh.visual_tags || []).join(', ') || 'Без візуальних тегів'),
          row(state === 'clean'
            ? btn('Поганий', () => mark(false), 'close', 'small danger')
            : btn('Добрий', () => mark(true), 'check', 'small'),
          btn('Видалити', remove, 'trash', 'small ghost')));
      }));
      if (initialShotId) {
        const target = shots.find(s => s.id === initialShotId);
        initialShotId = null;
        if (target?.has_video) queueMicrotask(() => playShot(target));
      }
      return FW.stack(
        FW.callout('Натисніть на кадр, щоб програти без звуку. Позначка «Поганий» виключає кадр назавжди (ШІ не перезапише).', 'blue', 'info'),
        player, grid);
    });
    load();
  }

  function autopilotBar(t) {
    const posts = FW.number('posts_per_day', t.posts_per_day || 1, 1, 20);
    const shots = FW.number('min_clean_shots', t.min_clean_shots || 8, 1, 500);
    const shareCheck = FW.input('share_footage', 'yes', { type: 'checkbox', checked: !!t.share_footage });
    let enabled = !!t.autopilot_enabled;
    const payload = next => ({
      autopilot_enabled: next,
      posts_per_day: Math.min(20, Math.max(1, Number(posts.value) || 1)),
      min_clean_shots: Math.min(500, Math.max(1, Number(shots.value) || 1)),
      share_footage: shareCheck.checked
    });
    const sw = FW.switcher('Автопілот теми ' + t.query, enabled, async next => {
      await FW.send('topics/' + t.id + '/autopilot', payload(next),
        next ? 'Автопілот теми увімкнено' : 'Автопілот теми на паузі', 'PUT');
      enabled = next;
    });
    const save = btn('Зберегти', async () => {
      await FW.send('topics/' + t.id + '/autopilot', payload(enabled), 'Параметри автопілота збережено', 'PUT');
    }, 'check', 'small');
    return box('topic-autopilot',
      box('switch-field', sw, el('span', {}, 'Автопілот'), FW.hint('Коли увімкнено, ферма сама збиратиме кадри й плануватиме нові відео за темою.')),
      box('num-field', FW.field('Відео / добу', posts)),
      box('num-field', FW.field('Мін. чистих шотів', shots)),
      box('check-field', el('label', { class: 'check' }, shareCheck, 'Спільні кадри'),
        FW.hint('Дозволити іншим брендам використовувати знайдені для цієї теми кадри.')),
      save);
  }

  function anglesBlock(t) {
    const list = el('ol', { class: 'angle-list' });
    const detail = FW.detail('Використані кути · ' + (t.angles_used || 0), list);
    let loaded = false;
    detail.addEventListener('toggle', () => {
      if (!detail.open || loaded) return;
      loaded = true;
      list.replaceChildren(FW.small('Завантаження…'));
      FW.get('topics/' + t.id + '/angles').then(angles => {
        if (!angles.length) return list.replaceChildren(FW.small('Поки немає використаних кутів.'));
        list.replaceChildren(...angles.map(a => el('li', {},
          el('strong', {}, a.angle_title),
          a.hook_summary && el('span', {}, a.hook_summary),
          small(FW.date(a.used_at)),
          FW.ids({ Варіант: a.variant_id }))));
      }).catch(err => {
        loaded = false;
        list.replaceChildren(FW.callout(FW.errorText(err), 'bad', 'alert'));
      });
    });
    return detail;
  }

  function topicCard(t, brand, drafts, previews) {
    const brandName = brand?.name || FW.brandName(t.brand_id);
    const counts = box('shot-counts',
      pill('Чисті: ' + (t.shots_clean || 0), 'ok', true),
      pill('Відхилені: ' + (t.shots_rejected || 0), 'bad'),
      pill('Без тегів: ' + (t.shots_untagged || 0), ''));
    const thumbs = previews.length
      ? box('shot-strip', previews.slice(0, 4).map(id => el('button', {
        type: 'button', class: 'shot-tile', title: 'Відкрити галерею шотів',
        onclick: () => openGallery(t, id)
      }, el('img', { src: '/media/shot/' + encodeURIComponent(id) + '/thumb', loading: 'lazy', alt: 'Прев’ю кадру' }))))
      : box('shot-placeholder',
        row(icon('image', 16), el('span', {}, 'Чисті кадри ще не знайдені')),
        btn('Знайти кадри', () => FW.act('topics/' + t.id + '/scout', {}, 'Пошук кадрів запущено'), 'search', 'small'));
    const draftsBlock = drafts.length ? box('stack tight', drafts.map((id, i) => box('draft-row',
      row(pill('Чернетка кадрівки', 'blue', true, { 'data-badge': 'draft' }), el('strong', {}, 'Сценарій #' + (i + 1))),
      btn('Редагувати кадрівку', () => FW.openStory?.({ id, brand_name: brandName }), 'edit', 'small')))) : null;
    const countInput = el('input', { type: 'number', min: 1, max: 5, value: 1, class: 'count-box', 'aria-label': 'Кількість відео' });
    const actions = box('topic-actions',
      btn('Знайти кадри', () => FW.act('topics/' + t.id + '/scout', {}, 'Пошук кадрів запущено'), 'search', 'small'),
      btn('Створити кадрівку', () => FW.act('topics/' + t.id + '/generate', { count: 1, draft: true }, 'Створення кадрівки запущено'), 'sliders', 'small'),
      countInput,
      btn('Створити відео', () => {
        const count = Math.min(5, Math.max(1, Number(countInput.value) || 1));
        return FW.act('topics/' + t.id + '/generate', { count, draft: false }, 'Генерацію відео запущено');
      }, 'play', 'small primary'),
      btn('Галерея шотів', () => openGallery(t), 'film', 'small'));

    return box('card topic-card',
      box('topic-head',
        box('topic-title',
          row(el('h3', {}, t.query), badge(t.status)),
          small(brandName + ' · ' + FW.label(t.language, t.language))),
        counts),
      t.error_reason && FW.callout(FW.errorText(t.error_reason), 'bad', 'alert'),
      thumbs,
      autopilotBar(t),
      FW.policyEditor?.('topics', t.id, t, brand),
      draftsBlock,
      actions,
      anglesBlock(t),
      FW.ids({ Тема: t.id, Бренд: t.brand_id }));
  }

  FW.tabs.topics = async sub => {
    const subnav = FW.subnav('topics', sub, [
      ['', 'Теми', 'bulb'],
      ['feeds', 'Авто-стрічки новин', 'rss'],
      ['channels', 'Канали-донори', 'channels']
    ]);
    if (sub === 'feeds') return FW.renderFeeds(subnav);
    if (sub === 'channels') return FW.renderChannels(subnav);

    await FW.load('topics brands');
    const tp = D.topics || {};
    const list = tp.topics || [];
    const brandMap = Object.fromEntries((D.brands || []).map(b => [b.id, b]));
    const body = list.length
      ? box('stack', list.map(t => topicCard(t, brandMap[t.brand_id], tp.drafts?.[t.id] || [], tp.previews?.[t.id] || [])))
      : FW.empty('bulb', 'Тем ще немає', 'Додайте першу тему — ферма сама знайде чисті кадри, напише сценарії та змонтує відео.',
        FW.primary('Додати першу тему', () => FW.topicForm()));
    return {
      tools: [FW.primary('Додати тему', () => FW.topicForm())],
      body: FW.stack(subnav, body)
    };
  };
})();
