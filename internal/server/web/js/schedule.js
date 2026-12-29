'use strict';
// Planning by hand: one video from its card or a chosen list. Every post is named by its video, channel and time,
// and the time belongs to the channel. Nothing that is not on this list is planned.
(() => {
  const { el, box, btn, small, data: D } = FW;
  const MAX = 50; // the server takes no more at once

  // «2030-03-09T22:30» of a channel, shown as it is there and not as it is on this PC.
  FW.wallTime = (local, opts = { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) =>
    local ? new Date(local + 'Z').toLocaleString('uk-UA', { ...opts, timeZone: 'UTC' }) : '—';
  FW.posts = n => FW.count(n, 'публікація', 'публікації', 'публікацій');

  // One press never works for a brand that is not on the screen, and says what it takes before it starts.
  FW.runQueue = async () => {
    const brand = FW.brand || '', name = (D.brands || []).find(b => b.id === brand)?.name;
    const q = await FW.get('run/preview?brand_id=' + encodeURIComponent(brand));
    const work = [q.sources && FW.count(q.sources, 'відео з джерел', 'відео з джерел', 'відео з джерел') + ' завантажити й розібрати',
      q.videos && FW.count(q.videos, 'ролик', 'ролики', 'роликів') + ' озвучити, змонтувати або перевірити',
      q.folders && FW.posts(q.folders) + ' з розкладу: підготувати папку з файлами'].filter(Boolean);
    if (!work.length) return FW.toast('Черга порожня, запускати нічого', 'warn');
    const text = box('stack', el('p', {}, name ? 'Лише для «' + name + '»:' : 'Для всіх брендів:'), el('ul', {}, ...work.map(line => el('li', {}, line))),
      small('Нових публікацій програма не планує. Для цього є «Запланувати». Сценарії може писати підключена модель ШІ.'));
    if (await FW.confirm('Обробити чергу?', text, 'Обробити')) await FW.act('run', { dry_run: false, brand_id: brand }, 'Обробку запущено');
  };

  const LIVE = new Set(['PUBLISHED', 'DRAFT_UPLOADED', 'SCHEDULED', 'EXPORTED', 'PUBLISHING', 'ACTION_REQUIRED', 'NEEDS_HUMAN']);
  // A video goes to every channel of its brand once. Another channel is offered only when it can take the video now,
  // the first one always: the window tells what is wrong with it.
  // The file of a planned post, or of one that may already be out, is not thrown away: the server refuses it too.
  FW.postHeld = id => Boolean((FW.data.variants || []).find(v => v.id === id)?.post_held);
  FW.plannable = (v, posts = []) => v?.status === 'READY'
    && (D.accounts || []).some(a => a.brand_id === v.brand_id && (!posts.length || ['ACTIVE', 'WARMING_UP'].includes(a.account_status)) && !posts.some(p => p.account_id === a.id && LIVE.has(p.status)));

  function channelRow(video, ch, on, changed) {
    const name = FW.label(ch.platform) + ' · ' + ch.handle;
    if (ch.blocked || video.blocked) {
      return { ch, node: box('plan-channel', FW.line(ch.platform, name, ch.planned ? 'Уже в розкладі: ' + FW.wallTime(ch.planned) : FW.human(video.blocked || ch.blocked))) };
    }
    const check = FW.check('plan', name, on);
    const box1 = check.querySelector('input');
    const when = FW.input('when', ch.local, { type: 'datetime-local', required: true, 'aria-label': `Час для ${name}, ${video.timezone}` });
    const shown = ch.visibilities.length > 0 && FW.select('visibility', ch.visibilities.map(x => [x, FW.label(x)]), ch.visibility, { 'aria-label': 'Видимість для ' + name });
    const status = el('p', { class: 'plan-status', role: 'status' });
    const row = { ch, status, on: () => box1.checked, node: box('plan-channel', check, box('plan-fields', when, shown || small('Файли й підпис чекатимуть у папці')), status),
      item: () => ({ variant_id: video.variant_id, revision: video.revision, account_id: ch.account_id, local: when.value, visibility: shown ? shown.value : '' }) };
    box1.addEventListener('change', changed);
    when.addEventListener('input', () => { status.textContent = ''; });
    return row;
  }

  // checked: the person has already chosen these videos. Otherwise the list is only an offer.
  FW.planVideos = (ids, { checked = true } = {}) => {
    const one = ids.length === 1 && checked, chosen = [...new Set(ids)].slice(0, MAX);
    if (!chosen.length) return FW.toast('Спершу позначте відео, які запланувати', 'warn');
    const d = FW.drawer(one ? 'Запланувати це відео' : 'Запланувати обрані відео', one ? '' : 'wide');
    FW.readDrawer(d, async () => {
      const [{ videos }] = await Promise.all([FW.send('schedule/options', { variant_ids: chosen }), FW.load('variants')]);
      const nameOf = id => FW.videoName((D.variants || []).find(v => v.id === id));
      const total = el('p', { class: 'plan-total', role: 'status' });
      let rows = [];
      const go = FW.primary('Запланувати', async () => {
        const picked = rows.filter(r => r.item && r.on());
        if (!picked.length) return FW.toast('Не вибрано жодного відео', 'warn');
        picked.forEach(r => { r.status.textContent = ''; });
        let reply;
        try { reply = await FW.send('schedule', { items: picked.map(r => r.item()) }); }
        catch (error) {
          if (!error.reply?.failed) { total.textContent = 'Нічого не заплановано. ' + FW.errorText(error) + '. Ваш вибір лишився тут, спробуйте ще раз'; return; }
          reply = error.reply;
        }
        const same = (r, x) => { const it = r.item(); return it.variant_id === x.variant_id && it.account_id === x.account_id; };
        for (const r of picked) {
          const bad = reply.failed.find(x => same(r, x));
          if (bad) r.status.textContent = 'Не заплановано: ' + FW.errorText(bad.error);
          else r.node.remove();
        }
        rows = rows.filter(r => !r.item || r.node.isConnected);
        d.body.querySelectorAll('.plan-video').forEach(group => { if (!group.querySelector('.plan-channel')) group.remove(); });
        if (reply.scheduled.length) FW.toast('Заплановано: ' + FW.posts(reply.scheduled.length) + (reply.package_note ? '. ' + FW.human(reply.package_note) : ''));
        if (!reply.failed.length) d.close();
        else count();
        await FW.refresh();
      }, 'calendar');
      const count = () => {
        const picked = rows.filter(r => r.item && r.on()), films = new Set(picked.map(r => r.item().variant_id)).size;
        FW.off(go, picked.length ? '' : 'Спершу позначте хоча б один канал');
        total.textContent = picked.length ? FW.count(films, 'відео', 'відео', 'відео') + ', ' + FW.posts(picked.length) + ': ' + [...new Set(picked.map(r => r.ch.handle))].join(', ') : 'Не вибрано жодного відео';
      };
      const groups = videos.map(video => {
        const own = video.channels.map(ch => channelRow(video, ch, checked, count));
        rows.push(...own);
        return el('section', { class: 'plan-video', 'data-video': video.variant_id }, el('h3', {}, nameOf(video.variant_id)),
          small(video.brand_name + ' · час каналу: ' + video.timezone), own.length ? own.map(r => r.node) : small('У бренду ще немає каналу'));
      });
      count();
      d.foot.replaceChildren(btn('Скасувати', d.close), go);
      return box('stack', groups, ids.length > MAX && small(`Показано перші ${MAX} з ${ids.length}. Решту заплануйте наступним разом.`), total,
        small(FW.pilotOn?.() ? 'У цей час автопілот опублікує відео сам. У каналах із ручною публікацією це робите ви.' : 'Автопілот вимкнено: у цей час програма нічого не відправить сама.'));
    });
  };

  // The way from the toolbar, the palette and the schema: every ready video of the present brand, none of them chosen yet.
  FW.planReady = async () => {
    await FW.load('variants publications accounts');
    const posts = FW.deliveries(D.publications);
    const ready = FW.newest((D.variants || []).filter(v => FW.inBrand(v.brand_id) && FW.plannable(v, posts.get(v.id)) && !(posts.get(v.id) || []).some(p => LIVE.has(p.status))));
    if (!ready.length) return FW.toast('Немає схвалених відео без розкладу', 'warn');
    FW.planVideos(ready.map(v => v.id), { checked: false });
  };
})();
