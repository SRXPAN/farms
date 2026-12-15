'use strict';
(function () {
  const { el, api } = FW;
  let selected = null;
  let brands = [];
  let defaults = [];

  function buildForm() {
    const form = document.getElementById('topic-form');
    const brandSel = el('select', { name: 'brand_id', required: true },
      brands.length ? brands.map((b) => el('option', { value: b.id, text: b.name + ' (' + b.language + ')' }))
        : el('option', { value: '', text: 'Спершу створіть бренд' }));
    form.replaceChildren(
      el('label', { class: 'full' }, 'Тема', el('input', { name: 'query', required: true, maxlength: 120, placeholder: 'GTA 6' })),
      el('label', { class: 'full' }, 'Бренд (мова озвучки = мова бренду)', brandSel),
      el('label', { class: 'full' }, 'Модифікатори пошуку чистого футажу (по одному в рядку)',
        el('textarea', { name: 'modifiers', rows: 3, text: defaults.join('\n') })),
      el('div', { class: 'full' }, el('button', { class: 'btn primary', type: 'submit', text: 'Додати тему' })),
    );
  }

  const shotCounts = (t) => el('span', {},
    el('span', { class: 'badge ok', text: '✓ ' + t.shots_clean }), ' ',
    el('span', { class: 'badge bad', text: '✗ ' + t.shots_rejected }), ' ',
    el('span', { class: 'badge', text: '? ' + t.shots_untagged }));

  function actions(t) {
    const count = el('input', { type: 'number', min: 1, max: 5, value: 1, class: 'count-input', title: 'Скільки роликів' });
    return el('div', { class: 'row wrap' },
      el('button', { class: 'btn small', text: 'Scout Footage', onclick: (e) => FW.busy(e.target, async () => {
        await api('POST', '/api/topics/' + t.id + '/scout');
        FW.toast('Scout запущено — прогрес у «Живих подіях» (Sources & Pipeline)', 'ok');
      }) }),
      FW.action('Створити кадрівку', async () => FW.track(await api('POST', '/api/topics/' + t.id + '/generate', { count: 1, draft: true }))),
      count,
      el('button', { class: 'btn small primary', text: 'Generate Video', onclick: (e) => FW.busy(e.target, async () => {
        await api('POST', '/api/topics/' + t.id + '/generate', { count: Number(count.value) || 1 });
        FW.toast('Генерація запущена: сценарій → озвучка → монтаж. Готові ролики — в Outbox & Preview', 'ok');
      }) }),
      el('button', { class: 'btn small ghost', text: 'Галерея', onclick: () => { selected = t.id; loadGallery(); } }));
  }

  async function loadGallery() {
    const panel = document.getElementById('topic-gallery');
    if (!selected) { panel.hidden = true; return; }
    const [shots, angles] = await Promise.all([
      api('GET', '/api/topics/' + selected + '/shots'), api('GET', '/api/topics/' + selected + '/angles')]);
    const player = el('video', { class: 'shot-player', muted: true, loop: true, controls: true, hidden: true });
    const grid = el('div', { class: 'shot-grid' }, shots.map((sh) => shotCard(sh, player)));
    panel.replaceChildren(
      el('div', { class: 'card-head' }, el('h2', { text: 'Галерея планів (' + shots.length + ')' }),
        el('button', { class: 'btn small ghost', text: 'Закрити', onclick: () => { selected = null; panel.hidden = true; } })),
      el('p', { class: 'muted small', text: 'Клік по кадру — програти план (без звуку). «Поганий» прибирає шот зі сценаріїв назавжди (Vision не перезапише), «Видалити» стирає файл.' }),
      player, shots.length ? grid : el('p', { class: 'empty', text: 'Планів ще немає — натисніть Scout Footage.' }),
      el('h2', { text: 'Використані кути (' + angles.length + ')' }),
      angles.length ? el('ul', {}, angles.map((a) => el('li', {}, el('strong', { text: a.angle_title }), ' — ', a.hook_summary)))
        : el('p', { class: 'empty', text: 'Ще не згенеровано жодного ролика.' }));
    panel.hidden = false;
  }

  function shotCard(sh, player) {
    const state = sh.is_clean === null ? 'untagged' : sh.is_clean ? 'clean' : 'bad';
    const label = { clean: 'чистий', bad: 'поганий', untagged: 'без тегів' }[state] + (sh.manual ? ' (вручну)' : '');
    const mark = (clean) => FW.busy(null, async () => {
      await api('POST', '/api/shots/' + sh.id + '/mark', { clean }); loadGallery(); show();
    });
    return el('div', { class: 'shot-card ' + state },
      el('img', { src: '/media/shot/' + sh.id + '/thumb', alt: sh.visual_tags.join(', '), loading: 'lazy',
        onclick: () => { player.hidden = false; player.src = '/media/shot/' + sh.id + '/video'; player.play(); } }),
      el('div', { class: 'row' }, el('span', { class: 'badge ' + ({ clean: 'ok', bad: 'bad' }[state] || ''), text: label }),
        el('span', { class: 'muted small', text: (sh.duration_ms / 1000).toFixed(1) + ' с · ×' + sh.usage_count })),
      el('div', { class: 'tags small', text: sh.visual_tags.join(', ') || '—' }),
      el('div', { class: 'row wrap' },
        state === 'clean' ? el('button', { class: 'btn small danger', text: 'Поганий', onclick: () => mark(false) })
          : el('button', { class: 'btn small', text: 'Добрий', onclick: () => mark(true) }),
        el('button', { class: 'btn small ghost', text: 'Видалити', onclick: () => FW.busy(null, async () => {
          if (!confirm('Видалити план назавжди?')) return;
          await api('DELETE', '/api/shots/' + sh.id); loadGallery(); show();
        }) })));
  }

  function topicCard(t, brand, drafts) {
    const name = brand.name;
    const on = el('input', { type: 'checkbox', checked: t.autopilot_enabled });
    const number = (value, max) => el('input', { type: 'number', min: 1, max, value, required: true });
    const share = el('input', { type: 'checkbox', checked: t.share_footage });
    const posts = number(t.posts_per_day, 20);
    const shots = number(t.min_clean_shots, 500);
    const form = el('form', { class: 'row wrap settings' },
      el('label', {}, on, ' Автопілот'), el('label', {}, 'Роликів на добу ', posts),
      el('label', {}, 'Мін. чистих шотів ', shots),
      el('label', {}, share, ' Дозволити відео інших брендів'), el('button', { class: 'btn small', text: 'Зберегти' }));
    form.onsubmit = e => {
      e.preventDefault();
      FW.busy(form.querySelector('button'), async () => {
        await api('PUT', '/api/topics/' + t.id + '/autopilot', {
          autopilot_enabled: on.checked, share_footage: share.checked, posts_per_day: Number(posts.value), min_clean_shots: Number(shots.value)
        });
        FW.toast('Налаштування збережено · ' + t.query, 'ok');
      });
    };
    const list = el('ol', { class: 'steps' });
    const history = el('details', {}, el('summary', { text: 'Використані кути · ' + t.angles_used }), list);
    history.ontoggle = () => {
      if (history.open && !list.childElementCount) FW.busy(null, async () => {
        const angles = await api('GET', '/api/topics/' + t.id + '/angles');
        list.replaceChildren(...angles.map(a => el('li', {}, el('strong', { text: a.angle_title }),
          ' · ' + a.hook_summary, el('div', { class: 'muted small', text: a.variant_id + ' · ' + FW.fmtTime(a.used_at) }))));
        if (!angles.length) list.append(el('li', { text: 'Поки немає сценаріїв' }));
      });
    };
    return el('article', { class: 'topic-item' },
      el('div', { class: 'row wrap' }, el('strong', { text: t.query }), FW.badge(t.status),
        el('span', { class: 'muted', text: name + ' · ' + t.language }), el('span', { class: 'spacer' }),
        'Чисті / відхилені / без тегів', shotCounts(t)),
      t.error_reason && el('p', { class: 'err', text: t.error_reason }), form,
      FW.policyEditor('/api/topics/' + t.id + '/policy', t, brand),
      drafts.map(id => el('p', { class: 'row wrap' }, FW.badge('Чернетка'), id,
        FW.action('Редагувати кадрівку', () => FW.openStory({ id, brand_name: name })))),
      el('div', { class: 'row wrap' }, actions(t), history));
  }

  async function show() {
    try {
      const [tp, b] = await Promise.all([api('GET', '/api/topics'), api('GET', '/api/brands')]);
      brands = b;
      defaults = tp.default_modifiers || [];
      const field = document.querySelector('#topic-form [name=brand_id]');
      if (!field) buildForm();
      else if (brands.length) {
        const current = field.value;
        field.replaceChildren(...brands.map(x => el('option', { value: x.id, selected: x.id === current, text: x.name + ' (' + x.language + ')' })));
      }
      const brandOf = Object.fromEntries(b.map((x) => [x.id, x]));
      FW.mount('topics-table', tp.topics.length ? el('div', {}, tp.topics.map(t => topicCard(t, brandOf[t.brand_id], tp.drafts[t.id] || [])))
        : el('p', { class: 'empty', text: 'Тем ще немає. Додайте першу тему.' }));
      if (selected) loadGallery();
      if (FW.feeds) FW.feeds();
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  document.addEventListener('DOMContentLoaded', () => {
    const form = document.getElementById('topic-form');
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      FW.busy(form.querySelector('button[type=submit]'), async () => {
        const body = {
          brand_id: form.elements.brand_id.value,
          query: form.elements.query.value.trim(),
          modifiers: form.elements.modifiers.value.split('\n').map((s) => s.trim()).filter(Boolean),
        };
        const t = await api('POST', '/api/topics', body);
        FW.toast('Тему «' + t.query + '» додано — натисніть Scout Footage', 'ok');
        form.elements.query.value = '';
        show();
      });
    });
  });
  FW.registerTab('topics', show);
})();
