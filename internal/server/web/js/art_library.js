'use strict';
// A pending import has no rights. Choosing a host edits the same draft as the built-in options.
(() => {
  const { el, box, btn, row } = FW;
  const roles = { base: 'Основа', expression: 'Емоції', pose: 'Жести', outfit: 'Одяг', prop: 'Предмети', illustration: 'Ілюстрації' };
  const labels = { approved: 'Схвалено', pending: 'На перевірці', revoked: 'Відкликано' };
  // What a full character needs. The main set and recoloured copies are not counted by the core.
  const GOALS = [['expression', 'Вирази', '20–30'], ['pose', 'Жести', '30–50'], ['outfit', 'Одяг', '10–15']];
  const choice = a => 'art_' + a.key.slice(0, 24);
  const title = a => a.pack.name + ' · версія ' + a.pack.revision;
  const url = (brand, a, name) => '/media/art/' + encodeURIComponent(brand) + '/' + a.key + '/' + name;

  function gallery(brand, a) {
    const files = a.pack.files, selected = new Map(), checked = new Set();
    const scene = box('art-scene'), grid = box('art-grid'), toolbar = box('art-filters');
    let active = '';
    const image = f => el('img', { src: url(brand, a, f.name), alt: f.name, decoding: 'async', loading: 'lazy' });
    const byName = name => files.find(f => f.name === name);
    const base = { head: 'head.png', body: 'body_idle.png', eyes: 'eyes_open.png', mouth: 'mouth_X.png' };
    const stands = () => selected.get('pose')?.poses[0] || base.body.replace(/^body_|\.png$/g, '');
    const suits = f => !['outfit', 'expression', 'prop'].includes(f.role) || !f.poses?.length || f.poses.includes(stands());
    const draw = () => {
      for (const [role, f] of selected) if (!suits(f)) selected.delete(role);
      const pose = selected.get('pose'), outfit = selected.get('outfit');
      const picked = [pose || byName(base.body), outfit, byName(base.head), selected.get('expression') || byName(base.eyes),
        byName(base.mouth), selected.get('prop')].filter(Boolean);
      scene.replaceChildren(...picked.map(image));
      grid.replaceChildren();
      for (const f of files.filter(f => !active || f.role === active)) {
        const name = f.name.replace(/\.png$/, '').replaceAll('_', ' ');
        const card = el('button', { type: 'button', class: 'art-file', why: !suits(f) && 'Не підходить до вибраної пози',
          title: [f.name, ...(f.tags || []), ...(f.poses || [])].join(' · '),
          'aria-pressed': String(f.role === 'illustration' ? checked.has(f.name) : picked.includes(f)) }, image(f), el('span', { class: 'ellipsis' }, name));
        card.onclick = () => {
          if (f.role === 'illustration') {
            if (checked.has(f.name)) checked.delete(f.name);
            else checked.add(f.name);
          } else if (f.role === 'base') {
            const slot = f.name.split('_')[0];
            if (slot in base) {
              base[slot] = f.name;
              selected.delete(slot === 'body' ? 'pose' : 'expression');
            } else if (slot === 'prop') selected.set('prop', f);
          } else if (selected.get(f.role) === f) selected.delete(f.role);
          else selected.set(f.role, f);
          const scroll = grid.scrollTop;
          draw();
          grid.scrollTop = scroll;
          grid.querySelectorAll('button')[files.filter(x => !active || x.role === active).indexOf(f)]?.focus({ preventScroll: true });
        };
        grid.append(card);
      }
    };
    for (const [k, label] of [['', 'Усі'], ...Object.entries(roles)]) {
      const n = files.filter(f => !k || f.role === k).length;
      if (!n) continue;
      const b = el('button', { type: 'button', 'aria-pressed': String(!k) }, label + ' ' + n);
      b.onclick = () => {
        toolbar.querySelectorAll('button').forEach(it => it.setAttribute('aria-pressed', String(it === b)));
        active = k; draw();
      };
      toolbar.append(b);
    }
    draw();
    return { checked, node: box('art-gallery', box('stack', scene, el('small', {}, 'Пробна сцена · виберіть шари')), box('stack', toolbar, grid)) };
  }

  FW.artLibrary = (brand, current, update) => {
    const d = FW.drawer('Бібліотека наборів', 'wide art-library');
    const endpoint = 'studio/art', query = '?brand=' + encodeURIComponent(brand);
    const note = el('div', { role: 'status' });
    let focus, changed = false;
    d.cleanup(() => { if (changed) update(focus); });
    const fail = err => note.replaceChildren(FW.callout(FW.errorText(err), 'bad'));
    const attempt = fn => async () => {
      note.replaceChildren();
      try { await fn(); } catch (e) { fail(e); }
    };
    const input = FW.input('pack', '', { type: 'file', accept: '.zip', hidden: true });
    const upload = btn('Імпортувати ZIP', () => input.click(), 'plus', 'tonal');
    input.onchange = attempt(async () => {
      const file = input.files[0];
      if (!file) return;
      input.value = '';
      if (file.size > 64 * 1024 * 1024) throw Error('Максимальний розмір ZIP — 64 МБ');
      upload.disabled = true;
      try {
        const res = await fetch('/api/' + endpoint + '/import' + query, { method: 'POST', headers: { 'X-Factory-UI': '1' }, body: file });
        const body = await res.json();
        if (!res.ok) throw Error(body.error);
        await load(body.key);
      } finally { upload.disabled = false; }
    });
    const content = box('stack', FW.skeleton());
    const draw = btn('Намалювати новий набір', () => FW.artOrder(brand, key => load(key).catch(fail)), 'edit', 'primary');
    d.body.append(row(draw, upload, input, el('small', {}, 'До 64 МБ · перевірка відбувається на цьому ПК')), content);
    d.foot.append(note, btn('Закрити', d.close));
    async function load(key) {
      const data = await FW.get(endpoint + query);
      if (!d.dialog.open) return;
      if (!data.items.length) {
        content.replaceChildren(FW.empty('Імпортуйте перший набір персонажа з файлом pack.json або намалюйте новий'));
        return;
      }
      const a = data.items.find(x => x.key === key || !key && choice(x) === current) || data.items[0];
      const pick = FW.select(null, data.items.map(x => [x.key, title(x) + ' · ' + labels[x.status]]), a.key);
      pick.onchange = attempt(() => load(pick.value));
      const o = a.pack.origin;
      const state = FW.pill(labels[a.status], a.status === 'approved' ? 'ok' : 'warn');
      const origin = FW.detail('Походження та права', FW.values({ Автор: o.author, Дата: o.date, Метод: o.method === 'drawn' ? 'Авторський малюнок' : 'Генерація',
        Умови: o.terms, Підстава: o.proof, Модель: o.model, Ревізія: o.revision, Ліцензія: o.license, Набір: a.key, Документ: a.grant.proof,
        Платформи: a.status === 'approved' ? a.grant.platforms?.map(p => FW.label(p)).join(', ') || 'Усі' : '' }));
      content.replaceChildren(FW.field('Персонаж і версія', pick), row(state, el('span', {}, o.author, ' · ', o.terms)),
        el('small', { class: 'art-coverage' }, 'Наповнення · ' + GOALS.map(([role, name, goal]) => name + ' ' + (a.coverage?.[role] || 0) + ' із ' + goal).join(' · ')), origin);
      if (a.status === 'revoked') return;
      const view = gallery(brand, a);
      content.append(view.node);
      const ref = { key: a.key, brand_id: brand, version: a.version };
      const decide = async grant => {
        await FW.send(endpoint + '/decision', { ...ref, grant });
        changed = true;
        await load(a.key);
      };
      if (a.status === 'pending') {
        const kind = FW.select(null, data.kinds, 'own');
        const proof = FW.input('document', '', { placeholder: 'Наприклад, договір 42-2026', maxlength: 140 });
        const platforms = (data.platforms || []).map(p => FW.check(p, FW.label(p), false));
        const all = FW.check(null, 'Усі платформи', false);
        const confirm = FW.primary('Схвалити для бренду', attempt(async () => {
          const chosen = platforms.map(p => p.querySelector('input')).filter(p => p.checked).map(p => p.name);
          const every = all.querySelector('input').checked;
          if (!every && !chosen.length) throw Error('Виберіть дозволені платформи');
          await decide({ kind: kind.value, proof: proof.value.trim(), platforms: every ? [] : chosen });
        }));
        content.append(box('art-grant', FW.field('Права на використання', kind), FW.field('Номер або назва документа', proof)), row(all, platforms), row(confirm));
      } else {
        const newer = data.items.some(x => x.pack.id === a.pack.id && choice(x) === current && x.pack.revision > a.pack.revision);
        const use = FW.primary(choice(a) === current ? 'Обрано для бренду' : newer ? 'Повернути цю версію' : 'Обрати для нових відео', () => {
          focus = choice(a); changed = true; d.close();
          FW.toast(newer ? 'Попередню версію обрано. Збережіть зміни в студії' : 'Набір обрано. Збережіть зміни в студії');
        });
        FW.off(use, choice(a) === current ? 'Цей набір уже обрано для бренду' : '');
        const revoke = btn('Відкликати права', attempt(async () => {
          if (await FW.confirm('Відкликати права?', 'Залежні відео не можна буде опублікувати. Для виправлення знадобиться нова версія.', 'Відкликати')) await decide({ kind: 'denied' });
        }), null, 'ghost');
        content.append(row(use, revoke));
        const topics = (FW.data.topics?.topics || []).filter(t => t.brand_id === brand);
        if (!topics.length || !a.pack.files.some(f => f.role === 'illustration')) return;
        const topic = FW.select(null, topics.map(t => [t.id, t.query]), topics[0].id);
        const nums = FW.input('scenes', '', { placeholder: 'Усі або номери через кому' });
        content.append(box('art-grant', FW.field('Тема ілюстрацій', topic), FW.field('Дозволені сцени', nums)),
          row(btn('Додати обрані ілюстрації', attempt(async () => {
            const scenes = nums.value.trim() ? nums.value.split(',').map(Number) : [];
            if (scenes.some(n => !Number.isInteger(n) || n < 1)) throw Error('Вкажіть номери сцен через кому');
            const out = await FW.send(endpoint + '/pictures', { key: a.key, brand_id: brand, topic_id: topic.value, files: [...view.checked], scenes });
            FW.toast('Додано ілюстрацій · ' + out.added);
          }), 'plus', 'tonal')));
      }
    }
    load().catch(fail);
  };
})();
