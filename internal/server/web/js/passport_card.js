'use strict';
// Channel passport (0025) for the channel and phone studios: the protected passport with one honest
// state, the mission with its queue priority and the client campaign. Values come only from
// /api/channels/{id}/passport and /api/missions; every change calls FW.missions.changed().
(() => {
  const { el, box, icon } = FW;
  const M = FW.missions;
  const enc = encodeURIComponent;
  const LOCK = 'Автопілот і ROI не можуть змінити ці параметри';
  const NO_PROXY = ['manual_outbox', 'official_api'];

  const group = (title, ...kids) => box('ns-group pp-group', typeof title === 'string' ? el('h4', { class: 'ns-group-title' }, title) : title, kids);
  const lockTitle = text => el('h4', { class: 'ns-group-title pp-title' }, el('span', {}, text),
    el('span', { class: 'pp-lock', title: LOCK, 'aria-label': LOCK, role: 'note' }, icon('lock', 14), 'захищено від авто-змін'));
  const rows = list => el('dl', { class: 'pp-rows' }, list.filter(Boolean).map(([k, v]) => [el('dt', {}, k), el('dd', {}, v)]));
  const muted = text => el('span', { class: 'pp-muted' }, text);
  const proxyLine = (key, status, ip) => key
    ? box('pp-proxy', el('span', { class: 'pp-key ellipsis', title: key }, key), ip && el('small', { class: 'pp-ip' }, ip), M.proxyBadge(status))
    : muted('Не задано');
  // Dates of a campaign belong to the brand's timezone: the deadline is the end of that local day.
  const zoned = (value, tz, opts) => {
    const at = new Date(value);
    if (!value || isNaN(at)) return '';
    try { return new Intl.DateTimeFormat(opts ? 'uk-UA' : 'en-CA', { timeZone: tz || 'UTC', ...(opts || { year: 'numeric', month: '2-digit', day: '2-digit' }) }).format(at); }
    catch { return new Intl.DateTimeFormat(opts ? 'uk-UA' : 'en-CA', opts || { year: 'numeric', month: '2-digit', day: '2-digit' }).format(at); }
  };
  const everyText = n => Number(n) > 1 ? 'Кожне ' + n + '-те відео' : 'Кожне відео';

  // ---------- Паспорт ----------
  function passportGroup(p, open) {
    const banned = p.state === 'banned';
    const proxy = NO_PROXY.includes(p.publish_mode) ? muted('Не використовується') : proxyLine(p.proxy_key, p.proxy_status, p.proxy_ip);
    return group(lockTitle('Паспорт'),
      box('pp-status', M.stateBadge(p.state), el('small', { class: 'ellipsis' }, 'Доставка · ' + FW.label(p.publish_mode, 'вручну'))),
      banned && FW.callout(FW.bannedText(p), 'bad'),
      rows([['Проксі', proxy], ['ГЕО / Мова', [p.geo || '—', p.language, p.timezone].filter(Boolean).join(' · ')],
        ['Бренд', p.brand_name || '—'], p.device_id && ['Телефон', p.device_label || 'Телефон']]),
      FW.btn('Змінити / Після бану', open, 'edit', 'tonal pp-change', { 'aria-haspopup': 'dialog' }));
  }

  // ---------- Місія та пріоритет ----------
  function missionGroup(p, st, save) {
    const m = p.mission || {}, base = m.base_mission || 'growth', own = m.base_priority || M.defaultPriority(base);
    const cards = box('pp-missions', M.ids.map(id => el('button', { type: 'button', class: 'pp-mission', 'aria-pressed': String(id === base),
      why: st.busy && 'Зберігаємо попередній вибір', title: M.label(id) + ' · типово P' + M.defaultPriority(id),
      onclick: () => id !== base && save({ base_mission: id, base_priority: 0 }) },
    el('strong', {}, M.label(id)), el('small', {}, M.note(id)), id === m.mission && id !== base && el('em', { class: 'pp-now' }, 'Зараз'))));
    const seg = el('div', { class: 'pp-seg', role: 'group', 'aria-label': 'Пріоритет у черзі' }, [1, 2, 3, 4].map(n =>
      el('button', { type: 'button', 'aria-pressed': String(n === own), why: st.busy && 'Зберігаємо попередній вибір', title: 'P' + n + (n === 1 ? ': обслуговується першим' : ''),
        onclick: () => n !== own && save({ base_mission: base, base_priority: n }) }, 'P' + n)));
    const def = M.defaultPriority(base);
    // The effective mission decides the text: recovery can restart warmup while a campaign is still open.
    const overlay = m.mission === 'warmup' && base !== 'warmup' ? 'Прогрів після відновлення → потім ' + M.label(base) + ' · P' + own
      : m.overlay === 'campaign' ? 'Зараз: P' + m.priority + ' · Клієнт (кампанія) → після завершення: ' + M.label(base) + ' · P' + own : '';
    return group('Місія та пріоритет', cards,
      box('pp-prio', el('span', { class: 'pp-label' }, 'Пріоритет'), seg),
      box('pp-hint', M.badge(m.priority, m.mission), own !== def
        ? [el('small', {}, 'Задано вручну, типово P' + def), FW.btn('Повернути типовий', () => save({ base_mission: base, base_priority: 0 }), null, 'link')]
        : el('small', {}, 'Типово для місії. P1 обслуговується першим.')),
      overlay && FW.callout(overlay, 'blue', 'info'));
  }

  // ---------- Кампанія клієнта ----------
  const MODE_LABEL = { caption_cta: 'Підпис (CTA)', dedicated_video: 'Ролик під клієнта' };
  const MODE_NOTE = {
    caption_cta: 'Заклик і посилання додаються в підпис кожного N-го ролика. Озвучка й кадри ролика не змінюються.',
    dedicated_video: 'Новий ролик будується за брифом клієнта і йде лише на цей канал.'
  };

  function campaignForm(p, c, close) {
    const v = c || {}, tz = p.timezone;
    let mode = v.mode === 'dedicated_video' ? 'dedicated_video' : 'caption_cta';
    const name = FW.input('client_name', v.client_name || '', { required: true, maxlength: 80, autocomplete: 'off', placeholder: 'Напр. Acme · весна' });
    const every = FW.input('every_n_videos', v.every_n_videos || 1, { type: 'number', min: 1, max: 20, step: 1, required: true, inputmode: 'numeric' });
    const target = FW.input('target_videos', v.target_videos ?? '', { type: 'number', min: Math.max(1, v.delivered_videos || 0), max: 500, step: 1,
      inputmode: 'numeric', placeholder: 'Без ліміту' });
    const ends = FW.input('ends_at', v.ends_at ? zoned(v.ends_at, tz) : '', { type: 'date', min: zoned(new Date().toISOString(), tz) });
    const brief = FW.area('brief', v.brief || '', 3, { maxlength: 600, placeholder: 'Що показати й сказати в ролику' });
    const shotTags = FW.input('shot_tags', v.shot_tags || '', { maxlength: 240, autocomplete: 'off', placeholder: 'neon, gadget, desk' });
    const cta = FW.area('cta_text', v.cta_text || '', 2, { maxlength: 280, placeholder: 'Що сказати глядачу' });
    const url = FW.input('offer_url', v.offer_url || '', { type: 'url', placeholder: 'https://…', autocomplete: 'off' });
    const everyField = FW.field('Кожне N-те відео', every, 'Від 1 до 20');
    const dedicatedBox = box('pp-dedicated', FW.field('Бриф клієнта', brief), FW.field('Теги кадрів', shotTags, 'Через кому, необов’язково'));
    const scopeNote = el('small', { class: 'pp-hint' }, MODE_NOTE[mode]);
    const modeBtns = Object.entries(MODE_LABEL).map(([id, label]) =>
      el('button', { type: 'button', 'data-mode': id, 'aria-pressed': String(id === mode), onclick: () => setMode(id) }, label));
    const modeSeg = el('div', { class: 'pp-seg pp-mode-seg', role: 'group', 'aria-label': 'Режим кампанії' }, modeBtns);
    const setMode = next => {
      mode = next === 'dedicated_video' ? 'dedicated_video' : 'caption_cta';
      modeBtns.forEach(b => b.setAttribute('aria-pressed', String(b.dataset.mode === mode)));
      dedicatedBox.hidden = mode !== 'dedicated_video';
      brief.required = mode === 'dedicated_video';
      everyField.hidden = mode === 'dedicated_video';
      scopeNote.textContent = MODE_NOTE[mode];
    };
    setMode(mode);
    const note = el('small', { class: 'pp-hint', role: 'status' }, 'Потрібні ліміт відео або кінцева дата і заклик або посилання.');
    const submit = el('button', { type: 'submit', class: 'btn tonal' }, c ? 'Зберегти зміни' : 'Почати кампанію');
    const form = el('form', { class: 'pp-form', 'aria-label': 'Кампанія клієнта' },
      FW.field('Назва фірми або кампанії', name),
      box('pp-prio', el('span', { class: 'pp-label' }, 'Режим'), modeSeg),
      dedicatedBox,
      box('pp-pair', everyField, FW.field('Ліміт відео', target, 'Від 1 до 500')),
      FW.field('Кінцева дата', ends, 'Кінець дня в часовому поясі бренду'),
      FW.field('Текст заклику', cta), FW.field('Посилання клієнта', url, 'Лише https://'),
      scopeNote,
      note, box('pp-actions', FW.btn('Скасувати', () => close(false), null, 'ghost'), submit));
    form.addEventListener('submit', e => {
      e.preventDefault();
      const n = target.value.trim();
      const body = { client_name: name.value.trim(), mode, brief: brief.value.trim(), shot_tags: shotTags.value.trim(),
        cta_text: cta.value.trim(), offer_url: url.value.trim(),
        every_n_videos: mode === 'dedicated_video' ? 1 : (Number(every.value) || 1),
        target_videos: n ? Number(n) : null, ends_at: ends.value };
      const err = !body.client_name ? 'Вкажіть назву фірми або кампанії'
        : body.mode === 'dedicated_video' && !body.brief ? 'Заповніть бриф клієнта'
          : !body.target_videos && !body.ends_at ? 'Задайте ліміт відео або кінцеву дату'
            : !body.cta_text && !body.offer_url ? 'Потрібен текст заклику або посилання'
              : body.offer_url && !/^https:\/\/\S+$/i.test(body.offer_url) ? 'Посилання має починатися з https://' : '';
      note.classList.toggle('bad', Boolean(err));
      if (err) { note.textContent = err; return; }
      FW.busy(submit, async () => {
        await FW.send('channels/' + enc(p.channel_id) + '/campaign', body,
          c ? 'Кампанію збережено' : 'Кампанію «' + body.client_name + '» почато', c ? 'PATCH' : 'POST');
        close(true);
      });
    });
    requestAnimationFrame(() => name.focus());
    return group(c ? 'Змінити кампанію' : 'Нова кампанія клієнта', form);
  }

  function campaignGroup(p, edit) {
    const c = p.campaign;
    if (!c) {
      const why = p.state === 'banned' ? 'Канал заблоковано: спершу відновіть його'
        : p.state === 'warmup' || p.mission?.mission === 'warmup' ? 'Канал прогрівається: кампанію можна почати після прогріву' : '';
      return group('Кампанія клієнта',
        el('small', { class: 'pp-hint' }, 'Тимчасова інтеграція поверх місії: P1, доки не вийде ліміт або дата.'),
        FW.btn('Тимчасова кампанія клієнта', () => edit(null), 'plus', 'pp-start', { why }),
        why && el('small', { class: 'pp-hint warn' }, why));
    }
    const end = async () => {
      if (!await FW.confirm('Завершити кампанію?', 'Канал повернеться в «' + M.label(c.return_mission) + '».', 'Завершити', true)) return;
      await FW.send('channels/' + enc(p.channel_id) + '/campaign', undefined, 'Кампанію завершено', 'DELETE');
      M.changed(p.channel_id);
    };
    const isDed = c.mode === 'dedicated_video';
    const modeTag = el('span', { class: 'pp-mode-badge' + (isDed ? ' dedicated' : '') }, MODE_LABEL[c.mode] || MODE_LABEL.caption_cta);
    const link = c.offer_url && (FW.link(c.offer_url, (() => { try { return new URL(c.offer_url).hostname; } catch { return c.offer_url; } })()) || muted(c.offer_url));
    return group('Кампанія клієнта',
      box('pp-camp-head', el('strong', { class: 'ellipsis', title: c.client_name }, c.client_name), M.badge(1, 'client_order')),
      M.campaignBar(c, true),
      rows([['Режим', modeTag], isDed && c.brief && ['Бриф', el('span', { class: 'pp-wrap' }, c.brief)],
        isDed && c.shot_tags && ['Теги', el('span', { class: 'pp-wrap' }, c.shot_tags)],
        c.cta_text && ['Заклик', el('span', { class: 'pp-wrap' }, c.cta_text)], link && ['Посилання', link],
        !isDed && ['Частота', everyText(c.every_n_videos)],
        ['Ліміт', c.target_videos ? FW.count(c.target_videos, 'відео', 'відео', 'відео') : 'Без ліміту'],
        c.ends_at && ['До', zoned(c.ends_at, p.timezone, { day: 'numeric', month: 'long', year: 'numeric' })]]),
      el('small', { class: 'pp-return' }, 'Після завершення → повернеться в «' + M.label(c.return_mission) + '»'),
      box('pp-actions', FW.btn('Змінити', () => edit(c), 'edit', 'small'), FW.btn('Завершити', end, null, 'small danger')));
  }

  // A self-loading block. It redraws on missions:changed and keeps an open campaign form intact.
  FW.passportCard = (channelId, opts = {}) => {
    const host = box('pp-card');
    host.dataset.channel = channelId;
    const slots = [box('pp-slot'), box('pp-slot'), box('pp-slot')];
    const st = { reply: null, busy: false, form: null };
    const open = () => M.openRecovery(channelId, { onDone: res => opts.onChange?.(res) });
    const saveMission = async body => {
      st.busy = true;
      paint();
      try {
        await FW.send('channels/' + enc(channelId) + '/mission', body, 'Місію збережено', 'PUT');
        M.changed(channelId);
      } catch (error) {
        FW.toast(FW.errorText(error), 'bad');
      } finally {
        st.busy = false;
        paint();
      }
    };
    const edit = c => {
      st.form = campaignForm(st.reply.passport, c, saved => {
        st.form = null;
        paint();
        if (saved) M.changed(channelId);
      });
      paint();
    };
    function paint() {
      const p = st.reply?.passport;
      if (!p) return;
      if (host.firstChild !== slots[0]) host.replaceChildren(...slots);
      slots[0].replaceChildren(passportGroup(p, open));
      slots[1].replaceChildren(missionGroup(p, st, saveMission));
      slots[2].replaceChildren(st.form || campaignGroup(p, edit));
    }
    async function load() {
      try {
        st.reply = await FW.get('channels/' + enc(channelId) + '/passport');
        paint();
      } catch (error) {
        if (!st.reply) host.replaceChildren(FW.failure(error, load));
      }
    }
    host.missionsChanged = id => { if (!id || id === channelId) load(); };
    host.refresh = load;
    host.replaceChildren(FW.skeleton(3));
    load();
    return host;
  };

  // ---------- Телефон ----------
  // The phone's proxy is shared by every channel on it; each channel keeps its own mission and state.
  FW.phonePassport = (device, accounts, chip) => {
    const d = device || {}, list = accounts || [];
    const host = box('pp-card pp-phone');
    const paint = sum => {
      const key = d.proxy_env_key || '';
      const status = sum?.proxies?.find(x => x.env_key === key)?.status || 'active';
      const lines = list.map(a => {
        const m = sum?.byChannel?.get(a.account_id), banned = m?.state === 'banned';
        return box('pp-bound' + (banned ? ' banned' : ''), chip(a),
          box('pp-bound-meta', m && M.badge(m.priority, m.mission), m && (banned ? M.bannedBadge() : M.stateBadge(m.state)),
            m?.campaign && M.campaignBar(m.campaign, true),
            FW.btn('Змінити / Після бану', () => M.openRecovery(a.account_id), 'edit', banned ? 'small tonal' : 'small ghost', { why: !a.account_id && 'Спершу підключіть канал' })));
      });
      host.replaceChildren(
        group(lockTitle('Паспорт телефона'), rows([['Проксі', proxyLine(key, status, '')], ['ГЕО', d.geo_tag || '—']]),
          key && list.length > 1 && el('small', { class: 'pp-hint' }, 'Один ключ на всі канали цього телефона')),
        group('Канали', lines.length ? box('pp-bound-list', lines) : FW.studioKit.empty('Каналів не прив’язано')));
    };
    const load = () => M.summary().then(paint).catch(() => {});
    host.missionsChanged = id => { if (!id || list.some(a => a.account_id === id)) load(); };
    paint(M.peek());
    load();
    return host;
  };

  // One subscription for all cards. A subscription per card outlived its closed studio.
  FW.on('missions:changed', id => { for (const host of document.querySelectorAll('.pp-card')) host.missionsChanged?.(id); });
})();
